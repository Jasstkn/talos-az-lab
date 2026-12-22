package foundation

import (
	"math"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func TestBootstrapRejectsInvalidBudgetInputs(t *testing.T) {
	base := BootstrapArgs{
		Location: "swedencentral", GroupName: "state", AccountName: "exampleaccount",
		VaultName: "example-vault", TenantID: "00000000-0000-0000-0000-000000000000",
		SubscriptionID: "11111111-1111-1111-1111-111111111111", BudgetStartDate: "2026-12-01",
		BudgetEUR: 130, BudgetEmail: pulumi.String("budget@example.invalid"),
	}
	for name, mutate := range map[string]func(*BootstrapArgs){
		"missing subscription": func(a *BootstrapArgs) { a.SubscriptionID = "" },
		"zero budget":          func(a *BootstrapArgs) { a.BudgetEUR = 0 },
		"non-finite budget":    func(a *BootstrapArgs) { a.BudgetEUR = math.NaN() },
		"missing email":        func(a *BootstrapArgs) { a.BudgetEmail = nil },
		"invalid start":        func(a *BootstrapArgs) { a.BudgetStartDate = "2026-12-15" },
		"partial federation":   func(a *BootstrapArgs) { a.GitHubIdentityName = "github" },
		"invalid subject": func(a *BootstrapArgs) {
			a.GitHubIdentityName, a.GitHubRepository, a.GitHubEnvironment = "github", "owner/repo:evil", "bootstrap"
			a.GitHubOwnerID, a.GitHubRepositoryID = "123", "456"
		},
		"missing immutable ID": func(a *BootstrapArgs) {
			a.GitHubIdentityName, a.GitHubRepository, a.GitHubEnvironment = "github", "owner/repo", "bootstrap"
			a.GitHubOwnerID = "123"
		},
		"invalid immutable ID": func(a *BootstrapArgs) {
			a.GitHubIdentityName, a.GitHubRepository, a.GitHubEnvironment = "github", "owner/repo", "bootstrap"
			a.GitHubOwnerID, a.GitHubRepositoryID = "123", "456:other"
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := base
			mutate(&a)
			if err := a.Validate(); err == nil {
				t.Fatal("expected invalid bootstrap configuration to be rejected")
			}
		})
	}
}
