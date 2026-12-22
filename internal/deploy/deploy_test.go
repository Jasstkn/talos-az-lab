package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
  lab:githubEnvironment: bootstrap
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

func TestDeployRejectsMismatchedScopesBeforeRunning(t *testing.T) {
	s := fixture(t)
	s.Repository = "other/repo"
	run := false
	err := Deploy(context.Background(), t.TempDir(), s, func(context.Context, string, ...string) error {
		run = true
		return nil
	})
	if err == nil || run {
		t.Fatal("mismatched federation scope must fail before invoking Pulumi")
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
	err := Deploy(context.Background(), root, s, func(_ context.Context, dir string, args ...string) error {
		calls = append(calls, filepath.Base(dir)+":"+args[0])
		if filepath.Base(dir) == "infrastructure" && args[0] == "preview" {
			return errors.New("preview failed")
		}
		return nil
	})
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
	err := Deploy(context.Background(), t.TempDir(), fixture(t), func(_ context.Context, dir string, args ...string) error {
		calls = append(calls, filepath.Base(dir)+":"+args[0])
		return nil
	})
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

func TestDeployRejectsInvalidConfigBeforeRunning(t *testing.T) {
	s := fixture(t)
	s.LabConfig = "{}"
	run := false
	err := Deploy(context.Background(), t.TempDir(), s, func(context.Context, string, ...string) error {
		run = true
		return nil
	})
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
	err := Deploy(context.Background(), root, fixture(t), func(context.Context, string, ...string) error {
		t.Fatal("Pulumi must not run when configuration exists")
		return nil
	})
	data, readErr := os.ReadFile(path)
	if err == nil || readErr != nil || string(data) != "existing" {
		t.Fatal("existing configuration must be preserved")
	}
}
