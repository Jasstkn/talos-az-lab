package foundation

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Jasstkn/talos-az-lab/internal/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type mocks struct {
	mu                   sync.Mutex
	resources            []pulumi.MockResourceArgs
	calls                []pulumi.MockCallArgs
	machineConfiguration string
}

func (m *mocks) NewResource(args pulumi.MockResourceArgs) (string, resource.PropertyMap, error) {
	m.mu.Lock()
	m.resources = append(m.resources, args)
	m.mu.Unlock()
	out := args.Inputs.Copy()
	out["name"] = resource.NewStringProperty(args.Name)
	if _, ok := out["location"]; !ok {
		out["location"] = resource.NewStringProperty("swedencentral")
	}
	if args.TypeToken == "azure-native:managedidentity:UserAssignedIdentity" {
		out["clientId"] = resource.NewStringProperty("11111111-1111-1111-1111-111111111111")
		out["principalId"] = resource.NewStringProperty("22222222-2222-2222-2222-222222222222")
	}
	if args.TypeToken == "talos:index/machineSecrets:MachineSecrets" {
		out["machineSecrets"] = resource.NewObjectProperty(resource.PropertyMap{})
		out["clientConfiguration"] = resource.NewObjectProperty(resource.PropertyMap{
			"caCertificate":     resource.NewStringProperty("test-ca"),
			"clientCertificate": resource.NewStringProperty("test-certificate"),
			"clientKey":         resource.NewStringProperty("test-key"),
		})
	}
	return "/subscriptions/test/resourceGroups/test/" + args.Name, out, nil
}

func (m *mocks) Call(args pulumi.MockCallArgs) (resource.PropertyMap, error) {
	m.mu.Lock()
	m.calls = append(m.calls, args)
	m.mu.Unlock()
	if args.Token == "talos:index/getMachineConfiguration:getMachineConfiguration" {
		return resource.PropertyMap{
			"machineConfiguration": resource.NewStringProperty(m.machineConfiguration),
		}, nil
	}
	if args.Token == "talos:index/getClientConfiguration:getClientConfiguration" {
		return resource.PropertyMap{"talosConfig": resource.NewStringProperty("test-client-config")}, nil
	}
	return resource.PropertyMap{}, nil
}

func (m *mocks) byType(token string) []pulumi.MockResourceArgs {
	var results []pulumi.MockResourceArgs
	for _, r := range m.resources {
		if r.TypeToken == token {
			results = append(results, r)
		}
	}
	return results
}

func TestNetworkSecurityInvariants(t *testing.T) {
	c, err := config.Load("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	m := &mocks{}
	err = pulumi.RunErr(func(ctx *pulumi.Context) error { return Network(ctx, c) }, pulumi.WithMocks("lab", "test", m))
	if err != nil {
		t.Fatal(err)
	}
	nics := m.byType("azure-native:network:NetworkInterface")
	if len(nics) != 3 {
		t.Fatalf("want 3 NICs, got %d", len(nics))
	}
	for _, nic := range nics {
		ip := nic.Inputs["ipConfigurations"].ArrayValue()[0].ObjectValue()
		if v, ok := ip["publicIPAddress"]; ok && !v.IsNull() {
			t.Errorf("%s has public IP", nic.Name)
		}
		if ip["privateIPAllocationMethod"].StringValue() != "Static" || len(ip["loadBalancerBackendAddressPools"].ArrayValue()) != 1 {
			t.Errorf("%s must use static private IP and LB pool", nic.Name)
		}
		if !nic.Inputs["networkSecurityGroup"].IsNull() {
			t.Errorf("%s must inherit the configured subnet NSG", nic.Name)
		}
	}
	lbs := m.byType("azure-native:network:LoadBalancer")
	if len(lbs) != 1 {
		t.Fatalf("expected one load balancer, got %d", len(lbs))
	}
	lb := lbs[0].Inputs
	for _, key := range []resource.PropertyKey{"loadBalancingRules", "inboundNatRules", "inboundNatPools"} {
		if v, ok := lb[key]; ok && !v.IsNull() && len(v.ArrayValue()) != 0 {
			t.Errorf("%s must be empty", key)
		}
	}
	rule := lb["outboundRules"].ArrayValue()[0].ObjectValue()
	if rule["protocol"].StringValue() != "All" || rule["allocatedOutboundPorts"].NumberValue() != float64(c.SNATPorts) {
		t.Error("expected explicit TCP and UDP SNAT using configured port count")
	}
	subnets := m.byType("azure-native:network:Subnet")
	if len(subnets) != 1 || subnets[0].Inputs["defaultOutboundAccess"].BoolValue() {
		t.Error("default outbound access must be disabled")
	}
	nsgs := m.byType("azure-native:network:NetworkSecurityGroup")
	if len(nsgs) != 1 {
		t.Fatal("expected only the subnet NSG")
	}
	if len(m.byType("azure-native:storage:StorageAccount")) != 0 {
		t.Fatal("Talos image storage must not be created by the default network stack")
	}
	for _, nsg := range nsgs {
		rules := nsg.Inputs["securityRules"].ArrayValue()
		foundDeny := false
		for _, r := range rules {
			props := r.ObjectValue()
			if props["access"].StringValue() == "Deny" && props["sourceAddressPrefix"].StringValue() == "*" &&
				props["direction"].StringValue() == "Inbound" {
				foundDeny = true
			}
		}
		if !foundDeny {
			t.Errorf("%s must explicitly deny other inbound traffic", nsg.Name)
		}
	}
}

func TestNetworkTalosImageStorageIsOptInAndLockedDown(t *testing.T) {
	c, err := config.Load("../../config/lab.example.json")
	if err != nil {
		t.Fatal(err)
	}
	m := &mocks{}
	err = pulumi.RunErr(func(ctx *pulumi.Context) error {
		return NetworkWithTalosImageStorage(ctx, c, "subscription-id", true)
	}, pulumi.WithMocks("lab", "test", m))
	if err != nil {
		t.Fatal(err)
	}
	accounts := m.byType("azure-native:storage:StorageAccount")
	containers := m.byType("azure-native:storage:BlobContainer")
	if len(accounts) != 1 || len(containers) != 1 {
		t.Fatal("enabled Talos image storage must create one account and one container")
	}
	account := accounts[0].Inputs
	if !account["allowBlobPublicAccess"].BoolValue() ||
		account["allowSharedKeyAccess"].BoolValue() ||
		!account["defaultToOAuthAuthentication"].BoolValue() ||
		!account["enableHttpsTrafficOnly"].BoolValue() ||
		account["minimumTlsVersion"].StringValue() != "TLS1_2" ||
		account["allowCrossTenantReplication"].BoolValue() {
		t.Fatal("image storage must use anonymous blob reads, Entra writes, HTTPS/TLS 1.2 and no cross-tenant replication")
	}
	if containers[0].Inputs["publicAccess"].StringValue() != "Blob" {
		t.Fatal("only individual Talos image blobs may be publicly readable")
	}
}

func TestBootstrapSecurityInvariants(t *testing.T) {
	a := BootstrapArgs{Location: "swedencentral", GroupName: "state", AccountName: "exampleaccount",
		VaultName: "example-vault", TenantID: "00000000-0000-0000-0000-000000000000",
		SubscriptionID: "11111111-1111-1111-1111-111111111111", BudgetStartDate: "2026-12-01",
		BudgetEUR: 130, BudgetEmail: pulumi.String("budget@example.invalid")}
	m := &mocks{}
	if err := pulumi.RunErr(func(ctx *pulumi.Context) error { return Bootstrap(ctx, a) }, pulumi.WithMocks("lab", "test", m)); err != nil {
		t.Fatal(err)
	}

	accounts := m.byType("azure-native:storage:StorageAccount")
	if len(accounts) != 1 {
		t.Fatal("expected one state account")
	}
	for _, key := range []resource.PropertyKey{"allowBlobPublicAccess", "allowSharedKeyAccess", "allowCrossTenantReplication"} {
		if accounts[0].Inputs[key].BoolValue() {
			t.Errorf("%s must be false", key)
		}
	}

	if !accounts[0].Inputs["enableHttpsTrafficOnly"].BoolValue() || accounts[0].Inputs["minimumTlsVersion"].StringValue() != "TLS1_2" {
		t.Error("HTTPS and TLS 1.2 must be required")
	}
	blobs := m.byType("azure-native:storage:BlobServiceProperties")
	if len(blobs) != 1 || !blobs[0].Inputs["isVersioningEnabled"].BoolValue() ||
		!blobs[0].Inputs["deleteRetentionPolicy"].ObjectValue()["enabled"].BoolValue() ||
		!blobs[0].Inputs["containerDeleteRetentionPolicy"].ObjectValue()["enabled"].BoolValue() {
		t.Error("versioning and both soft-delete policies are required")
	}
	vaults := m.byType("azure-native:keyvault:Vault")
	if len(vaults) != 1 {
		t.Fatal("expected one vault")
	}
	if vaults[0].RegisterRPC == nil || !slices.Contains(vaults[0].RegisterRPC.GetAdditionalSecretOutputs(), "systemData") {
		t.Error("vault creator metadata must be marked secret")
	}
	props := vaults[0].Inputs["properties"].ObjectValue()
	if !props["enablePurgeProtection"].BoolValue() || !props["enableRbacAuthorization"].BoolValue() {
		t.Error("vault must use RBAC and purge protection")
	}
	if len(m.byType("azure-native:storage:BlobContainer")) != 6 || len(m.byType("azure-native:keyvault:Key")) != 6 {
		t.Error("expected isolated container and key for each project")
	}
	budgets := m.byType("azure-native:consumption:Budget")
	if len(budgets) != 1 {
		t.Fatal("expected one budget")
	}
	b := budgets[0].Inputs
	if b["amount"].NumberValue() != 130 || b["timeGrain"].StringValue() != "Monthly" ||
		b["scope"].StringValue() != "/subscriptions/"+a.SubscriptionID {
		t.Error("expected configured monthly budget")
	}
	providers := m.byType("pulumi:providers:azure-native")
	if len(providers) != 1 || providers[0].Inputs["subscriptionId"].StringValue() != a.SubscriptionID ||
		providers[0].Inputs["tenantId"].StringValue() != a.TenantID {
		t.Fatal("expected explicitly scoped Azure provider")
	}
	notifications := b["notifications"].ObjectValue()
	for name, threshold := range map[resource.PropertyKey]float64{"actual-70": 70, "actual-90": 90, "actual-100": 100} {
		n, ok := notifications[name]
		if !ok || !n.ObjectValue()["enabled"].BoolValue() || len(n.ObjectValue()["contactEmails"].ArrayValue()) != 1 ||
			n.ObjectValue()["operator"].StringValue() != "GreaterThanOrEqualTo" ||
			n.ObjectValue()["threshold"].NumberValue() != threshold {
			t.Errorf("missing or disabled alert %s", name)
		}
	}
	for _, r := range m.resources {
		if r.TypeToken != "pulumi:pulumi:Stack" && r.RegisterRPC != nil && !r.RegisterRPC.GetProtect() {
			t.Errorf("bootstrap resource %s should be protected", r.Name)
		}
		if r.TypeToken != "pulumi:pulumi:Stack" && r.TypeToken != "pulumi:providers:azure-native" &&
			(r.RegisterRPC == nil || !strings.Contains(r.RegisterRPC.GetProvider(), "pulumi:providers:azure-native::bootstrap::")) {
			t.Errorf("bootstrap resource %s must use the scoped Azure provider", r.Name)
		}
	}
}
