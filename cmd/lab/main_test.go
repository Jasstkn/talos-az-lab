package main

import "testing"

func TestRun(t *testing.T) {
	if err := run([]string{"validate", "-config", "../../config/lab.example.json"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"deploy"}, {"validate", "-config", "missing.json"}, {"validate", "extra"}} {
		if err := run(args); err == nil {
			t.Fatalf("accepted invalid arguments: %v", args)
		}
	}
}
