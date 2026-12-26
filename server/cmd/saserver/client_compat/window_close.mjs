// Plays the server's NpcWindow kind "close" on the served client: its own
// listener and window drawing from main.js with its real shops, Mouse and Ui.
// Only images, the DOM and the connection are stubbed (#2725).
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const dir = process.argv[2];
const load = (name) => import(pathToFileURL(join(dir, name)).href);
const windowEvents = {};
globalThis.location = { search: "", hostname: "localhost" };
globalThis.addEventListener = (type, fn) => { windowEvents[type] = fn; };
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: (s) => ({ width: [...s].length * 14 }) }) }) };
const { Mouse, Ui, FONT, measure } = await load("ui.js");
const { Shop } = await load("shop.js");
const { PetSkillShop } = await load("petshop.js");
const { fillDefaults } = await load("proto.gen.js");
const shared = existsSync(join(dir, "serverwindow.js")) ? await load("serverwindow.js") : {};

const main = readFileSync(join(dir, "main.js"), "utf8");
const between = (from, to) => {
  const start = main.indexOf(from), end = main.indexOf(to, start + from.length);
  assert.ok(start >= 0 && end > start, `missing ${from}`);
  return main.slice(start, end);
};
// Top-level functions, each up to its closing brace at the line start.
const pick = (name, required = true) => {
  const start = main.indexOf(`\nfunction ${name}(`);
  if (start < 0) { assert.ok(!required, `missing ${name}`); return ""; }
  const line = main.slice(start + 1, main.indexOf("\n", start + 1));
  return line.endsWith("}") ? line + "\n" : main.slice(start + 1, main.indexOf("\n}\n", start) + 3);
};
const code = ["drawModal", "drawInputWindow", "drawNpcWindow"].map((n) => pick(n)).join("") +
  ["npcWindowLines", "drawWideWindow", "serverWindowOpen", "noteServerWindowSpot", "closeServerWindow", "closeServerWindowIfLeft"]
    .map((n) => pick(n, false)).join("") + between('c.on("NpcWindow"', 'c.on("NpcTalk"');

function harness() {
  const sent = [], quiz = [], family = [], inputs = new Set();
  const listeners = {}, on = {};
  const canvas = {
    getBoundingClientRect: () => ({ left: 0, top: 0, width: 800, height: 600 }),
    addEventListener: (type, fn) => { listeners[type] = fn; },
  };
  const mouse = new Mouse();
  mouse.attach(canvas);
  const release = windowEvents.mouseup;
  const assets = { tile: (n) => n, image: () => ({ set: 0, page: 0, ox: 0, oy: 0, x: 0, y: 0, w: 60, h: 20 }), page: () => ({}) };
  const ui = new Ui(assets, mouse);
  const c = { send: (m) => sent.push(m), on: (type, fn) => { on[type] = fn; } };
  const app = { net: c };
  class InputBox {
    value = "typed"; keys = [];
    el = { addEventListener: (_type, fn) => this.keys.push(fn) };
    constructor() { inputs.add(this); }
    focus() {}
    remove() { inputs.delete(this); }
  }
  const env = {
    ...shared, FONT, measure, InputBox, canvas, ui, app, c, mouse, sent,
    NPC_BTN: ["确  定", "取  消", "确  定", "取  消", "上一页", "下一页"],
    modal: null, modalAt: null, npcInput: null, keyPressed: new Set(), pets: null, inventory: { gold: 1000 },
    field: { floor: 1, self: { x: 5, y: 5 } }, screen: { input: null, menus: { windowOpen: () => false } },
    shop: new Shop({ reply: (win, data) => c.send({ t: "NpcWindowReply", id: win.id, seq: win.seq, button: 0, data }),
      gold: () => 1000, items: () => [], bag: () => [], freeSlots: () => 9 }),
    petSkillShop: new PetSkillShop(),
    familyWnd: () => ({ onWindow: (m) => { family.push(m.kind); return m.kind === "fmpoints"; } }),
    assist: { quizReply: (m) => { quiz.push(m.kind); return null; } }, assistFieldReady: () => true,
    setTimeout: (fn) => fn(),
  };
  new Function("env", `with (env) { ${code}\nenv.drawModal = drawModal; }`)(env);
  let mapClicks = 0;
  const h = {
    env, sent, quiz, family, inputs, ui,
    get mapClicks() { return mapClicks; },
    // What the connection hands over: absent zero fields are filled in.
    receive: (m) => on[m.t ?? "NpcWindow"](fillDefaults({ t: "NpcWindow", ...m })),
    frame(key) {
      env.keyPressed.clear();
      if (key) env.keyPressed.add(key);
      ui.begin();
      if (mouse.clicked && !env.modal && !ui.overUi()) mapClicks++; // main.js onField
      env.drawModal();
      ui.end();
      env.keyPressed.clear();
    },
    press(x, y) { listeners.mousedown({ clientX: x, clientY: y, button: 0 }); release(); },
    // A tap has no hover before it, only the mouse events the browser makes.
    tap(x, y) { mouse.x = mouse.y = -1; listeners.mousemove({ clientX: x, clientY: y }); h.press(x, y); h.frame(); listeners.mouseleave(); },
    click(x, y) { listeners.mousemove({ clientX: x, clientY: y }); h.frame(); h.press(x, y); h.frame(); },
    shown: () => ui.quads.length + ui.texts.length,
    hit(id) {
      const box = ui.hits.find((b) => b.id === id);
      assert.ok(box, `missing ${id}`);
      return [(box.x1 + box.x2) / 2, (box.y1 + box.y2) / 2];
    },
    closed(what) {
      h.frame();
      assert.equal(env.modal, null, `${what}: window gone`);
      assert.equal(env.shop.open || env.petSkillShop.open, false, `${what}: shops closed`);
      assert.equal(h.shown(), 0, `${what}: nothing drawn`);
      assert.ok(!ui.hits.some((b) => b.id === "modal-block"), `${what}: map no longer covered`);
      assert.equal(inputs.size, 0, `${what}: input box removed`);
    },
  };
  return h;
}

const skillShop = "1|技能店|欢迎|攻击|10|说明|";
const kinds = {
  message: { kind: "message", buttons: 12, text: "要登记吗？" },
  plain: { kind: "", buttons: 1, text: "你好" },
  select: { kind: "select", buttons: 2, text: "1\n选哪个？\nA\nB\n" },
  widemessage: { kind: "widemessage", buttons: 12, text: "本次仅授权购买一张羽毛？" },
  input: { kind: "input", buttons: 1, text: "答案？" },
  wideinput: { kind: "wideinput", buttons: 1, text: "留言" },
  shopMenu: { t: "ShopWindow", mode: "menu", title: "道具店", msg: "欢迎" },
  shopBuy: { t: "ShopWindow", mode: "buy", title: "道具店", items: [] },
  petskillshop: { kind: "petskillshop", text: skillShop },
  petskillslot: { kind: "petskillslot", text: "0" },
};
const close = (id, seq) => ({ id, seq, kind: "close" });
const winOf = (h) => ({ npc: h.env.modal?.win, shop: h.env.shop.win, petskill: h.env.petSkillShop.win })[h.env.modal?.kind];
const stays = (h, id, seq, what) => {
  assert.equal(winOf(h)?.id, id, what);
  assert.equal(winOf(h)?.seq, seq, what);
};
const pets = { pets: [{ slot: 0, name: "宠", level: 1, maxHp: 9, maxSkill: 7, skills: [] }] };

const failures = [];
const check = (name, run) => {
  try { run(harness()); } catch (e) { failures.push(`${name}: ${e.message.split("\n")[0]}`); }
};

for (const [name, win] of Object.entries(kinds)) {
  const open = (h, id = 7, seq = 30) => { h.env.pets = pets; h.receive({ ...win, id, seq }); h.frame(); };
  check(`${name} closes`, (h) => {
    open(h);
    h.tap(20, 20);
    assert.equal(h.mapClicks, 0, "the open window covers the map");
    assert.ok(h.shown() > 0);
    h.receive(close(7, 30));
    h.closed(name);
    h.tap(400, 300);
    assert.equal(h.mapClicks, 1, "a tap reaches the map");
    h.click(400, 300);
    assert.equal(h.mapClicks, 2, "a mouse click reaches the map");
    h.receive(close(7, 30));
    h.closed("repeated close");
    h.frame("Escape");
    h.frame("Enter");
    assert.deepEqual(h.sent, [], "closing sends no reply");
    open(h, 8, 31);
    stays(h, 8, 31, "the next window opens");
    assert.ok(h.shown() > 0);
  });
  check(`${name} ignores other windows' close`, (h) => {
    open(h);
    const before = JSON.stringify(h.env.modal), drawn = h.shown();
    for (const m of [close(8, 30), close(7, 29), close(8, 29), close(0, 0)]) h.receive(m);
    h.frame();
    stays(h, 7, 30, "still the same window");
    assert.equal(JSON.stringify(h.env.modal), before);
    assert.equal(h.shown(), drawn);
    assert.deepEqual(h.sent, []);
  });
  check(`${name} survives a late close`, (h) => {
    h.receive({ kind: "message", buttons: 12, text: "旧", id: 7, seq: 30 });
    open(h, 7, 31);
    h.receive(close(7, 30));
    h.frame();
    stays(h, 7, 31, "same NPC, newer window");
    open(h, 9, 30);
    h.receive(close(7, 30));
    h.receive(close(7, 31));
    h.frame();
    stays(h, 9, 30, "another NPC's window");
    assert.deepEqual(h.sent, []);
  });
  check(`a new window replaces ${name} as before`, (h) => {
    open(h);
    h.receive({ kind: "message", buttons: 1, text: "新", id: 9, seq: 40 });
    h.receive(close(7, 30));
    h.frame();
    stays(h, 9, 40, "new window stays");
    h.tap(...h.hit("npc-btn0"));
    assert.deepEqual(h.sent, [{ t: "NpcWindowReply", id: 9, seq: 40, button: 1, data: "" }], "and still answers once");
    assert.equal(h.env.modal, null);
  });
}

check("close without a window", (h) => {
  h.receive(close(7, 30));
  h.receive(close(0, 0));
  h.closed("no window");
  h.tap(400, 300);
  assert.equal(h.mapClicks, 1);
  assert.deepEqual(h.sent, []);
});
check("a press just before the close answers nothing", (h) => {
  h.receive({ ...kinds.message, id: 7, seq: 30 });
  h.frame();
  h.press(...h.hit("npc-btn2"));
  h.receive(close(7, 30));
  h.closed("pressed");
  assert.deepEqual(h.sent, []);
  assert.equal(h.mapClicks, 0, "that press does not fall through to the map");
});
check("canned skill slots close without giving the answer back", (h) => {
  h.env.pets = pets;
  h.receive({ ...kinds.petskillslot, id: 0, seq: 50 });
  h.frame();
  h.receive(close(0, 50));
  h.frame("Escape");
  h.closed("canned");
  assert.deepEqual(h.sent, [], "no -1");
});
check("notices and questions of the client itself stay", (h) => {
  h.receive({ ...kinds.shopMenu, id: 7, seq: 30 });
  for (const modal of [{ kind: "msg", lines: ["提示"] }, { kind: "yesno", text: "登出？", then() {} }]) {
    h.env.modal = modal;
    h.receive(close(7, 30));
    h.receive(close(0, 0));
    assert.equal(h.env.modal, modal);
  }
});
check("family windows and the quiz never see a close", (h) => {
  h.receive({ kind: "fmpoints", id: 0, seq: 60 });
  assert.deepEqual(h.family, ["fmpoints"]);
  for (const seq of [60, 284, 285]) h.receive(close(0, seq));
  h.closed("family");
  assert.deepEqual([h.family, h.quiz], [["fmpoints"], []]);
});
check("an old connection cannot close the current window", (h) => {
  h.receive({ ...kinds.message, id: 7, seq: 30 });
  h.env.app.net = {};
  h.receive(close(7, 30));
  stays(h, 7, 30, "window of the new connection");
});

// The trio training windows (#2710): the confirmation has its own seq and no NPC.
const consent = { ...kinds.widemessage, seq: 100000000 };
for (const why of ["expired", "paused", "moved"]) {
  check(`purchase confirmation ${why}`, (h) => {
    h.receive(consent);
    h.frame();
    h.receive(close(0, 100000000));
    h.closed(why);
    h.tap(400, 300);
    assert.deepEqual([h.sent, h.mapClicks], [[], 1]);
    h.receive({ ...consent, seq: 100000001 });
    h.receive(close(0, 100000000));
    h.frame();
    stays(h, 0, 100000001, "the renewed confirmation");
    h.tap(...h.hit("npc-btn2"));
    assert.equal(h.sent.length, 1, "one answer");
    assert.equal(h.sent[0].seq, 100000001);
  });
}
check("registration finished", (h) => {
  h.receive({ kind: "message", id: 77, seq: 9, buttons: 12, text: "要登记吗" });
  h.receive({ kind: "message", id: 77, seq: 9, buttons: 1, text: "登记完成" });
  h.receive(close(77, 9));
  h.closed("registered");
  h.tap(400, 300);
  assert.deepEqual([h.sent, h.mapClicks], [[], 1]);
});

assert.deepEqual(failures, [], `${failures.length} failed:\n${failures.join("\n")}`);
console.log("window close ok");
