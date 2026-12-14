import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
const bag = Array.from({length: 45}, (_, i) => ({
  slot: i + 9, usable: true, field: 0, target: 0, name: "道具", pile: 1, memo: "",
}));
let items, click, rows;
const sent = [];
const ui = {
  mouse: {}, image() {}, hovered() { return false; }, hitBox() { return false; },
  clicked(id) { return id === click; },
  window(x, y, w, h, id) {
    if (id === "bitem-wnd") assert.ok(x + 64*w <= 800 && y + 48*h <= 600);
  },
  text(x, y, label, color, id) {
    if (/^bitem-\d+$/.test(id)) rows.push(+id.slice(6));
    return id === click;
  },
};
const host = {
  ui, quick: () => true, auto: () => false, inventory: () => ({items}),
  place: () => [1000, 0, 0], send: (...args) => sent.push(args),
};
function open() {
  const screen = new BattleScreen(host, {mySlot: 2, fighters: [], field: 0, speed: 100});
  screen.deadline = 5000;
  screen.countdown = () => {};
  screen.petCount = () => 0;
  screen.afterPlayer = () => {};
  return screen;
}
let screen = open();
function frame(id = "", back = false) {
  click = id;
  ui.mouse.rightClicked = back;
  rows = [];
  screen.menu(1000);
  return rows;
}
for (const count of [10, 11, 45]) {
  items = bag.slice(0, count);
  screen = open();
  assert.deepEqual(frame("b-item"), items.slice(0, 15).map(it => it.slot));
  for (let page = 1; page <= 2; page++) {
    frame("bitem-page-" + page);
    assert.deepEqual(frame(), items.slice(page*15, page*15+15).map(it => it.slot));
  }
}
items = [bag[0], {...bag[30], field: 2}, {...bag[31], usable: false}, {...bag[44], pile: 5, target: 1}];
assert.deepEqual(frame(), [53]);
frame("bitem-53");
assert.equal(screen.itemPick.slot, 53);
frame("", true);
assert.deepEqual(frame(), [53], "cancel target selection returns to page three");
frame("", true);
assert.equal(screen.itemMenu, false);
assert.deepEqual(frame("b-item"), [53]);
items.pop();
assert.deepEqual(frame(), [], "a consumed stack must disappear");
frame("bitem-page-0");
assert.deepEqual(frame(), [9]);
assert.deepEqual(sent, []);
frame("bitem-9");
assert.deepEqual(sent, [["item", 2, 9]]);
items = bag;
screen = open();
frame("b-item");
frame("bitem-page-2");
frame("bitem-53");
assert.deepEqual(sent.at(-1), ["item", 2, 53]);
