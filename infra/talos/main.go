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
		lab, err := labconfig.Load(c.Require("configFile"))
		if err != nil {
			return err
		}
		enabled := c.GetBool("enableTalosNodes")
		if enabled && (c.Get("talosImageURL") == "" || c.Get("talosVersion") == "") {
			return errors.New("Talos image URL and version are required")
		}
		var nicIDs []string
		if enabled {
			nicIDs = append(nicIDs,
				c.Require("controlplaneNIC"),
				c.Require("worker1NIC"),
				c.Require("worker2NIC"))
		}
		return foundation.Talos(ctx, foundation.TalosArgs{
			Lab: lab, ResourceGroup: c.Require("resourceGroup"), ImageURL: c.Get("talosImageURL"),
			Version:         c.Get("talosVersion"),
			ProvisioningKey: os.Getenv("AZURE_TALOS_PROVISIONING_PUBLIC_KEY"),
			NICIDs:          nicIDs, Enabled: enabled,
		})
	})
}
