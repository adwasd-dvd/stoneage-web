package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"regexp"
	"time"
)

//go:embed client_compat/field.js
var clientFieldFix []byte

var clientModuleURL = regexp.MustCompile(`(main\.js|menus\.js|field\.js|fieldpanel\.js|field-upstream\.js|profession_battle\.js|battle\.js|aismart\.js|assist\.js|assist_help\.js|assist\.css|battle_recovery\.js)(\?v=[A-Za-z0-9]+)?(["'])`)

// Keep the shipped client assets intact and serve the field compatibility changes from the server.
func clientFieldCompatibility(files http.Handler, client fs.FS) http.Handler {
	main := patchClientScript(client, "dist/main.js",
		`  enterGame(id) {
    if (!app.net) return;
    field = new Field(assets, app.net);`, `  enterGame(id) {
    if (!app.net) return;
    clearParty();
    field = new Field(assets, app.net);`,
		`      party[m.slot] = m.used ? m : null;
      if (!m.used && party.filter((p) => p).length <= 1) clearParty(); // 空位时才算剩几个人（kubun == 0）`, `      if (m.slot === 0 && !m.used) {
        clearParty();
        return;
      }
      party[m.slot] = m.used ? m : null;
      if (!m.used && party.filter((p) => p).length <= 1) clearParty();`,
		`function partyActive()          { return party.some((p) => p !== null); }`, `function partyActive() {
  const self = field?.self?.id;
  return self !== undefined && party[0] !== null && party.some((p) => p?.id === self) && party.some((p) => p && p.id !== self);
}`,
		`battleBgm(m.pvp || m.event, field.floor, fieldBgm)`,
		`battleBgm(m.battleMode === 1 ? false : m.battleMode === 2 || m.battleMode === 6 || m.pvp || m.event, field.floor, fieldBgm)`,
		`  const secs = serverTimeAt.server + (now - serverTimeAt.local) / 1000 - SA_ERA;
  return Math.floor(((secs % SA_DAY) + SA_DAY) % SA_DAY * 1024 / SA_DAY);`, `  return Math.floor(saProgress(now));
}
function saProgress(now) {
  const secs = serverTimeAt.server + (now - serverTimeAt.local) / 1000 - SA_ERA;
  return ((secs % SA_DAY) + SA_DAY) % SA_DAY * 1024 / SA_DAY;`,
		`ui, floor: () => field?.floor ?? -1,`, `ui, floor: () => field?.floor ?? -1,
    dayClock: () => {
      const hour = saProgress(performance.now());
      const whole = Math.floor(hour);
      const phase = timeZone(whole);
      const next = [whole <= 200 ? 201 : 1225, 301, 701, 931][phase];
      const seconds = Math.ceil((next - hour) * SA_DAY / 1024);
      return { phase, seconds };
    },`,
		`    else if (hov && hov.kind === "player") ui.bottomLine`, `    else if (hov?.transport) ui.bottomLine = hov.name + " · 停站时可点击上车，乘客喊 go 可发车。";
    else if (hov && hov.kind === "player") ui.bottomLine`)
	panel := patchClientScript(client, "dist/fieldpanel.js",
		`    ui.image(CG.LEFT, 148 + 17, 27);
    rects.push([0, 0, 328, 54]);`, `    const leftPanelWidth = 204, endCapWidth = 12;
    const leftPanelIndex = ui.quads.length;
    ui.image(CG.LEFT, 148 + 17, 27);
    const leftPanel = ui.quads[leftPanelIndex];
    if (leftPanel && leftPanel.w > leftPanelWidth) {
      const bodyWidth = leftPanelWidth - endCapWidth;
      ui.quads.push({ ...leftPanel, x: leftPanel.x + bodyWidth, u: leftPanel.u + leftPanel.w - endCapWidth, w: endCapWidth });
      leftPanel.w = bodyWidth;
    }
    rects.push([0, 0, leftPanelWidth, 54]);`,
		`    if (btn(CG.PARTY, 52, 28, "fp-party") && partyOk) {
      if (h.inParty()) { if (this.canSend()) h.party(false); }
      else { const f = h.front(); if (f && !f.battle && this.canSend()) h.party(true); }
    }
    tip("fp-party", partyOk ? "加入队伍。" : "不能加入队伍。");`, `    const inParty = h.inParty();
    if (btn(CG.PARTY, 52, 28, "fp-party") && (inParty || partyOk) && this.canSend()) h.party(!inParty);
    tip("fp-party", inParty ? "离开队伍。" : partyOk ? "面向对方，点击加入队伍。" : "这里不能加入队伍。");`,
		`    ui.image(CG.RIGHT_BACK, RX + 68, 32);`, `    const clock = h.dayClock?.();
    if (clock) {
      const labels = ["白昼", "日落", "夜晚", "日出"];
      const colors = [FONT.YELLOW, "#ffbb86", FONT.BLUE2, "#ffdb9c"];
      const label = labels[clock.phase];
      const time = String(Math.floor(clock.seconds / 60)).padStart(2, "0") + ":" + String(clock.seconds % 60).padStart(2, "0");
      ui.box(RX + 81, 5, RX + 131, 37, "#162539", true);
      ui.text(RX + 94, 7, label, colors[clock.phase], undefined, 12);
      ui.text(RX + 91, 22, time, FONT.WHITE, undefined, 12);
      if (ui.hitBox(RX + 81, 5, RX + 131, 37, "fp-day-phase", false)) {
        ui.bottomLine = label + " · 距" + labels[(clock.phase + 1) % labels.length] + "还有 " + time;
      }
    } else {
      ui.image(CG.RIGHT_BACK, RX + 68, 32);
    }`)
	battle := patchClientScript(client, "dist/battle.js",
		`    this.menuAt = 0; this.selecting = false; this.turns++;`,
		`    this.menuAt = 0; this.petMenuAt = 0; this.selecting = false; this.turns++;`,
		`      // 自己倒下：没有人的指令，宠物也不下指令（BattleMenuProc 送 "W|FF|FF"）
      this.sent = true;
      if (!this.petSent) this.sendPet(-1, -1);`,
		`      // 人物倒下只跳过人物指令，仍然等待存活战宠的指令。
      this.sent = true;
      if (!this.petSent) {
        if (this.quick || this.host.auto()) this.autoCommand();
        else this.openPetMenu(now, this.myPet());
      }`,
		`    this.petMenuAt = this.vnow;
    const s = pet.info.skills.find((x) => x.slot === this.petSkill);`,
		`    this.openPetMenu(this.vnow, pet);
  }

  openPetMenu(now, pet) {
    this.petMenuAt = now;
    const s = pet.info.skills.find((x) => x.slot === this.petSkill);`)
	smart := patchClientScript(client, "dist/aismart.js",
		`  if (!meF || meF.hp <= 0) { out.kind = "skip"; return out; }`,
		`  if (!meF) { out.kind = "skip"; return out; }
  const onlyPet = meF.hp <= 0;
  if (onlyPet) out.kind = "skip";`,
		`  if (enemies.length === 0) { out.kind = "attack"; return out; }`,
		`  if (enemies.length === 0) {
    if (!onlyPet) out.kind = "attack";
    return out;
  }`,
		`  let done = false;`, `  let done = onlyPet;`,
		`const captureTarget = s.capture && c.capturePlace ?`, `const captureTarget = !onlyPet && s.capture && c.capturePlace ?`)
	main = patchBattleReport(main)
	main = patchBattleDone(main)
	main, battle, smart = patchFieldAssist(main, battle, smart)
	battle = patchQuickReplay(battle)
	menus := patchClientScript(client, "dist/menus.js",
		`"    战斗设定  ", "sys-ai")) { this.systemOpen = false; this.ai.show(this.host.status?.name ?? ""); }`,
		`"    辅助设置  ", "sys-ai")) { this.systemOpen = false; this.host.assistSettings(); }`,
		`export function saveSettings() {`, `if (settings.quickBattle && settings.autoBattle) setBattleMode("quick");
export function getBattleMode() {
  return settings.quickBattle ? "quick" : settings.autoBattle ? "auto" : "manual";
}
export function setBattleMode(mode) {
  settings.autoBattle = mode === "auto";
  settings.quickBattle = mode === "quick";
  saveSettings();
}
export function saveSettings() {`,
		`settings.autoBattle = !settings.autoBattle;`, `setBattleMode(getBattleMode() === "auto" ? "manual" : "auto");`,
		`settings.quickBattle = !settings.quickBattle;`, `setBattleMode(getBattleMode() === "quick" ? "manual" : "quick");`)
	main, menus = patchProfessionField(main, menus)
	battle = patchProfessionBattle(battle)
	if joint := patchJointCombo(battle); joint != nil {
		battle = joint
	}
	if capture := patchCaptureShow(battle); capture != nil {
		battle = capture
	}
	main = patchBattleSelectMenus(main)
	index, _ := fs.ReadFile(client, "index.html")
	if bytes.Contains(main, []byte("import { FieldAssist }")) {
		index = bytes.Replace(index, []byte("</head>"),
			[]byte("<link rel=\"stylesheet\" href=\"dist/assist.css\">\n</head>"), 1)
	}
	h := sha256.New()
	for _, body := range [][]byte{index, main, panel, menus, clientFieldFix, battle, smart, clientAssistJS, clientAssistHelpJS, clientAssistCSS, clientBattleRecovery, clientProfessionBattle} {
		h.Write(body)
	}
	version := hex.EncodeToString(h.Sum(nil)[:8])
	stamp := func(body []byte) []byte {
		return clientModuleURL.ReplaceAll(body, []byte("${1}?v="+version+"${3}"))
	}
	scripts := map[string][]byte{
		"/dist/field.js":             stamp(clientFieldFix),
		"/dist/main.js":              stamp(main),
		"/dist/menus.js":             stamp(menus),
		"/dist/fieldpanel.js":        stamp(panel),
		"/dist/battle.js":            stamp(battle),
		"/dist/aismart.js":           stamp(smart),
		"/dist/assist.js":            stamp(clientAssistJS),
		"/dist/assist_help.js":       clientAssistHelpJS,
		"/dist/battle_recovery.js":   clientBattleRecovery,
		"/dist/profession_battle.js": clientProfessionBattle,
	}
	index = stamp(index)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Path == "/" || r.URL.Path == "/index.html") && len(index) != 0 {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
			return
		}
		if script := scripts[r.URL.Path]; script != nil {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(script))
			return
		}
		if r.URL.Path == "/dist/assist.css" {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(clientAssistCSS))
			return
		}
		if r.URL.Path == "/dist/field-upstream.js" {
			r = r.Clone(r.Context())
			r.URL.Path, r.URL.RawPath = "/dist/field.js", ""
		}
		files.ServeHTTP(w, r)
	})
}

func patchClientScript(client fs.FS, name string, changes ...string) []byte {
	src, err := fs.ReadFile(client, name)
	if err != nil {
		return nil
	}
	return replaceClientScript(src, changes...)
}

func replaceClientScript(src []byte, changes ...string) []byte {
	for i := 0; i < len(changes); i += 2 {
		old := []byte(changes[i])
		if bytes.Count(src, old) != 1 {
			return nil // Serve the original if the shipped client no longer matches these changes.
		}
		src = bytes.Replace(src, old, []byte(changes[i+1]), 1)
	}
	return src
}

// Match dropTile(false, "item", "gold") using the visible map. Unknown
// tiles wait for the next battle. The server still decides each placement.
const autoMeatCleanup = `const self = field?.self;
            if (self) {
              const occupied = new Set();
              for (const a of field.actors.values()) {
                if (a.kind === "item" || a.kind === "gold") occupied.add(a.y * field.width + a.x);
              }
              let free = 0;
              for (const [dx, dy] of MOVE) {
                const x = self.x + dx, y = self.y + dy;
                if (x < 0 || y < 0 || x >= field.width || y >= field.height) continue;
                const i = y * field.width + x;
                if (field.walk[i] >= 2 && !occupied.has(i)) free++;
              }
              for (const it of inventory.items) {
                if (!free) break;
                if (it.slot >= 9 && it.image >= 24000 && it.image <= 24044) {
                  app.net?.send({ t: "ItemDrop", slot: it.slot });
                  free--;
                }
              }
            }`

// patchBattleDone sends BattleDone when the client leaves the battle screen,
// like the original client's lssproto_EO_send: after the switch back to the
// field and before the result window and the "得到经验" chat line, as in the
// original (fade-out, EO, then the result). One deliberate difference: the
// original client's AI drops meat after EO, but here the auto-drop requests
// stay before BattleDone so that they reach the server before it may start
// the next fight and would refuse them as busy (#613).
// Server-driven walking and encounters wait for it (world/battle_screen.go).
func patchBattleDone(main []byte) []byte {
	patched := replaceClientScript(main,
		"          if (!quick) app.go(back);\n",
		"          if (!quick) app.go(back);\n"+
			"          app.net?.send({ t: \"BattleDone\", seq: end?.seq ?? 0 }); // EO: after the post-battle cleanup requests, before the result\n")
	if patched == nil {
		return main
	}
	if limited := replaceClientScript(patched,
		`for (const it of inventory.items) if (it.slot >= 9 && it.image >= 24000 && it.image <= 24044) app.net?.send({ t: "ItemDrop", slot: it.slot });`, autoMeatCleanup); limited != nil {
		patched = limited
	}
	// Announce support before the first settlement of this connection.
	if hello := replaceClientScript(patched, `    app.net.send({ t: "CharEnter", id });`,
		`    app.net.send({ t: "CharEnter", id });
    app.net.send({ t: "BattleDoneSupport" });`); hello != nil {
		return hello
	}
	return patched
}
