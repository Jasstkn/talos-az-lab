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
type PlatformCheck func(context.Context, string) (bool, error)

func Run(ctx context.Context, root, account string, settings deploy.Settings, run Deployment, platform PlatformCheck, az lifecycle.AzureCommand) error {
	if run == nil || platform == nil || az == nil {
		return errors.New("deployment, platform and Azure clients are required")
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
	exists, err := platform(ctx, root)
	if err != nil {
		return fmt.Errorf("inspect platform state: %w", err)
	}
	if exists {
		return errors.New("old platform state still exists; inspect the previous teardown")
	}
	if err := run(ctx, root, settings); err != nil {
		return fmt.Errorf("cluster creation failed; deployment remains suspended: %w", err)
	}
	if err := lifecycle.Resume(ctx, account, version, az); err != nil {
		return fmt.Errorf("cluster created but suspension could not be cleared; inspect the marker: %w", err)
	}
	return nil
}
