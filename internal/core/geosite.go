package core

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type geoSiteCache struct {
	mu      sync.RWMutex
	path    string
	modTime time.Time
	size    int64
	codes   []string
}

var globalGeoSiteCache geoSiteCache

// ParseGeoSiteCategories extracts all sorted lowercase category names from a v2fly/MetaCubeX geosite.dat file.
func ParseGeoSiteCategories(data []byte) []string {
	readVarint := func(buf []byte, i int) (uint64, int, bool) {
		var val uint64
		var shift uint
		for i < len(buf) {
			b := buf[i]
			i++
			val |= uint64(b&0x7f) << shift
			if b&0x80 == 0 {
				return val, i, true
			}
			shift += 7
			if shift >= 64 {
				return 0, i, false
			}
		}
		return 0, i, false
	}

	seen := make(map[string]bool, 1600)
	codes := make([]string, 0, 1600)
	i := 0
	n := len(data)
	for i < n {
		tag, next, ok := readVarint(data, i)
		if !ok {
			break
		}
		i = next
		field := tag >> 3
		wire := tag & 7
		if wire == 2 {
			ln, next2, ok2 := readVarint(data, i)
			if !ok2 || i+int(ln) > n {
				break
			}
			i = next2
			entry := data[i : i+int(ln)]
			i += int(ln)
			if field == 1 && len(entry) > 2 && entry[0] == 0x0a {
				cln, j, ok3 := readVarint(entry, 1)
				if ok3 && j+int(cln) <= len(entry) {
					code := strings.ToLower(strings.TrimSpace(string(entry[j : j+int(cln)])))
					if code != "" && !seen[code] {
						seen[code] = true
						codes = append(codes, code)
					}
				}
			}
		} else if wire == 0 {
			_, next2, ok2 := readVarint(data, i)
			if !ok2 {
				break
			}
			i = next2
		} else if wire == 1 {
			i += 8
		} else if wire == 5 {
			i += 4
		} else {
			break
		}
	}
	sort.Strings(codes)
	return codes
}

// GeoSiteCategories returns the total category count in local geosite.dat and filtered matches.
func (e *Engine) GeoSiteCategories(query string, limit int) (int, []string) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	p := filepath.Join(e.store.CoreDir(), "geosite.dat")
	info, err := os.Stat(p)
	if err != nil {
		return 0, nil
	}

	globalGeoSiteCache.mu.RLock()
	cached := globalGeoSiteCache.path == p &&
		globalGeoSiteCache.modTime.Equal(info.ModTime()) &&
		globalGeoSiteCache.size == info.Size() &&
		len(globalGeoSiteCache.codes) > 0
	var codes []string
	if cached {
		codes = globalGeoSiteCache.codes
	}
	globalGeoSiteCache.mu.RUnlock()

	if !cached {
		raw, err := os.ReadFile(p)
		if err != nil {
			return 0, nil
		}
		codes = ParseGeoSiteCategories(raw)
		globalGeoSiteCache.mu.Lock()
		globalGeoSiteCache.path = p
		globalGeoSiteCache.modTime = info.ModTime()
		globalGeoSiteCache.size = info.Size()
		globalGeoSiteCache.codes = codes
		globalGeoSiteCache.mu.Unlock()
	}

	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		// Return popular high-frequency categories first when query is empty
		popular := []string{
			"category-ai-!cn", "openai", "anthropic", "google", "github", "apple",
			"telegram", "youtube", "netflix", "disney", "tiktok", "twitter",
			"discord", "spotify", "steam", "reddit", "facebook", "instagram",
			"microsoft", "amazon", "cloudflare", "paypal", "nvidia", "bilibili",
			"category-games", "category-scholar-!cn", "category-ads-all", "cn", "gfw", "geolocation-!cn",
		}
		present := make(map[string]bool, len(codes))
		for _, c := range codes {
			present[c] = true
		}
		var out []string
		for _, pop := range popular {
			if present[pop] {
				out = append(out, pop)
			}
		}
		return len(codes), out
	}

	var prefixMatches, subMatches []string
	for _, c := range codes {
		if strings.HasPrefix(c, q) {
			prefixMatches = append(prefixMatches, c)
		} else if strings.Contains(c, q) {
			subMatches = append(subMatches, c)
		}
	}
	out := append(prefixMatches, subMatches...)
	if len(out) > limit {
		out = out[:limit]
	}
	return len(codes), out
}
