package foundation

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/pulumi/pulumi-azure-native-sdk/compute/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/managedidentity/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/network/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"golang.org/x/crypto/ssh"
)

type RouterArgs struct {
	Lab               config.Lab
	SubscriptionID    string
	SubnetID          string
	BackendPoolID     string
	VMSize            string
	ProvisioningKey   string
	TailscaleClientID string
	TailscaleAudience string
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
var tailscaleIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{20,128}$`)
var vmSizePattern = regexp.MustCompile(`^Standard_[a-zA-Z0-9_]{1,64}$`)

func (a RouterArgs) vmSize() string {
	if a.VMSize == "" {
		return "Standard_B1ms"
	}
	return a.VMSize
}

func (a RouterArgs) Validate(identity ManagementIdentityArgs) error {
	if err := a.Lab.Validate(); err != nil {
		return err
	}
	if a.Lab.Name != identity.ResourceGroup || a.Lab.Location != identity.Location ||
		!uuidPattern.MatchString(a.SubscriptionID) ||
		!uuidPattern.MatchString(a.TailscaleAudience) ||
		!vmSizePattern.MatchString(a.vmSize()) ||
		!tailscaleIDPattern.MatchString(a.TailscaleClientID) {
		return errors.New("router requires matching Azure scope and valid Tailscale federation identifiers")
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(a.ProvisioningKey))
	if err != nil || len(options) != 0 || len(bytes.TrimSpace(rest)) != 0 ||
		key.Type() != ssh.KeyAlgoED25519 ||
		!bytes.Equal(bytes.TrimSpace([]byte(a.ProvisioningKey)), bytes.TrimSpace(ssh.MarshalAuthorizedKey(key))) {
		return errors.New("router requires a single canonical Ed25519 provisioning public key")
	}
	base := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/",
		a.SubscriptionID, a.Lab.Name)
	if !resourceIDMatches(a.SubnetID, base, "virtualNetworks", "subnets") ||
		!resourceIDMatches(a.BackendPoolID, base, "loadBalancers", "backendAddressPools") {
		return errors.New("router network IDs must reference the configured subscription and resource group")
	}
	return nil
}

func resourceIDMatches(id, base, parentType, childType string) bool {
	pattern := `(?i)^` + regexp.QuoteMeta(base+parentType+"/") +
		`[a-z0-9_.-]+/` + regexp.QuoteMeta(childType) + `/[a-z0-9_.-]+$`
	return regexp.MustCompile(pattern).MatchString(id)
}

func routerCloudInit(a RouterArgs, identityClientID string) (string, error) {
	if !uuidPattern.MatchString(identityClientID) {
		return "", errors.New("invalid router managed identity client ID")
	}
	ips := append([]string{a.Lab.ControlPlaneIP}, a.Lab.WorkerIPs...)
	routes := make([]string, len(ips))
	for i, ip := range ips {
		routes[i] = ip + "/32"
	}
	data := fmt.Sprintf(`#cloud-config
package_update: true
packages: [ca-certificates, curl]
write_files:
  - path: /etc/systemd/system/talos-router.service
    permissions: '0644'
    content: |
      [Unit]
      Description=Enroll the temporary Talos management router
      Wants=network-online.target tailscaled.service
      After=network-online.target tailscaled.service cloud-final.service
      StartLimitIntervalSec=0
      [Service]
      Type=oneshot
      Environment=AZURE_CLIENT_ID=%s
      ExecStart=/usr/bin/tailscale up --client-id=%s --audience=%s --advertise-tags=tag:talos-lab-router --advertise-routes=%s --snat-subnet-routes=true --accept-dns=false --accept-routes=false --ssh=false --timeout=2m
      RemainAfterExit=yes
      Restart=on-failure
      RestartSec=20
      [Install]
      WantedBy=multi-user.target
  - path: /etc/sysctl.d/99-talos-router.conf
    permissions: '0644'
    content: |
      net.ipv4.ip_forward = 1
runcmd:
  - |
    set -eu
    for unit in ssh.socket ssh.service; do
      if systemctl is-active --quiet "$unit"; then systemctl stop "$unit"; fi
      systemctl mask "$unit"
    done
    sysctl --system
    curl --retry 5 --connect-timeout 15 -fsSL https://pkgs.tailscale.com/stable/ubuntu/noble.noarmor.gpg -o /usr/share/keyrings/tailscale-archive-keyring.gpg
    echo '3e03dacf222698c60b8e2f990b809ca1b3e104de127767864284e6c228f1fb39  /usr/share/keyrings/tailscale-archive-keyring.gpg' | sha256sum -c -
    echo 'deb [signed-by=/usr/share/keyrings/tailscale-archive-keyring.gpg] https://pkgs.tailscale.com/stable/ubuntu noble main' > /etc/apt/sources.list.d/tailscale.list
    apt-get update
    DEBIAN_FRONTEND=noninteractive apt-get install -y tailscale=1.106.6
    apt-mark hold tailscale
    systemctl enable --now tailscaled
    systemctl enable talos-router.service
    systemctl start --no-block talos-router.service
`, identityClientID, a.TailscaleClientID, a.TailscaleAudience, strings.Join(routes, ","))
	return base64.StdEncoding.EncodeToString([]byte(data)), nil
}

func createRouter(ctx *pulumi.Context, identityArgs ManagementIdentityArgs, a RouterArgs, identity *managedidentity.UserAssignedIdentity) error {
	nic, err := network.NewNetworkInterface(ctx, "management-router", &network.NetworkInterfaceArgs{
		ResourceGroupName: pulumi.String(identityArgs.ResourceGroup), Location: pulumi.String(identityArgs.Location),
		EnableIPForwarding: pulumi.Bool(true),
		IpConfigurations: network.NetworkInterfaceIPConfigurationArray{&network.NetworkInterfaceIPConfigurationArgs{
			Name: pulumi.String("primary"), Primary: pulumi.Bool(true),
			PrivateIPAllocationMethod: pulumi.String("Static"), PrivateIPAddress: pulumi.String(a.Lab.ManagementIP),
			Subnet:                          &network.SubnetTypeArgs{Id: pulumi.String(a.SubnetID)},
			LoadBalancerBackendAddressPools: network.BackendAddressPoolArray{&network.BackendAddressPoolArgs{Id: pulumi.String(a.BackendPoolID)}},
		}},
	})
	if err != nil {
		return err
	}
	customData := identity.ClientId.ApplyT(func(clientID string) (string, error) {
		return routerCloudInit(a, clientID)
	}).(pulumi.StringOutput)
	vm, err := compute.NewVirtualMachine(ctx, "management-router", &compute.VirtualMachineArgs{
		ResourceGroupName: pulumi.String(identityArgs.ResourceGroup), Location: pulumi.String(identityArgs.Location),
		Identity: &compute.VirtualMachineIdentityArgs{
			Type:                   compute.ResourceIdentityTypeUserAssigned,
			UserAssignedIdentities: pulumi.StringArray{identity.ID().ToStringOutput()},
		},
		HardwareProfile: &compute.HardwareProfileArgs{VmSize: pulumi.String(a.vmSize())},
		NetworkProfile: &compute.NetworkProfileArgs{NetworkInterfaces: compute.NetworkInterfaceReferenceArray{
			&compute.NetworkInterfaceReferenceArgs{Id: nic.ID(), Primary: pulumi.Bool(true), DeleteOption: pulumi.String("Detach")},
		}},
		OsProfile: &compute.OSProfileArgs{
			ComputerName: pulumi.String("talos-router"), AdminUsername: pulumi.String("laboperator"), CustomData: customData,
			LinuxConfiguration: &compute.LinuxConfigurationArgs{
				DisablePasswordAuthentication: pulumi.Bool(true), ProvisionVMAgent: pulumi.Bool(true),
				Ssh: &compute.SshConfigurationArgs{PublicKeys: compute.SshPublicKeyTypeArray{
					&compute.SshPublicKeyTypeArgs{KeyData: pulumi.String(a.ProvisioningKey), Path: pulumi.String("/home/laboperator/.ssh/authorized_keys")},
				}},
			},
		},
		StorageProfile: &compute.StorageProfileArgs{
			ImageReference: &compute.ImageReferenceArgs{Publisher: pulumi.String("Canonical"), Offer: pulumi.String("ubuntu-24_04-lts"), Sku: pulumi.String("server"), Version: pulumi.String("24.04.202612110")},
			OsDisk: &compute.OSDiskArgs{CreateOption: pulumi.String("FromImage"), DiskSizeGB: pulumi.Int(32),
				DeleteOption: pulumi.String("Delete"), ManagedDisk: &compute.ManagedDiskParametersArgs{StorageAccountType: pulumi.String("StandardSSD_LRS")}},
		},
		DiagnosticsProfile: &compute.DiagnosticsProfileArgs{BootDiagnostics: &compute.BootDiagnosticsArgs{Enabled: pulumi.Bool(true)}},
	}, pulumi.AdditionalSecretOutputs([]string{"systemData"}))
	if err != nil {
		return err
	}
	ctx.Export("routerVMID", vm.ID())
	ctx.Export("routerPrivateIP", pulumi.String(a.Lab.ManagementIP))
	return nil
}
