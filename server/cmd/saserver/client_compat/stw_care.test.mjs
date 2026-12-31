import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
const { stwScreening, stwLevelOneReason, stwCaptureStart, stwCaptureTurn, stwCaptureEnd, stwReleaseReason, stwCareAssess, stwCareTick, stwCareReset, renderStwCare } = await import(
  pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));

function fixture(t) {
  class El {
    children = [];
    setAttribute(k, v) { this[k] = v; }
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
  a.host.dropItem = (...args) => calls.push(args);
  const candidate = { slot: 9, pile: 2, name: "肉", memo: "保留|普通", image: 24001,
    guard: "guard", flags: 256, instance: "one" };
  d.inventory.items = [candidate, {...candidate, slot:10, flags:0}, {...candidate, slot:53, instance:"last"}];
  for (const [code, words] of [["131-1366", "石头|保留"], ["131-1368", "普通"]]) {
    page.get(code+"-slots").value = "1,2,45";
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
  candidate.pile = 1;
  d.inventory.dropCounts = {9:1};
  stwCareTick(a, 1500);
  assert.deepEqual(calls[1], [9,"guard:stw:one",1]);
  d.inventory.items.shift();
  d.inventory.dropCounts[9]++;
  stwCareTick(a, 2000);
  assert.deepEqual(calls[2], [53,"guard:stw:last",2]);
  stwCareTick(a, 11000);
  assert.equal(a.careSession.enabled.discard, false);
});

test("STW #131-1065 keeps every meat of the item table that has a use, by hand and automatically", t => {
  const { a, d, page, arm, calls } = fixture(t);
  const meat = { pile:1, guard:"g", usable:true };
  // Names, images, memos and server marks as the current item table yields them.
  d.inventory.items = [
    {...meat, slot:9, instance:"1811", id:1811, name:"宠物忠诚肉片", memo:"肉汁丰富的肉片              宠物的忠诚度+10上升", image:24035, flags:257},
    {...meat, slot:10, instance:"1796", id:1796, name:"毒蛇的肉", memo:"前后10回合中毒              含有剧毒的蛇肉", image:24042, flags:1},
    {...meat, slot:11, instance:"1816", id:1816, name:"超级补的肉", memo:"我方全体体力回复", image:24042, flags:1},
    {...meat, slot:12, instance:"1234", id:1234, name:"小块肉", memo:"耐久力20前后回复", image:24008, flags:257, battleRecovery:"hp"},
  ];
  const picked = [];
  a.dropItems = slots => picked.push(...slots);
  a.host.dropItem = slot => {
    calls.push(slot);
    d.inventory.items = d.inventory.items.filter(i => i.slot !== slot);
    d.inventory.dropCounts = {...d.inventory.dropCounts, [slot]:1};
  };
  page.get("131-meat").checked = true;
  page.get("131-manual").onclick();
  arm("131-1065");
  arm("131-auto");
  for (let now = 0; now < 3000; now += 500) stwCareTick(a, now);
  assert.deepEqual([picked, calls], [[], []]);
  // Invented: no such item exists today. A meat without any use would go.
  d.inventory.items.push({ slot:14, pile:1, guard:"g", instance:"none", name:"无用途的肉", memo:"", image:24001, flags:257 });
  page.get("131-manual").onclick();
  for (let now = 3000; now < 6000; now += 500) stwCareTick(a, now);
  assert.deepEqual([picked, calls], [[14], [14]]);
  // A keyword the player typed still reaches the loyalty meat.
  page.get("131-1368-slots").value = "1";
  page.get("131-1368-words").value = "忠诚";
  arm("131-1368");
  arm("131-auto");
  for (let now = 6000; now < 9000; now += 500) stwCareTick(a, now);
  assert.deepEqual(calls, [14, 9]);
});

test("STW #131-auto waits on full ground without sending or losing the setting", t => {
  const { a, d, page, arm, calls } = fixture(t);
  a.host.dropItem = (...args) => calls.push(args);
  d.inventory.items = [{ slot:9, pile:1, name:"肉", image:24001, guard:"guard", flags:256, instance:"one" }];
  let free = 0;
  a.freeDropTiles = () => free;
  page.get("131-1368-slots").value = "1";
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

test("STW #131-auto says why it is idle during a task, a route or a parcel grant", t => {
  const { a, d, page, arm, calls } = fixture(t);
  a.host.dropItem = (...args) => calls.push(args);
  d.inventory.items = [{ slot:9, pile:1, name:"肉", image:24001, guard:"guard", flags:256, instance:"one" }];
  page.get("131-1368-slots").value = "1";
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
  page.get("131-1368-slots").value = "1,2";
  page.get("131-1368-words").value = "肉|石头";
  arm("131-1368");
  arm("131-1065");
  arm("131-auto");
  assert.doesNotMatch(JSON.stringify(a.policy.care), /guard|instance|enabled/);
  a.policy = JSON.parse(JSON.stringify(a.policy));
  stwCareReset(a);
  renderStwCare(page, a);
  assert.equal(page.get("131-1368-slots").value, "1,2");
  assert.equal(page.get("131-1368-words").value, "肉|石头");
  for (const code of ["131-1366", "131-1368", "131-1065", "131-auto"]) assert.equal(page.get(code).checked, false);
  stwCareTick(a, 0);
  assert.deepEqual(calls, []);
  a.policy.care.discard = { include:{ slots:[1], words:null } };
  stwCareReset(a);
  renderStwCare(page, a);
  assert.equal(page.get("131-1368-slots").value, "");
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
