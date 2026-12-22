package config

import (
	"fmt"
	"net"
	"strings"
	"sync/atomic"
)

// Modes réseau : qui a le droit de se connecter aux ports du jeu. Le filtre
// s'ajoute à celui d'origine, qui refuse déjà toute adresse publique.
const (
	NetworkSolo         = "solo"          // cette machine uniquement
	NetworkLAN          = "lan"           // + réseau local (box, Wi-Fi)
	NetworkTailscale    = "tailscale"     // + réseau Tailscale
	NetworkLANTailscale = "lan+tailscale" // + les deux
)

// NetworkModes liste les modes acceptés.
var NetworkModes = []string{NetworkSolo, NetworkLAN, NetworkTailscale, NetworkLANTailscale}

var tailscaleV6 = mustCIDR("fd7a:115c:a1e0::/48")

var networkMode atomic.Value // string ; vide = comportement d'origine

// SetNetworkMode fixe le mode pour tout le processus. Une chaîne vide rétablit
// le comportement d'origine.
func SetNetworkMode(mode string) error {
	if mode != "" {
		if _, err := ParseNetworkMode(mode); err != nil {
			return err
		}
	}
	networkMode.Store(mode)
	return nil
}

// ParseNetworkMode normalise et valide un nom de mode.
func ParseNetworkMode(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	for _, m := range NetworkModes {
		if mode == m {
			return m, nil
		}
	}
	return "", fmt.Errorf("mode réseau inconnu %q (choix : %s)", raw, strings.Join(NetworkModes, ", "))
}

func peerAllowed(ip net.IP) bool {
	mode, _ := networkMode.Load().(string)
	return peerAllowedIn(mode, ip, isOwnIP)
}

func peerAllowedIn(mode string, ip net.IP, own func(net.IP) bool) bool {
	if !IsLocalOrLANIP(ip) {
		return false
	}
	if mode == "" || ip.IsLoopback() {
		return true
	}
	tailscale := IsTailscaleIP(ip)
	lan := !tailscale && !IsVirtualLANIP(ip)
	switch {
	case lan && (mode == NetworkLAN || mode == NetworkLANTailscale):
		return true
	case tailscale && (mode == NetworkTailscale || mode == NetworkLANTailscale):
		return true
	}
	return own(ip)
}

// IsTailscaleIP reconnaît les plages d'adresses de Tailscale.
func IsTailscaleIP(ip net.IP) bool {
	return ip != nil && (virtualLANCGNATCIDR.Contains(ip) || tailscaleV6.Contains(ip))
}

// isOwnIP reconnaît une adresse de cette machine : le jeu peut joindre le serveur
// local par l'adresse de la carte réseau, et pas seulement par 127.0.0.1.
func isOwnIP(ip net.IP) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}
