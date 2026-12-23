package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Jasstkn/talos-az-lab/internal/deploy"
)

func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GITHUB_REF") != "refs/heads/main" {
		fmt.Fprintln(os.Stderr, "deployment requires a GitHub Actions run on main")
		os.Exit(1)
	}
	s := deploy.Settings{
		BootstrapConfig:       os.Getenv("PULUMI_BOOTSTRAP_CONFIG"),
		InfrastructureConfig:  os.Getenv("PULUMI_INFRASTRUCTURE_CONFIG"),
		ManagementConfig:      os.Getenv("PULUMI_MANAGEMENT_CONFIG"),
		TalosConfig:           os.Getenv("PULUMI_TALOS_CONFIG"),
		LabConfig:             os.Getenv("LAB_CONFIG_JSON"),
		Repository:            os.Getenv("GITHUB_REPOSITORY"),
		RepositoryOwnerID:     os.Getenv("GITHUB_REPOSITORY_OWNER_ID"),
		RepositoryID:          os.Getenv("GITHUB_REPOSITORY_ID"),
		SubscriptionID:        os.Getenv("AZURE_SUBSCRIPTION_ID"),
		TenantID:              os.Getenv("AZURE_TENANT_ID"),
		VaultName:             os.Getenv("AZURE_KEY_VAULT_NAME"),
		TailscaleClientID:     os.Getenv("TAILSCALE_ROUTER_CLIENT_ID"),
		TailscaleAudience:     os.Getenv("TAILSCALE_ROUTER_AUDIENCE"),
		RouterProvisioningKey: os.Getenv("AZURE_ROUTER_PROVISIONING_PUBLIC_KEY"),
		TalosProvisioningKey:  os.Getenv("AZURE_TALOS_PROVISIONING_PUBLIC_KEY"),
	}
	if os.Getenv("PULUMI_CONFIG_PASSPHRASE") == "" || os.Getenv("AZURE_STORAGE_ACCOUNT") == "" {
		fmt.Fprintln(os.Stderr, "bootstrap passphrase and Azure storage account must be configured")
		os.Exit(1)
	}
	if err := deploy.Deploy(context.Background(), ".", s, deploy.Pulumi, deploy.CheckRouter); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
