package create

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/Jasstkn/talos-az-lab/internal/deploy"
	"github.com/Jasstkn/talos-az-lab/internal/foundation"
	"golang.org/x/crypto/ssh"
)

func settings(t *testing.T) deploy.Settings {
	t.Helper()
	file, err := os.Open("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	lab, err := config.Decode(file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	lab.BootstrapSubnetCIDR = "10.10.2.0/24"
	encoded, err := json.Marshal(lab)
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
	prefix := "/subscriptions/sub/resourceGroups/" + lab.Name + "/providers/"
	return deploy.Settings{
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
		TalosConfig: fmt.Sprintf(`secretsprovider: azurekeyvault://vault.vault.azure.net/keys/talos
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
`, prefix, prefix, lab.Name, foundation.BootstrapStorageName("s", "sub", lab.Name),
			foundation.BootstrapStorageName("m", "sub", lab.Name)),
		LabConfig: string(encoded), Repository: "owner/repo", RepositoryOwnerID: "123", RepositoryID: "456",
		SubscriptionID: "sub", TenantID: "tenant", VaultName: "vault",
		TalosProvisioningKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
	}
}

func TestCreateLeavesSuspensionUntilSuccessfulDeployment(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint("failure=", fail), func(t *testing.T) {
			deployed, removed := false, false
			az := func(_ context.Context, args ...string) ([]byte, error) {
				if args[1] == "container" || args[2] == "exists" {
					return []byte(`{"exists":true}`), nil
				}
				if args[2] == "show" {
					return []byte(`"fixture-version"`), nil
				}
				if args[2] == "delete" {
					if !deployed || !strings.Contains(strings.Join(args, " "), "--if-match fixture-version") {
						t.Fatal("marker removal must follow deployment and use its original version")
					}
					removed = true
				}
				return nil, nil
			}
			run := func(context.Context, string, deploy.Settings) error {
				if fail {
					return errors.New("deployment failed")
				}
				deployed = true
				return nil
			}
			err := Run(context.Background(), t.TempDir(), "storage123", settings(t), run,
				func(context.Context, string, deploy.Settings) error { return nil }, az)
			if fail && (err == nil || removed) || !fail && (err != nil || !removed) {
				t.Fatalf("unexpected result: removed=%v err=%v", removed, err)
			}
		})
	}
}

func TestCreateRejectsMissingAzureBootstrap(t *testing.T) {
	s := settings(t)
	s.TalosConfig = strings.Replace(s.TalosConfig, "lab:bootstrapMode: azure", "lab:bootstrapMode: provider", 1)
	err := Run(context.Background(), t.TempDir(), "storage123", s,
		func(context.Context, string, deploy.Settings) error { t.Fatal("unexpected deployment"); return nil },
		func(context.Context, string, deploy.Settings) error { t.Fatal("unexpected preflight"); return nil },
		func(context.Context, ...string) ([]byte, error) { t.Fatal("unexpected Azure call"); return nil, nil })
	if err == nil {
		t.Fatal("provider bootstrap must not be used by the hosted runner")
	}
}

func TestCreateRejectsFailedPreflight(t *testing.T) {
	run := func(context.Context, string, deploy.Settings) error {
		t.Fatal("deployment must not run when preflight fails")
		return nil
	}
	az := func(_ context.Context, args ...string) ([]byte, error) {
		if args[1] == "container" || args[2] == "exists" {
			return []byte(`{"exists":true}`), nil
		}
		if args[2] == "show" {
			return []byte(`"fixture-version"`), nil
		}
		t.Fatal("suspension must not be cleared")
		return nil, nil
	}
	err := Run(context.Background(), t.TempDir(), "storage123", settings(t), run,
		func(context.Context, string, deploy.Settings) error { return errors.New("old cluster remains") }, az)
	if err == nil {
		t.Fatal("failed preflight must prevent cluster creation")
	}
}
