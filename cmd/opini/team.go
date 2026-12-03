package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"os/exec"
	"strings"
	"time"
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

type tailStatus struct {
	BackendState string
	Peer         map[string]struct{ TailscaleIPs []netip.Addr }
}

func verifyTeamPeer(ctx context.Context, raw string) error {
	if err := teamEndpoint(raw); err != nil {
		return err
	}
	u, _ := url.Parse(raw)
	ip := netip.MustParseAddr(u.Hostname())
	timed, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body, err := exec.CommandContext(timed, "tailscale", "status", "--json").Output()
	if err != nil {
		return errors.New("gagal membaca status Tailscale lokal; masuk ke tailnet tim sebelum memulai worker S2")
	}
	var status tailStatus
	if err = json.Unmarshal(body, &status); err != nil {
		return errors.New("status Tailscale tidak terbaca")
	}
	return status.verify(ip)
}

func (s tailStatus) verify(ip netip.Addr) error {
	if s.BackendState == "Running" {
		for _, peer := range s.Peer {
			for _, addr := range peer.TailscaleIPs {
				if addr == ip {
					return nil
				}
			}
		}
	}
	return errors.New("alamat basis data belum tercantum sebagai peer di tailnet aktif")
}
