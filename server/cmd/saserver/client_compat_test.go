package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func TestClientFieldCompatibilityServesPatchAndOriginal(t *testing.T) {
	files := fstest.MapFS{
		"dist/field.js": {Data: []byte("export class Field {}")},
		"dist/main.js":  {Data: []byte("export const ready = true;")},
	}
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	for path, want := range map[string]string{
		"/dist/field.js?v=mw9rd6qz": "./field-upstream.js",
		"/dist/field-upstream.js":   "export class Field {}",
		"/dist/main.js":             "export const ready = true;",
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), want) {
			t.Errorf("GET %s: status %d, expected module containing %q", path, res.Code, want)
		}
	}
}

func TestClientCompatibilityPatchesShippedTransportAndDayPhase(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	indexSource, err := os.ReadFile(dir + "/index.html")
	if err != nil {
		t.Fatal(err)
	}
	versionFromHTML := regexp.MustCompile(`main\.js\?v=([A-Za-z0-9]+)`)
	original := versionFromHTML.FindSubmatch(indexSource)
	var version string
	for _, path := range []string{"/", "/index.html"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		revision := versionFromHTML.FindStringSubmatch(res.Body.String())
		if res.Code != http.StatusOK || len(revision) != 2 || len(original) != 2 || revision[1] == string(original[1]) ||
			res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s: did not serve the revised client entry point", path)
		}
		if version != "" && version != revision[1] {
			t.Fatalf("client entry points disagree on revision")
		}
		version = revision[1]
	}
	for path, want := range map[string][]string{
		"/dist/main.js": {"includeTransport && a.transport", "dayClock: () => {", "Math.ceil((next - hour) * SA_DAY / 1024)", "field.js?v=" + version, "fieldpanel.js?v=" + version,
			"assist.js?v=" + version, "assist.tick(now)", "assist.battleStarted(m, quick)", "AssistCatalog"},
		"/dist/menus.js":      {"辅助设置", "this.host.assistSettings()", "export function setBattleMode", `setBattleMode(getBattleMode() === "quick" ? "manual" : "quick")`},
		"/dist/fieldpanel.js": {"h.front(true)", `"白昼", "日落", "夜晚", "日出"`, "RX + 81, 5, RX + 131, 37", "leftPanelWidth = 204"},
		"/dist/field.js":      {"actor.transport = !!obj.transport", "field-upstream.js?v=" + version},
		"/dist/battle.js":     {"else this.openPetMenu(now, this.myPet())", "this.menuAt = 0; this.petMenuAt = 0", "aismart.js?v=" + version, "loyalty: pet.info.loyalty", "this.host.quickAction"},
		"/dist/aismart.js":    {"const onlyPet = meF.hp <= 0", "let done = onlyPet", "const capture = !onlyPet", "合击目标", "!e.captureDenied"},
		"/dist/assist.js":     {"class FieldAssist", "function parseRoute", "sa-assist-tabs", "设为遇敌地点"},
		"/dist/assist.css":    {".sa-assist-panel", ".sa-assist-stage:has(", "(pointer: coarse)"},
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path+"?v="+version, nil))
		if res.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d", path, res.Code)
		}
		for _, snippet := range want {
			if !strings.Contains(res.Body.String(), snippet) {
				t.Errorf("GET %s: missing %q", path, snippet)
			}
		}
	}
}

func TestClientAssistControllerAndBattlePolicy(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js not available")
	}
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	temporary := t.TempDir()
	for _, name := range []string{"assist", "aismart", "main", "battle", "battle_recovery"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/"+name+".js", nil))
		if res.Code != http.StatusOK {
			t.Fatalf("GET %s.js: status %d", name, res.Code)
		}
		path := filepath.Join(temporary, name+".js")
		if err := os.WriteFile(path, res.Body.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		if output, err := exec.Command(node, "--check", path).CombinedOutput(); err != nil {
			t.Fatalf("syntax %s.js: %v\n%s", name, err, output)
		}
	}
	cmd := exec.Command(node, "--test", "client_compat/assist.test.mjs")
	cmd.Env = append(os.Environ(), "STONEAGE_ASSIST_MODULES="+temporary)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("client assist: %v\n%s", err, output)
	}
}
