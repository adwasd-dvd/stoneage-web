package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// A mounting player must stay visible and clickable while the riding art loads (#2778).
func TestClientRideBodyWhileLoading(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/ride_body.mjs", filepath.Join(served, "field.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ride body: %v\n%s", err, output)
		}
	})
}
