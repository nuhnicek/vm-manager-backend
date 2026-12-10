package types

import (
	"net"
	"net/url"
	"os"
	"strings"
	"time"
)

// NodeSSHHost returns the address used to SSH into a Proxmox node (for `pct` commands).
//
// NODE_SSH_HOSTS can map node names explicitly, e.g. "pve1=10.0.10.2,pve3=10.0.10.4".
// Otherwise the host part of the node's Proxmox API URI from the pool is used.
// Returns "" when the node is unknown.
func (c Conn) NodeSSHHost(nodeName string) string {
	if h := parseHostMap(os.Getenv("NODE_SSH_HOSTS"))[nodeName]; h != "" {
		return h
	}
	for _, nc := range c.GetPool() {
		if nc.NodeName == nodeName {
			return hostFromURI(nc.HostURI)
		}
	}
	return ""
}

func parseHostMap(raw string) map[string]string {
	m := map[string]string{}
	for _, pair := range strings.Split(raw, ",") {
		name, host, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if ok && strings.TrimSpace(name) != "" && strings.TrimSpace(host) != "" {
			m[strings.TrimSpace(name)] = strings.TrimSpace(host)
		}
	}
	return m
}

func hostFromURI(uri string) string {
	if uri == "" {
		return ""
	}
	u, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// AdvertisedHost returns the address clients should use to reach this backend
// (for example for external VNC connections).
//
// BACKEND_IP wins when set. Otherwise the local address the OS would use to reach
// the first Proxmox host is detected, which is the backend's address on the lab network.
func AdvertisedHost() string {
	if h := strings.TrimSpace(os.Getenv("BACKEND_IP")); h != "" {
		return h
	}
	target := ""
	for _, uri := range strings.Split(os.Getenv("PROXMOX_URI"), ",") {
		if h := hostFromURI(strings.TrimSpace(uri)); h != "" {
			target = h
			break
		}
	}
	if target == "" {
		return "127.0.0.1"
	}
	// UDP "dial" sends no packets; it only asks the OS which local address routes there.
	conn, err := net.DialTimeout("udp", net.JoinHostPort(target, "9"), 2*time.Second)
	if err != nil {
		return "127.0.0.1"
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return addr.IP.String()
	}
	return "127.0.0.1"
}
