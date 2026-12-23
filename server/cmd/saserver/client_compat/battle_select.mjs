// Drives the patched main.js NpcWindow listener and window drawing with the
// two menus GMSV sends for several rescue targets (#102).
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const main = readFileSync(0, "utf8");
const slice = (from, to) => {
  const start = main.indexOf(from);
  const end = main.indexOf(to, start + from.length);
  assert.ok(start >= 0 && end > start, `missing ${from}`);
  return main.slice(start, end);
};
const listener = slice('c.on("NpcWindow"', 'c.on("ShopWindow"');
const drawModal = slice("function drawModal() {", "\n/**");
const drawNpcWindow = slice("function drawNpcWindow(", "\n// -----");
assert.ok(drawNpcWindow.includes("npc-swap"), "the window must offer the other menu");

const join = { id: 0, kind: "select", seq: 21, buttons: 2, text: "1\n加入谁的战斗呢？\nA\nC\n" };
const watch = { id: 0, kind: "select", seq: 24, buttons: 2, text: "1\n观看谁的战斗呢？\nA\nB\nC\n" };

function harness() {
  const sent = [];
  let click = "";
  const labels = [];
  const env = {
    modal: null, npcInput: null, keyPressed: new Set(), FONT: { WHITE: 0, YELLOW: 1 },
    NPC_BTN: ["确  定", "取  消", "确  定", "取  消", "上一页", "下一页"],
    shop: { close() {} }, petSkillShop: { close() {} }, familyWnd: () => null,
    npcWindowLines: (text) => text.split("\n"),
    // #660: closing a server window when the character walks away is covered by client/test/serverwindow.test.ts.
    noteServerWindowSpot() {}, closeServerWindowIfLeft() {}, closeServerWindow() {}, closesWindow: () => false,
    app: { net: { send: (m) => sent.push(m) } },
    ui: {
      window() {}, hitBox: () => true, clicked: (id) => id === click,
      text(_x, _y, label, _font, id) { labels.push(label); return id !== undefined && id === click; },
    },
  };
  let on;
  env.c = { ...env.app.net, on(type, fn) { assert.equal(type, "NpcWindow"); on = fn; } };
  env.app.net = env.c;
  const body = `${listener}; ${drawNpcWindow.replace("function drawNpcWindow(", "env.drawNpcWindow = function (")}
    ${drawModal.replace("function drawModal() {", "env.drawModal = function () {")}`;
  new Function("env", `with (env) { ${body} }`)(env);
  return {
    env, sent, labels,
    receive: (m) => on(m),
    frame(id = "") { click = id; labels.length = 0; env.drawModal(); click = ""; },
  };
}

{ // A stale connection cannot replace a current window.
  const h = harness();
  h.receive(join);
  h.env.app.net = {};
  h.receive(watch);
  assert.equal(h.env.modal.win.seq, 21);
  assert.ok(!h.env.modal.alt);
  assert.deepEqual(h.sent, []);
}
{ // Both menus stay available; the join menu is shown first.
  const h = harness();
  h.receive(join);
  h.receive(watch);
  assert.equal(h.env.modal.win.seq, 21);
  assert.equal(h.env.modal.alt.win.seq, 24);
  h.frame();
  assert.ok(h.labels.includes("C") && h.labels.includes("观  战") && !h.labels.includes("B"));
  assert.equal(h.sent.length, 0);
  h.frame("npc-sel2"); // C, the second join entry
  assert.deepEqual(h.sent, [{ t: "NpcWindowReply", id: 0, seq: 21, button: 0, data: "2" }]);
  assert.equal(h.env.modal, null, "answering one menu closes both");
}
{ // Switch to the watch menu and choose from the list it shows.
  const h = harness();
  h.receive(join);
  h.receive(watch);
  h.frame("npc-swap");
  assert.equal(h.env.modal.win.seq, 24);
  h.frame();
  assert.ok(h.labels.includes("B") && h.labels.includes("参  战"));
  h.frame("npc-sel2"); // B, the second watch entry
  assert.deepEqual(h.sent, [{ t: "NpcWindowReply", id: 0, seq: 24, button: 0, data: "2" }]);
  assert.equal(h.env.modal, null);
}
{ // Switch back and cancel: one cancel reply, both closed.
  const h = harness();
  h.receive(join);
  h.receive(watch);
  h.frame("npc-swap");
  h.frame("npc-swap");
  assert.equal(h.env.modal.win.seq, 21);
  h.frame("npc-btn1");
  assert.deepEqual(h.sent, [{ t: "NpcWindowReply", id: 0, seq: 21, button: 2, data: "" }]);
  assert.equal(h.env.modal, null);
}
{ // A watch menu on its own and other windows replace the modal as before.
  const h = harness();
  h.receive(watch);
  assert.equal(h.env.modal.win.seq, 24);
  assert.equal(h.env.modal.alt, undefined);
  h.frame();
  assert.ok(!h.labels.includes("参  战"));
  h.receive(join);
  h.receive({ id: 5, kind: "message", seq: 1, buttons: 1, text: "hello" });
  assert.equal(h.env.modal.win.id, 5);
  assert.equal(h.env.modal.alt, undefined);
}
{ // A subsequent wide NPC message replaces both lists, even after switching.
  const h = harness();
  h.receive(join);
  h.receive(watch);
  h.frame("npc-swap");
  h.receive({ id: 9, kind: "widemessage", seq: 15, buttons: 4, text: "items" });
  assert.equal(h.env.modal.win.id, 9);
  assert.equal(h.env.modal.alt, undefined);
  assert.equal(h.sent.length, 0);
  h.receive(watch);
  assert.equal(h.env.modal.win.seq, 24);
  assert.equal(h.env.modal.alt, undefined);
}
console.log("battle select menus ok");
