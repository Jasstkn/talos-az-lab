package foundation

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func azureBootstrapFixture(t *testing.T) TalosArgs {
	t.Helper()
	a := talosFixture(t)
	a.Bootstrap = true
	a.BootstrapMode = "azure"
	a.Lab.BootstrapSubnetCIDR = "10.10.2.0/24"
	a.AzureBootstrap = AzureBootstrapArgs{
		SubnetID:             "/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.Network/virtualNetworks/vnet/subnets/bootstrap",
		IdentityID:           "/subscriptions/sub/resourceGroups/talos-az-lab/providers/Microsoft.ManagedIdentity/userAssignedIdentities/talos-az-lab-bootstrap",
		ScriptStorageAccount: BootstrapStorageName("s", a.SubscriptionID, a.Lab.Name),
		MarkerStorageAccount: BootstrapStorageName("m", a.SubscriptionID, a.Lab.Name),
		Container:            "bootstrap-markers",
	}
	return a
}

func TestAzureBootstrapUsesPrivateScriptAndProtectedSecretInputs(t *testing.T) {
	a := azureBootstrapFixture(t)
	m := &mocks{machineConfiguration: "test-machine-configuration"}
	if err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Talos(ctx, a) },
		pulumi.WithMocks("talos", "test", m)); err != nil {
		t.Fatal(err)
	}
	if len(m.byType("talos:index/machineBootstrap:MachineBootstrap")) != 0 {
		t.Fatal("Azure mode must not execute bootstrap from the Pulumi runner")
	}
	deployments := m.byType("azure-native:resources:Deployment")
	if len(deployments) != 1 || deployments[0].RegisterRPC == nil || !deployments[0].RegisterRPC.GetProtect() ||
		len(deployments[0].RegisterRPC.GetDependencies()) == 0 {
		t.Fatal("Azure bootstrap deployment must be protected and depend on the control-plane VM")
	}
	props := deployments[0].Inputs["properties"].ObjectValue()
	if props["mode"].StringValue() != "Incremental" {
		t.Fatal("ARM deployment must not delete unrelated resources")
	}
	params := props["parameters"].ObjectValue()
	for _, name := range []string{"talosConfig", "markerPrefix"} {
		if !params[resource.PropertyKey(name)].ObjectValue()["value"].IsSecret() {
			t.Fatalf("%s must be a Pulumi secret", name)
		}
	}
	template := props["template"].ObjectValue()
	script := template["resources"].ArrayValue()[0].ObjectValue()
	if script["apiVersion"].StringValue() != "2023-08-01" {
		t.Fatal("deployment script must use a VNet-capable API version")
	}
	scriptProps := script["properties"].ObjectValue()
	if scriptProps["cleanupPreference"].StringValue() != "Always" ||
		!strings.Contains(scriptProps["scriptContent"].StringValue(), "--if-none-match") {
		t.Fatal("script must clean up its container and atomically claim its one-time attempt")
	}
	if !slices.Contains(deployments[0].RegisterRPC.GetAdditionalSecretOutputs(), "properties") {
		t.Fatal("deployment properties must remain secret in state")
	}
}

func TestAzureBootstrapRejectsUnsafeConfiguration(t *testing.T) {
	for _, mutate := range []func(*TalosArgs){
		func(a *TalosArgs) { a.Bootstrap = false },
		func(a *TalosArgs) { a.Version = "v1.15.1" },
		func(a *TalosArgs) { a.BootstrapMode = "unknown" },
		func(a *TalosArgs) { a.AzureBootstrap.SubnetID = "https://example.com/subnet" },
		func(a *TalosArgs) {
			a.AzureBootstrap.IdentityID = strings.Replace(a.AzureBootstrap.IdentityID, "/sub/", "/other/", 1)
		},
		func(a *TalosArgs) { a.AzureBootstrap.ScriptStorageAccount = "account;command" },
		func(a *TalosArgs) { a.AzureBootstrap.MarkerStorageAccount = a.AzureBootstrap.ScriptStorageAccount },
		func(a *TalosArgs) { a.AzureBootstrap.Container = "not--valid" },
	} {
		a := azureBootstrapFixture(t)
		mutate(&a)
		if err := a.Validate(); err == nil {
			t.Fatal("unsafe Azure bootstrap configuration must be rejected")
		}
	}
}

func TestAzureBootstrapInfrastructureIsScopedAndProtected(t *testing.T) {
	c, err := config.Load("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	c.BootstrapSubnetCIDR = "10.10.2.0/24"
	m := &mocks{}
	err = pulumi.RunErr(func(ctx *pulumi.Context) error {
		return NetworkWithBootstrapEgress(ctx, c, "sub", false, true)
	}, pulumi.WithMocks("lab", "test", m))
	if err != nil {
		t.Fatal(err)
	}
	subnets := m.byType("azure-native:network:Subnet")
	var bootstrapSubnet pulumi.MockResourceArgs
	for _, subnet := range subnets {
		if subnet.Name == "bootstrap" {
			bootstrapSubnet = subnet
		}
	}
	if bootstrapSubnet.Inputs == nil ||
		bootstrapSubnet.Inputs["delegations"].ArrayValue()[0].ObjectValue()["serviceName"].StringValue() != "Microsoft.ContainerInstance/containerGroups" ||
		bootstrapSubnet.Inputs["natGateway"].IsNull() ||
		bootstrapSubnet.Inputs["serviceEndpoints"].ArrayValue()[0].ObjectValue()["service"].StringValue() != "Microsoft.Storage" {
		t.Fatal("bootstrap subnet must use ACI delegation, NAT and a storage service endpoint")
	}
	nodeRules := m.byType("azure-native:network:NetworkSecurityGroup")
	found := false
	storageAllowed, managementAllowed, internetDenied := false, false, false
	for _, nsg := range nodeRules {
		if nsg.Name == "bootstrap" {
			for _, rule := range nsg.Inputs["securityRules"].ArrayValue() {
				r := rule.ObjectValue()
				if r["name"].StringValue() == "allow-storage" {
					ports := r["destinationPortRanges"].ArrayValue()
					storageAllowed = r["direction"].StringValue() == "Outbound" && r["access"].StringValue() == "Allow" &&
						r["destinationAddressPrefix"].StringValue() == "Storage" && len(ports) == 2 &&
						ports[0].StringValue() == "443" && ports[1].StringValue() == "445"
				}
				if r["name"].StringValue() == "allow-azure-management" {
					managementAllowed = r["direction"].StringValue() == "Outbound" && r["access"].StringValue() == "Allow" &&
						r["destinationAddressPrefix"].StringValue() == "AzureResourceManager" && r["destinationPortRange"].StringValue() == "443"
				}
				if r["name"].StringValue() == "deny-internet" {
					internetDenied = r["direction"].StringValue() == "Outbound" && r["access"].StringValue() == "Deny" &&
						r["destinationAddressPrefix"].StringValue() == "Internet"
				}
			}
		}
		if nsg.Name != "nodes" {
			continue
		}
		for _, rule := range nsg.Inputs["securityRules"].ArrayValue() {
			r := rule.ObjectValue()
			if r["name"].StringValue() == "azure-bootstrap" {
				found = r["sourceAddressPrefix"].StringValue() == c.BootstrapSubnetCIDR &&
					r["destinationAddressPrefix"].StringValue() == c.ControlPlaneIP+"/32" &&
					r["destinationPortRange"].StringValue() == "50000"
			}
		}
	}
	if !found {
		t.Fatal("bootstrap traffic must be restricted to the control-plane Talos port")
	}
	if !storageAllowed || !managementAllowed || !internetDenied {
		t.Fatal("bootstrap subnet must allow storage and Azure management and deny other internet egress")
	}
	accounts := m.byType("azure-native:storage:StorageAccount")
	if len(accounts) != 2 {
		t.Fatal("script files and durable markers must use separate storage accounts")
	}
	for _, account := range accounts {
		input := account.Inputs
		if account.RegisterRPC == nil || !account.RegisterRPC.GetProtect() ||
			input["allowBlobPublicAccess"].BoolValue() ||
			input["networkRuleSet"].ObjectValue()["defaultAction"].StringValue() != "Deny" {
			t.Fatal("bootstrap accounts must be protected and network-restricted")
		}
		if input["allowSharedKeyAccess"].BoolValue() != (account.Name == "bootstrap-s") {
			t.Fatal("only the deployment script file account may allow shared keys")
		}
	}
	roles := m.byType("azure-native:authorization:RoleAssignment")
	if len(roles) != 2 {
		t.Fatal("bootstrap identity must have exactly two scoped storage role assignments")
	}
	expectedRoles := map[string]struct{ scope, role string }{
		"bootstrap-script-file-access": {
			"/subscriptions/test/resourceGroups/test/bootstrap-s", bootstrapFileRole,
		},
		"bootstrap-marker-access": {
			"/subscriptions/test/resourceGroups/test/bootstrap-markers", bootstrapBlobRole,
		},
	}
	for _, assignment := range roles {
		want, ok := expectedRoles[assignment.Name]
		if !ok || assignment.RegisterRPC == nil || !assignment.RegisterRPC.GetProtect() ||
			assignment.Inputs["scope"].StringValue() != want.scope ||
			assignment.Inputs["roleDefinitionId"].StringValue() != "/subscriptions/sub/providers/Microsoft.Authorization/roleDefinitions/"+want.role ||
			assignment.Inputs["principalId"].StringValue() != "22222222-2222-2222-2222-222222222222" ||
			assignment.Inputs["principalType"].StringValue() != "ServicePrincipal" {
			t.Fatalf("unexpected bootstrap role assignment %s", assignment.Name)
		}
	}
}

func TestAzureBootstrapEgressIsOptional(t *testing.T) {
	c, err := config.Load("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	c.BootstrapSubnetCIDR = "10.10.2.0/24"
	m := &mocks{}
	err = pulumi.RunErr(func(ctx *pulumi.Context) error {
		return NetworkWithBootstrapEgress(ctx, c, "sub", false, false)
	}, pulumi.WithMocks("lab", "test", m))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.byType("azure-native:network:NatGateway")) != 0 ||
		len(m.byType("azure-native:network:PublicIPAddress")) != 1 {
		t.Fatal("disabled bootstrap egress must not retain a NAT gateway or extra public IP")
	}
}

const fakeAzureCLI = `#!/bin/bash
set -eu
action="$3"
shift 3
name=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--name" ]; then name="$2"; shift 2; else shift; fi
done
case "$action" in
  exists)
    if [ "${FAIL_MARKER_READ:-}" = 1 ]; then exit 1; fi
    if [ -f "$FAKE_STATE/$name" ]; then echo true; else echo false; fi ;;
  upload)
    mkdir -p "$(dirname "$FAKE_STATE/$name")"
    if [ "${FAIL_SUCCESS_UPLOAD:-}" = 1 ] && [[ "$name" = */succeeded ]]; then exit 1; fi
    (set -C; : > "$FAKE_STATE/$name") 2>/dev/null ;;
  *) exit 2 ;;
esac
`

const fakeTalosctl = `#!/bin/bash
case " $* " in
  *" version "*) exit 0 ;;
  *" etcd members "*) exit "${MEMBER_STATUS:-1}" ;;
  *" bootstrap "*) echo called >> "$FAKE_STATE/calls"; exit "${BOOTSTRAP_STATUS:-0}" ;;
  *) exit 2 ;;
esac
`

const fakeCurl = `#!/bin/bash
set -eu
seen_url=false
while [ "$#" -gt 0 ]; do
  if [ "$1" = "https://imageaccount.blob.core.windows.net/talos-images/talosctl-test" ]; then seen_url=true; fi
  if [ "$1" = "--output" ]; then
    [ "$seen_url" = true ]
    cp "$FAKE_TALOSCTL" "$2"
    exit
  fi
  shift
done
exit 2
`

func bootstrapScriptRunner(t *testing.T) (func(...string) (string, error), string) {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	state := filepath.Join(root, "state")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"az": fakeAzureCLI, "curl": fakeCurl, "talosctl": fakeTalosctl} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	sum := sha256.Sum256([]byte(fakeTalosctl))
	run := func(extra ...string) (string, error) {
		cmd := exec.Command("bash", "-c", etcdBootstrapScript)
		cmd.Env = append(os.Environ(),
			"PATH="+bin+":"+os.Getenv("PATH"), "FAKE_STATE="+state, "FAKE_TALOSCTL="+filepath.Join(bin, "talosctl"),
			"TALOS_CONFIG=secret-test-value", "CONTROL_PLANE_IP=10.10.1.10",
			"BOOTSTRAP_STORAGE_ACCOUNT=account", "BOOTSTRAP_CONTAINER=markers",
			"BOOTSTRAP_PREFIX=clusters/test", "TALOS_IMAGE_STORAGE_ACCOUNT=imageaccount",
			"TALOSCTL_BLOB=talosctl-test", "TALOSCTL_SHA256="+hex.EncodeToString(sum[:]))
		cmd.Env = append(cmd.Env, extra...)
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "secret-test-value") {
			t.Fatal("script output exposed client credentials")
		}
		return string(out), err
	}
	return run, state
}

func TestBootstrapScriptRunsOnceAndSkipsCompleted(t *testing.T) {
	run, state := bootstrapScriptRunner(t)
	if output, err := run(); err != nil {
		t.Fatalf("first bootstrap failed: %v: %s", err, output)
	}
	if output, err := run(); err != nil {
		t.Fatalf("completed bootstrap should be a no-op: %v: %s", err, output)
	}
	calls, err := os.ReadFile(filepath.Join(state, "calls"))
	if err != nil || string(calls) != "called\n" {
		t.Fatalf("expected exactly one bootstrap call, got %q: %v", calls, err)
	}
}

func TestBootstrapScriptDoesNotRetryUncertainOutcome(t *testing.T) {
	for _, env := range []string{"BOOTSTRAP_STATUS=1", "FAIL_SUCCESS_UPLOAD=1"} {
		t.Run(env, func(t *testing.T) {
			run, state := bootstrapScriptRunner(t)
			if _, err := run(env); err == nil {
				t.Fatal("injected failure must be reported")
			}
			if _, err := run(); err == nil {
				t.Fatal("uncertain bootstrap must not be retried")
			}
			calls, err := os.ReadFile(filepath.Join(state, "calls"))
			if err != nil || string(calls) != "called\n" {
				t.Fatalf("uncertain outcome must not cause another call: %q, %v", calls, err)
			}
		})
	}
}

func TestBootstrapScriptRejectsExistingEtcd(t *testing.T) {
	run, state := bootstrapScriptRunner(t)
	if _, err := run("MEMBER_STATUS=0"); err == nil {
		t.Fatal("responding etcd cluster must not be bootstrapped")
	}

	if _, err := os.Stat(filepath.Join(state, "calls")); !os.IsNotExist(err) {
		t.Fatal("bootstrap must not be invoked for a responding cluster")
	}
}

func TestBootstrapScriptFailsClosedBeforeAttempt(t *testing.T) {
	for _, setting := range []string{"FAIL_MARKER_READ=1", "TALOSCTL_SHA256=invalid"} {
		t.Run(setting, func(t *testing.T) {
			run, state := bootstrapScriptRunner(t)
			if _, err := run(setting); err == nil {
				t.Fatal("invalid marker access or client checksum must fail")
			}
			for _, name := range []string{"calls", "clusters/test/attempted"} {
				if _, err := os.Stat(filepath.Join(state, name)); !os.IsNotExist(err) {
					t.Fatalf("%s must not exist before a safe attempt", name)
				}
			}
		})
	}
}

func TestBootstrapScriptConcurrentRunsMakeAtMostOneCall(t *testing.T) {
	run, state := bootstrapScriptRunner(t)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = run()
		}()
	}
	wg.Wait()
	calls, err := os.ReadFile(filepath.Join(state, "calls"))
	if err != nil || string(calls) != "called\n" {
		t.Fatalf("concurrent scripts must make exactly one bootstrap call: %q, %v", calls, err)
	}
}
