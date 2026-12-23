# talos-az-lab

Private Talos Kubernetes lab on Azure, using Pulumi and Go. The intended
cluster has one control plane, two workers, Cilium and private Tailscale
access; Azure Load Balancer provides outbound-only SNAT.

**Status: foundation only.** This repository validates configuration and
provides Pulumi projects for the state backend, private networking, an
optional temporary Tailscale router and a disabled-by-default Talos maintenance
project. The protected GitHub Actions workflow has deployed the foundation and
optional router VM. The router has enrolled in Tailscale, but node routing is
untested. Talos VMs, Kubernetes and applications are not deployed.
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

To deploy **only the foundation to Azure**, first obtain explicit architecture
and spending approval, complete the manual prerequisites and follow
[bootstrap](docs/bootstrap.md). All three projects reject operations unless
`lab:approvedToProvision` is explicitly set. No cluster can be deployed from
this revision; don't use examples as production-ready configuration.

Other documentation: [security](docs/security.md), [recovery](docs/recovery.md),
[architecture](docs/architecture.md) and the
[candidate secure Talos bootstrap](docs/talos-bootstrap.md).
