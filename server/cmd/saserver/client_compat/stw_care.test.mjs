import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
const { stwScreening, stwLevelOneReason, stwCaptureStart, stwCaptureTurn, stwCaptureEnd, stwReleaseReason, stwCareAssess, stwCareChat, stwCarePong, stwCareError, stwCareMark, stwCareTick, stwCareReset, renderStwCare } = await import(
  pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));

function fixture(t) {
  class El {
    children = [];
    setAttribute(k, v) { this[k] = v; }
    addEventListener(k, f, o) { (this.heard ??= {})[k] = [f, o]; }
    append(n) { this.children.push(n); }
    replaceChildren() { this.children = []; }
    contains(n) { return n === this || this.children.some(x => x.contains(n)); }
    get(code) { return this["data-stw"] === code ? this : this.children.map(x => x.get(code)).find(Boolean); }
  }
  const previous = { document: globalThis.document, confirm: globalThis.confirm };
  globalThis.document = { createElement: () => new El() };
  globalThis.confirm = () => true;
  t.after(() => Object.assign(globalThis, previous));
  const calls = [], page = new El();
  const d = { status: { level: 20, mp: 20, maxMp: 100, hp: 50 }, pets: { battle: 0, ride: 1,
    pets: [{ slot: 0, feedGuard: "fighter", hp: 20, state: "battle", name: "战宠" },
      { slot: 2, feedGuard: "egg", egg: { feeds: 2, wait: 10 }, name: "宠物蛋" }] },
    inventory: { items: [
      { slot: 0, guard: "armor", damage: "9%", name: "铠甲" },
      ...[9, 10].map(slot => ({ id: 1, slot, guard: "same", name: "肉", flags: 64, pile: 1 })),
      ...["feed", "medicine"].map((guard,i) => ({ id: 2+i, slot: 11+i, guard, instance: "stack"+i, name: i ? "气力回复药" : guard,
        pile: 1, flags: i ? 512 : 128, fieldMPKey: i ? "mp" : "", target: 1, equip: -1, usable: true })),
    ] } };
  const a = { settings: { open: true }, policy: { care: { free: 45 } }, key: "owner", savePolicy: () => {},
    host: { details: () => d, state: () => ({ field: { self: {} } }),
      itemMove: (...args) => calls.push(["move", ...args]), petState: (...args) => calls.push(["pet", ...args]),
      itemUse: (...args) => calls.push(["use", ...args]) } };
  renderStwCare(page, a);
  function arm(code, value) {
    if (value) {
      const list = page.get(code + "-list");
      list.value = value;
      list.onchange();
    }
    const input = page.get(code);
    input.checked = true;
    input.onchange();
    return input;
  }
  return { a, calls, arm, d, page };
}
const lists = { "131-1366": "131-1528", "131-1368": "131-1529" };
// Tick exactly these cells of one drop-down, as a click on each box does.
function pickCells(page, code, cells) {
  for (let n = 1, box; box = page.get(lists[code] + "-" + n); n++) {
    if (!!box.checked === cells.includes(n)) continue;
    box.checked = !box.checked;
    box.onchange();
  }
}
function cellsOf(page, code) {
  const cells = [];
  for (let n = 1, box; box = page.get(lists[code] + "-" + n); n++) if (box.checked) cells.push(n);
  return cells;
}
test("STW #169 evaluates visible growth, protects names and treats missing samples as unknown", () => {
  const p = { name: "乌力", freeName: "小白", atk: 8, def: 6, agi: 5, level: 1, ext: { grow: [100, 100, 100, 400] } };
  assert.match(stwCareAssess(p, { agi: 6, growth: 4 }), /预计4\.00 实际— 敏不足 改名保护/);
  delete p.ext;
  assert.match(stwCareAssess(p, { growth: 1 }), /预计成长未知/);
});
test("STW bag care sends one guarded request, pauses for tasks and never retries unacknowledged actions", t => {
  const { a, d, calls, arm } = fixture(t);
  stwCareTick(a, 0);
  assert.deepEqual(calls, []);
  const stack = arm("131-stack");
  a.serverTask = { state: "paused" };
  stwCareTick(a, 500);
  a.serverTask = null;
  stwCareTick(a, 1000);
  stwCareTick(a, 1800);
  assert.deepEqual(calls, [["move", 10, 9, "same:stack:1:1"]]);
  stwCareTick(a, 9200);
  assert.equal(stack.checked, false);
  arm("131-wear");
  stwCareTick(a, 10000);
  assert.deepEqual(calls[1], ["move", 0, -1, "armor"]);
  d.inventory.items.shift();
  arm("131-1532", "medicine");
  stwCareTick(a, 10600);
  assert.deepEqual(calls[2], ["use", 12, 0, "medicine:mp:45:stack1"]);
  stwCareReset(a);
  arm("131-stack");
  stwCareTick(a, 12000);
  assert.equal(calls.length, 3);
});
test("STW #131-1453 checks the selected slots in order, strictly below the wear limit", t => {
  const { a, d, page, calls, arm } = fixture(t);
  const head = d.inventory.items[0];
  delete head.slot; // omitted wire zero
  head.damage = "10%";
  const shoe = {slot: 7, guard: "shoe", damage: "不会损坏", name: "鞋"};
  d.inventory.items.unshift(shoe);
  const wear = arm("131-wear");
  stwCareTick(a, 0);
  assert.deepEqual(calls, []);
  const box = page.get("131-1453-0");
  box.checked = false;
  box.onchange();
  assert.equal(wear.checked, false);
  head.damage = "9%";
  renderStwCare(page, a);
  assert.equal(page.get("131-1453-0").checked, false);
  arm("131-wear");
  stwCareTick(a, 500);
  assert.deepEqual(calls, []);
  arm("131-1453-0");
  arm("131-wear");
  shoe.damage = "1%";
  for (let slot = 13; slot <= 53; slot++) d.inventory.items.push({slot});
  stwCareTick(a, 1000);
  assert.deepEqual(calls, []);
  d.inventory.items.pop();
  stwCareTick(a, 1500);
  assert.deepEqual(calls, [["move", 0, -1, "armor"]]);
});
test("STW #131-1532 checks bottle names, available space, MP and the earliest matching slot", t => {
  const { a, d, page, calls, arm } = fixture(t);
  const bottle = d.inventory.items.at(-1);
  d.inventory.items.unshift({ ...bottle, slot: 14, name: "其他药", guard: "other" },
    { ...bottle, slot: 15 }, { ...bottle, slot: 16, name: "阿布的水", guard: "water" },
    { ...bottle, slot: 17, name: "大气力肉", guard: "meat" });
  a.policy.care.free = 37;
  renderStwCare(page, a);
  assert.deepEqual(page.get("131-1532-list").children.map(el => el.value), ["", "medicine", "water", "meat"]);
  arm("131-1532", "medicine");
  stwCareTick(a, 0);
  assert.deepEqual(calls, []);
  d.inventory.items.push({slot: 18});
  d.status.mp = d.status.maxMp;
  stwCareTick(a, 500);
  assert.deepEqual(calls, []);
  d.status.mp--;
  stwCareTick(a, 1000);
  assert.deepEqual(calls, [["use", 12, 0, "medicine:mp:37:stack1"]]);
});
test("STW #131-1532 offers and spends only a bottle the server marks for automatic use", t => {
  const bottle = { name: "气力回复药", memo: "气力60前后回复", guard: "mp", instance: "good", pile: 1, flags: 512, field: 0,
    target: 1, equip: -1, usable: true, fieldMPKey: "mp", battleRecovery: "mp", battleRecoveryAmount: 60 };
  const open = (...items) => {
    const it = fixture(t);
    it.d.inventory.items = items;
    Object.assign(it.d.status, { hp: 50, maxHp: 50, mp: 1, maxMp: 100 });
    renderStwCare(it.page, it.a);
    it.offered = it.page.get("131-1532-list").children.map(el => el.value).slice(1);
    return it;
  };
  // Same kind, same guard. The first cell is a task reward and the last is not.
  const bad = { ...bottle, slot: 9, instance: "bad" }, good = { ...bottle, slot: 53 };
  for (const change of [{ flags: 0 }, { flags: undefined }, { flags: 1280 }, { instance: "" }, { battleRecovery: "hp" }, { fieldMPKey: "" }]) {
    assert.deepEqual(open({ ...bad, ...change }).offered, []);
    const { a, calls, arm, offered } = open({ ...bad, ...change }, good);
    assert.deepEqual(offered, ["mp"]);
    arm("131-1532", "mp");
    stwCareTick(a, 0);
    stwCareTick(a, 9000);
    assert.deepEqual(calls, [["use", 53, 0, "mp:mp:45:good"]]);
  }
  // A bottle for the field only carries no battle effect and still qualifies.
  assert.deepEqual(open({ ...good, field: 2, battleRecovery: undefined, battleRecoveryAmount: undefined }).offered, ["mp"]);
  // Losing the mark after the choice revokes it. Nothing is sent.
  const { a, d, calls, arm, page } = open(good);
  arm("131-1532", "mp");
  d.inventory.items = [{ ...good, flags: 0 }];
  stwCareTick(a, 0);
  d.inventory.items = [good];
  stwCareTick(a, 9000);
  assert.deepEqual(calls, []);
  assert.equal(page.get("131-1532").checked, false);
});
test("STW #131-1375 uses a selected recovery meat once, never grants discard or retries", t => {
  const { a, d, page, calls, arm } = fixture(t);
  const meat = { slot: 13, name: "补血肉", memo: "回复耐久力", guard: "food", instance: "one",
    fieldHPKey: "hp", target: 1, equip: -1, usable: true, image: 24001, flags: 1024 | 512 | 256, pile: 2 };
  d.inventory.items.push(meat, { ...meat, slot: 14, memo: "无", guard: "plain", flags: 512 | 256 },
    { ...meat, slot: 15, flags: 0, guard: "protected" }, { ...meat, slot: 16, fieldHPKey: "", guard: "fake" });
  d.status.maxHp = d.status.hp;
  renderStwCare(page, a);
  assert.deepEqual(page.get("131-1375-list").children.map(el => el.value), ["", "one"]);
  const eat = arm("131-1375", "one");
  stwCareTick(a, 0);
  d.status.hp--;
  a.teamSession = { permit: {} };
  stwCareTick(a, 500);
  assert.deepEqual(calls, []);
  a.teamSession = null;
  stwCareTick(a, 1000);
  assert.equal(eat.checked, false);
  assert.ok(!a.careSession.enabled.discard);
  meat.pile--;
  stwCareTick(a, 1500);
  assert.equal(a.careSession.pending.name, "eatMeat");
  d.status.hp++;
  stwCareTick(a, 2000);
  assert.equal(a.careSession.pending, null);
  renderStwCare(page, a);
  const second = arm("131-1375", "one");
  meat.instance = "other";
  stwCareTick(a, 2500);
  assert.equal(second.checked, false);
  assert.deepEqual(calls, [["use", 13, 0, "food:meat:one:2"]]);
});
// #2540. Rows as the 1.2.5 item table prints them, with the marks agreed for
// the owner's bag: 256 may be dropped, 512 ordinary recovery, 1024 named meat.
const recoveryRow = (id, name, memo, image, flags, more) => ({ id, name, memo, image, flags, type: 20, level: 1, field: 0,
  target: 1, equip: -1, usable: true, pile: 2, guard: "g" + id, instance: "i" + id, fieldHPKey: "hp" + id, battleRecovery: "hp",
  battleRecoveryAmount: 100, ...more });
const mixedMeat = [[12531, "大块肉煮", "耐390回复(1体)", 24514], [12532, "肉片煮", "耐250回复(1体)", 24513],
  [12533, "小块肉煮", "耐150回复(1体)", 24511], [12575, "坚硬的保存肉", "耐300回复(1体)", 24452],
  [12741, "保存用晒干肉", "耐100回复(1体)", 24496]].map(row => recoveryRow(...row, 1024, { merged: true }));
const cookedMeat = [[12888, "小点心肉", "耐20回复(1体)", 24005], [12889, "一口肉", "耐久力35回复(1人)", 24008],
  [12891, "丸丸肉", "耐久力80回复(1人)", 24490], [12896, "非常好吃的肉", "耐330回复(1体)", 24044],
  [12897, "超级好吃的肉", "耐400回复(1体)", 24042]].map(row => recoveryRow(...row, 1536, { merged: true }));
const plainMeat = recoveryRow(1234, "小块肉", "耐久力20前后回复", 24008, 1792);
const listed = page => page.get("131-1375-list").children.map(el => el.value).slice(1);

test("STW #131-1375 lists meat by the server's own mark, whatever its words, picture or cell", t => {
  const { a, d, page } = fixture(t);
  d.status.maxHp = 100;
  for (const row of [...mixedMeat, ...cookedMeat, plainMeat]) for (const slot of [9, 24, 53]) {
    d.inventory.items = [{ ...row, slot }];
    renderStwCare(page, a);
    assert.deepEqual(listed(page), [row.instance], row.name + slot);
  }
  // Each mark answers one question. None stands in for another.
  const meat = mixedMeat[3];
  for (const [why, change] of Object.entries({ none: { flags: 0 }, absent: { flags: undefined }, disposal: { flags: 256 },
    ordinary: { flags: 512 }, both: { flags: 768 }, effect: { fieldHPKey: "" }, instance: { instance: "" }, guard: { guard: "" },
    spent: { pile: 0 }, unusable: { usable: false }, battle: { field: 1 }, level: { level: 21 }, party: { target: 2 }, worn: { slot: 3 } })) {
    d.inventory.items = [{ ...meat, slot: 24, ...change }];
    renderStwCare(page, a);
    assert.deepEqual(listed(page), [], why);
  }
  d.inventory.items = [recoveryRow(1234, "小块肉", "耐久力20前后回复", 24008, 768, { slot: 9 }),
    recoveryRow(1501, "耐久力回复药", "耐久力200前后回复", 23014, 512, { slot: 10 }),
    recoveryRow(1245, "最棒的气力肉", "气力65前后回复", 24037, 768, { slot: 11, fieldHPKey: undefined, fieldMPKey: "mp", battleRecovery: "mp" })];
  renderStwCare(page, a);
  assert.deepEqual(listed(page), []);
});
test("STW #131-1375 eats the named mixed meat twice on two full receipts, then stops", t => {
  for (const row of mixedMeat) {
    const { a, d, page, calls, arm } = fixture(t);
    const meat = { ...row, slot: 53, pile: 3 }, twin = { ...row, slot: 9, instance: "twin" };
    d.inventory.items = [meat, twin];
    Object.assign(d.status, { hp: 50, maxHp: 1000 });
    renderStwCare(page, a);
    page.get("131-1375-limit").value = "2";
    const eat = arm("131-1375", row.instance);
    assert.equal(eat.checked, true);
    stwCareTick(a, 0);
    const first = ["use", 53, 0, row.guard + ":meat:" + row.instance + ":3"];
    assert.deepEqual(calls, [first]);
    d.status.hp += 100; // health alone, the stack has not moved
    stwCareTick(a, 500);
    assert.deepEqual(calls, [first]);
    meat.pile--;
    stwCareTick(a, 1000);
    assert.deepEqual(calls, [first, ["use", 53, 0, row.guard + ":meat:" + row.instance + ":2"]]);
    meat.pile--;
    d.status.hp += 100;
    stwCareTick(a, 1500);
    stwCareTick(a, 2000);
    assert.equal(calls.length, 2);
    assert.equal(eat.checked, false);
    assert.ok(!a.careSession.enabled.discard);
  }
});
test("STW #131-1375 a changed cell, item, mark or player sends nothing", t => {
  const row = mixedMeat[3];
  const cases = {
    moved: d => { d.inventory.items[0].slot = 25; },
    replaced: d => { d.inventory.items[0].instance = "other"; },
    guarded: d => { d.inventory.items[0].guard = "other"; },
    stacked: d => { d.inventory.items[0].pile++; },
    unmarked: d => { d.inventory.items[0].flags = 768; },
    healed: d => { d.status.hp = d.status.maxHp; },
    relogin: (d, a) => { stwCareReset(a); },
  };
  for (const [why, change] of Object.entries(cases)) {
    const { a, d, page, calls, arm } = fixture(t);
    d.inventory.items = [{ ...row, slot: 24 }];
    Object.assign(d.status, { hp: 50, maxHp: 1000 });
    renderStwCare(page, a);
    arm("131-1375", row.instance);
    change(d, a);
    stwCareTick(a, 0);
    stwCareTick(a, 9000);
    assert.deepEqual(calls, [], why);
  }
});
test("STW #131-1375 an older saved plan never arms it, and 1024 never allows a drop", t => {
  const { a, d, page, calls, arm } = fixture(t);
  d.inventory.items = [...mixedMeat, ...cookedMeat].map((row, i) => ({ ...row, slot: 9 + i }));
  Object.assign(d.status, { hp: 50, maxHp: 1000 });
  a.policy = JSON.parse(JSON.stringify({ care: { free: 45, eatMeat: "i12575", meatPick: { ...mixedMeat[3], slot: 12 },
    enabled: { eatMeat: true }, doses: { eatMeat: 10 }, limits: { eatMeat: 10 } } }));
  stwCareReset(a);
  renderStwCare(page, a);
  for (const now of [0, 500, 9000]) stwCareTick(a, now);
  assert.equal(page.get("131-1375").checked, false);
  assert.deepEqual(calls, []);
  a.host.dropItem = slot => calls.push(["drop", slot]);
  arm("131-1065");
  arm("131-auto");
  for (const now of [9500, 10000, 19000]) stwCareTick(a, now);
  assert.deepEqual(calls, []);
  // The same switches do drop what the server lets go.
  d.inventory.items.push({ slot: 40, pile: 1, guard: "g", instance: "none", name: "无用途的肉", memo: "", image: 24001, flags: 256 });
  arm("131-auto");
  stwCareTick(a, 19500);
  assert.deepEqual(calls, [["drop", 40]]);
});
test("STW #187 restores only a vacant battle slot from standby, not ride or rest", t => {
  const { a, d, calls, arm } = fixture(t);
  arm("187-lock");
  d.pets.battle = -1;
  d.pets.pets[0].state = "rest";
  stwCareTick(a, 0);
  assert.equal(calls.length, 0);
  d.pets.battle = 0;
  arm("187-lock");
  d.pets.battle = -1;
  d.pets.pets[0].state = "standby";
  stwCareTick(a, 501);
  assert.deepEqual(calls, [["pet", 0, "battle:fighter"]]);
  d.pets.battle = 0;
  stwCareTick(a, 1001);
  d.pets.battle = -1;
  d.pets.ride = 0;
  stwCareTick(a, 1501);
  assert.equal(calls.length, 1);
});
test("STW egg feeding waits, sends one exact pair and detects a replacement", t => {
  const { a, d, calls, arm } = fixture(t);
  const input = arm("169-feed", "egg:feed");
  const now = performance.now();
  stwCareTick(a, now);
  assert.equal(calls.length, 0);
  stwCareTick(a, now + 10000);
  assert.deepEqual(calls, [["use", 11, 3, "feed:egg:1:2:egg"]]);
  d.pets.pets[1].feedGuard = "replacement";
  stwCareTick(a, now + 19000);
  assert.equal(input.checked, false);
  assert.equal(calls.length, 1);
});

test("STW care waits for a stationary player with no warp, locks or menus", t => {
  const { a, calls, arm } = fixture(t);
  const state = a.host.state();
  a.host.state = () => state;
  arm("131-stack");
  state.field.locked = true;
  stwCareTick(a, 0);
  state.field.locked = false;
  state.field.waitingWarp = true;
  stwCareTick(a, 1000);
  state.field.waitingWarp = false;
  state.field.self.moving = () => true;
  stwCareTick(a, 2000);
  state.field.self.moving = () => false;
  a.host.teamReady = () => false;
  stwCareTick(a, 3000);
  assert.deepEqual(calls, []);
  a.host.teamReady = () => true;
  stwCareTick(a, 4000);
  assert.equal(calls.length, 1);
});

test("STW #133 requires an actual own capture and never releases a pre-existing or replaced pet", t => {
  const { a, d, arm, calls } = fixture(t);
  a.policy.stw = { enabled: true };
  a.stwHunt = { names: ["乌力"] };
  a.policy.care.atk = 50;
  a.host.petDrop = (...args) => calls.push(args);
  const pet = { slot: 3, state: "rest", releaseGuard: "seed:one", level: 1, name: "乌力", atk: 49 };
  d.pets.pets.push({ ...pet, slot: 4, releaseGuard: "old:four" });
  arm("133-1106");
  d.pets.pets.push({slot: 1, state: "ride"});
  const capture = (actor, automatic = true) => {
    stwCaptureStart(a, { wild: true, fighters: [{slot: 15, name: "乌力"}] });
    if (automatic) a.careSession.fight.sent = 15;
    d.pets.pets.push(pet);
    stwCaptureTurn(a, [{actor, target: 15, kind: "capture", ok: true}], 0);
    stwCaptureEnd(a, { result: "win" });
  };
  capture(0, false);
  stwCareTick(a, -500);
  assert.equal(a.careSession.catches.size, 0);
  d.pets.pets.pop();
  capture(1);
  stwCareTick(a, 0);
  d.pets.pets.pop();
  capture(0);
  pet.releaseGuard = "new:one";
  stwCareTick(a, 500);
  assert.deepEqual(calls, []);
  d.pets.pets.pop();
  capture(0);
  stwCareTick(a, 1000);
  stwCareTick(a, 1600);
  assert.deepEqual(calls, [[3, "new:one"]]);
  assert.equal(stwReleaseReason({atk:50,level:2,ext:{real:[100,100,100,400]}}, {atk:50,actual:3}), "");
  assert.equal(stwReleaseReason({level:1,ext:{real:[100,100,100,400]}}, {actual:4}), "");
  assert.match(stwReleaseReason({level:2,ext:{real:[100,100,100,400]}}, {actual:4}), /实测成长/);
});

test("STW #131 first excludes, second can reselect by memo, each drop requires a receipt", t => {
  const { a, d, page, arm, calls } = fixture(t);
  const pings = [];
  a.host.ping = seq => pings.push(seq);
  a.host.dropItem = (...args) => calls.push(args);
  // The receipt of the last request comes between its two pongs.
  const receipt = change => { for (const step of [() => stwCarePong(a, { seq:pings.at(-2) }), change, () => stwCarePong(a, { seq:pings.at(-1) })]) step(); };
  const candidate = { slot: 9, pile: 2, name: "肉", memo: "保留|普通", image: 24001,
    guard: "guard", flags: 256, instance: "one" };
  d.inventory.items = [candidate, {...candidate, slot:10, flags:0}, {...candidate, slot:53, instance:"last"}];
  for (const [code, words] of [["131-1366", "石头|保留"], ["131-1368", "普通"]]) {
    pickCells(page, code, [1,2,45]);
    page.get(code+"-words").value = words;
    arm(code);
  }
  arm("131-auto");
  assert.equal(a.careSession.enabled.discard,true);
  a.teamSession = { permit: {} };
  stwCareTick(a, 0);
  a.teamSession = null;
  stwCareTick(a, 500);
  stwCareTick(a, 1000);
  assert.deepEqual(calls, [[9,"guard:stw:one",2]]);
  receipt(() => {
    candidate.pile = 1;
    d.inventory.dropCounts = {9:1};
  });
  stwCareTick(a, 1500);
  assert.deepEqual(calls[1], [53,"guard:stw:last",2]); // the next matching cell, then back to the first
  stwCareTick(a, 2000);
  assert.equal(calls.length, 2);
  receipt(() => {
    d.inventory.items.at(-1).pile = 1;
    d.inventory.dropCounts[53] = 1;
  });
  stwCareTick(a, 2500);
  assert.deepEqual(calls[2], [9,"guard:stw:one",1]);
  receipt(() => {
    d.inventory.items.shift();
    d.inventory.dropCounts[9]++;
  });
  stwCareTick(a, 3000);
  assert.deepEqual(calls[3], [53,"guard:stw:last",1]);
  stwCareTick(a, 12000);
  assert.equal(calls.length, 4);
  assert.equal(a.careSession.enabled.discard, false);
});

// Names, images, memos and server marks as the current item table yields them.
const loose = { pile:1, guard:"g", flags:257, usable:true, equip:-1 };
const mpMeat = (id, name, n, image) => ({ ...loose, id, name, image, memo:"气力" + n + "前后回复", battleRecovery:"mp", fieldMPKey:"mp" + id });
const hpMeat = (id, name, n, image) => ({ ...loose, id, name, image, memo:"耐" + n + "回复(1体)", battleRecovery:"hp", fieldHPKey:"hp" + id });
const noHeal = [
  { ...loose, id:1811, name:"宠物忠诚肉片", memo:"肉汁丰富的肉片              宠物的忠诚度+10上升", image:24035, target:2 },
  mpMeat(1240, "小块气力肉", 5, 24001), mpMeat(1241, "普通的气力肉", 10, 24028), mpMeat(1242, "带骨的气力肉", 15, 24010),
  mpMeat(1243, "大片的气力肉", 25, 24019), mpMeat(1244, "大块气力肉", 40, 24037), mpMeat(1245, "最棒的气力肉", 65, 24037),
];
const healing = [hpMeat(12888, "小点心肉", 20, 24005), hpMeat(12896, "非常好吃的肉", 330, 24044), hpMeat(12897, "超级好吃的肉", 400, 24042)];
// One item per bag, each with its own login: what does the rule send?
function meatRun(t, items, setup, ticks = 6) {
  const { a, d, page, arm, calls } = fixture(t);
  globalThis.alert = () => {};
  d.status = { level:20, hp:50, maxHp:50, mp:100, maxMp:100 };
  d.inventory.items = items.map((i, n) => ({ slot:9 + n, instance:"i" + n, ...i }));
  d.inventory.dropCounts = Array(54).fill(0);
  const picked = [];
  a.dropItems = slots => picked.push(...slots);
  a.host.ping = seq => stwCarePong(a, { t:"Pong", seq });
  a.host.dropItem = (slot, guard, pile) => {
    const i = d.inventory.items.find(x => x.slot === slot);
    assert.deepEqual([guard, pile], [i.guard + ":stw:" + i.instance, i.pile]);
    calls.push(slot);
    d.inventory.dropCounts[slot]++;
    if (i.pile > 1) i.pile--;
    else d.inventory.items = d.inventory.items.filter(x => x !== i);
  };
  setup({ a, d, page, arm });
  for (let n = 0; n < ticks; n++) stwCareTick(a, n * 500);
  return { a, d, page, arm, calls, picked };
}

test("STW #131-1065 drops the seven chosen meats and keeps the three that heal, in each of the 45 cells", t => {
  let sent = 0, kept = 0;
  for (const item of [...noHeal, ...healing]) for (let slot = 9; slot <= 53; slot++) {
    const { calls } = meatRun(t, [{ ...item, slot }], ({ arm }) => { arm("131-1065"); arm("131-auto"); }, 2);
    assert.deepEqual(calls, noHeal.includes(item) ? [slot] : [], item.id + " in " + slot);
    calls.length ? sent++ : kept++;
  }
  assert.deepEqual([sent, kept], [315, 135]);
});

test("STW #131-1065 drops only while ticked in this login, and nothing else grants it", t => {
  const all = [...noHeal, ...healing];
  const none = (name, setup) => assert.deepEqual(meatRun(t, all, setup, 12).calls, [], name);
  none("auto alone", ({ arm }) => arm("131-auto"));
  none("1065 alone", ({ arm }) => arm("131-1065"));
  none("ticked, then unticked", ({ page, arm }) => {
    arm("131-1065");
    arm("131-auto");
    const box = page.get("131-1065");
    box.checked = false;
    box.onchange();
    assert.equal(page.get("131-auto").checked, false);
    arm("131-auto");
  });
  none("auto off", ({ page, arm }) => {
    arm("131-1065");
    const auto = arm("131-auto");
    auto.checked = false;
    auto.onchange();
  });
  none("a new login", ({ a, page, arm }) => {
    arm("131-1065");
    arm("131-auto");
    assert.doesNotMatch(JSON.stringify(a.policy), /plain/);
    a.policy = JSON.parse(JSON.stringify(a.policy));
    stwCareReset(a);
    renderStwCare(page, a);
    assert.equal(page.get("131-1065").checked, false);
    arm("131-auto");
  });
  none("a saved plan that claims it", ({ a, page, arm }) => {
    a.policy.care = { ...a.policy.care, plain:true, rules:{ plain:true }, discard:{ plain:true, on:true } };
    stwCareReset(a);
    renderStwCare(page, a);
    assert.equal(page.get("131-1065").checked, false);
    arm("131-auto");
  });
  none("a keyword row that names something else", ({ page, arm }) => {
    pickCells(page, "131-1368", all.map((_, n) => n + 1));
    page.get("131-1368-words").value = "石头";
    arm("131-1368");
    arm("131-auto");
  });
  // Eating (1375) with the auto switch on drops nothing either.
  const eat = meatRun(t, all, ({ a, d, page, arm }) => {
    d.inventory.items.push({ ...loose, slot:30, instance:"eat", id:1234, name:"小块肉", memo:"耐久力20前后回复", image:24008, flags:1792, fieldHPKey:"hp1234", battleRecovery:"hp", target:0 });
    renderStwCare(page, a);
    arm("131-1375", page.get("131-1375-list").children[1].value);
    arm("131-auto");
  }, 12);
  assert.equal(eat.a.careSession.enabled.eatMeat, true);
  assert.deepEqual(eat.calls, []);
});

test("STW #131-1065 still needs the server mark, an identity and a bag cell, and never doubts an HP effect", t => {
  const on = ({ arm }) => { arm("131-1065"); arm("131-auto"); };
  for (const [name, change] of [["no mark", { flags:1 }], ["no guard", { guard:"" }], ["no instance", { instance:"" }],
    ["no quantity", { pile:0 }], ["worn", { slot:5 }], ["field HP", { fieldHPKey:"hp" }], ["battle HP", { battleRecovery:"hp" }],
    ["another item with that name", { id:1246 }], ["id as text", { id:"1240" }]])
    for (const item of noHeal) assert.deepEqual(meatRun(t, [{ ...item, ...change }], on).calls, [], name + " " + item.id);
  // A stack goes one at a time, in turn with the other cells.
  assert.deepEqual(meatRun(t, [{ ...noHeal[1], pile:3 }, healing[0], noHeal[0]], on, 12).calls, [9, 11, 9, 9]);
  // Swapped for a healing meat while the first request is out: stop, touch nothing.
  const swap = meatRun(t, [noHeal[1]], ({ a, d, arm }) => {
    on({ arm });
    a.host.dropItem = () => { d.inventory.items = [{ ...healing[1], slot:9, instance:"new" }]; };
  }, 20);
  assert.deepEqual(swap.calls, []);
  assert.equal(swap.a.careSession.enabled.discard, false);
});

test("STW #131-meat by hand keeps every meat with a use, whatever 1065 says", t => {
  const extra = [
    { ...loose, id:1796, name:"毒蛇的肉", memo:"前后10回合中毒              含有剧毒的蛇肉", image:24042, flags:1 },
    { ...loose, id:1816, name:"超级补的肉", memo:"我方全体体力回复", image:24042, flags:1 },
    { ...loose, id:1234, name:"小块肉", memo:"耐久力20前后回复", image:24008, battleRecovery:"hp" },
  ];
  // Invented: no such item exists today. A meat without any use would go.
  const useless = { ...loose, id:9, name:"无用途的肉", memo:"", image:24001, usable:false };
  const bag = [...noHeal, ...healing, ...extra, useless];
  const byHand = page => { page.get("131-meat").checked = true; page.get("131-manual").onclick(); };
  for (const ticked of [false, true]) {
    const { picked, calls } = meatRun(t, bag, ({ page, arm }) => { if (ticked) arm("131-1065"); byHand(page); });
    assert.deepEqual([picked, calls], [[22], []]);
  }
  const auto = meatRun(t, bag, ({ arm }) => { arm("131-1065"); arm("131-auto"); }, 30);
  assert.deepEqual([auto.picked, auto.calls], [[], [9, 10, 11, 12, 13, 14, 15, 22]]);
});

test("STW #131 keywords reach the loyalty meat without 1065, and only in the chosen cell", t => {
  for (const [cells, want] of [[[1], [9]], [[2], []]]) {
    const { calls } = meatRun(t, [noHeal[0], noHeal[1]], ({ page, arm }) => {
      pickCells(page, "131-1368", cells);
      page.get("131-1368-words").value = "忠诚";
      arm("131-1368");
      arm("131-auto");
    }, 12);
    assert.deepEqual(calls, want);
  }
});

test("STW #131-1065 with the same meat chosen as a bottle: one request at a time, the drop comes first", t => {
  // One meat leaves 44 cells free: below a floor of 45, exactly at a floor of 44.
  const run = (floor, plain, early, receipt = true, ticks = 12) => {
    const used = [], sent = [];
    const r = meatRun(t, [noHeal[1]], ({ a, d, page, arm }) => {
      a.policy.care.free = floor;
      d.status.mp = 20;
      d.inventory.items[0].target = 0;
      renderStwCare(page, a);
      arm("131-1532", "g");
      a.host.itemUse = slot => {
        used.push(slot);
        if (!receipt) return;
        d.inventory.items = d.inventory.items.filter(i => i.slot !== slot);
        d.status.mp += 5;
      };
      if (!receipt) a.host.dropItem = slot => sent.push(slot);
      if (early) stwCareTick(a, 0);
      if (plain) { arm("131-1065"); arm("131-auto"); }
    }, ticks);
    const s = r.a.careSession;
    return { sent:receipt ? r.calls : sent, used, done:s.history.map(h => h.split(" ")[2]), left:r.d.inventory.items.length,
      mp:r.d.status.mp, pending:s.pending?.name ?? null, on:[s.enabled.discard, s.enabled.mp].map(Boolean) };
  };
  assert.deepEqual(run(45, false), { sent:[], used:[9], done:["使用"], left:0, mp:25, pending:null, on:[false, false] });
  assert.deepEqual(run(44, false), { sent:[], used:[], done:[], left:1, mp:20, pending:null, on:[false, true] });
  // Both on: the meat is dropped whether or not a bottle is due, and the bottle choice ends with it.
  for (const floor of [45, 44])
    assert.deepEqual(run(floor, true), { sent:[9], used:[], done:["丢弃"], left:0, mp:20, pending:null, on:[true, false] });
  // A bottle already on its way is settled first, and the rule finds an empty cell.
  assert.deepEqual(run(45, true, true), { sent:[], used:[9], done:["使用"], left:0, mp:25, pending:null, on:[true, false] });
  // No receipt: nothing is confirmed or deducted, and the bottle waits for the drop to be given up.
  assert.deepEqual(run(45, true, false, false), { sent:[9], used:[], done:[], left:1, mp:20, pending:"discard", on:[true, true] });
  assert.deepEqual(run(45, true, false, false, 18), { sent:[9], used:[9], done:[], left:1, mp:20, pending:"mp", on:[false, false] });
  assert.deepEqual(run(44, true, false, false, 18), { sent:[9], used:[], done:[], left:1, mp:20, pending:null, on:[false, true] });
});

test("STW #131-auto waits on full ground without sending or losing the setting", t => {
  const { a, d, page, arm, calls } = fixture(t);
  a.host.dropItem = (...args) => calls.push(args);
  d.inventory.items = [{ slot:9, pile:1, name:"肉", image:24001, guard:"guard", flags:256, instance:"one" }];
  let free = 0;
  a.freeDropTiles = () => free;
  pickCells(page, "131-1368", [1]);
  page.get("131-1368-words").value = "肉";
  arm("131-1368");
  const auto = arm("131-auto");
  for (let now = 0; now <= 20000; now += 500) stwCareTick(a, now);
  assert.deepEqual(calls, []);
  assert.equal(auto.checked, true);
  assert.match(page.get("131-auto-note").textContent, /地面已满/);
  free = 1;
  stwCareTick(a, 20500);
  assert.deepEqual(calls, [[9,"guard:stw:one",1]]);
  stwCareTick(a, 29000);
  assert.equal(auto.checked, false); // a real missing receipt still stops
  assert.equal(calls.length, 1);
});

// A stand-in for World.CheckedItemDrop: one piece, only for the exact stack.
function dropServer(t, piles = { 1:4 }) {
  const f = fixture(t), { a, d, page, arm, calls } = f;
  const field = f.field = { floor:1, self: { x:5, y:5, moving: () => f.moving }, target:null };
  Object.assign(f, { free:8, moving:false, manual:false, dropped:0, answer:true, pings:[] });
  a.host.state = () => ({ field, manual:f.manual, battle:f.battle, blocked:f.blocked });
  a.freeDropTiles = () => f.free;
  // One session answers in order. While the answer is held back, so are the pongs.
  a.host.ping = seq => {
    f.pings.push(seq);
    if (f.answer) stwCarePong(a, { t:"Pong", seq });
  };
  a.host.dropItem = (slot, guard, count) => {
    calls.push([slot, guard, count]);
    const i = d.inventory.items.find(i => i.slot === slot);
    if (!f.answer || f.battle || !i || i.pile !== count || guard !== i.guard + ":stw:" + i.instance) return;
    if (f.full) return stwCareChat(a, { t:"ChatMsg", channel:"near", text:"周围的地面已经满了。" });
    f.dropped++;
    d.inventory = { items: d.inventory.items.map(x => x === i ? { ...x, pile:x.pile - 1 } : x).filter(x => x.pile),
      dropCounts: { ...d.inventory.dropCounts, [slot]: (d.inventory.dropCounts?.[slot] ?? 0) + 1 } };
  };
  const cells = Object.keys(piles).map(Number);
  d.inventory.items = cells.map((n, i) => ({ slot:n + 8, pile:piles[n], name:"矿", memo:"", guard:"g", flags:256,
    instance:i ? "one" + n : "one" }));
  pickCells(page, "131-1368", cells);
  page.get("131-1368-words").value = "矿";
  arm("131-1368");
  f.auto = arm("131-auto");
  let now = 0;
  f.run = ms => { for (const end = now + ms; now < end; now += 250) stwCareTick(a, now); };
  return f;
}

test("STW #131-auto keeps dropping while the player walks, one confirmed piece at a time", t => {
  for (const walk of [f => f.moving = true, f => f.field.target = [9,9], f => f.manual = true,
    f => { f.moving = true; f.field.target = [9,9]; f.a.run = { mode:"train" }; }]) {
    const f = dropServer(t);
    walk(f);
    f.run(4000);
    assert.equal(f.dropped, 4);
    assert.deepEqual(f.calls.map(c => c[2]), [4,3,2,1]);
    assert.equal(f.auto.checked, true); // armed for whatever lands in the cell next
  }
});

// 412DA5 steps to the next cell after each drop and only then starts over, so
// a lone piece in a late cell goes before the rest of an early stack.
test("STW #131-auto takes one piece from each ticked cell in turn, then starts over", t => {
  const cells = f => f.calls.map(c => c[0] - 8);
  for (const [piles, want] of [[{ 1:4, 15:1 }, [1,15,1,1,1]], [{ 1:2, 15:3, 45:2 }, [1,15,45,1,15,45,15]]]) {
    const f = dropServer(t, piles);
    f.run(6000);
    assert.deepEqual(cells(f), want);
    assert.equal(f.dropped, want.length);
    // The next find is a new scan from the first cell.
    f.d.inventory.items = [1,15].map(n => ({ slot:n + 8, pile:1, name:"矿", memo:"", guard:"g", flags:256, instance:"new" + n }));
    f.run(3000);
    assert.deepEqual(cells(f).slice(want.length), [1,15]);
  }
  // Full ground holds the turn. Neither the known kind nor a refusal tries another cell.
  for (const refused of [false, true]) {
    const f = dropServer(t, { 1:4, 15:1 });
    f.run(250);
    if (refused) f.full = true; else f.free = 0;
    f.run(20000);
    assert.deepEqual(cells(f), refused ? [1,15] : [1]);
    f.full = false;
    f.free = 2;
    f.run(4000);
    assert.deepEqual(cells(f), refused ? [1,15,15,1,1,1] : [1,15,1,1,1]);
    assert.equal(f.dropped, 5);
  }
  // Lost to a fight: the same cell is still due.
  const f = dropServer(t, { 1:4, 15:1 });
  f.run(250);
  f.battle = {};
  f.answer = false; // the start and both pongs are still on the way, in that order
  f.a.host.state = () => ({ field:f.field, battle:null });
  f.run(500);
  stwCaptureStart(f.a, {});
  pong(f, -2);
  pong(f, -1);
  f.battle = null;
  f.answer = true;
  f.run(4000);
  assert.deepEqual(cells(f), [1,15,15,1,1,1]);
  // By the time its turn comes the cell is judged afresh: protected or emptied is passed over.
  for (const change of [i => ({ ...i, flags:0 }), i => ({ ...i, name:"石" }), () => null]) {
    const g = dropServer(t, { 1:3, 15:1 });
    g.run(250);
    g.d.inventory.items = g.d.inventory.items.map(i => i.slot === 23 ? change(i) : i).filter(Boolean);
    g.run(3000);
    assert.deepEqual(cells(g), [1,1,1]);
  }
  // The player's own batch goes first. The turn is kept, the stack is read again.
  const m = dropServer(t, { 1:2, 15:3 });
  m.run(250);
  m.a.batchDrop = true;
  m.run(1000);
  m.d.inventory.items = m.d.inventory.items.map(i => i.slot === 23 ? { ...i, pile:1, instance:"swapped" } : i);
  m.a.batchDrop = null;
  m.run(3000);
  assert.deepEqual(m.calls, [[9,"g:stw:one",2], [23,"g:stw:swapped",1], [9,"g:stw:one",1]]);
  // Silence stops everything, no other cell is tried. Ticked again, it starts at the first cell.
  const h = dropServer(t, { 1:4, 15:1 });
  h.run(250);
  h.answer = false;
  h.run(20000);
  assert.deepEqual(cells(h), [1,15]);
  assert.equal(h.auto.checked, false);
  h.answer = true;
  h.arm("131-auto");
  h.a.careSession.next = 0;
  h.run(3000);
  assert.deepEqual(cells(h), [1,15,1,15,1,1]);
});

test("STW #131-auto walking lifts no other gate and no other automatic action", t => {
  for (const gate of [f => f.blocked = true, f => f.battle = {}, f => f.field.locked = true, f => f.field.waitingWarp = true,
    f => f.a.drops = {}, f => f.a.batchDrop = true, f => f.a.serverTask = { state:"running" }, f => f.a.run = { mode:"route" },
    f => f.a.run = { mode:"train", paused:true }, f => f.a.teamSession = { permit:{} }, f => f.a.host.teamReady = () => false]) {
    const f = dropServer(t);
    f.moving = true;
    gate(f);
    f.run(2000);
    assert.deepEqual(f.calls, []);
  }
  const f = dropServer(t);
  f.d.inventory.items = [...[9,10].map(slot => ({ id:1, slot, guard:"same", name:"肉", flags:64, pile:1 })),
    { slot:0, guard:"armor", damage:"9%", name:"铠甲" }];
  f.arm("131-stack");
  f.arm("131-wear");
  f.moving = true;
  f.run(2000);
  assert.deepEqual(f.calls, []);
  f.moving = false;
  f.run(500);
  assert.equal(f.calls[0][0], "move");
});

test("STW #131-auto goes on by itself after full ground, cleared on the spot or left on foot", t => {
  for (const change of [f => f.free = 1, f => { f.moving = true; f.field.self.x++; f.free = 1; }]) {
    const f = dropServer(t);
    f.free = 0;
    f.run(20000);
    assert.deepEqual(f.calls, []);
    change(f);
    f.run(500);
    assert.equal(f.dropped, 1);
    assert.equal(f.auto.checked, true);
  }
});

test("STW #131-auto takes the server's full-ground line as a refusal and waits for other ground", t => {
  for (const change of [f => f.free = 2, f => { f.moving = true; f.field.self.y++; }]) {
    const f = dropServer(t);
    f.full = true;
    f.free = 1; // the client still sees room
    f.run(20000);
    assert.equal(f.calls.length, 1); // refused once, not asked again on the same ground
    assert.equal(f.auto.checked, true);
    assert.match(f.page.get("131-auto-note").textContent, /地面已满/);
    f.full = false;
    change(f);
    f.run(500);
    assert.deepEqual(f.calls.map(c => c[2]), [4,4]);
    assert.equal(f.dropped, 1);
  }
  // A player typing the same words is no refusal.
  const f = dropServer(t);
  f.answer = false;
  f.run(500);
  stwCareChat(f.a, { from:"甲", text:"周围的地面已经满了。" });
  stwCareChat(f.a, { text:"周围的地面已经满了" });
  assert.equal(f.a.careSession.pending.name, "discard");
});

test("STW #131-auto goes on after a fight took the request, and stops on a real silence", t => {
  const f = dropServer(t);
  f.battle = {};
  f.answer = false;
  f.a.host.state = () => ({ field:f.field, battle:null }); // the start has not reached the client
  f.run(250);
  assert.equal(f.calls.length, 1);
  stwCaptureStart(f.a, {});
  pong(f, -2);
  pong(f, -1);
  f.answer = true;
  f.a.host.state = () => ({ field:f.field, battle:f.battle });
  f.run(30000);
  assert.equal(f.calls.length, 1);
  assert.equal(f.auto.checked, true);
  f.battle = null;
  f.run(4000);
  assert.deepEqual(f.calls.map(c => c[2]), [4,4,3,2,1]); // the one lost to the fight, then each piece once
  // The receipt was already in: the fight changes nothing and nothing is repeated.
  const g = dropServer(t);
  g.run(250);
  stwCaptureStart(g.a, {});
  g.run(500);
  assert.match(g.a.careSession.history[0], /已更新 · 丢弃 矿/);
  g.run(3000);
  assert.deepEqual(g.calls.map(c => c[2]), [4,3,2,1]);
  // No receipt, no refusal and no fight: unknown. Stop, never repeat.
  const h = dropServer(t);
  h.answer = false;
  h.moving = true;
  h.run(30000);
  assert.equal(h.calls.length, 1);
  assert.equal(h.auto.checked, false);
  assert.match(h.a.careSession.note, /未确认/);
});

test("STW #131-auto never moves an unanswered request on to a replacement in the same cell", t => {
  const f = dropServer(t);
  f.answer = false;
  f.moving = true;
  f.run(500);
  f.d.inventory = { items: [{ slot:9, pile:3, name:"矿", memo:"", guard:"g", flags:256, instance:"two" }], dropCounts:{ 9:1 } };
  f.answer = true;
  f.run(20000);
  assert.deepEqual(f.calls, [[9, "g:stw:one", 4]]);
  assert.equal(f.auto.checked, false);
});

// The three events reach the client one by one, all between two care checks.
const fullGround = f => stwCareChat(f.a, { t:"ChatMsg", channel:"near", text:"周围的地面已经满了。" });
const pong = (f, n) => stwCarePong(f.a, { t:"Pong", seq:f.pings.at(n) });
// The held back answer to the last automatic request: refused.
const refused = f => { pong(f, -2); fullGround(f); pong(f, -1); };
function bagNow(f, slot, change, receipt = 1) {
  const { items, dropCounts } = f.d.inventory;
  f.d.inventory = { items: items.map(i => i.slot === slot ? { ...i, ...change } : i).filter(i => i.pile),
    dropCounts: { ...dropCounts, [slot]: (dropCounts?.[slot] ?? 0) + receipt } };
}

test("STW #131-auto keeps a confirmed piece when a drop by hand is refused before the next check", t => {
  for (const after of [f => {}, f => bagNow(f, 9, { pile:2 }, 0)]) { // the player may also drop from that very cell
    const f = dropServer(t, { 1:4, 15:1 });
    f.answer = false;
    f.run(250);
    pong(f, -2);
    bagNow(f, 9, { pile:3 });
    pong(f, -1);
    fullGround(f);
    after(f);
    f.free = 0;
    f.run(20000);
    assert.deepEqual(f.calls.map(c => c[0] - 8), [1]);
    assert.equal(f.auto.checked, true);
    f.answer = true;
    f.free = 8;
    f.run(500);
    assert.deepEqual(f.calls.map(c => c[0] - 8), [1,15]);
    f.run(4000);
    assert.equal(f.d.inventory.items.length, 0);
  }
  // The refusal by hand may also overtake the receipt. It must not close the request.
  const g = dropServer(t, { 1:4, 15:1 });
  g.answer = false;
  g.run(250);
  fullGround(g);
  g.run(3000);
  assert.equal(g.calls.length, 1);
  pong(g, -2);
  bagNow(g, 9, { pile:3 });
  pong(g, -1);
  g.answer = true;
  g.run(500);
  assert.deepEqual(g.calls.map(c => c[0] - 8), [1,15]);
});

test("STW #131-auto never blames the ground under the player for a refusal from an earlier spot", t => {
  for (const late of [0, 1000]) {
    const f = dropServer(t);
    f.answer = false;
    f.moving = true;
    f.run(250);
    f.field.self.x++;
    f.run(late);
    refused(f);
    f.answer = true;
    f.run(20000);
    assert.equal(f.dropped, 4);
    assert.deepEqual(f.calls.map(c => c[2]), [4,4,3,2,1]);
  }
  // Sent from a step the server took back, or walked away and returned: no lock on that evidence.
  const r = dropServer(t);
  r.answer = false;
  r.run(250);
  r.field.self.x++;
  r.run(1000);
  r.field.self.x--;
  refused(r);
  r.answer = true;
  r.run(20000);
  assert.equal(r.dropped, 4);
  // Refused and still there: not asked again until the ground changes.
  const g = dropServer(t);
  g.answer = false;
  g.run(250);
  refused(g);
  g.answer = true;
  g.run(30000);
  assert.equal(g.calls.length, 1);
  g.free--;
  g.run(500);
  assert.equal(g.dropped, 1);
});

test("STW #131-auto stops when the receipt and the item disagree as a fight starts", t => {
  const other = { instance:"two" };
  for (const [change, receipt, go] of [
    [{ ...other, pile:3 }, 1, false], [{ ...other, pile:4 }, 1, false], [{ ...other, pile:4 }, 0, false],
    [{ pile:4 }, 1, false], [{ pile:2 }, 1, false], [{ pile:3 }, 2, false], // same item, wrong amount or count
    [{ pile:3 }, 0, false], // changed first and uncounted: the world may have turned the old amount away in silence
    [{ pile:3 }, 1, true], [{}, 0, true], // dropped, turned away
  ]) for (const words of [false, true]) {
    const f = dropServer(t);
    f.answer = false;
    f.run(250);
    pong(f, -2);
    bagNow(f, 9, change, receipt);
    if (words) fullGround(f);
    stwCaptureStart(f.a, {});
    pong(f, -1);
    f.battle = {};
    f.run(20000);
    assert.equal(f.calls.length, 1);
    assert.equal(f.auto.checked, go);
    if (!go) assert.match(f.a.careSession.note, /对不上/);
    const left = f.d.inventory.items[0].pile;
    f.battle = null;
    f.answer = true;
    f.run(20000);
    assert.equal(f.calls.length, go ? 1 + left : 1);
  }
  // The receipt counts even if a round uses up a piece before the next check.
  const u = dropServer(t, { 1:4, 15:1 });
  u.answer = false;
  u.run(250);
  pong(u, -2);
  bagNow(u, 9, { pile:3 });
  stwCaptureStart(u.a, {});
  bagNow(u, 9, { pile:2 }, 0);
  pong(u, -1);
  u.answer = true;
  u.run(500);
  assert.deepEqual(u.calls.map(c => c[0] - 8), [1,15]);
  // Out of a fight the same words excuse nothing either.
  const g = dropServer(t);
  g.answer = false;
  g.run(250);
  pong(g, -2);
  bagNow(g, 9, { ...other, pile:3 });
  fullGround(g);
  pong(g, -1);
  g.answer = true;
  g.run(30000);
  assert.equal(g.calls.length, 1);
  assert.equal(g.auto.checked, false);
});

// PM 8249790625. The words of an earlier drop by hand arrive while the automatic one is still open.
test("STW #131-auto never repeats a request on the words of somebody else's refusal", t => {
  // Seen late, never seen, and the same with the first pong already in or both.
  for (const [lead, pongs] of [[f => fullGround(f), 0], [f => { fullGround(f); pong(f, -2); }, 1], [f => { fullGround(f); pong(f, -2); pong(f, -1); }, 2],
    [f => { pong(f, -2); pong(f, -1); fullGround(f); }, 2], [f => { fullGround(f); fullGround(f); }, 0]]) {
    for (const seen of [2500, 8000, 9000, 0]) {
      const f = dropServer(t, { 1:4, 15:1 });
      f.answer = false;
      f.run(250);
      lead(f);
      f.run(1500);
      f.field.self.x++;
      f.run((seen || 20000) - 1500);
      assert.equal(f.calls.length, 1);
      if (!seen) { assert.equal(f.auto.checked, false); continue; }
      if (!pongs) pong(f, -2);
      bagNow(f, 9, { pile:3 });
      if (pongs < 2) pong(f, -1);
      f.answer = true;
      f.run(20000);
      // In time it takes its turn. After the wait, or after the second pong, the rule goes off and nothing more is sent.
      const ours = seen < 8000 && pongs < 2;
      assert.deepEqual(f.calls.map(c => c[0] - 8), ours ? [1,15,1,1,1] : [1]);
      assert.equal(f.auto.checked, ours);
    }
  }
  // Waited out on the spot, then another item under the same name, then a step: still nothing for it.
  const f = dropServer(t);
  f.answer = false;
  f.run(250);
  fullGround(f);
  f.run(8750);
  bagNow(f, 9, { instance:"two" }, 0);
  f.field.self.x++;
  f.answer = true;
  f.run(20000);
  assert.deepEqual(f.calls, [[9, "g:stw:one", 4]]);
  // Our own refusal needs no wait: room elsewhere is used at the next check, both lines or one.
  for (const byHand of [false, true]) {
    const g = dropServer(t, { 1:4, 15:1 });
    g.answer = false;
    g.run(250);
    if (byHand) fullGround(g);
    refused(g);
    if (byHand) fullGround(g);
    g.answer = true;
    g.run(3000);
    assert.equal(g.calls.length, 1);
    g.field.self.x++;
    g.run(500);
    assert.deepEqual(g.calls.map(c => c[0] - 8), [1,1]);
    g.run(5000);
    assert.equal(g.dropped, 5);
    // Every request is fenced by its own pair, never the heartbeat's numbers.
    assert.equal(new Set(g.pings).size, g.calls.length * 2);
    assert.ok(g.pings.every(n => n < 0));
  }
  // The receipt counts at its pong, before the player drops one more from that cell.
  const u = dropServer(t, { 1:4, 15:1 });
  u.answer = false;
  u.run(250);
  pong(u, -2);
  bagNow(u, 9, { pile:3 });
  pong(u, -1);
  bagNow(u, 9, { pile:2 }, 0);
  u.answer = true;
  u.run(5000);
  assert.deepEqual(u.calls.map(c => c[0] - 8), [1,15,1,1]);
  // A pong that belongs to an earlier request opens nothing.
  const h = dropServer(t, { 1:4, 15:1 });
  h.run(250);
  h.answer = false;
  h.run(500);
  stwCarePong(h.a, { t:"Pong", seq:h.pings[0] });
  fullGround(h);
  h.field.self.x++;
  h.answer = true;
  h.run(20000);
  assert.deepEqual(h.calls.map(c => c[0] - 8), [1,15]);
  assert.equal(h.auto.checked, false);
});

// PM 8250199123. The rate limit swallowed the second ping, or it and the drop,
// and the drop made by hand right after was refused in the same words.
test("STW #131-auto takes a refusal as its own only with both pongs in", t => {
  const say = (f, seq) => stwCarePong(f.a, { t:"Pong", seq });
  const open = [
    f => { pong(f, -2); fullGround(f); },
    f => { pong(f, -2); fullGround(f); say(f, 1); say(f, -f.pings.at(-1)); say(f, -f.pings.at(-2)); },
    f => { pong(f, -2); fullGround(f); say(f, f.pings.at(-1) - 1); say(f, f.pings[0] + 1); say(f); },
    f => { pong(f, -2); fullGround(f); pong(f, -2); },
    f => { say(f, 1); fullGround(f); pong(f, -1); },
    f => { fullGround(f); pong(f, -1); },
    f => { pong(f, -1); pong(f, -2); fullGround(f); },
    f => { pong(f, -1); pong(f, -2); fullGround(f); pong(f, -2); },
    f => { pong(f, -2); fullGround(f); fullGround(f); pong(f, -1); },
    f => { pong(f, -2); pong(f, -1); fullGround(f); pong(f, -1); },
    f => { pong(f, -2); stwCareChat(f.a, { t:"ChatMsg", channel:"near", from:"路人", fromId:9, text:"周围的地面已经满了。" }); pong(f, -1); },
  ];
  const start = () => {
    const f = dropServer(t, { 1:4, 15:1 });
    f.answer = false;
    f.run(250);
    return f;
  };
  for (const [n, lead] of open.entries()) {
    // A step half a second later, or another item under the same name after the wait.
    const f = start();
    lead(f);
    f.run(500);
    f.field.self.x++;
    f.run(7250);
    assert.equal(f.calls.length, 1);
    assert.equal(f.auto.checked, true);
    f.run(20000);
    pong(f, -1);
    f.field.self.x++;
    f.run(5000);
    assert.equal(f.calls.length, 1);
    assert.equal(f.auto.checked, false);
    const g = start();
    lead(g);
    g.run(8750);
    bagNow(g, 9, { instance:"two" }, 0);
    g.field.self.x++;
    g.answer = true;
    g.run(20000);
    assert.deepEqual(g.calls, [[9, "g:stw:one", 4]]);
    // The receipt still wins whenever it is in time: the first four still wait for their second pong.
    const h = start();
    lead(h);
    h.run(2250);
    bagNow(h, 9, { pile:3 });
    if (n < 4) pong(h, -1);
    h.answer = true;
    h.run(20000);
    assert.deepEqual(h.calls.map(c => c[0] - 8), n < 4 ? [1,15,1,1,1] : [1]);
    assert.equal(h.auto.checked, n < 4);
  }
  // The second pong some checks later: nothing goes out before it, and then the refusal is ours.
  // A heartbeat in between changes nothing.
  for (const beat of [false, true]) {
    const f = start();
    pong(f, -2);
    if (beat) say(f, 1);
    fullGround(f);
    if (beat) say(f, 2);
    f.run(500);
    f.field.self.x++;
    f.run(500);
    assert.equal(f.calls.length, 1);
    pong(f, -1);
    f.answer = true;
    f.run(500);
    assert.deepEqual(f.calls.map(c => c[0] - 8), [1,1]);
    f.run(5000);
    assert.equal(f.dropped, 5);
    assert.equal(f.auto.checked, true);
  }
  // Both pongs and the words, but the piece is gone by the receipt: a drop, not a refusal.
  const f = start();
  pong(f, -2);
  fullGround(f);
  bagNow(f, 9, { pile:3 });
  pong(f, -1);
  f.answer = true;
  f.run(5000);
  assert.deepEqual(f.calls.map(c => c[0] - 8), [1,15,1,1,1]);
});

// PM 8250992674. The overview used to list walking among the pauses, while the drop went out.
// #2803 review 8274434326. A drop by hand still in flight lands in the same
// cell before the server reaches the automatic request, which the guard then
// turns away: the expected count is stale. Its receipt must not be ours.
test("STW #131-auto credits only a receipt between its own two pongs", t => {
  const start = () => {
    const f = dropServer(t, { 1:4, 15:1 });
    f.answer = false;
    f.run(250);
    assert.deepEqual(f.calls.map(c => c[0] - 8), [1]);
    return f;
  };
  const gaps = [0, 1000]; // all at once, or with care checks in between
  for (const gap of gaps) for (const steps of [
    [f => bagNow(f, 9, { pile:3 }), f => pong(f, -2), f => pong(f, -1)], // by hand first, then ours turned away
    [f => pong(f, -2), f => pong(f, -1), f => bagNow(f, 9, { pile:3 })], // ours lost to the rate limit, then by hand
    [f => bagNow(f, 9, { pile:3 })], // neither pong: nobody's
    [f => bagNow(f, 9, { pile:3 }), f => pong(f, -2)],
    [f => pong(f, -2), f => bagNow(f, 9, { pile:3 })], // the tail is missing: may be a later drop by hand
    [f => bagNow(f, 9, { pile:3 }), f => pong(f, -1)],
    [f => pong(f, -1), f => bagNow(f, 9, { pile:3 }), f => pong(f, -2)],
    [f => pong(f, -2), f => pong(f, -1), f => pong(f, -2), f => bagNow(f, 9, { pile:3 }), f => pong(f, -1)], // closed is closed
    [f => bagNow(f, 9, { pile:3 }), f => stwCaptureStart(f.a, {}), f => pong(f, -2), f => pong(f, -1)],
  ]) {
    const f = start();
    for (const step of steps) { step(f); f.run(gap); }
    f.run(1000);
    assert.equal(f.a.careSession.history.length, 0);
    assert.equal(f.calls.length, 1);
    f.answer = true;
    f.run(30000);
    assert.equal(f.calls.length, 1);
    assert.equal(f.dropped, 0);
    assert.equal(f.auto.checked, false);
  }
  // The same receipt inside the window is ours, and the turn goes on.
  for (const gap of gaps) {
    const f = start();
    for (const step of [f => pong(f, -2), f => bagNow(f, 9, { pile:3 }), f => { pong(f, -1); f.answer = true; }]) {
      assert.equal(f.calls.length, 1);
      step(f);
      f.run(gap);
    }
    f.run(5000);
    assert.match(f.a.careSession.history.at(-1), /已更新 · 丢弃 矿/);
    assert.deepEqual(f.calls.map(c => c[0] - 8), [1,15,1,1,1]);
    assert.equal(f.auto.checked, true);
  }
});

// The rate limit can swallow the pings and the drop before they reach the
// world. A fight that starts later turned nothing away.
test("STW #131-auto takes a fight as the reason only when it starts before the second pong", t => {
  const fight = f => { stwCaptureStart(f.a, {}); f.battle = {}; };
  const go = (steps, gap) => {
    const f = dropServer(t, { 1:4, 15:1 });
    f.answer = false;
    f.run(250);
    for (const step of steps) { step(f); f.run(gap); }
    f.run(1000);
    f.battle = null;
    f.answer = true;
    f.run(30000);
    return f;
  };
  for (const gap of [0, 1000]) {
    for (const steps of [[fight], [f => pong(f, -2), fight], [fight, f => pong(f, -2)], [fight, f => pong(f, -1)],
      [f => pong(f, -2), f => pong(f, -1), fight], [f => pong(f, -2), f => pong(f, -1), fight, f => pong(f, -1)]]) {
      const f = go(steps, gap);
      assert.deepEqual(f.calls.map(c => c[0] - 8), [1]);
      assert.equal(f.auto.checked, false);
      assert.match(f.a.careSession.note, /未确认/);
    }
    for (const steps of [[fight, f => pong(f, -2), f => pong(f, -1)], [f => pong(f, -2), fight, f => pong(f, -1)]]) {
      const f = go(steps, gap);
      assert.deepEqual(f.calls.map(c => c[0] - 8), [1,1,15,1,1,1]); // turned away once, then each piece once
      assert.equal(f.dropped, 5);
      assert.equal(f.auto.checked, true);
    }
  }
});

// #2803 review 8275539796. Both pongs in do not show that the drop reached the
// world: the limit can take the drop alone, and the leader of the party can
// start a fight without us. The limit answers in the same order as the pongs,
// so its error between them names our request.
test("STW #131-auto never blames a fight for a drop the rate limit took", t => {
  const fight = f => { stwCaptureStart(f.a, {}); f.battle = {}; };
  const error = (f, code = "rate") => stwCareError(f.a, { t:"Error", code, message:"发送过快" });
  const first = f => pong(f, -2), second = f => pong(f, -1);
  const go = (steps, gap) => {
    const f = dropServer(t, { 1:4, 15:1 });
    f.answer = false;
    f.run(250);
    for (const step of steps) { step(f); f.run(gap); }
    f.run(1000);
    f.battle = null;
    f.answer = true;
    f.run(30000);
    return f;
  };
  for (const gap of [0, 1000]) {
    for (const steps of [[first, error, fight, second], [first, fight, error, second], [fight, first, error, second],
      [first, error, second, fight], [first, error, second], [first, f => error(f, "bad_message"), fight, second],
      [first, error, fullGround, second], [first, error, f => bagNow(f, 9, { pile:3 }), second]]) {
      const f = go(steps, gap);
      assert.deepEqual(f.calls.map(c => c[0] - 8), [1]); // no repeat and no other cell
      assert.equal(f.dropped, 0);
      assert.equal(f.a.careSession.history.length, 0);
      assert.equal(f.auto.checked, false);
      assert.match(f.a.careSession.note, /发送过快，服务器没有收下/);
    }
    // Without the second pong the request stays unknown, as before.
    const u = go([first, error, fight], gap);
    assert.deepEqual(u.calls.map(c => c[0] - 8), [1]);
    assert.match(u.a.careSession.note, /未确认/);
    // An error outside the window is about another message, and other errors
    // come from the world. The fight did turn these requests away.
    for (const steps of [[error, first, fight, second], [first, fight, second, error], [first, f => error(f, "trade"), fight, second]]) {
      const f = go(steps, gap);
      assert.deepEqual(f.calls.map(c => c[0] - 8), [1,1,15,1,1,1]);
      assert.equal(f.dropped, 5);
      assert.equal(f.auto.checked, true);
    }
    const g = go([error, first, f => bagNow(f, 9, { pile:3 }), f => { second(f); error(f); f.answer = true; }], gap);
    assert.deepEqual(g.calls.map(c => c[0] - 8), [1,15,1,1,1]);
    assert.equal(g.auto.checked, true);
  }
});

// #2803 review 8275947976. The world also turns away a count, an item or a flag
// that no longer fits, and says nothing. A fight that starts after that had no
// part in it, so the request stays without a known reason.
test("STW #131-auto never blames a fight for a drop the changed cell turned away", t => {
  const fight = f => { stwCaptureStart(f.a, {}); f.battle = {}; };
  const first = f => pong(f, -2), second = f => pong(f, -1);
  const go = (steps, gap) => {
    const f = dropServer(t, { 1:4, 15:1 });
    f.answer = false;
    f.run(250);
    for (const step of steps) { step(f); f.run(gap); }
    f.run(1000);
    f.battle = null;
    f.answer = true;
    f.run(30000);
    return f;
  };
  // One dropped by hand before our request, a fuller stack, an empty cell,
  // another item, and the same item no longer free to drop.
  for (const change of [{ pile:3 }, { pile:5 }, { pile:0 }, { instance:"two" }, { guard:"h" }, { flags:0 }]) {
    let was;
    const hand = f => { was = f.d.inventory; bagNow(f, 9, change, 0); }, back = f => { f.d.inventory = was; };
    for (const gap of [0, 1000]) for (const steps of [
      [hand, first, second], [hand, first, fight, second], [hand, fight, first, second],
      // After the first pong but before the fight: which came first, our request
      // or the change, does not show. Unknown, so no repeat.
      [first, hand, second], [first, hand, fight, second],
      // Fitting again later does not show what the world saw.
      [hand, first, back, fight, second], [first, hand, fight, back, second],
      // The ground is looked at last, so this line answers something else.
      [hand, first, fullGround, second]]) {
      const f = go(steps, gap);
      assert.deepEqual(f.calls.map(c => c[0] - 8), [1]); // no repeat and no other cell
      assert.equal(f.dropped, 0);
      assert.equal(f.a.careSession.history.length, 0);
      assert.equal(f.auto.checked, false);
      assert.match(f.a.careSession.note, steps.includes(fight) ? /对不上/ : /未确认/);
    }
  }
  for (const gap of [0, 1000]) {
    // The fight met the very stack we asked for. What a round uses up later
    // is no part of the reason.
    for (const [steps, want] of [[[first, fight, second], [1,1,15,1,1,1]], [[fight, first, second], [1,1,15,1,1,1]],
      [[first, fight, f => bagNow(f, 9, { pile:3 }, 0), second], [1,1,15,1,1]],
      [[first, fight, second, f => bagNow(f, 9, { pile:3 }, 0)], [1,1,15,1,1]],
      [[first, fight, second, f => bagNow(f, 9, { pile:0 }, 0)], [1,15]]]) {
      const f = go(steps, gap);
      assert.deepEqual(f.calls.map(c => c[0] - 8), want);
      assert.equal(f.dropped, want.length - 1);
      assert.equal(f.auto.checked, true);
    }
    // Dropped first, fight second: the receipt moves the turn on.
    const g = go([first, f => bagNow(f, 9, { pile:3 }), fight, second], gap);
    assert.deepEqual(g.calls.map(c => c[0] - 8), [1,15,1,1,1]);
    assert.equal(g.auto.checked, true);
    // Refused on full ground: the same cell waits for other ground.
    for (const late of [f => {}, f => bagNow(f, 9, { pile:3 }, 0)]) {
      const h = go([first, fullGround, late, second, f => { f.free = 0; }], gap);
      assert.deepEqual(h.calls.map(c => c[0] - 8), [1]);
      assert.equal(h.auto.checked, true);
    }
  }
});

// #2803 review 8276516104. A neighbour can open a trade between our first ping
// and the drop. The world turns the drop away in silence, and the next fight
// closes the trade before it starts. The cell never changes. A stall of our own
// or a visit to one does the same.
test("STW #131-auto never blames a fight for a drop a trade or a stall turned away", t => {
  const fight = f => { stwCaptureStart(f.a, {}); f.battle = {}; };
  const first = f => pong(f, -2), second = f => pong(f, -1);
  // World.broadcastMark tells us too, and the field keeps the latest one.
  const mark = (change, id = 7) => f => {
    if (id === 7) Object.assign(f.field.self, { trade:false, vendor:"" }, change);
    stwCareMark(f.a, { t:"ObjMark", id, ...change });
  };
  const trade = mark({ trade:true }), stall = mark({ vendor:"[石]店" }), free = mark({});
  const go = (steps, gap, before) => {
    const f = dropServer(t, { 1:4, 15:1 });
    f.field.self.id = 7;
    before?.(f);
    f.answer = false;
    f.run(250);
    for (const step of steps) { step(f); f.run(gap); }
    f.run(1000);
    f.battle = null;
    f.answer = true;
    f.run(30000);
    return f;
  };
  for (const gap of [0, 1000]) for (const on of [trade, stall]) {
    for (const [steps, before] of [[[first, on, free, fight, second]], [[on, first, free, fight, second]],
      [[first, free, fight, second], on], [[first, fight, second], on], [[first, on, free, second, fight]], [[first, on, second]]]) {
      const f = go(steps, gap, before);
      assert.deepEqual(f.calls.map(c => c[0] - 8), [1]); // no repeat and no other cell
      assert.deepEqual([f.dropped, f.d.inventory.dropCounts?.[9] ?? 0, f.d.inventory.items[0].pile], [0,0,4]);
      assert.equal(f.a.careSession.history.length, 0);
      assert.equal(f.auto.checked, false);
    }
  }
  for (const gap of [0, 1000]) for (const on of [trade, stall]) {
    // Over before the first pong, someone else's, or only after the second:
    // the fight is still the one reason left.
    for (const steps of [[on, free, first, fight, second], [first, mark({ trade:true, vendor:"[石]店" }, 8), fight, second],
      [first, fight, second, on, free], [first, free, fight, second]]) {
      const f = go(steps, gap);
      assert.deepEqual(f.calls.map(c => c[0] - 8), [1,1,15,1,1,1]);
      assert.equal(f.dropped, 5);
      assert.equal(f.auto.checked, true);
    }
    // Dropped before the trade opened: the receipt still counts.
    const g = go([first, f => bagNow(f, 9, { pile:3 }), on, free, fight, second], gap);
    assert.deepEqual(g.calls.map(c => c[0] - 8), [1,15,1,1,1]);
    assert.equal(g.auto.checked, true);
    // Full ground answers before a trade: no repeat on the same ground.
    const h = go([first, fullGround, on, free, second, f => { f.free = 0; }], gap);
    assert.deepEqual(h.calls.map(c => c[0] - 8), [1]);
    assert.equal(h.auto.checked, true);
  }
});

test("STW #131-auto both pages say it drops on foot and pauses in a fight, as it does", t => {
  const { a, d, page, arm, calls } = fixture(t);
  // Only the tab in view, or every tab.
  const text = (n, all) => (n.textContent ?? "") + n.children.filter(x => all || !x.hidden).map(x => text(x, all)).join("\n");
  assert.match(text(page), /战斗和任务中暂停。自动丢弃在正常走路时也会丢，其他各项停下后才做。/);
  assert.doesNotMatch(text(page, true), /移动和任务中暂停|任何操作|所有操作/);
  for (const fieldOnly of [false, true]) {
    renderStwCare(page, a, fieldOnly);
    assert.match(text(page, true), /勾选后立即执行，无需逐件确认。正常走路时也会丢，战斗中暂停，战后继续。/);
    assert.equal(/其他各项停下后才做/.test(text(page)), !fieldOnly);
  }
  renderStwCare(page, a);
  let state = {}, field = {}, now = 0;
  a.host.state = () => ({ ...state, field:{ self:{}, ...field } });
  a.host.dropItem = (...args) => calls.push(["drop", ...args]);
  const sent = (code, s, f, task) => {
    stwCareReset(a);
    d.battle = undefined;
    a.serverTask = null;
    renderStwCare(page, a);
    d.inventory.items = [{ id:1245, slot:9, pile:1, name:"最棒的气力肉", image:24037, guard:"g", flags:256 | 64, instance:"one", fieldMPKey:"m", battleRecovery:"mp" },
      ...code === "131-stack" ? [{ id:1245, slot:10, pile:1, name:"最棒的气力肉", image:24037, guard:"g", flags:256 | 64, instance:"two" }] : []];
    calls.length = 0;
    if (code === "131-auto") arm("131-1065");
    arm(code);
    [state, field, a.serverTask] = [s, f, task ?? null];
    if (s.battle) d.battle = {};
    for (let i = 0; i < 4; i++) stwCareTick(a, now += 500);
    return calls.map(c => c[0]);
  };
  const walks = [[{ manual:true }, {}], [{}, { target:[9,9] }], [{}, { self:{ moving:() => true } }]];
  assert.deepEqual(sent("131-auto", {}, {}), ["drop"]);
  for (const w of walks) assert.deepEqual(sent("131-auto", ...w), ["drop"]);
  for (const w of [[{}, {}], ...walks]) {
    assert.deepEqual(sent("131-auto", { ...w[0], battle:{} }, w[1]), []);
    assert.deepEqual(sent("131-auto", w[0], { ...w[1], locked:true }), []);
    assert.deepEqual(sent("131-auto", ...w, { state:"running" }), []);
  }
  // The rest of the page does wait for the player to stop.
  assert.deepEqual(sent("131-stack", {}, {}), ["move"]);
  for (const w of walks) assert.deepEqual(sent("131-stack", ...w), []);
});

test("STW #131-auto says why it is idle during a task, a route or a parcel grant", t => {
  const { a, d, page, arm, calls } = fixture(t);
  a.host.dropItem = (...args) => calls.push(args);
  d.inventory.items = [{ slot:9, pile:1, name:"肉", image:24001, guard:"guard", flags:256, instance:"one" }];
  pickCells(page, "131-1368", [1]);
  page.get("131-1368-words").value = "肉";
  arm("131-1368");
  arm("131-auto");
  const note = () => page.get("131-auto-note").textContent;
  a.serverTask = { state:"running" };
  stwCareTick(a, 0);
  assert.match(note(), /任务进行中/);
  a.serverTask = null;
  a.run = { mode:"route" };
  stwCareTick(a, 500);
  assert.match(note(), /路线/);
  a.run = null;
  a.teamSession = { permit:{} };
  stwCareTick(a, 1000);
  assert.match(note(), /寄送/);
  assert.deepEqual(calls, []);
  a.teamSession = null;
  stwCareTick(a, 1500);
  assert.equal(calls.length, 1);
  assert.equal(note(), "");
});

test("STW #131 disposal text survives a login but every permission starts off", t => {
  const { a, d, page, arm, calls } = fixture(t);
  a.host.dropItem = (...args) => calls.push(args);
  d.inventory.items = [{ slot:9, pile:1, name:"肉", image:24001, guard:"guard", flags:256, instance:"one" }];
  pickCells(page, "131-1368", [1,2]);
  page.get("131-1368-words").value = "肉|石头";
  arm("131-1368");
  arm("131-1065");
  arm("131-auto");
  assert.doesNotMatch(JSON.stringify(a.policy.care), /guard|instance|enabled/);
  a.policy = JSON.parse(JSON.stringify(a.policy));
  stwCareReset(a);
  renderStwCare(page, a);
  assert.deepEqual(cellsOf(page, "131-1368"), [1,2]);
  assert.equal(page.get("131-1368-words").value, "肉|石头");
  for (const code of ["131-1366", "131-1368", "131-1065", "131-auto"]) assert.equal(page.get(code).checked, false);
  stwCareTick(a, 0);
  assert.deepEqual(calls, []);
  a.policy.care.discard = { include:{ slots:[1], words:null } };
  stwCareReset(a);
  renderStwCare(page, a);
  assert.deepEqual(cellsOf(page, "131-1368"), []);
});

test("STW #131 1528 and 1529 list the same cells apart and refill each of them", t => {
  const { a, d, page } = fixture(t);
  const last = 45;
  const both = ["131-1366", "131-1368"];
  for (const code of both) {
    assert.ok(page.get(lists[code] + "-" + last));
    assert.equal(page.get(lists[code] + "-" + (last + 1)), undefined);
    assert.deepEqual(cellsOf(page, code), []);
  }
  for (const code of both) for (let n = 1; n <= last; n++) {
    pickCells(page, code, [n]);
    stwCareReset(a);
    a.policy = JSON.parse(JSON.stringify(a.policy));
    renderStwCare(page, a);
    assert.deepEqual(both.map(c => cellsOf(page, c)), both.map(c => c === code ? [n] : []));
    pickCells(page, code, []);
  }
  // A plan saved by the typed field opens as ticked cells. Bad text ticks none.
  a.policy.care.discard = { except: { slots: "2， 15,0,46,1-3,x", words: "石头" }, include: { slots: "1", words: "肉" } };
  stwCareReset(a);
  renderStwCare(page, a);
  assert.deepEqual(both.map(c => cellsOf(page, c)), [[2,15],[1]]);
  // The list names what is in a cell now, and keeps naming it as the bag changes.
  const label = () => page.get("131-1529").children[1].children[1].children[1].textContent;
  assert.equal(label(), "1 肉");
  d.inventory.items = [];
  stwCareTick(a, 0);
  assert.equal(label(), "1");
});

test("STW #131 cells on the three pages never stand in for each other", t => {
  for (const code of ["131-1366", "131-1368"]) for (const n of [1,15,16,30,31,45]) {
    const { a, d, page, arm, calls } = fixture(t);
    const bag = [1,15,16,30,31,45].map(c => ({ slot:c + 8, pile:1, guard:"g", flags:256, instance:"i" + c, usable:true, name:"矿" }));
    d.inventory.items = bag;
    a.host.dropItem = slot => {
      calls.push(slot);
      d.inventory.items = d.inventory.items.filter(i => i.slot !== slot);
      d.inventory.dropCounts = { ...d.inventory.dropCounts, [slot]:1 };
    };
    pickCells(page, code, [n]);
    page.get(code + "-words").value = code === "131-1366" ? "肉" : "矿";
    arm(code);
    arm("131-auto");
    for (let now = 0; now < 5000; now += 500) stwCareTick(a, now);
    assert.deepEqual(calls, [n + 8]);
  }
});

test("STW #131 decides one request per item: meat, then not containing, then containing", t => {
  const item = (name, memo = "", more = {}) => ({ slot:9, pile:1, guard:"g", flags:256, instance:"i", usable:true, name, memo, ...more });
  const run = (name, except, include, plain, bag, turns = 1) => {
    const { a, d, page, arm, calls } = fixture(t);
    d.inventory.items = [bag];
    a.host.dropItem = slot => calls.push([slot, a.careSession.pending?.label]);
    for (const [code, row] of [["131-1366", except], ["131-1368", include]]) if (row) {
      pickCells(page, code, row[0]);
      page.get(code + "-words").value = row[1];
      arm(code);
    }
    if (plain) arm("131-1065");
    globalThis.alert = () => {};
    const on = arm("131-auto").checked;
    for (let i = 0; i < turns; i++) stwCareTick(a, i * 500);
    assert.ok(calls.length <= 1, name);
    return on ? calls.length : "refused";
  };
  const both = [[1], "上"], low = [[1], "下"];
  for (const [name, want] of [["上下", 1], ["上", 0], ["下", 1], ["无", 1]])
    assert.equal(run(name, both, low, false, item(name), 6), want, name); // both lists hold the cell, still one request
  assert.equal(run("memo", [[1], "矿"], null, false, item("石", "一块矿石")), 0);
  assert.equal(run("memo", null, [[1], "矿"], false, item("石", "一块矿石")), 1);
  assert.equal(run("one of several", null, [[1], "木|矿"], false, item("矿")), 1);
  assert.equal(run("no words", [[1], " | "], null, false, item("石")), "refused");
  assert.equal(run("first without words", [[1], ""], low, false, item("下")), 1);
  assert.equal(run("first without cells", [[], "石"], low, false, item("上")), 0);
  assert.equal(run("no cell", [[], "矿"], null, false, item("石")), "refused");
  assert.equal(run("other cell", [[2], "矿"], [[3], "石"], false, item("石")), 0);
  assert.equal(run("protected", [[1], "矿"], null, false, item("石", "", { flags:0 })), 0);
  // 1065 looks at the whole bag and needs no cell. A stack is one request too.
  assert.equal(run("meat", [[1], "肉"], null, true, item("肉", "", { usable:false, pile:9 }), 6), 1);
  assert.equal(run("meat with a use", [[1], "肉"], null, true, item("肉", "耐久力20前后回复")), 0);
});

// #2540 8250769411, PM 8251206358: the shared samples of stw-quick-2540-v1.json.
const quickBag = [[1,"小块气力肉","气力回复 5",1240],[4,"小点心肉","耐 20 回复",12888],[7,"石块","普通材料"],[10,"宠物忠诚肉片","宠物忠诚度提升",1811],
  [15,"带骨的气力肉","气力回复 15",1242],[16,"任务信","不可丢弃"],[18,"普通的气力肉","气力回复 10",1241],[25,"非常好吃的肉","耐 330 回复",12896],
  [27,"石块","普通材料"],[31,"大片的气力肉","气力回复 25",1243],[35,"超级好吃的肉","耐 400 回复",12897],[40,"贝壳","普通材料"],[45,"小块气力肉","气力回复 5",1240]]
  .map(([cell,name,memo,id = 5000]) => ({ id, slot:cell + 8, pile:1, name, memo, guard:"g" + name, instance:"i" + cell, flags:name === "任务信" ? 0 : 256, usable:true,
    ...id > 12000 && id < 13000 ? { battleRecovery:"hp", fieldHPKey:"h" } : {}, ...id >= 1240 && id <= 1245 ? { battleRecovery:"mp", fieldMPKey:"m" } : {} }));
const quickRows = ["131-1366", "131-1368"];
function quick(t, fieldOnly = false) {
  const f = fixture(t), { a, d, page, calls } = f, alerts = [];
  globalThis.alert = text => alerts.push(text);
  let saves = 0;
  a.savePolicy = () => saves++;
  d.inventory.items = quickBag.map(i => ({ ...i }));
  for (const key of ["dropItem", "itemMove", "itemUse", "petState", "petDrop", "ping"]) a.host[key] = (...args) => calls.push([key, ...args]);
  a.dropItems = slots => calls.push(["dropItems", slots.map(n => n - 8)]);
  const again = () => renderStwCare(page, a, fieldOnly);
  again();
  return { ...f, alerts, again, saves: () => saves,
    get: code => page.get(code), text: code => page.get(code).textContent,
    press: code => page.get(code).onclick(),
    type(code, text) { const n = page.get(lists[code] + "-range"); n.value = text; n.oninput(); return n; },
    words(code, text) { const n = page.get(code + "-words"); n.value = text; n.oninput(); },
    flip(code) { const n = page.get(code); n.checked = !n.checked; n.onchange(); return n; },
    name(code, name) { for (let i = 1, n; n = page.get(code + "-" + i); i++) if (f.page.get(code).children[1].children[i - 1].children[1].textContent.startsWith(name)) return n; },
    shown(code) { const m = /(?:匹配|合计|范围)：(?:\d+ 格 · )?(.*?)(?:（这行|，共|$)/.exec(page.get(code).textContent)[1];
      return [...m.matchAll(/(?:^|、)([\d,-]+) /g)].flatMap(v => v[1].split(",")).flatMap(v => { const [x, y = x] = v.split("-").map(Number); return Array.from({ length:y - x + 1 }, (_, n) => x + n); }).sort((x, y) => x - y); } };
}
test("STW #131 cells can be typed as 1-15,25-35, whole or not at all", t => {
  const f = quick(t);
  for (const code of quickRows) {
    const other = quickRows.find(c => c !== code), range = f.get(lists[code] + "-range");
    pickCells(f.page, other, [2,44]);
    for (const [text, want, count] of [["1-15,25-35","1-15,25-35",26], ["1-15， 10-15 25 - 35，35","1-15,25-35",26], ["1 16 31 15 30 45","1,15-16,30-31,45",6],
      ["1-1,45","1,45",2], ["31-45,16-30,1-15","1-45",45], ["15,16,17,29-31","15-17,29-31",6], ["１、３－５","1,3-5",4], ["","",0]]) {
      f.type(code, text);
      assert.equal(range.value, text); // left alone while typing
      range.onchange();
      assert.equal(range.value, want);
      assert.equal(cellsOf(f.page, code).length, count, text);
      assert.equal(f.a.policy.care.discard[code === "131-1366" ? "except" : "include"].slots, cellsOf(f.page, code).join(","));
      assert.equal(f.text(lists[code] + "-range-note"), "");
    }
    f.type(code, "1-15,25-35");
    f.again();
    assert.equal(f.get(lists[code] + "-range").value, "1-15,25-35");
    for (const text of ["1-15,0","46","10-9","x2","2,","3,,4","1-2-,3","-3","1.5","1-15,25-46","01x"]) {
      pickCells(f.page, code, [7,16]);
      f.words(code, "石");
      if (!f.get(code).checked) f.flip(code);
      // The keys go in one by one. The parts that parse on the way must not stay.
      for (let n = 1; n <= text.length; n++) f.type(code, text.slice(0, n));
      f.get(lists[code] + "-range").onchange();
      assert.equal(f.get(lists[code] + "-range").value, text);
      assert.deepEqual(cellsOf(f.page, code), [7,16], text);
      assert.match(f.text(lists[code] + "-range-note"), /没有生效/);
      assert.match(f.text(code + "-preview"), /格段写错/);
      assert.equal(f.arm("131-auto").checked, false, text);
      assert.match(f.alerts.at(-1), /格段写错/);
      f.again(); // closing and opening the page keeps the draft
      assert.equal(f.get(lists[code] + "-range").value, text);
      assert.deepEqual(cellsOf(f.page, code), [7,16]);
      f.press(code + "-undo");
      assert.equal(f.get(lists[code] + "-range").value, "7,16");
      assert.equal(f.arm("131-auto").checked, true, text);
      f.flip("131-auto");
    }
    assert.deepEqual(cellsOf(f.page, other), [2,44]);
    f.flip(code);
    pickCells(f.page, other, []);
  }
  for (let now = 0; now < 3000; now += 500) stwCareTick(f.a, now);
  assert.deepEqual(f.calls, []);
});
test("STW #131 whole pages and runs are picked by tapping, one row at a time", t => {
  for (const fieldOnly of [false, true]) for (const code of quickRows) {
    const f = quick(t, fieldOnly);
    const other = quickRows.find(c => c !== code), l = lists[code], value = () => f.get(l + "-range").value;
    f.words(code, "原词");
    f.flip(l + "-page-1");
    f.flip(l + "-span-2");
    assert.equal(f.get(l + "-span-3").checked, true);
    f.flip(l + "-25");
    assert.equal(value(), "1-15,25");
    f.flip(l + "-35");
    assert.equal(value(), "1-15,25-35");
    assert.equal(f.get(l + "-page-1").checked, true);
    assert.equal(f.get(l + "-span-2").checked, false); // one run, then plain ticking again
    f.flip(l + "-30");
    assert.equal(value(), "1-15,25-29,31-35");
    f.flip(l + "-span-1"); // backwards, from a ticked cell
    f.flip(l + "-31");
    f.flip(l + "-29");
    assert.equal(value(), "1-15,25-35");
    f.flip(l + "-page-1");
    assert.equal(value(), "25-35");
    f.flip(l + "-span-1");
    f.flip(l + "-span-1"); // pressed twice means off
    f.flip(l + "-45");
    f.flip(l + "-45");
    assert.equal(value(), "25-35");
    f.flip(l + "-page-3");
    assert.equal(value(), "25-45"); // each page only its own fifteen
    f.flip(l + "-page-2");
    assert.equal(value(), "16-45");
    f.type(code, "25-35").onchange(); // leaving the field settles the text
    f.type(code, "x"); // ticking takes over from a wrong text, starting from what still holds
    f.flip(l + "-1");
    assert.equal(value(), "1,25-35");
    f.type(code, "x");
    assert.deepEqual(cellsOf(f.page, code).length, 12);
    f.words(code, "改过");
    f.press(code + "-undo");
    assert.equal(value(), "");
    assert.equal(f.get(code + "-words").value, "");
    assert.equal(f.get(code + "-undo").disabled, true);
    assert.deepEqual(cellsOf(f.page, other), []);
    assert.deepEqual(f.calls, []);
  }
});
test("STW #131 previews name exactly what the rules match, before anything is armed", t => {
  for (const [except, exceptWords, include, words, plain, want] of [["","","1-15,25-35","肉",false,[1,4,10,15,25,31,35]], ["","","1-45","肉",false,[1,4,10,15,18,25,31,35,45]],
    ["","","1-45","小块气力肉",false,[1,45]], ["","","1-45","气力|忠诚",false,[1,10,15,18,31,45]], ["","","1-45","330 回复",false,[25]], ["","","1-45","还没有的物品",false,[]],
    ["","","","",false,[]], ["","","","",true,[1,10,15,18,31,45]], ["1-15","肉","1-15","石块|忠诚",false,[7,10]], ["16-16","贝壳","16","信",false,[]]]) {
    const f = quick(t);
    for (const [code, cells, text] of [["131-1366", except, exceptWords], ["131-1368", include, words]]) if (cells) {
      f.type(code, cells);
      f.words(code, text);
      assert.match(f.text(code + "-preview"), /未勾选/);
      if (code === "131-1368" && !except) assert.match(f.text("131-preview"), /还没有可用的条件/);
      f.flip(code);
      assert.doesNotMatch(f.text(code + "-preview"), /未勾选/);
    }
    if (plain) f.flip("131-1065");
    assert.deepEqual(f.shown("131-preview"), want, words);
    if (!except && include) assert.deepEqual(f.shown("131-1368-preview"), want);
    assert.deepEqual(f.calls, []);
    // The preview and the sender agree, piece by piece.
    if (!want.length) continue;
    f.a.host.dropItem = slot => {
      f.calls.push(slot - 8);
      f.d.inventory.items = f.d.inventory.items.filter(i => i.slot !== slot);
      f.d.inventory.dropCounts = { ...f.d.inventory.dropCounts, [slot]:1 };
    };
    f.a.host.ping = seq => stwCarePong(f.a, { t:"Pong", seq });
    f.arm("131-auto");
    for (let now = 0; now < 9000; now += 500) stwCareTick(f.a, now);
    assert.deepEqual(f.calls, want);
    assert.match(f.text("131-preview"), /没有匹配/);
  }
  const f = quick(t);
  f.type("131-1368", "1-45");
  f.words("131-1368", "肉");
  Object.assign(f.d.inventory.items.find(i => i.slot === 15), { name:"肉松" });
  Object.assign(f.d.inventory.items.find(i => i.slot === 35), { name:"干肉片" });
  stwCareTick(f.a, 0); // the bag moved on while the page is open
  assert.deepEqual(f.shown("131-1368-preview"), [1,4,7,10,15,18,25,27,31,35,45]);
});
test("STW #131 names from the bag go into the words and never start a drop", t => {
  const f = quick(t);
  f.d.inventory.items.push({ slot:50, pile:1, name:"黑|白石", guard:"x", flags:256, instance:"split" });
  f.again();
  for (const code of quickRows) {
    const words = () => f.get(code + "-words").value, pick = name => { const n = f.name(code + "-name", name); n.checked = !n.checked; n.onchange(); return n; };
    f.words(code, "肉| 自写的");
    pick("小块气力肉");
    assert.equal(words(), "肉| 自写的|小块气力肉");
    assert.equal(f.get(code + "-name").children[1].children.filter(r => r.children[1].textContent === "小块气力肉").length, 1);
    pick("石块");
    pick("小块气力肉");
    pick("石块");
    assert.equal(words(), "肉| 自写的");
    f.words(code, "贝壳");
    assert.equal(f.name(code + "-name", "贝壳").checked, true);
    assert.equal(f.name(code + "-name", "黑|白石").disabled, true);
    f.get(code + "-words").maxLength = 240;
    f.words(code, "长".repeat(238));
    assert.equal(pick("石块").checked, false); // 238 + 1 + 2
    assert.equal(words().length, 238);
    f.words(code, "石");
    f.type(code, "1-45");
    f.flip(code);
    assert.equal(f.arm("131-auto").checked, true);
    pick("贝壳");
    assert.equal(f.get("131-auto").checked, false); // new words need a new start
    f.flip(code);
  }
  const names = f.get("131-1368-name");
  f.d.inventory.items = [{ slot:9, pile:1, name:"新来的", guard:"n", flags:256, instance:"new" }];
  names.children[0].onclick();
  const row = f.name("131-1368-name", "新来的");
  assert.ok(row);
  names.open = true;
  names.ontoggle?.();
  names.children[0].onclick(); // closing
  assert.equal(f.name("131-1368-name", "新来的"), row); // never replaced under the finger
  for (let now = 0; now < 3000; now += 500) stwCareTick(f.a, now);
  assert.deepEqual(f.calls, []);
  f.a.policy = JSON.parse(JSON.stringify(f.a.policy));
  stwCareReset(f.a);
  f.again();
  assert.equal(f.get("131-1368-words").value, "石|贝壳");
  assert.equal(f.get("131-1368").checked, false);
});
test("STW #131-manual keeps to whole names and says which stacks they are", t => {
  const f = quick(t);
  f.d.inventory.items.find(i => i.slot === 53).pile = 9;
  f.d.inventory.items.push({ slot:51, pile:2, name:"生肉", image:24001, guard:"raw", flags:256, instance:"raw" });
  f.again();
  const box = name => f.name("131-manual-name", name);
  const area = f.page.children[0].children[1].children.find(n => n["aria-label"] === "丢弃名单");
  assert.match(f.text("131-manual-preview"), /没有匹配/);
  area.value = "肉"; // a word for the automatic rows, not a name here
  area.oninput();
  assert.match(f.text("131-manual-preview"), /没有匹配/);
  box("小块气力肉").checked = true;
  box("小块气力肉").onchange();
  assert.equal(area.value, "肉\n小块气力肉");
  assert.equal(f.a.policy.care.names, "肉\n小块气力肉");
  assert.deepEqual(f.shown("131-manual-preview"), [1,45]);
  assert.match(f.text("131-manual-preview"), /共 10 个/);
  f.get("131-meat").checked = true;
  f.get("131-meat").onchange();
  assert.deepEqual(f.shown("131-manual-preview"), [1,43,45]);
  // Neither the picked cells nor their words reach the button.
  f.type("131-1368", "1-45");
  f.words("131-1368", "石块");
  assert.deepEqual(f.calls, []);
  f.press("131-manual");
  assert.deepEqual(f.calls.map(c => [c[0], [...c[1]].sort((x, y) => x - y)]), [["dropItems", [1,43,45]]]);
});

// #2708 8251865130: what undo hands back, and what a cell number may look like.
function quickSaved(t, fieldOnly, words = { "131-1366":"木材", "131-1368":"石块" }) {
  const f = quick(t, fieldOnly);
  f.d.inventory.items = quickBag.filter(i => i.name === "石块").map(i => ({ ...i })); // cells 7 and 27
  f.a.policy.care.discard = { except:{ slots:"7", words:words["131-1366"] }, include:{ slots:"7", words:words["131-1368"] } };
  stwCareReset(f.a);
  f.again();
  f.a.host.dropItem = slot => f.calls.push(slot - 8);
  f.a.host.ping = () => {};
  return { ...f, run() { for (let now = 0; now < 5000; now += 500) stwCareTick(f.a, now); return f.calls; } };
}
test("STW #131 undo takes back a tick added since the page opened", t => {
  for (const fieldOnly of [false, true]) for (const code of quickRows) {
    const other = quickRows.find(c => c !== code), where = code + (fieldOnly ? " 内嵌" : ""), undo = f => f.get(code + "-undo");
    // Nothing edited: 1065 alone finds no meat and sends nothing.
    let f = quickSaved(t, fieldOnly);
    assert.equal(undo(f).disabled, true);
    f.flip("131-1065");
    f.arm("131-auto");
    assert.deepEqual(f.run(), [], where);
    // Tick, move to 27, undo. The row is as it was found: 7, not ticked.
    f = quickSaved(t, fieldOnly);
    f.flip(code);
    f.type(code, "27");
    f.press(code + "-undo");
    assert.deepEqual(cellsOf(f.page, code), [7]);
    assert.equal(f.get(code).checked, false, where);
    assert.equal(undo(f).disabled, true);
    assert.match(f.text(code + "-preview"), /未勾选/);
    assert.match(f.text("131-preview"), /还没有可用的条件/);
    assert.equal(f.arm("131-auto").checked, false); // nothing left to start with
    f.flip("131-1065");
    f.arm("131-auto");
    assert.deepEqual(f.shown("131-preview"), []);
    assert.deepEqual(f.run(), [], where);
    // The tick alone can be undone, also while running, and that stops it.
    f = quickSaved(t, fieldOnly);
    f.flip(code);
    assert.equal(undo(f).disabled, false);
    assert.equal(f.arm("131-auto").checked, true);
    f.press(code + "-undo");
    assert.equal(f.get(code).checked, false);
    assert.equal(f.get("131-auto").checked, false);
    assert.deepEqual(f.run(), [], where);
    // A wrong range typed on top goes the same way.
    f = quickSaved(t, fieldOnly);
    f.flip(code);
    f.type(code, "27,");
    f.press(code + "-undo");
    assert.deepEqual([f.get(code).checked, f.get(lists[code] + "-range").value, f.text(lists[code] + "-range-note")], [false,"7",""]);
    // Ticked before this page opened: undo keeps it, and the switch stays off.
    f = quickSaved(t, fieldOnly);
    f.flip(code);
    f.flip(other);
    f.type(other, "3");
    f.again();
    assert.equal(undo(f).disabled, true);
    assert.equal(f.arm("131-auto").checked, true);
    f.type(code, "27");
    assert.equal(f.get("131-auto").checked, false);
    f.press(code + "-undo");
    assert.deepEqual([f.get(code).checked, cellsOf(f.page, code), f.get("131-auto").checked], [true,[7],false]);
    assert.deepEqual([f.get(other).checked, cellsOf(f.page, other)], [true,[3]]); // the other row is not touched
    // Taken off by hand: undo restores the cells, never the tick.
    f.flip(code);
    assert.equal(undo(f).disabled, true);
    f.type(code, "27");
    f.press(code + "-undo");
    assert.deepEqual([f.get(code).checked, cellsOf(f.page, code)], [false,[7]]);
    assert.deepEqual(f.run(), [], where);
    // What undo left is what a reopened page shows.
    f.again();
    assert.deepEqual([f.get(code).checked, f.get(other).checked, undo(f).disabled], [false,true,true]);
  }
});
test("STW #131 takes plain and full-width digits only, never circled or raised ones", t => {
  for (const fieldOnly of [false, true]) for (const code of quickRows) {
    for (const text of ["1-1⑤","1-1⁵","1-1₅","⑦","㉗","1-𝟏5","⒎","1-1\u200b5","1-1\ufeff5","1–15","1-15,２７x"]) {
      const f = quickSaved(t, fieldOnly, { "131-1366":"木材", "131-1368":"石块" });
      f.type(code, "2");
      f.get(lists[code] + "-range").onchange();
      f.flip(code);
      f.type(code, text);
      f.get(lists[code] + "-range").onchange();
      assert.equal(f.get(lists[code] + "-range").value, text);
      assert.deepEqual(cellsOf(f.page, code), [2], text);
      assert.match(f.text(lists[code] + "-range-note"), /没有生效/);
      assert.equal(f.arm("131-auto").checked, false, text);
      assert.deepEqual(f.run(), [], text);
    }
    const f = quickSaved(t, fieldOnly);
    for (const [text, want] of [["１－１５","1-15"], ["１，３、５　７","1,3,5,7"], ["２５ － ３５","25-35"], ["1\u00a03","1,3"]]) {
      f.type(code, text);
      f.get(lists[code] + "-range").onchange();
      assert.equal(f.get(lists[code] + "-range").value, want);
    }
  }
});
test("STW #131 reads a long paste whole or refuses it, never its first part", t => {
  for (const fieldOnly of [false, true]) for (const code of quickRows) {
    const f = quickSaved(t, fieldOnly), range = f.get(lists[code] + "-range"), words = f.get(code + "-words");
    assert.equal(range.maxlength, undefined); // the browser would cut the text before the page sees it
    assert.equal(words.maxlength, undefined);
    f.type(code, "2,".repeat(118) + "12,45"); // 241 characters, cut at 240 it asked for cell 4
    range.onchange();
    assert.deepEqual(cellsOf(f.page, code), [2,12,45]);
    f.type(code, "2,".repeat(200) + "46");
    assert.deepEqual(cellsOf(f.page, code), [2,12,45]);
    f.type(code, "9".repeat(5000));
    assert.ok(f.text(lists[code] + "-range-note").length < 80);
    f.press(code + "-undo");
    f.words(code, "贝".repeat(240));
    assert.equal(words.value.length, 240);
    f.words(code, "贝".repeat(238) + "|石块料");
    assert.equal(words.value, "贝".repeat(240));
    assert.equal(f.a.policy.care.discard[code === "131-1366" ? "except" : "include"].words, "贝".repeat(240));
    assert.match(f.alerts.at(-1), /最多 240 字/);
    const pick = f.name(code + "-name", "石块");
    pick.checked = true;
    pick.onchange();
    assert.equal(pick.checked, false);
    assert.equal(words.value, "贝".repeat(240));
    assert.deepEqual(f.run(), []);
  }
});

test("STW #131 reads a stored long value whole, and it can still be shortened", t => {
  // #2708 8252463625. 241 characters: cut at 240 the last word became 石块.
  for (const fieldOnly of [false, true]) for (const code of quickRows) for (const [saved, hit] of [
    ["木|".repeat(119) + "石块甲", false], ["木|".repeat(118) + "石块甲", false], ["石块甲", false], ["木|".repeat(119) + "石块", true], ["木|".repeat(140) + "石块", true]]) {
    const f = quickSaved(t, fieldOnly, { "131-1366":saved, "131-1368":saved }), words = f.get(code + "-words");
    assert.equal(words.value, saved);
    stwCareTick(f.a, 0);
    assert.deepEqual(f.calls, []); // nothing starts by itself
    f.flip(code);
    assert.equal(f.arm("131-auto").checked, true);
    const want = hit === (code === "131-1368") ? [7] : [];
    assert.deepEqual(f.shown("131-preview"), want, saved.length);
    assert.deepEqual(f.run().slice(0, 1), want, saved.length);
    assert.equal(f.a.policy.care.discard[code === "131-1366" ? "except" : "include"].words, saved);
    if (saved.length <= 240) continue;
    f.words(code, saved + "乙");
    assert.equal(words.value, saved);
    f.words(code, saved.slice(2));
    assert.equal(words.value, saved.slice(2));
  }
  // The cells likewise: cut at 240, ",45" became ",4" and the stone there went.
  for (const fieldOnly of [false, true]) for (const count of [117,118]) {
    const f = quickSaved(t, fieldOnly);
    f.d.inventory.items = [{ ...f.d.inventory.items[0], slot:12 }];
    f.a.policy.care.discard.include.slots = "2,".repeat(count) + "12,45";
    stwCareReset(f.a);
    f.again();
    assert.deepEqual(cellsOf(f.page, "131-1368"), [2,12,45]);
    f.flip("131-1368");
    assert.equal(f.arm("131-auto").checked, true);
    assert.deepEqual(f.run(), []);
  }
});

test("STW #131 a keyword that does not fit stops automatic discard, never leaves the old rule running", t => {
  // #2708 8252858309. The word was meant to keep the stone. Refused, 7 still went.
  const kinds = { type: f => f.words("131-1366", f.get("131-1366-words").value + "|石块"),
    pick(f) { const n = f.name("131-1366-name", "石块"); n.checked = true; n.onchange(); } };
  for (const fieldOnly of [false, true]) for (const [kind, add] of Object.entries(kinds)) for (const count of [118,119]) {
    const kept = "木|".repeat(count) + "木", fits = count === 118, where = [kind, count, fieldOnly].join(" ");
    const start = (now = 0, stone = false) => {
      const f = quickSaved(t, fieldOnly, { "131-1366":kept, "131-1368":"石块" });
      if (!stone) f.d.inventory.items = f.d.inventory.items.filter(i => i.slot !== 15);
      f.again();
      f.flip("131-1366");
      if (now === null) return f;
      assert.equal(f.arm("131-auto").checked, true);
      if (!stone) stwCareTick(f.a, now);
      assert.deepEqual(f.calls, []);
      return f;
    };
    const stone = { ...quickBag.find(i => i.slot === 15) };
    const settled = (f, on = false) => {
      assert.equal(f.get("131-auto").checked, on, where);
      assert.equal(!!f.a.careSession.enabled.discard, on, where);
      assert.equal(f.get("131-1366").checked, true, where); // the tick stays
      assert.equal(f.get("131-1366-words").value, fits ? kept + "|石块" : kept, where);
      assert.equal(f.a.policy.care.discard.except.words, f.get("131-1366-words").value);
      assert.equal(f.alerts.length, fits ? 0 : 1, where);
      if (!fits) assert.match(f.alerts[0], /最多 240 字/);
    };
    // Running with nothing to drop, then the stone comes in.
    let f = start();
    add(f);
    settled(f);
    if (!fits) assert.match(f.a.careSession.note, /没有收下/);
    f.d.inventory.items.push({ ...stone });
    for (let now = 500; now < 5000; now += 500) stwCareTick(f.a, now);
    assert.deepEqual(f.calls, [], where);
    // Started again by hand: the words in the box decide, once more in full.
    assert.equal(f.arm("131-auto").checked, true);
    stwCareTick(f.a, 5000);
    assert.deepEqual(f.calls, fits ? [] : [7], where);
    // The stone was there and the first beat had not come.
    f = start(0, true);
    add(f);
    settled(f);
    for (let now = 500; now < 5000; now += 500) stwCareTick(f.a, now);
    assert.deepEqual(f.calls, [], where);
    // Never started: refusing starts nothing and says nothing new.
    f = start(null);
    const note = f.a.careSession.note;
    add(f);
    settled(f);
    assert.equal(f.a.careSession.note, note);
    // One already asked for is waited out, not recalled, and nothing follows.
    f = quickSaved(t, fieldOnly, { "131-1366":kept, "131-1368":"石块" });
    f.d.inventory.items[0].pile = 3;
    f.flip("131-1366");
    f.arm("131-auto");
    stwCareTick(f.a, 0);
    assert.deepEqual(f.calls, [7]);
    const pending = f.a.careSession.pending;
    assert.equal(pending?.name, "discard");
    add(f);
    settled(f);
    assert.equal(f.a.careSession.pending, pending, where);
    f.d.inventory.items[0].pile = 2;
    for (let now = 500; now < 12000; now += 500) stwCareTick(f.a, now);
    assert.deepEqual(f.calls, [7], where);
    assert.equal(f.get("131-auto").checked, false);
  }
});
test("STW #131 a name can be taken out of an older, longer text", t => {
  for (const fieldOnly of [false, true]) for (const code of quickRows) {
    const saved = "木|".repeat(140) + "石块", f = quickSaved(t, fieldOnly, { "131-1366":saved, "131-1368":saved });
    const pick = f.name(code + "-name", "石块");
    assert.equal(pick.checked, true);
    f.flip(code);
    f.arm("131-auto");
    pick.checked = false;
    pick.onchange();
    assert.equal(f.get(code + "-words").value, saved.slice(0, -3));
    assert.equal(f.get("131-auto").checked, false);
    assert.deepEqual(f.alerts, []);
    assert.deepEqual(f.run(), []);
  }
});
test("STW #131 the two discard switches take a finger only on their own row, both ends", t => {
  const { page } = fixture(t);
  const box = (function find(n) { return n.heard?.touchend ? n : n.children.map(find).find(Boolean); })(page);
  const row = code => ({ code, closest() { return this; }, querySelector: q => q.includes(code + '"') || null });
  const plain = row("131-1065"), auto = row("131-auto"), other = row("131-1366"), text = { closest: () => null };
  const under = { plain, auto, other, text };
  document.elementFromPoint = x => under[x] ?? null;
  let now = 5000;
  const at = x => ({ clientX: x, clientY: 0 });
  const touch = (type, touches, changed = touches) => box.heard[type][0]({ touches: touches.map(at), changedTouches: changed.map(at), timeStamp: now += 50 });
  // The browser may hand the click to the row whatever the finger did.
  const click = (target, how = { detail: 1, pointerType: "touch" }) => {
    let stopped = false;
    box.heard.click[0]({ target, timeStamp: now += 5, preventDefault: () => { stopped = true; }, ...how });
    return !stopped;
  };
  const tap = (from, to, target) => { touch("touchstart", [from]); touch("touchend", [], [to]); return click(target); };
  for (const type of ["touchstart", "touchend", "touchcancel"]) assert.equal(box.heard[type][1].passive, true);
  for (const [name, own, near] of [["plain", plain, "auto"], ["auto", auto, "plain"]]) {
    assert.equal(tap(name, name, own), true);
    assert.equal(click(own), true, "the click the label passes to its box");
    for (const [from, to] of [["text", "text"], ["text", name], [name, "text"], [near, name], [name, near], ["gone", name]])
      assert.equal(tap(from, to, own), false, from + " to " + to);
    assert.equal(tap("text", "text", other), true, "other rows stay native");
    assert.equal(tap("text", "text", text), true);
    // Two fingers never count, whichever leaves first.
    touch("touchstart", [name]); touch("touchstart", [name, name]); touch("touchend", [name], [name]); touch("touchend", [], [name]);
    assert.equal(click(own), false);
    touch("touchstart", [name, name]); touch("touchend", [], [name, name]);
    assert.equal(click(own), false);
    touch("touchstart", [name]); touch("touchend", ["text"], [name]);
    assert.equal(click(own), false);
    touch("touchstart", [name]); touch("touchcancel", []);
    assert.equal(click(own), false);
    assert.equal(tap(name, name, own), true, "the next good tap works");
    now += 2000;
    assert.equal(click(own), false, "an old tap vouches for nothing");
    assert.equal(tap("text", "text", own), false);
    assert.equal(click(own, { detail: 0, pointerType: "" }), true, "space bar");
    assert.equal(click(own, { detail: 1, pointerType: "mouse" }), true);
    assert.equal(click(own, { detail: 1 }), false, "no pointerType, right after a miss");
    now += 2000;
    assert.equal(click(own, { detail: 1 }), true, "no pointerType, no touch: a mouse");
    assert.equal(click(own, { detail: 1, pointerType: "pen" }), true, "a desktop pen sends no touch");
    assert.equal(click(own), false, "a touch click without its touch");
    assert.equal(tap("text", "text", own), false);
    assert.equal(click(own, { detail: 1, pointerType: "pen" }), false, "a pen that does send touches is held to them");
  }
});
test("Lv.1 limits apply independently to actual max HP, attack, defence and agility", () => {
  const p = { level:1, name:"乌力", maxHp:39, hp:1, atk:8, def:6, agi:5 };
  const h = {names:[p.name], lockNames:true, level:1}, limits = {hp:39, atk:8, def:6, agi:5};
  const why = change => stwLevelOneReason({...p, ...change}, h, limits);
  assert.equal(why({}), "");
  for (const k of ["maxHp","atk","def","agi"]) assert.match(why({[k]:p[k]-1}), /不足/);
  for (const diff of [{maxHp:undefined},{def:NaN},{agi:0},{level:2},{name:"别的宠"}])
    assert.equal(why({atk:1,...diff}), "");
});

test("one mercy pet, release first failure once, keep four exact passes and never rescore", t => {
  const {a,d,calls} = fixture(t);
  d.pets.pets.length = 1;
  d.pets.ride = -1;
  a.policy.stw = {enabled:true};
  a.host.petDrop = (...args) => calls.push(args);
  a.stwHunt = {names:["乌力"], level:1, lockNames:true};
  const s = a.careSession;
  Object.assign(s, {enabled:{release:true}, hunt:a.stwHunt, screen:{hp:39,atk:8,def:6,agi:5}, catches:new Map()});
  let now = 0;
  function capture(slot, hp, id) {
    stwCaptureStart(a, {wild:true, fighters:[{slot:12,name:"乌力",level:1}]});
    s.fight.sent = 12;
    stwCaptureTurn(a, [{actor:0,target:12,kind:"capture",ok:true}], 0);
    d.pets.pets.push({slot,state:"rest",level:1,releaseGuard:id+":exact",name:"乌力",maxHp:hp,hp:1,atk:8,def:6,agi:5});
    stwCaptureEnd(a, {result:"win"});
    assert.equal(s.catches.get(slot),id);
    stwCareTick(a, now+=500);
    assert.equal(s.catches.size,0);
  }
  for(let i=1;i<=3;i++) capture(i,39,String(i));
  d.pets.pets[1].atk = 1;
  capture(4,38,"bad");
  assert.equal(stwCareTick(a, now+=500),true);
  assert.deepEqual(calls,[[4,"bad:exact"]]);
  d.pets.pets.pop();
  stwCareTick(a, now+=500);
  assert.equal(s.pending,null);
  capture(4,39,"four");
  assert.equal(d.pets.pets.length,5);
  assert.equal(calls.length,1);
});

test("legacy growth observation does not hold encounters, blocked Lv.1 screening times out safely", t => {
  const {a,d,calls,arm} = fixture(t);
  a.policy.stw = {enabled:true};
  a.stwHunt = {names:["乌力"], level:1, lockNames:true};
  a.policy.care.actual = 5;
  a.host.petDrop = (...args) => calls.push(args);
  arm("133-1106");
  const s = a.careSession;
  d.pets.pets.push({slot:3,level:1,state:"rest",name:"乌力",releaseGuard:"id:exact"});
  s.catches.set(3,"id");
  a.run = {mode:"train"};
  assert.equal(stwCareTick(a,0),false);
  assert.equal(s.catches.size,1);
  assert.equal(stwScreening(a),false);
  s.screen = {hp:39};
  s.screenAt = 100;
  a.finish = reason => { a.run = null; assert.match(reason,/保留/); };
  assert.equal(stwScreening(a),true);
  stwCareTick(a,8100,false);
  assert.equal(stwScreening(a),false);
  assert.equal(a.run,null);
  assert.deepEqual(calls,[]);
});

test("STW #187 yields to riding, another fighter, swap requests, automatic swap and server tasks", t => {
  const {a,d,arm,calls} = fixture(t);
  for (const cause of ["ride","replacement","swapRequest","petSwap","serverTask"]) {
    d.pets.battle = 0;
    d.pets.ride = 1;
    a.swapRequest = a.serverTask = null;
    a.policy.petSwap = false;
    const lock = arm("187-lock");
    assert.equal(lock.checked,true);
    d.pets.battle = cause === "replacement" ? 1 : -1;
    d.pets.pets[0].state = "standby";
    if (cause === "ride") d.pets.ride = 0;
    if (cause === "petSwap") a.policy.petSwap = true;
    if (cause === "swapRequest" || cause === "serverTask") a[cause] = {};
    a.careSession.next = 0;
    stwCareTick(a,10000);
    assert.equal(lock.checked,false,cause);
    assert.match(a.careSession.lockReason,/解除/);
  }
  assert.deepEqual(calls,[]);
});

test("STW #131-1532 waits for both inventory and MP, never re-arms a pending dose", t => {
  const {a,d,arm,page,calls} = fixture(t);
  const bottle = d.inventory.items.at(-1);
  delete bottle.target; // self (wire zero)
  delete d.status.mp;
  renderStwCare(page,a);
  assert.equal(arm("131-1532","medicine").checked,true);
  stwCareTick(a,0);
  assert.equal(arm("131-1532","medicine").checked,false);
  d.status.mp = 18;
  stwCareTick(a,500);
  stwCareTick(a,1000);
  assert.equal(a.careSession.pending.name,"mp");
  d.inventory.items.pop();
  stwCareTick(a,1500);
  assert.equal(a.careSession.pending,null);
  assert.equal(a.careSession.history.length,1);
  d.inventory.items.push({...bottle,instance:"next"});
  stwCareTick(a,2000);
  assert.deepEqual(calls,[["use",12,0,"medicine:mp:45:stack1"]]);
});

test("STW #131-1532 moving a bottle and a late status do not acknowledge a dose", t => {
  const {a,d,arm,calls} = fixture(t);
  arm("131-1532","medicine");
  stwCareTick(a,0);
  const bottle = d.inventory.items.pop();
  d.inventory.items.push({...bottle, slot:33});
  d.status.mp++;
  stwCareTick(a,500);
  assert.equal(a.careSession.pending.name,"mp");
  d.inventory.items.pop();
  stwCareTick(a,8000);
  assert.equal(a.careSession.pending,null);
  assert.equal(a.careSession.history.length,0);
  assert.match(a.careSession.note,/未确认/);
  stwCareTick(a,8500);
  assert.equal(calls.length,1);
});

test("STW #131-1532 runs out before the threshold and does not spend restocked bottles", t => {
  const {a,d,arm,calls} = fixture(t);
  d.status.mp = d.status.maxMp;
  const enabled = arm("131-1532","medicine");
  const bottle = d.inventory.items.pop();
  stwCareTick(a,0);
  assert.equal(enabled.checked,false);
  assert.equal(arm("131-1532","medicine").checked,false);
  d.inventory.items.push({...bottle,instance:"new"});
  d.status.mp--;
  stwCareTick(a,500);
  assert.deepEqual(calls,[]);
});

test("STW #131-1375 preserves a selected full-health meat slot and rejects a different stack receipt", t => {
  const {a,d,arm,page,calls} = fixture(t);
  const meat = {slot:13, name:"补血肉", memo:"回复耐久力", guard:"food", instance:"one",
    fieldHPKey:"hp", equip:-1, usable:true, image:24001, flags:1792, pile:2};
  d.inventory.items.push(meat);
  d.status.maxHp = d.status.hp;
  renderStwCare(page,a);
  const enabled = arm("131-1375","one");
  assert.equal(enabled.checked,true);
  meat.slot = 16;
  stwCareTick(a,0);
  assert.equal(enabled.checked,false);
  meat.slot = 13;
  d.status.hp--;
  stwCareTick(a,500);
  assert.equal(calls.length,0);
  arm("131-1375","one");
  stwCareTick(a,1000);
  assert.equal(arm("131-1532","medicine").checked,false);
  d.inventory.items[d.inventory.items.length-1] = {...meat, instance:"other", pile:1};
  d.status.hp++;
  stwCareTick(a,1500);
  assert.equal(a.careSession.pending.name,"eatMeat");
  delete d.inventory;
  stwCareTick(a,9000);
  assert.equal(a.careSession.pending,null);
  assert.equal(a.careSession.history.length,0);
  assert.deepEqual(calls,[["use",13,0,"food:meat:one:2"]]);
});

test("131: capped doses wait for both signals and only use the confirmed inventory", t => {
  const {a,d,arm,page,calls} = fixture(t);
  const bottle = d.inventory.items.at(-1);
  d.inventory.items.push({...bottle,slot:53,instance:"other"});
  page.get("131-1532-limit").value = "2";
  const control = arm("131-1532","medicine");
  stwCareTick(a,0);
  assert.equal(calls.length,1);
  d.inventory.items = d.inventory.items.filter(i=>i.slot!==12);
  stwCareTick(a,500);
  assert.equal(calls.length,1);
  d.status.mp++;
  stwCareTick(a,1000);
  assert.deepEqual(calls.map(x=>x[1]),[12,53]);
  assert.equal(control.checked,false);
  d.inventory.items = d.inventory.items.filter(i=>i.slot!==53);
  d.inventory.items.push({...bottle,instance:"fresh"});
  d.status.mp++;
  stwCareTick(a,1500);
  assert.equal(calls.length,2);
});

test("131: a replacement cancels the remainder of the approved doses", t => {
  const {a,d,arm,page,calls} = fixture(t);
  const bottle = d.inventory.items.at(-1);
  d.inventory.items.push({...bottle,slot:53,instance:"other"});
  page.get("131-1532-limit").value = "3";
  const control = arm("131-1532","medicine");
  stwCareTick(a,0);
  d.inventory.items = d.inventory.items.filter(i=>i.slot!==12);
  d.inventory.items.at(-1).instance = "unrelated";
  d.status.mp++;
  stwCareTick(a,500);
  assert.equal(calls.length,1);
  assert.equal(control.checked,false);
});

test("131: meat quota is bounded by one stack and stops on timeout", t => {
  const {a,d,arm,page,calls} = fixture(t);
  const meat = {slot:53,name:"补血肉",memo:"回复耐久力",guard:"food",instance:"one",
    fieldHPKey:"hp",equip:-1,usable:true,image:24001,flags:1792,pile:3};
  d.inventory.items.push(meat);
  d.status.maxHp = 100;
  renderStwCare(page,a);
  page.get("131-1375-limit").value="3";
  const control=arm("131-1375","one");
  stwCareTick(a,0);
  meat.pile--;
  stwCareTick(a,500);
  assert.equal(calls.length,1);
  d.status.hp++;
  stwCareTick(a,1000);
  assert.deepEqual(calls.map(x=>x[3]),["food:meat:one:3","food:meat:one:2"]);
  stwCareTick(a,9000);
  assert.equal(control.checked,false);
  meat.pile--;
  d.status.hp++;
  stwCareTick(a,9500);
  assert.equal(calls.length,2);
});
