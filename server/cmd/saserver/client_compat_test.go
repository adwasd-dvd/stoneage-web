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
	testClientTransportAndDayPhase(t, dir, false)
}

func testClientTransportAndDayPhase(t *testing.T, dir string, generated bool) {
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
	// Source builds already have the overlay and retain their build stamp.
	overlayVersion := version
	if generated {
		overlayVersion = string(original[1])
	}
	// Follow all UI importers, including otherwise unpatched screens.
	paths, err := filepath.Glob(filepath.Join(dir, "dist", "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), "./ui.js?") {
			continue
		}
		r := httptest.NewRecorder()
		module := filepath.Base(path)
		if module == "field.js" {
			module = "field-upstream.js" // field.js serves the compatibility wrapper.
		}
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/dist/"+module, nil))
		if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "./ui.js?v="+overlayVersion+`"`) {
			t.Errorf("%s does not share main's UI module", filepath.Base(path))
		}
	}
	for path, want := range map[string][]string{
		"/dist/main.js":       {`app.net?.send({ t: "BattleDone", seq: end?.seq ?? 0 });`, "app.net.send({ t: \"CharEnter\", id });\n    app.net.send({ t: \"BattleDoneSupport\" });", "dayClock: () => {", "Math.ceil((next - hour) * SA_DAY / 1024)", "field.js?v=" + version, "fieldpanel.js?v=" + version, "ui.js?v=" + overlayVersion, "assets.js?v=" + overlayVersion, "renderer.js?v=" + overlayVersion, "ui.drawModalLayer(drawModal)", "map.rects = this.menus.rects", "map.boxes.push("},
		"/dist/menus.js":      {"trade.js?v=" + overlayVersion, "items.js?v=" + version},
		"/dist/items.js":      {"ui.dragImage(h.image)"},
		"/dist/renderer.js":   {"this.dragCache = { quad:"},
		"/dist/assets.js":     {"this.renderer.dragIcon(q)"},
		"/dist/ui.js":         {"clipOutside(ctx, map.rects)", "this.assets.dragIcon(q)"},
		"/dist/trade.js":      {"const bg = ui.quads[first]"},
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
		if path == "/dist/ui.js" && !regexp.MustCompile(`drawModalLayer\(draw\s*\)`).Match(res.Body.Bytes()) {
			t.Error("missing modal layer method")
		}
		for _, snippet := range want {
			if !strings.Contains(res.Body.String(), snippet) {
				t.Errorf("GET %s: missing %q", path, snippet)
			}
		}
	}
}

func TestClientOverlayFallsBackTogether(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	files := fstest.MapFS{}
	for _, name := range []string{"main", "items", "assets", "ui", "renderer", "trade", "screens"} {
		path := "dist/" + name + ".js"
		data, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			t.Fatal(err)
		}
		files[path] = &fstest.MapFile{Data: data}
	}
	// A changed trade window must not leave main or items calling new UI methods.
	files["dist/trade.js"].Data = []byte("export class TradeWindow {}")
	h := clientFieldCompatibility(http.FileServerFS(files), files)
	for name, want := range map[string]string{
		"main": "\n  drawModal();", "items": "ui.image(h.image, ui.mouse.x, ui.mouse.y);",
		"trade": "export class TradeWindow {}",
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/dist/"+name+".js", nil))
		if name == "main" && !strings.Contains(r.Body.String(), "./ui.js?v=mw9rd6qz") {
			t.Error("fallback split UI module")
		}
		if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), want) {
			t.Errorf("%s: missing original %q", name, want)
		}
	}
	for _, name := range []string{"ui", "renderer", "assets", "screens"} {
		path := "dist/" + name + ".js"
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/"+path, nil))
		if r.Code != http.StatusOK || r.Body.String() != string(files[path].Data) {
			t.Errorf("%s: partially applied overlay", name)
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
	for _, name := range []string{"assist", "assist_help", "aismart", "main", "battle", "battle_recovery", "ui", "assets", "renderer", "trade", "items"} {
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
