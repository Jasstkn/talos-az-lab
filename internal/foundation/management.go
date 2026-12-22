package foundation

import (
	"errors"
	"regexp"

	"github.com/pulumi/pulumi-azure-native-sdk/managedidentity/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type ManagementIdentityArgs struct {
	Location      string
	ResourceGroup string
	IdentityName  string
}

var identityNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{2,127}$`)

func (a ManagementIdentityArgs) Validate() error {
	if a.Location == "" || a.ResourceGroup == "" ||
		!identityNamePattern.MatchString(a.IdentityName) {
		return errors.New("management identity requires a location, resource group and valid identity name")
	}
	return nil
}

func ManagementIdentity(ctx *pulumi.Context, a ManagementIdentityArgs) error {
	return Management(ctx, a, nil)
}

func Management(ctx *pulumi.Context, a ManagementIdentityArgs, router *RouterArgs) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if router != nil {
		if err := router.Validate(a); err != nil {
			return err
		}
	}
	identity, err := managedidentity.NewUserAssignedIdentity(ctx, "router", &managedidentity.UserAssignedIdentityArgs{
		Location: pulumi.String(a.Location), ResourceGroupName: pulumi.String(a.ResourceGroup),
		ResourceName: pulumi.String(a.IdentityName),
	}, pulumi.Protect(true), pulumi.AdditionalSecretOutputs([]string{"systemData"}))
	if err != nil {
		return err
	}
	ctx.Export("identityID", identity.ID())
	ctx.Export("clientID", identity.ClientId)
	ctx.Export("principalID", identity.PrincipalId)
	if router != nil {
		return createRouter(ctx, a, *router, identity)
	}
	return nil
}
