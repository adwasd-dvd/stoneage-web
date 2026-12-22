import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const load = name => import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, name + ".js")));
const { smartChoose } = await load("aismart");
const { stwDefaults } = await load("assist");
const f = (slot, hp = 100, more = {}) => ({ name: String(slot), slot, hp, maxHp: 100, level: 10, mp: 50, ...more });
const item = (slot, kind, name = kind) => ({ slot, name, battleRecovery: kind, target: kind === "revive" ? 101 : 1, field: 1 });
const base = { id: 1, slot: 0, target: 1, name: "普攻" };
const rescue = { id: 573, slot: 2, target: 1, name: "救援" };
const water = { id: 602, slot: 3, target: 2, name: "水灵滋润" };
const spell = { slot: 1, magic: "补血", magicField: 1, magicMp: 20, magicTarget: 1, magicFunc: "MAGIC_Recovery" };
function fight({ rules = {}, settings = {}, party = [f(0, 40), f(5)], skills = [base], inv = [], ...more } = {}) {
  const stw = { ...stwDefaults(), enabled: true, ...rules };
  const fighters = new Map([...party, f(15), f(19)].map(x => [x.slot, x]));
  // No scoring memory. Any accidental fallthrough into the old AI will fail.
  return smartChoose(settings, { stw, me: 0, first: true, fighters, inv, pet: { skills, loyalty: 100 }, ...more });
}
test("STW-01..03: first action, absolute MP, resurrection, then healing. Never defer the opener", () => {
  const context = { settings: { first: { kind: "guard" } }, party: [f(0, 40, { mp: 19 }), f(5, 0)],
    inv: [item(10, "revive"), item(9, "hp"), item(13, "mp")] };
  assert.equal(fight(context).kind, "guard");
  assert.equal(fight({ ...context, rules: { firstCount: 3 } }).item, 13);
  assert.equal(fight({ ...context, first: false }).item, 13);
  context.party[0].mp = 20;
  assert.equal(fight({ ...context, first: false }).item, 10);
  context.party[1].hp = 100;
  assert.equal(fight({ ...context, first: false }).item, 9);
});
test("STW-12: failed opener resumes with healing or general action, not scored attack", () => {
  const options = { party: [f(0, 30)], inv: [spell, item(9, "hp")],
    settings: { first: { kind: "magic", name: spell.magic, target: "pet" }, then: { kind: "guard" } } };
  const result = fight(options);
  assert.match(result.tacticFallback[0], /目标已失效.*补血/);
  assert.deepEqual([result.kind, result.target], ["item", 0]);
  assert.equal(fight({ ...options, inv: [spell] }).kind, "guard");
});
test("STW-14..16: strict thresholds, independent pet healing and near-level override", () => {
  const opts = { rules: { petHeal: 573, nearBattle: true }, skills: [base, rescue],
    inv: [item(9, "hp")], party: [f(0, 49), f(5, 90)] };
  for (const gap of [1999, 2000]) {
    const result = fight({ ...opts, pet: { skills: opts.skills, exp: 1, nextExp: gap + 1 } });
    const target = gap === 1999 ? 5 : 0;
    assert.equal(result.target, target);
    assert.deepEqual(result.pet, [2, target]);
  }
  opts.party[0].hp = 50;
  assert.deepEqual(fight(opts).pet, [0, 19]);
  opts.party[0].hp = 60;
  assert.equal(fight(opts).kind, "attack");
});
test("STW-17..19: scan 9..23 in order, skip water and use the selected spell only after medicine", () => {
  const rules = { spirit: spell.magic };
  const inv = [spell, item(23, "hp", "大药"), item(10, "hp", "小药"), item(9, "hp", "阿布的水"), item(24, "hp")];
  assert.equal(fight({ rules, inv }).item, 10);
  assert.equal(fight({ rules, inv: [spell, inv[1]] }).item, 23);
  assert.equal(fight({ rules, inv: [spell, inv[4]] }).item, 1);
  const revive = { ...spell, magicFunc: "MAGIC_Ressurect", magicMp: 55 };
  const party = [f(0), f(5, 0)];
  assert.equal(fight({ party, inv: [revive, item(11, "mp")] }).item, 11);
  revive.magicMp = 50;
  assert.equal(fight({ party, inv: [revive, item(11, "mp")] }).item, 1);
});
test("STW-20: never exchange 602 for 573, re-evaluate on switch, keep the pet chain independent", () => {
  const rules = { petHeal: 602 };
  const ctx = { rules, skills: [base, rescue], settings: { petFirst: { kind: "attack" } } };
  const result = fight(ctx);
  assert.deepEqual(result.pet, [0, 19]);
  assert.match(result.tacticFallback[0], /没有指定/);
  assert.deepEqual(fight({ ...ctx, skills: [base, water] }).pet, [3, 20]);
  rules.petHeal = 573;
  assert.deepEqual(fight(ctx).pet, [2, 0]);
  assert.deepEqual(fight({ ...ctx, party: [f(0, 40), f(5, 20)] }).pet, [0, 19]);
  assert.deepEqual(fight({ ...ctx, party: [f(0, 0), f(5, 0)] }).pet, [-1, -1]);
  assert.deepEqual(fight({ ...ctx, party: [f(0, 0), f(5)] }).pet, [0, 19]);
});
test("STW keeps the scripted capture safe and does not send an attack on a missing target", () => {
  const capture = { taskID: "quest:ranch-blue", name: "19", level: 10, attempts: 0, hp: 10 };
  const ctx = { assist: { capture }, skills: [base, { id: 2, slot: 1, target: 0 }], settings: { first: { kind: "attack" } } };
  assert.equal(fight(ctx).target, 15);
  assert.deepEqual(fight(ctx).pet, [1, 5]);
  capture.attempts = 8;
  assert.equal(fight(ctx).kind, "escape");
});

test("a saved level-one catch preference leaves normal training alone when no eligible catch is present", () => {
  const options = { settings: { capture: true, first: { kind: "guard" } }, capturePlace: true, captureSpace: true };
  assert.equal(fight(options).kind, "guard");
  assert.equal(fight({ ...options, first: false }).kind, "attack");
  const party = [f(0), f(5), f(12, 100, { level: 1 })];
  assert.equal(fight({ ...options, party }).kind, "capture");
  party[2].captureDenied = true;
  assert.equal(fight({ ...options, party }).kind, "guard");
  assert.deepEqual(fight({ ...options, skills: [{ id: 1, target: 1 }] }).pet, [0, 19]);
});

test("STW rule tables and absolute MP survive the stored policy and missing mount slot zero", async () => {
  const { FieldAssist, storedRecoveryPolicy, restoreRecoveryPolicy } = await load("assist");
  const stw = { ...stwDefaults(), enabled: true, nearRide: true };
  stw.targets.hpItem = { ...stw.targets.hpItem, self: false, slots: [3, 7] };
  const stored = JSON.stringify(storedRecoveryPolicy({ stw, stwField: true, stwMP: 17 }));
  const saved = restoreRecoveryPolicy(JSON.parse(stored));
  assert.deepEqual([saved.stw, saved.stwField, saved.stwMP], [stw, true, 17]);
  const mount = { exp: 30, nextExp: 400 };
  const assist = new FieldAssist(null, { details: () => ({ pets: { pets: [mount] } }) });
  assist.policy = saved;
  assert.equal(assist.battleOptions({}).stwRide, mount);
});

test("STW 189-1462 remembers live matches for one battle only, on either side, normal and quick", async () => {
  const { FieldAssist } = await load("assist");
  for (const quick of [false, true]) for (const me of [0, 10]) {
    const a = new FieldAssist(null, { state: () => ({}) });
    const rules = a.policy.stw = { ...stwDefaults(), enabled: true, lockEnabled: true, lockNames: ["甲", "乙"] };
    const wild = { wild: true };
    const other = 10 - me;
    const foe = f(other, 100, { name: "乙" });
    const fighters = new Map([f(me, 25, { name: "甲" }), f(me + 5), foe, f(other + 1, 100, { name: "乙甲" })].map(x => [x.slot, x]));
    const choose = first => fight({ me, fighters, first, rules, assist: a.battleOptions(wild),
      settings: { first: { kind: "guard" } }, inv: [item(9, "hp")] });
    a.battleStarted(wild, quick);
    assert.equal(choose(true).kind, "guard");
    foe.hp = 0;
    assert.equal(choose(false).kind, "item");
    a.battleEnded("win");
    a.battleStarted(wild, quick);
    const out = choose(true);
    assert.equal(out.kind, "escape");
    assert.deepEqual(out.pet, [-1, -1]);
    assert.match(out.tacticFallback[0], /未遇到锁定目标 → 撤退/);
    a.reportTacticFallback(out.tacticFallback);
    if (quick) assert.match(a.combat.fallback, /锁定目标/);
    foe.hp = 100;
    foe.gone = true;
    assert.equal(choose(false).kind, "escape");
    foe.gone = false;
    assert.equal(choose(false).kind, "item");
    rules.lockNames = ["丙"];
    assert.equal(choose(false).kind, "escape");
    for (const list of [[], null, "甲", [42], [" "], ["甲", null]]) {
      rules.lockNames = list;
      assert.equal(choose(false).kind, "item");
    }
  }
});

test("STW 189-1466 and 1463 recheck live enemies and current ride before spending or opening", async () => {
  const { FieldAssist } = await load("assist");
  const a = new FieldAssist(null, { state: () => ({}) });
  const rules = a.policy.stw = { ...stwDefaults(), enabled: true, fleeEnabled: true, fleeNames: ["丙"], fleeUnmounted: true };
  const wild = { wild: true };
  a.battleStarted(wild, false);
  const me = f(0, 10, { rideHp: 0, mp: 1 }), foe = f(12, 100, { name: "丙" });
  const choose = () => fight({ rules, assist: a.battleOptions(wild), inv: [item(9, "mp")], party: [me, foe] });
  assert.match(choose().tacticFallback[0], /遇到指定敌人/);
  foe.hp = 0;
  assert.match(choose().tacticFallback[0], /未乘骑/);
  me.rideHp = 1;
  assert.equal(choose().kind, "item");
  foe.hp = 1;
  assert.equal(choose().kind, "escape");
  foe.gone = true;
  assert.equal(choose().kind, "item");
  me.rideHp = 0;
  assert.equal(choose().kind, "escape");
  delete me.rideHp;
  assert.equal(choose().kind, "item");
});

test("STW retreat never enables autoplay, overrides protected encounters or abandons a capture", async () => {
  const { FieldAssist } = await load("assist");
  const a = new FieldAssist(null, { state: () => ({}) });
  const rules = a.policy.stw = { ...stwDefaults(), enabled: true, lockEnabled: true, lockNames: ["不在场"] };
  const wild = { wild: true };
  a.battleStarted(wild, true);
  const choose = (opts = {}, extra = {}) => {
    const assist = a.battleOptions({ ...wild, ...opts });
    assert.equal(assist.flee, false);
    return fight({ rules, assist, ...extra }).kind;
  };
  assert.equal(choose(), "escape");
  assert.notEqual(choose({ wild: false }), "escape");
  for (const flag of ["watch", "pvp", "event", "noEscape", "assistCapture", "assistTraining", "assistGuard"]) {
    assert.notEqual(choose({ [flag]: true }), "escape", flag);
  }
  assert.notEqual(choose({}, { noEscape: true }), "escape");
  assert.equal(choose({}, { settings: { capture: true }, captureSpace: true, capturePlace: true,
    party: [f(0), f(12, 100, { level: 1 })] }), "capture");
  a.serverTask = { id: "training", state: "running" };
  assert.notEqual(choose(), "escape");
  assert.equal(choose({ assistTravel: true }), "escape");
  a.serverTask.state = "paused";
  assert.notEqual(choose({ assistTravel: true }), "escape");
});

test("STW #131 timed items precede retreat, use independent clocks and require a confirmed turn", async () => {
  const { FieldAssist } = await load("assist");
  const wild = { wild: true, timedExpGuard: "bean", timedWaterGuard: "herb" };
  const inv = [{ ...item(12, "豆子"), guard: "bean" }, { ...item(9, "鱼鳃草"), guard: "herb", pile: 1 },
    { ...item(10, "豆子"), guard: "bean" }];
  for (const quick of [true, false]) {
    const a = new FieldAssist(null, { state: () => ({}) });
    a.key = "甲";
    a.policy.stw = { ...stwDefaults(), enabled: true };
    a.battleStarted(wild, quick);
    const choose = (m = wild, bag = inv) => fight({ inv: bag, assist: { ...a.battleOptions(m), flee: true } });
    assert.equal(choose().kind, "escape");
    a.timedItems.exp.enabled = a.timedItems.water.enabled = true;
    for (const block of [{ wild: false }, { pvp: true }, { watch: true }, { event: true }, { assistCapture: "抓宠" }]) {
      assert.equal(choose({ ...wild, ...block }).kind, "escape");
    }
    a.serverTask = { state: "paused" };
    assert.equal(choose().kind, "escape");
    a.serverTask = null;
    a.run = { mode: "train", paused: true };
    assert.equal(choose().kind, "escape");
    a.run = null;
    assert.equal(choose({ wild: true }).kind, "escape");
    assert.equal(choose(wild, [{ ...inv[0], slot: 24 }, { ...inv[1], pile: 2 }]).kind, "escape");
    const cmd = choose();
    assert.deepEqual([cmd.kind, cmd.target, cmd.item, cmd.pet[0]], ["item", 0, 10, 0]);
    assert.equal(choose().item, 10, "preview does not start a timer");
    const now = performance.now();
    a.sentTimedItem(cmd.timed, now);
    assert.match(a.timedSummary(), /等待回合/);
    a.battleTurn([{ kind: "item", skill: "豆子", result: "hit" }], 0);
    assert.match(a.timedSummary(), /豆子 · 已生效/);
    assert.equal(choose().item, 9, "second action in the same fight can use the herb");
    a.battleStarted(wild, !quick);
    const water = choose();
    assert.equal(water.item, 9);
    a.sentTimedItem(water.timed, now + 100);
    a.battleTurn([{ actor: 1, kind: "item", skill: "鱼鳃草", target: 1, result: "hit" },
      { kind: "item", target: -1, skill: "鱼鳃草" }], 0);
    assert.match(a.timedSummary(), /鱼鳃草 · 未确认/);
    assert.equal(choose().kind, "escape");
    assert.equal(a.timedOptions(wild, now + 3599999).exp, "");
    assert.deepEqual(a.timedOptions(wild, now + 3600000), { exp: "bean", water: "" });
    assert.equal(a.timedOptions(wild, now + 3600100).water, "herb");
    a.character("乙");
    assert.equal(a.timedSummary(), "");
    assert.equal(choose().kind, "escape");
  }
});

test("STW 189-1017 follows timed use and retreat, skips both actions and falls back on stale targets", async () => {
  const { FieldAssist } = await load("assist");
  const standby = { slot: 2, state: "standby", name: "乌力", hp: 40, feedGuard: "selected" };
  const pets = { battle: 0, ride: 1, pets: [standby] };
  const a = new FieldAssist(null, { state: () => ({}), details: () => ({ pets }) });
  a.key = "甲";
  a.policy.stw = { ...stwDefaults(), enabled: true };
  const m = { wild: true, assistSwap: true };
  a.battleStarted(m, false);
  const request = a.swapRequest = { name: "乌力", slot: 2, guard: "selected" };
  const choose = (more = {}) => fight({ settings: { first: { kind: "guard" } }, inv: [{ ...item(9, "mp"), guard: "fruit" }],
    assist: { ...a.battleOptions(m), ...more } });
  assert.equal(choose({ timed: { exp: "fruit" }, flee: true }).kind, "item");
  assert.equal(choose({ flee: true }).kind, "escape");
  const cmd = choose();
  assert.deepEqual([cmd.kind, cmd.item, cmd.pet, cmd.swap], ["pet", 2, [-1, -1], request]);
  assert.equal(cmd.petLabel, undefined);
  assert.equal(a.swapRequest, request, "previews must not consume the request");
  for (const change of [{ hp: 0 }, { feedGuard: "another" }, { state: "mail" }, { state: "rest" }, { guard: true }]) {
    pets.pets = [{ ...standby, ...change }];
    const invalid = choose();
    assert.equal(invalid.kind, "guard");
    assert.equal(invalid.skippedSwap.request, request);
    assert.match(invalid.tacticFallback[0], /所选宠物.*防御/);
  }
  pets.pets = [standby];
  pets.ride = 2;
  assert.match(choose().skippedSwap.reason, /乘骑/);
  a.sentBattleSwap(request);
  assert.equal(a.swapRequest, null);
  a.battleTurn([{ kind: "petout", actor: 1, target: 6 }], 0);
  assert.match(a.swapStatus, /不会重试/);
  assert.equal(choose().kind, "guard");
});

test("STW pet steps 3–5 re-read skills after a swap, falling back to slot zero, not the old skill number", () => {
  const settings = { petThen: { kind: "skill", name: "连击" } };
  const combo = { ...base, slot: 1, id: 10, name: "连击" };
  const next = skills => fight({ first: false, skills, settings });
  assert.deepEqual(next([base, combo]).pet, [1, 19]);
  const fallback = next([base, { ...combo, name: "背水之战" }]);
  assert.deepEqual(fallback.pet, [0, 19]);
  assert.match(fallback.tacticFallback[0], /战宠技能不可用.*普攻/);
  assert.equal(next([{ ...combo, slot: 0, name: "撕咬" }, { ...base, slot: 1 }]).petLabel, "撕咬");
  assert.deepEqual(next([{ ...rescue, slot: 0 }]).pet, [-1, -1]);
});
