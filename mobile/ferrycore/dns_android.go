//go:build android && cmfa

package ferrycore

import (
	"github.com/metacubex/mihomo/dns"
)

func initAndroidSystemDNS() {
	dns.UpdateSystemDNS([]string{"223.5.5.5", "119.29.29.29", "8.8.8.8"})
}
