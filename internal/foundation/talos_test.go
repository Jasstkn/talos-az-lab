package foundation

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"golang.org/x/crypto/ssh"
)

func talosFixture(t *testing.T) TalosArgs {
	t.Helper()
	lab, err := config.Load("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	return TalosArgs{
		Lab: lab, ResourceGroup: lab.Name, Enabled: true,
		Version:         "v1.14.9",
		ImageURL:        "https://factory.talos.dev/image/376567988ad370138ad8b2698212367b8edcb69b5fd68c80be1f2ec7d603b4ba/v1.14.9/azure-amd64.vhd",
		ProvisioningKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
		NICIDs: []string{
			"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/controlplane",
			"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/worker-01",
			"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/worker-02",
		},
	}
}

func TestTalosDisabledCreatesNoResources(t *testing.T) {
	a := talosFixture(t)
	a.Enabled = false
	m := &mocks{}
	if err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Talos(ctx, a) },
		pulumi.WithMocks("talos", "test", m)); err != nil {
		t.Fatal(err)
	}
	if len(m.byType("azure-native:compute:Image")) != 0 ||
		len(m.byType("azure-native:compute:VirtualMachine")) != 0 {
		t.Fatal("disabled Talos project must create no infrastructure resources")
	}
}

func TestTalosMaintenanceModeVMs(t *testing.T) {
	a := talosFixture(t)
	m := &mocks{}
	if err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Talos(ctx, a) },
		pulumi.WithMocks("talos", "test", m)); err != nil {
		t.Fatal(err)
	}
	images := m.byType("azure-native:compute:Image")
	vms := m.byType("azure-native:compute:VirtualMachine")
	if len(images) != 1 || len(vms) != 3 {
		t.Fatal("enabled Talos project must create one pinned image and three VMs")
	}
	for _, vm := range vms {
		input := vm.Inputs
		if input["storageProfile"].ObjectValue()["imageReference"].ObjectValue()["id"].IsNull() {
			t.Fatal("Talos VM must use the pinned managed image")
		}
		osProfile := input["osProfile"].ObjectValue()
		if osProfile["customData"].IsNull() == false {
			t.Fatal("Talos maintenance-mode VMs must not receive secret custom data")
		}
		if osProfile["linuxConfiguration"].ObjectValue()["disablePasswordAuthentication"].BoolValue() != true {
			t.Fatal("Talos VM passwords must be disabled")
		}
		nic := input["networkProfile"].ObjectValue()["networkInterfaces"].ArrayValue()[0].ObjectValue()
		if !nic["publicIPAddress"].IsNull() {
			t.Fatal("Talos VM NIC must not have a public IP")
		}
	}
}

func TestTalosRejectsInvalidInputs(t *testing.T) {
	a := talosFixture(t)
	for _, mutate := range []func(*TalosArgs){
		func(a *TalosArgs) { a.ImageURL = "http://factory.talos.dev/image/talos/v1.14.9/azure-amd64.vhd" },
		func(a *TalosArgs) { a.ImageURL = "https://example.com/azure-amd64.vhd" },
		func(a *TalosArgs) { a.Version = "latest" },
		func(a *TalosArgs) { a.ProvisioningKey = "invalid" },
		func(a *TalosArgs) { a.NICIDs = nil },
		func(a *TalosArgs) { a.ResourceGroup = "other" },
	} {
		r := a
		mutate(&r)
		if err := r.Validate(); err == nil {
			t.Fatal("invalid Talos configuration must be rejected")
		}
	}
}
