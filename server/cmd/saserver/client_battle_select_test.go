package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestClientKeepsBothRescueMenus checks the #102 client patch on a client
// built from client/src and, when STONEAGE_TEST_CLIENT names it, on the
// shipped client.
func TestClientKeepsBothRescueMenus(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	if shipped := os.Getenv("STONEAGE_TEST_CLIENT"); shipped != "" {
		t.Run("shipped", func(t *testing.T) { runBattleSelectHarness(t, node, shipped) })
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
	t.Run("generated", func(t *testing.T) { runBattleSelectHarness(t, node, dir) })
}

func runBattleSelectHarness(t *testing.T, node, dir string) {
	t.Helper()
	files := os.DirFS(dir)
	res := httptest.NewRecorder()
	clientFieldCompatibility(http.FileServerFS(files), files).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/main.js", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("GET main.js: %d", res.Code)
	}
	cmd := exec.Command(node, "client_compat/battle_select.mjs")
	cmd.Stdin = res.Body
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("battle select menus: %v\n%s", err, output)
	}
}
