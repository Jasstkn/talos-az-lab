package main

import (
	"errors"

	"github.com/Jasstkn/talos-az-lab/internal/foundation"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		c := config.New(ctx, "lab")
		if !c.GetBool("approvedToProvision") {
			return errors.New("provisioning blocked: review architecture and costs, then explicitly set lab:approvedToProvision")
		}
		return foundation.ManagementIdentity(ctx, foundation.ManagementIdentityArgs{
			Location: c.Require("location"), ResourceGroup: c.Require("resourceGroup"),
			IdentityName: c.Require("identityName"),
		})
	})
}
