package foundation

import (
	"fmt"
	"regexp"

	"github.com/pulumi/pulumi-azure-native-sdk/keyvault/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/resources/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/storage/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type BootstrapArgs struct {
	Location    string
	GroupName   string
	AccountName string
	VaultName   string
	TenantID    string
}

func (a BootstrapArgs) Validate() error {
	if a.Location == "" || a.GroupName == "" ||
		!regexp.MustCompile(`^[a-z0-9]{3,24}$`).MatchString(a.AccountName) ||
		!regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{1,22}[a-zA-Z0-9]$`).MatchString(a.VaultName) ||
		!regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`).MatchString(a.TenantID) {
		return fmt.Errorf("bootstrap requires location, groupName, valid globally unique accountName/vaultName and tenantID UUID")
	}
	return nil
}

func Bootstrap(ctx *pulumi.Context, a BootstrapArgs) error {
	if err := a.Validate(); err != nil {
		return err
	}
	rg, err := resources.NewResourceGroup(ctx, "state", &resources.ResourceGroupArgs{
		ResourceGroupName: pulumi.String(a.GroupName), Location: pulumi.String(a.Location),
	}, pulumi.Protect(true))
	if err != nil {
		return err
	}
	account, err := storage.NewStorageAccount(ctx, "state", &storage.StorageAccountArgs{
		AccountName: pulumi.String(a.AccountName), ResourceGroupName: rg.Name, Location: rg.Location,
		Kind: pulumi.String("StorageV2"), Sku: &storage.SkuArgs{Name: pulumi.String("Standard_LRS")},
		AllowBlobPublicAccess: pulumi.Bool(false), AllowSharedKeyAccess: pulumi.Bool(false),
		AllowCrossTenantReplication: pulumi.Bool(false), DefaultToOAuthAuthentication: pulumi.Bool(true),
		EnableHttpsTrafficOnly: pulumi.Bool(true), MinimumTlsVersion: pulumi.String("TLS1_2"),
	}, pulumi.Protect(true))
	if err != nil {
		return err
	}
	retention, err := storage.NewBlobServiceProperties(ctx, "state-recovery", &storage.BlobServicePropertiesArgs{
		AccountName: account.Name, ResourceGroupName: rg.Name, BlobServicesName: pulumi.String("default"),
		IsVersioningEnabled:            pulumi.Bool(true),
		DeleteRetentionPolicy:          &storage.DeleteRetentionPolicyArgs{Enabled: pulumi.Bool(true), Days: pulumi.Int(30)},
		ContainerDeleteRetentionPolicy: &storage.DeleteRetentionPolicyArgs{Enabled: pulumi.Bool(true), Days: pulumi.Int(30)},
	}, pulumi.Protect(true))
	if err != nil {
		return err
	}
	vault, err := keyvault.NewVault(ctx, "state", &keyvault.VaultArgs{
		VaultName: pulumi.String(a.VaultName), ResourceGroupName: rg.Name, Location: rg.Location,
		Properties: &keyvault.VaultPropertiesArgs{
			TenantId: pulumi.String(a.TenantID), Sku: &keyvault.SkuArgs{Family: pulumi.String("A"), Name: keyvault.SkuName("standard")},
			EnableRbacAuthorization: pulumi.Bool(true), AccessPolicies: keyvault.AccessPolicyEntryArray{},
			EnableSoftDelete: pulumi.Bool(true), EnablePurgeProtection: pulumi.Bool(true),
			SoftDeleteRetentionInDays: pulumi.Int(90),
			EnabledForDeployment:      pulumi.Bool(false), EnabledForDiskEncryption: pulumi.Bool(false),
			EnabledForTemplateDeployment: pulumi.Bool(false),
		},
	}, pulumi.Protect(true))
	if err != nil {
		return err
	}
	for _, project := range []string{"bootstrap", "infrastructure", "management", "talos", "platform", "applications"} {
		_, err := storage.NewBlobContainer(ctx, project, &storage.BlobContainerArgs{
			AccountName: account.Name, ResourceGroupName: rg.Name,
			ContainerName: pulumi.String(project), PublicAccess: storage.PublicAccess("None"),
		}, pulumi.Protect(true), pulumi.DependsOn([]pulumi.Resource{retention}))
		if err != nil {
			return err
		}
		_, err = keyvault.NewKey(ctx, project, &keyvault.KeyArgs{
			ResourceGroupName: rg.Name, VaultName: vault.Name, KeyName: pulumi.String(project),
			Properties: &keyvault.KeyPropertiesArgs{
				Kty: pulumi.String("RSA"), KeySize: pulumi.Int(3072),
				KeyOps: pulumi.StringArray{pulumi.String("encrypt"), pulumi.String("decrypt")},
			},
		}, pulumi.Protect(true))
		if err != nil {
			return err
		}
	}
	ctx.Export("storageAccount", account.Name)
	ctx.Export("vaultName", vault.Name)
	ctx.Export("resourceGroup", rg.Name)
	return nil
}
