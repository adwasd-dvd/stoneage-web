import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
globalThis.localStorage = { getItem: () => null, setItem() {} };
const { FamilyWindow, DUTY } = await import(pathToFileURL(process.argv[2]));

for (const [account, id, deposit, withdraw, limit] of [
  ["G", "fm-bank-", "down", "up", 100_000_000],
  ["T", "fm-tax-", "up", "down", 1_000_000_000],
]) {
  let click, cash, walking, trans;
  const sent = [], chat = [];
  const ui = {
    mouse: {}, window() {}, text() {}, image() {},
    button: (_img, _x, _y, key) => key === id + click,
  };
  const win = new FamilyWindow({
    ui, gold: () => cash, trans: () => trans, walking: () => walking,
    send: text => sent.push(text), chat: text => chat.push(text),
  });
  function open(bank, gold = 100, duty = DUTY.LEADER) {
    cash = gold;
    walking = false;
    win.status.duty = duty;
    win.onMsg(`B|${account}|${bank}`);
    assert.ok(win.open);
  }
  function frame(action) {
    click = action;
    win.frame([], action === "esc");
  }
  function finish(delta, action = "ok") {
    frame(action);
    assert.equal(win.open, false);
    assert.deepEqual(sent.splice(0), delta ? [`B|${account}|${delta}`] : []);
  }
  open(limit / 10 + 10);
  frame(deposit);
  finish(1);
  for (const bank of [limit, limit + 1]) {
    open(bank);
    frame(deposit);
    finish(0);
  }
  open(limit - 1);
  frame(deposit);
  frame(deposit);
  finish(1);
  for (const [level, max] of [1, 2, 5, 10, 50, 100].entries()) {
    trans = level;
    open(100, max * 1_000_000 - 1);
    frame(withdraw);
    frame(withdraw);
    finish(-1);
  }
  for (const action of ["cancel", "esc", "walk"]) {
    open(100);
    frame(deposit);
    walking = action === "walk";
    finish(0, walking ? "ok" : action);
  }
  for (const action of [deposit, withdraw]) {
    open(100);
    frame(action);
    cash += action === deposit ? -5 : 5;
    finish(0);
    assert.match(chat.shift(), /石币/);
  }
  open(100, 100, DUTY.MEMBER);
  frame(withdraw);
  finish(account === "T" ? 0 : -1);
  open(100, 100, DUTY.ELDER);
  frame(withdraw);
  finish(-1);
}
