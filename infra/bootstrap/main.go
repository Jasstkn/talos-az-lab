package main

import (
	"fmt"

	"github.com/Jasstkn/talos-az-lab/internal/foundation"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		c := config.New(ctx, "lab")
		if !c.GetBool("approvedToProvision") {
			return fmt.Errorf("provisioning blocked: review docs/architecture.md and expected costs, then explicitly set lab:approvedToProvision")
		}
		return foundation.Bootstrap(ctx, foundation.BootstrapArgs{
			Location: c.Require("location"), GroupName: c.Require("groupName"),
			AccountName: c.Require("accountName"), VaultName: c.Require("vaultName"), TenantID: c.Require("tenantID"),
			SubscriptionID: c.Require("subscriptionID"), BudgetStartDate: c.Require("budgetStartDate"),
			BudgetEUR: c.RequireFloat64("budgetEUR"), BudgetEmail: c.RequireSecret("budgetEmail"),
			GitHubIdentityName: c.Get("githubIdentityName"), GitHubRepository: c.Get("githubRepository"),
			GitHubOwnerID: c.Get("githubOwnerID"), GitHubRepositoryID: c.Get("githubRepositoryID"),
			GitHubEnvironment: c.Get("githubEnvironment"),
		})
	})
}
