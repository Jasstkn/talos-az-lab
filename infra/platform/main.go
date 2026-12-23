package main

import (
	"errors"

	"github.com/Jasstkn/talos-az-lab/internal/platform"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(run)
}

func run(ctx *pulumi.Context) error {
	c := config.New(ctx, "lab")
	if !c.GetBool("approvedToProvision") {
		return errors.New("platform provisioning blocked: review the cluster and explicitly set lab:approvedToProvision")
	}
	if !ctx.IsConfigSecret("lab:kubeconfig") {
		return errors.New("platform kubeconfig must be stored as a Pulumi secret")
	}
	return platform.Cilium(ctx, c.RequireSecret("kubeconfig"))
}
