package main

import (
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

func newAccessToken() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// pageURLs builds the URLs shown in the Mac terminal. A wildcard listen
// address is advertised on each private IPv4 address; an explicitly chosen
// address is advertised exactly as requested.
func pageURLs(host string, port int, token string, lanIPs []string) []string {
	if !wildcardHost(host) {
		return []string{pageURL(host, port, token)}
	}

	hosts := lanIPs
	if len(hosts) == 0 {
		hosts = []string{"localhost"}
	}
	urls := make([]string, 0, len(hosts))
	for _, h := range hosts {
		urls = append(urls, pageURL(h, port, token))
	}
	return urls
}

func pageURL(host string, port int, token string) string {
	return (&url.URL{
		Scheme:   "http",
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Path:     "/",
		RawQuery: url.Values{"token": {token}}.Encode(),
	}).String()
}

func wildcardHost(host string) bool {
	switch strings.Trim(host, "[]") {
	case "", "0.0.0.0", "::":
		return true
	default:
		return false
	}
}

func isLoopbackHost(host string) bool {
	h := strings.Trim(host, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// lanIPv4s returns private IPv4 addresses, preferring the usual macOS Wi-Fi
// and Ethernet interfaces over VPN, container and peer-to-peer interfaces.
func lanIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	sort.SliceStable(ifaces, func(i, j int) bool {
		return ifaceRank(ifaces[i].Name) < ifaceRank(ifaces[j].Name)
	})

	seen := make(map[string]bool)
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || !ip4.IsPrivate() {
				continue
			}
			s := ip4.String()
			if !seen[s] {
				seen[s] = true
				ips = append(ips, s)
			}
		}
	}
	return ips
}

func ifaceRank(name string) int {
	switch name {
	case "en0":
		return 0
	case "en1":
		return 1
	}
	switch {
	case strings.HasPrefix(name, "en"):
		return 2
	case strings.HasPrefix(name, "utun"),
		strings.HasPrefix(name, "awdl"),
		strings.HasPrefix(name, "llw"),
		strings.HasPrefix(name, "bridge"):
		return 4
	default:
		return 3
	}
}
