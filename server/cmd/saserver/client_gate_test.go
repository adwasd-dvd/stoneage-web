package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientWalksOnAcrossClosedGate(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/gate_walk.mjs", filepath.Join(served, "field.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("gate walk: %v\n%s", err, output)
		}
		main, err := os.ReadFile(filepath.Join(served, "main.js"))
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(main), "screen.stopFollow();"); n != 1 {
			t.Errorf("follow mode is left %d times on a floor change", n)
		}
	})
}
