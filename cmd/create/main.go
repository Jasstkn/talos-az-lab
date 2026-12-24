package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Jasstkn/talos-az-lab/internal/create"
	"github.com/Jasstkn/talos-az-lab/internal/deploy"
	"github.com/Jasstkn/talos-az-lab/internal/lifecycle"
	"github.com/Jasstkn/talos-az-lab/internal/teardown"
)

func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GITHUB_REF") != "refs/heads/main" ||
		os.Getenv("GITHUB_EVENT_NAME") != "workflow_dispatch" {
		fmt.Fprintln(os.Stderr, "cluster creation requires a manual GitHub Actions run on main")
		os.Exit(1)
	}
	if os.Getenv("PULUMI_CONFIG_PASSPHRASE") == "" {
		fmt.Fprintln(os.Stderr, "bootstrap passphrase must be configured")
		os.Exit(1)
	}
	run := func(ctx context.Context, root string, settings deploy.Settings) error {
		return deploy.DeployCluster(ctx, root, settings, deploy.Pulumi)
	}
	platform := func(ctx context.Context, root string) (bool, error) {
		return teardown.PlatformExists(ctx, filepath.Join(root, "infra", "platform"), teardown.Pulumi)
	}
	if err := create.Run(context.Background(), ".", os.Getenv("AZURE_STORAGE_ACCOUNT"),
		deploy.SettingsFromEnvironment(), run, platform, lifecycle.AzureCLI); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
