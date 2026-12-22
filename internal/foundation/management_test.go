package foundation

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func TestManagementIdentity(t *testing.T) {
	args := ManagementIdentityArgs{
		Location: "swedencentral", ResourceGroup: "lab", IdentityName: "lab-router",
	}
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error { return ManagementIdentity(ctx, args) },
		pulumi.WithMocks("management", "test", m))
	if err != nil {
		t.Fatal(err)
	}
	identities := m.byType("azure-native:managedidentity:UserAssignedIdentity")
	if len(identities) != 1 {
		t.Fatal("expected one router identity")
	}
	id := identities[0]
	if id.Inputs["resourceGroupName"].StringValue() != args.ResourceGroup ||
		id.Inputs["resourceName"].StringValue() != args.IdentityName ||
		id.RegisterRPC == nil || !id.RegisterRPC.GetProtect() {
		t.Error("router identity must use the configured scope and be protected")
	}
}

func TestManagementIdentityRejectsInvalidInputs(t *testing.T) {
	for _, args := range []ManagementIdentityArgs{
		{ResourceGroup: "lab", IdentityName: "router"},
		{Location: "swedencentral", IdentityName: "router"},
		{Location: "swedencentral", ResourceGroup: "lab", IdentityName: "bad/name"},
	} {
		if err := args.Validate(); err == nil {
			t.Errorf("expected invalid identity arguments to fail: %+v", args)
		}
	}
}
