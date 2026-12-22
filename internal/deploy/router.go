package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

func validRouterVMID(id, subscription, resourceGroup string) bool {
	prefix := "/subscriptions/" + subscription + "/resourceGroups/" + resourceGroup + "/providers/Microsoft.Compute/virtualMachines/"
	return regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(prefix) + `[a-z0-9_.-]+$`).MatchString(id)
}

const routerReadinessScript = `set -eu
timeout 300 cloud-init status --wait >/dev/null
systemctl is-active --quiet tailscaled
for attempt in $(seq 1 30); do
  if systemctl is-active --quiet talos-router.service &&
     tailscale status --json | python3 -c 'import json,sys; s=json.load(sys.stdin); sys.exit(0 if s.get("BackendState") == "Running" and s.get("Self", {}).get("Online") else 1)'; then
    echo TALOS_ROUTER_READY
    exit 0
  fi
  sleep 10
done
exit 1
`

func CheckRouter(ctx context.Context, vmID string) error {
	cmd := exec.CommandContext(ctx, "az", "vm", "run-command", "invoke", "--ids", vmID,
		"--command-id", "RunShellScript", "--scripts", routerReadinessScript, "--output", "json")
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("Azure Run Command failed: %w", err)
	}
	return routerReady(output)
}

func routerReady(output []byte) error {
	var result struct {
		Value []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"value"`
	}
	if err := json.Unmarshal(output, &result); err != nil {
		return errors.New("Azure Run Command returned invalid output")
	}
	for _, status := range result.Value {
		var stdout string
		switch status.Code {
		case "ComponentStatus/StdOut/succeeded":
			stdout = status.Message
		case "ProvisioningState/succeeded":
			_, output, ok := strings.Cut(status.Message, "[stdout]\n")
			if !ok {
				continue
			}
			stdout, _, ok = strings.Cut(output, "[stderr]\n")
			if !ok {
				continue
			}
		default:
			continue
		}
		for _, line := range strings.Split(stdout, "\n") {
			if strings.TrimSpace(line) == "TALOS_ROUTER_READY" {
				return nil
			}
		}
	}
	return errors.New("cloud-init or Tailscale enrollment is not ready; inspect VM diagnostics and pending tailnet device approval")
}
