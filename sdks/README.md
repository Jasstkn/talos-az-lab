# Generated SDKs

`talos/` contains generated Go bindings for the official Talos Terraform
provider, version `0.13.0-beta.1`, through Pulumi's Terraform provider bridge.
The Pulumi programs use these bindings to manage Talos resources; the root
`go.mod` points to this local module with a `replace` directive.

## Regenerate

With Pulumi 3.282.0 and Go installed, run from the repository root:

```sh
pulumi package add terraform-provider@1.5.1 siderolabs/talos 0.13.0-beta.1 --language go
git status --short
git diff -- go.mod go.sum sdks/talos
make lint test build
```

The command downloads the provider, writes directly to `sdks/talos`, and may
update Go dependencies. Check for local SDK changes before running it and
review the resulting diff, including obsolete generated files. Do not edit
generated Go files by hand. For an upgrade, update the pinned provider version
in the command and review the provider, SDK, and compatibility changes together.
