package foundation

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/pulumi/pulumi-azure-native-sdk/network/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/resources/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/storage/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func Network(ctx *pulumi.Context, c config.Lab) error {
	return buildNetwork(ctx, c, "", false, false)
}

func NetworkWithTalosImageStorage(ctx *pulumi.Context, c config.Lab, subscriptionID string, enabled bool) error {
	return buildNetwork(ctx, c, subscriptionID, enabled, false)
}

func NetworkWithBootstrapEgress(ctx *pulumi.Context, c config.Lab, subscriptionID string, talosImageStorage, bootstrapEgress bool) error {
	return buildNetwork(ctx, c, subscriptionID, talosImageStorage, bootstrapEgress)
}

func buildNetwork(ctx *pulumi.Context, c config.Lab, subscriptionID string, talosImageStorage, bootstrapEgress bool) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if talosImageStorage && strings.TrimSpace(subscriptionID) == "" {
		return errors.New("Talos image storage requires an Azure subscription ID")
	}
	if c.BootstrapSubnetCIDR != "" && strings.TrimSpace(subscriptionID) == "" {
		return errors.New("Azure bootstrap infrastructure requires a subscription ID")
	}
	if bootstrapEgress && c.BootstrapSubnetCIDR == "" {
		return errors.New("Azure bootstrap egress requires the dedicated bootstrap subnet")
	}
	rg, err := resources.NewResourceGroup(ctx, "cluster", &resources.ResourceGroupArgs{
		ResourceGroupName: pulumi.String(c.Name), Location: pulumi.String(c.Location),
	})
	if err != nil {
		return err
	}
	if talosImageStorage {
		account, err := storage.NewStorageAccount(ctx, "talos-image-store", &storage.StorageAccountArgs{
			AccountName: pulumi.StringPtr(TalosImageStorageName(subscriptionID, c.Name)), ResourceGroupName: rg.Name,
			Location: rg.Location, Kind: storage.KindStorageV2,
			Sku:                   storage.SkuArgs{Name: storage.SkuName_Standard_LRS},
			AllowBlobPublicAccess: pulumi.BoolPtr(true), AllowSharedKeyAccess: pulumi.BoolPtr(false),
			DefaultToOAuthAuthentication: pulumi.BoolPtr(true), EnableHttpsTrafficOnly: pulumi.BoolPtr(true),
			MinimumTlsVersion: pulumi.StringPtr("TLS1_2"), AllowCrossTenantReplication: pulumi.BoolPtr(false),
			Tags: pulumi.StringMap{"purpose": pulumi.String("public-talos-image-cache")},
		})
		if err != nil {
			return err
		}
		_, err = storage.NewBlobContainer(ctx, "talos-image-container", &storage.BlobContainerArgs{
			ResourceGroupName: rg.Name, AccountName: account.Name,
			ContainerName: pulumi.StringPtr("talos-images"), PublicAccess: storage.PublicAccessBlob,
		})
		if err != nil {
			return err
		}
		ctx.Export("imageStorageAccountName", account.Name)
	}
	nodeIPs := append([]string{c.ControlPlaneIP}, c.WorkerIPs...)
	prefixes := pulumi.StringArray{}
	for _, ip := range nodeIPs {
		prefixes = append(prefixes, pulumi.String(ip+"/32"))
	}
	rules := network.SecurityRuleTypeArray{
		&network.SecurityRuleTypeArgs{
			Name: pulumi.String("node-to-node"), Priority: pulumi.Int(100),
			Direction: pulumi.String("Inbound"), Access: pulumi.String("Allow"), Protocol: pulumi.String("*"),
			SourceAddressPrefixes: prefixes, DestinationAddressPrefixes: prefixes,
			SourcePortRange: pulumi.String("*"), DestinationPortRange: pulumi.String("*"),
		},
		&network.SecurityRuleTypeArgs{
			Name: pulumi.String("temporary-management"), Priority: pulumi.Int(110),
			Direction: pulumi.String("Inbound"), Access: pulumi.String("Allow"), Protocol: pulumi.String("Tcp"),
			SourceAddressPrefix: pulumi.String(c.ManagementIP + "/32"), DestinationAddressPrefixes: prefixes,
			SourcePortRange:       pulumi.String("*"),
			DestinationPortRanges: pulumi.StringArray{pulumi.String("6443"), pulumi.String("50000")},
		},
		&network.SecurityRuleTypeArgs{
			Name: pulumi.String("deny-other-inbound"), Priority: pulumi.Int(4000),
			Direction: pulumi.String("Inbound"), Access: pulumi.String("Deny"), Protocol: pulumi.String("*"),
			SourceAddressPrefix: pulumi.String("*"), DestinationAddressPrefix: pulumi.String("*"),
			SourcePortRange: pulumi.String("*"), DestinationPortRange: pulumi.String("*"),
		},
	}
	if c.BootstrapSubnetCIDR != "" {
		rules = append(rules, &network.SecurityRuleTypeArgs{
			Name: pulumi.String("azure-bootstrap"), Priority: pulumi.Int(120),
			Direction: pulumi.String("Inbound"), Access: pulumi.String("Allow"), Protocol: pulumi.String("Tcp"),
			SourceAddressPrefix:      pulumi.String(c.BootstrapSubnetCIDR),
			DestinationAddressPrefix: pulumi.String(c.ControlPlaneIP + "/32"),
			SourcePortRange:          pulumi.String("*"), DestinationPortRange: pulumi.String("50000"),
		})
	}
	nsg, err := network.NewNetworkSecurityGroup(ctx, "nodes", &network.NetworkSecurityGroupArgs{
		ResourceGroupName: rg.Name, Location: rg.Location, SecurityRules: rules,
	})
	if err != nil {
		return err
	}
	vnet, err := network.NewVirtualNetwork(ctx, "cluster", &network.VirtualNetworkArgs{
		ResourceGroupName: rg.Name, Location: rg.Location,
		AddressSpace: &network.AddressSpaceArgs{AddressPrefixes: pulumi.StringArray{pulumi.String(c.VNetCIDR)}},
	})
	if err != nil {
		return err
	}
	var nodeSubnetOptions []pulumi.ResourceOption
	if c.BootstrapSubnetCIDR != "" {
		bootstrapSubnet, err := createBootstrapInfrastructure(ctx, c, subscriptionID, rg, vnet, bootstrapEgress)
		if err != nil {
			return err
		}
		nodeSubnetOptions = append(nodeSubnetOptions, pulumi.DependsOn([]pulumi.Resource{bootstrapSubnet}))
	}
	subnet, err := network.NewSubnet(ctx, "nodes", &network.SubnetArgs{
		ResourceGroupName: rg.Name, VirtualNetworkName: vnet.Name,
		SubnetName: pulumi.String("nodes"), AddressPrefix: pulumi.String(c.NodeCIDR),
		DefaultOutboundAccess: pulumi.Bool(false),
		NetworkSecurityGroup:  &network.NetworkSecurityGroupTypeArgs{Id: nsg.ID()},
	}, nodeSubnetOptions...)
	if err != nil {
		return err
	}
	publicIP, err := network.NewPublicIPAddress(ctx, "egress", &network.PublicIPAddressArgs{
		ResourceGroupName: rg.Name, Location: rg.Location,
		Sku:                      &network.PublicIPAddressSkuArgs{Name: pulumi.String("Standard")},
		PublicIPAllocationMethod: pulumi.String("Static"), PublicIPAddressVersion: pulumi.String("IPv4"),
	})
	if err != nil {
		return err
	}
	lbName := c.Name + "-egress"
	lbID := pulumi.Sprintf("%s/providers/Microsoft.Network/loadBalancers/%s", rg.ID(), lbName)
	poolID := pulumi.Sprintf("%s/backendAddressPools/nodes", lbID)
	frontendID := pulumi.Sprintf("%s/frontendIPConfigurations/egress", lbID)
	lb, err := network.NewLoadBalancer(ctx, "egress", &network.LoadBalancerArgs{
		ResourceGroupName: rg.Name, Location: rg.Location, LoadBalancerName: pulumi.String(lbName),
		Sku:                 &network.LoadBalancerSkuArgs{Name: pulumi.String("Standard")},
		BackendAddressPools: network.BackendAddressPoolArray{&network.BackendAddressPoolArgs{Name: pulumi.String("nodes")}},
		FrontendIPConfigurations: network.FrontendIPConfigurationArray{&network.FrontendIPConfigurationArgs{
			Name: pulumi.String("egress"), PublicIPAddress: &network.PublicIPAddressTypeArgs{Id: publicIP.ID()},
		}},
		OutboundRules: network.OutboundRuleArray{&network.OutboundRuleArgs{
			Name: pulumi.String("explicit-snat"), Protocol: pulumi.String("All"),
			AllocatedOutboundPorts: pulumi.Int(c.SNATPorts), IdleTimeoutInMinutes: pulumi.Int(4),
			BackendAddressPool:       &network.SubResourceArgs{Id: poolID},
			FrontendIPConfigurations: network.SubResourceArray{&network.SubResourceArgs{Id: frontendID}},
		}},
		LoadBalancingRules: network.LoadBalancingRuleArray{},
		InboundNatRules:    network.InboundNatRuleTypeArray{}, InboundNatPools: network.InboundNatPoolArray{},
	}, pulumi.DependsOn([]pulumi.Resource{subnet}))
	if err != nil {
		return err
	}
	for i, ip := range nodeIPs {
		name := "controlplane-0"
		if i > 0 {
			name = fmt.Sprintf("worker-%02d", i)
		}
		nic, err := network.NewNetworkInterface(ctx, name, &network.NetworkInterfaceArgs{
			ResourceGroupName: rg.Name, Location: rg.Location, EnableIPForwarding: pulumi.Bool(false),
			IpConfigurations: network.NetworkInterfaceIPConfigurationArray{&network.NetworkInterfaceIPConfigurationArgs{
				Name: pulumi.String("primary"), Primary: pulumi.Bool(true),
				PrivateIPAllocationMethod: pulumi.String("Static"), PrivateIPAddress: pulumi.String(ip),
				Subnet:                          &network.SubnetTypeArgs{Id: subnet.ID()},
				LoadBalancerBackendAddressPools: network.BackendAddressPoolArray{&network.BackendAddressPoolArgs{Id: poolID}},
			}},
		}, pulumi.DependsOn([]pulumi.Resource{lb}))
		if err != nil {
			return err
		}
		ctx.Export(name+"NIC", nic.ID())
	}
	ctx.Export("resourceGroup", rg.Name)
	ctx.Export("location", rg.Location)
	ctx.Export("subnetID", subnet.ID())
	ctx.Export("backendPoolID", poolID)
	ctx.Export("controlPlaneEndpoint", pulumi.String("https://"+c.ControlPlaneIP+":6443"))
	return nil
}
