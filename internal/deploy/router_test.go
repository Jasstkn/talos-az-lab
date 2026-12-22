package deploy

import "testing"

func TestRouterReadiness(t *testing.T) {
	for _, tc := range []struct {
		name    string
		output  string
		wantErr bool
	}{
		{"ready", `{"value":[{"code":"ComponentStatus/StdOut/succeeded","message":"[stdout]\nTALOS_ROUTER_READY\n"}]}`, false},
		{"missing marker", `{"value":[{"code":"ComponentStatus/StdOut/succeeded","message":"not ready"}]}`, true},
		{"failed command", `{"value":[{"code":"ComponentStatus/StdOut/failed","message":"TALOS_ROUTER_READY"}]}`, true},
		{"partial marker", `{"value":[{"code":"ComponentStatus/StdOut/succeeded","message":"NOT_TALOS_ROUTER_READY"}]}`, true},
		{"invalid output", `not json`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if (routerReady([]byte(tc.output)) != nil) != tc.wantErr {
				t.Fatal("unexpected router readiness result")
			}
		})
	}
}

func TestRouterVMIDIsScoped(t *testing.T) {
	sub := "11111111-1111-1111-1111-111111111111"
	base := "/subscriptions/" + sub + "/resourceGroups/lab/providers/Microsoft.Compute/virtualMachines/"
	for _, tc := range []struct {
		id    string
		valid bool
	}{
		{base + "router", true},
		{base + "router/extensions/other", false},
		{"/subscriptions/other/resourceGroups/lab/providers/Microsoft.Compute/virtualMachines/router", false},
	} {
		if got := validRouterVMID(tc.id, sub, "lab"); got != tc.valid {
			t.Errorf("validRouterVMID(%q) = %v", tc.id, got)
		}
	}
}
