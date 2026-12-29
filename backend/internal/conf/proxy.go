package conf

import (
	"net"
	"strings"
)

// IsTrustedProxy reports whether remoteAddr (an IP or host:port) belongs to one
// of the operator-configured trusted proxies.
//
// X-Forwarded-For / X-Forwarded-Host / X-Forwarded-Proto are only meaningful
// when the immediate peer is a proxy the operator controls. Gin's default is to
// trust every peer, which lets any client pick its own apparent IP per request
// and sidestep IP-keyed rate limits and audit logs.
func IsTrustedProxy(remoteAddr string) bool {
	if Conf == nil || len(Conf.Scheme.TrustedProxies) == 0 {
		return false
	}
	ip := parsePeerIP(remoteAddr)
	if ip == nil {
		return false
	}
	for _, entry := range Conf.Scheme.TrustedProxies {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			if trusted := net.ParseIP(entry); trusted != nil && trusted.Equal(ip) {
				return true
			}
			continue
		}
		if _, network, err := net.ParseCIDR(entry); err == nil && network.Contains(ip) {
			return true
		}
	}
	return false
}

func parsePeerIP(remoteAddr string) net.IP {
	addr := strings.TrimSpace(remoteAddr)
	if addr == "" {
		return nil
	}
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	return net.ParseIP(strings.Trim(addr, "[]"))
}
