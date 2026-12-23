package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Jasstkn/talos-az-lab/internal/deploy"
	"github.com/Jasstkn/talos-az-lab/internal/lifecycle"
	"github.com/Jasstkn/talos-az-lab/internal/teardown"
)

func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GITHUB_REF") != "refs/heads/main" ||
		os.Getenv("GITHUB_EVENT_NAME") != "workflow_dispatch" {
		fmt.Fprintln(os.Stderr, "cluster teardown requires a manual GitHub Actions run on main")
		os.Exit(1)
	}
	if os.Getenv("PULUMI_CONFIG_PASSPHRASE") == "" {
		fmt.Fprintln(os.Stderr, "bootstrap passphrase must be configured")
		os.Exit(1)
	}
	if err := teardown.Run(context.Background(), ".", os.Getenv("AZURE_STORAGE_ACCOUNT"),
		os.Getenv("TEARDOWN_PHASE"), os.Getenv("TEARDOWN_CONFIRMATION"),
		deploy.SettingsFromEnvironment(), teardown.Pulumi, lifecycle.AzureCLI); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
