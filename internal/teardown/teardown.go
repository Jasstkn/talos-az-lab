package teardown

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/Jasstkn/talos-az-lab/internal/deploy"
	"github.com/Jasstkn/talos-az-lab/internal/lifecycle"
	"gopkg.in/yaml.v3"
)

const urnPrefix = "urn:pulumi:dev::talos-az-lab-talos::"
const machineSecretsURN = urnPrefix + "talos:index/machineSecrets:MachineSecrets::cluster-secrets"
const bootstrapURN = urnPrefix + "talos:index/machineBootstrap:MachineBootstrap::etcd-bootstrap"
const azureBootstrapURN = urnPrefix + "azure-native:resources:Deployment::etcd-bootstrap-azure"

var targetTypes = map[string][]string{
	"azure-native:compute:Image":                    {"talos-azure-amd64"},
	"azure-native:compute:VirtualMachine":           {"controlplane-0", "worker-01", "worker-02"},
	"talos:index/machineBootstrap:MachineBootstrap": {"etcd-bootstrap"},
	"azure-native:resources:Deployment":             {"etcd-bootstrap-azure"},
}

type Runner func(context.Context, string, ...string) ([]byte, error)

func Pulumi(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, errors.New("Pulumi command is required")
	}
	cmd := exec.CommandContext(ctx, "pulumi", args...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	if args[0] == "stack" && len(args) > 1 && (args[1] == "export" || args[1] == "ls") || args[0] == "preview" {
		return cmd.Output()
	}
	cmd.Stdout = os.Stdout
	return nil, cmd.Run()
}

func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

type resource struct {
	URN      string                     `json:"urn"`
	Type     string                     `json:"type"`
	ID       string                     `json:"id"`
	Provider string                     `json:"provider"`
	Protect  bool                       `json:"protect"`
	Delete   bool                       `json:"delete"`
	Outputs  map[string]json.RawMessage `json:"outputs"`
	Inputs   struct {
		SubscriptionID string `json:"subscriptionId"`
		TenantID       string `json:"tenantId"`
		Version        string `json:"version"`
		NetworkProfile struct {
			NetworkInterfaces []struct {
				ID           string `json:"id"`
				DeleteOption string `json:"deleteOption"`
			} `json:"networkInterfaces"`
		} `json:"networkProfile"`
		StorageProfile struct {
			OSDisk struct {
				DeleteOption string `json:"deleteOption"`
			} `json:"osDisk"`
			DataDisks []json.RawMessage `json:"dataDisks"`
		} `json:"storageProfile"`
	} `json:"inputs"`
}

type vm struct {
	ID, NIC string
}

type checkpoint struct {
	Deployment struct {
		Resources         []resource        `json:"resources"`
		PendingOperations []json.RawMessage `json:"pending_operations"`
	} `json:"deployment"`
}

func inventory(raw []byte, subscription, tenant, group string, requireBootstrap bool) ([]string, []vm, error) {
	return inventoryWithSecrets(raw, subscription, tenant, group, requireBootstrap, "protected")
}

func inventoryWithSecrets(raw []byte, subscription, tenant, group string, requireBootstrap bool, secretMode string) ([]string, []vm, error) {
	var state checkpoint
	if err := json.Unmarshal(raw, &state); err != nil || len(state.Deployment.Resources) == 0 ||
		len(state.Deployment.PendingOperations) != 0 {
		return nil, nil, errors.New("Talos checkpoint is invalid or has pending operations")
	}
	var targets []string
	var vms []vm
	seen := make(map[string]bool)
	secretsPresent, secretsProtected, bootstrapPresent, azureBootstrap, azureProvider, talosProvider, rootPresent := false, false, false, false, false, false, false
	resourcePrefix := "/subscriptions/" + subscription + "/resourceGroups/" + group + "/providers/Microsoft.Compute/"
	for _, r := range state.Deployment.Resources {
		if r.URN == "" || seen[r.URN] || r.Delete {
			return nil, nil, errors.New("Talos checkpoint contains duplicate or pending resources")
		}
		seen[r.URN] = true
		if r.URN == machineSecretsURN &&
			r.Type == "talos:index/machineSecrets:MachineSecrets" {
			secretsPresent = true
			secretsProtected = r.Protect
			continue
		}
		if r.Type == "pulumi:pulumi:Stack" && r.URN == urnPrefix+"pulumi:pulumi:Stack::talos-az-lab-talos-dev" {
			rootPresent = true
			if secretMode == "absent" && len(r.Outputs) != 0 {
				return nil, nil, errors.New("Talos stack still has outputs after PKI deletion")
			}
			continue
		}
		if (r.Type == "pulumi:providers:talos" || r.Type == "pulumi:providers:azure-native") &&
			strings.HasPrefix(r.URN, urnPrefix+r.Type+"::default_") {
			if r.Type == "pulumi:providers:azure-native" {
				if azureProvider || !strings.EqualFold(r.Inputs.SubscriptionID, subscription) ||
					!strings.EqualFold(r.Inputs.TenantID, tenant) ||
					r.URN != urnPrefix+"pulumi:providers:azure-native::default_3_32_2" {
					return nil, nil, errors.New("Talos Azure provider scope does not match the deployment")
				}
				azureProvider = true
			} else {
				if talosProvider || r.Inputs.Version != "0.13.0-beta.1" ||
					r.URN != urnPrefix+"pulumi:providers:talos::default_0_13_0_beta_1" {
					return nil, nil, errors.New("Talos bootstrap provider version is not supported")
				}
				talosProvider = true
			}
			continue
		}
		matched := false
		for _, name := range targetTypes[r.Type] {
			if r.URN == urnPrefix+r.Type+"::"+name {
				matched = true
				if r.Type == "talos:index/machineBootstrap:MachineBootstrap" {
					if bootstrapPresent {
						return nil, nil, errors.New("multiple bootstrap records are not supported")
					}
					bootstrapPresent = true
					if !strings.HasPrefix(r.Provider, urnPrefix+"pulumi:providers:talos::default_0_13_0_beta_1::") {
						return nil, nil, errors.New("bootstrap resource uses an unexpected provider")
					}
					if !requireBootstrap && r.Protect {
						return nil, nil, errors.New("bootstrap resource is protected; operator action is required")
					}
				} else if r.Type == "azure-native:resources:Deployment" {
					if bootstrapPresent {
						return nil, nil, errors.New("multiple bootstrap records are not supported")
					}
					bootstrapPresent, azureBootstrap = true, true
					if !requireBootstrap && r.Protect {
						return nil, nil, errors.New("bootstrap resource is protected; operator action is required")
					}
					id := "/subscriptions/" + subscription + "/resourceGroups/" + group +
						"/providers/Microsoft.Resources/deployments/talos-etcd-bootstrap"
					if !strings.EqualFold(r.ID, id) ||
						!strings.HasPrefix(r.Provider, urnPrefix+"pulumi:providers:azure-native::default_3_32_2::") {
						return nil, nil, errors.New("Azure bootstrap deployment is outside the expected scope")
					}
				} else if r.Protect {
					return nil, nil, errors.New("an unexpected target is protected")
				}
				if r.Type == "azure-native:compute:VirtualMachine" {
					nics := r.Inputs.NetworkProfile.NetworkInterfaces
					if !strings.EqualFold(r.ID, resourcePrefix+"virtualMachines/"+name) ||
						!strings.HasPrefix(r.Provider, urnPrefix+"pulumi:providers:azure-native::default_3_32_2::") ||
						len(nics) != 1 || nics[0].ID == "" || !strings.EqualFold(nics[0].DeleteOption, "Detach") ||
						!strings.EqualFold(r.Inputs.StorageProfile.OSDisk.DeleteOption, "Delete") ||
						len(r.Inputs.StorageProfile.DataDisks) != 0 {
						return nil, nil, errors.New("node VM scope, NIC or disk deletion policy is unexpected")
					}
					vms = append(vms, vm{ID: r.ID, NIC: nics[0].ID})
				}
				if r.Type == "azure-native:compute:Image" {
					prefix := resourcePrefix + "images/"
					if !strings.HasPrefix(strings.ToLower(r.ID), strings.ToLower(prefix)) ||
						!strings.HasPrefix(r.Provider, urnPrefix+"pulumi:providers:azure-native::default_3_32_2::") ||
						!strings.HasPrefix(strings.ToLower(r.ID[len(prefix):]), "talos-") ||
						strings.Contains(r.ID[len(prefix):], "/") {
						return nil, nil, errors.New("Talos image is outside the expected resource group")
					}
				}
				targets = append(targets, r.URN)
			}
		}
		if !matched {
			return nil, nil, errors.New("Talos checkpoint contains an unexpected resource; refusing teardown")
		}
	}
	switch secretMode {
	case "protected":
		if !secretsPresent || !secretsProtected {
			return nil, nil, errors.New("protected Talos machine secrets are missing")
		}
		if !rootPresent {
			return nil, nil, errors.New("Talos stack root is missing")
		}
	case "unprotected":
		if !secretsPresent || secretsProtected {
			return nil, nil, errors.New("Talos machine secrets must be explicitly unprotected")
		}
	case "absent":
		if secretsPresent {
			return nil, nil, errors.New("Talos machine secrets still exist")
		}
	default:
		return nil, nil, errors.New("invalid Talos secret lifecycle state")
	}
	if !azureProvider && len(targets) > 0 {
		return nil, nil, errors.New("Talos Azure provider is missing")
	}
	if requireBootstrap && !bootstrapPresent {
		return nil, nil, errors.New("cluster bootstrap record is missing")
	}
	if bootstrapPresent && !azureBootstrap && !talosProvider {
		return nil, nil, errors.New("Talos bootstrap provider is missing")
	}
	sort.Strings(targets)
	return targets, vms, nil
}

func verifyVMs(ctx context.Context, az lifecycle.AzureCommand, vms []vm) error {
	for _, v := range vms {
		output, err := az(ctx, "vm", "show", "--ids", v.ID, "--query",
			"{id:id,nics:networkProfile.networkInterfaces,osDisk:storageProfile.osDisk,dataDisks:storageProfile.dataDisks}",
			"--output", "json", "--only-show-errors")
		if err != nil {
			return fmt.Errorf("inspect node VM before teardown: %w", err)
		}
		var actual struct {
			ID   string `json:"id"`
			NICs []struct {
				ID           string `json:"id"`
				DeleteOption string `json:"deleteOption"`
			} `json:"nics"`
			OSDisk struct {
				DeleteOption string `json:"deleteOption"`
				Name         string `json:"name"`
				ManagedDisk  struct {
					ID string `json:"id"`
				} `json:"managedDisk"`
			} `json:"osDisk"`
			DataDisks []json.RawMessage `json:"dataDisks"`
		}
		vmName := v.ID[strings.LastIndex(v.ID, "/")+1:]
		index := strings.Index(strings.ToLower(v.ID), "/providers/microsoft.compute/")
		if index < 0 {
			return errors.New("node VM resource ID is invalid")
		}
		groupPrefix := v.ID[:index]
		diskPrefix := groupPrefix + "/providers/Microsoft.Compute/disks/"
		if err := json.Unmarshal(output, &actual); err != nil ||
			!strings.EqualFold(actual.ID, v.ID) || len(actual.NICs) != 1 ||
			!strings.EqualFold(actual.NICs[0].ID, v.NIC) ||
			!strings.EqualFold(actual.NICs[0].DeleteOption, "Detach") ||
			!strings.EqualFold(actual.OSDisk.DeleteOption, "Delete") || len(actual.DataDisks) != 0 ||
			!strings.HasPrefix(strings.ToLower(actual.OSDisk.Name), strings.ToLower(vmName+"_disk1_")) ||
			!strings.EqualFold(actual.OSDisk.ManagedDisk.ID, diskPrefix+actual.OSDisk.Name) {
			return errors.New("live node VM NIC or disk attachments do not match the safe teardown scope")
		}
	}
	return nil
}

func nodesAbsent(ctx context.Context, az lifecycle.AzureCommand, group string) (bool, error) {
	for _, kind := range []string{"vm", "disk"} {
		output, err := az(ctx, kind, "list", "--resource-group", group,
			"--query", "[].name", "--output", "json", "--only-show-errors")
		if err != nil {
			return false, fmt.Errorf("inspect Azure %s resources: %w", kind, err)
		}
		var names []string
		if err := json.Unmarshal(output, &names); err != nil || names == nil {
			return false, errors.New("Azure returned an invalid resource list")
		}
		for _, name := range names {
			for _, node := range []string{"controlplane-0", "worker-01", "worker-02"} {
				if kind == "vm" && strings.EqualFold(name, node) ||
					kind == "disk" && strings.HasPrefix(strings.ToLower(name), strings.ToLower(node+"_disk1_")) {
					return false, nil
				}
			}
		}
	}
	return true, nil
}

func waitForNodesGone(ctx context.Context, az lifecycle.AzureCommand, group string) error {
	for attempt := 0; attempt < 24; attempt++ {
		gone, err := nodesAbsent(ctx, az, group)
		if err != nil {
			return err
		}
		if gone {
			return nil
		}
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return errors.New("node VMs or OS disks still exist; inspect Azure before retrying")
}

func verifyPreview(raw []byte, targets []string, allowStackUpdate bool) error {
	var preview struct {
		Steps []struct {
			Op  string `json:"op"`
			URN string `json:"urn"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(raw, &preview); err != nil || len(preview.Steps) == 0 {
		return errors.New("Pulumi returned an invalid teardown preview")
	}
	expected := make(map[string]bool, len(targets))
	for _, target := range targets {
		expected[target] = false
	}
	for _, step := range preview.Steps {
		if step.Op == "same" {
			continue
		}
		if allowStackUpdate && step.Op == "update" &&
			step.URN == urnPrefix+"pulumi:pulumi:Stack::talos-az-lab-talos-dev" {
			continue
		}
		if step.Op != "delete" {
			return errors.New("teardown preview contains a non-deletion operation")
		}
		seen, ok := expected[step.URN]
		if !ok || seen {
			return errors.New("teardown preview contains an unexpected deletion")
		}
		expected[step.URN] = true
	}
	for _, seen := range expected {
		if !seen {
			return errors.New("teardown preview omitted an expected deletion")
		}
	}
	return nil
}

func writeConfig(root string, s deploy.Settings) error {
	var stack map[string]any
	if err := yaml.Unmarshal([]byte(s.TalosConfig), &stack); err != nil {
		return fmt.Errorf("decode Talos configuration: %w", err)
	}
	values, ok := stack["config"].(map[string]any)
	if !ok {
		return errors.New("Talos stack configuration is invalid")
	}
	values["lab:enableTalosNodes"] = "false"
	values["lab:bootstrapCluster"] = "false"
	delete(values, "lab:bootstrapMode")
	values["lab:deleteClusterSecrets"] = "true"
	data, err := yaml.Marshal(stack)
	if err != nil {
		return fmt.Errorf("encode teardown configuration: %w", err)
	}
	for _, file := range []struct {
		path string
		data []byte
	}{
		{filepath.Join(root, "infra", "talos", "Pulumi.dev.yaml"), data},
		{filepath.Join(root, ".local", "lab.dev.json"), []byte(s.LabConfig)},
	} {
		if err := os.MkdirAll(filepath.Dir(file.path), 0700); err != nil {
			return fmt.Errorf("prepare teardown configuration directory: %w", err)
		}
		f, err := os.OpenFile(file.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return fmt.Errorf("create teardown configuration: %w", err)
		}
		if _, err := f.Write(file.data); err != nil {
			f.Close()
			return fmt.Errorf("write teardown configuration: %w", err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("close teardown configuration: %w", err)
		}
	}
	return nil
}

func applyPlan(ctx context.Context, dir string, targets []string, allowStackUpdate bool, run Runner) error {
	plan, err := os.CreateTemp("", "talos-cluster-teardown-plan-*")
	if err != nil {
		return fmt.Errorf("create private teardown plan: %w", err)
	}
	defer os.Remove(plan.Name())
	if err := plan.Close(); err != nil {
		return fmt.Errorf("close private teardown plan: %w", err)
	}
	args := []string{"--stack", "dev", "--non-interactive", "--suppress-outputs"}
	for _, target := range targets {
		args = append(args, "--target", target)
	}
	previewArgs := append([]string{"preview"}, args...)
	previewArgs = append(previewArgs, "--json", "--save-plan", plan.Name())
	preview, err := run(ctx, dir, previewArgs...)
	if err != nil {
		return fmt.Errorf("cluster-only teardown preview failed: %w", err)
	}
	if err := verifyPreview(preview, targets, allowStackUpdate); err != nil {
		return err
	}
	for _, target := range targets {
		fmt.Printf("Approved deletion: %s\n", target)
	}
	updateArgs := append([]string{"up"}, args...)
	updateArgs = append(updateArgs, "--yes", "--plan", plan.Name())
	if _, err := run(ctx, dir, updateArgs...); err != nil {
		return fmt.Errorf("cluster-only teardown failed; deployment remains suspended: %w", err)
	}
	return nil
}

func selectTalos(ctx context.Context, dir string, run Runner) error {
	for _, args := range [][]string{
		{"login", "azblob://talos", "--non-interactive"},
		{"stack", "select", "dev", "--non-interactive"},
	} {
		if _, err := run(ctx, dir, args...); err != nil {
			return fmt.Errorf("select Talos stack: %w", err)
		}
	}
	return nil
}

func PlatformExists(ctx context.Context, dir string, run Runner) (bool, error) {
	if _, err := run(ctx, dir, "login", "azblob://platform", "--non-interactive"); err != nil {
		return false, fmt.Errorf("select platform backend: %w", err)
	}
	data, err := run(ctx, dir, "stack", "ls", "--json", "--non-interactive")
	if err != nil {
		return false, fmt.Errorf("list platform stacks: %w", err)
	}
	var stacks []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &stacks); err != nil || stacks == nil {
		return false, errors.New("platform stack listing is invalid")
	}
	found := false
	for _, stack := range stacks {
		if stack.Name == "dev" {
			if found {
				return false, errors.New("platform stack listing is ambiguous")
			}
			found = true
		}
	}
	return found, nil
}

func VerifyReadyForCreate(ctx context.Context, root string, s deploy.Settings, run Runner, az lifecycle.AzureCommand) error {
	if run == nil || az == nil {
		return errors.New("Pulumi and Azure clients are required")
	}
	lab, err := config.Decode(strings.NewReader(s.LabConfig))
	if err != nil {
		return fmt.Errorf("decode lab configuration: %w", err)
	}
	dir := filepath.Join(root, "infra", "talos")
	if err := selectTalos(ctx, dir, run); err != nil {
		return err
	}
	raw, err := run(ctx, dir, "stack", "export", "--stack", "dev", "--non-interactive")
	if err != nil {
		return fmt.Errorf("inspect Talos checkpoint: %w", err)
	}
	targets, _, err := inventoryWithSecrets(raw, s.SubscriptionID, s.TenantID, lab.Name, false, "absent")
	if err != nil {
		return err
	}
	if len(targets) != 0 {
		return errors.New("Talos resources remain from the previous cluster")
	}
	gone, err := nodesAbsent(ctx, az, lab.Name)
	if err != nil {
		return err
	}
	if !gone {
		return errors.New("previous node VMs or disks still exist")
	}
	exists, err := PlatformExists(ctx, filepath.Join(root, "infra", "platform"), run)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("old platform state still exists")
	}
	return nil
}

func platformCheckpoint(ctx context.Context, dir string, run Runner) ([]byte, bool, error) {
	found, err := PlatformExists(ctx, dir, run)
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	if _, err := run(ctx, dir, "stack", "select", "dev", "--non-interactive"); err != nil {
		return nil, false, fmt.Errorf("select platform stack: %w", err)
	}
	data, err := run(ctx, dir, "stack", "export", "--show-secrets", "--stack", "dev", "--non-interactive")
	if err != nil {
		return nil, false, fmt.Errorf("inspect platform checkpoint: %w", err)
	}
	return data, true, nil
}

func removePlatform(ctx context.Context, dir string, provider, release bool, run Runner) error {
	if release {
		if _, err := run(ctx, dir, "state", "remove", platformRelease, "--stack", "dev", "--yes", "--non-interactive"); err != nil {
			return fmt.Errorf("remove Cilium state: %w", err)
		}
	}
	if provider {
		if _, err := run(ctx, dir, "state", "remove", platformProvider, "--stack", "dev", "--yes", "--non-interactive"); err != nil {
			return fmt.Errorf("remove platform provider state: %w", err)
		}
	}
	if _, err := run(ctx, dir, "stack", "rm", "dev", "--yes", "--non-interactive"); err != nil {
		return fmt.Errorf("remove empty platform stack: %w", err)
	}
	return nil
}

func Run(ctx context.Context, root, account, confirmation string, s deploy.Settings, run Runner, az lifecycle.AzureCommand) error {
	if confirmation != "DELETE CLUSTER" {
		return errors.New("confirmation must be DELETE CLUSTER")
	}
	if err := s.Validate(); err != nil {
		return err
	}
	if s.TalosConfig == "" || run == nil || az == nil {
		return errors.New("Talos configuration and lifecycle clients are required")
	}
	dir := filepath.Join(root, "infra", "talos")
	platformDir := filepath.Join(root, "infra", "platform")
	if err := writeConfig(root, s); err != nil {
		return err
	}
	if err := selectTalos(ctx, dir, run); err != nil {
		return err
	}
	raw, err := run(ctx, dir, "stack", "export", "--stack", "dev", "--non-interactive")
	if err != nil {
		return fmt.Errorf("inspect Talos checkpoint: %w", err)
	}
	lab, err := config.Decode(strings.NewReader(s.LabConfig))
	if err != nil {
		return fmt.Errorf("decode lab configuration: %w", err)
	}
	targets, vms, err := inventory(raw, s.SubscriptionID, s.TenantID, lab.Name, true)
	if err != nil {
		return err
	}
	if len(vms) != 3 {
		return errors.New("teardown requires the three existing node VMs")
	}
	if err := verifyVMs(ctx, az, vms); err != nil {
		return err
	}
	plaintext, err := run(ctx, dir, "stack", "export", "--show-secrets", "--stack", "dev", "--non-interactive")
	if err != nil {
		return fmt.Errorf("inspect Talos cluster identity: %w", err)
	}
	ca, err := kubernetesCA(plaintext)
	if err != nil {
		return err
	}
	platform, exists, err := platformCheckpoint(ctx, platformDir, run)
	if err != nil {
		return err
	}
	var provider, release bool
	if exists {
		provider, release, err = inspectPlatform(platform, ca, "https://"+lab.ControlPlaneIP+":6443", false)
		if err != nil {
			return err
		}
	}
	if err := lifecycle.Suspend(ctx, account, az); err != nil {
		return err
	}
	if err := selectTalos(ctx, dir, run); err != nil {
		return err
	}
	protected := []string{}
	for _, target := range targets {
		if target == bootstrapURN || target == azureBootstrapURN {
			protected = append(protected, target)
		}
	}
	protected = append(protected, machineSecretsURN)
	args := append([]string{"state", "unprotect"}, protected...)
	args = append(args, "--stack", "dev", "--yes", "--non-interactive")
	if _, err := run(ctx, dir, args...); err != nil {
		return fmt.Errorf("unprotect cluster records; deployment remains suspended: %w", err)
	}
	targets = append(targets, machineSecretsURN)
	if err := applyPlan(ctx, dir, targets, true, run); err != nil {
		return err
	}
	if err := waitForNodesGone(ctx, az, lab.Name); err != nil {
		return err
	}
	raw, err = run(ctx, dir, "stack", "export", "--stack", "dev", "--non-interactive")
	if err != nil {
		return fmt.Errorf("verify Talos teardown: %w", err)
	}
	remaining, _, err := inventoryWithSecrets(raw, s.SubscriptionID, s.TenantID, lab.Name, false, "absent")
	if err != nil || len(remaining) != 0 {
		return errors.New("Talos compute and PKI removal could not be verified")
	}
	if exists {
		platform, exists, err = platformCheckpoint(ctx, platformDir, run)
		if err != nil || !exists {
			return errors.New("platform state changed during teardown")
		}
		provider, release, err = inspectPlatform(platform, ca, "https://"+lab.ControlPlaneIP+":6443", false)
		if err != nil {
			return err
		}
		if release {
			if _, err := run(ctx, platformDir, "state", "unprotect", platformRelease, "--stack", "dev", "--yes", "--non-interactive"); err != nil {
				return fmt.Errorf("unprotect Cilium state; deployment remains suspended: %w", err)
			}
		}
		if err := removePlatform(ctx, platformDir, provider, release, run); err != nil {
			return err
		}
	}
	fmt.Println("Cluster and platform state removed. Deployment remains suspended.")
	return nil
}
