package main

import (
	"bytes"
	_ "embed"
)

//go:embed client_compat/assist.js
var clientAssistCoreJS []byte

//go:embed client_compat/guide.js
var clientGuideJS []byte

//go:embed client_compat/stw_settings.js
var clientStwSettings []byte

//go:embed client_compat/stw_stats.js
var clientStwStats []byte

//go:embed client_compat/stw_profiles.js
var clientStwProfiles []byte

//go:embed client_compat/stw_advice.js
var clientStwAdvice []byte

//go:embed client_compat/stw_watch.js
var clientStwWatch []byte

//go:embed client_compat/stw_care.js
var clientStwCare []byte

//go:embed client_compat/stw_team.js
var clientStwTeam []byte

//go:embed client_compat/stw_classic.js
var clientStwClassic []byte

//go:embed client_compat/stw_info.js
var clientStwInfo []byte

//go:embed client_compat/stw_chat.js
var clientStwChat []byte

//go:embed client_compat/stw_quiz.js
var clientStwQuiz []byte

//go:embed client_compat/stw_places.json
var clientStwPlaces []byte

//go:embed client_compat/stw_lore.json
var clientStwLore []byte

var clientAssistJS = bytes.Join([][]byte{clientAssistCoreJS, clientGuideJS, clientStwSettings, clientStwStats, clientStwProfiles, clientStwAdvice, clientStwWatch, clientStwCare, clientStwTeam, clientStwClassic, clientStwInfo, clientStwChat, clientStwQuiz}, []byte("\n"))

//go:embed client_compat/assist_help.js
var clientAssistHelpJS []byte

//go:embed client_compat/assist.css
var clientAssistCSS []byte

//go:embed client_compat/stw-song.woff2
var clientAssistSong []byte

func patchFieldAssist(main, battle, smart []byte) ([]byte, []byte, []byte) {
	modal := "  drawModal();"
	if bytes.Contains(main, []byte("  ui.drawModalLayer(drawModal);")) {
		modal = "  ui.drawModalLayer(drawModal);"
	}
	updatedMain := replaceClientScript(main,
		`petSkill: (pet, skill, data) => app.net?.send({ t: "PetSkillUse", pet, skill, data }),`, `petSkill: (pet, skill, data) => {
      const bag = screen instanceof FieldScreen && screen.menus.items;
      if (bag?.anim?.stwValid && !bag.anim.stwValid()) {
        bag.anim = null;
        bag.mix.clear();
        bag.host.notice("合成取消，宠物或材料已变化。");
        return;
      }
      app.net?.send({ t: "PetSkillUse", pet, skill, data });
    },`,
		`const params = new URLSearchParams(location.search);`, `import { FieldAssist } from "./assist.js";
import { AiWindow } from "./aisetting.js";

const params = new URLSearchParams(location.search);`,
		`{ FONT_PAL, Menus, saveSettings, settings }`, `{ FONT_PAL, Menus, getBattleMode, setBattleMode, saveSettings, settings }`,
		`{ loadAi } from "./ai.js`, `{ loadAi, TARGET_LABEL } from "./ai.js`,
		`let screen         = { frame() {} };`, `let screen         = { frame() {} };
let assistFlagsReady = false;
const assistFlagBits = { party: ETC.PARTY, duel: ETC.DUEL, trade: ETC.TRADE, card: ETC.CARD };
function assistFieldReady() {
  return screen instanceof FieldScreen && !!field?.self && !!selfStatus && !battle && !modal &&
    app.net?.ws?.readyState === WebSocket.OPEN;
}
function assistCanSetFlags() {
  return assistFlagsReady && assistFieldReady() && !screen.panel.etcOpen && !screen.panel.pendingFs;
}
function applyMenuSettings() {
  if (field) { field.hideOthers = settings.hideOthers; field.showNames = settings.names; }
  applyCursor();
  audio.apply();
}
const assistChoices = {
  host: { inv: () => inventory.items },
  choices: AiWindow.prototype.choices,
  actionName: AiWindow.prototype.actionName,
  targetsFor: AiWindow.prototype.targetsFor,
};
const activePetSkills = () => pets?.pets?.find((p) => p.slot === pets.battle)?.skills ?? [];
let clearedThrough = null;
const assist = new FieldAssist(canvas.parentElement, {
  clearChatDisplay() {
    clearedThrough = chatLog.at(-1) ?? null;
    chatScroll = 0;
  },
  spendPoint(stat) {
    if (!assistFieldReady() || screen.input || screen.menus.windowOpen() ||
        !screen.menus.host.statUp || !(selfStatus.points > 0)) return false;
    screen.menus.host.statUp(stat);
    return true;
  },
  useFieldSkill(slot) {
    if (!assistFieldReady() || screen.input || screen.menus.windowOpen() ||
        !screen.menus.host.professionFieldUse) return false;
    screen.menus.host.professionFieldUse(slot);
    return true;
  },
  waitForPlayer: true,
  directions: MOVE,
  getBattleMode, setBattleMode,
  getStwOptions() {
    return {
      mute: settings.mute, hideOthers: settings.hideOthers, showExp: settings.showExp, minimap: settings.minimap,
      party: !!(etcFlag & ETC.PARTY), duel: !!(etcFlag & ETC.DUEL),
      trade: !!(etcFlag & ETC.TRADE), card: !!(etcFlag & ETC.CARD),
      flagsReady: assistCanSetFlags(), chatReady: assistFieldReady(),
    };
  },
  setStwOption(key, checked) {
    if (typeof checked !== "boolean" || typeof key !== "string") return false;
    if (key === "mute" || key === "hideOthers" || key === "showExp" || key === "minimap") {
      if (settings[key] !== checked) {
        settings[key] = checked;
        saveSettings();
        if (key !== "minimap") applyMenuSettings();
      }
      return true;
    }
    if (!Object.hasOwn(assistFlagBits, key) || !assistCanSetFlags()) return false;
    const bit = assistFlagBits[key];
    const flags = checked ? etcFlag | bit : etcFlag & ~bit;
    if (flags === etcFlag) return true;
    if (!screen.panel.canSend()) return false;
    screen.panel.host.setEtc(flags);
    return true;
  },
  rideQuery() {
    if (!assistFieldReady() || screen.input || screen.panel.etcOpen) return false;
    const panel = screen.panel;
    if (panel.host.hidden() || panel.host.walking() || !panel.host.rideQuery || !panel.canSend()) return false;
    panel.host.rideQuery();
    return true;
  },
  // STW #189-1087 requests the character's P status. Our client already
  // receives Status.detail with the server's formatted fame and DP.
  stwStatus: () => selfStatus?.detail?.find(line => line.startsWith("声望 ")) ?? "",
  sendNearby(text, color = settings.chatColor) {
    // Explicit near channel, independent of the player's draft or paid channel.
    if (!assistFieldReady() || screen.input || screen.menus.windowOpen() || screen.panel.etcOpen ||
        typeof text !== "string" || !text.trim() || text.length > 120 || text.trim().startsWith("/") ||
        /[\u0000-\u001f\u007f]/.test(text) || !Number.isInteger(color) || color < 0 || color >= FONT_PAL.length) return false;
    app.net.send({ t: "Chat", channel: "near", text: text.trim(), color, area: settings.voice });
    return true;
  },
  fillChatDraft(text, color) {
    if (!assistFieldReady()) return "请回到地图后再填入。";
    if (typeof text !== "string" || !text.trim() || text.length > 120 || /[\r\n]/.test(text)) return "请输入不超过 120 个字符的单行文字。";
    if (screen.input?.el.value) return "游戏输入框已有草稿，请先处理。";
    if (color != null) {
      if (!Number.isInteger(color) || color < 0 || color >= FONT_PAL.length) return "请选择有效的说话颜色。";
      if (settings.chatColor !== color) {
        settings.chatColor = color;
        saveSettings();
      }
    }
    if (screen.input) {
      if (color != null) screen.input.el.style.color = FONT_PAL[color];
      screen.input.el.value = text;
      screen.input.focus();
    } else {
      screen.openChatInput(text);
    }
    return "";
  },
  loadTactics: name => loadAi(name), // one-time migration only
  actionChoices: (pet) => assistChoices.choices(pet, activePetSkills()).map((action) => ({
    ...action, label: assistChoices.actionName(action, pet, activePetSkills()),
  })),
  actionTargets: (action, pet) => assistChoices.targetsFor(action, pet, activePetSkills())
    .map((id) => [id, TARGET_LABEL[id] ?? id]),
  connection: () => app.net,
  configure: (config) => app.net?.send({ t: "AssistConfig", ...config }),
  requestCatalog: (checkSeq) => app.net?.send({ t: "AssistCatalogReq", checkSeq }),
  planScripts: (command) => app.net?.send({ t: "AssistPlanReq", ...command }),
  scriptHelp: (command) => app.net?.send({ t: "AssistHelp", ...command }),
  guardConnection: () => screen instanceof FieldScreen && app.net?.ws?.readyState === WebSocket.OPEN ? app.net : null,
  controlTask: (command) => app.net?.send({ t: "AssistTaskControl", ...command }),
  recruitParty: (command) => app.net?.send({ t: "AssistPartyRecruit", ...command }),
  details: () => ({ party, status: selfStatus, pets, inventory, battle }),
  alertSound: () => audio.se(101),
  teamCards: () => addressBook,
  // #144 uses MailWindow's current character ring. Only explicit reading
  // or deletion mutates it. Recheck the exact object after confirmation.
  teamInbox(card, letter, operation) {
    const w = screen.menus?.mail;
    if (!card?.used || addressBook[card.slot] !== card || w?.book?.[card.slot] !== card ||
        !w.key || w.key !== "sa.mail." + selfStatus?.name) return;
    const list = w.history.get(card.slot) || [];
    if (!Array.isArray(list)) return;
    if (!operation) return list.slice().reverse();
    const i = list.indexOf(letter);
    if (i < 0 || !letter || w.open) return false;
    if (operation === "read") {
      if (!letter.unread) return true;
      letter.unread = false;
    } else if (operation === "delete") {
      list.splice(i, 1);
    } else return false;
    w.save();
    w.host.lamp(w.anyUnread());
    return true;
  },
  teamReady: () => assistFieldReady() && !screen.menus.windowOpen() && !screen.input && !screen.panel.etcOpen,
  pickGround(target) {
    const me = field?.self, now = performance.now();
    if (!this.teamReady() || !me || !this.guardConnection() || field.target !== null ||
        me.moving(now) || now - screen.turnAt < 500 || field.actors.get(target.id) !== target) return false;
    const dx = target.x - me.x, dy = target.y - me.y;
    if (Math.abs(dx) > 1 || Math.abs(dy) > 1) return false;
    const dir = dx || dy ? dirTo(dx,dy) : -1;
    if (dir >= 0) me.dir = dir;
    app.net.send({ t: "PickUp", dir });
    screen.turnAt = now;
    return true;
  },
  workshopBusy: () => screen instanceof FieldScreen && !!screen.menus.items?.anim,
  startMix(pet, sk, items, valid) {
    if (!this.teamReady() || !valid() || !this.guardConnection()) return false;
    const bag = screen.menus.items;
    if (!bag?.startMix || bag.anim || bag.mix.size || ![200,201].includes(sk.id)) return false;
    for (const item of items) bag.mix.set(item.slot,sk.id === 201 ? 2 : 1);
    if (!bag.startMix({ ...pet, slot: pet.slot ?? 0 }, { ...sk, slot: sk.slot ?? 0 })) { bag.mix.clear(); return false; }
    bag.anim.stwValid = valid;
    return true;
  },
  placeGold(amount) {
    if (!this.teamReady() || !Number.isSafeInteger(amount) || amount <= 0 || !(amount < inventory.gold) ||
        !this.guardConnection() || !screen.menus.host.dropGold) return false;
    screen.menus.host.dropGold(amount);
    return true;
  },
  teamJoin() {
    if (!this.teamReady() || partyActive() || screen.panel.host.walking() ||
        screen.panel.host.front()?.battle !== false || !screen.panel.canSend()) return false;
    screen.panel.host.party(true);
    return true;
  },
  teamKick(slot, id) {
    if (!this.teamReady() || !partyActive() || party[0]?.id !== field.self.id ||
        slot < 1 || slot > 4 || party[slot]?.id !== id) return false;
    app.net.send({ t: "PartyKick", slot });
    return true;
  },
  teamPost(card, text, pet, item, guard) {
    if (!this.teamReady() || !card.used || addressBook[card.slot] !== card) return false;
    const window = screen.menus.mail, now = performance.now();
    if (!text || now - window.sentAt < 5000) return false;
    if (pet) {
      if (!card.online || !pets?.pets?.includes(pet) || !inventory?.items?.includes(item)) return false;
      if (guard) {
        if (!card.guard || !pet.feedGuard || !item.instance) return false;
        app.net.send({ t: "PetMail", index: card.slot, pet: pet.slot, item: item.slot, text, guard });
      } else window.host.petSend(card.slot, pet.slot, item.slot, text);
      if (window.host.mailPet() === pet.slot) window.host.clearMailPet();
    } else window.host.send(card.slot, text);
    window.sentAt = now;
    return true;
  },
  petState: (slot, state) => app.net?.send({ t: "PetState", slot, state }),
  petDrop: (slot, guard) => {
    if (!guard || !pets?.pets?.some(p => (p.slot ?? 0) === slot && p.releaseGuard === guard)) return false;
    app.net?.send({ t: "PetDrop", slot, guard });
    return true;
  },
  petRide: (slot) => app.net?.send({ t: "PetRide", slot }),
  itemUse: (slot, target, guard) => app.net?.send({ t: "ItemUse", slot, target, guard }),
  itemMove: (from, to, guard) => app.net?.send({ t: "ItemMove", from, to, guard }),
  dropItem: (slot, guard, expected) => app.net?.send({ t: "ItemDrop", slot, guard, expected }),
  ping: (seq) => app.net?.send({ t: "Ping", seq }),
  openMap: () => {
    if (screen instanceof FieldScreen && !screen.menus.mapOpen) screen.menus.toggleMap();
  },
  state: () => ({
    field, battle, status: selfStatus, slots: pets ? (pets.pets?.length ?? 0) < 5 : null,
    get gameTime() {
      const clock = screen instanceof FieldScreen && screen.panel.host.dayClock?.();
      if (!clock) return "";
      const { phase, seconds } = clock;
      const labels = ["正午", "傍晚", "夜间", "早晨"];
      return labels[phase] + "，距" + labels[(phase + 1) % 4] + " " + String(Math.floor(seconds / 60)).padStart(2, "0") + ":" + String(seconds % 60).padStart(2, "0");
    },
    get cursor() {
      if (!(screen instanceof FieldScreen) || !field?.self || battle || modal || mouse.x < 0 ||
          mouse.y < 0 || ui.overUi() || screen.menus.windowOpen()) return null;
      const [x, y] = field.screenToGrid(mouse.x, mouse.y, 400, 324);
      return x >= 0 && y >= 0 && x < field.width && y < field.height ? {x, y} : null;
    },
    blocked: !!(modal || (screen instanceof FieldScreen &&
      (screen.input || screen.menus.trade.open || screen.menus.vendor.open))),
    manual: !!field && (field.wantDir >= 0 || (screen instanceof FieldScreen && screen.moveMode)),
  }),
  takeMovement: () => {
    if (!(screen instanceof FieldScreen)) return;
    screen.enc = null;
    screen.talkTarget = null;
    screen.moveMode = false;
    field.target = null;
    field.path = [];
    field.pathGoal = "";
  },
});`,
		`    c.on("AddressBook", (m) => {`, `    c.on("AddressBook", (m) => { if (app.net !== c) return;`,
		`    c.on("AddressUpdate", (m) => {`, `    c.on("AddressUpdate", (m) => { if (app.net !== c) return;`,
		`    c.on("NpcWindow", (m) => {`, `    c.on("NpcWindow", (m) => {
      if (app.net !== c) return;`,
		`      npcInput?.remove(); npcInput = null; // 传言板`, `      if (m.seq === 284) {
        // New round. Clear the last question, never send an entry reply.
        assist.quizReply(m);
      } else if (m.seq === 285 && assistFieldReady() && !screen.input && !npcInput && !screen.menus.windowOpen()) {
        const reply = assist.quizReply(m);
        if (reply) {
          c.send({ t: "NpcWindowReply", id: m.id, seq: m.seq, button: reply.button, data: reply.selection });
          return;
        }
      }
      npcInput?.remove(); npcInput = null; // 传言板`,
		`    c.on("ChatMsg", (m) => {`, `    c.on("ChatMsg", (m) => { if (app.net === c) assist.teamChat(m);`,
		`    c.on("MailRecv", (m) => { audio.se(101); mailWnd()?.receive(m.index, m.date, m.text, m.petSprite >= 0 ? { sprite: m.petSprite, level: m.petLevel, name: m.petName } : null, m.itemImage); });`, `    c.on("MailRecv", (m) => {
      if (app.net !== c) return;
      assist.teamMail(m);
      const notify = assist.powered === false || assist.policy?.mailDisplay !== false;
      if (notify) audio.se(101);
      mailWnd()?.receive(m.index, m.date, m.text, m.petSprite >= 0 ? { sprite: m.petSprite, level: m.petLevel, name: m.petName } : null, m.itemImage, notify);
    });`,
		`    c.on("Flags", (m) => { etcFlag = m.flags; });`, `    c.on("Flags", (m) => {
      if (app.net !== c) return;
      etcFlag = m.flags;
      assistFlagsReady = true;
    });`,
		`    setEtc: (flags) => app.net?.send({ t: "SetFlags", flags }),`, `    setEtc: (flags) => {
      assistFlagsReady = false;
      app.net?.send({ t: "SetFlags", flags });
    },`,
		`    c.on("Status", (m) => { selfStatus = m; });`, `    c.on("Status", (m) => { selfStatus = m; assist.character(m.name); });`,
		`    c.on("QuestLog", (m) => {`, `    c.on("QuestLog", (m) => { assist.questProgressChanged(m);`,
		`    c.on("Inventory", (m) => {`, `    c.on("Inventory", (m) => { assist.questProgressChanged(m);`,
		`    c.on("Pets", (m) => {`, `    c.on("Pets", (m) => { assist.questProgressChanged(m);`,
		`    c.on("PartyResult", (m) => {`, `    c.on("PartyResult", (m) => { if (m.ok) assist.questProgressChanged(m);`,
		`    c.on("PartyMember", (m) => {`, `    c.on("AssistCatalog", (m) => { if (app.net === c) assist.setCatalog(m.scripts ?? [], m.handoffs ?? [], m.checkSeq); });
    c.on("AssistTaskStatus", (m) => assist.reportTask(m));
    c.on("AssistPlanResult", (m) => assist.reportPlan(m));
    c.on("AssistHelpStatus", (m) => assist.scriptHelp.report(m));
    c.on("Pong", (m) => { if (app.net === c) assist.pong(m); });
    c.on("Error", (m) => { if (app.net === c) assist.serverError(m); });
    c.on("ObjMark", (m) => { if (app.net === c) assist.marked(m); });
    c.on("AssistConfigApplied", (m) => { if (app.net === c) assist.reportPolicy(m); });
    c.on("AssistHuntState", (m) => { if (m.reason && assist.run && !assist.run.paused) assist.finish(m.reason); });
    c.on("AssistEncounterRecovery", (m) => assist.reportEncounterRecovery(m));
    c.on("AssistPartyRecruitStatus", (m) => assist.reportPartyRecruitment(m));
    c.on("PartyMember", (m) => { if (app.net !== c) return; assist.teamChanged(m);`,
		`    settingsChanged: () => { if (field) { field.hideOthers = settings.hideOthers; field.showNames = settings.names; } applyCursor(); audio.apply(); },`, `    assistSettings: () => assist.openSettings(),
    stwPowered: () => assist.powered,
    settingsChanged: applyMenuSettings,`,
		`    c.on("EnterFloor", (m) => {`, `    c.on("EnterFloor", (m) => {
      assist.floorEntered();`,
		`    selfStatus = null;
    battle = null;`, `    assist.leaveWorld();
    clearedThrough = null;
    assistFlagsReady = false;
    etcFlag = 0;
    pets = null;
    addressBook = [];
    selfStatus = null;
    battle = null;`,
		`    screen.leave?.(); screen = s; s.enter?.();`, `    screen.leave?.(); screen = s; s.enter?.();
    if (!field) assist.leaveWorld();`,
		`      const quick = settings.quickBattle && !m.watch && !m.pvp;`, `      if (field?.self && selfStatus) assist.enterWorld(selfStatus.name);
      const quick = assist.powered && settings.quickBattle && !m.watch && !m.pvp;
      assist.battleStarted(m, quick);`,
		`        auto: () => settings.autoBattle || quick,`, `        auto: () => assist.powered && !m.watch && !m.pvp && (settings.autoBattle || quick ||
          (getBattleMode() === "quick" && !m.watch && !m.pvp) ||
          (!!assist.run && !assist.run.paused && !m.watch && !m.pvp && !m.event) ||
          assist.battleOptions(m).flee || assist.battleOptions(m).train || !!assist.battleOptions(m).capture),
        assistOptions: () => assist.battleOptions(m),
        assistReady: (screen, now) => assist.quickReady(screen, now, m),
        stwCatch: (slot) => {
          const fight = assist.careSession?.fight;
          if (!fight || !assist.careSession.enabled.release || assist.careSession.hunt !== assist.stwHunt) return false;
          fight.sent = slot;
          app.net?.send({ t: "BattleCommand", kind: "capture", target: slot, item: -1, stwCapture: true });
          return true;
        },
        skipSwap: ({request, reason}) => assist.skipBattleSwap(request, reason),
        swapOnce: request => {
          app.net?.send({ t: "BattleCommand", kind: "pet", target: -1, item: request.slot, swapGuard: request.guard });
          assist.sentBattleSwap(request);
        },
        doseItem: (item, target, doseGuard) => {
          app.net?.send({ t: "BattleCommand", kind: "item", target, item, doseGuard });
        },
        timedItem: (item, target, timed) => {
          app.net?.send({ t: "BattleCommand", kind: "item", target, item, timedGuard: timed.guard });
          assist.sentTimedItem(timed);
        },`,
		`        aiSettings: () => loadAi(selfStatus?.name ?? ""),
        aiMemory: () => aiMemory(selfStatus?.name ?? ""),`, `        aiSettings: () => assist.policy.stwActions,`,
		`        pets: () => pets,`, `        tacticFallback: (reasons) => assist.reportTacticFallback(reasons),
        quickAction: (turn, event, fighters, target) => assist.reportBattleAction(turn, event, fighters, target),
        quickRoster: (fighters) => assist.reportBattleRoster(fighters),
        showQuickReport: () => assist.policy.combatLog,
        quickReplaying: () => assist.quickReplaying(),
        pets: () => pets,`,
		`    c.on("BattleJoin", (m) => battle?.join(m));`, `    c.on("BattleJoin", (m) => {
      battle?.join(m);
      if (battle?.quick) assist.reportBattleRoster(battle.fighters);
    });`,
		`        finish: (end) => {
          battle = null;`, `        finish: (end) => {
          battle = null;
          assist.reportBattleEnd(end);
          if (end && !m.watch && !m.pvp && !m.event) assist.battleEnded(end.result);`,
		`    c.on("BattleTurn", (m) => battle?.onTurn(m));`, `    c.on("BattleTurn", (m) => {
      if (app.net !== c || !battle || battle.end) return;
      // Each BattleScreen owns its own turn sequence. Ignore a replay before
      // updating either the hunt counter or the command state.
      if (Number.isInteger(m.turn) && m.turn > 0) {
        if (m.turn <= (battle.stwLastTurn ?? 0)) return;
        battle.stwLastTurn = m.turn;
      }
      if (!battle.watch && !battle.pvp && !battle.event) assist.battleTurn(m.events, battle.me, m.self);
      battle?.onTurn(m);
    });`,
		`    autoEncount: () => this.enc !== null,
    setAutoEncount: (on) => {
      const s = field?.self;
      this.enc = on && s && field ? { floor: field.floor, x: s.x, y: s.y, dir: (s.dir + 4) & 7, target: null } : null;
      chat(this.enc ? "开始自动遇敌！" : "停止自动遇敌！", FONT.RED);
    },`, `    autoEncount: () => assist.powered && assist.run?.mode === "train" && !assist.run.paused,
    setAutoEncount: (on) => {
      if (on && !assist.powered) return;
      if (!assist.powered || assist.serverTask || assist.run && assist.run.mode !== "train") return;
      if (on && !assist.run) assist.chooseEncounter(2);
      if (!on && assist.run) assist.chooseEncounter(0);
    },`,
		`    this.encountFrame(f, now);`, `    // Encounter movement is owned by STW #189.`,
		`f.wantDir = this.input || battle ? -1 : keyDir();`, `const protectPoint = assist.protectsPoint();
    f.wantDir = this.input || battle || protectPoint ? -1 : keyDir();`,
		`    if (this.moveMode) {
      if (mouse.clicked)`, `    if (protectPoint) {
      this.moveMode = false;
      this.talkTarget = null;
    } else if (this.moveMode) {
      if (mouse.clicked)`,
		`if (mouse.down && onField && now - mouse.downAt >= 1000)`, `if (!protectPoint && mouse.down && onField && now - mouse.downAt >= 1000)`,
		`chatLog.slice(Math.max(0, end - settings.chatLines), end)`,
		`chatLog.slice(Math.max(chatScroll || !clearedThrough ? 0 : chatLog.lastIndexOf(clearedThrough) + 1, end - settings.chatLines), end)`,
		`function clearParty() { party.fill(null);`, `function clearParty() { assist.teamChanged({used:false}); party.fill(null);`,
		`    // 地上的东西：滑鼠停着`, `    assist.tick(now);
    // 地上的东西：滑鼠停着`,
		modal+"\n  // 开关窗口", modal+`
  if (field?.self && selfStatus && (screen instanceof FieldScreen || battle)) assist.enterWorld(selfStatus.name);
  assist.tickBattleLog(now);
  assist.visible(!!field?.self && !!selfStatus && (screen instanceof FieldScreen || !!battle), !!modal);
  // 开关窗口`)
	const previousHit = `          applyHit(e             , t         , a         , now        , hitSe = damageSe(a.hitMarker)) {`
	const currentHit = `          applyHit(e             , t         , a         , now        , hitSe = damageSe(a.hitMarker), shownDamage = e.damage) {`
	hitSignature := previousHit
	if bytes.Contains(battle, []byte(currentHit)) {
		hitSignature = currentHit
	}
	updatedBattle := replaceClientScript(battle,
		`if (this.menuAt > 0 && !this.sent) this.autoCommand();`, `if (this.menuAt > 0 && !this.sent && (this.host.assistReady?.(this, now) ?? true)) this.autoCommand();`,
		`    const ev = m.events;`, `    const ev = m.events;
    if (this.quick) this.queue.push(() => {
      this.quickReportTurn = m.turn || this.turns;
      if (!ev.length) this.host.quickRoster?.(this.fighters);
      return true;
    });`,
		`      this.queue.push(...this.eventSteps(ev.slice(i, j + 1)));`, `      const group = ev.slice(i, j + 1);
      const steps = this.eventSteps(group);
      this.queue.push(...steps);
      // Hits and spell targets report at their native resolution points.
      const event = group[0];
      if (this.quick && steps.length && !["attack", "counter", "magic", "item"].includes(event.kind)) {
        this.queue.push(() => {
          this.host.quickAction?.(this.quickReportTurn, event, this.fighters);
          return true;
        });
      } else if (this.quick && steps.length && ["magic", "item"].includes(event.kind) &&
                 !group.some(hit => hit.target >= 0 && this.fighters.has(hit.target))) {
        this.queue.push(() => {
          this.host.quickAction?.(this.quickReportTurn, event, this.fighters);
          return true;
        });
      }`,
		`          applyMagic(e             , t         , a         , now        ) {`, `          applyMagic(e, t, a, now) {
    this.applyMagicNative(e, t, a, now);
    if (this.quick && e.result !== "damage") this.host.quickAction?.(this.quickReportTurn, e, this.fighters, t.f.slot);
  }

  applyMagicNative(e, t, a, now) {`,
		hitSignature, `          applyHit(e, t, a, now, hitSe = damageSe(a.hitMarker), shownDamage = e.damage) {
    this.applyHitNative(e, t, a, now, hitSe, shownDamage);
    if (this.quick) this.host.quickAction?.(this.quickReportTurn, e, this.fighters, t.f.slot);
  }

  applyHitNative(e, t, a, now, hitSe, shownDamage) {`,
		`    if (now - this.quickAt < 1500) return;`, `    if (now - this.quickAt < 1500 || this.host.showQuickReport?.()) return;`,
		`import { smartChoose,`, `import { stwCommand,`,
		`    const cmd = smartChoose(s, {`, `    const cmd = stwCommand(s, {`,
		`    // 智能战斗：看这回合的结果学习（敌人一次打我方多少、自己与宠物这回合的行动打掉多少）；观战不学
    if (!this.watch) {
      const mem = this.host.aiMemory(), mySide = (s        ) => (s < 10) === (this.me < 10);
      mem.observe(ev, (s) => this.fighters.get(s)?.f.name ?? "", mySide, this.me, this.aiKey, this.aiPetKey);
      mem.save();
      this.aiKey = ""; this.aiPetKey = "";
    }`, `    // STW resolves each round without recording damage estimates.`,
		`    this.aiKey = cmd.key; this.aiPetKey = cmd.petKey;`, ``,
		`    const s = this.host.aiSettings(), capturePlace`, `    const assist = this.host.assistOptions?.();
    // Never hand a missing policy, duel or spectator to the old AI.
    if (this.pvp || this.watch || !assist?.stw) return;
    const freePetSlots = 5 - this.petCount();
    const s = assist.stwActions ?? this.host.aiSettings(), capturePlace`,
		`if (kind === "escape") { this.sendPet(-1, -1); return; }`, `if (kind === "escape" || kind === "pet") { this.sendPet(-1, -1); return; }`,
		`submitPet(slot        ) {`, `submitPet(slot, swap) {`,
		`    this.host.send("pet", -1, slot);`, `    if (swap) this.host.swapOnce(swap);
    else this.host.send("pet", -1, slot);`,
		`submitItem(slot        , target        ) {`, `submitItem(slot, target, timed, doseGuard) {`,
		`    this.host.send("item", target, slot);`, `    if (timed) this.host.timedItem(slot, target, timed);
    else if (doseGuard) this.host.doseItem(slot, target, doseGuard);
    else this.host.send("item", target, slot);`,
		`case "item": this.submitItem(cmd.item, cmd.target); break;`, `case "profession":
        if (this.sent) return;
        this.sent = true;
        this.offButtons();
        this.lastButton = "profession";
        this.host.send("profession", cmd.target, cmd.item);
        this.afterPlayer("profession");
        break;
      case "capture":
        if (!this.sent && assist?.stw && assist.hunt && !assist.capture && this.host.stwCatch?.(cmd.target)) {
          this.sent = true;
          this.offButtons();
          this.afterPlayer("capture");
        } else this.submit("capture", cmd.target);
        break;
      case "pet": this.submitPet(cmd.item, cmd.swap); break;
      case "item": this.submitItem(cmd.item, cmd.target, cmd.timed, cmd.doseGuard); break;`,
		`    this.aiLabel = cmd.label;`, `    this.aiLabel = [cmd.label, cmd.petLabel].filter(Boolean).join(" · ");
    // #141 is decision feedback, never a confirmation from the server.
    this.stwChoice = { turn: this.turns + 1, text: cmd.tacticFallback?.join(" · ") || this.aiLabel || "等待行动" };
    if (cmd.skippedSwap) this.host.skipSwap(cmd.skippedSwap);
    if (cmd.tacticFallback) this.host.tacticFallback?.(cmd.tacticFallback);`,
		`        case T_ALLMYSIDE: return slot < 10;
        case T_ALLOTHERSIDE: return slot >= 10;`, `        case T_ALLMYSIDE: return (slot < 10) === (me < 10);
        case T_ALLOTHERSIDE: return (slot < 10) !== (me < 10);`,
		`rideHp: a.rideHp, rideMaxHp: a.f.rideMaxHp });`, `rideHp: a.rideHp, rideMaxHp: a.f.rideMaxHp, maxMp: a.f.maxMp, pet: !!a.f.pet, captureDenied: !!a.f.captureDenied, ranged: !!a.f.ranged });`,
		`atk: pet.info.atk, skills: pet.info.skills`, `atk: pet.info.atk, exp: pet.info.exp, nextExp: pet.info.nextExp, loyalty: pet.info.loyalty, skills: pet.info.skills`,
		`      capturePlace, noEscape: this.pvp || this.event, mem: this.host.aiMemory(),`, `      capturePlace, noEscape: this.pvp || this.event || !!assist?.noEscape,
      captureSpace: freePetSlots > 0, freePetSlots, heldForPetHeal: this.heldForPetHeal, pvp: this.pvp, event: this.event,
      professionSkills: this.professionSkills, professionCharging: this.professionCharging,
      stw: this.pvp ? null : assist?.stw, stwRide: assist?.stwRide,
      assist: this.pvp || this.event ? null : assist,`,
		`    this.aiPet = cmd.pet;`, `    this.aiPet = cmd.pet;
    if (cmd.heldForPetHeal) this.heldForPetHeal = true;
    const submittedHunt = !this.sent && cmd.huntIndex && assist?.hunt;`,
		`default: this.submit(cmd.kind, cmd.target);
    }`, `default: this.submit(cmd.kind, cmd.target);
    }
    if (submittedHunt && this.sent) submittedHunt.spellIndex = cmd.huntIndex;`)
	updatedSmart := replaceClientScript(patchBattleRecovery(smart),
		`export function smartChoose(`, `export function stwCommand(s, c) {
  return stwChoose(s, c, magicTargetSlot, petTargetSlot);
}

export function smartChoose(`,
		`  const onlyPet = meF.hp <= 0;`, `  if (c.stw && !c.pvp) return stwCommand(s, c);
  const onlyPet = meF.hp <= 0;`,
		`      if (m && t >= 0) send("magic", t, m.slot,`, `      if (!m || t < 0) (out.tacticFallback ??= []).push(!m
        ? "人物精灵不可用" : "人物指定的目标已失效");
      if (m && t >= 0) send("magic", t, m.slot,`,
		`      if (sk && t >= 0) { out.pet = [sk.slot, t];`, `      if (!sk || t < 0) (out.tacticFallback ??= []).push(!sk
        ? "战宠技能不可用" : "战宠指定的目标已失效");
      if (sk && t >= 0) { out.pet = [sk.slot, t];`,
		`    out.kind = kind; out.target = target; out.item = item; out.label = label; out.key = key; done = true;
  };`, `    out.kind = kind; out.target = target; out.item = item; out.label = label; out.key = key; done = true;
  };
  if (!done && c.assist?.flee && !c.noEscape) {
    send("escape", -1, -1, "自动逃跑");
    out.pet = [-1, -1];
    return out;
  }`,
		`const captureTarget = !onlyPet && s.capture && c.capturePlace ? enemies.find((e) => e.level === 1) : undefined;`,
		`const capture = !onlyPet && c.assist?.capture;
  const legacyCapture = !onlyPet && !c.pvp && !c.event && !c.assist?.managed && s.capture && c.capturePlace && c.captureSpace;
  const captureTarget = capture && capture.attempts < 8
    ? enemies.find((e) => e.name === capture.name && e.level === capture.level && !e.captureDenied)
    : legacyCapture ? enemies.find((e) => e.level === 1 && !e.captureDenied) : undefined;
  // Match Go AutoAttackTarget over the existing visible enemy list.
  const focus = !c.pvp && !capture && !legacyCapture &&
    [...enemies].sort((a, b) => Number(b.slot % 10 >= 5) - Number(a.slot % 10 >= 5) ||
      a.hp - b.hp || a.maxHp - b.maxHp || a.level - b.level || a.slot - b.slot)[0];
  const petF = f(pet);
  const mercy = captureTarget && petF?.hp > 0 && !DISABLED.has(petF.status) &&
    (!capture?.taskID || (c.pet?.loyalty ?? 0) >= 80) &&
    c.pet?.skills.find((skill) => skill.field !== 2 && skill.func === PET_MERCY);
  const soften = capture && mercy && captureTarget.hp > 1 &&
    captureTarget.hp * 100 > captureTarget.maxHp * capture.hp;`,
		`    if (captureTarget && e.slot === captureTarget.slot) continue;`,
		`    if (captureTarget && e.slot === captureTarget.slot || focus && e.slot !== focus.slot) continue;`,
		`  if (!done && captureTarget) send("capture", captureTarget.slot`,
		`  if (!done && c.assist?.caught && !c.noEscape) {
    send("escape", -1, -1, "已抓到目标，撤退");
    return out;
  }
  const other = capture?.taskID && captureTarget && enemies.find((enemy) => enemy.slot !== captureTarget.slot);
  if (!done && other) send("attack", other.slot, -1, "先清理其他野怪");
  else if (!done && soften) send("guard", -1, -1, "防御，等待战宠削弱目标");
  else if (!done && captureTarget) send("capture", captureTarget.slot`,
		`  else if (!done && s.capture && c.capturePlace && !c.noEscape) { send("escape", -1, -1, "没有 1 级的，逃跑"); return out; }`,
		`  else if (!done && (capture || legacyCapture) && !c.noEscape) {
    const reason = capture?.attempts >= 8 ? "本场捕捉尝试已达上限" : "没有符合条件的目标";
    send("escape", -1, -1, capture ? reason + "，撤退" : "没有 1 级的，逃跑");
    return out;
  }

  const playerPlan = c.first ? s.first : s.then;
  if (!done && petHealing && !capture && !legacyCapture && !c.heldForPetHeal &&
      (c.pet?.loyalty ?? 0) >= 80 && enemies.length === 1 &&
      meF.hp < meF.maxHp * limit && ["auto", "attack"].includes(playerPlan.kind)) {
    send("guard", -1, -1, "防御，等战宠补血");
    out.heldForPetHeal = true;
  }

  if (!done && focus && aliveAllies.length > 1 && !meF.ranged && !DISABLED.has(meF.status) &&
      ["auto", "attack"].includes(playerPlan.kind)) {
    send("attack", focus.slot, -1, "合击目标：" + focus.name, "me:attack");
  }`,
		`  const petF = f(pet);
  if (c.pet && petF && petF.hp > 0) {`, `  if (c.pet && petF && petF.hp > 0) {
    if (petHealing) {
      out.pet = [petHealing.skill.slot, petF.slot];
      out.petLabel = petHealing.skill.name;
      return out;
    }
    if (captureTarget) {
      const guard = c.pet.skills.find((skill) => skill.field !== 2 && skill.id === 2);
      // A second normal hit on a companion can retarget the ranch catch.
      if (other && capture.taskID === "quest:ranch-blue") {
        out.pet = guard ? [guard.slot, petF.slot] : [-1, -1];
        return out;
      }
      const attack = other && out.kind === "attack" && c.pet.skills.find((skill) => skill.field !== 2 &&
        (skill.func === "PETSKILL_NormalAttack" || skill.id === 1));
      if (attack) out.pet = [attack.slot, out.target];
      else if (mercy && (soften && out.kind === "guard" || out.kind === "capture")) out.pet = [mercy.slot, captureTarget.slot];
      else if (guard) out.pet = [guard.slot, petF.slot];
      return out;
    }
    const petPlan = c.first ? s.petFirst : s.petThen;
    if (focus && aliveAllies.length > 1 && !petF.ranged && !DISABLED.has(petF.status) &&
        ["auto", "attack"].includes(petPlan.kind)) {
      const attack = c.pet.skills.find((skill) => skill.field !== 2 &&
        (skill.func === "PETSKILL_NormalAttack" || skill.id === 1));
      if (attack) {
        out.pet = [attack.slot, focus.slot];
        out.petKey = "pet:" + c.pet.name + ":" + attack.id;
        return out;
      }
    }`)
	if len(updatedMain) == 0 || len(updatedBattle) == 0 || len(updatedSmart) == 0 {
		return main, battle, smart
	}
	// #2540. Only STW's session-approved, receipt-driven discard list may
	// discard meat. A saved AI checkbox must not issue independent drops.
	if clean := replaceClientScript(updatedMain,
		`          if ((settings.autoBattle || quick) && loadAi(selfStatus?.name ?? "").meat) {
            for (const it of inventory.items) if (it.slot >= 9 && it.image >= 24000 && it.image <= 24044) app.net?.send({ t: "ItemDrop", slot: it.slot });
          }`, ``); clean != nil {
		updatedMain = clean
	} else {
		// A rearranged loop must not re-enable the retired preference.
		updatedMain = bytes.ReplaceAll(updatedMain, []byte(`loadAi(selfStatus?.name ?? "").meat`), []byte("false"))
	}
	return updatedMain, updatedBattle, updatedSmart
}
