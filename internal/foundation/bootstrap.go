package foundation

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/pulumi/pulumi-azure-native-sdk/consumption/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/keyvault/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/managedidentity/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/resources/v3"
	"github.com/pulumi/pulumi-azure-native-sdk/storage/v3"
	azure "github.com/pulumi/pulumi-azure-native-sdk/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type BootstrapArgs struct {
	Location           string
	GroupName          string
	AccountName        string
	VaultName          string
	TenantID           string
	SubscriptionID     string
	BudgetStartDate    string
	BudgetEUR          float64
	BudgetEmail        pulumi.StringInput
	GitHubIdentityName string
	GitHubRepository   string
	GitHubOwnerID      string
	GitHubRepositoryID string
	GitHubEnvironment  string
}

func (a BootstrapArgs) Validate() error {
	if a.Location == "" || a.GroupName == "" ||
		!regexp.MustCompile(`^[a-z0-9]{3,24}$`).MatchString(a.AccountName) ||
		!regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{1,22}[a-zA-Z0-9]$`).MatchString(a.VaultName) ||
		!regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`).MatchString(a.TenantID) ||
		!regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`).MatchString(a.SubscriptionID) ||
		a.BudgetEUR <= 0 || math.IsNaN(a.BudgetEUR) || math.IsInf(a.BudgetEUR, 0) || a.BudgetEmail == nil {
		return fmt.Errorf("bootstrap requires valid names, tenant and subscription UUIDs, positive budget and alert email")
	}
	start, err := time.Parse("2006-01-02", a.BudgetStartDate)
	if err != nil || start.Day() != 1 {
		return fmt.Errorf("budget start date must be the first day of a month in YYYY-MM-DD format")
	}
	if a.GitHubIdentityName != "" || a.GitHubRepository != "" || a.GitHubOwnerID != "" ||
		a.GitHubRepositoryID != "" || a.GitHubEnvironment != "" {
		if !identityNamePattern.MatchString(a.GitHubIdentityName) ||
			!regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`).MatchString(a.GitHubRepository) ||
			!regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(a.GitHubOwnerID) ||
			!regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(a.GitHubRepositoryID) ||
			!regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,128}$`).MatchString(a.GitHubEnvironment) {
			return fmt.Errorf("GitHub federation requires a valid identity name, owner/repository, immutable IDs and environment")
		}
	}
	return nil
}

func Bootstrap(ctx *pulumi.Context, a BootstrapArgs) error {
	if err := a.Validate(); err != nil {
		return err
	}
	provider, err := azure.NewProvider(ctx, "bootstrap", &azure.ProviderArgs{
		SubscriptionId: pulumi.String(a.SubscriptionID),
		TenantId:       pulumi.String(a.TenantID),
	}, pulumi.Protect(true))
	if err != nil {
		return err
	}
	notifications := consumption.NotificationMap{}
	for _, threshold := range []int{70, 90, 100} {
		notifications[fmt.Sprintf("actual-%d", threshold)] = &consumption.NotificationArgs{
			Enabled: pulumi.Bool(true), Operator: pulumi.String("GreaterThanOrEqualTo"),
			Threshold: pulumi.Float64(float64(threshold)), ThresholdType: pulumi.String("Actual"),
			ContactEmails: pulumi.StringArray{a.BudgetEmail},
		}
	}
	budget, err := consumption.NewBudget(ctx, "monthly-budget", &consumption.BudgetArgs{
		Scope: pulumi.String("/subscriptions/" + a.SubscriptionID), BudgetName: pulumi.String("talos-az-lab-monthly"),
		Amount: pulumi.Float64(a.BudgetEUR), Category: pulumi.String("Cost"), TimeGrain: pulumi.String("Monthly"),
		TimePeriod:    &consumption.BudgetTimePeriodArgs{StartDate: pulumi.String(a.BudgetStartDate)},
		Notifications: notifications,
	}, pulumi.Protect(true), pulumi.Provider(provider))
	if err != nil {
		return err
	}
	rg, err := resources.NewResourceGroup(ctx, "state", &resources.ResourceGroupArgs{
		ResourceGroupName: pulumi.String(a.GroupName), Location: pulumi.String(a.Location),
	}, pulumi.Protect(true), pulumi.Provider(provider), pulumi.DependsOn([]pulumi.Resource{budget}))
	if err != nil {
		return err
	}
	account, err := storage.NewStorageAccount(ctx, "state", &storage.StorageAccountArgs{
		AccountName: pulumi.String(a.AccountName), ResourceGroupName: rg.Name, Location: rg.Location,
		Kind: pulumi.String("StorageV2"), Sku: &storage.SkuArgs{Name: pulumi.String("Standard_LRS")},
		AllowBlobPublicAccess: pulumi.Bool(false), AllowSharedKeyAccess: pulumi.Bool(false),
		AllowCrossTenantReplication: pulumi.Bool(false), DefaultToOAuthAuthentication: pulumi.Bool(true),
		EnableHttpsTrafficOnly: pulumi.Bool(true), MinimumTlsVersion: pulumi.String("TLS1_2"),
	}, pulumi.Protect(true), pulumi.Provider(provider))
	if err != nil {
		return err
	}
	retention, err := storage.NewBlobServiceProperties(ctx, "state-recovery", &storage.BlobServicePropertiesArgs{
		AccountName: account.Name, ResourceGroupName: rg.Name, BlobServicesName: pulumi.String("default"),
		IsVersioningEnabled:            pulumi.Bool(true),
		DeleteRetentionPolicy:          &storage.DeleteRetentionPolicyArgs{Enabled: pulumi.Bool(true), Days: pulumi.Int(30)},
		ContainerDeleteRetentionPolicy: &storage.DeleteRetentionPolicyArgs{Enabled: pulumi.Bool(true), Days: pulumi.Int(30)},
	}, pulumi.Protect(true), pulumi.Provider(provider))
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
	}, pulumi.Protect(true), pulumi.Provider(provider), pulumi.AdditionalSecretOutputs([]string{"systemData"}))
	if err != nil {
		return err
	}
	for _, project := range []string{"bootstrap", "infrastructure", "management", "talos", "platform", "applications"} {
		_, err := storage.NewBlobContainer(ctx, project, &storage.BlobContainerArgs{
			AccountName: account.Name, ResourceGroupName: rg.Name,
			ContainerName: pulumi.String(project), PublicAccess: storage.PublicAccess("None"),
		}, pulumi.Protect(true), pulumi.Provider(provider), pulumi.DependsOn([]pulumi.Resource{retention}))
		if err != nil {
			return err
		}
		_, err = keyvault.NewKey(ctx, project, &keyvault.KeyArgs{
			ResourceGroupName: rg.Name, VaultName: vault.Name, KeyName: pulumi.String(project),
			Properties: &keyvault.KeyPropertiesArgs{
				Kty: pulumi.String("RSA"), KeySize: pulumi.Int(3072),
				KeyOps: pulumi.StringArray{pulumi.String("encrypt"), pulumi.String("decrypt")},
			},
		}, pulumi.Protect(true), pulumi.Provider(provider))
		if err != nil {
			return err
		}
	}
	if a.GitHubIdentityName != "" {
		owner, repository, _ := strings.Cut(a.GitHubRepository, "/")
		subject := fmt.Sprintf("repo:%s@%s/%s@%s:environment:%s",
			owner, a.GitHubOwnerID, repository, a.GitHubRepositoryID, a.GitHubEnvironment)
		identity, err := managedidentity.NewUserAssignedIdentity(ctx, "github-deploy", &managedidentity.UserAssignedIdentityArgs{
			Location: rg.Location, ResourceGroupName: rg.Name, ResourceName: pulumi.String(a.GitHubIdentityName),
		}, pulumi.Protect(true), pulumi.Provider(provider), pulumi.AdditionalSecretOutputs([]string{"systemData"}))
		if err != nil {
			return err
		}
		_, err = managedidentity.NewFederatedIdentityCredential(ctx, "github-bootstrap", &managedidentity.FederatedIdentityCredentialArgs{
			ResourceGroupName: rg.Name, ResourceName: identity.Name,
			FederatedIdentityCredentialResourceName: pulumi.String("github-bootstrap"),
			Issuer:                                  pulumi.String("https://token.actions.githubusercontent.com"),
			Subject:                                 pulumi.String(subject),
			Audiences:                               pulumi.StringArray{pulumi.String("api://AzureADTokenExchange")},
		}, pulumi.Protect(true), pulumi.Provider(provider), pulumi.AdditionalSecretOutputs([]string{"systemData"}))
		if err != nil {
			return err
		}
		ctx.Export("githubIdentityID", identity.ID())
		ctx.Export("githubClientID", identity.ClientId)
		ctx.Export("githubPrincipalID", identity.PrincipalId)
	}
	ctx.Export("storageAccount", account.Name)
	ctx.Export("vaultName", vault.Name)
	ctx.Export("resourceGroup", rg.Name)
	return nil
}
