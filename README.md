# talos-az-lab

Private Talos Kubernetes lab on Azure, using Pulumi and Go. The intended
cluster has one control plane, two workers, Cilium and private Tailscale
access; Azure Load Balancer provides outbound-only SNAT.

**Status: foundation and first-boot path.** This repository validates
configuration and provides Pulumi projects for the state backend, private
networking, an optional temporary Tailscale router and a gated Talos cluster
path. The protected GitHub Actions workflow has deployed the foundation and
optional router VM. The router has enrolled in Tailscale, but node routing is
untested. No Talos VMs or Kubernetes cluster have been deployed. Talos machine
configuration is delivered as Azure custom data on first boot; Azure control
plane readers can access it. Etcd bootstrap is separately gated and requires a
private Talos API route. An independent, opt-in Cilium platform stack is
available but has not been deployed or verified against a cluster.
The [implementation plan and blockers](docs/architecture.md) and expected
costs must be reviewed before any Azure deployment.

## Run locally

Install Go 1.27.5 or newer and Pulumi 3.282.0; see
[prerequisites](docs/prerequisites.md). No Azure account is needed for tests.

```sh
make test lint build validate
make scan
```

Copy `config/lab.example.json` to an untracked local file and adjust every
network range against your actual home, Azure and tailnet routes. Validate it
with `go run ./cmd/lab validate -config path/to/lab.json`. Validation cannot
discover your network inventory or Azure quotas.

To deploy the foundation or enable Talos nodes, first obtain explicit
architecture and spending approval, complete the manual prerequisites and
follow [bootstrap](docs/bootstrap.md). Talos VMs additionally require
`lab:enableTalosNodes=true`, a public provisioning key and a reviewed
deployment. The nodes receive secret machine configuration at creation and
cannot update Azure custom data in place. Do not use examples as
production-ready configuration.

Other documentation: [security](docs/security.md), [recovery](docs/recovery.md),
[architecture](docs/architecture.md) and the
[Talos first-boot design and limitations](docs/talos-bootstrap.md). See
[Cilium platform](docs/cilium.md) for its prerequisites and limitations.
