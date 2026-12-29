package transport

import (
	"net"
)

// AddressInfo summarizes locally detected network addresses suitable for direct pairing.
type AddressInfo struct {
	LANIPv4    string
	PublicIPv6 string
	AllIPv4    []string
	AllIPv6    []string
}

// DetectLocalAddresses inspects active non-loopback network interfaces and returns
// the best LAN IPv4 address and the best globally routable IPv6 address, if any.
func DetectLocalAddresses() AddressInfo {
	var info AddressInfo
	ifaces, err := net.Interfaces()
	if err != nil {
		return info
	}

	var fallbackIPv4 string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() || ipNet.IP.IsLinkLocalUnicast() || ipNet.IP.IsLinkLocalMulticast() {
				continue
			}
			if ip4 := ipNet.IP.To4(); ip4 != nil {
				s := ip4.String()
				info.AllIPv4 = append(info.AllIPv4, s)
				if info.LANIPv4 == "" && ip4.IsPrivate() {
					info.LANIPv4 = s
				} else if fallbackIPv4 == "" {
					fallbackIPv4 = s
				}
				continue
			}
			if ip16 := ipNet.IP.To16(); ip16 != nil && ip16.IsGlobalUnicast() && !isULA(ip16) {
				s := ip16.String()
				info.AllIPv6 = append(info.AllIPv6, s)
				if info.PublicIPv6 == "" {
					info.PublicIPv6 = s
				}
			}
		}
	}

	if info.LANIPv4 == "" {
		info.LANIPv4 = fallbackIPv4
	}
	return info
}

// isULA reports whether ip is an IPv6 Unique Local Address (fc00::/7).
func isULA(ip net.IP) bool {
	return len(ip) == net.IPv6len && (ip[0]&0xfe) == 0xfc
}
