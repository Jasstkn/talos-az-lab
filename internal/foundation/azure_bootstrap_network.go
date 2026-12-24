package foundation

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/google/uuid"
	"github.com/pulumi/pulumi-azure-native-sdk/authorization/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/managedidentity/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/network/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/resources/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/storage/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

const (
	bootstrapFileRole = "69566ab7-960f-475b-8e7c-b3118f30c6bd"
	bootstrapBlobRole = "ba92f5b4-2d11-453d-a403-e96b0029c9fe"
)

func bootstrapRole(ctx *pulumi.Context, name, subscriptionID, role string, scope, principal pulumi.StringOutput) error {
	roleName := pulumi.All(scope, principal).ApplyT(func(values []any) (string, error) {
		scope, principal := values[0].(string), values[1].(string)
		if scope == "" || principal == "" {
			return "", errors.New("bootstrap role requires a scope and identity")
		}
		return uuid.NewSHA1(uuid.NameSpaceURL, []byte(strings.ToLower(scope+"/"+principal+"/"+role))).String(), nil
	}).(pulumi.StringOutput)
	_, err := authorization.NewRoleAssignment(ctx, name, &authorization.RoleAssignmentArgs{
		Scope: scope, PrincipalId: principal, PrincipalType: pulumi.StringPtr("ServicePrincipal"),
		RoleAssignmentName: roleName.ToStringPtrOutput(),
		RoleDefinitionId:   pulumi.String("/subscriptions/" + subscriptionID + "/providers/Microsoft.Authorization/roleDefinitions/" + role),
	}, pulumi.Protect(true))
	return err
}

func BootstrapStorageName(kind, subscriptionID, resourceGroup string) string {
	sum := sha256.Sum256([]byte("talos-bootstrap/" + kind + "/" +
		strings.ToLower(subscriptionID) + "/" + strings.ToLower(resourceGroup)))
	return "talosb" + kind + hex.EncodeToString(sum[:6])
}

func createBootstrapInfrastructure(ctx *pulumi.Context, c config.Lab, subscriptionID string,
	rg *resources.ResourceGroup, vnet *network.VirtualNetwork, bootstrapEgress bool,
) (*network.Subnet, error) {
	var natGateway network.SubResourcePtrInput
	if bootstrapEgress {
		publicIP, err := network.NewPublicIPAddress(ctx, "bootstrap-egress", &network.PublicIPAddressArgs{
			ResourceGroupName: rg.Name, Location: rg.Location,
			Sku:                      &network.PublicIPAddressSkuArgs{Name: pulumi.String("Standard")},
			PublicIPAllocationMethod: pulumi.String("Static"), PublicIPAddressVersion: pulumi.String("IPv4"),
		})
		if err != nil {
			return nil, err
		}
		nat, err := network.NewNatGateway(ctx, "bootstrap-egress", &network.NatGatewayArgs{
			ResourceGroupName: rg.Name, Location: rg.Location, Sku: &network.NatGatewaySkuArgs{Name: pulumi.String("Standard")},
			PublicIpAddresses: network.SubResourceArray{&network.SubResourceArgs{Id: publicIP.ID()}},
		})
		if err != nil {
			return nil, err
		}
		natGateway = &network.SubResourceArgs{Id: nat.ID()}
	}
	nsg, err := network.NewNetworkSecurityGroup(ctx, "bootstrap", &network.NetworkSecurityGroupArgs{
		ResourceGroupName: rg.Name, Location: rg.Location,
		SecurityRules: network.SecurityRuleTypeArray{
			&network.SecurityRuleTypeArgs{
				Name: pulumi.String("deny-inbound"), Priority: pulumi.Int(100),
				Direction: pulumi.String("Inbound"), Access: pulumi.String("Deny"), Protocol: pulumi.String("*"),
				SourceAddressPrefix: pulumi.String("*"), DestinationAddressPrefix: pulumi.String("*"),
				SourcePortRange: pulumi.String("*"), DestinationPortRange: pulumi.String("*"),
			},
			&network.SecurityRuleTypeArgs{
				Name: pulumi.String("allow-storage"), Priority: pulumi.Int(100),
				Direction: pulumi.String("Outbound"), Access: pulumi.String("Allow"), Protocol: pulumi.String("Tcp"),
				SourceAddressPrefix: pulumi.String("*"), DestinationAddressPrefix: pulumi.String("Storage"),
				SourcePortRange: pulumi.String("*"), DestinationPortRanges: pulumi.StringArray{pulumi.String("443"), pulumi.String("445")},
			},
			&network.SecurityRuleTypeArgs{
				Name: pulumi.String("allow-azure-management"), Priority: pulumi.Int(105),
				Direction: pulumi.String("Outbound"), Access: pulumi.String("Allow"), Protocol: pulumi.String("Tcp"),
				SourceAddressPrefix: pulumi.String("*"), DestinationAddressPrefix: pulumi.String("AzureResourceManager"),
				SourcePortRange: pulumi.String("*"), DestinationPortRange: pulumi.String("443"),
			},
			&network.SecurityRuleTypeArgs{
				Name: pulumi.String("deny-internet"), Priority: pulumi.Int(110),
				Direction: pulumi.String("Outbound"), Access: pulumi.String("Deny"), Protocol: pulumi.String("*"),
				SourceAddressPrefix: pulumi.String("*"), DestinationAddressPrefix: pulumi.String("Internet"),
				SourcePortRange: pulumi.String("*"), DestinationPortRange: pulumi.String("*"),
			},
		},
	})
	if err != nil {
		return nil, err
	}
	subnet, err := network.NewSubnet(ctx, "bootstrap", &network.SubnetArgs{
		ResourceGroupName: rg.Name, VirtualNetworkName: vnet.Name,
		SubnetName: pulumi.String("bootstrap"), AddressPrefix: pulumi.String(c.BootstrapSubnetCIDR),
		DefaultOutboundAccess: pulumi.Bool(false), NatGateway: natGateway,
		NetworkSecurityGroup: &network.NetworkSecurityGroupTypeArgs{Id: nsg.ID()},
		Delegations: network.DelegationArray{&network.DelegationArgs{
			Name: pulumi.String("container-instances"), ServiceName: pulumi.String("Microsoft.ContainerInstance/containerGroups"),
		}},
		ServiceEndpoints: network.ServiceEndpointPropertiesFormatArray{&network.ServiceEndpointPropertiesFormatArgs{
			Service: pulumi.String("Microsoft.Storage"),
		}},
	})
	if err != nil {
		return nil, err
	}
	identity, err := managedidentity.NewUserAssignedIdentity(ctx, "bootstrap-script", &managedidentity.UserAssignedIdentityArgs{
		ResourceGroupName: rg.Name, Location: rg.Location, ResourceName: pulumi.String(c.Name + "-bootstrap"),
	}, pulumi.Protect(true), pulumi.AdditionalSecretOutputs([]string{"systemData"}))
	if err != nil {
		return nil, err
	}
	createAccount := func(kind string, sharedKey bool) (*storage.StorageAccount, error) {
		bypass := "None"
		if sharedKey {
			bypass = "AzureServices"
		}
		return storage.NewStorageAccount(ctx, "bootstrap-"+kind, &storage.StorageAccountArgs{
			AccountName:       pulumi.String(BootstrapStorageName(kind, subscriptionID, c.Name)),
			ResourceGroupName: rg.Name, Location: rg.Location,
			Kind: storage.KindStorageV2, Sku: &storage.SkuArgs{Name: storage.SkuName_Standard_LRS},
			AllowBlobPublicAccess: pulumi.Bool(false), AllowSharedKeyAccess: pulumi.Bool(sharedKey),
			AllowCrossTenantReplication: pulumi.Bool(false), EnableHttpsTrafficOnly: pulumi.Bool(true),
			DefaultToOAuthAuthentication: pulumi.Bool(true), MinimumTlsVersion: pulumi.String("TLS1_2"),
			NetworkRuleSet: &storage.NetworkRuleSetArgs{
				DefaultAction: storage.DefaultActionDeny, Bypass: pulumi.String(bypass),
				VirtualNetworkRules: storage.VirtualNetworkRuleArray{&storage.VirtualNetworkRuleArgs{
					VirtualNetworkResourceId: subnet.ID(),
				}},
			},
		}, pulumi.Protect(true))
	}
	scriptAccount, err := createAccount("s", true)
	if err != nil {
		return nil, err
	}
	markerAccount, err := createAccount("m", false)
	if err != nil {
		return nil, err
	}
	recovery, err := storage.NewBlobServiceProperties(ctx, "bootstrap-markers", &storage.BlobServicePropertiesArgs{
		AccountName: markerAccount.Name, ResourceGroupName: rg.Name, BlobServicesName: pulumi.String("default"),
		IsVersioningEnabled:            pulumi.Bool(true),
		DeleteRetentionPolicy:          &storage.DeleteRetentionPolicyArgs{Enabled: pulumi.Bool(true), Days: pulumi.Int(30)},
		ContainerDeleteRetentionPolicy: &storage.DeleteRetentionPolicyArgs{Enabled: pulumi.Bool(true), Days: pulumi.Int(30)},
	}, pulumi.Protect(true))
	if err != nil {
		return nil, err
	}
	markerContainer, err := storage.NewBlobContainer(ctx, "bootstrap-markers", &storage.BlobContainerArgs{
		AccountName: markerAccount.Name, ResourceGroupName: rg.Name,
		ContainerName: pulumi.String("bootstrap-markers"), PublicAccess: storage.PublicAccessNone,
	}, pulumi.Protect(true), pulumi.DependsOn([]pulumi.Resource{recovery}))
	if err != nil {
		return nil, err
	}
	if err := bootstrapRole(ctx, "bootstrap-script-file-access", subscriptionID, bootstrapFileRole,
		scriptAccount.ID().ToStringOutput(), identity.PrincipalId); err != nil {
		return nil, err
	}
	if err := bootstrapRole(ctx, "bootstrap-marker-access", subscriptionID, bootstrapBlobRole,
		markerContainer.ID().ToStringOutput(), identity.PrincipalId); err != nil {
		return nil, err
	}
	ctx.Export("bootstrapSubnetID", subnet.ID())
	ctx.Export("bootstrapIdentityID", identity.ID())
	ctx.Export("bootstrapIdentityPrincipalID", identity.PrincipalId)
	ctx.Export("bootstrapScriptStorageAccount", scriptAccount.Name)
	ctx.Export("bootstrapMarkerStorageAccount", markerAccount.Name)
	return subnet, nil
}
