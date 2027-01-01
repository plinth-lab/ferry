package core

import (
	"os"
	"strings"

	"ferry/internal/config"
	"gopkg.in/yaml.v3"
)

// OfflineNodeItem describes a proxy node parsed directly from enabled profiles (no running kernel needed).
type OfflineNodeItem struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Delay        int    `json:"delay"`
	ProfileID    string `json:"profile_id,omitempty"`
	ProfileName  string `json:"profile_name,omitempty"`
	IsPrimarySub bool   `json:"is_primary_sub,omitempty"`
}

// OfflineGroupItem describes a proxy group parsed directly from merged profiles.
type OfflineGroupItem struct {
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	Now         string            `json:"now"`
	ResolvedNow string            `json:"resolved_now,omitempty"`
	Selectable  bool              `json:"selectable"`
	IsMain      bool              `json:"is_main,omitempty"`
	Nodes       []OfflineNodeItem `json:"nodes"`
}

// OfflinePreviewResult contains merged groups, ordered all-nodes list (primary sub first), and main outbound resolution.
type OfflinePreviewResult struct {
	DefaultGroup string             `json:"default_group"`
	MainNow      string             `json:"main_now"`
	MainResolved string             `json:"main_resolved"`
	AllNodes     []OfflineNodeItem  `json:"all_nodes"`
	Groups       []OfflineGroupItem `json:"groups"`
}

// OfflinePreview builds the merged profile view in memory without starting the Mihomo kernel,
// allowing clients to inspect and pre-select nodes even when VPN/proxy is turned off.
func (e *Engine) OfflinePreview() OfflinePreviewResult {
	st := e.store.Get()
	enabledIDs := EffectiveEnabledProfileIDs(st)
	profileByID := make(map[string]config.ProfileMeta, len(st.Profiles))
	for _, p := range st.Profiles {
		profileByID[p.ID] = p
	}

	var inputs []ProfileInput
	var selected map[string]string
	primaryProfileID := ""

	for idx, id := range enabledIDs {
		p, ok := profileByID[id]
		if !ok {
			continue
		}
		data, err := os.ReadFile(e.store.ProfilePath(p.File))
		if err != nil {
			continue
		}
		var ovData []byte
		if idx == 0 && strings.TrimSpace(p.OverrideFile) != "" {
			if ov, err := os.ReadFile(e.store.OverridePath(p.OverrideFile)); err == nil {
				ovData = ov
			}
		}
		inputs = append(inputs, ProfileInput{
			Meta:        p,
			Raw:         data,
			OverrideRaw: ovData,
		})
		if idx == 0 {
			selected = p.Selected
			primaryProfileID = p.ID
		}
	}

	if len(inputs) == 0 {
		return OfflinePreviewResult{
			AllNodes: []OfflineNodeItem{},
			Groups:   []OfflineGroupItem{},
		}
	}

	merged, nodePool, _, err := BuildRuntimeYAMLMultiWithTunOptions(inputs, st, 0, 0)
	if err != nil {
		return OfflinePreviewResult{
			AllNodes: []OfflineNodeItem{},
			Groups:   []OfflineGroupItem{},
		}
	}

	var doc map[string]any
	if err := yaml.Unmarshal(merged, &doc); err != nil || doc == nil {
		return OfflinePreviewResult{
			AllNodes: []OfflineNodeItem{},
			Groups:   []OfflineGroupItem{},
		}
	}

	defaultGroup, _ := resolveDocProxyTargets(doc, st.RoutingProxyGroup)

	// Index node metadata from nodePool (preserving primary-first order)
	nodeMetaByName := make(map[string]OfflineNodeItem, len(nodePool))
	allNodes := make([]OfflineNodeItem, 0, len(nodePool))
	for _, n := range nodePool {
		item := OfflineNodeItem{
			Name:         n.Name,
			Type:         n.Type,
			Delay:        0,
			ProfileID:    n.ProfileID,
			ProfileName:  n.ProfileName,
			IsPrimarySub: n.ProfileID == primaryProfileID,
		}
		nodeMetaByName[n.Name] = item
		allNodes = append(allNodes, item)
	}

	// Parse proxy-groups
	rawGroups, _ := doc["proxy-groups"].([]any)
	type rawG struct {
		name       string
		typ        string
		selectable bool
		members    []string
		now        string
	}
	parsed := make([]rawG, 0, len(rawGroups))
	byName := make(map[string]rawG, len(rawGroups))

	for _, item := range rawGroups {
		gm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		gn, _ := gm["name"].(string)
		if gn == "" || gn == "GLOBAL" {
			continue
		}
		gt, _ := gm["type"].(string)
		normType := normalizeGroupTypeLabel(gt)
		selectable := strings.EqualFold(gt, "select")
		rawMems, _ := gm["proxies"].([]any)
		mems := make([]string, 0, len(rawMems))
		for _, m := range rawMems {
			if s, ok := m.(string); ok && s != "" {
				mems = append(mems, s)
			}
		}
		now := ""
		if selected != nil {
			if cand := selected[gn]; cand != "" {
				for _, m := range mems {
					if m == cand {
						now = cand
						break
					}
				}
			}
		}
		if now == "" && len(mems) > 0 {
			now = mems[0]
		}
		rg := rawG{name: gn, typ: normType, selectable: selectable, members: mems, now: now}
		parsed = append(parsed, rg)
		byName[gn] = rg
	}

	// Recursive resolution helper
	resolveLeaf := func(start string) string {
		cur := start
		visited := make(map[string]bool, 8)
		for i := 0; i < 8; i++ {
			if cur == "" || visited[cur] {
				break
			}
			visited[cur] = true
			sub, ok := byName[cur]
			if !ok || sub.now == "" {
				break
			}
			cur = sub.now
		}
		return cur
	}

	groups := make([]OfflineGroupItem, 0, len(parsed))
	mainNow := ""
	mainResolved := ""

	for _, rg := range parsed {
		nodes := make([]OfflineNodeItem, 0, len(rg.members))
		for _, mn := range rg.members {
			if meta, ok := nodeMetaByName[mn]; ok {
				nodes = append(nodes, meta)
			} else if sub, ok := byName[mn]; ok {
				nodes = append(nodes, OfflineNodeItem{
					Name: mn,
					Type: sub.typ,
				})
			} else {
				typ := "Built-in"
				if mn == "DIRECT" {
					typ = "Direct"
				} else if mn == "REJECT" || mn == "REJECT-DROP" {
					typ = "Reject"
				}
				nodes = append(nodes, OfflineNodeItem{Name: mn, Type: typ})
			}
		}
		resNow := resolveLeaf(rg.now)
		isMain := rg.name == defaultGroup
		if isMain {
			mainNow = rg.now
			mainResolved = resNow
		}
		groups = append(groups, OfflineGroupItem{
			Name:        rg.name,
			Type:        rg.typ,
			Now:         rg.now,
			ResolvedNow: resNow,
			Selectable:  rg.selectable,
			IsMain:      isMain,
			Nodes:       nodes,
		})
	}

	return OfflinePreviewResult{
		DefaultGroup: defaultGroup,
		MainNow:      mainNow,
		MainResolved: mainResolved,
		AllNodes:     allNodes,
		Groups:       groups,
	}
}

func normalizeGroupTypeLabel(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "select":
		return "Selector"
	case "url-test":
		return "URLTest"
	case "fallback":
		return "Fallback"
	case "load-balance":
		return "LoadBalance"
	default:
		if t == "" {
			return "Selector"
		}
		return t
	}
}
