// Run with Node (no browser assets). Extract the production modal handlers,
// supplying only the drawing calls, actor position and outgoing wire recorder.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { stripTypeScriptTypes } from "node:module";
import test from "node:test";
import { leftWindowSpot, closesWindow } from "../src/serverwindow.ts";

const source = readFileSync(new URL("../src/main.ts", import.meta.url), "utf8");
function part(start: string, end: string): string {
  const at = source.indexOf(start), until = source.indexOf(end, at + 1);
  assert.ok(at >= 0 && until > at);
  return source.slice(at, until);
}
function fixture(flag?: boolean) {
  const win = { id: 0, seq: 100000000, kind: "widemessage", cancelOnClose: flag };
  const sent: unknown[] = [];
  const body = `
    let modal = { kind: "npc", win }, modalAt = { floor: 1000, x: 50, y: 60 };
    const field = { floor: 1000, self: { x: 50, y: 60 } };
    const keyPressed = new Set(), app = { net: { send: (msg) => sent.push(msg) } };
    const ui = { hitBox() {} }, npcInput = null, shop = { close() {} }, petSkillShop = shop;
    let button = 0;
    function drawWideWindow() { return button; }
    ${stripTypeScriptTypes(part("function serverWindowOpen(", "// 道具店"))}
    ${stripTypeScriptTypes(part("function drawModal(", "/**"))}
    return { drawModal, keyPressed, field, setButton: (value) => button = value, current: () => modal,
      serverClose: (reply) => { if (closesWindow(modal?.win, reply)) closeServerWindow(); } };
  `;
  const modal = new Function("win", "sent", "leftWindowSpot", "closesWindow", body)(win, sent, leftWindowSpot, closesWindow);
  const reply = (button: number) => [{ t: "NpcWindowReply", id: win.id, seq: win.seq, button, data: "" }];
  return { ...modal, win, sent, reply };
}

test("Escape revokes the same opted-in confirmation exactly once, even with a click on the same frame", () => {
  const f = fixture(true);
  f.keyPressed.add("Escape"); f.setButton(4);
  f.drawModal(); f.drawModal();
  assert.equal(f.current(), null);
  assert.deepEqual(f.sent, f.reply(0));
});

test("walking away revokes only an opted-in confirmation", () => {
  for (const flag of [true, undefined]) {
    const f = fixture(flag);
    f.field.self.x += 2;
    f.drawModal(); f.drawModal();
    assert.equal(f.current(), null);
    assert.deepEqual(f.sent, flag ? f.reply(0) : []);
  }
});

test("ordinary wide-window Escape still sends nothing", () => {
  const f = fixture();
  f.keyPressed.add("Escape");
  f.drawModal();
  assert.equal(f.current(), null);
  assert.deepEqual(f.sent, []);
});

test("normal choices keep their exact button and produce no close acknowledgement", () => {
  for (const button of [4, 8]) {
    const f = fixture(true);
    f.setButton(button);
    f.drawModal(); f.drawModal();
    assert.equal(f.current(), null);
    assert.deepEqual(f.sent, f.reply(button));
  }
});

test("wrong-sequence close leaves the confirmation; server close does not echo", () => {
  const f = fixture(true);
  f.serverClose({ ...f.win, seq: f.win.seq - 1 });
  assert.notEqual(f.current(), null);
  f.serverClose(f.win);
  assert.equal(f.current(), null);
  assert.deepEqual(f.sent, []);
});
