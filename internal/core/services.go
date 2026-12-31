package core

import "fmt"

// ServicePreset describes a built-in, subscription-independent service routing preset
// backed by Mihomo's geosite.dat / geoip.dat rules (community MetaCubeX / v2fly database).
type ServicePreset struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Category string   `json:"category"` // "ai" | "global" | "media" | "dev" | "cn"
	Desc     string   `json:"desc"`
	Rules    []string `json:"-"`
}

// BuiltinServicePresets returns popular one-click service presets backed by local geosite.dat.
func BuiltinServicePresets() []ServicePreset {
	return []ServicePreset{
		{
			ID: "ai_all", Name: "全部海外 AI 服务", Category: "ai",
			Desc: "OpenAI、Claude、Gemini、Perplexity、Cursor、Midjourney 等合集",
			Rules: []string{"GEOSITE,category-ai-!cn,%s"},
		},
		{
			ID: "openai", Name: "OpenAI / ChatGPT", Category: "ai",
			Desc: "ChatGPT、OpenAI API 与相关域名",
			Rules: []string{"GEOSITE,openai,%s"},
		},
		{
			ID: "anthropic", Name: "Claude / Anthropic", Category: "ai",
			Desc: "Claude 网页、App 与 Anthropic API",
			Rules: []string{"GEOSITE,anthropic,%s"},
		},
		{
			ID: "antigravity", Name: "Antigravity (反重力)", Category: "ai",
			Desc: "Google Antigravity IDE、Cloud Code PA 后端与自动更新端点",
			Rules: []string{
				"DOMAIN-KEYWORD,antigravity,%s",
				"DOMAIN-KEYWORD,cloudcode-pa,%s",
				"DOMAIN,cloudaicompanion.googleapis.com,%s",
				"DOMAIN,aicode.googleapis.com,%s",
				"DOMAIN,aida.googleapis.com,%s",
				"DOMAIN,geller-pa.googleapis.com,%s",
				"DOMAIN,robinfrontend-pa.googleapis.com,%s",
				"DOMAIN-SUFFIX,businessaicode.googleapis.com,%s",
				"DOMAIN,generativelanguage.googleapis.com,%s",
				"DOMAIN,oauth2.googleapis.com,%s",
			},
		},
		{
			ID: "google", Name: "Google / Gemini", Category: "ai",
			Desc: "Google 搜索、Gemini、Workspace 与 Play 服务",
			Rules: []string{"GEOSITE,google,%s"},
		},
		{
			ID: "telegram", Name: "Telegram", Category: "global",
			Desc: "Telegram 域名与官方 IP 段",
			Rules: []string{"GEOSITE,telegram,%s", "GEOIP,telegram,%s,no-resolve"},
		},
		{
			ID: "apple", Name: "Apple / App Store", Category: "global",
			Desc: "Apple 官网、iCloud、App Store 与系统更新",
			Rules: []string{"GEOSITE,apple,%s"},
		},
		{
			ID: "twitter", Name: "X / Twitter", Category: "global",
			Desc: "X (Twitter) 及图片视频 CDN",
			Rules: []string{"GEOSITE,twitter,%s"},
		},
		{
			ID: "discord", Name: "Discord", Category: "global",
			Desc: "Discord 聊天、语音与 CDN 服务",
			Rules: []string{"GEOSITE,discord,%s"},
		},
		{
			ID: "reddit", Name: "Reddit", Category: "global",
			Desc: "Reddit 社区与媒体资源",
			Rules: []string{"GEOSITE,reddit,%s"},
		},
		{
			ID: "paypal", Name: "PayPal", Category: "global",
			Desc: "PayPal 支付（常需固定干净 IP 防风控）",
			Rules: []string{"GEOSITE,paypal,%s"},
		},
		{
			ID: "github", Name: "GitHub", Category: "dev",
			Desc: "GitHub 仓库、Release、Pages 与 Copilot",
			Rules: []string{"GEOSITE,github,%s"},
		},
		{
			ID: "microsoft", Name: "Microsoft", Category: "dev",
			Desc: "微软商店、OneDrive、Office 与 Azure",
			Rules: []string{"GEOSITE,microsoft,%s"},
		},
		{
			ID: "cloudflare", Name: "Cloudflare", Category: "dev",
			Desc: "Cloudflare 控制台与 Workers 服务",
			Rules: []string{"GEOSITE,cloudflare,%s"},
		},
		{
			ID: "youtube", Name: "YouTube", Category: "media",
			Desc: "YouTube 视频与静态资源",
			Rules: []string{"GEOSITE,youtube,%s"},
		},
		{
			ID: "netflix", Name: "Netflix", Category: "media",
			Desc: "Netflix 流媒体服务",
			Rules: []string{"GEOSITE,netflix,%s"},
		},
		{
			ID: "disney", Name: "Disney+", Category: "media",
			Desc: "Disney+ 流媒体服务",
			Rules: []string{"GEOSITE,disney,%s"},
		},
		{
			ID: "tiktok", Name: "TikTok", Category: "media",
			Desc: "TikTok 国际版服务",
			Rules: []string{"GEOSITE,tiktok,%s"},
		},
		{
			ID: "spotify", Name: "Spotify", Category: "media",
			Desc: "Spotify 音乐流媒体",
			Rules: []string{"GEOSITE,spotify,%s"},
		},
		{
			ID: "steam", Name: "Steam / 国际游戏", Category: "media",
			Desc: "Steam 商店、社区与下载服务",
			Rules: []string{"GEOSITE,steam,%s"},
		},
		{
			ID: "bilibili", Name: "Bilibili", Category: "cn",
			Desc: "哔哩哔哩（可按需切港澳台或强制直连）",
			Rules: []string{"GEOSITE,bilibili,%s"},
		},
	}
}

func expandServiceRules(serviceRoutes map[string]string, validTargets map[string]bool) []any {
	if len(serviceRoutes) == 0 {
		return nil
	}
	var out []any
	for _, svc := range BuiltinServicePresets() {
		target, ok := serviceRoutes[svc.ID]
		if !ok || target == "" {
			continue
		}
		if !validTargets[target] {
			continue
		}
		for _, tpl := range svc.Rules {
			out = append(out, fmt.Sprintf(tpl, target))
		}
	}
	return out
}
