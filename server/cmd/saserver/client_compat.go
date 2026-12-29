package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"time"
)

//go:embed client_compat/material.js
var clientMaterialPanel string

//go:embed client_compat/field.js
var clientFieldFix []byte

//go:embed client_compat/necklace.js
var clientNecklace []byte

//go:embed client_compat/lazy_assets.js
var lazyAssets []byte

var clientModuleURL = regexp.MustCompile(`(main\.js|assets\.js|renderer\.js|pets\.js|petshop\.js|family\.js|items\.js|menus\.js|mail\.js|field\.js|fieldpanel\.js|field-upstream\.js|profession_battle\.js|battle\.js|aismart\.js|aisetting\.js|assist\.js|assist_help\.js|assist\.css|battle_recovery\.js)(\?v=[A-Za-z0-9]+)?(["'])`)

// Keep the original module URLs on fallback. When overlay is enabled,
// stamp the entire set of UI importers, including those without code fixes.
// Otherwise the login screen registers inputs in a different InputBox.live
// from the one main's frame loop lays out.
var overlayModuleURL = regexp.MustCompile(`((?:ui|assets|renderer|trade|actions|aisetting|album|family|gm|mail|pets|petshop|quests|screens|shop|vendor|worldmap)\.js)(\?v=[A-Za-z0-9]+)?(["'])`)

// Keep the shipped client assets intact and serve the field compatibility changes from the server.
func clientFieldCompatibility(files http.Handler, client fs.FS) http.Handler {
	// On the metered tunnel use the shipped client's on-demand image and
	// animation chunks. Leave custom asset roots and other hosts on the bulk index.
	fieldBase := patchClientScript(client, "dist/field.js",
		`this.cacheWait = performance.now() + 800;`, `if (c?.walk === this.walk && c.ver === ver && ver && this.restoredWalk?.has(this.walk)) {
      this.cacheWait = 0;
      this.requestView();
      return;
    }
    this.cacheWait = performance.now() + 800;`,
		`if (r && this.mergeRecord(r, this.tiles, this.objs, this.walk, this.width, this.height))`, `(this.restoredWalk ??= new WeakSet()).add(this.walk);
      if (r && this.mergeRecord(r, this.tiles, this.objs, this.walk, this.width, this.height))`)
	assets := patchClientScript(client, "dist/assets.js",
		`this.manifest = await (await fetch(this.root + "manifest.json")).json();`,
		`const local = this.root === "/assets/";
    const manifest = await fetch(this.root + "manifest.json", local ? {cache:"no-store"} : undefined);
    this.manifest = await manifest.json();
    const revision = local && manifest.headers.get("X-Atlas-Revision");
    this.atlasQuery = revision && /^[0-9a-f]{32}$/.test(revision) ? "?atlas=" + revision : "";`,
		"${this.manifest.pageFormat ?? \"png\"}`;", "${this.manifest.pageFormat ?? \"png\"}` + (this.atlasQuery || \"\");",
		`try { await this.loadIndex(progress); }`, `this.lazy = this.root === "/assets/" && location.hostname.endsWith(".cpolar.cn") &&
      new URLSearchParams(location.search).get("index") !== "full";
    if (this.lazy) { this.queue = new AssetQueue(); return; }
    try { await this.loadIndex(progress); }`,
		"fetch(`${this.root}images/${String(c).padStart(4, \"0\")}.json`).then((r) => r.json())",
		"loadAssetJSON(this, `${this.root}images/${String(c).padStart(4, \"0\")}.json`, c)",
		"fetch(`${this.root}anim/${id}.json`).then((r) => r.json())",
		"loadAssetJSON(this, `${this.root}anim/${id}.json`)",
		`if (chunk === null) return null;`, `if (chunk === null) {
      if (this.mapPriority != null) this.queue.promote(c, this.mapPriority);
      return null;
    }`,
		`if (s) { s.used = this.frameNo;`, `if (s) {
      if (!s.tex && this.mapPriority != null) this.queue.promote(key, this.mapPriority);
      s.used = this.frameNo;`,
		`this.load(this.renderer.loadTexture(this.pageUrl(set, page), set === 0).then`, `this.load(loadAtlas(this, set, page, key).then`)
	if assets != nil {
		assets = append(assets, lazyAssets...)
	}
	renderer := patchClientScript(client, "dist/renderer.js",
		`async loadTexture(url        , indexed         )`, `async loadTexture(url, indexed, signal)`,
		`const res = await fetch(url);`, `const res = await fetch(url, {signal});`)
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
	main = patchWindowClose(main)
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
      // Same words as the timed gates (world.go warpClosedReason).
      const labels = ["正午", "傍晚", "夜间", "早晨"];
      const colors = [FONT.YELLOW, "#ffbb86", FONT.BLUE2, "#ffdb9c"];
      const label = labels[clock.phase];
      const time = String(Math.floor(clock.seconds / 60)).padStart(2, "0") + ":" + String(clock.seconds % 60).padStart(2, "0");
      ui.box(RX + 81, 5, RX + 131, 37, "#162539", true);
      ui.text(RX + 94, 7, label, colors[clock.phase], undefined, 12);
      ui.text(RX + 85, 22, "剩" + time, FONT.WHITE, undefined, 12);
      if (ui.hitBox(RX + 81, 5, RX + 131, 37, "fp-day-phase", false)) {
        ui.bottomLine = "现在是" + label + "（" + ["白昼", "日落", "夜晚", "日出"][clock.phase] + "），距" + labels[(clock.phase + 1) % labels.length] + "还有 " + time;
      }
    } else {
      ui.image(CG.RIGHT_BACK, RX + 68, 32);
    }`)
	// Generated clients already include both halves. Patch the shipped pair together.
	const rideButton = `
    rects.push([207, 5, 283, 37]);
    ui.box(207, 5, 283, 37, "#162539", true);
    ui.text(217, 13, "骑宠查询", FONT.AQUA, undefined, 14);
    if (ui.hitBox(207, 5, 283, 37, "fp-ride-query")) ui.bottomLine = "按人物、骑乘书、庄园和装备查看骑宠资格。";
    if (ui.clicked("fp-ride-query") && !h.walking() && this.canSend()) h.rideQuery();`
	if !bytes.Contains(panel, []byte("fp-ride-query")) && !bytes.Contains(main, []byte("rideQuery:")) {
		withButton := replaceClientScript(panel, `    tip("fp-vendor", "摆摊：面前没人时设定自己的摊位；面向摆摊的人就看他的摊位。");`, `    tip("fp-vendor", "摆摊：面前没人时设定自己的摊位；面向摆摊的人就看他的摊位。");`+rideButton)
		withSend := replaceClientScript(main, `    vendor: () => app.net?.send({ t: "Vendor", cmd: "open", title: "", kinds: [], slots: [], prices: [] }),`, `    vendor: () => app.net?.send({ t: "Vendor", cmd: "open", title: "", kinds: [], slots: [], prices: [] }),
    rideQuery: () => app.net?.send({ t: "RideQuery" }),`)
		if withButton != nil && withSend != nil {
			panel, main = withButton, withSend
		}
	}
	if !bytes.Contains(panel, []byte("fp-leader")) && !bytes.Contains(main, []byte("partyLeader:")) {
		withButton := replaceClientScript(panel, `    if (ui.clicked("fp-ride-query") && !h.walking() && this.canSend()) h.rideQuery();`, `    if (ui.clicked("fp-ride-query") && !h.walking() && this.canSend()) h.rideQuery();
    if (h.inParty()) {
      rects.push([286, 5, 350, 37]);
      ui.box(286, 5, 350, 37, "#162539", true);
      ui.text(297, 13, "换队长", FONT.AQUA, undefined, 14);
      if (ui.hitBox(286, 5, 350, 37, "fp-leader")) ui.bottomLine = "队长可交接并开启原地遇敌。委托居民后再点可收回。";
      if (ui.clicked("fp-leader") && !h.walking() && this.canSend()) h.partyLeader();
    }`)
		withSend := replaceClientScript(main, `    rideQuery: () => app.net?.send({ t: "RideQuery" }),`, `    rideQuery: () => app.net?.send({ t: "RideQuery" }),
    partyLeader: () => app.net?.send({ t: "PartyLeader" }),`)
		if withButton != nil && withSend != nil {
			panel, main = withButton, withSend
		}
	}
	// Read battle.js once: the lists of known clients below vouch for the bytes
	// that get patched, and the file may change between two reads (#2774).
	shipped, err := fs.ReadFile(client, "dist/battle.js")
	if err != nil {
		shipped = nil // not the part that was read before the error
	}
	battle := replaceClientScript(shipped,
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
	// Backport BattleScreen.myPet to the shipped client. Leave the pet roster intact.
	if !bytes.Contains(battle, []byte(`info.skills.some(blocked)`)) {
		battle = replaceClientScript(battle, `    return { a, info };`, `    const wolf = a.f.sprite === 101428 || a.f.sprite === 104109;
    const blocked = (s) => (wolf && s.id === 600) || (a.hp > a.f.maxHp / 2 && s.name === "浴血狂袭");
    if (info.skills.some(blocked)) {
      const skills = info.skills.map(s => blocked(s) ? { ...s, field: FIELD_MAP, target: T_NONE } : s);
      return { a, info: { ...info, skills } };
    }
    return { a, info };`)
	}
	// Source builds already have the three pages. Only adapt the old ten-row menu.
	if bytes.Contains(battle, []byte("list.slice(0, 10).forEach((it, i) => {")) {
		battle = replaceClientScript(battle,
			`import { battleItems }`, `import { battleItems, EQUIP_SLOTS }`,
			`itemMenu = false;      // 道具选单（BattleButtonItem）`, `itemMenu = false;      // 道具选单（BattleButtonItem）
  itemPage = 0;`,
			`    const list = battleItems(this.host.inventory());`, `    const first = EQUIP_SLOTS + this.itemPage * 15;
    const list = battleItems(this.host.inventory()).filter(it => it.slot >= first && it.slot < first + 15);`,
			`    ui.text(x + 20, y + 16, "使用道具：", FONT.YELLOW);
    if (list.length === 0) ui.text(x + 20, y + 44, "没有可以使用的道具。", FONT.WHITE);
    list.slice(0, 10).forEach((it, i) => {`, `    ui.text(x + 20, y + 16, "使用道具", FONT.YELLOW);
    for (let page = 0; page < 3; page++) {
      const active = page === this.itemPage;
      if (ui.text(x + 92 + page * 51, y + 16, "第" + (page + 1) + "页", active ? FONT.AQUA : FONT.WHITE, "bitem-page-" + page)) {
        this.itemPage = page;
      }
    }
    if (list.length === 0) ui.text(x + 20, y + 44, "本页没有可用的道具。", FONT.WHITE);
    list.forEach((it, i) => {`,
			`    if (this.itemMenu) this.itemList();`, `    else if (this.itemMenu) this.itemList();`)
	}

	// v0.2.3 predates the manual item level gates in menu.cpp and battlemenu.cpp.
	items, _ := fs.ReadFile(client, "dist/items.js")
	// Consume pet gear double-clicks in the shipped client as in items.ts.
	if patched := replaceClientScript(items, `this.lastClick = { slot, at: now };`, `this.lastClick = { slot: dbl && it && petEquipSlot(it.type) >= 0 ? -1 : slot, at: now };`); patched != nil {
		items = patched
	}
	if bytes.Contains(items, []byte(`if (it.field === 1) return;`)) {
		items = replaceClientScript(items, `if (it.field === 1) return;`, `if (it.field === 1 || (this.host.trans() === 0 && this.host.level() < it.level)) return;`)
	}
	// Keep v0.2.3 in step with items.ts when 664 is the battle-only AttackCrazed.
	if bytes.Contains(items, []byte(`const kind = MIX_SKILL[sk.id];`)) {
		if patched := replaceClientScript(items,
			`const ITEM_FLAG`, `function mixKind(skill) {
  const kind = MIX_SKILL[skill.id];
  // 8.5 also uses 664 for repair. In this pack it is a battle attack.
  if (kind === MIX.FIX && (skill.field === 1 || (skill.func && skill.func !== "PETSKILL_Fixitem"))) return undefined;
  return kind;
}

const ITEM_FLAG`,
			`ids.includes(s.id)`, `ids.includes(s.id) && mixKind(s) !== undefined`,
			`const kind = MIX_SKILL[sk.id];`, `const kind = mixKind(sk);`); patched != nil {
			items = patched
		}
	}
	// In this world ItemUse on the angel necklace opens the mission action.
	if !bytes.Contains(items, []byte(`    else if (it.id === 2884) ui.bottomLine = it.slot < EQUIP_SLOTS ? "双击卸下信物。" : "双击使用信物，拖到饰品栏装备。";`)) {
		items = bytes.Replace(items, []byte(`    else if (it.equip >= 0 || it.usable) ui.bottomLine = it.usable ? "双击使用。" : "双击装备，也可以拖到装备栏。";`), []byte(`    else if (it.id === 2884) ui.bottomLine = it.slot < EQUIP_SLOTS ? "双击卸下信物。" : "双击使用信物，拖到饰品栏装备。";
    else if (it.equip >= 0 || it.usable) ui.bottomLine = it.usable ? "双击使用。" : "双击装备，也可以拖到装备栏。";`), 1)
	}
	if bytes.Contains(battle, []byte(`if (ui.text(x + 20, y + 44 + i * 22, label, FONT.WHITE,`)) {
		updatedMain := replaceClientScript(main, `        myAtk: () => selfStatus?.atk ?? 10,`, `        itemLevel: () => selfStatus?.trans ? Infinity : selfStatus?.level ?? 1,
        myAtk: () => selfStatus?.atk ?? 10,`)
		updatedBattle := replaceClientScript(battle,
			`if (ui.text(x + 20, y + 44 + i * 22, label, FONT.WHITE,`, `const locked = it.level > this.host.itemLevel();
      if (ui.text(x + 20, y + 44 + i * 22, label, locked ? FONT.RED : FONT.WHITE,`,
			`        this.itemMenu = false; this.lastButton`, `        if (locked) return;
        this.itemMenu = false; this.lastButton`)
		if updatedMain != nil && updatedBattle != nil {
			main, battle = updatedMain, updatedBattle
		}
	}

	// Expose equipment only together with the matching BN replay handler.
	if bytes.Contains(items, []byte(`i.slot >= EQUIP_SLOTS && i.usable && i.field !== 2`)) {
		withEquipment := replaceClientScript(battle,
			`it.slot >= first && it.slot < first + 15);`, `it.slot >= first && it.slot < first + 15 && !(this.pvp && this.itemPage > 0 && it.equip >= 0));`,
			`const label = it.pile > 1 ?`, `const label = it.equip >= 0 ? "装备 " + it.name : it.pile > 1 ?`,
			`      case "vary":`, `      case "equip":
        // BN changes the appearance when this action plays, including in replays.
        steps.push(this.waitStep(350, (now) => {
          if (!e.equipment) return;
          this.showSkill("装备 " + e.skill, now);
          a.f.sprite = e.sprite;
          a.f.fallSprite = e.equipment.fallSprite ?? 0;
          a.f.ranged = !!e.equipment.ranged;
          a.f.maxHp = e.maxHp;
          a.f.maxMp = e.equipment.maxMp ?? 0;
          a.hp = e.hp;
          a.mp = e.actorMp;
        }));
        break;
      case "vary":`)
		if withEquipment != nil {
			battle = withEquipment
			items = bytes.Replace(items, []byte(`i.slot >= EQUIP_SLOTS && i.usable && i.field !== 2`), []byte(`i.slot >= EQUIP_SLOTS && (i.usable || i.equip >= 0) && i.field !== 2`), 1)
		}
	}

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
	// Echo the server's entry on every predicted step. Patch both sites
	// together on v0.2.3 only. Generated clients already do this.
	if patched := replaceClientScript(fieldBase,
		`this.floor = m.floor; this.floorName = m.name;`, `this.moveEpoch = m.moveEpoch;
    this.floor = m.floor; this.floorName = m.name;`,
		`this.net.send({ t: "Move", x: s.x, y: s.y, dir: d });`, `this.net.send({ t: "Move", x: s.x, y: s.y, dir: d, moveEpoch: this.moveEpoch });`); patched != nil {
		fieldBase = patched
	}
	// v0.2.3 predates Field.canStep. Generated clients already check the
	// same edge during input, fallback pathfinding and encounter selection.
	if patched := replaceClientScript(fieldBase,
		`export class Field {`, `export class Field {
  canStep(x, y, nx, ny) {
    return this.canEnter(nx, ny) && (x === nx || y === ny ||
      (this.walk[y * this.width + nx] >= 2 && this.walk[ny * this.width + x] >= 2));
  }`,
		`if (!this.canEnter(nx, ny)) {`, `if (!this.canStep(s.x, s.y, nx, ny)) {`,
		`if (prev.has(nk) || !this.canEnter(nx, ny)) continue;`, `if (prev.has(nk) || !this.canStep(x, y, nx, ny)) continue;`); patched != nil {
		fieldBase = patched
		if encounter := replaceClientScript(main, `if (f.plainWalkable(nx, ny))`, `if (f.plainWalkable(nx, ny) && f.canStep(e.x, e.y, nx, ny))`); encounter != nil {
			main = encounter
		}
	}
	if patched := patchFieldGate(fieldBase); patched != nil {
		fieldBase = patched
	}
	if patched := patchHitOrder(fieldBase); patched != nil {
		fieldBase = patched
	}
	if patched := patchActorDepth(fieldBase); patched != nil {
		fieldBase = patched
	}
	if patched := patchFollowReset(main); patched != nil {
		main = patched
	}
	if patched := patchMessageBox(main); patched != nil {
		main = patched
	}
	if patched := patchSignBoardEnter(main); patched != nil {
		main = patched
	}
	if patched := patchManorTable(main); patched != nil {
		main = patched
	}
	main = patchBattleReport(main)
	main = patchBattleDone(main)
	// Only the shipped wide-window code matches; do not discard shared main patches.
	if markedEscape := replaceClientScript(main,
		`function drawWideWindow(win              ) {`, `function drawWideWindow(win              ) {
  // Marked task confirmations cancel before any same-frame button hit is handled.
  if (win.cancelOnClose === true && keyPressed.has("Escape")) {
    modal = null;
    app.net?.send({ t: "NpcWindowReply", id: win.id, seq: win.seq, button: 0, data: "" });
    return;
  }`); markedEscape != nil {
		main = markedEscape
	}
	battle = patchNeedleRecoil(battle)
	main, battle, smart = patchFieldAssist(main, battle, smart)
	// Only retire the old button and its hit box if the assist was installed.
	// Keep the native sender, send throttle, and the separate party leader control.
	if bytes.Contains(main, []byte("    panel.host.rideQuery();")) {
		panel = bytes.Replace(panel, []byte(rideButton), nil, 1)
	}
	// Suppress only the arrival banner. The mail module still stores the
	// original text and attachment, updates unread state and handles replies.
	mail, _ := fs.ReadFile(client, "dist/mail.js")
	if patched := replaceClientScript(mail,
		`, item        ) {
    const list = this.history.get(index) ?? [];`, `, item, notify = true) {
    const list = this.history.get(index) ?? [];`,
		`    this.host.chat(pet ?`, `    if (notify) this.host.chat(pet ?`); patched != nil {
		mail = patched
	}
	battle = patchQuickReplay(battle)
	// v0.2.3 sends one fighter instead of the row for pet targets 8 and 11.
	aiSetting, _ := fs.ReadFile(client, "dist/aisetting.js")
	if !bytes.Contains(battle, []byte(`this.chooseTarget(M_ONE_ROW,`)) {
		rowBattle := replaceClientScript(battle, `    const ui = this.host.ui, me = this.me, pet = me + 5;`, `    if (type === 8 || type === 11) {
      this.chooseTarget(M_ONE_ROW, false, (row) => this.sendPet(this.petSkill, row), () => {
        this.petSkill = -1; this.petSelecting = false; this.petWnd = true;
      });
      return;
    }
    const ui = this.host.ui, me = this.me, pet = me + 5;`)
		rowSmart := replaceClientScript(smart, `    case 6: return single(false, true);`, `    case 6: return single(false, true);
    case 8: case 11: {
      const slot = single(true, true);
      return slot < 0 ? -1 : [26, 25, 23, 24][Math.floor(slot / 5)];
    }`)
		rowSetting := replaceClientScript(aiSetting, `    case 6: return ["auto", "owner", "enemy"];`, `    case 6: return ["auto", "owner", "enemy"];
    case 8: case 11: return ["enemy", "owner", "self"];`)
		if rowBattle != nil && rowSmart != nil && rowSetting != nil {
			battle, smart, aiSetting = rowBattle, rowSmart, rowSetting
		}
	}
	// v0.2.3 passes a single slot even for whole-side Combined spells.
	if combined := replaceClientScript(battle, `    else if (this.petSelecting && skill) this.petTarget(skill.target);`, `    else if (this.petSelecting && skill) {
      if (skill.func === "PETSKILL_Combined" && [T_ALLMYSIDE, T_ALLOTHERSIDE, T_ALL].includes(skill.target)) {
        this.chooseTarget(skill.target, false, (to) => this.sendPet(this.petSkill, to), () => {
          this.petSkill = -1; this.petSelecting = false; this.petWnd = true;
        });
      } else this.petTarget(skill.target);
    }`); combined != nil {
		battle = combined
	}
	menus := patchClientScript(client, "dist/menus.js",
		`"    战斗设定  ", "sys-ai")) { this.systemOpen = false; this.ai.show(this.host.status?.name ?? ""); }`,
		`this.host.stwPowered() ? "  STW 设置  " : "  STW 已关闭  ", "sys-ai") && this.host.stwPowered()) { this.systemOpen = false; this.host.assistSettings(); }`,
		`自动战斗、快速战斗、自动遇敌，以及人物与宠物每回合的行动。`, `本次登场的 STW 状态已锁定。重新加载页面可重新选择。`,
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
		`settings.autoBattle = !settings.autoBattle;`, `if (!this.host.stwPowered()) return;
    setBattleMode(getBattleMode() === "auto" ? "manual" : "auto");`,
		`settings.quickBattle = !settings.quickBattle;`, `if (!this.host.stwPowered()) return;
    setBattleMode(getBattleMode() === "quick" ? "manual" : "quick");`)
	// The legacy editor also registered frame, modal and Escape handlers.
	// Retire them together only on a client with the STW host installed.
	if bytes.Contains(main, []byte("import { FieldAssist }")) && bytes.Contains(menus, []byte("this.host.assistSettings();")) {
		main, menus = retireClientAIEditor(main, menus)
	}
	// Patch v0.2.3 only. New builds already contain the panel.
	if !bytes.Contains(menus, []byte(`"st-material"`)) {
		if patched := replaceClientScript(menus, `      const dx = wx + 276, dy = wy, th = Math.ceil((st.detail.length * 21 + 50) / 48);
      ui.window(dx, dy, 5, th, "st-detail-wnd");
      this.rects.push([dx, dy, dx + 320, dy + th * 48]);
      ui.text(dx + 18, dy + 16, `+"`"+`${st.name}　LV${st.level}`+"`"+`, FONT.YELLOW);
      st.detail.forEach((l, i) => ui.text(dx + 18, dy + 40 + i * 21, l, i < 4 ? FONT.WHITE : FONT.AQUA));`, clientMaterialPanel); patched != nil {
			menus = patched
		}
	}
	main, menus = patchProfessionField(main, menus)
	battle = patchPetOut(battle)
	if professionClients[professionClientDigest(shipped)] != "" {
		battle = patchProfessionBattle(battle)
	}
	if joint := patchJointCombo(battle); joint != nil {
		battle = joint
	}
	known := jointClientDigest(shipped)
	if jointClients[known] != "" {
		if summon := patchJointSummon(battle); summon != nil {
			battle = summon
		}
	}
	if jointClients[known] != "" || attackClients[known] != "" {
		if attack := patchAttackSummon(battle); attack != nil {
			battle = attack
		}
	}
	if capture := patchCaptureShow(battle); capture != nil {
		battle = capture
	}
	main = patchBattleSelectMenus(main)
	main, items = patchNecklace(main, items)
	family := patchClientScript(client, "dist/family.js",
		`400: "卡鲁它那"`, `400: "卡鲁它那", 700: "伊甸", 708: "塔耳塔", 702: "尼克斯", 705: "弗烈顿", 704: "亚伊欧", 7600: "瑞尔亚斯"`,
		`W = 5, H = 7, x = this.x0(W), y = this.y0(H);
    ui.window(x, y, W, H, "fm-points")`, `W = 6, H = 8, x = this.x0(W), y = this.y0(H);
    ui.window(x, y, W, H, "fm-points")`,
		`this.lines.slice(0, 4).forEach`, `this.lines.slice(0, 10).forEach`,
	)
	family, menus = patchFamilyBank(family, menus)
	family = patchFamilySchedule(family)
	if patched := patchFamilyRule(family); patched != nil {
		family = patched
	}
	main, menus, pets := patchPetWindow(client, main, menus)
	// Match the canned skill return button when closing the slot picker with Escape.
	petshop, _ := fs.ReadFile(client, "dist/petshop.js")
	petshop = bytes.Replace(petshop, []byte(`if (esc) { this.close(); return; }`), []byte(`if (esc) { if (this.canned) send("-1"); this.close(); return; }`), 1)
	main, items, overlay := patchClientOverlay(client, main, items, assets, renderer)
	index, _ := fs.ReadFile(client, "index.html")
	if bytes.Contains(main, []byte("import { FieldAssist }")) {
		index = bytes.Replace(index, []byte("</head>"),
			[]byte("<link rel=\"stylesheet\" href=\"dist/assist.css\">\n</head>"), 1)
	}
	h := sha256.New()
	for _, body := range [][]byte{index, main, fieldBase, overlay.ui, overlay.assets, overlay.renderer, overlay.trade, panel, menus, mail, pets, petshop, family, items, clientFieldFix, battle, smart, aiSetting, clientAssistJS, clientAssistHelpJS, clientAssistCSS, clientBattleRecovery, clientProfessionBattle} {
		h.Write(body)
	}
	var importers map[string][]byte
	if overlay.ui != nil {
		// Only include modules not already patched below. Reloading original
		// importers would discard pet, family, AI and field compatibility fixes.
		importers = make(map[string][]byte)
		for _, name := range []string{"actions", "album", "gm", "quests", "screens", "shop", "vendor", "worldmap"} {
			path := "dist/" + name + ".js"
			body, err := fs.ReadFile(client, path)
			if err != nil {
				continue
			}
			if patched := patchVendorHints(body); name == "vendor" && patched != nil {
				body = patched
			}
			importers["/"+path] = body
			h.Write(body)
		}
	}
	version := hex.EncodeToString(h.Sum(nil)[:8])
	stamp := func(body []byte) []byte {
		if body == nil {
			return nil
		}
		replacement := []byte("${1}?v=" + version + "${3}")
		if overlay.ui != nil {
			body = overlayModuleURL.ReplaceAll(body, replacement)
		}
		return clientModuleURL.ReplaceAll(body, replacement)
	}
	scripts := map[string][]byte{
		"/dist/ui.js":                stamp(overlay.ui),
		"/dist/assets.js":            stamp(overlay.assets),
		"/dist/renderer.js":          stamp(overlay.renderer),
		"/dist/trade.js":             stamp(overlay.trade),
		"/dist/field-upstream.js":    stamp(fieldBase),
		"/dist/field.js":             stamp(clientFieldFix),
		"/dist/main.js":              stamp(main),
		"/dist/items.js":             stamp(items),
		"/dist/petshop.js":           stamp(petshop),
		"/dist/pets.js":              stamp(pets),
		"/dist/menus.js":             stamp(menus),
		"/dist/mail.js":              stamp(mail),
		"/dist/family.js":            stamp(family),
		"/dist/fieldpanel.js":        stamp(panel),
		"/dist/battle.js":            stamp(battle),
		"/dist/aismart.js":           stamp(smart),
		"/dist/aisetting.js":         stamp(aiSetting),
		"/dist/assist.js":            stamp(clientAssistJS),
		"/dist/assist_help.js":       clientAssistHelpJS,
		"/dist/battle_recovery.js":   clientBattleRecovery,
		"/dist/profession_battle.js": clientProfessionBattle,
	}
	for path, body := range importers {
		scripts[path] = stamp(body)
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
		if path := r.URL.Path; path == "/dist/stw_places.json" || path == "/dist/stw_lore.json" {
			data := clientStwPlaces
			if path == "/dist/stw_lore.json" {
				data = clientStwLore
			}
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			http.ServeContent(w, r, path, time.Time{}, bytes.NewReader(data))
			return
		}
		if r.URL.Path == "/dist/stw-song.woff2" {
			w.Header().Set("Cache-Control", "public, max-age=86400")
			w.Header().Set("Content-Type", "font/woff2")
			http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(clientAssistSong))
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

func retireClientAIEditor(main, menus []byte) ([]byte, []byte) {
	start := []byte("    this.ai = new AiWindow({")
	_, rest, ok := bytes.Cut(menus, start)
	if !ok {
		return main, menus
	}
	body, _, ok := bytes.Cut(rest, []byte("\n    });"))
	if !ok || !bytes.Contains(body, []byte("host.setAutoEncount(on)")) {
		return main, menus
	}
	newMenus := replaceClientScript(menus,
		string(start)+string(body)+"\n    });", "",
		" || this.ai.open || ", " || ",
		", this.ai.open, ", ", ",
		"    this.ai.frame(this.rects, false);", "")
	newMain := replaceClientScript(main, "else if (this.menus.ai.open) this.menus.ai.close(); ", "")
	if newMenus == nil || newMain == nil {
		return main, menus
	}
	return newMain, newMenus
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
	// Announce support before the first settlement of this connection.
	if hello := replaceClientScript(patched, `    app.net.send({ t: "CharEnter", id });`,
		`    app.net.send({ t: "CharEnter", id });
    app.net.send({ t: "BattleDoneSupport" });`); hello != nil {
		return hello
	}
	return patched
}

// #623 moved pet management to the assist panel. The older shipped bundle
// still requests the retired depot list on every Ctrl+P. Update the three
// modules together so a different build never loses a host callback it uses.
func patchPetWindow(client fs.FS, main, menus []byte) ([]byte, []byte, []byte) {
	pets, _ := fs.ReadFile(client, "dist/pets.js")
	if !bytes.Contains(pets, []byte("this.host.requestDepot();")) {
		return main, menus, pets
	}
	updatedPets := replaceClientScript(pets,
		`this.manage = new PetManage(host);`, "",
		`this.host.requestDepot();`, "",
		`this.ext.x = 540;`, `this.ext.x = 280;`,
		`this.manage.frame(rects);`, "")
	updatedMenus := replaceClientScript(menus,
		`      autoSwap: (s, a) => host.petAutoSwap(s, a), depot: () => host.depot(), requestDepot: () => host.petDepotReq(),
      notice: (t) => host.chat(t, FONT.YELLOW),`, "")
	updatedMain := replaceClientScript(main,
		`    c.on("PetDepot", (m) => { petDepot = m.pets ?? []; });`, "",
		`    petAutoSwap: (slot, allow) => app.net?.send({ t: "PetAutoSwap", slot, allow }),
    petDepotReq: () => { petDepot = null; app.net?.send({ t: "PetDepotReq" }); }, // 换角色后不留上一个角色的仓库
    depot: () => petDepot,`, "")
	if updatedPets == nil || updatedMenus == nil || updatedMain == nil {
		return main, menus, pets
	}
	updatedPets = regexp.MustCompile(`(?m)^import \{ PetManage \} from "\./petmanage\.js[^"]*";$`).ReplaceAll(updatedPets, nil)
	updatedMain = regexp.MustCompile(`(?m)^let petDepot += null; // .*?$`).ReplaceAll(updatedMain, nil)
	return updatedMain, updatedMenus, updatedPets
}

// Keep both bag entry points in sync with main.ts and items.ts.
func patchNecklace(main, items []byte) ([]byte, []byte) {
	updated := replaceClientScript(main, `itemUse: (slot, target) => app.net?.send({ t: "ItemUse", slot, target }),`, `itemUse: useFieldItem,`)
	chooser := replaceClientScript(items, `this.itemNo = it.slot;`, `this.pendingItem = it; this.itemNo = it.slot;`, `this.host.use(this.itemNo, r.target);`, `const current = this.item(this.itemNo);
        if (current && this.pendingItem && current.guard === this.pendingItem.guard && current.necklaceId === this.pendingItem.necklaceId && current.id === this.pendingItem.id && current.pile === this.pendingItem.pile) {
          this.host.use(this.itemNo, r.target);
        }
        this.pendingItem = undefined;`)
	if updated == nil || chooser == nil {
		return main, items
	}
	updated = bytes.Replace(updated, []byte(`itemUse: (slot, target, guard) => app.net?.send({ t: "ItemUse", slot, target, guard }),`), []byte(`itemUse: (slot, target, guard) => useFieldItem(slot, target, guard, true),`), 1)
	return append(append(updated, '\n'), clientNecklace...), chooser
}

var atlasPath = regexp.MustCompile(`^/assets/pages/(i8|rgba)/[0-9]{5}\.webp$`)

// The published asset tree stays fixed for the lifetime of the server.
// Hash in path order once at startup. Never advertise a partial revision.
func atlasRevision(assets fs.FS) string {
	h := sha256.New()
	buf := make([]byte, 64*1024)
	count := 0
	err := fs.WalkDir(assets, "pages", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !atlasPath.MatchString("/assets/"+path) {
			return err
		}
		f, err := assets.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		page := sha256.New()
		if _, err := io.CopyBuffer(page, f, buf); err != nil {
			return err
		}
		io.WriteString(h, path)
		h.Write(page.Sum(nil))
		count++
		return nil
	})
	if err != nil || count == 0 {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func cacheAtlas(assets fs.FS, next http.Handler) http.Handler {
	revision := atlasRevision(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/assets/manifest.json" {
			w.Header().Set("Cache-Control", "no-store")
			if revision != "" {
				w.Header().Set("X-Atlas-Revision", revision)
			}
		} else if revision != "" && atlasPath.MatchString(r.URL.Path) && r.URL.Query().Get("atlas") == revision {
			w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
		}
		next.ServeHTTP(w, r)
	})
}
