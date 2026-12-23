package platform

import (
	"slices"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type mocks struct {
	mu        sync.Mutex
	resources []pulumi.MockResourceArgs
}

func (m *mocks) NewResource(args pulumi.MockResourceArgs) (string, resource.PropertyMap, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resources = append(m.resources, args)
	return args.Name + "-id", args.Inputs, nil
}

func (*mocks) Call(pulumi.MockCallArgs) (resource.PropertyMap, error) {
	return resource.PropertyMap{}, nil
}

func TestCiliumUsesPrivateSecretProviderAndTalosSettings(t *testing.T) {
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		return Cilium(ctx, pulumi.String("test-kubeconfig"))
	}, pulumi.WithMocks("platform", "test", m))
	if err != nil {
		t.Fatal(err)
	}

	var provider, release *pulumi.MockResourceArgs
	for i := range m.resources {
		switch m.resources[i].TypeToken {
		case "pulumi:providers:kubernetes":
			provider = &m.resources[i]
		case "kubernetes:helm.sh/v3:Release":
			release = &m.resources[i]
		}
	}
	if provider == nil || !provider.Inputs["kubeconfig"].IsSecret() {
		t.Fatal("Kubernetes provider must receive a secret kubeconfig")
	}
	if release == nil || release.RegisterRPC == nil || !release.RegisterRPC.GetProtect() {
		t.Fatal("Cilium release must be protected against accidental deletion")
	}
	if release.Inputs["namespace"].StringValue() != "kube-system" ||
		release.Inputs["version"].StringValue() != CiliumVersion ||
		release.Inputs["repositoryOpts"].ObjectValue()["repo"].StringValue() != "https://helm.cilium.io/" {
		t.Fatal("Cilium must use the pinned official chart in kube-system")
	}
	values := release.Inputs["values"].ObjectValue()
	if !values["kubeProxyReplacement"].BoolValue() ||
		values["ipam"].ObjectValue()["mode"].StringValue() != "kubernetes" ||
		values["k8sServiceHost"].StringValue() != "localhost" ||
		values["k8sServicePort"].NumberValue() != 7445 ||
		!values["bpf"].ObjectValue()["hostLegacyRouting"].BoolValue() ||
		values["hubble"].ObjectValue()["enabled"].BoolValue() {
		t.Fatal("Cilium must use Talos KubePrism, host routing and Kubernetes IPAM without Hubble")
	}
	cgroup := values["cgroup"].ObjectValue()
	if cgroup["autoMount"].ObjectValue()["enabled"].BoolValue() ||
		cgroup["hostRoot"].StringValue() != "/sys/fs/cgroup" {
		t.Fatal("Cilium must reuse the Talos cgroup mount")
	}
	caps := values["securityContext"].ObjectValue()["capabilities"].ObjectValue()
	var agentCaps []string
	for _, v := range caps["ciliumAgent"].ArrayValue() {
		agentCaps = append(agentCaps, v.StringValue())
	}
	if slices.Contains(agentCaps, "SYS_MODULE") || !slices.Contains(agentCaps, "NET_ADMIN") {
		t.Fatal("Cilium capabilities must support networking without loading kernel modules")
	}
}
