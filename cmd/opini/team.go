package main

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

var tailnetV4 = netip.MustParsePrefix("100.64.0.0/10")
var tailnetV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

// Use a single numeric tailnet address so alternate hosts, DNS search suffixes,
// and local PostgreSQL socket defaults cannot redirect a team worker.
func teamEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return errors.New("S2 memerlukan URL PostgreSQL dengan IP Tailscale laptop utama")
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil || (!tailnetV4.Contains(ip) && !tailnetV6.Contains(ip)) {
		return errors.New("alamat basis data S2 harus berupa IP Tailscale laptop utama")
	}
	for key := range u.Query() {
		switch strings.ToLower(key) {
		case "host", "hostaddr", "port", "service", "servicefile":
			return errors.New("alamat alternatif PostgreSQL tidak didukung dalam mode S2")
		}
	}
	return nil
}
