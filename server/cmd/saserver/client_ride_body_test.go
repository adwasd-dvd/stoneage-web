package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A mounting player must stay visible and clickable while the riding art loads (#2778).
func TestClientRideBodyWhileLoading(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		// servedBattleClient leaves the original assets.js in place; the
		// harness retries failed pages, which only the served one does.
		files := os.DirFS(dir)
		res := httptest.NewRecorder()
		clientFieldCompatibility(http.FileServerFS(files), files).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/assets.js", nil))
		if res.Code != http.StatusOK {
			t.Fatalf("GET assets.js: status %d", res.Code)
		}
		if err := os.WriteFile(filepath.Join(served, "assets.js"), res.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(node, "client_compat/ride_body.mjs", filepath.Join(served, "field.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ride body: %v\n%s", err, output)
		}
	})
}
