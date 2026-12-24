package deploy

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/Jasstkn/talos-az-lab/internal/foundation"
	"golang.org/x/crypto/ssh"
)

func fixture(t *testing.T) Settings {
	t.Helper()
	data, err := os.ReadFile("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	return Settings{
		BootstrapConfig: `encryptionsalt: test
config:
  lab:approvedToProvision: "true"
  lab:subscriptionID: sub
  lab:tenantID: tenant
  lab:githubRepository: owner/repo
  lab:githubOwnerID: "123"
  lab:githubRepositoryID: "456"
  lab:githubEnvironment: lab
  lab:githubIdentityName: github
  lab:budgetEmail:
    secure: ciphertext
`,
		InfrastructureConfig: `secretsprovider: azurekeyvault://vault.vault.azure.net/keys/infrastructure/version
encryptedkey: ciphertext
config:
  lab:approvedToProvision: "true"
  azure-native:subscriptionId: sub
  azure-native:tenantId: tenant
  lab:configFile: ../../.local/lab.dev.json
`,
		ManagementConfig: `secretsprovider: azurekeyvault://vault.vault.azure.net/keys/management
encryptedkey: ciphertext
config:
  lab:approvedToProvision: "true"
  azure-native:subscriptionId: sub
  azure-native:tenantId: tenant
`,
		LabConfig: string(data), Repository: "owner/repo", RepositoryOwnerID: "123", RepositoryID: "456",
		SubscriptionID: "sub", TenantID: "tenant", VaultName: "vault",
	}
}

func talosSettings(t *testing.T) Settings {
	t.Helper()
	s := fixture(t)
	s.TalosConfig = `secretsprovider: azurekeyvault://vault.vault.azure.net/keys/talos
encryptedkey: ciphertext
config:
  azure-native:subscriptionId: sub
  azure-native:tenantId: tenant
  lab:configFile: ../../.local/lab.dev.json
  lab:approvedToProvision: "true"
  lab:enableTalosNodes: "true"
  lab:resourceGroup: talos-az-lab
  lab:talosVersion: v1.15.0
  lab:kubernetesVersion: v1.36.8
`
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

func TestDeployRejectsMismatchedScopesBeforeRunning(t *testing.T) {
	s := fixture(t)
	s.Repository = "other/repo"
	run := false
	err := Deploy(context.Background(), t.TempDir(), s, func(context.Context, string, ...string) (string, error) {
		run = true
		return "", nil
	}, nil)
	if err == nil || run {
		t.Fatal("mismatched federation scope must fail before invoking Pulumi")
	}

}

func TestDeployRejectsPreviousEnvironment(t *testing.T) {
	s := fixture(t)
	s.BootstrapConfig = strings.Replace(s.BootstrapConfig, "lab:githubEnvironment: lab", "lab:githubEnvironment: bootstrap", 1)
	if err := s.Validate(); err == nil {
		t.Fatal("deployment must reject the old GitHub environment")
	}
}

func TestNormalDeployRejectsClusterSecretDeletion(t *testing.T) {
	s := talosSettings(t)
	s.TalosConfig += "  lab:deleteClusterSecrets: \"true\"\n"
	if err := s.Validate(); err == nil {
		t.Fatal("normal deployment must reject cluster secret deletion")
	}
}

func TestDeployRejectsMismatchedRepositoryIDs(t *testing.T) {
	for _, mutate := range []func(*Settings){
		func(s *Settings) { s.RepositoryOwnerID = "999" },
		func(s *Settings) { s.RepositoryID = "999" },
	} {
		s := fixture(t)
		mutate(&s)
		if err := s.Validate(); err == nil {
			t.Fatal("mismatched immutable repository IDs must fail preflight")
		}
	}
}

func TestDeployRunsProjectsInOrderAndStopsOnFailure(t *testing.T) {
	root := t.TempDir()
	s := fixture(t)
	var calls []string
	err := Deploy(context.Background(), root, s, func(_ context.Context, dir string, args ...string) (string, error) {
		calls = append(calls, filepath.Base(dir)+":"+args[0])
		if filepath.Base(dir) == "infrastructure" && args[0] == "preview" {
			return "", errors.New("preview failed")
		}
		return "", nil
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "infrastructure preview") {
		t.Fatalf("expected infrastructure preview failure, got %v", err)
	}
	want := "bootstrap:login,bootstrap:stack,bootstrap:preview,bootstrap:up,infrastructure:login,infrastructure:stack,infrastructure:preview"
	if got := strings.Join(calls, ","); got != want {
		t.Fatalf("unexpected commands: %s", got)
	}
	for _, path := range []string{".local/lab.dev.json", "infra/bootstrap/Pulumi.dev.yaml", "infra/infrastructure/Pulumi.dev.yaml", "infra/management/Pulumi.dev.yaml"} {
		info, err := os.Stat(filepath.Join(root, path))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Errorf("%s must exist with mode 0600", path)
		}
	}
}

func TestDeployRunsAllProjects(t *testing.T) {
	var calls []string
	err := Deploy(context.Background(), t.TempDir(), fixture(t), func(_ context.Context, dir string, args ...string) (string, error) {
		calls = append(calls, filepath.Base(dir)+":"+args[0])
		return "", nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "bootstrap:login,bootstrap:stack,bootstrap:preview,bootstrap:up," +
		"infrastructure:login,infrastructure:stack,infrastructure:preview,infrastructure:up," +
		"management:login,management:stack,management:preview,management:up"
	if got := strings.Join(calls, ","); got != want {
		t.Fatalf("unexpected commands: %s", got)
	}
}

func TestDeployStagesTalosImageAndSetsSecretSafeConfig(t *testing.T) {
	s := talosSettings(t)
	lab, err := config.Decode(strings.NewReader(s.LabConfig))
	if err != nil {
		t.Fatal(err)
	}
	accountName := foundation.TalosImageStorageName(s.SubscriptionID, lab.Name)
	imageURL := "https://" + accountName + ".blob.core.windows.net/talos-images/" + foundation.TalosImageBlobName("v1.15.0")
	outputs := `{"resourceGroup":"talos-az-lab","location":"swedencentral","controlplane-0NIC":"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/controlplane-0","worker-01NIC":"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/worker-01","worker-02NIC":"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/worker-02","imageStorageAccountName":"` + accountName + `"}`
	staged := false
	var calls []string
	err = Deploy(context.Background(), t.TempDir(), s, func(_ context.Context, dir string, args ...string) (string, error) {
		calls = append(calls, filepath.Base(dir)+":"+strings.Join(args, " "))
		if filepath.Base(dir) == "infrastructure" && len(args) > 2 && args[0] == "stack" && args[1] == "output" {
			return outputs, nil
		}
		return "", nil
	}, nil, func(_ context.Context, account, version string, bootstrapClient bool) (string, error) {
		staged = account == accountName && version == "v1.15.0" && !bootstrapClient
		return imageURL, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(calls, "\n")
	for _, expected := range []string{
		"infrastructure:config set lab:enableTalosImageStorage true",
		"talos:config set lab:talosImageURL " + imageURL,
		"talos:config set lab:controlplaneNIC",
		"talos:preview",
	} {
		if !strings.Contains(joined, expected) {
			t.Errorf("deployment is missing %q", expected)
		}
	}
	if !staged {
		t.Fatal("deployment must stage the pinned VHD after infrastructure is ready")
	}
}

func TestDeployRejectsTalosWithoutProvisioningKey(t *testing.T) {
	s := talosSettings(t)
	s.TalosProvisioningKey = ""
	called := false
	err := Deploy(context.Background(), t.TempDir(), s, func(context.Context, string, ...string) (string, error) {
		called = true
		return "", nil
	}, nil)
	if err == nil || called {
		t.Fatal("Talos deployment must fail preflight without a canonical public provisioning key")
	}
}

func TestDeployRejectsInvalidTalosBootstrapFlag(t *testing.T) {
	for _, line := range []string{
		"  lab:bootstrapCluster: invalid\n",
		"  lab:enableTalosNodes: \"false\"\n  lab:bootstrapCluster: \"true\"\n",
		"  lab:enableTalosNodes: \"false\"\n  lab:bootstrapMode: azure\n",
		"  lab:bootstrapMode: invalid\n",
	} {
		s := talosSettings(t)
		if strings.Contains(line, "enableTalosNodes") {
			s.TalosConfig = strings.Replace(s.TalosConfig, "  lab:enableTalosNodes: \"true\"\n", "", 1)
		}
		s.TalosConfig += line
		if err := s.Validate(); err == nil {
			t.Fatal("invalid or node-disabled bootstrap must fail preflight")
		}
	}
}

func TestAzureBootstrapStackGuard(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		valid        bool
	}{
		{"fresh", `{"project":"talos-az-lab-talos","resources":[]}`, true},
		{"completed", `{"project":"talos-az-lab-talos","resources":[{"name":"controlplane-0","type":"azure-native:compute:VirtualMachine"},{"name":"etcd-bootstrap-azure","type":"azure-native:resources:Deployment"}]}`, true},
		{"existing vm", `{"project":"talos-az-lab-talos","resources":[{"name":"controlplane-0","type":"azure-native:compute:VirtualMachine"}]}`, false},
		{"legacy bootstrap", `{"project":"talos-az-lab-talos","resources":[{"name":"etcd-bootstrap","type":"talos:index/machineBootstrap:MachineBootstrap"}]}`, false},
		{"legacy and new", `{"project":"talos-az-lab-talos","resources":[{"name":"etcd-bootstrap","type":"talos:index/machineBootstrap:MachineBootstrap"},{"name":"etcd-bootstrap-azure","type":"azure-native:resources:Deployment"}]}`, false},
		{"missing resources", `{"project":"talos-az-lab-talos"}`, false},
		{"incomplete resource", `{"project":"talos-az-lab-talos","resources":[{}]}`, false},
		{"wrong project", `{"project":"other","resources":[]}`, false},
		{"invalid", `invalid`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAzureBootstrapStack(tc.output)
			if (err == nil) != tc.valid {
				t.Fatalf("guard accepted=%v, error=%v", err == nil, err)
			}
		})
	}
}

func azureTalosSettings(t *testing.T) Settings {
	t.Helper()
	s := talosSettings(t)
	s.LabConfig = strings.Replace(s.LabConfig, `"nodeCIDR": "10.10.1.0/24",`, `"nodeCIDR": "10.10.1.0/24", "bootstrapSubnetCIDR": "10.10.2.0/24",`, 1)
	s.TalosConfig += `  lab:bootstrapCluster: "true"
  lab:bootstrapMode: azure
  lab:bootstrapSubnetID: /subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/virtualNetworks/vnet/subnets/bootstrap
  lab:bootstrapIdentityID: /subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.ManagedIdentity/userAssignedIdentities/talos-az-lab-bootstrap
  lab:bootstrapScriptStorageAccount: ` + foundation.BootstrapStorageName("s", s.SubscriptionID, "talos-az-lab") + `
  lab:bootstrapMarkerStorageAccount: ` + foundation.BootstrapStorageName("m", s.SubscriptionID, "talos-az-lab") + `
  lab:bootstrapMarkerContainer: bootstrap-markers
`
	return s
}

func TestDeployRejectsExistingClusterBeforeProvisioningAzureBootstrap(t *testing.T) {
	s := azureTalosSettings(t)
	var calls []string
	err := Deploy(context.Background(), t.TempDir(), s, func(_ context.Context, dir string, args ...string) (string, error) {
		calls = append(calls, filepath.Base(dir)+":"+strings.Join(args, " "))
		if len(args) > 1 && args[0] == "stack" && args[1] == "--output" {
			return `{"project":"talos-az-lab-talos","resources":[{"name":"etcd-bootstrap","type":"talos:index/machineBootstrap:MachineBootstrap"}]}`, nil
		}
		return "", nil
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "existing Talos bootstrap resource") {
		t.Fatalf("expected existing cluster to be rejected, got %v", err)
	}
	for _, call := range calls {
		if strings.Contains(call, ":up") || strings.Contains(call, ":preview") {
			t.Fatal("existing cluster must be rejected before any project provisioning")
		}
	}
}

func TestAzureBootstrapRejectsEnabledEgress(t *testing.T) {
	s := azureTalosSettings(t)
	s.InfrastructureConfig += "  lab:enableBootstrapEgress: \"true\"\n"
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "enableBootstrapEgress") {
		t.Fatalf("enabled bootstrap egress must fail before deployment, got %v", err)
	}
}

func TestDeployRunsAzureBootstrapWithVerifiedInfrastructure(t *testing.T) {
	s := azureTalosSettings(t)
	outputs := azureInfrastructureOutputs()
	var calls []string
	err := Deploy(context.Background(), t.TempDir(), s, func(_ context.Context, dir string, args ...string) (string, error) {
		calls = append(calls, filepath.Base(dir)+":"+strings.Join(args, " "))
		if filepath.Base(dir) == "talos" && len(args) > 1 && args[0] == "stack" && args[1] == "--output" {
			return `{"project":"talos-az-lab-talos","resources":[]}`, nil
		}
		if filepath.Base(dir) == "infrastructure" && len(args) > 1 && args[0] == "stack" && args[1] == "output" {
			return outputs, nil
		}
		return "", nil
	}, nil, func(_ context.Context, account, version string, bootstrapClient bool) (string, error) {
		if !bootstrapClient {
			t.Error("Azure bootstrap requires staging the Talos client")
		}
		return "https://" + account + ".blob.core.windows.net/talos-images/" + foundation.TalosImageBlobName(version), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(calls, "\n")
	if !strings.HasPrefix(calls[0], "talos:login ") ||
		!strings.Contains(joined, "talos:up --stack dev") ||
		strings.Contains(joined, "lab:enableBootstrapEgress true") {
		t.Fatal("deployment must guard the fresh stack without enabling bootstrap internet egress")
	}
}

func TestDeployClusterDoesNotUpdateSharedStacks(t *testing.T) {
	s := azureTalosSettings(t)
	var calls []string
	err := DeployCluster(context.Background(), t.TempDir(), s, func(_ context.Context, dir string, args ...string) (string, error) {
		project := filepath.Base(dir)
		calls = append(calls, project+":"+strings.Join(args, " "))
		if project == "talos" && len(args) > 1 && args[0] == "stack" && args[1] == "--output" {
			return `{"project":"talos-az-lab-talos","resources":[]}`, nil
		}
		if project == "infrastructure" && len(args) > 1 && args[0] == "stack" && args[1] == "output" {
			return azureInfrastructureOutputs(), nil
		}
		return "", nil
	}, func(_ context.Context, account, version string, _ bool) (string, error) {
		return "https://" + account + ".blob.core.windows.net/talos-images/" + foundation.TalosImageBlobName(version), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "bootstrap:") || strings.HasPrefix(call, "management:") ||
			strings.HasPrefix(call, "infrastructure:up ") || strings.HasPrefix(call, "infrastructure:preview ") ||
			strings.HasPrefix(call, "infrastructure:config ") {
			t.Fatalf("cluster creation must not update shared stacks: %s", call)
		}
	}
	if !strings.Contains(strings.Join(calls, "\n"), "talos:up --stack dev") {
		t.Fatal("cluster creation must deploy the Talos stack")
	}
}

func azureInfrastructureOutputs() string {
	subnetID := "/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/virtualNetworks/vnet/subnets/bootstrap"
	identityID := "/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.ManagedIdentity/userAssignedIdentities/talos-az-lab-bootstrap"
	imageAccount := foundation.TalosImageStorageName("sub", "talos-az-lab")
	return `{"resourceGroup":"talos-az-lab","location":"swedencentral",` +
		`"controlplane-0NIC":"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/controlplane-0",` +
		`"worker-01NIC":"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/worker-01",` +
		`"worker-02NIC":"/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/networkInterfaces/worker-02",` +
		`"imageStorageAccountName":"` + imageAccount + `",` +
		`"bootstrapSubnetID":"` + subnetID + `","bootstrapIdentityID":"` + identityID + `",` +
		`"bootstrapScriptStorageAccount":"` + foundation.BootstrapStorageName("s", "sub", "talos-az-lab") + `",` +
		`"bootstrapMarkerStorageAccount":"` + foundation.BootstrapStorageName("m", "sub", "talos-az-lab") + `"}`
}

func TestStageTalosImageRejectsUnpinnedInputs(t *testing.T) {
	for _, input := range [][2]string{
		{"invalid", "v1.15.0"},
		{"talosimg0123456789ab", "latest"},
	} {
		if _, err := StageTalosImage(context.Background(), input[0], input[1], false); err == nil {
			t.Fatal("Talos image staging must reject unpinned versions and invalid storage account names")
		}
	}
	if _, err := StageTalosImage(context.Background(), "talosimg0123456789ab", "v1.15.1", true); err == nil {
		t.Fatal("Azure bootstrap must reject a client version without a pinned checksum")
	}
}

func TestTalosClientVerification(t *testing.T) {
	content := []byte("verified binary")
	digest := sha256.Sum256(content)
	for _, tc := range []struct {
		name     string
		input    []byte
		maxSize  int64
		expected bool
	}{
		{"verified", content, 100, true},
		{"tampered", []byte("different binary"), 100, false},
		{"oversize", content, 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dst bytes.Buffer
			err := copyVerifiedTalosClient(&dst, bytes.NewReader(tc.input), hex.EncodeToString(digest[:]), tc.maxSize)
			if (err == nil) != tc.expected {
				t.Fatalf("verification error = %v", err)
			}
		})
	}
}

func TestTalosClientRedirectPolicy(t *testing.T) {
	for _, tc := range []struct {
		url     string
		allowed bool
	}{
		{"https://github.com/release", true},
		{"https://release-assets.githubusercontent.com/binary?signature=example", true},
		{"http://release-assets.githubusercontent.com/binary", false},
		{"https://release-assets.githubusercontent.com.evil.example/binary", false},
		{"https://user@github.com/release", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodGet, tc.url, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := checkTalosClientRedirect(request, nil); (got == nil) != tc.allowed {
				t.Fatalf("redirect allowed = %v, want %v", got == nil, tc.allowed)
			}
		})
	}
}

func TestTalosImageRedirectPolicy(t *testing.T) {
	for _, tt := range []struct {
		url     string
		allowed bool
	}{
		{"https://factory.talos.dev/image", true},
		{"https://assets.factory.talos.dev/assets/image?signature=example", true},
		{"http://assets.factory.talos.dev/assets/image", false},
		{"https://assets.factory.talos.dev.evil.example/image", false},
		{"https://user@assets.factory.talos.dev/image", false},
		{"https://assets.factory.talos.dev:443/image", false},
	} {
		t.Run(tt.url, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodGet, tt.url, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := checkTalosImageRedirect(request, nil); (got == nil) != tt.allowed {
				t.Fatalf("redirect allowed = %v, want %v", got == nil, tt.allowed)
			}
		})
	}
	request, err := http.NewRequest(http.MethodGet, "https://factory.talos.dev/image", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkTalosImageRedirect(request, make([]*http.Request, 10)); err == nil {
		t.Fatal("redirect limit was not enforced")
	}
}

func TestTalosImageDownloadErrorRedactsSignedURL(t *testing.T) {
	cause := errors.New("redirect rejected")
	err := talosImageDownloadError(&url.Error{
		Op:  "Get",
		URL: "https://assets.factory.talos.dev/image?signature=secret",
		Err: cause,
	})
	if strings.Contains(err.Error(), "signature=secret") || !errors.Is(err, cause) {
		t.Fatalf("expected a redacted error preserving its cause: %v", err)
	}
}

func routerSettings(t *testing.T) Settings {
	t.Helper()
	s := fixture(t)
	s.SubscriptionID = "11111111-1111-1111-1111-111111111111"
	s.BootstrapConfig = strings.Replace(s.BootstrapConfig, "lab:subscriptionID: sub", "lab:subscriptionID: "+s.SubscriptionID, 1)
	s.InfrastructureConfig = strings.Replace(s.InfrastructureConfig, "azure-native:subscriptionId: sub", "azure-native:subscriptionId: "+s.SubscriptionID, 1)
	s.ManagementConfig = strings.Replace(s.ManagementConfig, "azure-native:subscriptionId: sub", "azure-native:subscriptionId: "+s.SubscriptionID, 1)
	s.ManagementConfig += "  lab:enableManagementRouter: \"true\"\n  lab:resourceGroup: talos-az-lab\n  lab:location: swedencentral\n"
	s.TailscaleClientID = "test-client-identifier-12345"
	s.TailscaleAudience = "22222222-2222-2222-2222-222222222222"
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	s.RouterProvisioningKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	return s
}

func TestDeploySuppliesRouterNetworkOutputs(t *testing.T) {
	s := routerSettings(t)
	base := "/subscriptions/" + s.SubscriptionID + "/resourceGroups/talos-az-lab/providers/Microsoft.Network/"
	subnet := base + "virtualNetworks/lab/subnets/nodes"
	pool := base + "loadBalancers/egress/backendAddressPools/nodes"
	outputs := `{"subnetID":"` + subnet + `","backendPoolID":"` + pool + `","resourceGroup":"talos-az-lab","location":"swedencentral"}`
	vmID := "/subscriptions/" + s.SubscriptionID + "/resourceGroups/talos-az-lab/providers/Microsoft.Compute/virtualMachines/router"
	var calls []string
	checked := false
	err := Deploy(context.Background(), t.TempDir(), s, func(_ context.Context, dir string, args ...string) (string, error) {
		calls = append(calls, filepath.Base(dir)+":"+strings.Join(args, " "))
		if filepath.Base(dir) == "infrastructure" && len(args) > 1 && args[0] == "stack" && args[1] == "output" {
			return outputs, nil
		}
		if filepath.Base(dir) == "management" && len(args) > 2 && args[0] == "stack" && args[1] == "output" {
			return `"` + vmID + `"`, nil
		}
		return "", nil
	}, func(_ context.Context, id string) error {
		checked = id == vmID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(calls, "\n")
	if !strings.Contains(joined, "management:config set lab:subnetID "+subnet) ||
		!strings.Contains(joined, "management:config set lab:backendPoolID "+pool) ||
		strings.Index(joined, "infrastructure:stack output") > strings.Index(joined, "management:preview") || !checked {
		t.Fatal("management must consume the current infrastructure outputs before preview")
	}
}

func TestDeployRejectsInvalidRouterBeforeUpdating(t *testing.T) {
	for _, mutate := range []func(*Settings){
		func(s *Settings) { s.TailscaleClientID = "bad;command" },
		func(s *Settings) { s.RouterProvisioningKey = "" },
	} {
		s := routerSettings(t)
		mutate(&s)
		called := false
		err := Deploy(context.Background(), t.TempDir(), s, func(context.Context, string, ...string) (string, error) {
			called = true
			return "", nil
		}, nil)
		if err == nil || called {
			t.Fatal("invalid router configuration must fail before Pulumi runs")
		}
	}
}

func TestDeployRejectsUnexpectedRouterNetwork(t *testing.T) {
	s := routerSettings(t)
	calledManagement := false
	err := Deploy(context.Background(), t.TempDir(), s, func(_ context.Context, dir string, args ...string) (string, error) {
		if filepath.Base(dir) == "management" {
			calledManagement = true
		}
		if filepath.Base(dir) == "infrastructure" && len(args) > 1 && args[0] == "stack" && args[1] == "output" {
			return `{"subnetID":"/wrong","backendPoolID":"/wrong","resourceGroup":"talos-az-lab","location":"swedencentral"}`, nil
		}
		return "", nil
	}, func(context.Context, string) error { return nil })
	if err == nil || calledManagement {
		t.Fatal("invalid network outputs must stop deployment before management")
	}
}

func TestDeployRejectsInvalidConfigBeforeRunning(t *testing.T) {
	s := fixture(t)
	s.LabConfig = "{}"
	run := false
	err := Deploy(context.Background(), t.TempDir(), s, func(context.Context, string, ...string) (string, error) {
		run = true
		return "", nil
	}, nil)
	if err == nil || run {
		t.Fatal("invalid configuration must fail before invoking Pulumi")
	}
}

func TestDeployNeverOverwritesExistingConfig(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".local", "lab.dev.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	err := Deploy(context.Background(), root, fixture(t), func(context.Context, string, ...string) (string, error) {
		t.Fatal("Pulumi must not run when configuration exists")
		return "", nil
	}, nil)
	data, readErr := os.ReadFile(path)
	if err == nil || readErr != nil || string(data) != "existing" {
		t.Fatal("existing configuration must be preserved")
	}
}
