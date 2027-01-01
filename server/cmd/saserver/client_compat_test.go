package main

import (
	"encoding/json"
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

func TestClientCompatibilityTrioMarkedWindowEscape(t *testing.T) {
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
	tmp := t.TempDir()
	args := []string{"client_compat/trio_window.mjs"}
	for _, file := range []string{"main.js", "ui.js"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/"+file, nil))
		if res.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", file, res.Code)
		}
		path := filepath.Join(tmp, file)
		if err := os.WriteFile(path, res.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, path)
	}
	if output, err := exec.Command(node, args...).CombinedOutput(); err != nil {
		t.Fatalf("served trio window: %v\n%s", err, output)
	} else {
		t.Logf("served trio window:\n%s", output)
	}
}

// An optional shipped-only anchor must never remove the shared main overlay.
func TestClientCompatibilityTrioEscapeAnchorMismatchKeepsMain(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	src, err := os.ReadFile(filepath.Join(dir, "dist", "main.js"))
	if err != nil {
		t.Fatal(err)
	}
	const anchor = `function drawWideWindow(win              ) {`
	if strings.Count(string(src), anchor) != 1 {
		t.Fatal("expected one shipped trio escape anchor")
	}
	for _, tc := range []struct{ name, main string }{
		{"missing", strings.Replace(string(src), anchor, `function drawWideWindow(win) {`, 1)},
		{"ambiguous", string(src) + "\n// " + anchor + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := fstest.MapFS{"dist/main.js": {Data: []byte(tc.main)}}
			res := httptest.NewRecorder()
			clientFieldCompatibility(http.FileServerFS(files), files).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/main.js", nil))
			body := res.Body.String()
			if res.Code != http.StatusOK || !strings.Contains(body, "function saProgress(now)") {
				t.Fatalf("GET /dist/main.js: status %d, shared day phase patch was lost", res.Code)
			}
			if strings.Contains(body, "win.cancelOnClose === true") {
				t.Fatal("optional Esc patch was applied to a nonmatching client")
			}
		})
	}
}

func TestClientCompatibilityPatchesShippedTransportAndDayPhase(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	testClientTransportAndDayPhase(t, dir, false)
}

func TestClientOnDemandAssets(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/assets.js", nil))
	if !strings.Contains(res.Body.String(), `location.hostname.endsWith(".cpolar.cn")`) {
		t.Fatal("missing on-demand loading for cpolar")
	}
	assetFile := filepath.Join(t.TempDir(), "assets.mjs")
	if err := os.WriteFile(assetFile, res.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--input-type=module", "-e", `
import assert from "node:assert/strict";
import {pathToFileURL} from "node:url";
const {Assets} = await import(pathToFileURL(process.argv[1]).href + "?v=1234567890abcdef");
globalThis.location = new URL("https://test.cpolar.cn/");
globalThis.setTimeout = fn => queueMicrotask(fn);
const attempts = new Map();
globalThis.fetch = async url => {
  const n = (attempts.get(url) || 0) + 1;
  attempts.set(url, n);
  if (url.endsWith("manifest.json")) return Response.json({chunkShift:12, pageFormat:"webp"}, {headers:{"X-Atlas-Revision":"a".repeat(32)}});
  if (url.endsWith("tiles.json")) return Response.json({tiles:[]});
  if (url.endsWith("/100502.json")) return new Response(null, {status:404});
  if (n === 1) throw new Error("interrupted");
  if (url.endsWith("/0000.json")) return Response.json({img:[[0,4]]});
  if (url.endsWith("100000.json")) return Response.json({pages:[]});
  return new Response("{}", {status:503});
};
let textures = 0;
const assets = new Assets("/assets/", {
  setPalette() {},
  async loadTexture(url) {
    if (url.endsWith("palettes.png")) return {};
    if (++textures === 1) throw new Error("interrupted");
    return {w:1,h:1};
  }
});
await assets.init();
assert.equal(attempts.has("/assets/index.bin.gz"), false);
assets.image(0);
assets.anim(100000);
assets.page(0,4);
await new Promise(setImmediate);
assert.equal(assets.image(0).page, 4);
assert.deepEqual(assets.anim(100000).pages, []);
assert.equal(assets.page(0,4).w, 1);
assert.equal(textures, 2);
let link;
globalThis.document = {getElementById:()=>link, createElement:()=>({style:{}}), body:{append:a=>link=a}};
assets.anim(100502);
await new Promise(setImmediate);
assert.equal(attempts.get("/assets/anim/100502.json"), 1);
assert.equal(link, undefined);
assets.anim(999);
await new Promise(setImmediate);
assert.equal(attempts.get("/assets/anim/999.json"), 3);
assert.equal(new URL(link.href).searchParams.get("index"), "full");
assert.equal(assets.pending, 0);

// The same page can be requested first by the UI, then by a visible tile.
const started = [], finish = [];
assets.renderer.loadTexture = url => new Promise(resolve => {
  started.push(url);
  finish.push(() => resolve({w:1,h:1}));
});
for (const n of [5,6,7,8,9]) assets.page(0,n);
assets.mapPriority = 1;
assets.page(0,8);
assets.mapPriority = 0;
assets.page(0,9);
assets.mapPriority = undefined;
await new Promise(setImmediate);
assert.deepEqual(started, [9,8,5].map(n => "/assets/pages/i8/0000" + n + ".webp?atlas=" + "a".repeat(32)));
finish.splice(0).forEach(done => done());
await new Promise(setImmediate);
assert.equal(started.length, 5);
finish.splice(0).forEach(done => done());
await new Promise(setImmediate);
assert.equal(assets.pending, 0);
`, assetFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("on-demand resources: %v: %s", err, out)
	}
}

// A page of character art that failed once stayed blank until the player
// refreshed: only the name was drawn (#2778).
func TestClientAtlasPageRetry(t *testing.T) {
	forEachClientEntry(t, testClientAtlasPageRetry)
}

func testClientAtlasPageRetry(t *testing.T, node, dir string) {
	files := os.DirFS(dir)
	res := httptest.NewRecorder()
	clientFieldCompatibility(http.FileServerFS(files), files).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/assets.js", nil))
	assetFile := filepath.Join(t.TempDir(), "assets.mjs")
	if err := os.WriteFile(assetFile, res.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--input-type=module", "-e", `
import assert from "node:assert/strict";
import {pathToFileURL} from "node:url";
const {Assets} = await import(pathToFileURL(process.argv[1]).href + "?v=1234567890abcdef");
let now = 0, timers = [];
globalThis.setTimeout = (fn, ms = 0) => { timers.push({at: now + ms, fn}); };
const settle = () => new Promise(setImmediate);
const pass = async ms => {
  now += ms;
  const due = timers.filter(t => t.at <= now);
  timers = timers.filter(t => t.at > now);
  due.forEach(t => t.fn());
  await settle();
};
console.warn = () => {};
const requests = new Map(), broken = new Set(), dropped = [];
const assets = new Assets("/assets/", {
  deleteTexture: t => dropped.push(t),
  async loadTexture(url) {
    const page = Number(url.match(/(\d+)\.png/)[1]);
    requests.set(page, (requests.get(page) ?? 0) + 1);
    if (broken.has(page)) throw new Error("interrupted");
    return {w:1, h:1, indexed:true};
  }
});
assets.manifest = {pageFormat:"png"};
const draw = async n => { for (let i = 0; i < 5; i++) { assets.page(0, n); await settle(); } return assets.page(0, n); };

// One failure: no request per frame, then the art comes back by itself.
broken.add(311);
assert.equal(await draw(311), null);
assert.equal(requests.get(311), 1);
broken.delete(311);
await pass(1999);
assert.equal(await draw(311), null);
assert.equal(requests.get(311), 1);
await pass(1);
assert.equal((await draw(311))?.w, 1, "page stays blank after one failed request");
assert.equal(requests.get(311), 2);

// A healthy page is still requested once.
assert.equal((await draw(209)).w, 1);
await pass(120000);
assert.equal((await draw(209)).w, 1);
assert.equal(requests.get(209), 1);

// A page that keeps failing backs off: 2, 4, 8, 16, 32, then every 60 seconds.
broken.add(404);
await draw(404);
for (const [i, wait] of [2000, 4000, 8000, 16000, 32000, 60000, 60000].entries()) {
  await pass(wait - 1);
  await draw(404);
  assert.equal(requests.get(404), i + 1);
  await pass(1);
  await draw(404);
  assert.equal(requests.get(404), i + 2);
}
// Nobody draws it any more: no request.
await pass(60000);
await pass(60000);
assert.equal(requests.get(404), 8);

// A slot that was replaced while waiting is left alone.
broken.add(500);
await draw(500);
const other = {tex:{w:7, h:1}, used:0, core:false};
assets.pages.set("0/500", other);
await pass(60000);
assert.equal(assets.pages.get("0/500"), other);
assert.equal(assets.pending, 0);
assert.deepEqual(dropped, []);
`, assetFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("atlas page retry: %v: %s", err, out)
	}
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
		"/dist/petshop.js":    {`if (esc) { if (this.canned) send("-1"); this.close(); return; }`},
		"/dist/main.js":       {"petshop.js?v=" + version, `app.net?.send({ t: "BattleDone", seq: end?.seq ?? 0 });`, "app.net.send({ t: \"CharEnter\", id });\n    app.net.send({ t: \"BattleDoneSupport\" });", "dayClock: () => {", "Math.ceil((next - hour) * SA_DAY / 1024)", "field.js?v=" + version, "fieldpanel.js?v=" + version, "ui.js?v=" + overlayVersion, "assets.js?v=" + version, "renderer.js?v=" + version, "ui.drawModalLayer(drawModal)", "map.rects = this.menus.rects", "map.boxes.push("},
		"/dist/menus.js":      {"pets.js?v=" + version, "host.petState(s, st)", "host.petRide(s)", "trade.js?v=" + overlayVersion, "items.js?v=" + version},
		"/dist/pets.js":       {"this.open = true; this.page = 0;", "this.host.setState(", "x: 280"},
		"/dist/items.js":      {"ui.dragImage(h.image)"},
		"/dist/renderer.js":   {"this.dragCache = { quad:"},
		"/dist/assets.js":     {"this.renderer.dragIcon(q)"},
		"/dist/ui.js":         {"clipOutside(ctx, map.rects)", "this.assets.dragIcon(q)"},
		"/dist/trade.js":      {"const bg = ui.quads[first]"},
		"/dist/fieldpanel.js": {"h.party(!inParty)", `"正午", "傍晚", "夜间", "早晨"`, "RX + 81, 5, RX + 131, 37", "leftPanelWidth = 204"},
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
		for _, obsolete := range []string{"PetDepotReq", "PetAutoSwap", "requestDepot", "PetManage", "this.manage.frame", "this.ext.x = 540"} {
			if strings.Contains(res.Body.String(), obsolete) {
				t.Errorf("GET %s: obsolete pet panel code %q", path, obsolete)
			}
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
	// Even if the overlay fails, existing on-demand asset patches must survive.
	for name, want := range map[string]string{"assets": "this.lazy = ", "renderer": "fetch(url, {signal})"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/dist/"+name+".js", nil))
		if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), want) || strings.Contains(r.Body.String(), "dragIcon(") {
			t.Errorf("%s: fallback lost asset compatibility or retained drag code", name)
		}
	}
	for _, name := range []string{"ui", "screens"} {
		path := "dist/" + name + ".js"
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/"+path, nil))
		if r.Code != http.StatusOK || r.Body.String() != string(files[path].Data) {
			t.Errorf("%s: partially applied overlay", name)
		}
	}
}

func TestClientSTWReferenceData(t *testing.T) {
	var index struct {
		Places  [][]any
		Phrases [][]string
	}
	if err := json.Unmarshal(clientStwPlaces, &index); err != nil {
		t.Fatal(err)
	}
	if len(index.Places) != 1189 || len(index.Phrases) != 56 {
		t.Fatal("incomplete classic map or phrase index")
	}
	for _, p := range index.Places {
		if len(p) != 4 || p[3] == "" {
			t.Fatal("invalid STW map entry")
		}
		for _, raw := range p[:3] {
			v, ok := raw.(float64)
			if !ok || v < 0 || v != float64(int(v)) {
				t.Fatal("invalid STW map coordinate")
			}
		}
	}
	for _, phrase := range index.Phrases {
		if len(phrase) != 2 || phrase[1] == "" || strings.ContainsAny(phrase[1], "\r\n") {
			t.Fatal("invalid STW phrase")
		}
	}
	var lore [][]json.RawMessage
	if err := json.Unmarshal(clientStwLore, &lore); err != nil {
		t.Fatal(err)
	}
	groups := map[string]bool{}
	var sheets int
	var hero, wuli bool
	external := regexp.MustCompile(`(?i)https?://|www[.]|[<>@]|[QＱ]{2}|联络|联系我|电话|邮箱|手机号码`)
	for _, row := range lore {
		var path []string
		var text string
		if len(row) != 2 || json.Unmarshal(row[0], &path) != nil || len(path) < 2 ||
			json.Unmarshal(row[1], &text) != nil || text == "" || external.MatchString(text+strings.Join(path, "/")) {
			t.Fatal("invalid STW reference entry")
		}
		groups[path[0]] = true
		if strings.Contains(text, "┃") {
			sheets++
		}
		if path[len(path)-1] == "乌力系" {
			wuli = strings.Contains(text, "┃宠物名称│项目│体力│攻击│防御│敏捷┃") &&
				strings.Contains(text, "┃001│参考成长率│１０．２０７│１．４６６│１．４１４│１．５１７┃")
		}
		if strings.HasSuffix(path[len(path)-1], "前传(红暴)") {
			hero = strings.Contains(text, "【前往英雄岛】") && strings.Contains(text, "【找寻孙女】") && strings.Contains(text, "【红暴之谜】")
		}
	}
	if sheets != 66 || !wuli || !hero {
		t.Fatalf("STW table or chapter structure missing: sheets=%d, stats=%v, chapters=%v", sheets, wuli, hero)
	}
	if len(lore) != 396 || len(groups) != 16 {
		t.Fatal("incomplete STW library")
	}
}

func TestClientSTWFont(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	for _, f := range []struct{ name, mime, marker string }{
		{"assist.css", "text/css", "url(./stw-song.woff2)"},
		{"stw-song.woff2", "font/woff2", "wOF2"},
		{"stw_places.json", "application/json", "玛丽娜丝渔村"},
		{"stw_lore.json", "application/json", "乌力系"},
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/"+f.name, nil))
		if res.Code != http.StatusOK || !strings.HasPrefix(res.Header().Get("Content-Type"), f.mime) ||
			!strings.Contains(res.Body.String(), f.marker) {
			t.Errorf("missing STW resource %s, status %d", f.name, res.Code)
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
	cmd := exec.Command(node, "--test", "client_compat/assist.test.mjs", "client_compat/assist_help.test.mjs",
		"client_compat/stw_battle.test.mjs", "client_compat/stw_settings.test.mjs",
		"client_compat/stw_training.test.mjs",
		"client_compat/stw_targets.test.mjs", "client_compat/stw_stats.test.mjs",
		"client_compat/stw_profiles.test.mjs", "client_compat/stw_advice.test.mjs",
		"client_compat/stw_watch.test.mjs", "client_compat/stw_care.test.mjs", "client_compat/stw_team.test.mjs",
		"client_compat/stw_quiz.test.mjs", "client_compat/stw_chat.test.mjs")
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

func TestClientMarefiaNecklace(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	files := os.DirFS(dir)
	h := clientFieldCompatibility(http.FileServerFS(files), files)
	for path, need := range map[string][]string{
		"main.js":  {"itemUse: useFieldItem,", "useFieldItem(slot, target, guard, true)", string(clientNecklace)},
		"items.js": {"this.pendingItem = it;", "current.guard === this.pendingItem.guard"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/dist/"+path, nil))
		for _, s := range need {
			if strings.Count(rec.Body.String(), s) != 1 {
				t.Fatalf("%s missing necklace checks", path)
			}
		}
	}
	cmd := exec.Command("node", "-e", string(clientNecklace)+`
const assert = require("node:assert/strict");
const sent = [], warnings = [];
let answer;
const app = {net:{send: m=>sent.push(m)},confirm:(m,f)=>{warnings.push(m);answer=f},message:m=>warnings.push(m)};
const item={slot:53,guard:"g",necklaceId:"i",pile:1,necklace:[0,2,0,0]};
const inventory={items:[item]};
const pet={slot:2,level:73,marefia:true,ext:{alloc:[50,48,50,50]},feedGuard:"p"};
const pets={pets:[pet]};
useFieldItem(53,3);
assert.equal(sent.pop().guard,"g:i:1:p");
for(const [level,match,mods] of [[74,true,[2,2,0,0]],[73,false,[2,2,0,0]],[73,true,[2,0,0,0]],[73,true,[-1,2,0,0]],[73,true,[2,2,0,0]]]){
  pet.level=level;pet.marefia=match;item.necklace=mods;answer=null;
  useFieldItem(53,3);answer(false);assert.equal(sent.length,0);
}
useFieldItem(53,3);pet.feedGuard="new";answer(true);assert.equal(sent.length,0);
useFieldItem(53,3);item.guard="new";answer(true);assert.equal(sent.length,0);
useFieldItem(53,3);item.necklaceId="j";answer(true);assert.equal(sent.length,0);
useFieldItem(53,0);answer(true);assert.equal(sent.pop().guard,"new:j:1:self");
let asked=false;
globalThis.window={confirm:()=>{asked=true;return false}};
useFieldItem(53,3,"new",true);assert(asked);assert.equal(sent.length,0);
useFieldItem(53,3,"new:meat:j:1",true);assert.equal(sent.length,0);
delete item.necklace;
for(const guard of ["new:meat:j:1","new:mp:3:j","new:egg:1:2:p","new"]){
  useFieldItem(53,0,guard,true);
  assert.deepEqual(sent.splice(0),[{t:"ItemUse",slot:53,target:0,guard}]);
}
for(const guard of ["old:meat:j:1","ne:meat:j:1","newer","meat:new"]) useFieldItem(53,0,guard,true);
useFieldItem(52,0,"new:meat:j:1",true);
assert.deepEqual(sent,[]);
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestVersionedAtlas(t *testing.T) {
	files := fstest.MapFS{
		"pages/i8/00001.webp": {Data: []byte("image")},
		"manifest.json":       {Data: []byte("{}")},
	}
	rev := atlasRevision(files)
	if len(rev) != 32 {
		t.Fatal("missing atlas version")
	}
	files["other.js"] = &fstest.MapFile{Data: []byte("unrelated update")}
	if atlasRevision(files) != rev {
		t.Fatal("unrelated change invalidated cache")
	}
	h := cacheAtlas(files, http.StripPrefix("/assets/", http.FileServerFS(files)))
	for _, tc := range []struct {
		path  string
		cache bool
	}{
		{"/assets/pages/i8/00001.webp?atlas=" + rev, true},
		{"/assets/pages/i8/00001.webp", false},
		{"/assets/pages/i8/00001.webp?atlas=" + strings.Repeat("0", 32), false},
		{"/assets/pages/i8/00002.webp?atlas=" + rev, false},
		{"/assets/manifest.json", false},
	} {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if (res.Header().Get("Cache-Control") == "public, max-age=2592000, immutable") != tc.cache {
			t.Errorf("unexpected cache policy for %s", tc.path)
		}
		if tc.path == "/assets/manifest.json" && (res.Header().Get("X-Atlas-Revision") != rev || res.Header().Get("Cache-Control") != "no-store") {
			t.Error("manifest missing fresh revision")
		}
	}
	files["pages/i8/00001.webp"].Data = []byte("other")
	if next := atlasRevision(files); next == rev || next == "" {
		t.Fatal("changed image must invalidate cache")
	}
	if atlasRevision(fstest.MapFS{}) != "" {
		t.Fatal("missing atlas should disable long caching")
	}
}
