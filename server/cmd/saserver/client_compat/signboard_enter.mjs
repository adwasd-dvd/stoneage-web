// Enter closes a sign and nothing else that merely looks like one (#2763):
// the served client's own listener, window drawing, Mouse and Ui, with only
// images, the DOM and the connection stubbed.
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
const { fillDefaults } = await load("proto.gen.js");
const shared = existsSync(join(dir, "serverwindow.js")) ? await load("serverwindow.js") : {};

const main = readFileSync(join(dir, "main.js"), "utf8");
const pick = (name, required = true) => {
  const start = main.indexOf(`\nfunction ${name}(`);
  if (start < 0) { assert.ok(!required, `missing ${name}`); return ""; }
  const line = main.slice(start + 1, main.indexOf("\n", start + 1));
  return line.endsWith("}") ? line + "\n" : main.slice(start + 1, main.indexOf("\n}\n", start) + 3);
};
const from = main.indexOf('c.on("NpcWindow"'), to = main.indexOf('c.on("ShopWindow"', from);
assert.ok(from >= 0 && to > from, "missing the window listener");
const code = ["drawModal", "drawInputWindow", "drawNpcWindow"].map((n) => pick(n)).join("") +
  ["npcWindowLines", "drawWideWindow", "serverWindowOpen", "noteServerWindowSpot", "closeServerWindow", "closeServerWindowIfLeft"]
    .map((n) => pick(n, false)).join("") + main.slice(from, to);

function harness() {
  const sent = [], listeners = {}, on = {};
  const mouse = new Mouse();
  mouse.attach({ getBoundingClientRect: () => ({ left: 0, top: 0, width: 800, height: 600 }),
    addEventListener: (type, fn) => { listeners[type] = fn; } });
  const release = windowEvents.mouseup;
  const ui = new Ui({ tile: (n) => n, image: () => ({ set: 0, page: 0, ox: 0, oy: 0, x: 0, y: 0, w: 60, h: 20 }), page: () => ({}) }, mouse);
  const c = { send: (m) => sent.push(m), on: (type, fn) => { on[type] = fn; } };
  const env = {
    ...shared, FONT, measure, ui, c, mouse, app: { net: c }, canvas: {},
    InputBox: class { value = ""; el = { addEventListener() {} }; focus() {} remove() {} },
    NPC_BTN: ["确  定", "取  消", "确  定", "取  消", "上一页", "下一页"],
    modal: null, modalAt: null, npcInput: null, keyPressed: new Set(), pets: null, inventory: { gold: 0 },
    field: { floor: 1, self: { x: 5, y: 5 } }, screen: { input: null, menus: { windowOpen: () => false } },
    shop: { close() {}, open: false }, petSkillShop: { close() {}, open: false }, familyWnd: () => null,
    assist: { quizReply: () => null }, assistFieldReady: () => true, setTimeout: (fn) => fn(),
  };
  new Function("env", `with (env) { ${code}\nenv.drawModal = drawModal; }`)(env);
  const h = {
    env, sent, ui, mapClicks: 0,
    receive: (m) => on.NpcWindow(fillDefaults({ t: "NpcWindow", ...m })),
    frame(...keys) {
      env.keyPressed = new Set(keys);
      ui.begin();
      if (mouse.clicked && !env.modal && !ui.overUi()) h.mapClicks++;
      env.drawModal();
      ui.end();
      env.keyPressed.clear();
    },
    press(id) {
      const box = ui.hits.find((b) => b.id === id);
      assert.ok(box, `missing ${id}`);
      const at = { clientX: (box.x1 + box.x2) / 2, clientY: (box.y1 + box.y2) / 2, button: 0 };
      listeners.mousemove(at); h.frame(); listeners.mousedown(at); release();
    },
  };
  return h;
}

const text = "　　　　　　＜　看板　＞\n往卡鲁他那的航空站。\n使用金额是1000s。";
const sign = { id: 9, seq: -2, kind: "message", buttons: 1, text };
const ok = { t: "NpcWindowReply", id: 9, seq: -2, button: 1, data: "" };
const open = (win) => { const h = harness(); h.receive(win); h.frame(); assert.ok(h.env.modal, "the window opens"); return h; };
const done = (h, sent, what) => {
  h.frame(); h.frame("Enter");
  assert.equal(h.env.modal, null, `${what}: closed`);
  assert.deepEqual(h.sent, sent, `${what}: replies`);
  assert.equal(h.mapClicks, 0, `${what}: the map gets no click`);
};
const failures = [];
const check = (name, run) => { try { run(); } catch (e) { failures.push(`${name}: ${e.message}`); } };

check("Enter closes a sign", () => { const h = open(sign); h.frame("Enter"); done(h, [ok], "Enter"); });
check("OK closes a sign", () => { const h = open(sign); h.press("npc-btn0"); h.frame(); done(h, [ok], "OK"); });
check("Enter with a click in the same frame", () => { const h = open(sign); h.press("npc-btn0"); h.frame("Enter"); done(h, [ok], "both"); });
check("Enter with Escape in the same frame", () => { const h = open(sign); h.frame("Enter", "Escape"); done(h, [ok], "Enter and Escape"); });
check("Escape closes without a reply", () => { const h = open(sign); h.frame("Escape"); done(h, [], "Escape"); });
check("a sign over an open window", () => {
  const h = open({ id: 7, seq: 261, kind: "message", buttons: 12, text: "要付 100 石币吗？" });
  h.receive(sign); h.frame(); h.frame("Enter"); done(h, [ok], "covering sign");
});
// None of these may take Enter: they can charge, hand things over or go on.
for (const [name, win] of Object.entries({
  "script OK (seq 0)": { seq: 0 }, "notice (seq -1)": { seq: -1 }, "pet shop OK": { seq: 261 }, "OK page of a quest": { seq: 238 },
  "yes or no": { seq: 262, buttons: 12 }, "next page": { seq: 231, buttons: 32 }, "sign number, yes or no": { buttons: 12 },
  "sign number, OK and cancel": { buttons: 3 }, "sign number, menu": { kind: "select", buttons: 2, text: "1\n选哪个？\nA\nB" },
  "sign number, wide": { kind: "widemessage" }, "sign number, input": { kind: "input" },
})) {
  check(`${name} ignores Enter`, () => {
    const h = open({ ...sign, ...win });
    h.frame("Enter"); h.frame();
    assert.ok(h.env.modal, "still open");
    assert.deepEqual(h.sent, [], "no reply");
  });
}
check("a full board keeps its last line above OK", () => {
  const lines = Array.from({ length: 8 }, (_, i) => `第${i + 1}行`);
  const h = open({ ...sign, text: lines.join("\n") });
  const drawn = h.ui.texts.map((t) => t.text ?? t.s);
  for (const l of lines) assert.ok(drawn.includes(l), `${l} is drawn`);
  const y = (s) => h.ui.texts.find((t) => (t.text ?? t.s) === s).y;
  assert.ok(y("第8行") + 14 <= y("确  定"), "the last line is clear of OK");
});
assert.deepEqual(failures, []);
