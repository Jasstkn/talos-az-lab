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
	pulumi.Run(run)
}

func run(ctx *pulumi.Context) error {
	c := config.New(ctx, "lab")
	if !c.GetBool("approvedToProvision") {
		return errors.New("provisioning blocked: review architecture and costs, then explicitly set lab:approvedToProvision")
	}
	lab, err := labconfig.Load(c.Require("configFile"))
	if err != nil {
		return err
	}
	enabled := c.GetBool("enableTalosNodes")
	if c.GetBool("deleteClusterSecrets") {
		if enabled || c.GetBool("bootstrapCluster") || c.Get("bootstrapMode") == "azure" {
			return errors.New("cluster secret deletion requires nodes and bootstrap to be disabled")
		}
		return nil
	}
	if enabled && (c.Get("talosVersion") == "" || c.Get("kubernetesVersion") == "" || c.Get("talosImageURL") == "") {
		return errors.New("Talos image URL and pinned Talos and Kubernetes versions are required")
	}
	azure := config.New(ctx, "azure-native")
	subscriptionID := azure.Get("subscriptionId")
	if enabled && subscriptionID == "" {
		return errors.New("Talos provisioning requires azure-native:subscriptionId")
	}
	var nicIDs []string
	if enabled {
		nicIDs = append(nicIDs,
			c.Require("controlplaneNIC"),
			c.Require("worker1NIC"),
			c.Require("worker2NIC"))
	}
	return foundation.Talos(ctx, foundation.TalosArgs{
		Lab: lab, ResourceGroup: c.Require("resourceGroup"), SubscriptionID: subscriptionID,
		ImageURL: c.Get("talosImageURL"),
		Version:  c.Get("talosVersion"), KubernetesVersion: c.Get("kubernetesVersion"),
		ProvisioningKey: os.Getenv("AZURE_TALOS_PROVISIONING_PUBLIC_KEY"),
		NICIDs:          nicIDs, Enabled: enabled, Bootstrap: c.GetBool("bootstrapCluster"),
		BootstrapMode: c.Get("bootstrapMode"),
		AzureBootstrap: foundation.AzureBootstrapArgs{
			SubnetID: c.Get("bootstrapSubnetID"), IdentityID: c.Get("bootstrapIdentityID"),
			ScriptStorageAccount: c.Get("bootstrapScriptStorageAccount"),
			MarkerStorageAccount: c.Get("bootstrapMarkerStorageAccount"), Container: c.Get("bootstrapMarkerContainer"),
		},
	})
}
