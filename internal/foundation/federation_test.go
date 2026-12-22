package foundation

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func TestGitHubIdentityUsesExactEnvironmentSubject(t *testing.T) {
	a := BootstrapArgs{
		Location: "swedencentral", GroupName: "state", AccountName: "exampleaccount",
		VaultName: "example-vault", TenantID: "00000000-0000-0000-0000-000000000000",
		SubscriptionID: "11111111-1111-1111-1111-111111111111", BudgetStartDate: "2026-12-01",
		BudgetEUR: 130, BudgetEmail: pulumi.String("budget@example.invalid"),
		GitHubIdentityName: "example-github", GitHubRepository: "owner/repo", GitHubEnvironment: "bootstrap",
		GitHubOwnerID: "123", GitHubRepositoryID: "456",
	}
	m := &mocks{}
	if err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Bootstrap(ctx, a) }, pulumi.WithMocks("lab", "test", m)); err != nil {
		t.Fatal(err)
	}
	identities := m.byType("azure-native:managedidentity:UserAssignedIdentity")
	credentials := m.byType("azure-native:managedidentity:FederatedIdentityCredential")
	if len(identities) != 1 || len(credentials) != 1 {
		t.Fatal("expected one deployment identity and federated credential")
	}
	c := credentials[0]
	if c.Inputs["issuer"].StringValue() != "https://token.actions.githubusercontent.com" ||
		c.Inputs["subject"].StringValue() != "repo:owner@123/repo@456:environment:bootstrap" ||
		len(c.Inputs["audiences"].ArrayValue()) != 1 ||
		c.Inputs["audiences"].ArrayValue()[0].StringValue() != "api://AzureADTokenExchange" ||
		c.RegisterRPC == nil || !c.RegisterRPC.GetProtect() {
		t.Error("GitHub federation must be protected and scoped to the exact environment and audience")
	}
}
