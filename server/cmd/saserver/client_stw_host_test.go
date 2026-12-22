package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Run the actual host callbacks served to both clients. The field, socket and
// chat input are local doubles, so no settings or messages leave the test.
func TestClientStwHost(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		files := os.DirFS(dir)
		handler := clientFieldCompatibility(http.FileServerFS(files), files)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/main.js", nil))
		src := res.Body.String()
		if res.Code != http.StatusOK || !strings.Contains(src, "settingsChanged: applyMenuSettings,") ||
			!strings.Contains(src, "assistFlagsReady = false;\n    etcFlag = 0;") {
			t.Fatal("missing shared menu callback or character reset")
		}
		battle := httptest.NewRecorder()
		handler.ServeHTTP(battle, httptest.NewRequest(http.MethodGet, "/dist/battle.js", nil))
		if !strings.Contains(src, "assist.reportTacticFallback(reasons)") ||
			!strings.Contains(battle.Body.String(), "this.host.tacticFallback?.(cmd.tacticFallback)") {
			t.Fatal("missing automatic action fallback in the battle report")
		}
		fragment := func(start, end string) string {
			t.Helper()
			i := strings.Index(src, start)
			if i < 0 || !strings.Contains(src[i:], end) {
				t.Fatalf("missing client fragment %q", start)
			}
			return src[i : i+strings.Index(src[i:], end)]
		}
		program := `
const assert = require("node:assert/strict");
const ETC = {PARTY: 1, DUEL: 2, CARD: 8, TRADE: 16}, WebSocket = { OPEN: 1 };
const field = {self: {}}, selfStatus = {}, settings = {mute: false, hideOthers: false, showExp: true};
let battle = null, modal = null, etcFlag = 0, saves = 0, applies = 0, receive;
const saveSettings = () => saves++, applyCursor = () => {}, audio = {apply: () => applies++};
const sent = [], c = {ws: {readyState: 1}, send: m => sent.push(m), on: (_, fn) => receive = fn};
const app = {net: c};
class FieldScreen {
  openChatInput(text) { this.input = {el: {value: text}, focus() {}}; }
}
` + fragment("let screen         =", "const assistChoices") + `
const host = {
` + fragment("  getStwOptions() {", "  loadTactics:") + `
};
assert.equal(host.getStwOptions().chatReady, false);
screen = new FieldScreen();
screen.panel = { canSend: () => true, host: {
` + fragment("    setEtc: (flags) =>", "    setEtcLocal:") + `
}};
` + fragment(`    c.on("Flags",`, "\n    });") + `
    });
for (const k of ["mute", "hideOthers", "showExp"]) {
  const checked = !settings[k];
  assert.ok(host.setStwOption(k, checked));
  assert.ok(host.setStwOption(k, checked));
  assert.equal(host.getStwOptions()[k], checked);
}
assert.equal(saves, 3);
assert.equal(applies, 3);
assert.equal(field.hideOthers, true);
settings.mute = false;
assert.equal(host.getStwOptions().mute, false);
assert.equal(host.setStwOption("party", true), false);
receive({flags: 1024});
assert.equal(host.setStwOption("toString", true), false);
assert.equal(host.setStwOption("trade", "false"), false);
screen.panel.pendingFs = true;
assert.equal(host.setStwOption("trade", true), false);
screen.panel.pendingFs = false;
for (const [name, bit] of [["party",1], ["duel",2], ["trade",16], ["card",8]]) {
  assert.ok(host.setStwOption(name, true));
  assert.equal(host.getStwOptions().flagsReady, false);
  assert.equal(host.getStwOptions()[name], false);
  assert.equal(host.setStwOption(name, true), false);
  assert.deepEqual(sent.shift(), {t:"SetFlags", flags:1024 | bit});
  receive({flags:1024 | bit});
  assert.equal(host.getStwOptions()[name], true);
  assert.ok(host.setStwOption(name, false));
  assert.deepEqual(sent.shift(), {t:"SetFlags", flags:1024});
  receive({flags:1024});
}
for (const invalid of [" ", "换\n行", "日".repeat(121)]) assert.ok(host.fillChatDraft(invalid));
assert.equal(host.fillChatDraft("组队出发"), "");
assert.ok(host.fillChatDraft("不可覆盖"));
assert.equal(screen.input.el.value, "组队出发");
screen.input.el.value = "";
assert.equal(host.fillChatDraft("改用原输入框"), "");
assert.equal(screen.input.el.value, "改用原输入框");
battle = {};
assert.equal(host.getStwOptions().chatReady, false);
assert.equal(host.setStwOption("party", true), false);
battle = null;
app.net = null;
receive({flags:1});
assert.equal(etcFlag, 1024);
assert.equal(host.getStwOptions().flagsReady, false);
assert.deepEqual(sent, []);
`
		if out, err := exec.Command(node, "-e", program).CombinedOutput(); err != nil {
			t.Fatalf("STW host callbacks: %v\n%s", err, out)
		}

		// Exercise the settings module supplied by the compatibility layer,
		// including an old preference that enabled both modes.
		menu := httptest.NewRecorder()
		handler.ServeHTTP(menu, httptest.NewRequest(http.MethodGet, "/dist/menus.js", nil))
		src = menu.Body.String()
		modes := fragment("if (settings.quickBattle && settings.autoBattle)", "export function saveSettings()")
		check := `
const assert = require("node:assert/strict");
const settings = {quickBattle:true, autoBattle:true};
let saves = 0;
function saveSettings() { saves++; }
` + strings.ReplaceAll(modes, "export function ", "function ") + `
assert.equal(getBattleMode(), "quick");
assert.equal(settings.autoBattle, false);
assert.equal(saves, 1);
for (const m of ["manual", "auto", "quick", "manual"]) {
  setBattleMode(m);
  assert.equal(getBattleMode(), m);
  assert.equal(settings.autoBattle, m === "auto");
  assert.equal(settings.quickBattle, m === "quick");
}
assert.equal(saves, 5);
`
		if out, err := exec.Command(node, "-e", check).CombinedOutput(); err != nil {
			t.Fatalf("STW shared battle modes: %v\n%s", err, out)
		}
	})
}
