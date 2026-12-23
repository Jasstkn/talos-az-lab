package config

import (
	"strings"
	"testing"
)

func valid(t *testing.T) Lab {
	t.Helper()
	c, err := Load("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNetworkValidation(t *testing.T) {
	cases := map[string]func(*Lab){
		"pod overlaps vnet":       func(c *Lab) { c.PodCIDR = "10.10.0.0/16" },
		"service overlaps pods":   func(c *Lab) { c.ServiceCIDR = "10.244.1.0/24" },
		"home overlap":            func(c *Lab) { c.ExternalCIDRs = []string{"10.0.0.0/8"} },
		"tailnet overlap":         func(c *Lab) { c.VNetCIDR = "100.64.0.0/16" },
		"subnet outside vnet":     func(c *Lab) { c.NodeCIDR = "10.11.1.0/24" },
		"bootstrap overlaps node": func(c *Lab) { c.BootstrapSubnetCIDR = c.NodeCIDR },
		"bootstrap outside vnet":  func(c *Lab) { c.BootstrapSubnetCIDR = "10.11.1.0/24" },
		"bootstrap too small":     func(c *Lab) { c.BootstrapSubnetCIDR = "10.10.2.0/29" },
		"noncanonical":            func(c *Lab) { c.PodCIDR = "10.244.0.1/16" },
		"IPv6":                    func(c *Lab) { c.PodCIDR = "fd00::/64" },
		"public range":            func(c *Lab) { c.PodCIDR = "8.8.8.0/24" },
		"Azure reserved first":    func(c *Lab) { c.ControlPlaneIP = "10.10.1.3" },
		"Azure reserved last":     func(c *Lab) { c.WorkerIPs[0] = "10.10.1.255" },
		"duplicate node":          func(c *Lab) { c.ManagementIP = c.ControlPlaneIP },
		"node outside subnet":     func(c *Lab) { c.WorkerIPs[0] = "10.10.2.11" },
		"SNAT exhaustion":         func(c *Lab) { c.SNATPorts = 32000 },
		"SNAT granularity":        func(c *Lab) { c.SNATPorts = 1025 },
		"missing workers":         func(c *Lab) { c.WorkerIPs = nil },
		"malformed external":      func(c *Lab) { c.ExternalCIDRs = []string{"oops"} },
		"external noncanonical":   func(c *Lab) { c.ExternalCIDRs = []string{"192.168.1.1/16"} },
		"unsafe resource name":    func(c *Lab) { c.Name = "../example" },
		"insufficient disk size":  func(c *Lab) { c.OSDiskGiB = 16 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := valid(t)
			mutate(&c)
			if err := c.Validate(); err == nil {
				t.Fatal("expected invalid configuration to be rejected")
			}
		})
	}
}

func TestDecodeRejectsUnknownAndTrailingInput(t *testing.T) {
	for _, input := range []string{`{"publicAPI": true}`, `{} {}`, `{} garbage`} {
		if _, err := Decode(strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}
