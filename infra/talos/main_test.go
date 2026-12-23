package main

import (
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type mocks struct {
	resources int
}

func (m *mocks) NewResource(args pulumi.MockResourceArgs) (string, resource.PropertyMap, error) {
	m.resources++
	return args.Name, args.Inputs, nil
}

func (*mocks) Call(pulumi.MockCallArgs) (resource.PropertyMap, error) {
	return resource.PropertyMap{}, nil
}

func TestSecretDeletionRequiresNodesAndBootstrapDisabled(t *testing.T) {
	for _, tt := range []struct {
		name, key, value string
		wantError        bool
	}{
		{name: "disabled"},
		{name: "nodes enabled", key: "lab:enableTalosNodes", value: "true", wantError: true},
		{name: "bootstrap enabled", key: "lab:bootstrapCluster", value: "true", wantError: true},
		{name: "Azure bootstrap mode", key: "lab:bootstrapMode", value: "azure", wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := &mocks{}
			err := pulumi.RunErr(run, pulumi.WithMocks("talos", "test", m), func(info *pulumi.RunInfo) {
				info.Config = map[string]string{
					"lab:approvedToProvision":  "true",
					"lab:configFile":           "../../config/lab.example.json",
					"lab:deleteClusterSecrets": "true",
				}
				if tt.key != "" {
					info.Config[tt.key] = tt.value
				}
			})
			if (err != nil) != tt.wantError || m.resources != 0 {
				t.Fatalf("unexpected secret-deletion result: resources=%d err=%v", m.resources, err)
			}
		})
	}
}
