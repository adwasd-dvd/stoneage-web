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
		"/dist/petshop.js":    {`if (esc) { if (this.canned) send("-1"); this.close(); return; }`},
		"/dist/main.js":       {"petshop.js?v=" + version, `app.net?.send({ t: "BattleDone", seq: end?.seq ?? 0 });`, "app.net.send({ t: \"CharEnter\", id });\n    app.net.send({ t: \"BattleDoneSupport\" });", "dayClock: () => {", "Math.ceil((next - hour) * SA_DAY / 1024)", "field.js?v=" + version, "fieldpanel.js?v=" + version},
		"/dist/menus.js":      {"pets.js?v=" + version, "host.petState(s, st)", "host.petRide(s)"},
		"/dist/pets.js":       {"this.open = true; this.page = 0;", "this.host.setState(", "x: 280"},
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
		for _, obsolete := range []string{"PetDepotReq", "PetAutoSwap", "requestDepot", "PetManage", "this.manage.frame", "this.ext.x = 540"} {
			if strings.Contains(res.Body.String(), obsolete) {
				t.Errorf("GET %s: obsolete pet panel code %q", path, obsolete)
			}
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
