package foundation

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os/exec"
	"strings"
	"testing"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"
)

func TestManagementIdentity(t *testing.T) {
	args := ManagementIdentityArgs{
		Location: "swedencentral", ResourceGroup: "lab", IdentityName: "lab-router",
	}
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error { return ManagementIdentity(ctx, args) },
		pulumi.WithMocks("management", "test", m))
	if err != nil {
		t.Fatal(err)
	}
	identities := m.byType("azure-native:managedidentity:UserAssignedIdentity")
	if len(identities) != 1 {
		t.Fatal("expected one router identity")
	}
	id := identities[0]
	if id.Inputs["resourceGroupName"].StringValue() != args.ResourceGroup ||
		id.Inputs["resourceName"].StringValue() != args.IdentityName ||
		id.RegisterRPC == nil || !id.RegisterRPC.GetProtect() {
		t.Error("router identity must use the configured scope and be protected")
	}
}

func TestManagementIdentityRejectsInvalidInputs(t *testing.T) {
	for _, args := range []ManagementIdentityArgs{
		{ResourceGroup: "lab", IdentityName: "router"},
		{Location: "swedencentral", IdentityName: "router"},
		{Location: "swedencentral", ResourceGroup: "lab", IdentityName: "bad/name"},
	} {
		if err := args.Validate(); err == nil {
			t.Errorf("expected invalid identity arguments to fail: %+v", args)
		}
	}
}

func routerFixture(t *testing.T) (ManagementIdentityArgs, RouterArgs) {
	t.Helper()
	lab, err := config.Load("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	sub := "11111111-1111-1111-1111-111111111111"
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	base := "/subscriptions/" + sub + "/resourceGroups/" + lab.Name + "/providers/Microsoft.Network/"
	return ManagementIdentityArgs{Location: lab.Location, ResourceGroup: lab.Name, IdentityName: "lab-router"}, RouterArgs{
		Lab: lab, SubscriptionID: sub, SubnetID: base + "virtualNetworks/lab/subnets/nodes",
		BackendPoolID:     base + "loadBalancers/egress/backendAddressPools/nodes",
		ProvisioningKey:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
		TailscaleClientID: "test-client-identifier-12345", TailscaleAudience: "22222222-2222-2222-2222-222222222222",
	}
}

func TestRouterIsPrivateAndUsesManagedIdentity(t *testing.T) {
	identity, router := routerFixture(t)
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Management(ctx, identity, &router) },
		pulumi.WithMocks("management", "test", m))
	if err != nil {
		t.Fatal(err)
	}
	nics := m.byType("azure-native:network:NetworkInterface")
	vms := m.byType("azure-native:compute:VirtualMachine")
	if len(nics) != 1 || len(vms) != 1 {
		t.Fatal("enabled router must create one NIC and VM")
	}
	nic := nics[0].Inputs
	ip := nic["ipConfigurations"].ArrayValue()[0].ObjectValue()
	if !nic["enableIPForwarding"].BoolValue() || ip["privateIPAddress"].StringValue() != router.Lab.ManagementIP ||
		len(ip["loadBalancerBackendAddressPools"].ArrayValue()) != 1 || !ip["publicIPAddress"].IsNull() {
		t.Fatal("router NIC must forward and use the private IP and outbound pool only")
	}
	vm := vms[0].Inputs
	osProfile := vm["osProfile"].ObjectValue()
	if !osProfile["linuxConfiguration"].ObjectValue()["disablePasswordAuthentication"].BoolValue() ||
		!osProfile["adminPassword"].IsNull() ||
		vm["identity"].ObjectValue()["type"].StringValue() != "UserAssigned" {
		t.Fatal("router must use a managed identity without password authentication")
	}
	publicKeys := osProfile["linuxConfiguration"].ObjectValue()["ssh"].ObjectValue()["publicKeys"].ArrayValue()
	if len(publicKeys) != 1 || publicKeys[0].ObjectValue()["keyData"].StringValue() != router.ProvisioningKey ||
		publicKeys[0].ObjectValue()["path"].StringValue() != "/home/laboperator/.ssh/authorized_keys" {
		t.Fatal("Azure provisioning must use the configured public key")
	}
	cloud, err := base64.StdEncoding.DecodeString(osProfile["customData"].StringValue())
	if err != nil {
		t.Fatal(err)
	}
	text := string(cloud)
	var parsed struct {
		RunCmd []string `yaml:"runcmd"`
	}
	if err := yaml.Unmarshal(cloud, &parsed); err != nil || len(parsed.RunCmd) != 1 {
		t.Fatal("router cloud-init must be valid YAML with one fail-closed setup script")
	}
	shell := exec.Command("sh", "-n")
	shell.Stdin = strings.NewReader(parsed.RunCmd[0])
	if err := shell.Run(); err != nil {
		t.Fatalf("router setup shell syntax: %v", err)
	}
	for _, expected := range []string{"systemctl mask", "--ssh=false", "--snat-subnet-routes=true", "--advertise-routes=" + router.Lab.ControlPlaneIP + "/32",
		"tailscale=1.106.6", router.TailscaleClientID, router.TailscaleAudience} {
		if !strings.Contains(text, expected) {
			t.Errorf("router cloud-init missing %q", expected)
		}
	}
	if strings.Contains(text, "TS_AUTHKEY") || strings.Contains(text, "id-token=") {
		t.Fatal("router cloud-init must not include tokens or auth keys")
	}
}

func TestRouterRejectsInvalidInputs(t *testing.T) {
	identity, base := routerFixture(t)
	for _, mutate := range []func(*RouterArgs){
		func(r *RouterArgs) { r.TailscaleClientID = "bad;command" },
		func(r *RouterArgs) { r.TailscaleAudience = "not-a-uuid" },
		func(r *RouterArgs) { r.ProvisioningKey = "invalid-key" },
		func(r *RouterArgs) { r.ProvisioningKey = "" },
		func(r *RouterArgs) { r.ProvisioningKey += " comment" },
		func(r *RouterArgs) { r.ProvisioningKey += "\n" + r.ProvisioningKey },
		func(r *RouterArgs) { r.VMSize = "bad-size" },
		func(r *RouterArgs) { r.SubnetID = strings.Replace(r.SubnetID, r.SubscriptionID, "another", 1) },
		func(r *RouterArgs) { r.BackendPoolID += "/extra" },
	} {
		r := base
		mutate(&r)
		if err := r.Validate(identity); err == nil {
			t.Fatal("invalid router configuration must be rejected")
		}
	}
}
