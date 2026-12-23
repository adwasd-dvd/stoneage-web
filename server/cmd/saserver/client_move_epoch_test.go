package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestClientMoveAcrossLanding(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/move_epoch.mjs", filepath.Join(served, "field.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("movement after landing: %v\n%s", err, output)
		}
	})
}
