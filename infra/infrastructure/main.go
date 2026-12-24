package main

import (
	"fmt"

	labconfig "github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/Jasstkn/talos-az-lab/internal/foundation"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		c := config.New(ctx, "lab")
		if !c.GetBool("approvedToProvision") {
			return fmt.Errorf("provisioning blocked: review architecture and costs, then explicitly set lab:approvedToProvision")
		}
		lab, err := labconfig.Load(c.Require("configFile"))
		if err != nil {
			return err
		}
		azure := config.New(ctx, "azure-native")
		imageStorageEnabled := c.GetBool("enableTalosImageStorage")
		subscriptionID := azure.Get("subscriptionId")
		if (imageStorageEnabled || lab.BootstrapSubnetCIDR != "") && subscriptionID == "" {
			return fmt.Errorf("Talos image storage and Azure bootstrap require azure-native:subscriptionId")
		}
		return foundation.NetworkWithBootstrapEgress(ctx, lab, subscriptionID, imageStorageEnabled, c.GetBool("enableBootstrapEgress"))
	})
}
