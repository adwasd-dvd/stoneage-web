package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestClientClickPicksTopSprite(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/hit_order.mjs", filepath.Join(served, "field.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("click order: %v\n%s", err, output)
		}
	})
}
