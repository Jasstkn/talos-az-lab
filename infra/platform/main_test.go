package main

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type mocks struct{}

func (mocks) NewResource(args pulumi.MockResourceArgs) (string, resource.PropertyMap, error) {
	return args.Name, args.Inputs, nil
}

func (mocks) Call(pulumi.MockCallArgs) (resource.PropertyMap, error) {
	return resource.PropertyMap{}, nil
}

func TestPlatformRequiresApproval(t *testing.T) {
	if err := pulumi.RunErr(run, pulumi.WithMocks("platform", "test", mocks{})); err == nil {
		t.Fatal("platform provisioning must require explicit approval")
	}
}

func TestPlatformRejectsPlaintextKubeconfig(t *testing.T) {
	err := pulumi.RunErr(run, pulumi.WithMocks("platform", "test", mocks{}), func(info *pulumi.RunInfo) {
		info.Config = map[string]string{
			"lab:approvedToProvision": "true",
			"lab:kubeconfig":          "not-a-secret",
		}
	})
	if err == nil {
		t.Fatal("platform provisioning must reject an unencrypted kubeconfig")
	}
}

func TestPlatformAcceptsApprovedSecretKubeconfig(t *testing.T) {
	err := pulumi.RunErr(run, pulumi.WithMocks("platform", "test", mocks{}), func(info *pulumi.RunInfo) {
		info.Config = map[string]string{
			"lab:approvedToProvision": "true",
			"lab:kubeconfig":          "test-secret",
		}
		info.ConfigSecretKeys = []string{"lab:kubeconfig"}
	})
	if err != nil {
		t.Fatal(err)
	}
}
