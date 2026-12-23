package teardown

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/Jasstkn/talos-az-lab/internal/deploy"
	"github.com/Jasstkn/talos-az-lab/internal/foundation"
	"golang.org/x/crypto/ssh"
)

const (
	subscription = "sub"
	tenant       = "tenant"
	group        = "talos-az-lab"
)

func checkpointFixture(protected bool, remaining bool) []byte {
	provider := urnPrefix + "pulumi:providers:azure-native::default_3_32_2"
	talosProvider := urnPrefix + "pulumi:providers:talos::default_0_13_0_beta_1"
	cert := base64.StdEncoding.EncodeToString([]byte("test-public-ca"))
	secrets, _ := json.Marshal(map[string]any{"certs": map[string]any{"k8s": map[string]any{"cert": cert}}})
	resources := []map[string]any{
		{"type": "pulumi:pulumi:Stack", "urn": urnPrefix + "pulumi:pulumi:Stack::talos-az-lab-talos-dev"},
		{"type": "pulumi:providers:azure-native", "urn": provider, "inputs": map[string]any{"subscriptionId": subscription, "tenantId": tenant}},
		{"type": "pulumi:providers:talos", "urn": talosProvider, "inputs": map[string]any{"version": "0.13.0-beta.1"}},
		{"type": "talos:index/machineSecrets:MachineSecrets", "urn": machineSecretsURN, "protect": true,
			"outputs": map[string]any{"machineSecrets": map[string]any{"plaintext": string(secrets)}}},
	}
	if remaining {
		resources = append(resources,
			map[string]any{"type": "azure-native:compute:Image", "urn": urnPrefix + "azure-native:compute:Image::talos-azure-amd64",
				"id": computeID("images/talos-1-15-0"), "provider": provider + "::id"},
			map[string]any{"type": "talos:index/machineBootstrap:MachineBootstrap", "urn": urnPrefix + "talos:index/machineBootstrap:MachineBootstrap::etcd-bootstrap",
				"protect": protected, "provider": talosProvider + "::id"},
		)
		for _, name := range []string{"controlplane-0", "worker-01", "worker-02"} {
			resources = append(resources, map[string]any{
				"type": "azure-native:compute:VirtualMachine", "urn": urnPrefix + "azure-native:compute:VirtualMachine::" + name,
				"id": computeID("virtualMachines/" + name), "provider": provider + "::id",
				"inputs": map[string]any{
					"networkProfile": map[string]any{"networkInterfaces": []any{map[string]any{"id": nicID(name), "deleteOption": "Detach"}}},
					"storageProfile": map[string]any{"osDisk": map[string]any{"deleteOption": "Delete"}, "dataDisks": []any{}},
				},
			})
		}
	}
	data, _ := json.Marshal(map[string]any{"deployment": map[string]any{"resources": resources}})
	return data
}

func checkpointWithPKI(bootstrapProtected, remaining, present, protected bool) []byte {
	var state map[string]any
	_ = json.Unmarshal(checkpointFixture(bootstrapProtected, remaining), &state)
	deployment := state["deployment"].(map[string]any)
	resources := deployment["resources"].([]any)
	filtered := make([]any, 0, len(resources))
	for _, item := range resources {
		resource := item.(map[string]any)
		if resource["urn"] == machineSecretsURN {
			if !present {
				continue
			}
			resource["protect"] = protected
		}
		filtered = append(filtered, resource)
	}
	deployment["resources"] = filtered
	data, _ := json.Marshal(state)
	return data
}

func platformFixture(endpoint string, protected, providerPresent, releasePresent bool) []byte {
	resources := []map[string]any{{"urn": platformRoot, "type": "pulumi:pulumi:Stack"}}
	if providerPresent {
		ca := base64.StdEncoding.EncodeToString([]byte("test-public-ca"))
		config := fmt.Sprintf("clusters:\n- cluster:\n    server: %s\n    certificate-authority-data: %s\n", endpoint, ca)
		plain, _ := json.Marshal(config)
		resources = append(resources, map[string]any{
			"urn": platformProvider, "type": "pulumi:providers:kubernetes",
			"inputs": map[string]any{"kubeconfig": map[string]any{"plaintext": string(plain)}},
		})
	}
	if releasePresent {
		resources = append(resources, map[string]any{
			"urn": platformRelease, "type": "kubernetes:helm.sh/v3:Release", "provider": platformProvider + "::id",
			"protect": protected, "inputs": map[string]any{"name": "cilium", "namespace": "kube-system"},
		})
	}
	data, _ := json.Marshal(map[string]any{"deployment": map[string]any{"resources": resources}})
	return data
}

func computeID(suffix string) string {
	return "/subscriptions/" + subscription + "/resourceGroups/" + group + "/providers/Microsoft.Compute/" + suffix
}

func nicID(name string) string {
	return "/subscriptions/" + subscription + "/resourceGroups/" + group + "/providers/Microsoft.Network/networkInterfaces/" + name
}

func TestInventoryRequiresExplicitUnprotectionAndExactScope(t *testing.T) {
	protected := checkpointFixture(true, true)
	if _, _, err := inventory(protected, subscription, tenant, group, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := inventory(protected, subscription, tenant, group, false); err == nil {
		t.Fatal("protected bootstrap must block deletion")
	}
	valid := checkpointFixture(false, true)
	targets, vms, err := inventory(valid, subscription, tenant, group, false)
	if err != nil || len(targets) != 5 || len(vms) != 3 {
		t.Fatalf("unexpected inventory: %d targets, %d VMs, %v", len(targets), len(vms), err)
	}
	for _, changed := range [][]byte{
		[]byte(strings.Replace(string(valid), `"deleteOption":"Detach"`, `"deleteOption":"Delete"`, 1)),
		[]byte(strings.Replace(string(valid), `"protect":true`, `"protect":false`, 1)),
		[]byte(strings.Replace(string(valid), `"subscriptionId":"sub"`, `"subscriptionId":"other"`, 1)),
		[]byte(strings.Replace(string(valid), `controlplane-0"`, `management-router"`, 1)),
		[]byte(strings.Replace(string(valid), `"version":"0.13.0-beta.1"`, `"version":"0.14.0"`, 1)),
	} {
		if _, _, err := inventory(changed, subscription, tenant, group, false); err == nil {
			t.Fatal("unsafe or unexpected checkpoint was accepted")
		}
	}
}

func previewFixture(targets []string) []byte {
	var steps []map[string]string
	steps = append(steps, map[string]string{"op": "same", "urn": urnPrefix + "pulumi:pulumi:Stack::talos-az-lab-talos-dev"})
	for _, target := range targets {
		steps = append(steps, map[string]string{"op": "delete", "urn": target})
	}
	data, _ := json.Marshal(map[string]any{"steps": steps})
	return data
}

func TestVerifyPreviewRejectsUnexpectedChanges(t *testing.T) {
	targets, _, err := inventory(checkpointFixture(false, true), subscription, tenant, group, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyPreview(previewFixture(targets), targets, false); err != nil {
		t.Fatal(err)
	}
	for _, preview := range [][]byte{
		previewFixture(targets[:len(targets)-1]),
		previewFixture(append(targets, "urn:unexpected")),
		[]byte(strings.Replace(string(previewFixture(targets)), `"op":"delete"`, `"op":"update"`, 1)),
	} {
		if err := verifyPreview(preview, targets, false); err == nil {
			t.Fatal("unsafe preview was accepted")
		}
	}
}

func TestPlatformMustMatchClusterAndBeUnprotected(t *testing.T) {
	ca, err := kubernetesCA(checkpointFixture(true, true))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "https://10.10.0.4:6443"
	fixture := platformFixture(endpoint, true, true, true)
	if provider, release, err := inspectPlatform(fixture, ca, endpoint, false); err != nil || !provider || !release {
		t.Fatalf("valid platform not accepted: %v", err)
	}
	if _, _, err := inspectPlatform(fixture, ca, endpoint, true); err == nil {
		t.Fatal("protected release must not be removed")
	}
	unprotected := platformFixture(endpoint, false, true, true)
	for _, invalid := range []struct {
		ca       []byte
		endpoint string
	}{
		{[]byte("different-ca"), endpoint},
		{ca, "https://10.10.0.5:6443"},
	} {
		if _, _, err := inspectPlatform(unprotected, invalid.ca, invalid.endpoint, true); err == nil {
			t.Fatal("platform belonging to another cluster was accepted")
		}
	}
}

func settings(t *testing.T) deploy.Settings {
	t.Helper()
	lab, err := os.ReadFile("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	return deploy.Settings{
		BootstrapConfig: `encryptionsalt: test
config:
  lab:approvedToProvision: "true"
  lab:subscriptionID: sub
  lab:tenantID: tenant
  lab:githubRepository: owner/repo
  lab:githubOwnerID: "123"
  lab:githubRepositoryID: "456"
  lab:githubEnvironment: bootstrap
  lab:githubIdentityName: github
  lab:budgetEmail: {secure: ciphertext}
`,
		InfrastructureConfig: `secretsprovider: azurekeyvault://vault.vault.azure.net/keys/infrastructure
encryptedkey: ciphertext
config: {lab:approvedToProvision: "true", azure-native:subscriptionId: sub, azure-native:tenantId: tenant, lab:configFile: ../../.local/lab.dev.json}
`,
		ManagementConfig: `secretsprovider: azurekeyvault://vault.vault.azure.net/keys/management
encryptedkey: ciphertext
config: {lab:approvedToProvision: "true", azure-native:subscriptionId: sub, azure-native:tenantId: tenant}
`,
		TalosConfig: `secretsprovider: azurekeyvault://vault.vault.azure.net/keys/talos
encryptedkey: ciphertext
config: {lab:approvedToProvision: "true", azure-native:subscriptionId: sub, azure-native:tenantId: tenant, lab:configFile: ../../.local/lab.dev.json, lab:enableTalosNodes: "false"}
`,
		LabConfig: string(lab), Repository: "owner/repo", RepositoryOwnerID: "123", RepositoryID: "456",
		SubscriptionID: subscription, TenantID: tenant, VaultName: "vault",
	}
}

func workspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "infra", "talos"), 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func azureSettings(t *testing.T) deploy.Settings {
	t.Helper()
	s := settings(t)
	lab, err := config.Decode(strings.NewReader(s.LabConfig))
	if err != nil {
		t.Fatal(err)
	}
	lab.BootstrapSubnetCIDR = "10.10.2.0/24"
	encoded, err := json.Marshal(lab)
	if err != nil {
		t.Fatal(err)
	}
	s.LabConfig = string(encoded)
	prefix := "/subscriptions/" + subscription + "/resourceGroups/" + lab.Name + "/providers/"
	s.TalosConfig = fmt.Sprintf(`secretsprovider: azurekeyvault://vault.vault.azure.net/keys/talos
encryptedkey: ciphertext
config:
  azure-native:subscriptionId: sub
  azure-native:tenantId: tenant
  lab:configFile: ../../.local/lab.dev.json
  lab:approvedToProvision: "true"
  lab:enableTalosNodes: "true"
  lab:bootstrapCluster: "true"
  lab:bootstrapMode: azure
  lab:talosVersion: v1.15.0
  lab:kubernetesVersion: v1.36.8
  lab:bootstrapSubnetID: %sMicrosoft.Network/virtualNetworks/vnet/subnets/bootstrap
  lab:bootstrapIdentityID: %sMicrosoft.ManagedIdentity/userAssignedIdentities/%s-bootstrap
  lab:bootstrapScriptStorageAccount: %s
  lab:bootstrapMarkerStorageAccount: %s
  lab:bootstrapMarkerContainer: bootstrap-markers
`, prefix, prefix, lab.Name, foundation.BootstrapStorageName("s", subscription, lab.Name),
		foundation.BootstrapStorageName("m", subscription, lab.Name))
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	s.TalosProvisioningKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	return s
}

func TestTeardownStagesAndGuardsExecution(t *testing.T) {
	suspended, destroyed := false, false
	protected, pkiProtected, pkiPresent := true, true, true
	providerPresent, releasePresent, platformPresent, platformProtected := true, true, true, true
	unsafePreview := false
	s := settings(t)
	lab, err := config.Decode(strings.NewReader(s.LabConfig))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "https://" + lab.ControlPlaneIP + ":6443"
	azure := func(_ context.Context, args ...string) ([]byte, error) {
		switch {
		case (args[0] == "vm" || args[0] == "disk") && args[1] == "list":
			return []byte(`["management-router"]`), nil
		case args[0] == "vm" && args[1] == "show":
			id := args[3]
			name := id[strings.LastIndex(id, "/")+1:]
			disk := name + "_disk1_example"
			return []byte(fmt.Sprintf(`{"id":%q,"nics":[{"id":%q,"deleteOption":"Detach"}],"osDisk":{"deleteOption":"Delete","name":%q,"managedDisk":{"id":%q}},"dataDisks":[]}`, id, nicID(name), disk, computeID("disks/"+disk))), nil
		case args[1] == "container":
			return []byte(`{"exists":true}`), nil
		case args[2] == "upload":
			suspended = true
			return nil, nil
		case args[2] == "show":
			return []byte(`"fixture-etag"`), nil
		case args[2] == "delete":
			suspended = false
			return nil, nil
		default:
			return []byte(fmt.Sprintf(`{"exists":%t}`, suspended)), nil
		}
	}
	runner := func(_ context.Context, dir string, args ...string) ([]byte, error) {
		isPlatform := filepath.Base(dir) == "platform"
		if isPlatform && args[0] == "stack" && args[1] == "ls" {
			if platformPresent {
				return []byte(`[{"name":"dev"}]`), nil
			}
			return []byte(`[]`), nil
		}
		if args[0] == "stack" && args[1] == "export" {
			if isPlatform {
				return platformFixture(endpoint, platformProtected, providerPresent, releasePresent), nil
			}
			return checkpointWithPKI(protected, !destroyed, pkiPresent, pkiProtected), nil
		}
		if isPlatform && args[0] == "state" && args[1] == "remove" {
			switch args[2] {
			case platformRelease:
				releasePresent = false
			case platformProvider:
				providerPresent = false
			default:
				t.Fatal("unexpected platform state removal")
			}
		}
		if isPlatform && args[0] == "stack" && args[1] == "rm" {
			if releasePresent || providerPresent {
				t.Fatal("platform stack removed before its resources")
			}
			platformPresent = false
		}
		if args[0] == "preview" {
			if !contains(args, "--save-plan") {
				t.Fatal("preview must save a plan")
			}
			var targets []string
			for i, arg := range args {
				if arg == "--target" {
					targets = append(targets, args[i+1])
				}
			}
			if unsafePreview {
				targets = append(targets, "urn:router")
			}
			return previewFixture(targets), nil
		}
		if args[0] == "up" {
			if !contains(args, "--plan") {
				t.Fatal("update must enforce the reviewed plan")
			}
			if contains(args, machineSecretsURN) {
				pkiPresent = false
			} else {
				destroyed = true
			}
		}
		return nil, nil
	}
	run := func(phase, confirmation string) error {
		return Run(context.Background(), workspace(t), "storage123", phase, confirmation, s, runner, azure)
	}
	if err := run("delete", "DELETE CLUSTER"); err == nil || destroyed {
		t.Fatal("unprepared and protected deletion must fail")
	}
	protected = false
	if err := run("delete", "DELETE CLUSTER"); err == nil || destroyed {
		t.Fatal("deletion without a suspension marker must fail")
	}
	protected = true
	if err := run("prepare", "wrong"); err == nil || suspended {
		t.Fatal("invalid confirmation must fail before suspension")
	}
	if err := run("prepare", "DELETE CLUSTER"); err != nil || !suspended || destroyed {
		t.Fatalf("preparation must only suspend deployment: %v", err)
	}
	if err := run("delete", "DELETE CLUSTER"); err == nil || destroyed {
		t.Fatal("protected bootstrap must prevent deletion")
	}
	protected = false
	if err := run("delete", "DELETE CLUSTER"); err == nil || destroyed {
		t.Fatal("protected platform release must prevent deletion")
	}
	platformProtected = false
	unsafePreview = true
	if err := run("delete", "DELETE CLUSTER"); err == nil || destroyed {
		t.Fatal("unexpected preview deletion must block execution")
	}
	unsafePreview = false
	if err := run("delete", "DELETE CLUSTER"); err != nil || !destroyed || !suspended || platformPresent {
		t.Fatalf("guarded deletion failed: %v", err)
	}
	if err := run("purge-pki", "DELETE CLUSTER"); err == nil || !pkiPresent {
		t.Fatal("protected PKI must prevent removal")
	}
	pkiProtected = false
	if err := run("purge-pki", "DELETE CLUSTER"); err != nil || pkiPresent {
		t.Fatalf("guarded PKI deletion failed: %v", err)
	}
	if err := run("resume", "RECREATE CLUSTER"); err == nil || !suspended {
		t.Fatal("recreation without Azure-side bootstrap must fail")
	}
	s = azureSettings(t)
	if err := run("resume", "RECREATE CLUSTER"); err != nil || suspended {
		t.Fatalf("fresh Azure-side bootstrap could not be resumed: %v", err)
	}
}

func TestVerifyVMsRejectsDrift(t *testing.T) {
	err := verifyVMs(context.Background(), func(context.Context, ...string) ([]byte, error) {
		return []byte(`{"id":"vm","nics":[{"id":"router","deleteOption":"Delete"}],"osDisk":{"deleteOption":"Delete"},"dataDisks":[]}`), nil
	}, []vm{{ID: "vm", NIC: "node"}})
	if err == nil {
		t.Fatal("unsafe live NIC drift must block deletion")
	}
}
