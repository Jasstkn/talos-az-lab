package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
)

type Lab struct {
	Name                string   `json:"name"`
	Location            string   `json:"location"`
	VNetCIDR            string   `json:"vnetCIDR"`
	NodeCIDR            string   `json:"nodeCIDR"`
	BootstrapSubnetCIDR string   `json:"bootstrapSubnetCIDR,omitempty"`
	PodCIDR             string   `json:"podCIDR"`
	ServiceCIDR         string   `json:"serviceCIDR"`
	ExternalCIDRs       []string `json:"externalCIDRs"`
	ControlPlaneIP      string   `json:"controlPlaneIP"`
	WorkerIPs           []string `json:"workerIPs"`
	ManagementIP        string   `json:"managementIP"`
	SNATPorts           int      `json:"snatPorts"`
	VMSize              string   `json:"vmSize"`
	OSDiskGiB           int      `json:"osDiskGiB"`
	BudgetEUR           float64  `json:"budgetEUR"`
}

func Load(path string) (Lab, error) {
	f, err := os.Open(path)
	if err != nil {
		return Lab{}, err
	}
	defer f.Close()
	return Decode(f)
}

func Decode(r io.Reader) (Lab, error) {
	var c Lab
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, fmt.Errorf("decode lab configuration: %w", err)
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return c, errors.New("configuration must contain exactly one JSON object")
	}
	return c, c.Validate()
}

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{2,30}$`)

func (c Lab) Validate() error {
	if !namePattern.MatchString(c.Name) || c.Location == "" || c.VMSize == "" {
		return errors.New("name must be 3-31 lowercase letters/digits/hyphens, starting with a letter; location and vmSize are required")
	}
	if len(c.WorkerIPs) == 0 || c.OSDiskGiB < 32 || c.BudgetEUR <= 0 {
		return errors.New("at least one worker, OS disk >=32 GiB and positive budgetEUR are required")
	}
	if c.SNATPorts < 1024 || c.SNATPorts%8 != 0 || c.SNATPorts > 64000/(len(c.WorkerIPs)+2) {
		return errors.New("snatPorts must be >=1024, a multiple of 8, and fit 64000 ports across nodes plus router")
	}
	names := []string{"vnetCIDR", "nodeCIDR", "podCIDR", "serviceCIDR"}
	values := []string{c.VNetCIDR, c.NodeCIDR, c.PodCIDR, c.ServiceCIDR}
	prefixes := make([]netip.Prefix, len(values))
	for i, value := range values {
		p, err := netip.ParsePrefix(value)
		if err != nil || !p.Addr().Is4() || p != p.Masked() || !privatePrefix(p) {
			return fmt.Errorf("%s must be a canonical RFC1918 IPv4 prefix", names[i])
		}
		prefixes[i] = p
	}
	vnet, nodes := prefixes[0], prefixes[1]
	if nodes.Bits() <= vnet.Bits() || !vnet.Contains(nodes.Addr()) || nodes.Bits() > 28 {
		return errors.New("nodeCIDR must be a proper VNet subnet of size /28 or larger")
	}
	if c.BootstrapSubnetCIDR != "" {
		p, err := netip.ParsePrefix(c.BootstrapSubnetCIDR)
		if err != nil || !p.Addr().Is4() || p != p.Masked() || !privatePrefix(p) ||
			p.Bits() <= vnet.Bits() || p.Bits() > 28 || !vnet.Contains(p.Addr()) || p.Overlaps(nodes) {
			return errors.New("bootstrapSubnetCIDR must be a non-overlapping VNet subnet of size /28 or larger")
		}
	}
	// Only the node subnet is allowed to overlap its enclosing VNet.
	for i := range prefixes {
		for j := i + 1; j < len(prefixes); j++ {
			if i == 0 && j == 1 {
				continue
			}
			if prefixes[i].Overlaps(prefixes[j]) {
				return fmt.Errorf("%s overlaps %s", names[i], names[j])
			}
		}
	}
	external := append([]string{"100.64.0.0/10"}, c.ExternalCIDRs...)
	for _, value := range external {
		p, err := netip.ParsePrefix(value)
		if err != nil || !p.Addr().Is4() || p != p.Masked() {
			return fmt.Errorf("external range %q must be a canonical IPv4 prefix", value)
		}
		for i, own := range prefixes {
			if p.Overlaps(own) {
				return fmt.Errorf("%s overlaps external range %s", names[i], p)
			}
		}
	}
	addresses := append([]string{c.ControlPlaneIP, c.ManagementIP}, c.WorkerIPs...)
	seen := map[netip.Addr]bool{}
	for _, value := range addresses {
		ip, err := netip.ParseAddr(value)
		if err != nil || !nodes.Contains(ip) {
			return fmt.Errorf("node address %q is outside nodeCIDR", value)
		}
		firstUsable := nodes.Addr().Next().Next().Next().Next()
		if ip.Less(firstUsable) || ip == lastAddress(nodes) || seen[ip] {
			return fmt.Errorf("node address %q is duplicate or Azure-reserved", value)
		}
		seen[ip] = true
	}
	return nil
}

func privatePrefix(p netip.Prefix) bool {
	for _, value := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
		parent := netip.MustParsePrefix(value)
		if p.Bits() >= parent.Bits() && parent.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

func lastAddress(p netip.Prefix) netip.Addr {
	b := p.Addr().As4()
	for bit := p.Bits(); bit < 32; bit++ {
		b[bit/8] |= 1 << (7 - bit%8)
	}
	return netip.AddrFrom4(b)
}
