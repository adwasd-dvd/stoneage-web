package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientManorPoints(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set shipped client directory")
	}
	files := os.DirFS(dir)
	h := clientFieldCompatibility(http.FileServerFS(files), files)
	for path, needle := range map[string]string{"family": "this.lines.slice(0, 10).forEach", "menus": "family.js?v="} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/dist/"+path+".js", nil))
		body := r.Body.String()
		if r.Code != 200 || !strings.Contains(body, needle) || path == "family" && (!strings.Contains(body, "瑞尔亚斯") || !strings.Contains(body, "W = 6, H = 8")) {
			t.Errorf("%s points view not active", path)
		}
	}
}

func TestClientFamilyBank(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		menus, err := os.ReadFile(filepath.Join(served, "menus.js"))
		if err != nil || !strings.Contains(string(menus), "gold: () => this.items.inv.gold, trans: () => host.status?.trans ?? 0, walking:") {
			t.Fatalf("family bank missing character rebirth count: %v", err)
		}
		cmd := exec.Command(node, "client_compat/family_bank.mjs", filepath.Join(served, "family.js"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	})
}

func TestClientFamilySchedule(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/family_schedule.mjs", filepath.Join(served, "family.js"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	})
}
