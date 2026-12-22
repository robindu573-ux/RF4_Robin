package config

import (
	"net"
	"testing"
)

func TestPeerPolicyByMode(t *testing.T) {
	own := func(ip net.IP) bool { return ip.String() == "192.168.1.10" || ip.String() == "100.64.0.5" }
	// Colonnes : origine (""), solo, lan, tailscale, lan+tailscale.
	modes := []string{"", NetworkSolo, NetworkLAN, NetworkTailscale, NetworkLANTailscale}
	for ip, want := range map[string][5]bool{
		"127.0.0.1":            {true, true, true, true, true},
		"::1":                  {true, true, true, true, true},
		"192.168.1.10":         {true, true, true, true, true}, // cette machine
		"100.64.0.5":           {true, true, true, true, true}, // cette machine
		"192.168.1.20":         {true, false, true, false, true},
		"10.0.0.7":             {true, false, true, false, true},
		"100.101.102.103":      {true, false, false, true, true},
		"fd7a:115c:a1e0::1234": {true, false, false, true, true},
		"26.1.2.3":             {true, false, false, false, false}, // Radmin
		"8.8.8.8":              {false, false, false, false, false},
		"100.128.0.1":          {false, false, false, false, false}, // juste hors de 100.64/10
	} {
		for i, mode := range modes {
			if got := peerAllowedIn(mode, net.ParseIP(ip), own); got != want[i] {
				t.Errorf("mode %q, %s : %v, attendu %v", mode, ip, got, want[i])
			}
		}
	}
	if peerAllowedIn(NetworkLAN, nil, own) {
		t.Error("adresse illisible acceptée")
	}
	if _, err := ParseNetworkMode("internet"); err == nil {
		t.Error("mode inconnu accepté")
	}
}
