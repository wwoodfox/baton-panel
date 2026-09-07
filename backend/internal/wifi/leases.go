package wifi

import (
	"os"
	"strings"
)

// Lease 表示一条 DHCP 租约。
type Lease struct {
	MAC      string
	IP       string
	Hostname string
}

// readLeases 读取常见的 DHCP 租约文件，返回 MAC → Lease 映射。
// NetworkManager 内置 DHCP：/var/lib/NetworkManager/dnsmasq-*.leases
// 独立 dnsmasq：/var/lib/misc/dnsmasq.leases
func (s *Service) readLeases() map[string]Lease {
	leases := make(map[string]Lease)
	files := []string{
		"/var/lib/NetworkManager/dnsmasq-" + s.iface + ".leases",
		"/var/lib/misc/dnsmasq-" + s.iface + ".leases",
		"/var/lib/misc/dnsmasq.leases",
		"/var/lib/dhcp/dhcpd.leases",
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		parseLeasesFile(string(data), leases)
	}
	return leases
}

// parseLeasesFile 解析 dnsmasq 或 dhcpd 格式的租约文件。
// dnsmasq: <ts> <mac> <ip> <hostname> <clientid>
// dhcpd: lease <ip> { ... hardware ethernet <mac>; ... client-hostname "..."; }
func parseLeasesFile(data string, out map[string]Lease) {
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		// dnsmasq 格式：至少 4 字段
		if len(fields) >= 4 && strings.Contains(fields[1], ":") {
			mac := strings.ToLower(fields[1])
			ip := fields[2]
			host := fields[3]
			if host == "*" {
				host = ""
			}
			out[mac] = Lease{MAC: mac, IP: ip, Hostname: host}
		}
	}
}
