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
	testClientTransportAndDayPhase(t, dir)
}

func testClientTransportAndDayPhase(t *testing.T, dir string) {
	t.Helper()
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
		"/dist/main.js":       {autoMeatCleanup, `app.net?.send({ t: "BattleDone", seq: end?.seq ?? 0 });`, "app.net.send({ t: \"CharEnter\", id });\n    app.net.send({ t: \"BattleDoneSupport\" });", "dayClock: () => {", "Math.ceil((next - hour) * SA_DAY / 1024)", "field.js?v=" + version, "fieldpanel.js?v=" + version},
		"/dist/fieldpanel.js": {"h.party(!inParty)", `"白昼", "日落", "夜晚", "日出"`, "RX + 81, 5, RX + 131, 37", "leftPanelWidth = 204"},
		"/dist/field.js":      {"actor.transport = !!obj.transport", "field-upstream.js?v=" + version},
		"/dist/battle.js": {"else this.openPetMenu(now, this.myPet())", "this.menuAt = 0; this.petMenuAt = 0", "aismart.js?v=" + version,
			"this.applyHitNative(e, t, a, now, hitSe, shownDamage);"},
		"/dist/aismart.js": {"const onlyPet = meF.hp <= 0", "let done = onlyPet", "const capture = !onlyPet", "const legacyCapture = !onlyPet"},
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
	testClientAssistBattlePolicy(t, dir)
}

func testClientAssistBattlePolicy(t *testing.T, dir string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js not available")
	}
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	temporary := t.TempDir()
	for _, name := range []string{"assist", "assist_help", "aismart", "main", "battle", "battle_recovery"} {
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
	cmd := exec.Command(node, "--test", "client_compat/assist.test.mjs", "client_compat/assist_help.test.mjs")
	cmd.Env = append(os.Environ(), "STONEAGE_ASSIST_MODULES="+temporary)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("client assist: %v\n%s", err, output)
	}
}

func TestPatchBattleDoneSendsAfterPostBattleCleanup(t *testing.T) {
	main := []byte(`        finish: (end) => {
          battle = null;
          if ((settings.autoBattle || quick) && loadAi(selfStatus?.name ?? "").meat) {
            for (const it of inventory.items) if (it.slot >= 9 && it.image >= 24000 && it.image <= 24044) app.net?.send({ t: "ItemDrop", slot: it.slot });
          }
          if (!quick) app.go(back);
` + finishReport + `
      }, m);`)
	got := string(patchBattleDone(main))
	assertBattleEndOrder(t, got)
	other := []byte("export const ready = true;")
	if string(patchBattleDone(other)) != string(other) {
		t.Fatal("a client without the finish hook must be served unchanged")
	}
}

func TestAutoMeatCleanup(t *testing.T) {
	script := `
const assert = require("node:assert/strict");
const MOVE = [[-1,1],[-1,0],[-1,-1],[0,-1],[1,-1],[1,0],[1,1],[0,1]];
const field = { self:{x:1,y:1}, width:3, height:3, walk:Array(9).fill(2), actors:new Map() };
const inventory = {items:[{slot:8,image:24000},{slot:9,image:24045},
  ...Array.from({length:44}, (_,i)=>({slot:i+10,image:24044}))]};
function cleanup() {
  const sent = [];
  const app = {net:{send:m=>sent.push(m.slot)}};
  ` + autoMeatCleanup + `
  return sent;
}
assert.deepEqual(cleanup(), [10,11,12,13,14,15,16,17]);
MOVE.forEach(([dx,dy],i)=>field.actors.set(i,{x:1+dx,y:1+dy,kind:i%2?"gold":"item"}));
assert.deepEqual(cleanup(), []);
field.actors.clear();
field.walk = [0,1,1,2,2,3,1,1,1];
field.actors.set(0,{x:0,y:1,kind:"pet"});
assert.deepEqual(cleanup(), [10,11]);
field.self = {x:0,y:0};
assert.deepEqual(cleanup(), [10,11]);
field.self = null;
assert.deepEqual(cleanup(), []);
`
	if out, err := exec.Command("node", "-e", script).CombinedOutput(); err != nil {
		t.Fatalf("auto meat: %v\\n%s", err, out)
	}
}
