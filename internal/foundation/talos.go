package foundation

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/pulumi/pulumi-azure-native-sdk/compute/v3"
	"github.com/pulumi/pulumi-terraform-provider/sdks/go/talos/talos"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"golang.org/x/crypto/ssh"
)

type TalosArgs struct {
	Lab               config.Lab
	ResourceGroup     string
	SubscriptionID    string
	ImageURL          string
	Version           string
	KubernetesVersion string
	ProvisioningKey   string
	NICIDs            []string
	Enabled           bool
	Bootstrap         bool
	BootstrapMode     string
	AzureBootstrap    AzureBootstrapArgs
}

var talosVersionPattern = regexp.MustCompile(`^v1\.15\.[0-9]+$`)
var kubernetesVersionPattern = regexp.MustCompile(`^v1\.36\.[0-9]+$`)

func (a TalosArgs) Validate() error {
	if err := a.Lab.Validate(); err != nil {
		return err
	}
	if a.ResourceGroup != a.Lab.Name {
		return errors.New("Talos resource group must match the lab")
	}
	if !talosVersionPattern.MatchString(a.Version) {
		return errors.New("Talos version must be pinned to v1.15.x")
	}
	if a.Bootstrap && !a.Enabled {
		return errors.New("Talos bootstrap requires enabled nodes")
	}
	if a.BootstrapMode != "" && a.BootstrapMode != "provider" && a.BootstrapMode != "azure" {
		return errors.New("Talos bootstrap mode must be provider or azure")
	}
	if a.BootstrapMode == "azure" {
		if !a.Bootstrap || a.Version != "v1.15.0" {
			return errors.New("Azure bootstrap requires bootstrap enabled and the pinned Talos v1.15.0 client")
		}
		if err := a.AzureBootstrap.Validate(a.SubscriptionID); err != nil {
			return err
		}
		groupPrefix := "/subscriptions/" + a.SubscriptionID + "/resourceGroups/" + a.Lab.Name + "/providers/"
		if a.Lab.BootstrapSubnetCIDR == "" ||
			!strings.HasPrefix(strings.ToLower(a.AzureBootstrap.SubnetID), strings.ToLower(groupPrefix+"Microsoft.Network/virtualNetworks/")) ||
			!strings.HasSuffix(strings.ToLower(a.AzureBootstrap.SubnetID), "/subnets/bootstrap") ||
			!strings.EqualFold(a.AzureBootstrap.IdentityID, groupPrefix+"Microsoft.ManagedIdentity/userAssignedIdentities/"+a.Lab.Name+"-bootstrap") ||
			a.AzureBootstrap.ScriptStorageAccount != BootstrapStorageName("s", a.SubscriptionID, a.Lab.Name) ||
			a.AzureBootstrap.MarkerStorageAccount != BootstrapStorageName("m", a.SubscriptionID, a.Lab.Name) ||
			a.AzureBootstrap.Container != "bootstrap-markers" {
			return errors.New("Azure bootstrap requires the dedicated lab subnet, identity and storage resources")
		}
	}
	if !a.Enabled {
		return nil
	}
	u, err := url.Parse(a.ImageURL)
	expectedURL := fmt.Sprintf("https://%s.blob.core.windows.net/talos-images/%s",
		TalosImageStorageName(a.SubscriptionID, a.ResourceGroup), TalosImageBlobName(a.Version))
	if !talosVersionPattern.MatchString(a.Version) ||
		!kubernetesVersionPattern.MatchString(a.KubernetesVersion) ||
		err != nil || u.String() != expectedURL {
		return errors.New("Talos image must use the pinned public Azure VHD blob and supported versions")
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(a.ProvisioningKey))
	if err != nil || len(options) != 0 || len(bytes.TrimSpace(rest)) != 0 ||
		key.Type() != ssh.KeyAlgoED25519 ||
		!bytes.Equal(bytes.TrimSpace([]byte(a.ProvisioningKey)), bytes.TrimSpace(ssh.MarshalAuthorizedKey(key))) {
		return errors.New("Talos provisioning requires a canonical Ed25519 public key")
	}
	if len(a.NICIDs) != 1+len(a.Lab.WorkerIPs) {
		return errors.New("Talos nodes require one NIC for the control plane and one for each worker")
	}
	for _, id := range a.NICIDs {
		u, err := url.Parse(id)
		if err != nil || !strings.HasPrefix(id, "/subscriptions/") ||
			!strings.Contains(id, "/providers/Microsoft.Network/networkInterfaces/") || u.IsAbs() {
			return errors.New("Talos nodes require valid Azure NIC resource IDs")
		}
	}
	return nil
}

func Talos(ctx *pulumi.Context, a TalosArgs) error {
	if err := a.Validate(); err != nil {
		return err
	}
	secrets, err := talos.NewMachineSecrets(ctx, "cluster-secrets", &talos.MachineSecretsArgs{
		TalosVersion: pulumi.StringPtr(talosSecretsVersion(a.Version)),
	}, pulumi.Protect(true), pulumi.AdditionalSecretOutputs([]string{"clientConfiguration", "machineSecrets"}))
	if err != nil {
		return err
	}
	clientConfiguration := secrets.ClientConfiguration.ApplyT(func(value talos.MachineSecretsClientConfiguration) (talos.GetClientConfigurationClientConfiguration, error) {
		if value.CaCertificate == nil || value.ClientCertificate == nil || value.ClientKey == nil ||
			*value.CaCertificate == "" || *value.ClientCertificate == "" || *value.ClientKey == "" {
			return talos.GetClientConfigurationClientConfiguration{}, errors.New("Talos provider returned an incomplete client configuration")
		}
		return talos.GetClientConfigurationClientConfiguration{
			CaCertificate: *value.CaCertificate, ClientCertificate: *value.ClientCertificate, ClientKey: *value.ClientKey,
		}, nil
	}).(talos.GetClientConfigurationClientConfigurationOutput)
	clientConfiguration = pulumi.ToSecret(clientConfiguration).(talos.GetClientConfigurationClientConfigurationOutput)
	clientConfig := talos.GetClientConfigurationOutput(ctx, talos.GetClientConfigurationOutputArgs{
		ClusterName:         pulumi.String(a.Lab.Name),
		ClientConfiguration: clientConfiguration,
		Endpoints:           pulumi.StringArray{pulumi.String(a.Lab.ControlPlaneIP)},
		Nodes:               pulumi.StringArray{pulumi.String(a.Lab.ControlPlaneIP)},
	})
	ctx.Export("talosconfig", pulumi.ToSecret(clientConfig.TalosConfig()))
	if !a.Enabled {
		return nil
	}
	imageName := "talos-" + strings.ReplaceAll(strings.TrimPrefix(a.Version, "v"), ".", "-")
	image, err := compute.NewImage(ctx, "talos-azure-amd64", &compute.ImageArgs{
		ImageName: pulumi.StringPtr(imageName), ResourceGroupName: pulumi.String(a.ResourceGroup),
		Location: pulumi.StringPtr(a.Lab.Location), HyperVGeneration: pulumi.StringPtr("V2"),
		StorageProfile: &compute.ImageStorageProfileArgs{
			OsDisk: &compute.ImageOSDiskArgs{
				BlobUri: pulumi.StringPtr(a.ImageURL), OsState: compute.OperatingSystemStateTypesGeneralized,
				OsType: compute.OperatingSystemTypesLinux, DiskSizeGB: pulumi.IntPtr(32),
			},
		},
	})
	if err != nil {
		return err
	}
	var controlPlane *compute.VirtualMachine
	for i, nicID := range a.NICIDs {
		name, machineType := talosNodeName(i), "worker"
		if i == 0 {
			machineType = "controlplane"
		}
		machineSecrets := secrets.MachineSecrets.ApplyT(func(value talos.MachineSecretsMachineSecrets) (talos.GetMachineConfigurationMachineSecrets, error) {
			encoded, err := json.Marshal(value)
			if err != nil {
				return talos.GetMachineConfigurationMachineSecrets{}, fmt.Errorf("serialize persistent Talos secrets: %w", err)
			}
			var converted talos.GetMachineConfigurationMachineSecrets
			if err := json.Unmarshal(encoded, &converted); err != nil {
				return talos.GetMachineConfigurationMachineSecrets{}, fmt.Errorf("convert persistent Talos secrets: %w", err)
			}
			return converted, nil
		}).(talos.GetMachineConfigurationMachineSecretsOutput)
		machineSecrets = pulumi.ToSecret(machineSecrets).(talos.GetMachineConfigurationMachineSecretsOutput)
		configuration := talos.GetMachineConfigurationOutput(ctx, talos.GetMachineConfigurationOutputArgs{
			ClusterName:     pulumi.String(a.Lab.Name),
			ClusterEndpoint: pulumi.String("https://" + a.Lab.ControlPlaneIP + ":6443"),
			MachineType:     pulumi.String(machineType), TalosVersion: pulumi.StringPtr(a.Version),
			KubernetesVersion: pulumi.StringPtr(a.KubernetesVersion), MachineSecrets: machineSecrets,
			ConfigPatches: pulumi.StringArray{pulumi.String(talosMachineConfigPatch(a.Lab, machineType))},
		})
		machineConfiguration := pulumi.ToSecret(configuration.MachineConfiguration()).(pulumi.StringOutput)
		customData := machineConfiguration.ApplyT(func(value string) (string, error) {
			if strings.TrimSpace(value) == "" {
				return "", errors.New("Talos provider returned an empty machine configuration")
			}
			encoded := base64.StdEncoding.EncodeToString([]byte(value))
			if len(encoded) > 64*1024 {
				return "", errors.New("Talos machine configuration exceeds Azure's custom-data size limit")
			}
			return encoded, nil
		}).(pulumi.StringOutput).ToStringPtrOutput()
		vm, err := compute.NewVirtualMachine(ctx, name, &compute.VirtualMachineArgs{
			ResourceGroupName: pulumi.String(a.ResourceGroup), Location: pulumi.String(a.Lab.Location),
			VmName: pulumi.String(name), HardwareProfile: &compute.HardwareProfileArgs{VmSize: pulumi.String(a.Lab.VMSize)},
			NetworkProfile: &compute.NetworkProfileArgs{NetworkInterfaces: compute.NetworkInterfaceReferenceArray{
				&compute.NetworkInterfaceReferenceArgs{Id: pulumi.String(nicID), Primary: pulumi.Bool(true), DeleteOption: pulumi.String("Detach")},
			}},
			OsProfile: &compute.OSProfileArgs{
				ComputerName: pulumi.String(name), AdminUsername: pulumi.String("talos"),
				CustomData: customData,
				LinuxConfiguration: &compute.LinuxConfigurationArgs{
					DisablePasswordAuthentication: pulumi.Bool(true),
					ProvisionVMAgent:              pulumi.Bool(false),
					Ssh: &compute.SshConfigurationArgs{PublicKeys: compute.SshPublicKeyTypeArray{
						&compute.SshPublicKeyTypeArgs{KeyData: pulumi.String(a.ProvisioningKey), Path: pulumi.String("/home/talos/.ssh/authorized_keys")},
					}},
				},
			},
			StorageProfile: &compute.StorageProfileArgs{
				ImageReference: &compute.ImageReferenceArgs{Id: image.ID()},
				OsDisk: &compute.OSDiskArgs{
					CreateOption: pulumi.String("FromImage"), DiskSizeGB: pulumi.Int(a.Lab.OSDiskGiB),
					DeleteOption: pulumi.String("Delete"),
					ManagedDisk:  &compute.ManagedDiskParametersArgs{StorageAccountType: pulumi.String("StandardSSD_LRS")},
				},
			},
			DiagnosticsProfile: &compute.DiagnosticsProfileArgs{
				BootDiagnostics: &compute.BootDiagnosticsArgs{Enabled: pulumi.Bool(true)},
			},
		})
		if err != nil {
			return err
		}
		if i == 0 {
			controlPlane = vm
		}
	}
	if a.Bootstrap && a.BootstrapMode == "azure" {
		if err := createAzureBootstrap(ctx, a, controlPlane, clientConfig.TalosConfig(), clientConfiguration); err != nil {
			return err
		}
	} else if a.Bootstrap {
		bootstrapClient := clientConfiguration.ApplyT(func(value talos.GetClientConfigurationClientConfiguration) talos.MachineBootstrapClientConfiguration {
			return talos.MachineBootstrapClientConfiguration{
				CaCertificate: value.CaCertificate, ClientCertificate: value.ClientCertificate, ClientKey: value.ClientKey,
			}
		}).(talos.MachineBootstrapClientConfigurationOutput)
		bootstrapClient = pulumi.ToSecret(bootstrapClient).(talos.MachineBootstrapClientConfigurationOutput)
		_, err := talos.NewMachineBootstrap(ctx, "etcd-bootstrap", &talos.MachineBootstrapArgs{
			Node:                pulumi.String(a.Lab.ControlPlaneIP),
			Endpoint:            pulumi.StringPtr(a.Lab.ControlPlaneIP),
			ClientConfiguration: bootstrapClient.ToMachineBootstrapClientConfigurationPtrOutput(),
		}, pulumi.Protect(true), pulumi.DependsOn([]pulumi.Resource{controlPlane}),
			pulumi.AdditionalSecretOutputs([]string{"clientConfiguration"}))
		if err != nil {
			return err
		}
	}
	return nil
}

func TalosImageStorageName(subscriptionID, resourceGroup string) string {
	scope := strings.ToLower(strings.TrimSpace(subscriptionID)) + "/" + strings.ToLower(strings.TrimSpace(resourceGroup))
	sum := sha256.Sum256([]byte("talos-image-storage/" + scope))
	return "talosimg" + hex.EncodeToString(sum[:6])
}

func TalosImageBlobName(version string) string {
	return fmt.Sprintf("talos-%s-azure-amd64.vhd", strings.TrimPrefix(version, "v"))
}

func talosSecretsVersion(version string) string {
	parts := strings.Split(version, ".")
	return strings.Join(parts[:2], ".")
}

func talosNodeName(index int) string {
	if index == 0 {
		return "controlplane-0"
	}
	return fmt.Sprintf("worker-%02d", index)
}

func talosMachineConfigPatch(lab config.Lab, machineType string) string {
	patch := fmt.Sprintf(`apiVersion: v1alpha1
kind: KubeNetworkConfig
podSubnets:
  - %s
serviceSubnets:
  - %s
`, lab.PodCIDR, lab.ServiceCIDR)
	if machineType == "controlplane" {
		patch += `---
apiVersion: v1alpha1
kind: KubeFlannelCNIConfig
kubeNetworkPoliciesEnabled: true
kubeNetworkPoliciesArgs:
  - --hostname-override=$(MY_NODE_NAME)
  - --v=2
  - --metrics-bind-address=127.0.0.1:9080
`
	}
	return patch
}
