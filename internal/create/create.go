package create

import (
	"context"
	"errors"
	"fmt"

	"github.com/Jasstkn/talos-az-lab/internal/deploy"
	"github.com/Jasstkn/talos-az-lab/internal/lifecycle"
	"gopkg.in/yaml.v3"
)

type Deployment func(context.Context, string, deploy.Settings) error
type Preflight func(context.Context, string, deploy.Settings) error

func Run(ctx context.Context, root, account string, settings deploy.Settings, run Deployment, preflight Preflight, az lifecycle.AzureCommand) error {
	if run == nil || preflight == nil || az == nil {
		return errors.New("deployment, preflight and Azure clients are required")
	}
	if err := settings.Validate(); err != nil {
		return err
	}
	var stack struct {
		Config map[string]any `yaml:"config"`
	}
	if err := yaml.Unmarshal([]byte(settings.TalosConfig), &stack); err != nil ||
		fmt.Sprint(stack.Config["lab:enableTalosNodes"]) != "true" ||
		fmt.Sprint(stack.Config["lab:bootstrapCluster"]) != "true" ||
		stack.Config["lab:bootstrapMode"] != "azure" {
		return errors.New("cluster creation requires configured Azure-side bootstrap")
	}
	version, err := lifecycle.SuspensionVersion(ctx, account, az)
	if err != nil {
		return err
	}
	if err := preflight(ctx, root, settings); err != nil {
		return fmt.Errorf("verify cluster teardown before creation: %w", err)
	}
	if err := run(ctx, root, settings); err != nil {
		return fmt.Errorf("cluster creation failed; deployment remains suspended: %w", err)
	}
	if err := lifecycle.Resume(ctx, account, version, az); err != nil {
		return fmt.Errorf("cluster created but suspension could not be cleared; inspect the marker: %w", err)
	}
	return nil
}
