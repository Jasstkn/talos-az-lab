package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Jasstkn/talos-az-lab/internal/create"
	"github.com/Jasstkn/talos-az-lab/internal/deploy"
	"github.com/Jasstkn/talos-az-lab/internal/lifecycle"
	"github.com/Jasstkn/talos-az-lab/internal/teardown"
)

func shouldCreate(event string, suspended bool) (bool, error) {
	if !suspended {
		return false, nil
	}
	if event != "workflow_dispatch" {
		return false, fmt.Errorf("cluster deployment is suspended pending teardown or operator recovery")
	}
	return true, nil
}

func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GITHUB_REF") != "refs/heads/main" {
		fmt.Fprintln(os.Stderr, "deployment requires a GitHub Actions run on main")
		os.Exit(1)
	}
	s := deploy.SettingsFromEnvironment()
	if os.Getenv("PULUMI_CONFIG_PASSPHRASE") == "" || os.Getenv("AZURE_STORAGE_ACCOUNT") == "" {
		fmt.Fprintln(os.Stderr, "bootstrap passphrase and Azure storage account must be configured")
		os.Exit(1)
	}
	createCluster := false
	if s.TalosConfig != "" {
		suspended, err := lifecycle.Suspended(context.Background(), os.Getenv("AZURE_STORAGE_ACCOUNT"), lifecycle.AzureCLI)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		createCluster, err = shouldCreate(os.Getenv("GITHUB_EVENT_NAME"), suspended)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if createCluster {
		run := func(ctx context.Context, root string, settings deploy.Settings) error {
			return deploy.DeployCluster(ctx, root, settings, deploy.Pulumi)
		}
		preflight := func(ctx context.Context, root string, settings deploy.Settings) error {
			return teardown.VerifyReadyForCreate(ctx, root, settings, teardown.Pulumi, lifecycle.AzureCLI)
		}
		if err := create.Run(context.Background(), ".", os.Getenv("AZURE_STORAGE_ACCOUNT"), s,
			run, preflight, lifecycle.AzureCLI); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := deploy.Deploy(context.Background(), ".", s, deploy.Pulumi, deploy.CheckRouter); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
