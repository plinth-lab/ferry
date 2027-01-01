package core

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"ferry/internal/config"
)

// ProfileInput bundles a profile's metadata with its raw YAML and optional legacy override YAML.
type ProfileInput struct {
	Meta        config.ProfileMeta
	Raw         []byte
	OverrideRaw []byte
}

// NodeInfo describes a concrete proxy node available in the merged multi-subscription pool.
type NodeInfo struct {
	Name         string `json:"name"`
	OriginalName string `json:"original_name"`
	Type         string `json:"type"`
	ProfileID    string `json:"profile_id"`
	ProfileName  string `json:"profile_name"`
}

type regionBucket struct {
	Label string
	Re    *regexp.Regexp
}

var standardRegionBuckets = []regionBucket{
	{Label: "🇭🇰 香港", Re: regexp.MustCompile(`(?i)香港|🇭🇰|\bHK\b|Hong\s?Kong`)},
	{Label: "🇨🇳 台湾", Re: regexp.MustCompile(`(?i)台湾|台灣|🇹🇼|\bTW\b|Taiwan|Taipei`)},
	{Label: "🇯🇵 日本", Re: regexp.MustCompile(`(?i)日本|🇯🇵|\bJP\b|Japan|Tokyo|Osaka`)},
	{Label: "🇸🇬 新加坡", Re: regexp.MustCompile(`(?i)新加坡|狮城|獅城|🇸🇬|\bSG\b|Singapore`)},
	{Label: "🇺🇲 美国", Re: regexp.MustCompile(`(?i)美国|美國|🇺🇸|🇺🇲|\bUS\b|\bUSA\b|United\s?States|America|Los\s?Angeles|San\s?Jose|Seattle|Silicon`)},
	{Label: "🇰🇷 韩国", Re: regexp.MustCompile(`(?i)韩国|韓國|🇰🇷|\bKR\b|Korea|Seoul`)},
	{Label: "🇬🇧 英国", Re: regexp.MustCompile(`(?i)英国|英國|🇬🇧|\bUK\b|Britain|London`)},
	{Label: "🇩🇪 德国", Re: regexp.MustCompile(`(?i)德国|德國|🇩🇪|\bDE\b|Germany|Frankfurt`)},
}

// EffectiveEnabledProfileIDs resolves the ordered list of enabled profile IDs
// (primary ActiveProfileID always first, followed by any additional enabled profiles).
func EffectiveEnabledProfileIDs(st config.Settings) []string {
	exists := make(map[string]bool, len(st.Profiles))
	for _, p := range st.Profiles {
		exists[p.ID] = true
	}
	seen := make(map[string]bool)
	var out []string
	if st.ActiveProfileID != "" && exists[st.ActiveProfileID] {
		out = append(out, st.ActiveProfileID)
		seen[st.ActiveProfileID] = true
	}
	for _, id := range st.EnabledProfileIDs {
		if id != "" && exists[id] && !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out
}

func profileShortPrefix(meta config.ProfileMeta) string {
	if p := strings.TrimSpace(meta.Prefix); p != "" {
		return p
	}
	name := strings.TrimSpace(meta.Name)
	name = strings.TrimSuffix(name, ".yaml")
	name = strings.TrimSuffix(name, ".yml")
	if name == "" {
		name = meta.ID
	}
	runes := []rune(name)
	if len(runes) > 16 {
		name = string(runes[:16])
	}
	return name
}

func cloneMapShallow(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func compilePattern(raw string) func(string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if re, err := regexp.Compile("(?i)" + raw); err == nil {
		return func(s string) bool { return re.MatchString(s) }
	}
	parts := strings.Split(raw, "|")
	var tokens []string
	for _, p := range parts {
		if t := strings.ToLower(strings.TrimSpace(p)); t != "" {
			tokens = append(tokens, t)
		}
	}
	if len(tokens) == 0 {
		return nil
	}
	return func(s string) bool {
		ls := strings.ToLower(s)
		for _, t := range tokens {
			if strings.Contains(ls, t) {
				return true
			}
		}
		return false
	}
}

// buildAutoRegionGroups inspects nodes per subscription and automatically synthesizes
// natural regional select groups whenever a subscription spans >= 2 distinct regions.
func buildAutoRegionGroups(inputs []ProfileInput, nodePool []NodeInfo, skipNames map[string]bool) ([]any, []string) {
	multiSub := len(inputs) > 1
	nodesByProfile := make(map[string][]NodeInfo, len(inputs))
	for _, n := range nodePool {
		nodesByProfile[n.ProfileID] = append(nodesByProfile[n.ProfileID], n)
	}

	var generated []any
	var generatedNames []string

	for _, inp := range inputs {
		pNodes := nodesByProfile[inp.Meta.ID]
		if len(pNodes) < 2 {
			continue
		}

		bucketed := make([][]string, len(standardRegionBuckets))
		var others []string
		matchedRegions := 0

		for _, node := range pNodes {
			hit := false
			for bi, b := range standardRegionBuckets {
				if b.Re.MatchString(node.OriginalName) || b.Re.MatchString(node.Name) {
					if len(bucketed[bi]) == 0 {
						matchedRegions++
					}
					bucketed[bi] = append(bucketed[bi], node.Name)
					hit = true
					break
				}
			}
			if !hit {
				others = append(others, node.Name)
			}
		}

		totalRegions := matchedRegions
		if len(others) > 0 {
			totalRegions++
		}
		// Only auto-create regional groups for subscriptions that actually span 2+ regions
		if totalRegions < 2 {
			continue
		}

		prefix := ""
		if multiSub {
			prefix = profileShortPrefix(inp.Meta) + " "
		}

		emitGroup := func(label string, members []string) {
			gName := prefix + label
			if skipNames[gName] {
				return
			}
			skipNames[gName] = true
			plist := make([]any, 0, len(members)+1)
			for _, m := range members {
				plist = append(plist, m)
			}
			plist = append(plist, "DIRECT")
			generated = append(generated, map[string]any{
				"name":    gName,
				"type":    "select",
				"proxies": plist,
			})
			generatedNames = append(generatedNames, gName)
		}

		for bi, b := range standardRegionBuckets {
			if len(bucketed[bi]) > 0 {
				emitGroup(b.Label, bucketed[bi])
			}
		}
		if len(others) > 0 {
			emitGroup("🌍 其它地区", others)
		}
	}

	return generated, generatedNames
}

// mergeProfilesAndCustomGroups merges the primary profile, optional secondary enabled profiles,
// automatic natural regional groups, and user-defined dynamic/manual CustomGroups.
func mergeProfilesAndCustomGroups(inputs []ProfileInput, st config.Settings) (map[string]any, []NodeInfo, []string, error) {
	doc := make(map[string]any)
	var primary ProfileInput
	if len(inputs) > 0 {
		primary = inputs[0]
		if len(primary.Raw) > 0 {
			if err := yaml.Unmarshal(primary.Raw, &doc); err != nil {
				return nil, nil, nil, fmt.Errorf("parse primary profile %q: %w", primary.Meta.Name, err)
			}
		}
		if doc == nil {
			doc = make(map[string]any)
		}
		if len(primary.OverrideRaw) > 0 {
			var ov map[string]any
			if err := yaml.Unmarshal(primary.OverrideRaw, &ov); err != nil {
				return nil, nil, nil, fmt.Errorf("parse override yaml: %w", err)
			}
			if len(ov) > 0 {
				applyProfileOverride(doc, ov)
			}
		}
	}

	// 1. Collect primary proxies into nodePool
	existingProxies, _ := doc["proxies"].([]any)
	nodePool := make([]NodeInfo, 0, len(existingProxies)+32)
	usedNames := make(map[string]bool, len(existingProxies)+32)

	for _, item := range existingProxies {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		usedNames[name] = true
		typ, _ := m["type"].(string)
		nodePool = append(nodePool, NodeInfo{
			Name:         name,
			OriginalName: name,
			Type:         typ,
			ProfileID:    primary.Meta.ID,
			ProfileName:  primary.Meta.Name,
		})
	}

	// 2. Merge secondary enabled subscriptions (with clean prefixing to avoid collisions)
	var secondaryUmbrellaGroups []any
	for i := 1; i < len(inputs); i++ {
		sec := inputs[i]
		if len(sec.Raw) == 0 {
			continue
		}
		var secDoc map[string]any
		if err := yaml.Unmarshal(sec.Raw, &secDoc); err != nil {
			return nil, nil, nil, fmt.Errorf("parse secondary profile %q: %w", sec.Meta.Name, err)
		}
		secProxies, _ := secDoc["proxies"].([]any)
		if len(secProxies) == 0 {
			continue
		}
		prefix := profileShortPrefix(sec.Meta)
		var secAddedNames []any
		for _, item := range secProxies {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			origName, _ := m["name"].(string)
			if origName == "" {
				continue
			}
			newName := prefix + "-" + origName
			if usedNames[newName] {
				suffix := 2
				for usedNames[fmt.Sprintf("%s#%d", newName, suffix)] {
					suffix++
				}
				newName = fmt.Sprintf("%s#%d", newName, suffix)
			}
			cloned := cloneMapShallow(m)
			cloned["name"] = newName
			existingProxies = append(existingProxies, cloned)
			usedNames[newName] = true
			secAddedNames = append(secAddedNames, newName)

			typ, _ := m["type"].(string)
			nodePool = append(nodePool, NodeInfo{
				Name:         newName,
				OriginalName: origName,
				Type:         typ,
				ProfileID:    sec.Meta.ID,
				ProfileName:  sec.Meta.Name,
			})
		}
		if len(secAddedNames) > 0 {
			secAddedNames = append(secAddedNames, "DIRECT")
			secondaryUmbrellaGroups = append(secondaryUmbrellaGroups, map[string]any{
				"name":    prefix + " · 全部",
				"type":    "select",
				"proxies": secAddedNames,
			})
		}
	}
	if len(existingProxies) > 0 {
		doc["proxies"] = existingProxies
	}

	// 3. Auto-generate natural regional groups for multi-region subscriptions (when enabled)
	existingGroups, _ := doc["proxy-groups"].([]any)
	reservedNames := make(map[string]bool)
	for _, gAny := range existingGroups {
		if gm, ok := gAny.(map[string]any); ok {
			if gn, _ := gm["name"].(string); gn != "" {
				reservedNames[gn] = true
			}
		}
	}
	for _, cg := range st.CustomGroups {
		if cg.Enabled && strings.TrimSpace(cg.Name) != "" {
			reservedNames[strings.TrimSpace(cg.Name)] = true
		}
	}

	var autoRegionGroups []any
	var autoRegionNames []string
	if st.AutoRegionGroups {
		autoRegionGroups, autoRegionNames = buildAutoRegionGroups(inputs, nodePool, reservedNames)
	}

	// 4. Build valid target name set (all nodes + existing groups + auto region groups + custom groups + umbrella + builtins)
	validGroupOrNode := map[string]bool{
		"DIRECT":      true,
		"REJECT":      true,
		"REJECT-DROP": true,
		"PASS":        true,
	}
	for n := range usedNames {
		validGroupOrNode[n] = true
	}
	for _, gAny := range existingGroups {
		if gm, ok := gAny.(map[string]any); ok {
			if gn, _ := gm["name"].(string); gn != "" {
				validGroupOrNode[gn] = true
			}
		}
	}
	for _, gn := range autoRegionNames {
		validGroupOrNode[gn] = true
	}
	for _, gAny := range secondaryUmbrellaGroups {
		if gm, ok := gAny.(map[string]any); ok {
			if gn, _ := gm["name"].(string); gn != "" {
				validGroupOrNode[gn] = true
			}
		}
	}
	for _, cg := range st.CustomGroups {
		if cg.Enabled && strings.TrimSpace(cg.Name) != "" {
			validGroupOrNode[strings.TrimSpace(cg.Name)] = true
		}
	}

	// 5. Compile CustomGroups
	var compiledCustom []any
	customNameSet := make(map[string]bool)
	for _, cg := range st.CustomGroups {
		name := strings.TrimSpace(cg.Name)
		if !cg.Enabled || name == "" || name == "GLOBAL" || customNameSet[name] {
			continue
		}
		customNameSet[name] = true

		matchFilter := compilePattern(cg.Filter)
		matchExclude := compilePattern(cg.Exclude)

		var members []any
		seenMem := make(map[string]bool)
		addMem := func(n string) {
			if n == "" || n == name || seenMem[n] {
				return
			}
			if !validGroupOrNode[n] {
				return
			}
			seenMem[n] = true
			members = append(members, n)
		}

		for _, n := range cg.Nodes {
			addMem(strings.TrimSpace(n))
		}

		if matchFilter != nil || (strings.TrimSpace(cg.SourceProfile) != "" && len(cg.Nodes) == 0) {
			for _, node := range nodePool {
				if cg.SourceProfile != "" && node.ProfileID != cg.SourceProfile {
					continue
				}
				if matchFilter != nil && !matchFilter(node.Name) && !matchFilter(node.OriginalName) {
					continue
				}
				if matchExclude != nil && (matchExclude(node.Name) || matchExclude(node.OriginalName)) {
					continue
				}
				addMem(node.Name)
			}
		}

		if cg.IncludeDirect {
			addMem("DIRECT")
		}
		if len(members) == 0 {
			members = append(members, "DIRECT")
		}

		gType := strings.ToLower(strings.TrimSpace(cg.Type))
		if gType != "url-test" && gType != "fallback" {
			gType = "select"
		}
		gMap := map[string]any{
			"name":    name,
			"type":    gType,
			"proxies": members,
		}
		if gType == "url-test" || gType == "fallback" {
			gMap["url"] = "http:" + "//www.gstatic.com/generate_204"
			gMap["interval"] = 300
			gMap["tolerance"] = 50
		}
		compiledCustom = append(compiledCustom, gMap)
	}

	// 6. Merge proxy-groups cleanly: primary default group -> custom groups -> auto region groups -> remaining primary groups -> secondary umbrella groups
	if len(compiledCustom) > 0 || len(autoRegionGroups) > 0 || len(secondaryUmbrellaGroups) > 0 {
		var baseGroups []any
		for _, gAny := range existingGroups {
			if gm, ok := gAny.(map[string]any); ok {
				if gn, _ := gm["name"].(string); customNameSet[gn] {
					continue
				}
			}
			baseGroups = append(baseGroups, gAny)
		}

		// Ensure primary main select group also exposes secondary subscription nodes at the tail
		// so primary subscription nodes always appear first while all enabled nodes remain directly selectable.
		if len(baseGroups) > 0 && len(inputs) > 1 {
			if gm, ok := baseGroups[0].(map[string]any); ok {
				gType, _ := gm["type"].(string)
				if strings.EqualFold(gType, "select") {
					gmCopy := cloneMapShallow(gm)
					rawProxies, _ := gmCopy["proxies"].([]any)
					merged := make([]any, 0, len(rawProxies)+len(nodePool))
					seenMain := make(map[string]bool, len(rawProxies)+len(nodePool))
					for _, x := range rawProxies {
						if s, ok := x.(string); ok && s != "" && !seenMain[s] {
							seenMain[s] = true
							merged = append(merged, s)
						}
					}
					for _, n := range nodePool {
						if n.Name != "" && !seenMain[n.Name] {
							seenMain[n.Name] = true
							merged = append(merged, n.Name)
						}
					}
					gmCopy["proxies"] = merged
					baseGroups[0] = gmCopy
				}
			}
		}

		var finalGroups []any
		if len(baseGroups) > 0 {
			finalGroups = append(finalGroups, baseGroups[0])
			finalGroups = append(finalGroups, compiledCustom...)
			finalGroups = append(finalGroups, autoRegionGroups...)
			finalGroups = append(finalGroups, baseGroups[1:]...)
		} else {
			finalGroups = append(finalGroups, compiledCustom...)
			finalGroups = append(finalGroups, autoRegionGroups...)
		}
		for _, sg := range secondaryUmbrellaGroups {
			if gm, ok := sg.(map[string]any); ok {
				if gn, _ := gm["name"].(string); customNameSet[gn] {
					continue
				}
			}
			finalGroups = append(finalGroups, sg)
		}
		doc["proxy-groups"] = finalGroups
	}

	return doc, nodePool, autoRegionNames, nil
}
