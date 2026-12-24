package foundation

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"slices"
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
		Lab: lab, ResourceGroup: lab.Name, SubscriptionID: "sub", Enabled: true,
		Version: "v1.15.0", KubernetesVersion: "v1.36.8",
		ImageURL:        "https://" + TalosImageStorageName("sub", lab.Name) + ".blob.core.windows.net/talos-images/" + TalosImageBlobName("v1.15.0"),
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
	secrets := m.byType("talos:index/machineSecrets:MachineSecrets")
	if len(m.resources) != 1 || len(secrets) != 1 || len(m.byType("azure-native:compute:Image")) != 0 ||
		len(m.byType("azure-native:compute:VirtualMachine")) != 0 {
		t.Fatal("disabled Talos project may persist PKI but must create no billable Azure resources")
	}
	if secrets[0].Inputs["talosVersion"].StringValue() != "v1.15" {
		t.Fatal("persistent PKI must use a stable Talos minor-version contract across patch upgrades")
	}
	foundClientConfig := false
	for _, call := range m.calls {
		if call.Token == "talos:index/getClientConfiguration:getClientConfiguration" {
			foundClientConfig = true
			if call.Args["endpoints"].ArrayValue()[0].StringValue() != a.Lab.ControlPlaneIP {
				t.Fatal("Talos client must target the private control-plane endpoint")
			}
		}
	}
	if !foundClientConfig {
		t.Fatal("disabled stack must generate private Talos client configuration")
	}
}

func TestTalosFirstBootVMs(t *testing.T) {
	a := talosFixture(t)
	m := &mocks{machineConfiguration: "test-machine-configuration"}
	if err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Talos(ctx, a) },
		pulumi.WithMocks("talos", "test", m)); err != nil {
		t.Fatal(err)
	}
	images := m.byType("azure-native:compute:Image")
	vms := m.byType("azure-native:compute:VirtualMachine")
	secrets := m.byType("talos:index/machineSecrets:MachineSecrets")
	if len(images) != 1 || len(vms) != 3 || len(secrets) != 1 {
		t.Fatal("enabled Talos project must create one pinned image, persistent PKI and three VMs")
	}
	if secrets[0].RegisterRPC == nil || !secrets[0].RegisterRPC.GetProtect() ||
		!slices.Contains(secrets[0].RegisterRPC.GetAdditionalSecretOutputs(), "machineSecrets") ||
		!slices.Contains(secrets[0].RegisterRPC.GetAdditionalSecretOutputs(), "clientConfiguration") {
		t.Fatal("persistent Talos secrets and client configuration must be protected and encrypted in state")
	}
	machineTypes := map[string]int{}
	for _, call := range m.calls {
		if call.Token != "talos:index/getMachineConfiguration:getMachineConfiguration" {
			continue
		}
		machineType := call.Args["machineType"].StringValue()
		machineTypes[machineType]++
		patches := call.Args["configPatches"].ArrayValue()
		if len(patches) != 1 || strings.Contains(patches[0].StringValue(), "$patch: delete") ||
			!strings.Contains(patches[0].StringValue(), a.Lab.PodCIDR) ||
			!strings.Contains(patches[0].StringValue(), a.Lab.ServiceCIDR) {
			t.Fatal("each node must retain the default CNI and use configured cluster networks")
		}
		patch := patches[0].StringValue()
		if strings.Contains(patch, "kind: KubeProxyConfig") {
			t.Fatal("the default kube-proxy must not be disabled")
		}
		hasPolicy := strings.Contains(patch, "kubeNetworkPoliciesEnabled: true") &&
			strings.Contains(patch, "--metrics-bind-address=127.0.0.1:9080")
		if hasPolicy != (machineType == "controlplane") {
			t.Fatal("the control plane must enable Flannel policies with loopback-only metrics")
		}
	}
	if machineTypes["controlplane"] != 1 || machineTypes["worker"] != 2 {
		t.Fatal("Talos provider must generate one control-plane and two worker configurations")
	}
	for _, vm := range vms {
		input := vm.Inputs
		if input["storageProfile"].ObjectValue()["imageReference"].ObjectValue()["id"].IsNull() {
			t.Fatal("Talos VM must use the pinned managed image")
		}
		osProfile := input["osProfile"].ObjectValue()
		if osProfile["customData"].IsNull() || !osProfile["customData"].IsSecret() {
			t.Fatal("first-boot machine configuration must be present and marked secret")
		}
		if osProfile["customData"].SecretValue().Element.StringValue() != base64.StdEncoding.EncodeToString([]byte("test-machine-configuration")) {
			t.Fatal("first-boot custom data must contain the encoded machine configuration")
		}
		if osProfile["linuxConfiguration"].ObjectValue()["disablePasswordAuthentication"].BoolValue() != true {
			t.Fatal("Talos VM passwords must be disabled")
		}
		if osProfile["linuxConfiguration"].ObjectValue()["provisionVMAgent"].BoolValue() {
			t.Fatal("Talos VMs must not rely on the Linux VM agent")
		}
		nic := input["networkProfile"].ObjectValue()["networkInterfaces"].ArrayValue()[0].ObjectValue()
		if !nic["publicIPAddress"].IsNull() {
			t.Fatal("Talos VM NIC must not have a public IP")
		}
	}
}

func TestTalosRejectsInvalidCustomDataSizeAndEmptyConfig(t *testing.T) {
	for _, machineConfiguration := range []string{"", strings.Repeat("x", 50*1024)} {
		a := talosFixture(t)
		m := &mocks{machineConfiguration: machineConfiguration}
		if err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Talos(ctx, a) },
			pulumi.WithMocks("talos", "test", m)); err == nil {
			t.Fatal("empty or oversized Talos machine configuration must fail")
		}
	}
}

func TestTalosRejectsInvalidInputs(t *testing.T) {
	a := talosFixture(t)
	for _, mutate := range []func(*TalosArgs){
		func(a *TalosArgs) { a.Version = "latest" },
		func(a *TalosArgs) { a.Version = "v1.14.9" },
		func(a *TalosArgs) { a.KubernetesVersion = "latest" },
		func(a *TalosArgs) { a.KubernetesVersion = "v1.38.0" },
		func(a *TalosArgs) { a.ImageURL = "https://example.com/image.vhd" },
		func(a *TalosArgs) { a.ProvisioningKey = "invalid" },
		func(a *TalosArgs) { a.NICIDs = nil },
		func(a *TalosArgs) { a.NICIDs[0] = "https://example.com/nic" },
		func(a *TalosArgs) { a.ResourceGroup = "other" },
	} {
		r := a
		mutate(&r)
		if err := r.Validate(); err == nil {
			t.Fatal("invalid Talos configuration must be rejected")
		}
	}
}

func TestTalosBootstrapIsOptInAndProtected(t *testing.T) {
	a := talosFixture(t)
	a.Bootstrap = true
	m := &mocks{machineConfiguration: "test-machine-configuration"}
	if err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Talos(ctx, a) },
		pulumi.WithMocks("talos", "test", m)); err != nil {
		t.Fatal(err)
	}
	bootstraps := m.byType("talos:index/machineBootstrap:MachineBootstrap")
	if len(bootstraps) != 1 || bootstraps[0].RegisterRPC == nil || !bootstraps[0].RegisterRPC.GetProtect() {
		t.Fatal("enabled bootstrap must create one protected bootstrap resource")
	}
	bootstrap := bootstraps[0]
	if bootstrap.Inputs["node"].StringValue() != a.Lab.ControlPlaneIP ||
		bootstrap.Inputs["endpoint"].StringValue() != a.Lab.ControlPlaneIP ||
		!bootstrap.Inputs["clientConfiguration"].IsSecret() ||
		len(bootstrap.RegisterRPC.GetDependencies()) == 0 {
		t.Fatal("bootstrap must depend on the control-plane VM and use private, secret credentials")
	}
	a.Enabled = false
	if err := a.Validate(); err == nil {
		t.Fatal("bootstrap must not be enabled without nodes")
	}
}
