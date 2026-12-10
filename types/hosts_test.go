package types

import "testing"

func TestNodeSSHHost(t *testing.T) {
	c := Conn{Pool: []ProxmoxNodeClient{
		{NodeName: "pve1", HostURI: "https://10.0.10.2:8006/api2/json"},
		{NodeName: "pve3", HostURI: "https://pve3.lab.local:8006/api2/json"},
	}}

	t.Setenv("NODE_SSH_HOSTS", "")
	if got := c.NodeSSHHost("pve1"); got != "10.0.10.2" {
		t.Errorf("pve1 from pool: got %q", got)
	}
	if got := c.NodeSSHHost("pve3"); got != "pve3.lab.local" {
		t.Errorf("pve3 from pool: got %q", got)
	}
	if got := c.NodeSSHHost("missing"); got != "" {
		t.Errorf("unknown node: got %q, want empty", got)
	}

	t.Setenv("NODE_SSH_HOSTS", "pve1=192.168.1.10, pve9 = 192.168.1.19")
	if got := c.NodeSSHHost("pve1"); got != "192.168.1.10" {
		t.Errorf("override: got %q", got)
	}
	if got := c.NodeSSHHost("pve9"); got != "192.168.1.19" {
		t.Errorf("override for node outside pool: got %q", got)
	}
	if got := c.NodeSSHHost("pve3"); got != "pve3.lab.local" {
		t.Errorf("non-overridden node should fall back to pool: got %q", got)
	}
}

func TestAdvertisedHostPrefersEnv(t *testing.T) {
	t.Setenv("BACKEND_IP", "10.9.8.7")
	if got := AdvertisedHost(); got != "10.9.8.7" {
		t.Errorf("got %q", got)
	}
	t.Setenv("BACKEND_IP", "")
	t.Setenv("PROXMOX_URI", "")
	if got := AdvertisedHost(); got != "127.0.0.1" {
		t.Errorf("no config: got %q", got)
	}
}
