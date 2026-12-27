package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestClientMessageBoxFits(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/message_box.mjs", filepath.Join(served, "main.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("message box: %v\n%s", err, output)
		}
	})
}

func TestClientSignBoardEnter(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/signboard_enter.mjs", served)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sign: %v\n%s", err, output)
		}
	})
}

func TestClientWindowTextsFit(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		files := os.DirFS(dir)
		res := httptest.NewRecorder()
		clientFieldCompatibility(http.FileServerFS(files), files).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/vendor.js", nil))
		if res.Code != http.StatusOK {
			t.Fatalf("GET vendor.js: status %d", res.Code)
		}
		if err := os.WriteFile(filepath.Join(served, "vendor.js"), res.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(node, "client_compat/window_fit.mjs", served)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("window texts: %v\n%s", err, output)
		}
	})
}

func TestClientManorTableColumns(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/manor_table.mjs", served)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("manor table: %v\n%s", err, output)
		}
	})
}
