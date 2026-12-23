package foundation

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/pulumi/pulumi-azure-native-sdk/compute/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/resources/v3"
	"github.com/pulumi/pulumi-terraform-provider/sdks/go/talos/talos"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

//go:embed etcd-bootstrap.sh
var etcdBootstrapScript string

const Talosctl1150SHA256 = "609de34d0484df86edd70c75b6718e5de7260f11ca7b55cd68bc629d8fccd8da"
const Talosctl1150Blob = "talosctl-v1.15.0-linux-amd64"

type AzureBootstrapArgs struct {
	SubnetID             string
	IdentityID           string
	ScriptStorageAccount string
	MarkerStorageAccount string
	Container            string
}

var azureBootstrapStorageName = regexp.MustCompile(`^[a-z0-9]{3,24}$`)
var azureBootstrapContainerName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{1,61}[a-z0-9])$`)

func (a AzureBootstrapArgs) Validate(subscriptionID string) error {
	prefix := "/subscriptions/" + subscriptionID + "/resourceGroups/"
	if subscriptionID == "" || strings.ContainsAny(subscriptionID, "/?#") {
		return errors.New("Azure bootstrap requires a valid subscription ID")
	}
	validID := func(id, resourcePattern string) bool {
		if !strings.HasPrefix(strings.ToLower(id), strings.ToLower(prefix)) {
			return false
		}
		rest := id[len(prefix):]
		return regexp.MustCompile(`(?i)^[a-z0-9_.()-]+/providers/` + resourcePattern + `$`).MatchString(rest)
	}
	if !validID(a.SubnetID, `Microsoft\.Network/virtualNetworks/[a-z0-9_.()-]+/subnets/[a-z0-9_.()-]+`) ||
		!validID(a.IdentityID, `Microsoft\.ManagedIdentity/userAssignedIdentities/[a-z0-9_.()-]+`) {
		return errors.New("Azure bootstrap requires subnet and managed identity resource IDs in the configured subscription")
	}
	if !azureBootstrapStorageName.MatchString(a.ScriptStorageAccount) ||
		!azureBootstrapStorageName.MatchString(a.MarkerStorageAccount) ||
		a.ScriptStorageAccount == a.MarkerStorageAccount ||
		!azureBootstrapContainerName.MatchString(a.Container) || strings.Contains(a.Container, "--") {
		return errors.New("Azure bootstrap requires valid storage account and blob container names")
	}
	return nil
}

func azureBootstrapTemplate() map[string]any {
	parameter := func(name string) string { return "[parameters('" + name + "')]" }
	env := func(name, parameterName string, secret bool) map[string]any {
		key := "value"
		if secret {
			key = "secureValue"
		}
		return map[string]any{"name": name, key: parameter(parameterName)}
	}
	return map[string]any{
		"$schema":        "https://schema.management.azure.com/schemas/2019-04-01/deploymentTemplate.json#",
		"contentVersion": "1.0.0.0",
		"parameters": map[string]any{
			"location": map[string]any{"type": "string"}, "subnetId": map[string]any{"type": "string"},
			"identityId": map[string]any{"type": "string"}, "scriptStorageAccount": map[string]any{"type": "string"},
			"markerStorageAccount": map[string]any{"type": "string"},
			"imageStorageAccount":  map[string]any{"type": "string"},
			"container":            map[string]any{"type": "string"}, "controlPlaneIP": map[string]any{"type": "string"},
			"talosConfig": map[string]any{"type": "secureString"}, "markerPrefix": map[string]any{"type": "secureString"},
		},
		"resources": []any{map[string]any{
			"type": "Microsoft.Resources/deploymentScripts", "apiVersion": "2023-08-01",
			"name": "talos-etcd-bootstrap", "location": parameter("location"), "kind": "AzureCLI",
			"identity": map[string]any{
				"type": "UserAssigned",
				"userAssignedIdentities": map[string]any{
					parameter("identityId"): map[string]any{},
				},
			},
			"properties": map[string]any{
				"azCliVersion": "2.89.1", "retentionInterval": "P1D", "timeout": "PT30M",
				"cleanupPreference": "Always", "scriptContent": etcdBootstrapScript,
				"storageAccountSettings": map[string]any{"storageAccountName": parameter("scriptStorageAccount")},
				"containerSettings":      map[string]any{"subnetIds": []any{map[string]any{"id": parameter("subnetId")}}},
				"environmentVariables": []any{
					env("TALOS_CONFIG", "talosConfig", true),
					env("BOOTSTRAP_PREFIX", "markerPrefix", true),
					env("BOOTSTRAP_STORAGE_ACCOUNT", "markerStorageAccount", false),
					env("TALOS_IMAGE_STORAGE_ACCOUNT", "imageStorageAccount", false),
					env("BOOTSTRAP_CONTAINER", "container", false),
					env("CONTROL_PLANE_IP", "controlPlaneIP", false),
					map[string]any{"name": "TALOSCTL_SHA256", "value": Talosctl1150SHA256},
					map[string]any{"name": "TALOSCTL_BLOB", "value": Talosctl1150Blob},
				},
			},
		}},
	}
}

func createAzureBootstrap(ctx *pulumi.Context, a TalosArgs, controlPlane *compute.VirtualMachine,
	clientConfig pulumi.StringOutput, clientConfiguration talos.GetClientConfigurationClientConfigurationOutput,
) error {
	markerPrefix := clientConfiguration.ApplyT(func(c talos.GetClientConfigurationClientConfiguration) (string, error) {
		if c.CaCertificate == "" {
			return "", errors.New("Talos CA certificate is missing")
		}
		sum := sha256.Sum256([]byte("talos-etcd-bootstrap/" + a.Lab.Name + "/" + c.CaCertificate))
		return "clusters/" + hex.EncodeToString(sum[:]), nil
	}).(pulumi.StringOutput)
	values := resources.DeploymentParameterMap{
		"location":             &resources.DeploymentParameterArgs{Value: pulumi.String(a.Lab.Location)},
		"subnetId":             &resources.DeploymentParameterArgs{Value: pulumi.String(a.AzureBootstrap.SubnetID)},
		"identityId":           &resources.DeploymentParameterArgs{Value: pulumi.String(a.AzureBootstrap.IdentityID)},
		"scriptStorageAccount": &resources.DeploymentParameterArgs{Value: pulumi.String(a.AzureBootstrap.ScriptStorageAccount)},
		"markerStorageAccount": &resources.DeploymentParameterArgs{Value: pulumi.String(a.AzureBootstrap.MarkerStorageAccount)},
		"imageStorageAccount":  &resources.DeploymentParameterArgs{Value: pulumi.String(TalosImageStorageName(a.SubscriptionID, a.Lab.Name))},
		"container":            &resources.DeploymentParameterArgs{Value: pulumi.String(a.AzureBootstrap.Container)},
		"controlPlaneIP":       &resources.DeploymentParameterArgs{Value: pulumi.String(a.Lab.ControlPlaneIP)},
		"talosConfig":          &resources.DeploymentParameterArgs{Value: pulumi.ToSecret(clientConfig)},
		"markerPrefix":         &resources.DeploymentParameterArgs{Value: pulumi.ToSecret(markerPrefix)},
	}
	_, err := resources.NewDeployment(ctx, "etcd-bootstrap-azure", &resources.DeploymentArgs{
		ResourceGroupName: pulumi.String(a.ResourceGroup),
		DeploymentName:    pulumi.String("talos-etcd-bootstrap"),
		Properties: &resources.DeploymentPropertiesArgs{
			Mode: resources.DeploymentModeIncremental, Template: pulumi.Any(azureBootstrapTemplate()), Parameters: values,
		},
	}, pulumi.Protect(true), pulumi.DependsOn([]pulumi.Resource{controlPlane}),
		pulumi.AdditionalSecretOutputs([]string{"properties", "outputs"}))
	if err != nil {
		return fmt.Errorf("create Azure bootstrap deployment: %w", err)
	}
	return nil
}
