import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
const bag = Array.from({length: 45}, (_, i) => ({
  slot: i + 9, usable: true, field: 0, target: 0, name: "道具", pile: 1, memo: "",
}));
let items, click, rows, rowColor;
const status = { level: 79, trans: 0 };
const sent = [];
const ui = {
  mouse: {}, image() {}, hovered() { return false; }, hitBox() { return false; },
  clicked(id) { return id === click; },
  window(x, y, w, h, id) {
    if (id === "bitem-wnd") assert.ok(x + 64*w <= 800 && y + 48*h <= 600);
  },
  text(x, y, label, color, id) {
    if (/^bitem-\d+$/.test(id)) { rows.push(+id.slice(6)); rowColor = color; }
    return id === click;
  },
};
const host = {
  ui, itemLevel: () => status.trans ? Infinity : status.level, quick: () => true, auto: () => false, inventory: () => ({items}),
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

// menu.cpp and battlemenu.cpp compare the player's level only before rebirth.
const moduleAt = name => import(new URL(name, pathToFileURL(process.argv[2])));
const { ItemWindow } = await moduleAt("items.js");
const { FONT } = await moduleAt("ui.js");
const { FieldAssist } = await moduleAt("assist.js");
for (const [level, trans, allowed] of [[79, 0, false], [80, 0, true], [1, 1, true]]) {
  Object.assign(status, { level, trans });
  const fruit = { ...bag[0], id: 1221, level: 80, type: 16, equip: -1, image: 1, guard: "fruit" };
  items = [fruit];
  sent.length = 0;
  screen = open();
  frame("b-item");
  frame("bitem-9");
  assert.equal(rowColor, allowed ? FONT.WHITE : FONT.RED);
  assert.equal(screen.itemMenu, !allowed);
  assert.deepEqual(sent, allowed ? [["item", 2, 9]] : []);
  const calls = [];
  const use = (...args) => calls.push(args);
  const win = new ItemWindow({ level: () => level, trans: () => trans, use });
  win.click(9, fruit);
  win.click(9, fruit);
  assert.deepEqual(calls, allowed ? [[9, 0]] : []);
  calls.length = 0;
  const assist = new FieldAssist(null, { details: () => ({ status, inventory: {items} }), itemUse: use });
  assist.itemDoubleClick(9);
  assert.deepEqual(calls, allowed ? [[9, 0, "fruit"]] : []);
  fruit.target = 1;
  assist.itemDoubleClick(9);
  assert.equal(!!assist.useChooser, allowed);
}

// The field bag keeps the mission action, independent of the assist's equip shortcut.
{
  const calls = [];
  const token = { ...bag[0], id: 2884, type: 10, equip: 3, usable: false, level: 0 };
  const win = new ItemWindow({ ui, level: () => 1, trans: () => 0, use: (...args) => calls.push(args) });
  win.describe(token);
  assert.match(ui.bottomLine, /拖到饰品栏装备/);
  win.click(9, token);
  win.click(9, token);
  assert.deepEqual(calls, [[9, 0]]);
  win.describe({ ...token, slot: 4 });
  assert.match(ui.bottomLine, /双击卸下/);
}

// Equipment has no consumable UseFunc. Preserve physical slots and the
// native DuelFlag restriction on choosing equipment from extended pages.
{
  const gear = { ...bag[0], equip: 2, usable: false, level: 10, name: "装备品" };
  items = [gear, {...gear, slot: 10, field: 2}, {...gear, slot: 11, equip: -1}, {...gear, slot: 53}];
  sent.length = 0;
  screen = open();
  Object.assign(status, {level: 9, trans: 0});
  assert.deepEqual(frame("b-item"), [9]);
  frame("bitem-9");
  assert.deepEqual(sent, []);
  status.level = 10;
  frame("bitem-page-2");
  assert.deepEqual(frame(), [53]);
  frame("bitem-53");
  assert.deepEqual(sent, [["item", 2, 53]]);
  screen = open();
  screen.pvp = true;
  assert.deepEqual(frame("b-item"), [9]);
  frame("bitem-page-2");
  assert.deepEqual(frame(), []);

  const actor = { f: { sprite: 100000, ranged: true }, hp: 90, mp: 80 };
  screen.fighters.set(2, actor);
  screen.showSkill = () => {};
  const steps = screen.eventSteps([{kind: "equip", actor: 2, sprite: 100002, hp: 70, actorMp: 30,
    maxHp: 75, equipment: {maxMp: 45, fallSprite: 100002}, skill: gear.name}]);
  assert.equal(actor.f.sprite, 100000);
  steps[0](50);
  assert.deepEqual(actor.f, {sprite: 100002, ranged: false, maxHp: 75, maxMp: 45, fallSprite: 100002});
  assert.deepEqual([actor.hp, actor.mp], [70, 30]);
}
