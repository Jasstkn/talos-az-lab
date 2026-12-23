package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/Jasstkn/talos-az-lab/internal/foundation"
	"gopkg.in/yaml.v3"
)

type Settings struct {
	BootstrapConfig       string
	InfrastructureConfig  string
	ManagementConfig      string
	TalosConfig           string
	LabConfig             string
	Repository            string
	RepositoryOwnerID     string
	RepositoryID          string
	SubscriptionID        string
	TenantID              string
	VaultName             string
	TailscaleClientID     string
	TailscaleAudience     string
	RouterProvisioningKey string
	TalosProvisioningKey  string
}

type stackConfig struct {
	EncryptionSalt  string         `yaml:"encryptionsalt"`
	SecretsProvider string         `yaml:"secretsprovider"`
	EncryptedKey    string         `yaml:"encryptedkey"`
	Config          map[string]any `yaml:"config"`
}

func (s Settings) Validate() error {
	if s.BootstrapConfig == "" || s.InfrastructureConfig == "" || s.ManagementConfig == "" || s.LabConfig == "" ||
		s.Repository == "" || s.RepositoryOwnerID == "" || s.RepositoryID == "" ||
		s.SubscriptionID == "" || s.TenantID == "" || s.VaultName == "" {
		return errors.New("all deployment configuration secrets and scope variables must be set")
	}
	lab, err := config.Decode(strings.NewReader(s.LabConfig))
	if err != nil {
		return fmt.Errorf("invalid lab configuration: %w", err)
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
		if item.project == "management" {
			enabled, ok := stack.Config["lab:enableManagementRouter"]
			if ok && fmt.Sprint(enabled) != "true" && fmt.Sprint(enabled) != "false" {
				return errors.New("management router flag must be true or false")
			}
			if ok && fmt.Sprint(enabled) == "true" {
				base := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/", s.SubscriptionID, lab.Name)
				vmSize, _ := stack.Config["lab:routerVMSize"].(string)
				router := foundation.RouterArgs{
					Lab: lab, SubscriptionID: s.SubscriptionID,
					SubnetID:          base + "virtualNetworks/placeholder/subnets/placeholder",
					BackendPoolID:     base + "loadBalancers/placeholder/backendAddressPools/placeholder",
					VMSize:            vmSize,
					ProvisioningKey:   s.RouterProvisioningKey,
					TailscaleClientID: s.TailscaleClientID, TailscaleAudience: s.TailscaleAudience,
				}
				identity := foundation.ManagementIdentityArgs{
					Location: fmt.Sprint(stack.Config["lab:location"]), ResourceGroup: fmt.Sprint(stack.Config["lab:resourceGroup"]),
				}
				if err := router.Validate(identity); err != nil {
					return fmt.Errorf("invalid management router configuration: %w", err)
				}
			}
		}
	}
	if s.TalosConfig != "" {
		var talos stackConfig
		if err := yaml.Unmarshal([]byte(s.TalosConfig), &talos); err != nil || talos.Config == nil {
			return errors.New("talos stack configuration is invalid")
		}
		if fmt.Sprint(talos.Config["lab:approvedToProvision"]) != "true" {
			return errors.New("talos stack is not approved to provision")
		}
		provider := "azurekeyvault://" + s.VaultName + ".vault.azure.net/keys/talos"
		version := strings.TrimPrefix(talos.SecretsProvider, provider+"/")
		validProvider := talos.SecretsProvider == provider ||
			(strings.HasPrefix(talos.SecretsProvider, provider+"/") && version != "" && !strings.ContainsAny(version, "/?#"))
		if !validProvider || talos.EncryptedKey == "" ||
			talos.Config["azure-native:subscriptionId"] != s.SubscriptionID ||
			talos.Config["azure-native:tenantId"] != s.TenantID ||
			talos.Config["lab:configFile"] != "../../.local/lab.dev.json" {
			return errors.New("talos stack secrets provider or Azure scope is invalid")
		}
		enabled := fmt.Sprint(talos.Config["lab:enableTalosNodes"])
		if enabled != "true" && enabled != "false" {
			return errors.New("Talos node flag must be true or false")
		}
		mode := stringConfig(talos.Config, "lab:bootstrapMode")
		if mode != "" && mode != "provider" && mode != "azure" {
			return errors.New("Talos bootstrap mode must be provider or azure")
		}
		if mode == "azure" && (enabled != "true" || fmt.Sprint(talos.Config["lab:bootstrapCluster"]) != "true") {
			return errors.New("Azure bootstrap requires enabled Talos nodes and bootstrap")
		}
		if bootstrap, ok := talos.Config["lab:bootstrapCluster"]; ok {
			value := fmt.Sprint(bootstrap)
			if value != "true" && value != "false" {
				return errors.New("Talos bootstrap flag must be true or false")
			}
			if value == "true" && enabled != "true" {
				return errors.New("Talos bootstrap requires enabled nodes")
			}
		}
		if enabled == "true" {
			parsedLab, err := config.Decode(strings.NewReader(s.LabConfig))
			if err != nil {
				return err
			}
			args := foundation.TalosArgs{
				Lab: parsedLab, ResourceGroup: parsedLab.Name,
				ImageURL: fmt.Sprintf("https://%s.blob.core.windows.net/talos-images/%s",
					foundation.TalosImageStorageName(s.SubscriptionID, parsedLab.Name),
					foundation.TalosImageBlobName(fmt.Sprint(talos.Config["lab:talosVersion"]))),
				SubscriptionID:    s.SubscriptionID,
				Version:           fmt.Sprint(talos.Config["lab:talosVersion"]),
				KubernetesVersion: fmt.Sprint(talos.Config["lab:kubernetesVersion"]),
				ProvisioningKey:   s.TalosProvisioningKey,
				NICIDs: []string{
					"/subscriptions/" + s.SubscriptionID + "/resourceGroups/" + parsedLab.Name + "/providers/Microsoft.Network/networkInterfaces/controlplane-0",
					"/subscriptions/" + s.SubscriptionID + "/resourceGroups/" + parsedLab.Name + "/providers/Microsoft.Network/networkInterfaces/worker-01",
					"/subscriptions/" + s.SubscriptionID + "/resourceGroups/" + parsedLab.Name + "/providers/Microsoft.Network/networkInterfaces/worker-02",
				},
				Enabled:       true,
				Bootstrap:     fmt.Sprint(talos.Config["lab:bootstrapCluster"]) == "true",
				BootstrapMode: stringConfig(talos.Config, "lab:bootstrapMode"),
				AzureBootstrap: foundation.AzureBootstrapArgs{
					SubnetID:             stringConfig(talos.Config, "lab:bootstrapSubnetID"),
					IdentityID:           stringConfig(talos.Config, "lab:bootstrapIdentityID"),
					ScriptStorageAccount: stringConfig(talos.Config, "lab:bootstrapScriptStorageAccount"),
					MarkerStorageAccount: stringConfig(talos.Config, "lab:bootstrapMarkerStorageAccount"),
					Container:            stringConfig(talos.Config, "lab:bootstrapMarkerContainer"),
				},
			}
			if err := args.Validate(); err != nil {
				return fmt.Errorf("invalid Talos provisioning configuration: %w", err)
			}
		}
	}
	return nil
}

func stringConfig(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return value
}

type Runner func(context.Context, string, ...string) (string, error)
type RouterCheck func(context.Context, string) error
type TalosImageStager func(context.Context, string, string) (string, error)

func Pulumi(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "pulumi", args...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	if len(args) > 1 && args[0] == "stack" && (args[1] == "output" || args[1] == "--output") {
		output, err := cmd.Output()
		return string(output), err
	}
	cmd.Stdout = os.Stdout
	return "", cmd.Run()
}

func Deploy(ctx context.Context, root string, s Settings, run Runner, checkRouter RouterCheck, imageStagers ...TalosImageStager) (result error) {
	if err := s.Validate(); err != nil {
		return err
	}
	lab, err := config.Decode(strings.NewReader(s.LabConfig))
	if err != nil {
		return fmt.Errorf("decode lab configuration: %w", err)
	}
	var management stackConfig
	if err := yaml.Unmarshal([]byte(s.ManagementConfig), &management); err != nil {
		return fmt.Errorf("decode management configuration: %w", err)
	}
	routerEnabled := fmt.Sprint(management.Config["lab:enableManagementRouter"]) == "true"
	talosEnabled := s.TalosConfig != "" && func() bool {
		var talos stackConfig
		return yaml.Unmarshal([]byte(s.TalosConfig), &talos) == nil &&
			fmt.Sprint(talos.Config["lab:enableTalosNodes"]) == "true"
	}()
	var stageTalosImage TalosImageStager = StageTalosImage
	if len(imageStagers) > 0 && imageStagers[0] != nil {
		stageTalosImage = imageStagers[0]
	}
	if routerEnabled && checkRouter == nil {
		return errors.New("router readiness check is required")
	}
	files := []struct{ path, data string }{
		{".local/lab.dev.json", s.LabConfig},
		{"infra/bootstrap/Pulumi.dev.yaml", s.BootstrapConfig},
		{"infra/infrastructure/Pulumi.dev.yaml", s.InfrastructureConfig},
		{"infra/management/Pulumi.dev.yaml", s.ManagementConfig},
	}
	if s.TalosConfig != "" {
		files = append(files, struct{ path, data string }{"infra/talos/Pulumi.dev.yaml", s.TalosConfig})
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
	azureBootstrap := false
	if s.TalosConfig != "" {
		var talosConfig stackConfig
		if err := yaml.Unmarshal([]byte(s.TalosConfig), &talosConfig); err != nil {
			return fmt.Errorf("decode Talos stack configuration: %w", err)
		}
		azureBootstrap = stringConfig(talosConfig.Config, "lab:bootstrapMode") == "azure"
		if azureBootstrap {
			dir := filepath.Join(root, "infra", "talos")
			for _, args := range [][]string{
				{"login", "azblob://talos", "--non-interactive"},
				{"stack", "select", "dev", "--non-interactive"},
			} {
				if _, err := run(ctx, dir, args...); err != nil {
					return fmt.Errorf("inspect Talos stack before Azure bootstrap: %w", err)
				}
			}
			output, err := run(ctx, dir, "stack", "--output", "json", "--stack", "dev", "--non-interactive")
			if err != nil {
				return fmt.Errorf("inspect Talos stack before Azure bootstrap: %w", err)
			}
			if err := validateAzureBootstrapStack(output); err != nil {
				return err
			}
		}
	}
	cleanupNeeded, cleanupSafe := false, true
	defer func() {
		if !cleanupNeeded {
			return
		}
		if !cleanupSafe {
			result = errors.Join(result, errors.New("Azure bootstrap may still be running; verify its terminal state and remove temporary egress manually"))
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
		defer cancel()
		if err := cleanupBootstrapEgress(cleanupCtx, root, run); err != nil {
			result = errors.Join(result, fmt.Errorf("temporary bootstrap egress cleanup failed: %w", err))
		}
	}()
	var subnetID, backendPoolID, controlplaneNIC, worker1NIC, worker2NIC string
	projects := []string{"bootstrap", "infrastructure", "management"}
	if s.TalosConfig != "" {
		projects = append(projects, "talos")
	}
	for _, project := range projects {
		dir := filepath.Join(root, "infra", project)
		commands := [][]string{
			{"login", "azblob://" + project, "--non-interactive"},
			{"stack", "select", "dev", "--non-interactive"},
		}
		if project == "management" && routerEnabled {
			commands = append(commands,
				[]string{"config", "set", "lab:subnetID", subnetID, "--stack", "dev", "--non-interactive"},
				[]string{"config", "set", "lab:backendPoolID", backendPoolID, "--stack", "dev", "--non-interactive"})
		}
		if project == "infrastructure" && s.TalosConfig != "" {
			enabled := "false"
			if talosEnabled {
				enabled = "true"
			}
			commands = append(commands,
				[]string{"config", "set", "lab:enableTalosImageStorage", enabled, "--stack", "dev", "--non-interactive"})
			if azureBootstrap {
				commands = append(commands,
					[]string{"config", "set", "lab:enableBootstrapEgress", "true", "--stack", "dev", "--non-interactive"})
			}
		}
		if project == "talos" && talosEnabled {
			var talosConfig stackConfig
			if err := yaml.Unmarshal([]byte(s.TalosConfig), &talosConfig); err != nil {
				return fmt.Errorf("decode Talos stack configuration: %w", err)
			}
			imageURL, err := stageTalosImage(ctx, foundation.TalosImageStorageName(s.SubscriptionID, lab.Name), fmt.Sprint(talosConfig.Config["lab:talosVersion"]))
			if err != nil {
				return fmt.Errorf("stage pinned Talos Azure image: %w", err)
			}
			commands = append(commands,
				[]string{"config", "set", "lab:talosImageURL", imageURL, "--stack", "dev", "--non-interactive"},
				[]string{"config", "set", "lab:controlplaneNIC", controlplaneNIC, "--stack", "dev", "--non-interactive"},
				[]string{"config", "set", "lab:worker1NIC", worker1NIC, "--stack", "dev", "--non-interactive"},
				[]string{"config", "set", "lab:worker2NIC", worker2NIC, "--stack", "dev", "--non-interactive"})
		}
		commands = append(commands,
			[]string{"preview", "--stack", "dev", "--non-interactive", "--suppress-outputs"},
			[]string{"up", "--stack", "dev", "--non-interactive", "--suppress-outputs", "--yes"})
		for _, args := range commands {
			if project == "infrastructure" && args[0] == "up" && azureBootstrap {
				cleanupNeeded = true
			}
			if project == "talos" && args[0] == "up" && azureBootstrap {
				cleanupSafe = false
			}
			if _, err := run(ctx, dir, args...); err != nil {
				return fmt.Errorf("%s %s failed: %w", project, args[0], err)
			}
			if project == "talos" && args[0] == "up" && azureBootstrap {
				cleanupSafe = true
			}
		}
		if project == "infrastructure" && (routerEnabled || talosEnabled) {
			output, err := run(ctx, dir, "stack", "output", "--stack", "dev", "--json", "--non-interactive")
			if err != nil {
				return fmt.Errorf("infrastructure stack output failed: %w", err)
			}
			var network struct {
				SubnetID                      string `json:"subnetID"`
				BackendPoolID                 string `json:"backendPoolID"`
				ResourceGroup                 string `json:"resourceGroup"`
				Location                      string `json:"location"`
				Controlplane0NIC              string `json:"controlplane-0NIC"`
				Worker01NIC                   string `json:"worker-01NIC"`
				Worker02NIC                   string `json:"worker-02NIC"`
				ImageStorageName              string `json:"imageStorageAccountName"`
				BootstrapSubnetID             string `json:"bootstrapSubnetID"`
				BootstrapIdentityID           string `json:"bootstrapIdentityID"`
				BootstrapScriptStorageAccount string `json:"bootstrapScriptStorageAccount"`
				BootstrapMarkerStorageAccount string `json:"bootstrapMarkerStorageAccount"`
			}
			if err := json.Unmarshal([]byte(output), &network); err != nil {
				return errors.New("infrastructure stack returned invalid network outputs")
			}
			identity := foundation.ManagementIdentityArgs{Location: network.Location, ResourceGroup: network.ResourceGroup}
			if routerEnabled {
				router := foundation.RouterArgs{Lab: lab, SubscriptionID: s.SubscriptionID,
					SubnetID: network.SubnetID, BackendPoolID: network.BackendPoolID,
					TailscaleClientID: s.TailscaleClientID, TailscaleAudience: s.TailscaleAudience, ProvisioningKey: s.RouterProvisioningKey}
				router.VMSize, _ = management.Config["lab:routerVMSize"].(string)
				if err := router.Validate(identity); err != nil {
					return fmt.Errorf("invalid infrastructure outputs for router: %w", err)
				}
			}
			subnetID, backendPoolID = network.SubnetID, network.BackendPoolID
			controlplaneNIC, worker1NIC, worker2NIC = network.Controlplane0NIC, network.Worker01NIC, network.Worker02NIC
			if talosEnabled && network.ImageStorageName != foundation.TalosImageStorageName(s.SubscriptionID, lab.Name) {
				return errors.New("infrastructure stack returned an unexpected Talos image storage account")
			}
			if talosEnabled && (controlplaneNIC == "" || worker1NIC == "" || worker2NIC == "") {
				return errors.New("infrastructure stack returned incomplete node NIC outputs")
			}
			if s.TalosConfig != "" {
				var talosConfig stackConfig
				if err := yaml.Unmarshal([]byte(s.TalosConfig), &talosConfig); err != nil {
					return fmt.Errorf("decode Talos stack configuration: %w", err)
				}
				if stringConfig(talosConfig.Config, "lab:bootstrapMode") == "azure" &&
					(network.BootstrapSubnetID != stringConfig(talosConfig.Config, "lab:bootstrapSubnetID") ||
						network.BootstrapIdentityID != stringConfig(talosConfig.Config, "lab:bootstrapIdentityID") ||
						network.BootstrapScriptStorageAccount != stringConfig(talosConfig.Config, "lab:bootstrapScriptStorageAccount") ||
						network.BootstrapMarkerStorageAccount != stringConfig(talosConfig.Config, "lab:bootstrapMarkerStorageAccount")) {
					return errors.New("Azure bootstrap configuration does not match infrastructure outputs")
				}
			}
		}
		if project == "management" && routerEnabled {
			output, err := run(ctx, dir, "stack", "output", "routerVMID", "--stack", "dev", "--json", "--non-interactive")
			if err != nil {
				return fmt.Errorf("management router output failed: %w", err)
			}
			var vmID string
			if err := json.Unmarshal([]byte(output), &vmID); err != nil ||
				!validRouterVMID(vmID, s.SubscriptionID, fmt.Sprint(management.Config["lab:resourceGroup"])) {
				return errors.New("management stack returned an invalid router VM ID")
			}
			if err := checkRouter(ctx, vmID); err != nil {
				return fmt.Errorf("router readiness check failed: %w", err)
			}
		}
	}
	return nil
}

func cleanupBootstrapEgress(ctx context.Context, root string, run Runner) error {
	dir := filepath.Join(root, "infra", "infrastructure")
	targets := []string{
		"--target", "urn:pulumi:dev::talos-az-lab-infrastructure::azure-native:network:Subnet::bootstrap",
		"--target", "urn:pulumi:dev::talos-az-lab-infrastructure::azure-native:network:NatGateway::bootstrap-egress",
		"--target", "urn:pulumi:dev::talos-az-lab-infrastructure::azure-native:network:PublicIPAddress::bootstrap-egress",
	}
	commands := [][]string{
		{"login", "azblob://infrastructure", "--non-interactive"},
		{"stack", "select", "dev", "--non-interactive"},
		{"config", "set", "lab:enableBootstrapEgress", "false", "--stack", "dev", "--non-interactive"},
		append([]string{"preview", "--stack", "dev", "--non-interactive", "--suppress-outputs"}, targets...),
		append([]string{"up", "--stack", "dev", "--non-interactive", "--suppress-outputs", "--yes"}, targets...),
	}
	for _, args := range commands {
		if _, err := run(ctx, dir, args...); err != nil {
			return fmt.Errorf("infrastructure %s: %w", args[0], err)
		}
	}
	return nil
}

func validateAzureBootstrapStack(output string) error {
	var stack struct {
		Project   string          `json:"project"`
		Resources json.RawMessage `json:"resources"`
	}
	if err := json.Unmarshal([]byte(output), &stack); err != nil ||
		stack.Project != "talos-az-lab-talos" || len(stack.Resources) == 0 {
		return errors.New("cannot verify Talos stack before Azure bootstrap")
	}
	var resources []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(stack.Resources, &resources); err != nil {
		return errors.New("cannot verify Talos stack resources before Azure bootstrap")
	}
	hasVM, hasAzureBootstrap := false, false
	for _, resource := range resources {
		if resource.Type == "" || resource.Name == "" {
			return errors.New("cannot verify incomplete Talos stack resources before Azure bootstrap")
		}
		if resource.Type == "talos:index/machineBootstrap:MachineBootstrap" {
			return errors.New("Azure bootstrap cannot be enabled on a stack with an existing Talos bootstrap resource")
		}
		if resource.Type == "azure-native:compute:VirtualMachine" {
			hasVM = true
		}
		if resource.Type == "azure-native:resources:Deployment" && resource.Name == "etcd-bootstrap-azure" {
			hasAzureBootstrap = true
		}
	}
	if hasVM && !hasAzureBootstrap {
		return errors.New("Azure bootstrap requires a fresh Talos stack; existing VMs require operator recovery")
	}
	return nil
}
