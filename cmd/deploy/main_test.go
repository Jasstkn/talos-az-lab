package main

import "testing"

func TestSuspensionRequiresManualDispatchToCreate(t *testing.T) {
	for _, tc := range []struct {
		event     string
		suspended bool
		create    bool
		wantErr   bool
	}{
		{"push", false, false, false},
		{"workflow_dispatch", false, false, false},
		{"push", true, false, true},
		{"workflow_dispatch", true, true, false},
		{"other", true, false, true},
	} {
		got, err := shouldCreate(tc.event, tc.suspended)
		if got != tc.create || (err != nil) != tc.wantErr {
			t.Fatalf("event=%q suspended=%v: create=%v error=%v", tc.event, tc.suspended, got, err)
		}
	}
}
