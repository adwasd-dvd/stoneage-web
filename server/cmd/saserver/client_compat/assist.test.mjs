import assert from "node:assert/strict";
import { join } from "node:path";
import { test } from "node:test";
import { pathToFileURL } from "node:url";

const modules = process.env.STONEAGE_ASSIST_MODULES;
const { FieldAssist, catalogListed, fillPrompt, itemActionKind, nextPetStatus, parseRoute, petCycle, petStatus, petTransition, quickBattleAction, scriptContractView, scriptGapView } = await import(pathToFileURL(join(modules, "assist.js")));
const { smartChoose } = await import(pathToFileURL(join(modules, "aismart.js")));

test("quick battle uses the resolved target and HP, including a guard and a heal", () => {
  const actor = { slot: 0, name: "队长", hp: 45 };
  const enemy = { slot: 10, name: "野怪", hp: 65 };
  const covering = { slot: 11, name: "护卫", hp: 30, rideName: "骑宠", rideHp: 20 };
  const initial = new Map([[0, actor], [10, enemy], [11, covering]]);
  const hit = new Map(initial);
  hit.set(11, { ...covering, hp: 0, rideHp: 10 });
  const attack = quickBattleAction({ kind: "attack", actor: 0, target: 10, combo: true }, initial, hit, 11);
  assert.equal(attack.target, 11);
  assert.match(attack.text, /队长 · 合击 → 护卫 · 护卫 −30 HP · 倒下 · 骑宠 −10 HP/);
  const healed = new Map(hit);
  healed.set(11, { ...hit.get(11), hp: 18 });
  assert.match(quickBattleAction({ kind: "heal", actor: 0, target: 11 }, hit, healed).text, /护卫 \+18 HP/);
  assert.equal(quickBattleAction({ kind: "guard", actor: 0, target: 0 }, healed, healed).text, "队长 · 防御");
  const fly = quickBattleAction({ kind: "attack", actor: 0, target: 10, fly: 2 }, initial, hit, 11);
  assert.equal(fly.target, 11);
  assert.match(fly.text, /护卫 被击飞/);
  const reflected = quickBattleAction({ kind: "attack", actor: 0, target: 10, result: "reflect", fly: 2 }, initial, hit);
  assert.equal(reflected.target, 0);
  assert.match(reflected.text, /队长 被击飞/);
});

test("quick battle shows poison HP and MP against the afflicted fighter", () => {
  const before = new Map([[0, { slot: 0, name: "玩家", hp: 80 }]]);
  const after = new Map([[0, { slot: 0, name: "玩家", hp: 72 }]]);
  const tick = quickBattleAction({ actor: 0, target: -1, kind: "poison", skill: "毒煞", mpDamage: 4 }, before, after);
  assert.equal(tick.target, 0);
  assert.match(tick.text, /玩家 · 毒煞 · 玩家 −8 HP · 玩家 −4 气力/);
});

function harness() {
  const field = {
    floor: 1, self: { x: 4, y: 5, moving: () => false }, target: null,
    plainWalkable: () => true, canEnter: () => true,
  };
  const state = { field, battle: null, blocked: false, status: { hp: 100, maxHp: 100 }, slots: true };
  return {
    field, state,
    assist: new FieldAssist(null, { state: () => state, takeMovement() {}, directions: [[1, 0]] }),
  };
}

test("training pause, resume, manual movement, and low HP stop", () => {
  const { assist, field, state } = harness();
  assist.start(0);
  assert.deepEqual(field.target, [5, 5]);
  assist.pause();
  assert.equal(field.target, null);
  assist.resume(100);
  assert.deepEqual(field.target, [5, 5]);
  field.target = [2, 5];
  assist.tick(150);
  assert.equal(assist.run, null);
  assert.deepEqual(field.target, [2, 5]);
  field.target = null;
  assist.start(200);
  state.status.hp = 15;
  assist.tick(300);
  assert.equal(assist.status, "体力低于停止阈值");
  assert.equal(field.target, null);
});

test("a paused native task requests its feather before continuing", (t) => {
  const { assist } = harness();
  const commands = [];
  const prompts = [];
  assist.host.controlTask = (command) => commands.push(command);
  const confirmBefore = globalThis.confirm;
  t.after(() => {
    if (confirmBefore === undefined) delete globalThis.confirm;
    else globalThis.confirm = confirmBefore;
  });
  let approve = false;
  globalThis.confirm = (prompt) => { prompts.push(prompt); return approve; };

  assist.reportTask({ state: "paused", detail: "等待", ticket: "飞往福尔德的羽毛" });
  assist.toggleTaskPause();
  assert.deepEqual(commands.pop(), { action: "resume" });
  assert.match(prompts.pop(), /福尔德/);

  approve = true;
  assist.toggleTaskPause();
  assert.deepEqual(commands.pop(), { action: "resume", confirmTicket: true });
  assert.match(prompts.pop(), /福尔德/);

  assist.reportTask({ state: "paused", detail: "已暂停" });
  assist.toggleTaskPause();
  assert.deepEqual(commands.pop(), { action: "resume" });
  assert.equal(prompts.length, 0);
});

test("a recoverable pause shows the condition that resumes it by itself", () => {
  const { assist } = harness();
  assist.reportTask({ state: "paused", detail: "人物体力不足，回复后继续", pauseKind: "player_hp", resume: "满足条件后自动继续：人物体力 ≥ 70%" });
  assert.equal(assist.serverTask.detail, "人物体力不足，回复后继续 · 满足条件后自动继续：人物体力 ≥ 70%");
  assist.reportTask({ state: "paused", detail: "已暂停", pauseKind: "user" });
  assert.equal(assist.serverTask.detail, "已暂停");
});

test("a saved encounter point uses the route walker before starting the encounter loop", () => {
  const { assist, field } = harness();
  assist.profile.destination = { floor: 2, x: 7, y: 5 };
  assert.throws(() => assist.start(0), /遇敌地点不在当前/);
  field.floor = 2;
  assist.start(10);
  assert.deepEqual(field.target, [7, 5]);
  assert.match(assist.status, /前往遇敌地点/);
  field.self.x = 7;
  field.target = null;
  assist.tick(20);
  assist.tick(30);
  assert.deepEqual(field.target, [8, 5]);
  assert.equal(assist.status, "正在遇敌");
});

// #670: map-page points keep their map.
const { clearRoutePoints, floorLabel, routeFloorProblem } = await import(pathToFileURL(join(modules, "assist.js")));

test("map-page points keep their map and a route on another map does not end on line 1 (#670)", () => {
  const steps = parseRoute("walkpos 109 51 # 地图 2000 玛丽娜丝渔村\nencounter 1\nend");
  assert.deepEqual([steps[0].floor, steps[0].floorName, steps[0].text], [2000, "玛丽娜丝渔村", "walkpos 109 51"]);
  assert.equal(parseRoute("encounter 1 # 地图 3").at(0).floor, undefined);
  const { assist, field } = harness();
  field.floorName = "凯菈村";
  field.meta = new Map([[2000, { name: "玛丽娜丝渔村" }]]);
  assert.equal(floorLabel(field, 2000), "玛丽娜丝渔村");
  assert.equal(floorLabel(field, 1), "凯菈村");
  assert.equal(floorLabel(field, 7, "旧名"), "旧名");
  assert.equal(floorLabel(field, 8), "地图 8");
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 109 51 # 地图 2000 玛丽娜丝渔村\nencounter 1\nend";
  assert.throws(() => assist.start(0), /选点在 玛丽娜丝渔村（当前在 凯菈村）/);
  assert.equal(assist.run, null);
  assert.notEqual(assist.status, "第 1 行无法到达 109, 51");
  // A point after a map change is checked on that map, not at the start.
  assert.equal(routeFloorProblem(parseRoute("chmap 3 3\nwaitmap 2000\nwalkpos 109 51 # 地图 2000\nend"), field), null);
  field.floor = 2000;
  assist.start(0);
  assert.deepEqual(field.target, [109, 51]);
});

test("a paused route resumed on another map pauses again with the map names (#670)", () => {
  const { assist, field } = harness();
  field.floorName = "玛丽娜丝渔村";
  field.floor = 2000;
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 6 5 # 地图 2000 玛丽娜丝渔村\nwalkpos 7 5 # 地图 2000 玛丽娜丝渔村\nend";
  assist.start(0);
  assist.pause();
  field.floor = 1000;
  field.floorName = "凯菈村";
  assist.floorEntered();
  assist.resume(10);
  assert.ok(assist.run, "the route is kept, not ended");
  assert.equal(assist.run.paused, true);
  assert.match(assist.status, /第 1 行 · 选点在 玛丽娜丝渔村（当前在 凯菈村） · 已暂停/);
  assert.equal(field.target, null);
});

test("old points without a map are unknown: checked here, never ended at once on line 1 (#670)", () => {
  const { assist, field } = harness();
  field.floorName = "凯菈村";
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 109 51\nencounter 1\nend";
  field.plainWalkable = (x) => x !== 109;
  assert.throws(() => assist.start(0), /选点 \(109, 51\) 没有记录地图，在当前地图 凯菈村 走不到.*重置路线/);
  // Walkable but out of reach: the route pauses with the same hint.
  field.plainWalkable = () => true;
  field.canEnter = (x) => x !== 109;
  assist.start(0);
  assert.ok(assist.run?.paused);
  assert.match(assist.status, /第 1 行 · 选点 \(109, 51\) 没有记录地图/);
  // A catalog script keeps its own result.
  assist.finish("待命");
  assist.start(0, "route", "walkpos 109 51\nend");
  assert.equal(assist.status, "第 1 行无法到达 109, 51");
});

// panel gives the route-point controls plain objects so the panel state can
// be read without a page.
function panel(assist) {
  Object.assign(assist, { routePoints: {}, routePointsText: {}, clearRouteButton: {}, resetRouteButton: {} });
  return () => {
    assist.renderRoutePoints(false);
    return { hidden: assist.routePoints.hidden, text: assist.routePointsText.textContent,
      clear: !assist.clearRouteButton.hidden, reset: !assist.resetRouteButton.hidden };
  };
}

test("clear removes only the map-page points (#670)", (t) => {
  // A map-page point is known by the id the map page issued, never by its
  // text: hand-written lines with the same words, other walks and comments
  // all stay, in their order.
  const point = "walkpos 1 2 # 地图 3 凯菈村 选点:a1";
  const mixed = `walkpos 1 2 # 地图 3 凯菈村\nencounter 1\n${point}\nwalkpos 1 2 # 地图 3 凯菈村\nwalkpos 7 8\n走到 4 5\nmovement.walk_to 6 6\nwalkpos 3 3 # 手写\nwaitbattle\nend`;
  assert.equal(clearRoutePoints(mixed, ["a1"]),
    "walkpos 1 2 # 地图 3 凯菈村\nencounter 1\nwalkpos 1 2 # 地图 3 凯菈村\nwalkpos 7 8\n走到 4 5\nmovement.walk_to 6 6\nwalkpos 3 3 # 手写\nwaitbattle\nend");
  assert.equal(clearRoutePoints(mixed), mixed, "an id the map page did not issue is not a map-page point");
  assert.equal(parseRoute(point)[0].floorName, "凯菈村");
  const old = "walkpos 109 51\nencounter 1\nwaitbattle\nend";
  assert.equal(clearRoutePoints(old, []), old, "old points without a map are not taken for map-page points");
  // Only comments left: the text stays, not the default encounter script.
  assert.equal(clearRoutePoints(`# 我的笔记\n${point}`, ["a1"]), "# 我的笔记");
  assert.equal(clearRoutePoints(point, ["a1"]), "# walkpos X Y\n# waitmap 楼层号\nencounter 1\nwaitbattle\nend");
  const { assist, field } = harness();
  const view = panel(assist);
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 9 9 # 地图 2000 选点:b2\nencounter 1\nend";
  assist.profile.points = ["b2"];
  assert.deepEqual(view(), { hidden: false, text: "已选 1 个点 · 地图 2000", clear: true, reset: false });
  assert.throws(() => assist.start(0), /点「清除选点」后/);
  assist.clearRoute();
  assert.equal(assist.profile.route, "encounter 1\nend");
  assert.deepEqual(assist.profile.points, []);
  assist.start(0);
  assert.ok(assist.run);
  // While a route is paused on the wrong map, clearing ends it.
  assist.finish("待命");
  assist.profile.route = "walkpos 6 5 # 地图 1 选点:c3\nend";
  assist.profile.points = ["c3"];
  assist.start(0);
  assist.pause();
  field.floor = 2000;
  assist.floorEntered();
  assist.resume(10);
  assert.ok(assist.run.paused);
  assist.clearRoute();
  assert.equal(assist.run, null);
  assert.equal(assist.status, "已清除选点");
  // Old points go only with the whole route, after the player confirms.
  const confirmBefore = globalThis.confirm;
  t.after(() => {
    if (confirmBefore === undefined) delete globalThis.confirm;
    else globalThis.confirm = confirmBefore;
  });
  const answers = [false, true];
  globalThis.confirm = () => answers.shift();
  assist.profile.route = old;
  assert.deepEqual(view(), { hidden: false, text: "另有 1 行移动指令不是地图页选点", clear: false, reset: true });
  assist.clearRoute(true);
  assert.equal(assist.profile.route, old);
  assist.clearRoute(true);
  assert.equal(assist.profile.route, "# walkpos X Y\n# waitmap 楼层号\nencounter 1\nwaitbattle\nend");
});

test("each map mismatch names a recovery the panel shows and that works (#670)", (t) => {
  const confirmBefore = globalThis.confirm;
  t.after(() => {
    if (confirmBefore === undefined) delete globalThis.confirm;
    else globalThis.confirm = confirmBefore;
  });
  globalThis.confirm = () => true;
  for (const line of ["chmap 5 5 # 地图 2000", "waitpos 5 5 # 地图 2000", "走到 5 5 # 地图 2000", "movement.walk_to 5 5 # 地图 2000", "walkpos 5 5 # 地图 2000"]) {
    const { assist } = harness();
    const view = panel(assist);
    assist.profile.mode = "route";
    assist.profile.route = `${line}\nwaitmap 2000\nend`;
    assert.throws(() => assist.start(0), /点「重置路线」后/, line);
    assert.equal(view().reset, true, line);
    assert.equal(view().clear, false, line);
    assist.clearRoute(true);
    assert.doesNotThrow(() => assist.start(0), line);
  }
  // A map-page point beside a hand-written line: each gets its own action.
  const { assist } = harness();
  const view = panel(assist);
  const point = "walkpos 9 9 # 地图 2000 选点:d4";
  assist.profile.mode = "route";
  assist.profile.route = `${point}\nwaitpos 4 5 # 地图 1\nend`;
  assist.profile.points = ["d4"];
  assert.throws(() => assist.start(0), /点「清除选点」后/);
  assert.deepEqual([view().clear, view().reset], [true, true]);
  assist.clearRoute();
  assert.equal(assist.profile.route, "waitpos 4 5 # 地图 1\nend", "the hand-written line stays");
  assert.doesNotThrow(() => assist.start(0));
});

// editor gives the profile fields plain objects so readProfile and the map
// page's 添加到脚本 run without a page; edit saves the route text like the
// panel does.
function editor(assist) {
  const value = (v) => ({ value: String(v) });
  Object.assign(assist, {
    mode: value("train"), hp: value(30), name: value(""), level: value(1), captureHp: value(45),
    routeText: value(assist.profile.route), captureFields: {}, catalogSelect: { focus() {} },
  });
  assist.selectPage = () => {};
  return (route) => {
    assist.routeText.value = route;
    assist.readProfile();
  };
}

test("a deleted map-page point is forgotten, so a hand-written copy stays (#670)", () => {
  const { assist, field } = harness();
  field.floorName = "玛丽娜丝渔村";
  const edit = editor(assist);
  edit("encounter 1\nend");
  assist.selected = { floor: 1, name: "玛丽娜丝渔村", x: 9, y: 9 };
  assist.appendSelectedPoint();
  const [id] = assist.profile.points;
  const added = assist.profile.route.split("\n")[0];
  assert.equal(added, `walkpos 9 9 # 地图 1 玛丽娜丝渔村 选点:${id}`);
  // The player deletes the line and saves; the record goes with it.
  edit("encounter 1\nend");
  assert.deepEqual(assist.profile.points, []);
  // Then writes the same line by hand, even with the old id, and saves.
  edit(`${added}\nwalkpos 9 9 # 地图 1 玛丽娜丝渔村\nencounter 1\nend`);
  assist.clearRoute();
  assert.equal(assist.profile.route, `${added}\nwalkpos 9 9 # 地图 1 玛丽娜丝渔村\nencounter 1\nend`);
  // A new map-page point after a hand-written copy: only it goes, the order stays.
  edit("walkpos 9 9 # 地图 1 玛丽娜丝渔村\nencounter 1\nend");
  assist.selected = { floor: 1, name: "玛丽娜丝渔村", x: 9, y: 9 };
  assist.appendSelectedPoint();
  assert.equal(assist.profile.points.length, 1);
  assist.clearRoute();
  assert.equal(assist.profile.route, "walkpos 9 9 # 地图 1 玛丽娜丝渔村\nencounter 1\nend");
});

test("lines after end do not block the start (#670)", () => {
  const { assist, field } = harness();
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 6 5 # 地图 1\nend\nwalkpos 9 9 # 地图 2000";
  assist.start(0);
  assert.deepEqual(field.target, [6, 5]);
  assert.equal(routeFloorProblem(parseRoute("end\nwalkpos 9 9 # 地图 2000"), field), null);
});

test("a pause after a sent map change confirms the new map on resume (#670)", () => {
  for (const route of ["chmap 5 5 # 地图 1\nwaitmap 2\nencounter 1\nend", "chmap 5 5\nwaitmap 2\nencounter 1\nend"]) {
    const { assist, field } = harness();
    let moves = 0;
    assist.move = (f, point) => { moves++; f.target = point; assist.target = { field: f, point }; };
    field.plainWalkable = (x) => x !== 5;
    assist.profile.mode = "route";
    assist.profile.route = route;
    assist.start(0);
    assert.equal(moves, 1, route);
    // Paused before the route tick sees the new map.
    assist.pause();
    field.floor = 2;
    assist.floorEntered();
    assist.resume(10);
    assert.equal(assist.run.paused, false, route);
    assert.ok(assist.run.cursor >= 1, route);
    assist.tick(20);
    assert.equal(assist.run.cursor, 2, route);
    assert.equal(moves, 1, `${route}: no second move`);
  }
});

test("route confirms floor then counts a real battle result", () => {
  assert.throws(() => parseRoute("encounter 0"), /第 1 行/);
  assert.throws(() => parseRoute("eval 1"), /未知指令/);
  assert.deepEqual(parseRoute("movement.walk_to 5 5\ncombat.wait_end").map(({ op }) => op), ["walk", "battle"]);
  const { assist, field, state } = harness();
  field.plainWalkable = (x) => x !== 5;
  assist.profile.mode = "route";
  assist.profile.route = "chmap 5 5\n等待地图 2\nencounter 1\nwaitbattle\nend";
  assist.start(0);
  assert.deepEqual(field.target, [5, 5]);
  field.target = null;
  field.floor = 2;
  assist.tick(10);
  assist.tick(20);
  field.plainWalkable = () => true;
  assist.tick(30);
  state.battle = {};
  assist.battleStarted();
  assist.tick(40);
  assert.equal(assist.run.cursor, 2);
  state.battle = null;
  assist.battleEnded("win");
  assist.tick(50);
  assist.tick(60);
  assist.tick(70);
  assert.equal(assist.status, "路线已完成");
  assert.equal(assist.run, null);
});

test("capture stops after the player's confirmed result and refuses full slots", () => {
  const { assist, state } = harness();
  assist.profile.mode = "capture";
  assist.profile.name = "目标宠";
  state.slots = false;
  assert.throws(() => assist.start(0), /宠物栏已满/);
  state.slots = true;
  assist.start(0);
  assist.battleStarted();
  assist.battleTurn([{ kind: "capture", actor: 1, ok: true }], 0);
  assert.equal(assist.run.caught, false);
  assist.battleTurn([{ kind: "capture", ok: true }], 0);
  assist.battleEnded("escape");
  assert.equal(assist.status, "已捕获 目标宠");
});

test("route can confirm a native teleport within the same numbered map", () => {
  const { assist, field } = harness();
  field.plainWalkable = () => false;
  assist.profile.mode = "route";
  assist.profile.route = "chmap 5 5\nwaitmap 1\nend";
  assist.start(0);
  assert.deepEqual(field.target, [5, 5]);
  field.target = null;
  assist.floorEntered();
  assist.tick(10);
  assist.tick(20);
  assist.tick(30);
  assert.equal(assist.status, "路线已完成");
});

const fighter = (slot, name, hp = 100, props = {}) => ({
  slot, name, hp, maxHp: 100, mp: 50, level: 1, status: 0, ...props,
});
const settings = {
  healAt: 30, escape: false, magic: true, capture: false,
  first: { kind: "auto" }, then: { kind: "auto" },
  petFirst: { kind: "auto" }, petThen: { kind: "auto" },
};
const attack = { id: 1, slot: 0, field: 0, func: "PETSKILL_NormalAttack", target: 1 };
const mercy = { id: 3, slot: 2, field: 0, func: "PETSKILL_ShowMercy", target: 1 };
const water = { id: 712, slot: 4, field: 1, func: "PETSKILL_SetMagicPet", target: 2, option: "3|600|HP", name: "T水灵滋润" };

function round(assist, skill, overrides = {}, settingsOverrides = {}) {
  return smartChoose({ ...settings, ...settingsOverrides }, {
    me: 0, first: true, inv: [], myAtk: 50, noEscape: false, capturePlace: true,
    captureSpace: true, assist,
    fighters: new Map([fighter(0, "人物"), fighter(5, "战宠"), fighter(15, "目标宠", 70), fighter(16, "路过怪", 90)]
      .map((f) => [f.slot, f])),
    pet: { name: "战宠", atk: 50, skills: [attack, skill] },
    mem: { get: (_k, v) => v, threat: (_k, v) => v },
    ...overrides,
  });
}

test("automatic escape applies only to ordinary wild battles or a scripted approach", () => {
  const { assist } = harness();
  const wild = { wild: true };
  assist.policy.autoFlee = true;
  assert.equal(round(assist.battleOptions(wild), attack).kind, "escape");
  for (const flag of ["event", "watch", "pvp"]) {
    assert.notEqual(round(assist.battleOptions({ ...wild, [flag]: true }), attack).kind, "escape");
  }
  assist.serverTask = { state: "running" };
  assert.equal(round(assist.battleOptions({ ...wild, assistEscape: true }), attack).kind, "escape");
  const training = assist.battleOptions({ ...wild, assistTraining: true });
  assert.equal(training.train, true);
  assert.notEqual(round(training, attack).kind, "escape");
  assert.notEqual(round({ flee: true }, attack, { noEscape: true }).kind, "escape");
});

test("people and pets follow the same enemy order by default, even when one hit could kill", () => {
  const result = round(null, attack, { myAtk: 500 });
  assert.equal(result.kind, "attack");
  assert.equal(result.target, 15);
  assert.deepEqual(result.pet, [0, 15]);
});

test("different party members choose the same focus with different damage estimates", () => {
  const combatants = [
    fighter(0, "队长"), fighter(1, "队员"), fighter(5, "队长宠物"), fighter(6, "队员宠物"),
    fighter(10, "残血后排", 1), fighter(15, "前排一", 95), fighter(16, "前排二", 85),
  ];
  const group = new Map(combatants.map((f) => [f.slot, f]));
  for (const [me, myAtk] of [[0, 5], [1, 1000]]) {
    const result = round(null, attack, { me, myAtk, fighters: group });
    assert.equal(result.target, 16);
    assert.deepEqual(result.pet, [0, 16]);
  }
});

test("collective targeting respects explicit guard choices and ignores expired targets", () => {
  const guard = { kind: "guard", target: "auto" };
  const petGuard = { id: 2, slot: 3, field: 0, func: "PETSKILL_NormalGuard", target: 0 };
  const result = round(null, petGuard, {}, { first: guard, petFirst: guard });
  assert.equal(result.kind, "guard");
  assert.deepEqual(result.pet, [3, 5]);
  const fighters = new Map([fighter(0, "人物"), fighter(5, "宠物"), fighter(15, "前排", 0), fighter(10, "后排")]
    .map((f) => [f.slot, f]));
  const fallback = round(null, attack, { fighters });
  assert.equal(fallback.kind, "attack");
  assert.equal(fallback.target, 10);
});

test("targeted capture softens safely and avoids impossible or unrelated catches", () => {
  const capture = { name: "目标宠", level: 1, hp: 45, attempts: 0 };
  let result = round({ capture }, mercy);
  assert.equal(result.kind, "guard");
  assert.deepEqual(result.pet, [2, 15]);
  result = round({ capture: { ...capture, hp: 100 } }, mercy);
  assert.equal(result.kind, "capture");
  assert.equal(result.target, 15);
  assert.equal(round({ capture: { ...capture, attempts: 8 } }, mercy).kind, "escape");
  assert.equal(round({ capture: { ...capture, name: "别的宠物" } }, mercy).kind, "escape");
  assert.equal(round({ caught: true }, mercy).kind, "escape");
  const fighters = new Map([fighter(0, "人物"), fighter(5, "战宠"), fighter(15, "目标宠", 70, { captureDenied: true })]
    .map((f) => [f.slot, f]));
  assert.equal(round({ capture }, mercy, { fighters }).kind, "escape");
});

test("the catalog capture protects its target and leaves after the native catch", () => {
  const { assist } = harness();
  const wild = { wild: true, assistCapture: "目标宠", fighters: [
    fighter(15, "目标宠", 70), fighter(16, "路过怪", 90),
  ] };
  assist.serverTask = { id: "capture:191", state: "running" };
  assist.battleStarted(wild, false);
  const pet = { name: "战宠", loyalty: 100, atk: 50, skills: [attack, mercy] };
  const mixed = round(assist.battleOptions(wild), mercy, { pet });
  assert.equal(mixed.target, 16);
  assert.deepEqual(mixed.pet, [0, 16]);
  const onlyBaby = new Map([fighter(0, "人物"), fighter(5, "战宠"), fighter(15, "目标宠", 70)]
    .map(f => [f.slot, f]));
  const preparing = round(assist.battleOptions(wild), mercy, { pet, fighters: onlyBaby });
  assert.equal(preparing.kind, "guard");
  assert.deepEqual(preparing.pet, [2, 15]);
  assist.battleTurn([{ kind: "capture", target: 16, ok: true }], 0);
  assert.equal(assist.battleOptions(wild).capture.attempts, 0);
  assist.battleTurn([{ kind: "capture", target: 15, ok: false }], 0);
  assert.equal(assist.battleOptions(wild).capture.attempts, 1);
  assist.battleTurn([{ kind: "capture", target: 15, ok: true }], 0);
  assert.equal(round(assist.battleOptions(wild), mercy).kind, "escape");
  assist.battleEnded("escape");
  assist.battleStarted({ wild: true }, false);
  assert.equal(assist.battleOptions({ wild: true }).capture, null);
});

test("legacy capture respects pet slots and overrides a fixed damaging pet action", () => {
  const petFirst = { kind: "attack", target: "enemy" };
  assert.notEqual(round(null, mercy, { captureSpace: false }, { capture: true }).kind, "capture");
  const result = round(null, mercy, {}, { capture: true, petFirst });
  assert.equal(result.kind, "capture");
  assert.deepEqual(result.pet, [2, 15]);
});

test("water healing preempts fixed pet attacks, capture and combo without wasting player medicine", () => {
  const fighters = new Map([fighter(0, "人物", 25), fighter(5, "战宠"), fighter(15, "目标宠", 90)]
    .map((f) => [f.slot, f]));
  const pet = { name: "战宠", loyalty: 100, atk: 50, skills: [attack, mercy, water] };
  const medicine = { slot: 9, field: 0, target: 1, battleRecovery: "hp", battleRecoveryAmount: 100, name: "回复药" };
  const context = { fighters, pet, inv: [medicine] };
  const fixedPet = { petFirst: { kind: "attack", target: "enemy" } };
  const capture = { name: "目标宠", level: 1, hp: 100, attempts: 0 };
  const capturing = round({ capture }, mercy, context, fixedPet);
  assert.equal(capturing.kind, "capture");
  assert.deepEqual(capturing.pet, [4, 5]);
  assert.equal(capturing.petLabel, water.name);
  const first = round(null, mercy, context, fixedPet);
  assert.equal(first.kind, "guard");
  assert.equal(first.heldForPetHeal, true);
  assert.deepEqual(first.pet, [4, 5]);
  const later = round(null, mercy, { ...context, heldForPetHeal: true }, fixedPet);
  assert.equal(later.kind, "attack");
  assert.deepEqual(later.pet, [4, 5]);
  fighters.get(5).status = 10;
  const silenced = round(null, mercy, context);
  assert.equal(silenced.kind, "item");
  assert.equal(silenced.item, medicine.slot);
  assert.notEqual(silenced.pet[0], 4);
});

test("healing uses affordable spirits and actual battle item effects with legal targets", () => {
  const fighters = new Map([fighter(0, "人物", 25, { mp: 8 }), fighter(5, "战宠", 25), fighter(15, "敌人")]
    .map((f) => [f.slot, f]));
  const spirit = { slot: 2, magic: "滋润的精灵", magicFunc: "MAGIC_OtherRecovery",
    magicTarget: 2, magicField: 0, magicOption: "100", magicMp: 10 };
  const mapItem = { slot: 9, field: 2, target: 1, battleRecovery: "hp", battleRecoveryAmount: 75, name: "地图用药" };
  const valid = { slot: 10, field: 0, target: 2, battleRecovery: "hp", battleRecoveryAmount: 90, name: "无回复字样" };
  const mana = { slot: 11, field: 0, target: 0, battleRecovery: "mp", battleRecoveryAmount: 1, name: "补气道具" };
  const falseMedicine = { slot: 12, field: 0, target: 1, memo: "回复耐久力 300", name: "误导说明" };
  let result = round(null, attack, { fighters, inv: [spirit, mapItem, valid, falseMedicine] });
  assert.deepEqual([result.kind, result.item, result.target], ["item", 10, 20]);
  fighters.get(0).mp = 10;
  result = round(null, attack, { fighters, inv: [spirit] });
  assert.deepEqual([result.kind, result.item, result.target], ["magic", 2, 20]);
  fighters.get(0).mp = 8;
  result = round(null, attack, { fighters, inv: [spirit, mana] });
  assert.deepEqual([result.kind, result.item, result.target], ["item", 11, 0]);
});

test("water breathing item use requires the recovery switch and its own option", () => {
  const { assist } = harness();
  const configs = [];
  assist.host.configure = config => configs.push(config);
  assist.key = "water-assist-fixture";
  assist.policy.waterBreath = true;
  assist.syncPolicy();
  assert.equal(configs.at(-1).waterBreath, false);
  assist.policy.recovery = true;
  assist.syncPolicy();
  assert.equal(configs.at(-1).waterBreath, true);
  assist.policy.waterBreath = false;
  assist.syncPolicy();
  assert.equal(configs.at(-1).waterBreath, false);
});

test("pet auto swap settings go out with the assist config and survive a reload", () => {
  const { assist } = harness();
  const configs = [];
  assist.host.configure = config => configs.push(config);
  assist.key = "pet-swap-fixture";
  assist.syncPolicy();
  assert.deepEqual([configs.at(-1).petSwap, configs.at(-1).petSwapHP, configs.at(-1).petSwapLoyalty, configs.at(-1).petSwapDown, configs.at(-1).petSwapRide],
    [false, 30, 60, true, false]);
  Object.assign(assist.policy, { petSwap: true, petSwapHP: 40, petSwapLoyalty: 0, petSwapRide: true });
  assist.syncPolicy();
  assert.deepEqual([configs.at(-1).petSwap, configs.at(-1).petSwapHP, configs.at(-1).petSwapLoyalty, configs.at(-1).petSwapRide], [true, 40, 0, true]);
  assert.equal(configs.at(-1).regularEncounters, !assist.policy.reduce);
});

test("field recovery hold preserves the selected encounter mode", () => {
  const { assist } = harness();
  const configs = [];
  assist.host.configure = config => configs.push(config);
  assist.key = "encounter-recovery-fixture";
  assist.run = { mode: "train", steps: [], cursor: 0, paused: false };
  assist.policy.pauseEncounterHP = 40;
  assist.policy.resumeEncounterHP = 80;
  assist.syncPolicy();
  assist.reportEncounterRecovery({ paused: true, reason: "no_recovery" });
  assert.equal(assist.run.paused, false);
  assert.equal(assist.encounterRecovery, "no_recovery");
  assert.deepEqual([configs[0].hunt, configs[0].pauseEncounterHP, configs[0].resumeEncounterHP], ["stationary", 40, 80]);
  assist.reportEncounterRecovery({});
  assert.equal(assist.encounterRecovery, null);
  assert.equal(assist.run.mode, "train");
});

test("the script contract view lists needs, highlights what is missing and shows the stitched chain", () => {
  assert.equal(scriptContractView({ id: "quest:x", title: "原生任务" }), null);
  const view = scriptContractView({
    id: "stitch-danna-qinuyi-pet55", contract: "契约待确认",
    needs: ["起点：达那", "人物等级 ≥ 30"], consumes: ["约 4 分钟"], produces: ["到达：奇努伊"],
    missing: ["人物等级 20，需要 30"],
    chain: [
      { id: "a", title: "达那到福村", route: "达那 → 福村", state: "ready", detail: "条件已满足" },
      { id: "b", title: "55级（福村--奇努伊）", route: "福村 → 奇努伊", state: "supplied", detail: "由前面的片段提供：起点由上一段到达" },
      { id: "c", title: "高级区", route: "奇努伊 → 洞窟", state: "missing", detail: "还缺：人物等级 20，需要 30" },
    ],
  });
  assert.equal(view.status, "pending");
  assert.match(view.statusText, /待确认/);
  assert.deepEqual(view.sections.map((s) => s.label), ["需要", "消耗", "产出"]);
  assert.deepEqual(view.missing, ["人物等级 20，需要 30"]);
  assert.deepEqual(view.chain.map((s) => [s.index, s.label]), [[1, "已满足"], [2, "由前段提供"], [3, "还缺条件"]]);
  assert.equal(view.ready, 2);
  const confirmed = scriptContractView({ contract: "契约已确认", needs: [], produces: ["到达：火城"] });
  assert.equal(confirmed.status, "confirmed");
  assert.deepEqual(confirmed.sections.map((s) => s.label), ["产出"]);
  assert.deepEqual(confirmed.chain, []);
});

test("quick battle log catches up once the fight has ended", () => {
  const { assist } = harness();
  const entry = () => ({ roster: new Map(), turn: 1, action: { text: "行动" } });
  assist.combat = { roster: new Map(), latest: new Map(), mySlot: 0, turn: 0, pending: [entry(), entry()], next: 0 };
  assist.tickBattleLog(1000);
  assert.equal(assist.combat.next - 1000, 180, "a running fight replays at battle pace");
  assist.combat.settlement = "胜利";
  assist.tickBattleLog(1180);
  assert.equal(assist.combat.next - 1180, 45, "an ended fight drains its backlog quickly");
  assert.equal(assist.combat.pending.length, 0);
});

test("a quick battle is still on screen while its combat log replays", () => {
  const { assist } = harness();
  assert.equal(assist.quickReplaying(), false, "no quick battle");
  const entry = () => ({ roster: new Map(), turn: 1, action: { text: "行动" } });
  assist.combat = { roster: new Map(), latest: new Map(), mySlot: 0, turn: 0, pending: [entry()], next: 0 };
  assert.equal(assist.quickReplaying(), true, "an action is still waiting to be shown");
  assist.policy.combatLog = false;
  assert.equal(assist.quickReplaying(), false, "nothing to wait for with the combat log off");
  assist.policy.combatLog = true;
  assist.tickBattleLog(1000);
  assert.equal(assist.quickReplaying(), false, "the last action is on screen");
});

function withConfirm(t, answer) {
  const prompts = [];
  const before = globalThis.confirm;
  t.after(() => {
    if (before === undefined) delete globalThis.confirm;
    else globalThis.confirm = before;
  });
  globalThis.confirm = (prompt) => { prompts.push(prompt); return answer(prompt); };
  return prompts;
}

const gapEntry = {
  id: "s2-gap", title: "缺项测试", native: true, reason: "缺少条件：缺少「精灵羽毛」（有 0，需要 1）",
  gaps: [
    { kind: "item", name: "前往渔村的精灵羽毛", need: 1, remedy: "到渔村的「羽毛商人」购买，单价 100 石币，共 100 石币", buyable: true },
    { kind: "item", name: "通行证", need: 2, have: 1, remedy: "没有商店出售，只能从任务、捕捉或打怪掉落获得" },
    { kind: "level_low", name: "人物等级 10，需要 20", need: 20, have: 10, remedy: "人物等级不够，需要先练级", fatal: true },
  ],
  fillItems: [13062], fillGold: 100, fillOrder: ["前往渔村的精灵羽毛 ×1（渔村的「羽毛商人」，100 石币）"],
};

test("the gap view lists each missing thing with counts, source and the fill order", () => {
  const view = scriptGapView(gapEntry);
  assert.deepEqual(view.gaps.map((gap) => [gap.name, gap.count, gap.source]), [
    ["前往渔村的精灵羽毛", "需要 1，现有 0", "可自动补齐"],
    ["通行证", "需要 2，现有 1", "需自行获取"],
    ["人物等级 10，需要 20", "", ""],
  ]);
  assert.deepEqual(view.fill, { items: [13062], gold: 100, order: gapEntry.fillOrder });
  assert.equal(view.startAnyway, false);
  assert.equal(scriptGapView({ id: "x" }).fill, null);
  assert.match(fillPrompt(view.fill, "开始「缺项测试」"), /羽毛商人.*合计最多 100 石币[\s\S]*买齐后开始「缺项测试」/);
});

test("fill first sends the confirmed order and the start's own confirmations", (t) => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  let answer = false;
  const prompts = withConfirm(t, () => answer);
  assert.equal(assist.startNative(gapEntry, true), null, "a declined fill sends nothing");
  assert.equal(commands.length, 0);
  assert.match(prompts.pop(), /合计最多 100 石币/);
  answer = true;
  const command = assist.startNative(gapEntry, true);
  assert.deepEqual(commands.pop(), command);
  assert.equal(command.action, "fill");
  assert.deepEqual([command.id, command.fillItems, command.fillGold, command.startAnyway], ["s2-gap", [13062], 100, undefined]);
  assert.equal(assist.serverTask.detail, "请求先补齐再开始");
});

test("a blocked entry starts anyway only when its gaps allow it and the player agrees", (t) => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  let answer = true;
  const prompts = withConfirm(t, () => answer);
  assert.throws(() => assist.startNative({ ...gapEntry, fillItems: undefined }), /缺少条件/);
  const soft = { ...gapEntry, gaps: gapEntry.gaps.slice(0, 2), startAnyway: true };
  answer = false;
  assert.equal(assist.startNative(soft), null);
  assert.match(prompts.pop(), /还缺：前往渔村的精灵羽毛、通行证[\s\S]*仍然开始/);
  answer = true;
  assist.serverTask = null;
  const command = assist.startNative(soft);
  assert.equal(command.action, "start");
  assert.equal(command.startAnyway, true);
  assert.equal(command.fillItems, undefined);
});

test("a pause on a missing item offers to fill it and continue", (t) => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  let answer = false;
  const prompts = withConfirm(t, () => answer);
  assist.reportTask({ id: "quest:x", title: "洞窟", state: "paused", detail: "缺少羽毛。到渔村购买", pauseKind: "missing_item",
    gaps: gapEntry.gaps.slice(0, 1), fillItems: [13062], fillGold: 100, fillOrder: gapEntry.fillOrder });
  assert.equal(assist.fillPausedTask(), null);
  assert.match(prompts.pop(), /买齐后继续「洞窟」/);
  answer = true;
  assert.deepEqual(assist.fillPausedTask(), { action: "fill", fillItems: [13062], fillGold: 100 });
  assert.deepEqual(commands.pop(), { action: "fill", fillItems: [13062], fillGold: 100 });
  assist.reportTask({ id: "quest:x", title: "洞窟", state: "paused", detail: "已暂停", pauseKind: "user" });
  assert.equal(assist.fillPausedTask(), null, "a pause without a fill order offers none");
});

const AROUND = [[-1, 1], [-1, 0], [-1, -1], [0, -1], [1, -1], [1, 0], [1, 1], [0, 1]];

// dropHarness: a character at (10, 10) with eight walkable tiles around it,
// the inventory the server reports, and the ItemDrop requests sent.
function dropHarness(items, t) {
  const actors = new Map();
  const field = { floor: 1, self: { x: 10, y: 10, moving: () => false }, target: null, actors,
    plainWalkable: () => true, canEnter: () => true };
  const state = { field, battle: null, blocked: false, status: { hp: 100, maxHp: 100 }, slots: true };
  const inventory = { gold: 0, items };
  const sent = [];
  const prompts = [];
  let approve = true;
  const confirmBefore = globalThis.confirm;
  t.after(() => {
    if (confirmBefore === undefined) delete globalThis.confirm;
    else globalThis.confirm = confirmBefore;
  });
  globalThis.confirm = (prompt) => { prompts.push(prompt); return approve; };
  const assist = new FieldAssist(null, { state: () => state, takeMovement() {}, directions: AROUND,
    details: () => ({ inventory }), dropItem: (slot) => sent.push(slot) });
  let ground = 0;
  const putGround = (x, y) => actors.set(++ground, { kind: "item", x, y });
  // serve applies the requests like the server: one piece per request on a free tile.
  const serve = () => {
    for (const slot of sent.splice(0)) {
      const tile = AROUND.map(([dx, dy]) => [field.self.x + dx, field.self.y + dy])
        .find(([x, y]) => ![...actors.values()].some((a) => a.x === x && a.y === y));
      if (!tile) continue;
      const item = inventory.items.find((it) => it.slot === slot);
      if (!item) continue;
      if ((item.pile || 1) > 1) item.pile--; else inventory.items.splice(inventory.items.indexOf(item), 1);
      putGround(...tile);
    }
  };
  return { assist, field, state, sent, prompts, serve, putGround, deny: () => { approve = false; } };
}

test("dropping one item asks once from the panel and never from automation", (t) => {
  const { assist, sent, prompts } = dropHarness([{ slot: 12, id: 7, name: "肉", pile: 1 }], t);
  assert.equal(assist.dropItems([12], { now: 0 }), true);
  assert.deepEqual(sent, [12]);
  assert.deepEqual(prompts, ["要丢掉 肉（共 1 个）吗？"]);
  const auto = dropHarness([{ slot: 12, id: 7, name: "肉", pile: 1 }], t);
  assert.equal(auto.assist.dropItems([12], { confirm: false, now: 0 }), true);
  assert.deepEqual(auto.sent, [12]);
  assert.equal(auto.prompts.length, 0);
});

test("dropping several items asks once for the whole batch", (t) => {
  const items = [{ slot: 10, id: 1, name: "肉", pile: 1 }, { slot: 11, id: 2, name: "花", pile: 2 }, { slot: 12, id: 3, name: "石", pile: 1 }];
  const denied = dropHarness(items.map((it) => ({ ...it })), t);
  denied.deny();
  assert.equal(denied.assist.dropItems([10, 11, 12], { now: 0 }), false);
  assert.equal(denied.prompts.length, 1);
  assert.deepEqual(denied.sent, []);

  const { assist, sent, prompts } = dropHarness(items.map((it) => ({ ...it })), t);
  assert.equal(assist.dropItems([10, 11, 12], { now: 0 }), true);
  assert.equal(prompts.length, 1);
  assert.match(prompts[0], /3 样道具（共 4 个）/);
  assert.deepEqual(sent, [10, 11, 11, 12]);
  // Automation drops the same way without asking.
  const auto = dropHarness(items.map((it) => ({ ...it })), t);
  auto.assist.dropItems([10, 11, 12], { confirm: false, now: 0 });
  assert.equal(auto.prompts.length, 0);
  assert.equal(auto.sent.length, 4);
});

test("a batch drops only as many pieces as free tiles and resumes as the ground clears or the character moves", (t) => {
  const items = [1, 2, 3, 4].map((n) => ({ slot: 9 + n, id: n, name: `道具${n}`, pile: 3 }));
  const h = dropHarness(items, t);
  for (const [dx, dy] of AROUND.slice(0, 5)) h.putGround(10 + dx, 10 + dy);
  h.assist.dropItems([10, 11, 12, 13], { confirm: false, now: 0 });
  assert.equal(h.sent.length, 3, "three free tiles, three requests");
  h.serve();
  h.assist.tickDrops(500);
  assert.equal(h.sent.length, 0, "waits for the ground to update");
  h.assist.tickDrops(1300);
  assert.equal(h.sent.length, 0, "the ground is full");
  assert.match(h.assist.dropStatus, /已丢 3\/12 · 周围地面已满/);
  h.assist.tickDrops(1800);
  assert.match(h.assist.dropStatus, /已丢 3\/12 · 周围地面已满/, "the note stays while waiting");
  h.field.self.x = 20;
  h.assist.tickDrops(2400);
  assert.equal(h.sent.length, 8, "a new spot has eight free tiles");
  h.serve();
  h.assist.tickDrops(3700);
  assert.equal(h.assist.dropStatus, "已丢 11/12 · 周围地面已满，移动或等地上的东西消失后继续");
  for (const [id, a] of h.field.actors) if (a.x >= 19) h.field.actors.delete(id); // the dropped items vanish
  h.assist.tickDrops(4800);
  assert.deepEqual(h.sent, [13]);
  h.serve();
  h.assist.tickDrops(6100);
  assert.equal(h.assist.drops, null);
  assert.equal(h.assist.dropStatus, "已丢 12/12");
});

test("a drop the server keeps refusing stops instead of resending forever", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "锁住的", pile: 1 }, { slot: 11, id: 2, name: "锁住的", pile: 1 }], t);
  h.assist.dropItems([10, 11], { confirm: false, now: 0 });
  for (let k = 1; k <= 4; k++) { h.sent.length = 0; h.assist.tickDrops(k * 1300); }
  assert.equal(h.assist.drops, null);
  assert.match(h.assist.dropStatus, /服务端没有接受/);
});

test("route scripts drop matching items through the same queue", (t) => {
  assert.deepEqual(parseRoute("丢弃道具 肉|花\nend").map((step) => [step.op, step.names]), [["drop", ["肉", "花"]], ["stop", undefined]]);
  assert.throws(() => parseRoute("dropitem\nend"), /参数有误/);
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 2 }, { slot: 11, id: 2, name: "石斧", pile: 1 }, { slot: 3, id: 3, name: "肉干护符", pile: 1 }], t);
  h.assist.start(0, "route", "dropitem 肉\nend");
  h.assist.tick(10);
  assert.deepEqual(h.sent, [10, 10], "only the bag item named 肉, no confirmation");
  assert.equal(h.prompts.length, 0);
  h.serve();
  h.assist.tick(1300);
  h.assist.tick(1310);
  assert.equal(h.assist.run, null);
  assert.equal(h.assist.status, "路线已完成");
});

test("the single drop button asks once for a stack of more than one piece", (t) => {
  const denied = dropHarness([{ slot: 12, id: 7, name: "肉", pile: 20 }], t);
  denied.deny();
  assert.equal(denied.assist.dropItems([12], { now: 0 }), false);
  assert.deepEqual(denied.prompts, ["要丢掉 肉（共 20 个）吗？"]);
  assert.deepEqual(denied.sent, []);
  const h = dropHarness([{ slot: 12, id: 7, name: "肉", pile: 20 }], t);
  assert.equal(h.assist.dropItems([12], { now: 0 }), true);
  assert.equal(h.prompts.length, 1);
  assert.equal(h.sent.length, 8, "the whole stack goes through the queue");
  assert.equal(h.assist.drops.total, 20);
});

test("route dropitem matches whole item names only", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "石", pile: 1 }, { slot: 11, id: 2, name: "石斧", pile: 1 },
    { slot: 12, id: 3, name: "宝石", pile: 1 }], t);
  h.assist.start(0, "route", "丢弃道具 石\nend");
  h.assist.tick(10);
  assert.deepEqual(h.sent, [10]);
  const none = dropHarness([{ slot: 11, id: 2, name: "石斧", pile: 1 }], t);
  none.assist.start(0, "route", "dropitem 石\nend");
  none.assist.tick(10);
  assert.deepEqual(none.sent, [], "a partial name drops nothing");
});

test("a route dropitem fails when its queue is stopped, refused or times out", (t) => {
  const stopped = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 9 }], t);
  stopped.assist.start(0, "route", "dropitem 肉\nend");
  stopped.assist.tick(10);
  stopped.assist.stopDrops("已停止丢弃");
  stopped.assist.tick(20);
  assert.equal(stopped.assist.run, null);
  assert.match(stopped.assist.status, /第 1 行丢弃未完成/);

  const refused = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 1 }], t);
  refused.assist.start(0, "route", "dropitem 肉\nend");
  refused.assist.tick(10);
  for (let k = 1; k <= 4; k++) { refused.sent.length = 0; refused.assist.tick(k * 1300); }
  assert.equal(refused.assist.run, null);
  assert.match(refused.assist.status, /第 1 行丢弃未完成.*服务端没有接受/);

  const slow = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 9 }], t);
  slow.assist.start(0, "route", "dropitem 肉\nend");
  slow.assist.tick(10);
  slow.state.battle = {};
  slow.assist.tick(600020);
  slow.state.battle = null;
  slow.assist.tick(600030);
  assert.equal(slow.assist.run, null);
  assert.match(slow.assist.status, /第 1 行等待超时/);
  assert.equal(slow.assist.drops, null, "the timeout stops the drop queue too");
  assert.equal(slow.assist.dropStatus, "丢弃超时，已停止");
});

test("new items merge into a running drop queue and count once", (t) => {
  const items = [{ slot: 10, id: 1, name: "肉", pile: 1 }, { slot: 11, id: 2, name: "花", pile: 9 }];
  const h = dropHarness(items, t);
  h.assist.dropItems([10, 11], { confirm: false, now: 0 });
  assert.equal(h.assist.drops.total, 10);
  h.serve();
  h.assist.tickDrops(1300);
  assert.equal(h.assist.dropStatus, "已丢 8/10 · 周围地面已满，移动或等地上的东西消失后继续");
  // After battle new meat lands in slot 10 (same id) while the queue still runs.
  h.state.field.actors.clear();
  items.push({ slot: 10, id: 1, name: "肉", pile: 2 });
  h.assist.dropItems([10, 11], { confirm: false, now: 1400 });
  assert.equal(h.assist.drops.total, 12, "the drained slot adds its new pieces, the running one adds nothing");
  assert.equal(h.prompts.length, 0);
  h.assist.tickDrops(2400);
  assert.deepEqual(h.sent, [10, 10, 11, 11]);
  h.serve();
  h.assist.tickDrops(3700);
  assert.equal(h.assist.drops, null);
  assert.equal(h.assist.dropStatus, "已丢 12/12");
});

test("the drop queue waits during battle and resumes after it", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 3 }], t);
  h.state.battle = {};
  h.assist.dropItems([10], { confirm: false, now: 0 });
  assert.deepEqual(h.sent, []);
  assert.equal(h.assist.dropStatus, "已丢 0/3 · 等待回到地图");
  h.assist.tickDrops(5000);
  assert.deepEqual(h.sent, [], "nothing is sent in battle");
  h.state.battle = null;
  h.assist.tickDrops(6000);
  assert.deepEqual(h.sent, [10, 10, 10]);
});

test("item double-click uses, equips and unequips like the item window", () => {
  const calls = [];
  const record = (name) => (...args) => calls.push([name, ...args]);
  const state = { field: null, battle: null, blocked: false };
  const inventory = { items: [
    { slot: 3, id: 30, name: "布衣" },
    { slot: 12, id: 1, name: "斧", type: 0, equip: 0 },
    { slot: 13, id: 2, name: "衣", type: 8, equip: 3 },
    { slot: 14, id: 3, name: "肉", type: 16, equip: -1, usable: true, field: 0, target: 0, image: 1 },
    { slot: 15, id: 4, name: "药", type: 16, equip: -1, usable: true, field: 0, target: 1, image: 1 },
  ] };
  const assist = new FieldAssist(null, { state: () => state, details: () => ({ inventory }),
    itemUse: record("ItemUse"), itemMove: record("ItemMove") });
  assist.itemDoubleClick(14);
  assist.itemDoubleClick(15);
  assert.equal(assist.useChooser, 15, "a self-or-pet item asks for the target first");
  assist.useOn(15, 2);
  assist.itemDoubleClick(3);
  assist.itemDoubleClick(12);
  assert.deepEqual(calls, [["ItemUse", 14, 0], ["ItemUse", 15, 2], ["ItemMove", 3, -1], ["ItemUse", 12, 0]]);
  assert.deepEqual(assist.pendingEquip, []);
  // In battle the change waits as 处理中 and goes out once the battle is over.
  calls.length = 0;
  state.battle = {};
  assist.itemDoubleClick(13);
  assist.itemDoubleClick(3);
  assert.deepEqual(assist.pendingEquip.map((job) => job.label), ["替换", "卸下"]);
  assist.tickEquip();
  assert.deepEqual(calls, []);
  state.battle = null;
  assist.tickEquip();
  assert.deepEqual(calls, [["ItemUse", 13, 0], ["ItemMove", 3, -1]]);
  assert.deepEqual(assist.pendingEquip, []);
  assert.equal(itemActionKind({ slot: 2 }), "unequip");
  assert.equal(itemActionKind({ slot: 12, type: 0, equip: 2 }), "equip");
  assert.equal(itemActionKind({ slot: 12, type: 30, equip: -1 }), "", "pet equipment needs the item window");
  assert.equal(itemActionKind({ slot: 12, type: 16, equip: -1, usable: true, field: 0, target: 0, image: 1 }), "use");
  assert.equal(itemActionKind({ slot: 12, type: 16, equip: -1, usable: true, field: 0, target: 101, image: 1 }), "useOn");
  assert.equal(itemActionKind({ slot: 12, type: 16, equip: -1, usable: true, field: 1, target: 0, image: 1 }), "", "battle only");
});

test("right-click drops after one confirmation and a second right-click cancels", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 12 }, { slot: 11, id: 2, name: "花", pile: 1 }], t);
  h.assist.itemRightClick(10);
  assert.deepEqual(h.prompts, ["要丢掉 肉（共 12 个）吗？"]);
  assert.equal(h.sent.length, 8);
  assert.deepEqual([...h.assist.dropping()], [10], "丢弃中 shows on the item");
  h.serve();
  h.assist.itemRightClick(10);
  assert.equal(h.prompts.length, 1, "cancelling does not ask");
  assert.equal(h.assist.drops, null);
  assert.equal(h.assist.dropStatus, "已取消丢弃 肉");
  assert.equal(h.assist.drops?.outcome, undefined);
});

test("batch drop: 确认 is the one confirmation for the ticked items", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 1 }, { slot: 11, id: 2, name: "花", pile: 2 }, { slot: 12, id: 3, name: "石", pile: 1 }], t);
  h.assist.batchDrop = true;
  h.assist.dropSelection.add(10);
  h.assist.dropSelection.add(11);
  h.assist.confirmBatchDrop();
  assert.equal(h.prompts.length, 0);
  assert.deepEqual(h.sent, [10, 11, 11]);
  assert.equal(h.assist.batchDrop, false);
  assert.equal(h.assist.dropSelection.size, 0);
  h.assist.batchDrop = true;
  h.assist.dropSelection.add(12);
  h.assist.cancelBatchDrop();
  assert.equal(h.assist.batchDrop, false);
  assert.equal(h.assist.dropSelection.size, 0);
});

const S = { rest: "rest", standby: "standby" };
const tiger = (slot, extra = {}) => ({ slot, name: `虎${slot}`, state: S.rest, hp: 10, rideInfo: "ok", ...extra });

test("pet status squares cycle as the owner set out", () => {
  const free = { battle: -1, ride: -1, pets: [tiger(0), tiger(1, { rideInfo: "no" })] };
  assert.deepEqual(petCycle(free.pets[0], free), ["rest", "standby", "battle", "ride", "battleRide"]);
  assert.deepEqual(petCycle(free.pets[1], free), ["rest", "standby", "battle"]);
  const fighting = { battle: 0, ride: -1, pets: [tiger(0), tiger(1), tiger(2, { rideInfo: "need:" })] };
  assert.deepEqual(petCycle(fighting.pets[1], fighting), ["rest", "standby", "ride"]);
  assert.deepEqual(petCycle(fighting.pets[2], fighting), ["rest", "standby"]);
  assert.equal(petStatus(fighting.pets[0], fighting), "battle");
  assert.equal(nextPetStatus(fighting.pets[0], fighting), "ride", "the battle pet itself still has the full cycle");
  const riding = { battle: -1, ride: 0, pets: [tiger(0), tiger(1)] };
  assert.deepEqual(petCycle(riding.pets[1], riding), ["rest", "standby", "battle"]);
  const both = { battle: 0, ride: 1, pets: [tiger(0), tiger(1), tiger(2)] };
  assert.deepEqual(petCycle(both.pets[2], both), ["rest", "standby"]);
  assert.equal(nextPetStatus(both.pets[2], both), "standby");
  both.pets[2].state = S.standby;
  assert.equal(nextPetStatus(both.pets[2], both), "rest");
  const fused = { battle: 0, ride: 0, pets: [tiger(0)] };
  assert.equal(petStatus(fused.pets[0], fused), "battleRide");
  assert.equal(nextPetStatus(fused.pets[0], fused), "rest");
  // Statuses the pet cannot take are skipped.
  assert.deepEqual(petCycle(tiger(3, { egg: {} }), free), ["rest"]);
  assert.deepEqual(petCycle(tiger(3, { hp: 0, rideInfo: "no" }), free), ["rest", "standby"]);
  const crowded = { battle: -1, ride: -1, pets: [0, 1, 2, 3, 4].map((slot) => tiger(slot, { state: slot < 4 ? S.standby : S.rest, rideInfo: "no" })) };
  assert.deepEqual(petCycle(crowded.pets[4], crowded), ["rest", "battle"], "at most four pets wait");
  assert.equal(petStatus({ slot: 0, state: "mail" }, free), "mail");
});

test("a status change sends the native requests in an order the server accepts", () => {
  const free = { battle: -1, ride: -1, pets: [tiger(0)] };
  assert.deepEqual(petTransition(free.pets[0], free, "standby"), [["PetState", 0, "standby"]]);
  assert.deepEqual(petTransition(tiger(0, { state: S.standby }), free, "battle"), [["PetState", 0, "battle"]]);
  const fights = { battle: 0, ride: -1, pets: [tiger(0)] };
  assert.deepEqual(petTransition(fights.pets[0], fights, "ride"), [["PetState", 0, "rest"], ["PetRide", 0]]);
  const rides = { battle: -1, ride: 0, pets: [tiger(0)] };
  assert.deepEqual(petTransition(rides.pets[0], rides, "battleRide"), [["PetRide", -1], ["PetState", 0, "battle"], ["PetRide", 0]],
    "the ride pet cannot be picked to fight, so fight first and mount after");
  const both = { battle: 0, ride: 0, pets: [tiger(0)] };
  assert.deepEqual(petTransition(both.pets[0], both, "rest"), [["PetRide", -1], ["PetState", 0, "rest"]]);
  const other = { battle: 1, ride: -1, pets: [tiger(0, { state: S.standby }), tiger(1)] };
  assert.deepEqual(petTransition(other.pets[0], other, "ride"), [["PetState", 0, "rest"], ["PetRide", 0]]);
  // A pet pushed out of its role goes to 待.
  assert.deepEqual(petTransition(other.pets[0], other, "battle"), [["PetState", 0, "battle"], ["PetState", 1, "standby"]]);
  const mounted = { battle: -1, ride: 1, pets: [tiger(0), tiger(1)] };
  assert.deepEqual(petTransition(mounted.pets[0], mounted, "ride"), [["PetRide", -1], ["PetRide", 0], ["PetState", 1, "standby"]]);

  const calls = [];
  const record = (name) => (...args) => calls.push([name, ...args]);
  const state = { battle: null };
  const assist = new FieldAssist(null, { state: () => state, details: () => ({ pets: rides }), petState: record("PetState"), petRide: record("PetRide") });
  assist.cyclePet(0);
  assert.deepEqual(calls, [["PetRide", -1], ["PetState", 0, "battle"], ["PetRide", 0]]);
  calls.length = 0;
  state.battle = {};
  assist.cyclePet(0);
  assert.deepEqual(calls, [], "nothing changes in battle");
});

test("a blocked script with progress stays listed (#660)", () => {
  assert.equal(catalogListed({ id: "a" }, false), true);
  assert.equal(catalogListed({ id: "b", reason: "需要飞往地图 1000 的羽毛" }, false), false);
  assert.equal(catalogListed({ id: "b", reason: "需要飞往地图 1000 的羽毛" }, true), true);
  assert.equal(catalogListed({ id: "c", reason: "需要飞往地图 1000 的羽毛", progress: "已完成英雄岛前传，四圣石已有 1 颗" }, false), true);
  assert.equal(catalogListed({ id: "d", reason: "还缺羽毛", fillItems: [1] }, false), true);
});
