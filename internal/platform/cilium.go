package platform

import (
	"github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes"
	helm "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/helm/v3"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

const CiliumVersion = "1.20.6"

func Cilium(ctx *pulumi.Context, kubeconfig pulumi.StringInput) error {
	provider, err := kubernetes.NewProvider(ctx, "private-cluster", &kubernetes.ProviderArgs{
		Kubeconfig: pulumi.ToSecret(kubeconfig).(pulumi.StringOutput),
	})
	if err != nil {
		return err
	}

	_, err = helm.NewRelease(ctx, "cilium", &helm.ReleaseArgs{
		Name:      pulumi.String("cilium"),
		Namespace: pulumi.String("kube-system"),
		Chart:     pulumi.String("cilium"),
		Version:   pulumi.String(CiliumVersion),
		RepositoryOpts: &helm.RepositoryOptsArgs{
			Repo: pulumi.String("https://helm.cilium.io/"),
		},
		Values: pulumi.Map{
			"ipam":                 pulumi.Map{"mode": pulumi.String("kubernetes")},
			"kubeProxyReplacement": pulumi.Bool(true),
			"k8sServiceHost":       pulumi.String("localhost"),
			"k8sServicePort":       pulumi.Int(7445),
			"cgroup": pulumi.Map{
				"autoMount": pulumi.Map{"enabled": pulumi.Bool(false)},
				"hostRoot":  pulumi.String("/sys/fs/cgroup"),
			},
			"securityContext": pulumi.Map{"capabilities": pulumi.Map{
				"ciliumAgent": pulumi.StringArray{
					pulumi.String("CHOWN"), pulumi.String("KILL"), pulumi.String("NET_ADMIN"),
					pulumi.String("NET_RAW"), pulumi.String("IPC_LOCK"), pulumi.String("SYS_ADMIN"),
					pulumi.String("SYS_RESOURCE"), pulumi.String("DAC_OVERRIDE"), pulumi.String("FOWNER"),
					pulumi.String("SETGID"), pulumi.String("SETUID"),
				},
				"cleanCiliumState": pulumi.StringArray{
					pulumi.String("NET_ADMIN"), pulumi.String("SYS_ADMIN"), pulumi.String("SYS_RESOURCE"),
				},
			}},
			"bpf":    pulumi.Map{"hostLegacyRouting": pulumi.Bool(true)},
			"hubble": pulumi.Map{"enabled": pulumi.Bool(false)},
		},
	}, pulumi.Provider(provider), pulumi.Protect(true))
	return err
}
