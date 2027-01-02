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
			!strings.Contains(battle.Body.String(), "this.host.tacticFallback?.(cmd.tacticFallback)") ||
			!strings.Contains(battle.Body.String(), "this.stwChoice = { turn: this.turns + 1") {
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
		for _, marker := range []string{"waitForPlayer: true", "assist.enterWorld(selfStatus.name)", "assist.leaveWorld()", "if (app.net === c) assist.serverError(m);", "if (app.net === c) assist.marked(m);", "stwPowered: () => assist.powered", "if (on && !assist.powered) return;"} {
			if !strings.Contains(src, marker) {
				t.Fatalf("missing STW login guard %q", marker)
			}
		}
		battleGate := fragment("const quick = assist.powered", "assist.battleStarted") + "\nconst host = {\n" +
			fragment("auto: () => assist.powered", "assistOptions:") + "\n};"
		for _, enabled := range []string{"false", "true"} {
			check := "const settings = {quickBattle:true,autoBattle:true}, m = {}, assist = {powered:" + enabled + "};\n" +
				battleGate + "\nif (quick !== assist.powered || host.auto() !== assist.powered) throw Error('STW gate');" +
				"\nm.pvp = true; if (host.auto()) throw Error('duel used legacy AI');" +
				"\nm.pvp = false; m.watch = true; if (host.auto()) throw Error('spectator commanded');"
			if out, err := exec.Command(node, "-e", check).CombinedOutput(); err != nil {
				t.Fatalf("STW battle gate: %v\n%s", err, out)
			}
		}
		if strings.Contains(src, "this.encountFrame(f, now);") || !strings.Contains(src, "assist.chooseEncounter(2)") {
			t.Fatal("encounter movement must use the STW controls")
		}
		if strings.Contains(src, "aiSettings: () => loadAi(") || strings.Contains(src, "saveAi(") ||
			!strings.Contains(src, "aiSettings: () => assist.policy.stwActions,") ||
			!strings.Contains(battle.Body.String(), "if (this.pvp || this.watch || !assist?.stw) return;") {
			t.Fatal("battle must use STW actions only, without legacy preferences")
		}
		if strings.Contains(src, "aiMemory: ()") || strings.Contains(battle.Body.String(), "this.host.aiMemory(") ||
			strings.Contains(battle.Body.String(), "mem.observe(") || strings.Contains(battle.Body.String(), "mem.save(") ||
			strings.Contains(battle.Body.String(), "smartChoose(s,") || !strings.Contains(battle.Body.String(), "const cmd = stwCommand(s,") {
			t.Fatal("live client must not score actions or persist legacy learning on turn results")
		}
		mainJS := src
		grid := httptest.NewRecorder()
		handler.ServeHTTP(grid, httptest.NewRequest(http.MethodGet, "/dist/field-upstream.js", nil))
		src = grid.Body.String()
		gridMethod := fragment("  screenToGrid(sx", "\n  }") + "\n  }"
		src = mainJS
		// Exercise exactly the patched callbacks, including the final send
		// after ItemWindow's native animation. No real mail or network.
		workshop := `
const assert = require("node:assert/strict"), sent = [];
const app = {net:{send:msg=>sent.push(msg)}}, selfStatus={name:"A"}, inventory={gold:30};
class FieldScreen {}
const screen=new FieldScreen(), addressBook=[{slot:0,used:true}];
const bag = {mix:new Map(),host:{notice:()=>{}},startMix(p,s){
  this.anim={pet:p.slot,skill:s.slot};return true;
}};
const letter={unread:true}, lights=[];
const mail={book:addressBook,key:"sa.mail.A",history:new Map([[0,[letter]]]),save(){},
  anyUnread:()=>letter.unread,host:{lamp:v=>lights.push(v)}};
screen.menus={mail,items:bag,host:{dropGold:n=>sent.push(n)}};
const host={
` + fragment("  teamInbox(card", "  teamReady:") + fragment("  workshopBusy:", "  teamJoin()") +
			fragment("petSkill: (pet, skill, data) => {", "    petState:") + `
  teamReady:()=>true,guardConnection:()=>app.net
};
const card=addressBook[0];
assert.equal(host.teamInbox({...card}),undefined);
assert.equal(host.teamInbox(card)[0],letter);
assert.equal(letter.unread,true);
assert.equal(host.teamInbox(card,letter,"read"),true);
assert.equal(host.teamInbox(card,{...letter},"delete"),false);
assert.equal(host.teamInbox(card,letter,"delete"),true);
assert.deepEqual(lights,[false,false]);
assert.deepEqual(host.teamInbox(card),[]);
assert.equal(host.placeGold(30),false);
assert.equal(host.placeGold(1.2),false);
assert.equal(host.placeGold(29),true);
const marks=[{slot:9},{slot:53}];
let valid=true;
assert.ok(host.startMix({},{id:200},marks,()=>valid));
assert.equal(bag.anim.pet,0);
assert.equal(bag.anim.skill,0);
assert.equal(bag.mix.get(53),1);
assert.equal(host.startMix({},{id:201},marks,()=>true),false);
valid=false;
host.petSkill(0,0,"9|53");
assert.deepEqual(sent,[29]);
assert.equal(bag.mix.size,0);
assert.equal(bag.anim,null);
assert.ok(host.startMix({slot:3},{slot:2,id:201},marks,()=>true));
assert.equal(bag.mix.get(53),2);
host.petSkill(3,2,"9|53");
assert.deepEqual(sent[1],{t:"PetSkillUse",pet:3,skill:2,data:"9|53"});
`
		if out, err := exec.Command(node, "-e", workshop).CombinedOutput(); err != nil {
			t.Fatalf("STW mail or workshop: %v\n%s", err, out)
		}
		program := `
const assert = require("node:assert/strict");
const ETC = {PARTY: 1, DUEL: 2, CARD: 8, TRADE: 16}, WebSocket = { OPEN: 1 };
const field = {self: {}}, selfStatus = {}, settings = {mute: false, hideOthers: false, showExp: true};
const pets = null, mouse = {x: 400, y: 324}, ui = {overUi: () => false};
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
` + fragment("  state: () => ({", "  takeMovement:") + `
};
assert.equal(host.getStwOptions().chatReady, false);
assert.equal(host.rideQuery(), false);
assert.equal(host.stwStatus(), "");
assert.equal(host.state().cursor, null);
assert.equal(host.state().gameTime, "");
screen = new FieldScreen();
screen.menus = {trade:{}, vendor:{}, windowOpen: () => false};
screen.panel = { canSend: () => true, host: {
` + fragment("    setEtc: (flags) =>", "    setEtcLocal:") + `
` + fragment("    rideQuery: () =>", "\n") + `
  walking: () => false,
  hidden: () => screen.menus.windowOpen() || !!modal,
  dayClock: () => ({phase: 2, seconds: 125}),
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
assert.equal(host.setStwOption("minimap", true), true);
assert.equal(host.getStwOptions().minimap, true);
assert.equal(host.setStwOption("minimap", true), true);
assert.equal(saves, 4);
assert.equal(applies, 3);
settings.minimap = false;
assert.equal(host.getStwOptions().minimap, false);
assert.equal(host.setStwOption("minimap", "false"), false);
assert.equal(settings.minimap, false);
selfStatus.detail = ["攻击 30", "声望 123　DP 4"];
assert.equal(host.stwStatus(), "声望 123　DP 4");
assert.equal(host.state().gameTime, "夜间，距早晨 02:05");
Object.assign(field, {width:100, height:80, self:{pos:()=>[63,21]},
` + gridMethod + `
});
assert.deepEqual(host.state().cursor, {x:63, y:21});
mouse.x += 64;
assert.deepEqual(host.state().cursor, {x:64, y:22});
mouse.x -= 64;
field.width = 63;
assert.equal(host.state().cursor, null);
field.width = 100;
ui.overUi = () => true;
assert.equal(host.state().cursor, null);
ui.overUi = () => false;
screen.panel.host.walking = () => true;
assert.equal(host.rideQuery(), false);
screen.panel.host.walking = () => false;
screen.menus.windowOpen = () => true;
assert.equal(host.state().cursor, null);
assert.equal(host.rideQuery(), false);
screen.menus.windowOpen = () => false;
screen.panel.etcOpen = true;
assert.equal(host.rideQuery(), false);
screen.panel.etcOpen = false;
let ready = true;
screen.panel.canSend = () => { const accepted = ready; ready = false; return accepted; };
assert.equal(host.rideQuery(), true);
assert.equal(host.rideQuery(), false);
assert.deepEqual(sent.splice(0), [{t:"RideQuery"}]);
screen.panel.canSend = () => true;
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
const FONT_PAL = Array.from({length:10}, (_, i) => "color" + i);
for (const invalid of [" ", "换\n行", "日".repeat(121)]) assert.ok(host.fillChatDraft(invalid));
assert.equal(host.fillChatDraft("组队出发"), "");
assert.ok(host.fillChatDraft("不可覆盖"));
assert.equal(screen.input.el.value, "组队出发");
screen.input.el.value = "";
assert.equal(host.fillChatDraft("改用原输入框"), "");
assert.equal(screen.input.el.value, "改用原输入框");
assert.ok(host.fillChatDraft("拒绝覆盖", 3));
assert.notEqual(settings.chatColor, 3);
screen.input.el.value = "";
screen.input.el.style = {};
assert.ok(host.fillChatDraft("非法颜色", 10));
assert.equal(host.fillChatDraft("检查颜色", 3), "");
assert.equal(screen.input.el.style.color, "color3");
assert.equal(settings.chatColor, 3);
assert.equal(sent.length, 0);
assert.equal(host.sendNearby("保留草稿"),false);
screen.input = null;
screen.channel = "world";
settings.voice = 2;
for (const invalid of [" ", " /npc 测试", "/tell 私信", "行一\n行二", "字".repeat(121)]) assert.equal(host.sendNearby(invalid),false);
assert.equal(host.sendNearby("越界颜色",10),false);
assert.equal(host.sendNearby("招募",4),true);
assert.deepEqual(sent.splice(0),[{t:"Chat",channel:"near",text:"招募",color:4,area:2}]);
assert.equal(screen.channel,"world");
assert.equal(settings.chatColor,3);
const quizWindows = [];
const assist = {quizReply(m) {
  quizWindows.push(m.seq);
  // Even a faulty resolver must not let a registration response escape.
  return {button:0,selection:"2"};
}};
let npcInput=null;
const handle = m => {
` + fragment("      if (m.seq === 284) {", "      npcInput?.remove();") + `
};
handle({id:7,seq:284});
assert.deepEqual(quizWindows,[284]);
assert.deepEqual(sent,[]);
handle({id:7,seq:285});
assert.deepEqual(sent.splice(0),[{t:"NpcWindowReply",id:7,seq:285,button:0,data:"2"}]);
npcInput = {};
handle({id:7,seq:285});
npcInput = null;
battle = {};
handle({id:7,seq:285});
assert.deepEqual(quizWindows,[284,285]);
assert.deepEqual(sent,[]);
assert.equal(host.sendNearby("战斗中"),false);
screen.input = null;
assert.equal(host.rideQuery(), false);
assert.equal(host.state().cursor, null);
assert.equal(host.getStwOptions().chatReady, false);
assert.equal(host.setStwOption("party", true), false);
battle = null;
app.net = null;
assert.equal(host.rideQuery(), false);
receive({flags:1});
assert.equal(etcFlag, 1024);
assert.equal(host.getStwOptions().flagsReady, false);
assert.deepEqual(sent, []);
`
		if out, err := exec.Command(node, "-e", program).CombinedOutput(); err != nil {
			t.Fatalf("STW host callbacks: %v\n%s", err, out)
		}

		// A list from the last connection must not stand in for this one (#2822).
		program = `import assert from "node:assert/strict";
let received;
const lists = [], assist = {setCatalog: (...list) => lists.push(list)};
const c = {on: (_, fn) => received = fn}, app = {net: {}};
` + fragment(`    c.on("AssistCatalog",`, "\n") + `
received({scripts: [{id: "old"}]});
app.net = null;
received({scripts: [{id: "old"}]});
assert.deepEqual(lists, []);
app.net = c;
received({scripts: [{id: "new"}], checkSeq: 3});
received({});
assert.deepEqual(lists, [[[{id: "new"}], [], 3], [[], [], undefined]]);
`
		if out, err := exec.Command(node, "--input-type=module", "-e", program).CombinedOutput(); err != nil {
			t.Fatalf("script list from another connection: %v\n%s", err, out)
		}

		// Run the actual socket callback with MailWindow.receive. Disabling
		// notifications must leave history, unread lamp and the reply hook intact.
		onMail := fragment(`    c.on("MailRecv",`, "\n    });") + "\n    });"
		mail := httptest.NewRecorder()
		handler.ServeHTTP(mail, httptest.NewRequest(http.MethodGet, "/dist/mail.js", nil))
		src = mail.Body.String()
		ui := func(module string) string {
			for _, match := range overlayModuleURL.FindAllString(module, -1) {
				if strings.HasPrefix(match, "ui.js") {
					return strings.TrimRight(match, "\"'")
				}
			}
			t.Fatal("missing ui.js import")
			return ""
		}
		if ui(src) != ui(mainJS) {
			t.Fatal("mail and main must share the same UI module")
		}
		mailCheck := `
const assert = require("node:assert/strict");
const HISTORY_MAX = 20, FONT = {WHITE:1}, audio = { se: n => tones.push(n) };
const tones = [], banners = [], unread = [], replies = [];
let received, saves = 0;
const c = {on: (_, fn) => received = fn}, app = { net: c };
const assist = {policy:{}, teamMail: m => replies.push(m)};
const window = {
  book:[{name:"同伴"}], history:new Map(), save() {saves++},
  host:{chat: t => banners.push(t), lamp: on => unread.push(on)},
` + fragment("  receive(index", "\n  }") + `
  }
};
const mailWnd = () => window;
` + onMail + `
const note = {index:0, date:"1/1", text:"来信", petSprite:-1, itemImage:-1};
received(note);
assist.policy.mailDisplay = false;
const parcel = {...note, text:"附件", petName:"信使", petLevel:3, petSprite:12, itemImage:77};
received(parcel);
received(note);
assert.deepEqual(banners, ["收到同伴送来的邮件！"]);
assert.deepEqual(tones, [101]);
assert.deepEqual(replies, [note, parcel, note]);
assert.deepEqual(unread, [true, true, true]);
assert.equal(saves, 3);
assert.deepEqual(window.history.get(0)[1], {
  date:"1/1", text:"附件", unread:true, pet:{sprite:12, level:3, name:"信使"}, item:77,
});
assist.policy.mailDisplay = true;
received(parcel);
assert.deepEqual(banners, ["收到同伴送来的邮件！", "收到同伴送来的宠物邮件！"]);
assert.deepEqual(tones, [101, 101]);
app.net = null;
received(note);
assert.equal(saves, 4);
assert.equal(replies.length, 4);
assert.equal(tones.length, 2);
`
		if out, err := exec.Command(node, "-e", mailCheck).CombinedOutput(); err != nil {
			t.Fatalf("STW mail notifications: %v\n%s", err, out)
		}

		// Exercise the settings module supplied by the compatibility layer,
		// including an old preference that enabled both modes.
		menu := httptest.NewRecorder()
		handler.ServeHTTP(menu, httptest.NewRequest(http.MethodGet, "/dist/menus.js", nil))
		src = menu.Body.String()
		if !strings.Contains(src, "STW 已关闭") || !strings.Contains(src, "this.host.stwPowered()) { this.systemOpen = false; this.host.assistSettings();") ||
			strings.Count(src, "if (!this.host.stwPowered()) return;") != 2 {
			t.Fatal("missing STW lock on menu or shortcuts")
		}
		for _, old := range []string{"new AiWindow(", "this.ai.", "this.menus.ai."} {
			if strings.Contains(src, old) || strings.Contains(mainJS, old) {
				t.Fatalf("legacy editor still mounted or handling input: %s", old)
			}
		}
		for _, method := range []string{"choices", "actionName", "targetsFor"} {
			if !strings.Contains(mainJS, "AiWindow.prototype."+method) {
				t.Fatalf("missing client action metadata helper %s", method)
			}
		}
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
