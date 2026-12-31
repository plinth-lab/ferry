package profile

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ferry/internal/config"

	"gopkg.in/yaml.v3"
)

// VergeImportResult summarizes what was imported from Clash Verge Rev.
type VergeImportResult struct {
	SourceDir       string   `json:"source_dir"`
	ImportedCount   int      `json:"imported_count"`
	SkippedCount    int      `json:"skipped_count"`
	GeoFilesCopied  []string `json:"geo_files_copied"`
	ActiveProfileID string   `json:"active_profile_id"`
}

type vergeProfilesFile struct {
	Current string            `yaml:"current"`
	Items   []vergeProfileRow `yaml:"items"`
}

type vergeProfileRow struct {
	UID      string `yaml:"uid"`
	Type     string `yaml:"type"`
	Name     string `yaml:"name"`
	File     string `yaml:"file"`
	URL      string `yaml:"url"`
	Updated  int64  `yaml:"updated"`
	Selected []struct {
		Name string `yaml:"name"`
		Now  string `yaml:"now"`
	} `yaml:"selected"`
	Extra struct {
		Upload   int64 `yaml:"upload"`
		Download int64 `yaml:"download"`
		Total    int64 `yaml:"total"`
		Expire   int64 `yaml:"expire"`
	} `yaml:"extra"`
}

// DefaultVergeDir detects the standard Clash Verge Rev data directory for the current OS.
func DefaultVergeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			filepath.Join(home, "Library", "Application Support", "io.github.clash-verge-rev.clash-verge-rev"),
			filepath.Join(home, "Library", "Application Support", "io.github.zzzgydi.clash-verge"),
		}
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData != "" {
			candidates = []string{
				filepath.Join(appData, "io.github.clash-verge-rev.clash-verge-rev"),
				filepath.Join(appData, "io.github.zzzgydi.clash-verge"),
			}
		}
	default:
		candidates = []string{
			filepath.Join(home, ".local", "share", "io.github.clash-verge-rev.clash-verge-rev"),
			filepath.Join(home, ".config", "clash-verge"),
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("clash verge directory not found (checked %v)", candidates)
}

// ImportFromVerge copies profiles and GeoDB databases read-only from Clash Verge Rev into Ferry.
func (m *Manager) ImportFromVerge(vergeDir string, reloadAfter bool) (VergeImportResult, error) {
	var res VergeImportResult
	if vergeDir == "" {
		var err error
		vergeDir, err = DefaultVergeDir()
		if err != nil {
			return res, err
		}
	}
	res.SourceDir = vergeDir

	// 1. Copy GeoIP/GeoSite/ASN databases if not already present in Ferry core dir.
	geoNames := []string{"Country.mmdb", "ASN.mmdb", "geoip.dat", "geosite.dat"}
	for _, gn := range geoNames {
		src := filepath.Join(vergeDir, gn)
		dst := filepath.Join(m.store.CoreDir(), gn)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := copyFile(src, dst); err == nil {
			res.GeoFilesCopied = append(res.GeoFilesCopied, gn)
		}
	}

	// 2. Read profiles.yaml and import remote/local subscription files.
	rawIndex, err := os.ReadFile(filepath.Join(vergeDir, "profiles.yaml"))
	if err != nil {
		return res, fmt.Errorf("read verge profiles.yaml: %w", err)
	}
	var vf vergeProfilesFile
	if err := yaml.Unmarshal(rawIndex, &vf); err != nil {
		return res, fmt.Errorf("parse verge profiles.yaml: %w", err)
	}

	var imported []config.ProfileMeta
	var activeID string

	for _, item := range vf.Items {
		if item.Type != "remote" && item.Type != "local" {
			continue
		}
		if item.File == "" {
			continue
		}
		srcProfile := filepath.Join(vergeDir, "profiles", filepath.Base(item.File))
		rawYAML, err := os.ReadFile(srcProfile)
		if err != nil || len(rawYAML) == 0 {
			res.SkippedCount++
			continue
		}

		id := "verge-" + sanitizeID(item.UID)
		dstFile := id + ".yaml"
		if err := os.WriteFile(m.store.ProfilePath(dstFile), rawYAML, 0o600); err != nil {
			res.SkippedCount++
			continue
		}

		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = item.UID
		}
		sel := make(map[string]string, len(item.Selected))
		for _, s := range item.Selected {
			if s.Name != "" && s.Now != "" {
				sel[s.Name] = s.Now
			}
		}
		updatedAt := item.Updated
		if updatedAt == 0 {
			updatedAt = time.Now().Unix()
		}

		meta := config.ProfileMeta{
			ID:        id,
			Name:      name,
			Type:      item.Type,
			URL:       item.URL,
			File:      dstFile,
			UpdatedAt: updatedAt,
			Upload:    item.Extra.Upload,
			Download:  item.Extra.Download,
			Total:     item.Extra.Total,
			Expire:    item.Extra.Expire,
			Selected:  sel,
		}
		imported = append(imported, meta)
		if item.UID == vf.Current {
			activeID = id
		}
	}

	if len(imported) == 0 {
		return res, fmt.Errorf("no remote/local profiles found in %s", vergeDir)
	}
	if activeID == "" {
		activeID = imported[0].ID
	}

	_, err = m.store.Update(func(s *config.Settings) error {
		indexByID := make(map[string]int, len(s.Profiles))
		for i, p := range s.Profiles {
			indexByID[p.ID] = i
		}
		for _, meta := range imported {
			if idx, ok := indexByID[meta.ID]; ok {
				s.Profiles[idx] = meta
			} else {
				s.Profiles = append(s.Profiles, meta)
				indexByID[meta.ID] = len(s.Profiles) - 1
			}
		}
		s.ActiveProfileID = activeID
		return nil
	})
	if err != nil {
		return res, err
	}

	res.ImportedCount = len(imported)
	res.ActiveProfileID = activeID

	if reloadAfter {
		if err := m.engine.Reload(); err != nil {
			return res, err
		}
	}
	return res, nil
}

func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return newID()
	}
	return b.String()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
