package foundation

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"regexp"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/pulumi/pulumi-azure-native-sdk/compute/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"golang.org/x/crypto/ssh"
)

type TalosArgs struct {
	Lab             config.Lab
	ResourceGroup   string
	ImageURL        string
	Version         string
	ProvisioningKey string
	NICIDs          []string
	Enabled         bool
}

var talosVersionPattern = regexp.MustCompile(`^v1\.14\.[0-9]+$`)

func (a TalosArgs) Validate() error {
	if err := a.Lab.Validate(); err != nil {
		return err
	}
	if a.ResourceGroup != a.Lab.Name {
		return errors.New("Talos resource group must match the lab")
	}
	if !a.Enabled {
		return nil
	}
	u, err := url.Parse(a.ImageURL)
	if err != nil || u.Scheme != "https" || u.Host != "factory.talos.dev" ||
		!talosVersionPattern.MatchString(a.Version) ||
		u.Path != "/image/376567988ad370138ad8b2698212367b8edcb69b5fd68c80be1f2ec7d603b4ba/"+a.Version+"/azure-amd64.vhd" {
		return errors.New("Talos image must be a pinned https factory v1.14.x azure-amd64.vhd URL")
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
	return nil
}

func Talos(ctx *pulumi.Context, a TalosArgs) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if !a.Enabled {
		return nil
	}
	image, err := compute.NewImage(ctx, "talos-azure-amd64", &compute.ImageArgs{
		ResourceGroupName: pulumi.String(a.ResourceGroup),
		Location:          pulumi.String(a.Lab.Location),
		HyperVGeneration:  pulumi.String("V2"),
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
	for i, nicID := range a.NICIDs {
		name := "controlplane-0"
		if i > 0 {
			name = fmt.Sprintf("worker-%02d", i)
		}
		_, err := compute.NewVirtualMachine(ctx, name, &compute.VirtualMachineArgs{
			ResourceGroupName: pulumi.String(a.ResourceGroup),
			Location:          pulumi.String(a.Lab.Location),
			VmName:            pulumi.String(name),
			HardwareProfile:   &compute.HardwareProfileArgs{VmSize: pulumi.String(a.Lab.VMSize)},
			NetworkProfile: &compute.NetworkProfileArgs{
				NetworkInterfaces: compute.NetworkInterfaceReferenceArray{
					&compute.NetworkInterfaceReferenceArgs{Id: pulumi.String(nicID), Primary: pulumi.Bool(true), DeleteOption: pulumi.String("Detach")},
				},
			},
			OsProfile: &compute.OSProfileArgs{
				ComputerName: pulumi.String(name), AdminUsername: pulumi.String("talos"),
				LinuxConfiguration: &compute.LinuxConfigurationArgs{
					DisablePasswordAuthentication: pulumi.Bool(true),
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
	}
	return nil
}
