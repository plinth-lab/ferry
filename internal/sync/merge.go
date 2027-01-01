package sync

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ferry/internal/config"
)

const tombstoneTTLSeconds = 30 * 24 * 3600

// CaptureSnapshot extracts the syncable Config Spec layer from the local Store.
func CaptureSnapshot(st *config.Store) ConfigSnapshot {
	cfg := st.Get()
	enabledMap := make(map[string]bool)
	for _, id := range cfg.EnabledProfileIDs {
		enabledMap[id] = true
	}
	if cfg.ActiveProfileID != "" {
		enabledMap[cfg.ActiveProfileID] = true
	}

	profs := make([]SyncProfilePayload, 0, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		raw, _ := os.ReadFile(st.ProfilePath(p.File))
		sp := SyncProfilePayload{
			ID:        p.ID,
			Name:      p.Name,
			Type:      p.Type,
			URL:       p.URL,
			Prefix:    p.Prefix,
			UpdatedAt: p.UpdatedAt,
			Enabled:   enabledMap[p.ID],
			YAML:      string(raw),
		}
		if cfg.Sync.SyncSelectedNodes && len(p.Selected) > 0 {
			sp.Selected = make(map[string]string, len(p.Selected))
			for k, v := range p.Selected {
				sp.Selected[k] = v
			}
		}
		profs = append(profs, sp)
	}

	pinboards, pinnedItems := loadPinboardsFromStore(st)

	return ConfigSnapshot{
		SchemaVersion:     2,
		DeviceID:          cfg.Sync.DeviceID,
		DeviceName:        cfg.Sync.DeviceName,
		UpdatedAt:         time.Now().Unix(),
		Mode:              cfg.Mode,
		RoutingPreset:     cfg.RoutingPreset,
		AdBlockEnabled:    cfg.AdBlockEnabled,
		AutoRegionGroups:  cfg.AutoRegionGroups,
		HostsEnabled:      cfg.HostsEnabled,
		Hosts:             cloneMap(cfg.Hosts),
		HostsProfiles:     cloneHostsProfiles(cfg.HostsProfiles),
		Tunnel:            cloneTunnelConfig(cfg.Tunnel),
		ActiveProfileID:   cfg.ActiveProfileID,
		EnabledProfileIDs: append([]string(nil), cfg.EnabledProfileIDs...),
		Profiles:          profs,
		CustomRoutes:      append([]config.RouteRule(nil), cfg.CustomRoutes...),
		CustomGroups:      append([]config.CustomGroup(nil), cfg.CustomGroups...),
		ServiceRoutes:     cloneMap(cfg.ServiceRoutes),
		Pinboards:         pinboards,
		PinnedItems:       pinnedItems,
		Tombstones:        map[string]int64{},
	}
}

// ThreeWayMerge performs field-level 3-way merge with Tombstones (soft deletes) for Unified mode.
func ThreeWayMerge(base *ConfigSnapshot, local, remote ConfigSnapshot) ConfigSnapshot {
	now := time.Now().Unix()
	out := remote
	out.UpdatedAt = now
	out.DeviceID = local.DeviceID
	out.DeviceName = local.DeviceName

	// 1. Collect & prune tombstones (30-day TTL)
	tombstones := make(map[string]int64)
	addTomb := func(k string, ts int64) {
		if now-ts > tombstoneTTLSeconds {
			return
		}
		if prev, ok := tombstones[k]; !ok || ts > prev {
			tombstones[k] = ts
		}
	}
	for k, ts := range remote.Tombstones {
		addTomb(k, ts)
	}
	for k, ts := range local.Tombstones {
		addTomb(k, ts)
	}

	// Detect items deleted locally or remotely relative to base
	baseProfs := map[string]bool{}
	baseRules := map[string]bool{}
	baseGroups := map[string]bool{}
	if base != nil {
		for _, p := range base.Profiles {
			baseProfs[p.ID] = true
		}
		for _, r := range base.CustomRoutes {
			baseRules[r.ID] = true
		}
		for _, g := range base.CustomGroups {
			baseGroups[g.ID] = true
		}
	}

	localProfSet := map[string]SyncProfilePayload{}
	for _, p := range local.Profiles {
		localProfSet[p.ID] = p
	}
	remoteProfSet := map[string]SyncProfilePayload{}
	for _, p := range remote.Profiles {
		remoteProfSet[p.ID] = p
	}
	for id := range baseProfs {
		if _, ok := localProfSet[id]; !ok {
			addTomb("profile:"+id, now)
		}
		if _, ok := remoteProfSet[id]; !ok {
			addTomb("profile:"+id, remote.UpdatedAt)
		}
	}

	localRuleSet := map[string]config.RouteRule{}
	for _, r := range local.CustomRoutes {
		localRuleSet[r.ID] = r
	}
	remoteRuleSet := map[string]config.RouteRule{}
	for _, r := range remote.CustomRoutes {
		remoteRuleSet[r.ID] = r
	}
	for id := range baseRules {
		if _, ok := localRuleSet[id]; !ok {
			addTomb("rule:"+id, now)
		}
		if _, ok := remoteRuleSet[id]; !ok {
			addTomb("rule:"+id, remote.UpdatedAt)
		}
	}

	localGroupSet := map[string]config.CustomGroup{}
	for _, g := range local.CustomGroups {
		localGroupSet[g.ID] = g
	}
	remoteGroupSet := map[string]config.CustomGroup{}
	for _, g := range remote.CustomGroups {
		remoteGroupSet[g.ID] = g
	}
	for id := range baseGroups {
		if _, ok := localGroupSet[id]; !ok {
			addTomb("group:"+id, now)
		}
		if _, ok := remoteGroupSet[id]; !ok {
			addTomb("group:"+id, remote.UpdatedAt)
		}
	}

	// 2. Merge Profiles (skip tombstoned unless recreated newer; prefer newer UpdatedAt)
	mergedProfs := make([]SyncProfilePayload, 0, len(remote.Profiles)+len(local.Profiles))
	seenProf := map[string]int{}
	for _, rp := range remote.Profiles {
		if ts, dead := tombstones["profile:"+rp.ID]; dead && ts >= rp.UpdatedAt {
			continue
		}
		seenProf[rp.ID] = len(mergedProfs)
		mergedProfs = append(mergedProfs, rp)
	}
	for _, lp := range local.Profiles {
		if ts, dead := tombstones["profile:"+lp.ID]; dead && ts >= lp.UpdatedAt {
			continue
		}
		if idx, ok := seenProf[lp.ID]; ok {
			if lp.UpdatedAt > mergedProfs[idx].UpdatedAt {
				mergedProfs[idx] = lp
			}
		} else {
			seenProf[lp.ID] = len(mergedProfs)
			mergedProfs = append(mergedProfs, lp)
		}
	}
	out.Profiles = mergedProfs
	out.EnabledProfileIDs = nil
	for _, p := range mergedProfs {
		if p.Enabled {
			out.EnabledProfileIDs = append(out.EnabledProfileIDs, p.ID)
		}
	}
	if _, ok := seenProf[local.ActiveProfileID]; ok && (base == nil || local.ActiveProfileID != base.ActiveProfileID) {
		out.ActiveProfileID = local.ActiveProfileID
	} else if _, ok := seenProf[remote.ActiveProfileID]; ok {
		out.ActiveProfileID = remote.ActiveProfileID
	} else if len(mergedProfs) > 0 {
		out.ActiveProfileID = mergedProfs[0].ID
	}

	// 3. Merge CustomRoutes (keep both local-added and remote-added, skip tombstoned)
	mergedRules := make([]config.RouteRule, 0, len(remote.CustomRoutes)+len(local.CustomRoutes))
	seenRule := map[string]int{}
	for _, rr := range remote.CustomRoutes {
		if _, dead := tombstones["rule:"+rr.ID]; dead {
			continue
		}
		seenRule[rr.ID] = len(mergedRules)
		mergedRules = append(mergedRules, rr)
	}
	for _, lr := range local.CustomRoutes {
		if _, dead := tombstones["rule:"+lr.ID]; dead {
			continue
		}
		if idx, ok := seenRule[lr.ID]; ok {
			// If local changed vs base while remote did not, take local
			if base != nil {
				bRule, bOk := findRule(base.CustomRoutes, lr.ID)
				if bOk && rulesEqual(bRule, mergedRules[idx]) && !rulesEqual(bRule, lr) {
					mergedRules[idx] = lr
				}
			}
		} else {
			seenRule[lr.ID] = len(mergedRules)
			mergedRules = append(mergedRules, lr)
		}
	}
	out.CustomRoutes = mergedRules

	// 4. Merge CustomGroups
	mergedGroups := make([]config.CustomGroup, 0, len(remote.CustomGroups)+len(local.CustomGroups))
	seenGroup := map[string]int{}
	for _, rg := range remote.CustomGroups {
		if _, dead := tombstones["group:"+rg.ID]; dead {
			continue
		}
		seenGroup[rg.ID] = len(mergedGroups)
		mergedGroups = append(mergedGroups, rg)
	}
	for _, lg := range local.CustomGroups {
		if _, dead := tombstones["group:"+lg.ID]; dead {
			continue
		}
		if _, ok := seenGroup[lg.ID]; !ok {
			seenGroup[lg.ID] = len(mergedGroups)
			mergedGroups = append(mergedGroups, lg)
		}
	}
	out.CustomGroups = mergedGroups

	// 5. Merge ServiceRoutes & Hosts (union, local wins if changed from base)
	out.ServiceRoutes = mergeStringMap3Way(baseMap(base, true), local.ServiceRoutes, remote.ServiceRoutes)
	out.Hosts = mergeStringMap3Way(baseMap(base, false), local.Hosts, remote.Hosts)
	out.HostsProfiles = mergeHostsProfiles3Way(base, local.HostsProfiles, remote.HostsProfiles, tombstones, addTomb, now)
	out.Tunnel = mergeTunnelConfig3Way(base, local.Tunnel, remote.Tunnel, tombstones, addTomb, now)

	// Scalar toggles: if local diverged from base while remote matched base, keep local
	if base != nil {
		if local.AdBlockEnabled != base.AdBlockEnabled && remote.AdBlockEnabled == base.AdBlockEnabled {
			out.AdBlockEnabled = local.AdBlockEnabled
		}
		if local.AutoRegionGroups != base.AutoRegionGroups && remote.AutoRegionGroups == base.AutoRegionGroups {
			out.AutoRegionGroups = local.AutoRegionGroups
		}
		if local.RoutingPreset != base.RoutingPreset && remote.RoutingPreset == base.RoutingPreset {
			out.RoutingPreset = local.RoutingPreset
		}
		if local.Mode != base.Mode && remote.Mode == base.Mode {
			out.Mode = local.Mode
		}
		if local.HostsEnabled != base.HostsEnabled && remote.HostsEnabled == base.HostsEnabled {
			out.HostsEnabled = local.HostsEnabled
		}
	}

	// 6. Merge Paste-style Pinboards & Pinned snippet cards (3-way with tombstones)
	out.Pinboards, out.PinnedItems = mergePinboards3Way(base, local, remote, tombstones, addTomb, now)

	out.Tombstones = tombstones
	return out
}

func baseMap(base *ConfigSnapshot, service bool) map[string]string {
	if base == nil {
		return nil
	}
	if service {
		return base.ServiceRoutes
	}
	return base.Hosts
}

func mergeStringMap3Way(base, local, remote map[string]string) map[string]string {
	keys := map[string]bool{}
	for k := range base {
		keys[k] = true
	}
	for k := range local {
		keys[k] = true
	}
	for k := range remote {
		keys[k] = true
	}
	out := make(map[string]string)
	for k := range keys {
		bv, bOk := base[k]
		lv, lOk := local[k]
		rv, rOk := remote[k]
		if lOk && rOk {
			if bOk && rv == bv && lv != bv {
				out[k] = lv
			} else {
				out[k] = rv
			}
		} else if lOk && !rOk {
			if !bOk { // added locally
				out[k] = lv
			}
		} else if rOk && !lOk {
			if !bOk { // added remotely
				out[k] = rv
			}
		}
	}
	return out
}

func findRule(list []config.RouteRule, id string) (config.RouteRule, bool) {
	for _, r := range list {
		if r.ID == id {
			return r, true
		}
	}
	return config.RouteRule{}, false
}

func rulesEqual(a, b config.RouteRule) bool {
	return a.Enabled == b.Enabled && a.Type == b.Type && a.Value == b.Value && a.Target == b.Target && a.Note == b.Note
}

// ComputeDiffPreview compares an incoming remote snapshot against local snapshot.
func ComputeDiffPreview(sourceID, sourceName string, local, remote ConfigSnapshot) PullPreview {
	rProfIDs := map[string]bool{}
	rProfURLs := map[string]bool{}
	for _, p := range remote.Profiles {
		rProfIDs[p.ID] = true
		if u := strings.TrimSpace(p.URL); u != "" {
			rProfURLs[u] = true
		}
	}
	localOnlyProfs := 0
	for _, lp := range local.Profiles {
		if !rProfIDs[lp.ID] && (lp.URL == "" || !rProfURLs[strings.TrimSpace(lp.URL)]) {
			localOnlyProfs++
		}
	}

	rRuleKeys := map[string]bool{}
	for _, r := range remote.CustomRoutes {
		rRuleKeys[r.ID] = true
		rRuleKeys[strings.ToUpper(r.Type)+"|"+strings.ToLower(strings.TrimSpace(r.Value))] = true
	}
	localOnlyRules := 0
	for _, lr := range local.CustomRoutes {
		k := strings.ToUpper(lr.Type) + "|" + strings.ToLower(strings.TrimSpace(lr.Value))
		if !rRuleKeys[lr.ID] && !rRuleKeys[k] {
			localOnlyRules++
		}
	}

	rGroupKeys := map[string]bool{}
	for _, g := range remote.CustomGroups {
		rGroupKeys[g.ID] = true
		rGroupKeys[strings.ToLower(strings.TrimSpace(g.Name))] = true
	}
	localOnlyGroups := 0
	for _, lg := range local.CustomGroups {
		if !rGroupKeys[lg.ID] && !rGroupKeys[strings.ToLower(strings.TrimSpace(lg.Name))] {
			localOnlyGroups++
		}
	}

	rBoardIDs := map[string]bool{}
	for _, b := range remote.Pinboards {
		rBoardIDs[b.ID] = true
	}
	localOnlyPinboards := 0
	for _, lb := range local.Pinboards {
		if !rBoardIDs[lb.ID] {
			localOnlyPinboards++
		}
	}

	return PullPreview{
		SourceID:           sourceID,
		SourceName:         sourceName,
		RemoteProfiles:     len(remote.Profiles),
		RemoteRules:        len(remote.CustomRoutes),
		RemoteGroups:       len(remote.CustomGroups),
		RemoteServices:     len(remote.ServiceRoutes),
		LocalProfiles:      len(local.Profiles),
		LocalRules:         len(local.CustomRoutes),
		LocalGroups:        len(local.CustomGroups),
		LocalOnlyProfs:     localOnlyProfs,
		LocalOnlyRules:     localOnlyRules,
		LocalOnlyGroups:    localOnlyGroups,
		RemotePinboards:    len(remote.Pinboards),
		RemotePinned:       len(remote.PinnedItems),
		LocalPinboards:     len(local.Pinboards),
		LocalPinned:        len(local.PinnedItems),
		LocalOnlyPinboards: localOnlyPinboards,
	}
}

// SavePreSyncBackup saves a local safety snapshot before overwriting/merging, keeping the newest 5 files.
func SavePreSyncBackup(st *config.Store) (string, error) {
	if err := os.MkdirAll(st.BackupsDir(), 0o755); err != nil {
		return "", err
	}
	snap := CaptureSnapshot(st)
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("pre-sync-%s.json", time.Now().Format("20060102-150405"))
	full := filepath.Join(st.BackupsDir(), name)
	if err := os.WriteFile(full, raw, 0o600); err != nil {
		return "", err
	}
	pruneBackups(st.BackupsDir(), 5)
	return name, nil
}

func pruneBackups(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "pre-sync-") && strings.HasSuffix(e.Name(), ".json") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	for len(files) > keep {
		_ = os.Remove(filepath.Join(dir, files[0]))
		files = files[1:]
	}
}

// ListBackups returns available local pre-sync backups sorted newest first.
func ListBackups(st *config.Store) []BackupInfo {
	entries, err := os.ReadDir(st.BackupsDir())
	if err != nil {
		return nil
	}
	var out []BackupInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		bi := BackupInfo{
			Name:      e.Name(),
			CreatedAt: info.ModTime().Unix(),
			Size:      info.Size(),
		}
		if raw, err := os.ReadFile(filepath.Join(st.BackupsDir(), e.Name())); err == nil {
			var snap ConfigSnapshot
			if json.Unmarshal(raw, &snap) == nil {
				bi.Profiles = len(snap.Profiles)
				bi.Rules = len(snap.CustomRoutes)
				bi.Groups = len(snap.CustomGroups)
			}
		}
		out = append(out, bi)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// ApplySnapshot writes a snapshot into the local Store using strategy: "overwrite", "merge", "profiles_only", "rules_only".
func ApplySnapshot(st *config.Store, snap ConfigSnapshot, strategy string) error {
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	if strategy == "" {
		strategy = "merge"
	}

	writeProfiles := strategy == "overwrite" || strategy == "merge" || strategy == "profiles_only"
	writeRules := strategy == "overwrite" || strategy == "merge" || strategy == "rules_only"
	writePinboards := strategy == "overwrite" || strategy == "merge" || strategy == "pinboards_only"

	var incomingMetas []config.ProfileMeta
	incomingEnabled := map[string]bool{}
	if writeProfiles {
		for _, p := range snap.Profiles {
			if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.YAML) == "" {
				continue
			}
			fileName := p.ID + ".yaml"
			if err := os.WriteFile(st.ProfilePath(fileName), []byte(p.YAML), 0o600); err != nil {
				return fmt.Errorf("写入订阅 %s 失败: %w", p.Name, err)
			}
			ptype := p.Type
			if ptype != "remote" && ptype != "local" {
				if strings.TrimSpace(p.URL) != "" {
					ptype = "remote"
				} else {
					ptype = "local"
				}
			}
			incomingMetas = append(incomingMetas, config.ProfileMeta{
				ID:        p.ID,
				Name:      p.Name,
				Type:      ptype,
				URL:       p.URL,
				Prefix:    p.Prefix,
				File:      fileName,
				UpdatedAt: p.UpdatedAt,
				Selected:  cloneMap(p.Selected),
			})
			if p.Enabled {
				incomingEnabled[p.ID] = true
			}
		}
	}

	_, err := st.Update(func(cfg *config.Settings) error {
		if strategy == "overwrite" {
			if snap.Mode != "" {
				cfg.Mode = snap.Mode
			}
			if snap.RoutingPreset != "" {
				cfg.RoutingPreset = snap.RoutingPreset
			}
			cfg.AdBlockEnabled = snap.AdBlockEnabled
			cfg.AutoRegionGroups = snap.AutoRegionGroups
			cfg.HostsEnabled = snap.HostsEnabled
			cfg.Hosts = cloneMap(snap.Hosts)
			if snap.HostsProfiles != nil {
				cfg.HostsProfiles = cloneHostsProfiles(snap.HostsProfiles)
				config.SyncHostsFromProfiles(cfg)
			} else if len(snap.Hosts) == 0 {
				cfg.HostsProfiles = nil
			}
			if snap.Tunnel != nil {
				applyTunnelSnapshot(&cfg.Tunnel, *snap.Tunnel, true)
			}
			cfg.CustomRoutes = append([]config.RouteRule(nil), snap.CustomRoutes...)
			cfg.CustomGroups = append([]config.CustomGroup(nil), snap.CustomGroups...)
			cfg.ServiceRoutes = cloneMap(snap.ServiceRoutes)
			if len(incomingMetas) > 0 {
				// Preserve local node selections unless SyncSelectedNodes is explicitly enabled
				if !cfg.Sync.SyncSelectedNodes {
					oldSel := map[string]map[string]string{}
					for _, op := range cfg.Profiles {
						oldSel[op.ID] = op.Selected
					}
					for i := range incomingMetas {
						if s, ok := oldSel[incomingMetas[i].ID]; ok {
							incomingMetas[i].Selected = s
						}
					}
				}
				cfg.Profiles = incomingMetas
				var eIDs []string
				for _, m := range incomingMetas {
					if incomingEnabled[m.ID] {
						eIDs = append(eIDs, m.ID)
					}
				}
				if len(eIDs) == 0 {
					eIDs = []string{incomingMetas[0].ID}
				}
				cfg.EnabledProfileIDs = eIDs
				if snap.ActiveProfileID != "" {
					cfg.ActiveProfileID = snap.ActiveProfileID
				} else {
					cfg.ActiveProfileID = eIDs[0]
				}
			}
			return nil
		}

		// Merge / Partial strategies
		if writeProfiles && len(incomingMetas) > 0 {
			existingEnabled := map[string]bool{}
			for _, id := range cfg.EnabledProfileIDs {
				existingEnabled[id] = true
			}
			if cfg.ActiveProfileID != "" {
				existingEnabled[cfg.ActiveProfileID] = true
			}
			merged := append([]config.ProfileMeta(nil), cfg.Profiles...)
			for _, inc := range incomingMetas {
				matched := -1
				for i, lp := range merged {
					if lp.ID == inc.ID || (inc.URL != "" && strings.TrimSpace(lp.URL) == strings.TrimSpace(inc.URL)) {
						matched = i
						break
					}
				}
				if matched >= 0 {
					if !cfg.Sync.SyncSelectedNodes || len(inc.Selected) == 0 {
						inc.Selected = merged[matched].Selected
					}
					oldID := merged[matched].ID
					merged[matched] = inc
					if incomingEnabled[inc.ID] || existingEnabled[oldID] {
						existingEnabled[inc.ID] = true
					}
				} else {
					merged = append(merged, inc)
					if incomingEnabled[inc.ID] {
						existingEnabled[inc.ID] = true
					}
				}
			}
			cfg.Profiles = merged
			var nextEnabled []string
			for _, p := range merged {
				if existingEnabled[p.ID] {
					nextEnabled = append(nextEnabled, p.ID)
				}
			}
			if len(nextEnabled) == 0 && len(merged) > 0 {
				nextEnabled = []string{merged[0].ID}
			}
			cfg.EnabledProfileIDs = nextEnabled
			if cfg.ActiveProfileID == "" && len(nextEnabled) > 0 {
				cfg.ActiveProfileID = nextEnabled[0]
			}
		}

		if writeRules {
			if snap.RoutingPreset != "" && strategy == "merge" {
				cfg.RoutingPreset = snap.RoutingPreset
			}
			cfg.AdBlockEnabled = snap.AdBlockEnabled
			cfg.AutoRegionGroups = snap.AutoRegionGroups
			cfg.HostsEnabled = snap.HostsEnabled

			mergedRoutes := append([]config.RouteRule(nil), cfg.CustomRoutes...)
			for _, ir := range snap.CustomRoutes {
				iKey := strings.ToUpper(ir.Type) + "|" + strings.ToLower(strings.TrimSpace(ir.Value))
				matched := -1
				for i, lr := range mergedRoutes {
					lKey := strings.ToUpper(lr.Type) + "|" + strings.ToLower(strings.TrimSpace(lr.Value))
					if lr.ID == ir.ID || lKey == iKey {
						matched = i
						break
					}
				}
				if matched >= 0 {
					mergedRoutes[matched] = ir
				} else {
					mergedRoutes = append(mergedRoutes, ir)
				}
			}
			cfg.CustomRoutes = mergedRoutes

			mergedGroups := append([]config.CustomGroup(nil), cfg.CustomGroups...)
			for _, ig := range snap.CustomGroups {
				matched := -1
				for i, lg := range mergedGroups {
					if lg.ID == ig.ID || strings.EqualFold(strings.TrimSpace(lg.Name), strings.TrimSpace(ig.Name)) {
						matched = i
						break
					}
				}
				if matched >= 0 {
					mergedGroups[matched] = ig
				} else {
					mergedGroups = append(mergedGroups, ig)
				}
			}
			cfg.CustomGroups = mergedGroups

			if cfg.ServiceRoutes == nil {
				cfg.ServiceRoutes = map[string]string{}
			}
			for k, v := range snap.ServiceRoutes {
				cfg.ServiceRoutes[k] = v
			}
			if cfg.Hosts == nil && len(snap.Hosts) > 0 {
				cfg.Hosts = map[string]string{}
			}
			for k, v := range snap.Hosts {
				cfg.Hosts[k] = v
			}
			if len(snap.HostsProfiles) > 0 {
				byID := make(map[string]int, len(cfg.HostsProfiles))
				for i, hp := range cfg.HostsProfiles {
					byID[hp.ID] = i
				}
				for _, nhp := range snap.HostsProfiles {
					cp := nhp
					cp.Entries = cloneMap(nhp.Entries)
					if idx, ok := byID[nhp.ID]; ok {
						cfg.HostsProfiles[idx] = cp
					} else {
						byID[nhp.ID] = len(cfg.HostsProfiles)
						cfg.HostsProfiles = append(cfg.HostsProfiles, cp)
					}
				}
				config.SyncHostsFromProfiles(cfg)
			}
			if snap.Tunnel != nil {
				applyTunnelSnapshot(&cfg.Tunnel, *snap.Tunnel, false)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if writePinboards {
		if perr := applyPinboardsToStore(st, snap.Pinboards, snap.PinnedItems, strategy == "overwrite"); perr != nil {
			return perr
		}
	}
	return nil
}

func cloneMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}


func cloneHostsProfiles(in []config.HostsProfile) []config.HostsProfile {
	if len(in) == 0 {
		return nil
	}
	out := make([]config.HostsProfile, len(in))
	for i, hp := range in {
		cp := hp
		cp.Entries = cloneMap(hp.Entries)
		out[i] = cp
	}
	return out
}

func mergeHostsProfiles3Way(
	base *ConfigSnapshot,
	local, remote []config.HostsProfile,
	tombstones map[string]int64,
	addTomb func(string, int64),
	now int64,
) []config.HostsProfile {
	if len(local) == 0 && len(remote) == 0 {
		return nil
	}
	baseByID := map[string]config.HostsProfile{}
	if base != nil {
		for _, hp := range base.HostsProfiles {
			baseByID[hp.ID] = hp
		}
	}
	localByID := map[string]config.HostsProfile{}
	for _, hp := range local {
		localByID[hp.ID] = hp
	}
	remoteByID := map[string]config.HostsProfile{}
	for _, hp := range remote {
		remoteByID[hp.ID] = hp
	}
	for id := range baseByID {
		if _, ok := localByID[id]; !ok {
			addTomb("hosts_profile:"+id, now)
		}
		if _, ok := remoteByID[id]; !ok {
			addTomb("hosts_profile:"+id, now)
		}
	}
	seen := map[string]bool{}
	var out []config.HostsProfile
	pick := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		if _, dead := tombstones["hosts_profile:"+id]; dead {
			return
		}
		l, lOk := localByID[id]
		r, rOk := remoteByID[id]
		if lOk && rOk {
			chosen := r
			if l.UpdatedAt > r.UpdatedAt {
				chosen = l
			}
			chosen.Entries = cloneMap(chosen.Entries)
			out = append(out, chosen)
		} else if lOk {
			cp := l
			cp.Entries = cloneMap(l.Entries)
			out = append(out, cp)
		} else if rOk {
			cp := r
			cp.Entries = cloneMap(r.Entries)
			out = append(out, cp)
		}
	}
	for _, hp := range remote {
		pick(hp.ID)
	}
	for _, hp := range local {
		pick(hp.ID)
	}
	return out
}


// cloneTunnelConfig produces a sanitized, device-safe cloud snapshot of TunnelConfig.
// Security (P1-12): Enabled and Token remain strictly device-local so cloud sync never
// auto-exposes local services on another machine or replicates shared relay secrets.
func cloneTunnelConfig(in config.TunnelConfig) *config.TunnelConfig {
	if in.ServerAddr == "" && in.BaseDomain == "" && len(in.Rules) == 0 {
		return nil
	}
	cp := config.TunnelConfig{
		Enabled:            false,
		ServerAddr:         in.ServerAddr,
		Token:              "",
		UseTLS:             in.UseTLS,
		InsecureSkipVerify: in.InsecureSkipVerify,
		ServerName:         in.ServerName,
		BaseDomain:         in.BaseDomain,
		Rules:              make([]config.TunnelRule, 0, len(in.Rules)),
	}
	for _, r := range in.Rules {
		cp.Rules = append(cp.Rules, r)
	}
	return &cp
}

// applyTunnelSnapshot safely merges or overwrites tunnel rules without ever panicking on empty snapshots,
// keeping local Enabled/Token device-local and defaulting newly imported rules to Enabled=false.
func applyTunnelSnapshot(dst *config.TunnelConfig, incoming config.TunnelConfig, overwrite bool) {
	if dst == nil {
		return
	}
	if incoming.ServerAddr != "" && (overwrite || dst.ServerAddr == "") {
		dst.ServerAddr = incoming.ServerAddr
		dst.UseTLS = incoming.UseTLS
		dst.InsecureSkipVerify = incoming.InsecureSkipVerify
		dst.ServerName = incoming.ServerName
		dst.BaseDomain = incoming.BaseDomain
	} else if incoming.BaseDomain != "" && dst.BaseDomain == "" {
		dst.BaseDomain = incoming.BaseDomain
	}

	existingByID := make(map[string]config.TunnelRule, len(dst.Rules))
	for _, r := range dst.Rules {
		existingByID[r.ID] = r
	}

	if overwrite {
		next := make([]config.TunnelRule, 0, len(incoming.Rules))
		for _, nr := range incoming.Rules {
			if prev, exists := existingByID[nr.ID]; exists {
				// Preserve local enablement & non-loopback approval if destination did not change
				if prev.LocalAddr == nr.LocalAddr {
					nr.Enabled = prev.Enabled
					nr.AllowNonLoopback = prev.AllowNonLoopback
				} else {
					nr.Enabled = false
					nr.AllowNonLoopback = false
				}
			} else {
				// Newly synced rule on another machine starts disabled until locally reviewed
				nr.Enabled = false
				nr.AllowNonLoopback = false
			}
			next = append(next, nr)
		}
		dst.Rules = next
		return
	}

	// Merge mode: update matching rules, append new rules disabled by default
	idxByID := make(map[string]int, len(dst.Rules))
	for i, r := range dst.Rules {
		idxByID[r.ID] = i
	}
	for _, nr := range incoming.Rules {
		if idx, exists := idxByID[nr.ID]; exists {
			prev := dst.Rules[idx]
			if prev.LocalAddr == nr.LocalAddr {
				nr.Enabled = prev.Enabled
				nr.AllowNonLoopback = prev.AllowNonLoopback
			} else {
				nr.Enabled = false
				nr.AllowNonLoopback = false
			}
			dst.Rules[idx] = nr
		} else {
			nr.Enabled = false
			nr.AllowNonLoopback = false
			idxByID[nr.ID] = len(dst.Rules)
			dst.Rules = append(dst.Rules, nr)
		}
	}
}

func mergeTunnelConfig3Way(
	base *ConfigSnapshot,
	local, remote *config.TunnelConfig,
	tombstones map[string]int64,
	addTomb func(string, int64),
	now int64,
) *config.TunnelConfig {
	if local == nil && remote == nil {
		return nil
	}
	var out config.TunnelConfig
	if remote != nil {
		out = *remote
	} else if local != nil {
		out = *local
	}
	var baseCfg *config.TunnelConfig
	if base != nil {
		baseCfg = base.Tunnel
	}
	if local != nil && remote != nil && baseCfg != nil {
		if local.ServerAddr != baseCfg.ServerAddr && remote.ServerAddr == baseCfg.ServerAddr {
			out.ServerAddr = local.ServerAddr
		}
		if local.Token != baseCfg.Token && remote.Token == baseCfg.Token {
			out.Token = local.Token
		}
		if local.UseTLS != baseCfg.UseTLS && remote.UseTLS == baseCfg.UseTLS {
			out.UseTLS = local.UseTLS
		}
		if local.InsecureSkipVerify != baseCfg.InsecureSkipVerify && remote.InsecureSkipVerify == baseCfg.InsecureSkipVerify {
			out.InsecureSkipVerify = local.InsecureSkipVerify
		}
		if local.ServerName != baseCfg.ServerName && remote.ServerName == baseCfg.ServerName {
			out.ServerName = local.ServerName
		}
		if local.BaseDomain != baseCfg.BaseDomain && remote.BaseDomain == baseCfg.BaseDomain {
			out.BaseDomain = local.BaseDomain
		}
		if local.Enabled != baseCfg.Enabled && remote.Enabled == baseCfg.Enabled {
			out.Enabled = local.Enabled
		}
	}

	baseRules := map[string]config.TunnelRule{}
	if baseCfg != nil {
		for _, r := range baseCfg.Rules {
			baseRules[r.ID] = r
		}
	}
	localRules := map[string]config.TunnelRule{}
	if local != nil {
		for _, r := range local.Rules {
			localRules[r.ID] = r
		}
	}
	remoteRules := map[string]config.TunnelRule{}
	if remote != nil {
		for _, r := range remote.Rules {
			remoteRules[r.ID] = r
		}
	}
	for id := range baseRules {
		if _, ok := localRules[id]; !ok {
			addTomb("tunnel_rule:"+id, now)
		}
		if _, ok := remoteRules[id]; !ok {
			addTomb("tunnel_rule:"+id, now)
		}
	}
	seen := map[string]bool{}
	var mergedRules []config.TunnelRule
	pick := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		if _, dead := tombstones["tunnel_rule:"+id]; dead {
			return
		}
		l, lOk := localRules[id]
		r, rOk := remoteRules[id]
		if lOk && rOk {
			if l.UpdatedAt > r.UpdatedAt {
				mergedRules = append(mergedRules, l)
			} else {
				mergedRules = append(mergedRules, r)
			}
		} else if lOk {
			mergedRules = append(mergedRules, l)
		} else if rOk {
			mergedRules = append(mergedRules, r)
		}
	}
	if remote != nil {
		for _, r := range remote.Rules {
			pick(r.ID)
		}
	}
	if local != nil {
		for _, r := range local.Rules {
			pick(r.ID)
		}
	}
	out.Enabled = false
	out.Token = ""
	out.Rules = mergedRules
	return &out
}
