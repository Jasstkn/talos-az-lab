package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Jasstkn/talos-az-lab/internal/deploy"
	"github.com/Jasstkn/talos-az-lab/internal/lifecycle"
)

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
	if s.TalosConfig != "" {
		suspended, err := lifecycle.Suspended(context.Background(), os.Getenv("AZURE_STORAGE_ACCOUNT"), lifecycle.AzureCLI)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if suspended {
			fmt.Fprintln(os.Stderr, "cluster deployment is suspended pending teardown or operator recovery")
			os.Exit(1)
		}
	}
	if err := deploy.Deploy(context.Background(), ".", s, deploy.Pulumi, deploy.CheckRouter); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
