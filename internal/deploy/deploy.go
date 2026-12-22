package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"gopkg.in/yaml.v3"
)

type Settings struct {
	BootstrapConfig      string
	InfrastructureConfig string
	ManagementConfig     string
	LabConfig            string
	Repository           string
	RepositoryOwnerID    string
	RepositoryID         string
	SubscriptionID       string
	TenantID             string
	VaultName            string
}

func (s Settings) Validate() error {
	if s.BootstrapConfig == "" || s.InfrastructureConfig == "" || s.ManagementConfig == "" || s.LabConfig == "" ||
		s.Repository == "" || s.RepositoryOwnerID == "" || s.RepositoryID == "" ||
		s.SubscriptionID == "" || s.TenantID == "" || s.VaultName == "" {
		return errors.New("all deployment configuration secrets and scope variables must be set")
	}
	if _, err := config.Decode(strings.NewReader(s.LabConfig)); err != nil {
		return fmt.Errorf("invalid lab configuration: %w", err)
	}
	type stackConfig struct {
		EncryptionSalt  string         `yaml:"encryptionsalt"`
		SecretsProvider string         `yaml:"secretsprovider"`
		EncryptedKey    string         `yaml:"encryptedkey"`
		Config          map[string]any `yaml:"config"`
	}
	for _, item := range []struct{ project, value string }{
		{"bootstrap", s.BootstrapConfig}, {"infrastructure", s.InfrastructureConfig}, {"management", s.ManagementConfig},
	} {
		var stack stackConfig
		if err := yaml.Unmarshal([]byte(item.value), &stack); err != nil || stack.Config == nil {
			return fmt.Errorf("%s stack configuration is invalid", item.project)
		}
		if fmt.Sprint(stack.Config["lab:approvedToProvision"]) != "true" {
			return fmt.Errorf("%s stack is not approved to provision", item.project)
		}
		if item.project == "bootstrap" {
			email, ok := stack.Config["lab:budgetEmail"].(map[string]any)
			emailCiphertext, emailOK := email["secure"].(string)
			identityName, identityOK := stack.Config["lab:githubIdentityName"].(string)
			if stack.EncryptionSalt == "" || !ok || !emailOK || emailCiphertext == "" || !identityOK || identityName == "" ||
				stack.Config["lab:subscriptionID"] != s.SubscriptionID ||
				stack.Config["lab:tenantID"] != s.TenantID ||
				stack.Config["lab:githubRepository"] != s.Repository ||
				stack.Config["lab:githubOwnerID"] != s.RepositoryOwnerID ||
				stack.Config["lab:githubRepositoryID"] != s.RepositoryID ||
				stack.Config["lab:githubEnvironment"] != "bootstrap" {
				return errors.New("bootstrap stack secrets or GitHub federation scope are invalid")
			}
			continue
		}
		provider := "azurekeyvault://" + s.VaultName + ".vault.azure.net/keys/" + item.project
		version := strings.TrimPrefix(stack.SecretsProvider, provider+"/")
		validProvider := stack.SecretsProvider == provider ||
			(strings.HasPrefix(stack.SecretsProvider, provider+"/") && version != "" && !strings.ContainsAny(version, "/?#"))
		if !validProvider || stack.EncryptedKey == "" ||
			stack.Config["azure-native:subscriptionId"] != s.SubscriptionID ||
			stack.Config["azure-native:tenantId"] != s.TenantID {
			return fmt.Errorf("%s stack secrets provider or Azure scope is invalid", item.project)
		}
		if item.project == "infrastructure" && stack.Config["lab:configFile"] != "../../.local/lab.dev.json" {
			return errors.New("infrastructure stack must use the supplied lab configuration")
		}
	}
	return nil
}

type Runner func(context.Context, string, ...string) error

func Pulumi(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "pulumi", args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func Deploy(ctx context.Context, root string, s Settings, run Runner) error {
	if err := s.Validate(); err != nil {
		return err
	}
	files := []struct{ path, data string }{
		{".local/lab.dev.json", s.LabConfig},
		{"infra/bootstrap/Pulumi.dev.yaml", s.BootstrapConfig},
		{"infra/infrastructure/Pulumi.dev.yaml", s.InfrastructureConfig},
		{"infra/management/Pulumi.dev.yaml", s.ManagementConfig},
	}
	for _, file := range files {
		path := filepath.Join(root, file.path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return fmt.Errorf("prepare deployment configuration directory: %w", err)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return fmt.Errorf("create deployment configuration %s: %w", file.path, err)
		}
		_, writeErr := f.WriteString(file.data)
		closeErr := f.Close()
		if writeErr != nil {
			return fmt.Errorf("write deployment configuration %s: %w", file.path, writeErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close deployment configuration %s: %w", file.path, closeErr)
		}
	}
	for _, project := range []string{"bootstrap", "infrastructure", "management"} {
		dir := filepath.Join(root, "infra", project)
		for _, args := range [][]string{
			{"login", "azblob://" + project, "--non-interactive"},
			{"stack", "select", "dev", "--non-interactive"},
			{"preview", "--stack", "dev", "--non-interactive", "--suppress-outputs"},
			{"up", "--stack", "dev", "--non-interactive", "--suppress-outputs", "--yes"},
		} {
			if err := run(ctx, dir, args...); err != nil {
				return fmt.Errorf("%s %s failed: %w", project, args[0], err)
			}
		}
	}
	return nil
}
