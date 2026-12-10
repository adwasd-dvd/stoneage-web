package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestClientPlaysJointComboTogether(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	if shipped := os.Getenv("STONEAGE_TEST_CLIENT"); shipped != "" {
		t.Run("shipped", func(t *testing.T) { runJointComboHarness(t, node, shipped) })
	}
	if err := exec.Command(node, "-e", `if (!require("node:module").stripTypeScriptTypes) process.exit(1)`).Run(); err != nil {
		t.Skip("Node does not support the client build")
	}
	source := filepath.Join("..", "..", "..", "client")
	if _, err := os.Stat(filepath.Join(source, "build.mjs")); os.IsNotExist(err) {
		t.Skip("client source is not in this checkout")
	}
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, "src"), os.DirFS(filepath.Join(source, "src"))); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"build.mjs", "index.html"} {
		body, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if output, err := exec.Command(node, filepath.Join(dir, "build.mjs")).CombinedOutput(); err != nil {
		t.Fatalf("client build failed: %v\n%s", err, output)
	}
	t.Run("generated", func(t *testing.T) { runJointComboHarness(t, node, dir) })
}

// runJointComboHarness serves the client through the compatibility layer,
// writes the served modules next to the rest of its dist files and plays a
// combo turn with the served battle screen.
func runJointComboHarness(t *testing.T, node, dir string) {
	t.Helper()
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	served := t.TempDir()
	if err := os.CopyFS(served, os.DirFS(filepath.Join(dir, "dist"))); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"main", "menus", "field", "fieldpanel", "battle", "aismart", "assist", "battle_recovery", "profession_battle"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/"+name+".js", nil))
		if res.Code != http.StatusOK {
			t.Fatalf("GET %s.js: status %d", name, res.Code)
		}
		if err := os.WriteFile(filepath.Join(served, name+".js"), res.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(node, "client_compat/battle_joint.mjs", filepath.Join(served, "battle.js"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("joint combo playback: %v\n%s", err, output)
	}
}

func TestJointComboPatchLeavesUnknownClientsAlone(t *testing.T) {
	if patchJointCombo([]byte("export class BattleScreen {}")) != nil {
		t.Fatal("a client without the native grouping must keep its own playback")
	}
}
