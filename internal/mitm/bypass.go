package mitm

import (
	"strings"

	"ferry/internal/config"
)

// DefaultSmartBypassList returns curated HTTPS domains that are automatically passed through
// (not MITM-decrypted) in "smart" decrypt mode to avoid SSL Pinning failures or disrupting
// OS, IM, payment, and AI IDE background services.
// Users can still explicitly unlock any domain here via the per-domain lock button (MitmAllowlist overrides this list).
func DefaultSmartBypassList() []string {
	return []string{
		"*.apple.com",
		"*.icloud.com",
		"*.icloud-content.com",
		"*.mzstatic.com",
		"*.apple-cloudkit.com",
		"*.cdn-apple.com",
		"*.aaplimg.com",
		"*.push.apple.com",
		"*.weixin.qq.com",
		"*.wx.qq.com",
		"*.wechat.com",
		"*.tenpay.com",
		"*.feishu.cn",
		"*.larksuite.com",
		"*.dingtalk.com",
		"*.telegram.org",
		"*.whatsapp.net",
		"*.discord.gg",
		"*.slack.com",
		"*.alipay.com",
		"*.alipayobjects.com",
		"*.unionpay.com",
		"*.cmbchina.com",
		"*.icbc.com.cn",
		"*.ccb.com",
		"*.boc.cn",
		"*.abchina.com",
		"*.bankcomm.com",
		"*.stripe.com",
		"*.paypal.com",
		"dns.google",
		"cloudflare-dns.com",
		"doh.pub",
		"dns.alidns.com",
		"ocsp.*",
		"*.ocsp.*",
		"*.digicert.com",
		"*.letsencrypt.org",
		"accounts.google.com",
		"*.cloudcode-pa.googleapis.com",
		"daily-cloudcode-pa.googleapis.com",
		"generativelanguage.googleapis.com",
		"*.anthropic.com",
		"*.openai.com",
	}
}

// EffectiveDecryptMode resolves the active HTTPS decrypt mode with backward compatibility for MitmDecryptAll.
// Valid values: "allowlist", "smart", "all".
func EffectiveDecryptMode(st config.Settings) string {
	switch strings.ToLower(strings.TrimSpace(st.MitmDecryptMode)) {
	case "smart":
		return "smart"
	case "all":
		return "all"
	case "allowlist":
		return "allowlist"
	default:
		if st.MitmDecryptAll {
			return "all"
		}
		return "allowlist"
	}
}

// MatchesSmartBypass reports whether host matches the built-in smart bypass list.
func MatchesSmartBypass(host string) bool {
	h := strings.ToLower(stripPort(host))
	if h == "" {
		return false
	}
	for _, pat := range DefaultSmartBypassList() {
		if matchHostPattern(h, pat) {
			return true
		}
	}
	return false
}
