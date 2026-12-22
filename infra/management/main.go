package main

import (
	"errors"
	"os"

	labconfig "github.com/Jasstkn/talos-az-lab/internal/config"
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
		identity := foundation.ManagementIdentityArgs{
			Location: c.Require("location"), ResourceGroup: c.Require("resourceGroup"),
			IdentityName: c.Require("identityName"),
		}
		if !c.GetBool("enableManagementRouter") {
			return foundation.Management(ctx, identity, nil)
		}
		lab, err := labconfig.Load("../../.local/lab.dev.json")
		if err != nil {
			return err
		}
		return foundation.Management(ctx, identity, &foundation.RouterArgs{
			Lab: lab, SubscriptionID: config.New(ctx, "azure-native").Require("subscriptionId"),
			SubnetID: c.Require("subnetID"), BackendPoolID: c.Require("backendPoolID"),
			VMSize:            c.Get("routerVMSize"),
			ProvisioningKey:   os.Getenv("AZURE_ROUTER_PROVISIONING_PUBLIC_KEY"),
			TailscaleClientID: os.Getenv("TAILSCALE_ROUTER_CLIENT_ID"),
			TailscaleAudience: os.Getenv("TAILSCALE_ROUTER_AUDIENCE"),
		})
	})
}
