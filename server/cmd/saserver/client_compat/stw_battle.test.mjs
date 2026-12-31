import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const load = name => import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, name + ".js")));
const { smartChoose } = await load("aismart");
const { stwDefaults } = await load("assist");
const f = (slot, hp = 100, more = {}) => ({ name: String(slot), slot, hp, maxHp: 100, level: 10, mp: 50, ...more });
// An ordinary live row: bound to its stack and marked usable (512) by the server.
const item = (slot, kind, name = kind === "revive" ? "复活药(100)" : kind) => ({
  guard: "g" + slot, instance: "i" + slot, pile: 1, flags: 512, battleRecoveryAmount: kind === "revive" ? undefined : 40,
  slot, name, battleRecovery: kind, target: kind === "revive" ? 101 : 1, field: 1,
  memo: kind === "hp" ? "耐久力40前后回复" : kind === "mp" ? "气力20前后回复" : "",
});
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
test("STW-17..19: scan all three bag pages in order, skip water and use the selected spell only after medicine", () => {
  const rules = { spirit: spell.magic };
  const inv = [spell, item(23, "hp", "大药"), item(10, "hp", "小药"), item(9, "hp", "阿布的水"), item(24, "hp")];
  assert.equal(fight({ rules, inv }).item, 10);
  assert.equal(fight({ rules, inv: [spell, inv[1]] }).item, 23);
  for (const slot of [23,24,38,39,53]) {
    assert.equal(fight({ rules, inv: [spell, item(slot, "hp")] }).item, slot);
    assert.equal(fight({ party:[f(0), f(5, 0)], inv:[item(slot, "revive")] }).item, slot);
    assert.equal(fight({ party:[f(0,100,{mp:19})], inv:[item(slot, "mp")] }).item, slot);
  }
  assert.equal(fight({ rules, inv: [spell, item(54, "hp")] }).item, 1);
  assert.equal(fight({ inv: [item(53, "hp"), item(24, "hp")] }).item, 24);
  const revive = { ...spell, magic: "复活", magicFunc: "MAGIC_Ressurect", magicMp: 55 };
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

test("obsolete level-one capture cannot bypass the STW hunt controls", () => {
  const options = { settings: { capture: true, first: { kind: "guard" } }, capturePlace: true, captureSpace: true };
  assert.equal(fight(options).kind, "guard");
  assert.equal(fight({ ...options, first: false }).kind, "attack");
  const party = [f(0), f(5), f(12, 100, { level: 1 })];
  assert.equal(fight({ ...options, party }).kind, "guard");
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
  stw.enabled = false;
  assert.equal(restoreRecoveryPolicy(JSON.parse(JSON.stringify(storedRecoveryPolicy({ stw })))).stw.enabled, true);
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
    party: [f(0), f(12, 100, { level: 1 })] }), "escape");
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
    assert.equal(choose(wild, [{ ...inv[0], slot: 24 }, { ...inv[1], pile: 2 }]).item, 24);
    assert.equal(choose(wild, [{ ...inv[0], slot: 54 }, { ...inv[1], pile: 2 }]).kind, "escape");
    assert.equal(choose(wild, [{ ...inv[1], slot: 53 }]).item, 53);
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

test("STW #189 a challenge skips #133 and retreat only for the NPC battle, without touching the wild switches", async () => {
  const { FieldAssist } = await load("assist");
  const a = new FieldAssist(null, { state: () => ({}) });
  a.policy.stw = stwDefaults();
  a.policy.autoFlee = true;
  a.policy.autoChallenge = true;
  a.stwHunt = { names:["15"], level:10, player:"direct" };
  const npc = {event:true};
  const opt = a.battleOptions(npc);
  assert.ok(opt.train);
  assert.equal(opt.flee, false);
  const result = fight({rules:opt.stw, noEscape:true, assist:null,
    settings:{capture:true, escape:true}, captureSpace:true, capturePlace:true,
    party:[f(0), f(5), f(14,100,{level:1})]});
  assert.equal(result.kind,"attack");
  assert.equal(result.pet[0],0);
  const wild = a.battleOptions({wild:true});
  assert.equal(wild.flee,true);
  assert.equal(fight({assist:wild,captureSpace:true,capturePlace:true}).kind,"escape");
  // STW 1.13 40E280 precedes 40D740, including free training.
  a.run = {mode:"train"};
  const next = () => fight({assist:a.battleOptions({wild:true}),captureSpace:true,capturePlace:true});
  assert.equal(next().kind,"escape");
  a.policy.autoFlee = false;
  assert.equal(next().kind,"capture");
  a.run = null;
  a.policy.autoChallenge = false;
  assert.ok(!a.battleOptions(npc).train);
});

test("STW #131 then #189 retreat filters then #133 free catch, independently of #109 ordinary attack", () => {
  const rule = {state:{}, lock:["15"], avoid:["19"], unmounted:true};
  const hunt = { names:["15"], level:10, player:"direct" };
  const assist = { wild:true, stwRetreat:rule, hunt, timed:{exp:"x"} };
  const opts = {party:[f(0,100,{rideHp:0}), f(5)], assist, captureSpace:true, capturePlace:true,
    rules:{names:["19"]} };
  const timed = fight({...opts,inv:[{...item(9,"豆子"),guard:"x"}]});
  assert.equal(timed.kind,"item");
  assert.match(fight(opts).tacticFallback[0], /遇到指定敌人/);
  rule.avoid = [];
  assert.match(fight(opts).tacticFallback[0], /当前未乘骑/);
  rule.unmounted = false;
  const c = fight(opts);
  assert.deepEqual([c.kind,c.target],["capture",15]);
  rule.lock = ["不存在"];
  assert.match(fight(opts).tacticFallback[0], /未遇到锁定目标/);
  assist.capture = {name:"15",level:10,attempts:0,hp:45};
  assert.equal(fight(opts).kind,"capture");
  const enemy = {rules:{names:["15"]}};
  const named = fight(enemy);
  assert.deepEqual([named.target,named.pet[1]],[15,15]);
  assert.equal(fight({rules:{names:[]}}).target,19);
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

test("STW 1569 converts blood only through a live free self-cast before medicine", () => {
  const blood = { name: "嗜血成性", selfTarget: true, slot: 0, mp: 0 };
  const choose = (hp, mp, opts = {}) => fight({ party: [f(0, hp, { mp })], rules: { bloodMP: 30 },
    inv: [item(9, "mp")], professionSkills: [blood], ...opts });
  const converted = choose(41, 0);
  assert.deepEqual([converted.kind, converted.target, converted.item], ["profession", 0, 0]);
  assert.equal(choose(40, 0).kind, "item");
  assert.equal(choose(41, 30).kind, "attack");
  assert.equal(choose(41, 0, { professionSkills: [{ ...blood, selfTarget: false }] }).kind, "item");
  assert.equal(choose(41, 0, { professionCharging: true }).kind, "none");
  assert.equal(choose(41, 0, { settings: { first: { kind: "guard" } } }).kind, "guard");
  assert.equal(choose(41, 0, { party: [f(0, 60, { mp: 10, maxMp: 10 })] }).kind, "attack");
});

test("STW profession action targets and optional cost pass respect sides, eligible gate and inventory order", () => {
  const skill = { slot: 3, name: "火焰", mp: 30, targetMode: 10 };
  const opts = { party: [f(0, 80, { mp: 25 })], professionSkills: [skill],
    rules: { thenProfession: "火焰", reserveMP: true },
    inv: [item(9, "mp", "肉"), item(24, "mp", "气力回复药"), item(11, "mp", "阿布的水")] };
  assert.deepEqual([fight(opts).kind, fight(opts).item], ["item", 11]);
  assert.equal(fight({ ...opts, rules: { ...opts.rules, thenCount: 3 } }).kind, "attack");
  assert.equal(fight({ ...opts, rules: { ...opts.rules, reserveMP: false } }).kind, "attack");
  const pick = targetMode => fight({ ...opts, party: [f(0, 80, { mp: 30 })], professionSkills: [{ ...skill, targetMode }] });
  assert.deepEqual([pick(10).kind, pick(10).target, pick(10).item], ["profession", 24, 3]);
  assert.equal(pick(2).target, 20);
  assert.equal(pick(3).target, 21);
  assert.equal(pick(12).kind, "attack");
  const table = { ...stwDefaults().targets, then: { slots: [4] } };
  assert.match(fight({ ...opts, party: [f(0)], rules: { ...opts.rules, targets: table } }).tacticFallback[0], /职业技能目标/);
  const retreat = assist => fight({ rules: { firstProfession: "#escape" }, assist });
  assert.equal(retreat({ wild: true }).kind, "escape");
  assert.equal(retreat({ wild: true, managed: true }).kind, "attack");
});

test("STW hunt matches by list priority, checks authority and never hits a protected target", () => {
  const hunt = { names: ["乙", "甲"], level: 1, player: "soften", pet: "mercy", hp: 40, miss: true, full: true };
  const mercy = { slot: 2, func: "PETSKILL_ShowMercy", name: "手下留情" };
  const enemy = f(14, 41, { name: "乙", level: 1 });
  const opts = { settings: { first: { kind: "attack" }, capture: true }, capturePlace: true, captureSpace: true,
    skills: [base, mercy], party: [f(0), f(5), f(12, 40, { name: "甲", level: 1 }), enemy] };
  const decide = (settings = {}, extra = {}) => fight({ ...opts, assist: { wild: true, hunt: { ...hunt, ...settings } }, ...extra });
  assert.deepEqual([decide().kind, decide().pet], ["guard", [2, 14]]);
  assert.equal(decide({ player: "direct" }).kind, "capture");
  enemy.hp = 40;
  assert.deepEqual([decide().kind, decide().target], ["capture", 14]);
  enemy.captureDenied = true;
  assert.equal(decide().target, 12);
  assert.equal(decide({ level: 2 }).kind, "escape");
  assert.equal(decide({ level: 2, miss: false }).kind, "attack");
  const urgent = { party: [f(0, 40, { mp: 19 }), f(5)], inv: [item(9, "hp"), item(10, "mp")] };
  assert.equal(decide({ level: 2 }, urgent).item, 10);
  urgent.party[0].mp = 50;
  assert.equal(decide({}, { ...urgent, captureSpace: false }).item, 9);
  assert.deepEqual(decide({ level: 2 }, urgent).pet, [-1, -1]);
  urgent.party[1].hp = 0;
  urgent.inv.push(item(11, "revive"));
  assert.equal(decide({ level: 2 }, urgent).item, 11);
  assert.equal(decide({}, { captureSpace: false }).kind, "escape");
  assert.equal(decide({ full: false }, { captureSpace: false }).kind, "attack");
  assert.equal(decide({}, { noEscape: true }).kind, "attack");
  assert.equal(decide({}, { assist: { wild: true, hunt, huntAttempts: 8 } }).kind, "escape");
  assert.deepEqual(decide({ pet: "skip" }).pet, [-1, -1]);
  assert.equal(decide({}, { assist: { wild: true, hunt, capture: { name: "19", level: 10, attempts: 0 } } }).target, 19);
});

test("STW #133-1103 requires strictly higher maximum HP, #1372 compares fractional percentages, level and name are independent", () => {
  const hunt = { names: ["红虎"], level: 2, minHP: 80, player: "soften", pet: "mercy", hp: 45, miss: true, full: true };
  const prey = f(12, 1, { level: 2, name: "红虎", maxHp: 80 });
  const mercy = { slot: 2, func: "PETSKILL_ShowMercy", name: "手下留情" };
  const decide = () => fight({ party: [f(0), f(5), prey], capturePlace: true, captureSpace: true,
    skills: [base, mercy], assist: { wild: true, hunt } });
  assert.equal(decide().kind, "escape");
  prey.maxHp++;
  assert.equal(decide().kind, "capture");
  prey.name = "红虎王";
  assert.equal(decide().kind, "escape");
  hunt.lockNames = false;
  assert.equal(decide().kind, "capture");
  prey.level = 3;
  assert.equal(decide().kind, "escape");
  prey.level = 2;
  prey.maxHp = 200;
  prey.hp = 90;
  assert.equal(decide().kind, "capture");
  prey.hp = 91;
  assert.equal(decide().kind, "guard");
  prey.hp++;
  assert.equal(decide().kind, "guard");
  prey.captureDenied = true;
  assert.equal(decide().kind, "escape");
});

test("hunt clearing excludes all qualifying slots and keeps the pet from retargeting on both sides", () => {
  for (const me of [0, 10]) {
    const enemy = 10 - me;
    const hunt = { names: ["甲", "乙"], level: 1, player: "direct", pet: "guard", clearOthers: true };
    const hero = f(me);
    const units = [hero, f(me + 5), f(enemy + 9, 1, { name: "乙", level: 1 }),
      f(enemy + 1, 100, { name: "甲", level: 1 }), f(enemy + 5, 100, { name: "丙" })];
    const fighters = new Map(units.map(u => [u.slot, u]));
    const decide = () => fight({ me, fighters, capturePlace: true, captureSpace: true,
      assist: { wild: true, hunt }, skills: [base, { id: 2, slot: 1, target: 0 }] });
    const clean = decide();
    assert.deepEqual([clean.kind, clean.target, clean.pet], ["attack", enemy + 5, [1, me + 5]]);
    hero.ranged = true;
    assert.deepEqual([decide().kind, decide().target], ["capture", enemy + 1]);
    hero.ranged = false;
    fighters.set(me + 1, f(me + 1));
    assert.equal(decide().kind, "capture");
    fighters.delete(me + 1);
    fighters.delete(enemy + 5);
    assert.deepEqual([decide().kind, decide().target], ["capture", enemy + 1]);
    fighters.get(enemy + 1).gone = true;
    assert.equal(decide().target, enemy + 9);
  }
});

test("row magic uses the configured enemy slot and never switches to a different row on loss", () => {
  const targets = { ...stwDefaults().targets, then: { slots: [12] } };
  const row = { ...spell, magic: "火焰", magicTarget: 10, magicFunc: "MAGIC_Attack" };
  const opts = { party: [f(0), f(12)], inv: [row], rules: { targets },
    settings: { then: { kind: "magic", name: row.magic, target: "enemy" } } };
  assert.deepEqual([fight(opts).kind, fight(opts).target], ["magic", 23]);
  opts.party[1].gone = true;
  assert.equal(fight(opts).kind, "attack");
  assert.match(fight(opts).tacticFallback[0], /指定的目标已失效/);
});

test("hunt permission stays in this character's local training and expires when switching", async () => {
  const { FieldAssist } = await load("assist");
  const a = new FieldAssist(null, { state: () => ({}) });
  a.key = "甲";
  a.policy.stw = { ...stwDefaults(), enabled: true };
  const hunt = a.stwHunt = { names: ["甲"] };
  const wild = { wild: true };
  a.battleStarted(wild, true);
  a.battleTurn([{ kind: "capture", actor: 1 }], 0);
  a.battleTurn([{ kind: "capture" }], 0);
  assert.equal(a.battleOptions(wild).huntAttempts, 1);
  for (const run of [null, { mode: "train" }, { mode: "train", paused: true }, { mode: "capture" }, { mode: "walk" }]) {
    a.run = run;
    assert.equal(a.battleOptions(wild).hunt, !run || run.mode === "train" && !run.paused ? hunt : null);
  }
  a.run = null;
  a.serverTask = { id: "training", state: "running" };
  assert.equal(a.battleOptions(wild).hunt, null);
  a.serverTask = null;
  a.character("乙");
  assert.equal(a.stwHunt, null);
});

test("STW #133 list and field order are independent of attack order and rendering order", () => {
  for (const me of [0,10]) {
    const offset = 10-me;
    const units = [f(me), f(offset+7,70,{name:"红虎"}), f(offset+8,50,{name:"乌力"}),
      f(offset+1,40,{name:"乌力"}), f(offset,30,{name:"红虎",captureDenied:true})];
    const hunt = {names:["红虎","乌力"],player:"direct",pet:"skip"};
    const opts = {me, fighters:new Map(units.map(u=>[u.slot,u])), captureSpace:true, capturePlace:true,
      rules:{names:["乌力"]}, assist:{wild:true,hunt}};
    assert.equal(fight(opts).target,offset+7);
    hunt.bySlot = true;
    assert.equal(fight(opts).target,offset+1);
    delete opts.assist.hunt;
    assert.equal(fight(opts).target,offset+8);
  }
});

test("STW #133 player attacks or casts only the selected single spell above the exact threshold", () => {
  const hunt = {names:["虎"],player:"attack",pet:"guard",hp:45};
  const hit = {...spell, slot:0, magic:"落石", magicFunc:"MAGIC_AttMagic", magicTarget:9};
  const prey = f(12,91,{name:"虎",maxHp:200});
  const hero = f(0,100,{mp:20});
  const opts = {party:[hero,f(5),prey],capturePlace:true,captureSpace:true,assist:{wild:true,hunt},
    settings:{first:{kind:"attack"}},inv:[hit],skills:[base,{slot:1,id:2,target:0}]};
  const action = () => { const x=fight(opts); return [x.kind,x.target,x.item,...x.pet]; };
  assert.deepEqual(action(),["attack",12,-1,1,5]);
  hunt.player="spirit";
  hunt.spell={name:"落石",slot:0};
  assert.deepEqual(action(),["magic",12,0,1,5]);
  for (const mod of [{magic:"火球"},{slot:3},{magicTarget:10},{magicDead:true},{magicMp:21},{magicField:2}]) {
    opts.inv=[{...hit,...mod}];
    assert.deepEqual(action(),["capture",12,-1,1,5]);
  }
  opts.inv=[hit];
  prey.hp=90;
  assert.equal(action()[0],"capture");
  prey.hp=91;
  hero.ranged=true;
  assert.equal(action()[0],"capture");
  hero.ranged=false;
  opts.party.push(f(1));
  assert.equal(action()[0],"capture");
  hero.hp=30;
  opts.inv.push(item(9,"hp"));
  assert.deepEqual(action(),["item",0,9,1,5]);
});

test("STW #133 chosen pet skill is re-read, heal wins and the hunter never hits after capture", () => {
  const hunt={names:["虎"],player:"soften",pet:"skill",skill:60,skillFunc:"PETSKILL_StatusChange",hp:45};
  const chosen={id:60,func:"PETSKILL_StatusChange",target:1,name:"毒攻击",slot:2};
  const prey=f(12,65,{name:"虎"});
  const hero=f(0);
  const opts={party:[hero,f(5),prey],skills:[chosen,base,water],rules:{petHeal:602},
    capturePlace:true,captureSpace:true,assist:{wild:true,hunt}};
  const action=()=>{const x=fight(opts);return [x.kind,...x.pet]};
  assert.deepEqual(action(),["guard",2,12]);
  hero.hp=21;
  assert.deepEqual(action(),["guard",3,20]);
  assert.match(fight(opts).label,/战宠优先补血/);
  hero.hp=100;
  chosen.slot=4;
  assert.deepEqual(action(),["guard",4,12]);
  prey.hp=45;
  assert.deepEqual(action(),["capture",-1,-1]);
  prey.hp=90;
  for (const diff of [{id:61},{target:3},{func:"PETSKILL_Sacrifice"},{field:2}]) {
    opts.skills=[base,{...chosen,...diff}];
    assert.deepEqual(action(),["capture",-1,-1]);
  }
});

test("STW #130 description and actual effect must agree, ordinary and cost passes differ", () => {
  const pick=(inv,opts={})=>fight({inv, ...opts});
  const hp = item(23,"hp","普通的肉");
  const invalid = [{...hp,slot:9,memo:"仅收藏",guard:"",instance:""}, {...hp,slot:10,battleRecovery:""},
    {...hp,slot:11,pile:0}, {...hp,slot:12,usable:false}, {...hp,slot:13,field:2},
    {...hp,slot:14,name:"阿布的水"}, {...hp,slot:54}];
  assert.equal(pick(invalid).kind,"attack");
  assert.equal(pick([...invalid,hp]).item,23);
  assert.match(pick([hp]).label,/第 15 格.*自己/);
  const mp = {...item(12,"mp","气力回复药"),memo:"药品"};
  const low = {party:[f(0,100,{mp:10})]};
  assert.equal(pick([mp],low).kind,"attack");
  assert.equal(pick([mp,spell],{...low,rules:{reserveMP:true,spirit:spell.magic}}).item,12);
  const miss = pick([{...mp,name:"气力回复药（活动）"},spell],{...low,rules:{reserveMP:true,spirit:spell.magic}});
  assert.equal(miss.kind, "attack");
  assert.match(miss.tacticFallback[0], /施法需要 20 气.*气力回复药或阿布的水/);
  assert.equal(pick([{...mp,name:"阿布的水"}],low).item,12);
  const fallen = {party:[f(0),f(5,0)]};
  assert.equal(pick([item(9,"revive","纪念物"),item(15,"revive","复活药(300)")],fallen).item,15);
});

test("STW #130 pinned spirit, reselect treatment targets and search equipment slots 0–4 for revival, including gaps", () => {
  const spells = [spell,{...spell,slot:3}];
  const rules = {spirit:spell.magic, spiritSlot:4};
  assert.equal(fight({inv:spells,rules}).item,3);
  assert.equal(fight({inv:[spell],rules}).kind,"attack");
  const targets = stwDefaults().targets;
  targets.hpSpirit.self=false;
  assert.deepEqual(fight({inv:spells,party:[f(0,20),f(5,20)],rules:{...rules,targets}}).target,5);
  const party=[f(0),f(5,0)];
  const revive={...spell,slot:4,magicFunc:"MAGIC_Ressurect",magic:"复活"};
  const fieldOnly={...revive,slot:1,magicField:2};
  assert.equal(fight({inv:[fieldOnly,{...revive,slot:5}],party}).kind,"attack");
  assert.equal(fight({inv:[fieldOnly,revive],party}).item,4);
  const costly = {...revive,slot:0,magicMp:60};
  assert.equal(fight({inv:[revive,costly,item(13,"mp")],party}).item,13);
});

test("STW #189 and #131 run before STW catch and ignore legacy capture, and never consume on preview", () => {
  const assist={wild:true,hunt:{names:["12"],level:1},timed:{exp:"ok"},stwRetreat:{state:{},lock:["甲"],avoid:[]}};
  const opts={settings:{capture:true},assist,party:[f(0),f(5),f(12,10,{level:1})],
    capturePlace:true,captureSpace:true,inv:[{...item(9,"fruit"),guard:"ok"}]};
  assert.equal(fight(opts).kind,"item");
  assert.equal(fight(opts).kind,"item");
  assert.equal(fight({...opts,inv:[]}).kind,"escape");
  delete assist.hunt;
  assert.equal(fight(opts).kind,"item");
});

test("STW #1095 requires revival in the name or comment and a real revival effect", () => {
  const party = [f(0), f(5, 0)];
  const wrong = { ...spell, slot: 0, magic: "复活纪念" };
  const hidden = { ...spell, slot: 1, magicFunc: "MAGIC_Ressurect" };
  const described = { ...spell, slot: 3, magicFunc: "MAGIC_ResAndDef", magicMemo: "使倒地者复活" };
  const later = { ...hidden, slot: 4, magic: "复活精灵" };
  const pick = (...inv) => fight({ party, inv });
  assert.equal(pick(wrong, hidden).kind, "attack");
  const cmd = pick(later, wrong, hidden, described);
  assert.deepEqual([cmd.kind, cmd.item, cmd.target], ["magic", 3, 5]);
  const costly = { ...described, magicMp: 51 };
  assert.equal(pick(later, costly).kind, "attack");
  assert.equal(pick(later, costly, item(9, "mp")).item, 9);
});

test("STW #1102 uses the first available matching skill slot, never the snapshot order", () => {
  const skills = Object.freeze([{ ...water, slot: 5 }, rescue, { ...water, slot: 1, field: 2 }, water, base]);
  const result = fight({ skills, rules: { petHeal: 602 } });
  assert.deepEqual(result.pet, [3, 20]);
  assert.equal(skills[0].slot, 5);
});

test("STW #1092 a self-only medicine cannot heal a pet and does not mask a later usable dose", () => {
  const own = { ...item(9, "hp"), target: 0 };
  assert.equal(fight({ inv: [own] }).item, 9);
  delete own.target;
  assert.equal(fight({ inv: [own] }).item, 9);
  const party = [f(0), f(5, 20)];
  assert.equal(fight({ party, inv: [own] }).kind, "attack");
  const result = fight({ party, inv: [own, item(23, "hp")] });
  assert.deepEqual([result.item, result.target], [23, 5]);
});

test("STW #133 spell rotation uses free slots and rechecks the chosen enemy before weakening", () => {
  const hero = f(0), first = f(12,91,{name:"虎",maxHp:200}), second = f(17,91,{name:"虎",maxHp:200});
  const hit = {...spell,slot:0,magic:"落石",magicFunc:"MAGIC_AttMagic",magicTarget:9};
  const hunt = {names:["虎","狼"], player:"spirit",spell:{slot:0,name:"落石"},hp:45,pet:"guard"};
  const opts = {party:[hero,second,f(10,99,{name:"虎",captureDenied:true}),first,f(11,0,{name:"虎"})],
    capturePlace:true,captureSpace:true,assist:{wild:true,hunt},inv:[hit],freePetSlots:3};
  const pick = () => { const x=fight(opts); return [x.kind,x.target,x.huntIndex]; };
  assert.deepEqual(pick(),["magic",12,1]);
  assert.deepEqual(pick(),["magic",12,1]); // previews cannot advance
  assert.equal(hunt.spellIndex,undefined);
  hunt.spellIndex=1;
  assert.deepEqual(pick(),["magic",17,2]);
  second.hp=90;
  assert.deepEqual(pick(),["capture",17,2]);
  hunt.spellIndex=2;
  assert.deepEqual(pick(),["capture",17,3]); // missing third match uses last
  hunt.spellIndex=3;
  assert.deepEqual(pick(),["magic",12,1]);
  hunt.spellIndex=1;
  opts.freePetSlots=1;
  assert.deepEqual(pick(),["magic",12,1]);
  opts.freePetSlots=3;
  first.hp=90;
  assert.deepEqual(pick(),["capture",12,undefined]);
  first.hp=91;
  second.name="狼";
  assert.deepEqual(pick(),["magic",12,2]); // web list priority
  hunt.bySlot=true;
  assert.deepEqual(pick(),["capture",17,2]);
  hero.hp=20;
  opts.inv.push(item(9,"hp"));
  assert.deepEqual(pick(),["item",0,undefined]);
  hero.hp=100;
  hero.mp=0;
  assert.deepEqual(pick(),["capture",12,undefined]);
  hero.mp=50;
  hunt.player="attack";
  assert.deepEqual(pick(),["attack",12,undefined]);
  hunt.player="direct";
  assert.deepEqual(pick(),["capture",12,undefined]);
});

test("STW #130 safe opener still precedes supply and #133, without authorizing a weakening attack", () => {
  const guard = {id: 2, slot: 1, target: 0, name: "防御"};
  const mercy = {slot: 2, func: "PETSKILL_ShowMercy", name: "手下留情"};
  const hunt = {names:["虎"], level:1, player:"soften", pet:"mercy", hp:45, miss:true};
  const opts = {party:[f(0,40),f(5),f(11,90,{name:"虎",level:1})],
    capturePlace:true, captureSpace:true, assist:{wild:true,hunt}, skills:[base,guard,mercy],
    inv:[item(9,"hp"), spell]};
  function pick(first, more={}) {
    const cmd = fight({...opts,settings:{first},...more});
    return [cmd.kind,cmd.target,...cmd.pet];
  }
  const defend = {kind:"guard"};
  const heal = {kind:"magic",name:spell.magic,target:"self"};
  assert.deepEqual(pick(defend),["guard",-1,1,5]);
  assert.deepEqual(pick(heal),["magic",0,1,5]);
  assert.deepEqual(pick({...heal,target:"enemy"}),["item",0,1,5]);
  assert.deepEqual(pick(heal,{inv:[{...spell,magicFunc:"MAGIC_AttMagic"},item(9,"hp")]}),["item",0,1,5]);
  assert.deepEqual(pick(defend,{rules:{firstCount:4}}),["item",0,1,5]);
  assert.deepEqual(pick(defend,{first:false}),["item",0,1,5]);
  assert.deepEqual(pick(defend,{first:false,inv:[]}),["guard",-1,2,11]);
  assert.deepEqual(pick({kind:"attack"},{inv:[]}),["guard",-1,2,11]);
  assert.deepEqual(pick(defend,{rules:{petHeal:573}, skills:[base,guard,mercy,{...rescue,slot:3}]}),
    ["guard",-1,3,0]);
});

test("STW #130 native full restoratives, invalid doses and stack binding", () => {
  const hp = {...item(9,"hp"), guard:"id",instance:"one",pile:2,flags:512};
  const mp = {...item(11,"mp"), guard:"id",instance:"two",pile:1};
  const low = {party:[f(0,40,{mp:19})]};
  for (const n of [undefined,0,-2]) {
    assert.equal(fight({...low,inv:[{...hp,battleRecoveryAmount:n},{...mp,battleRecoveryAmount:n}]}).kind,"attack");
  }
  assert.equal(fight({...low,inv:[{...mp,battleRecoveryAmount:-1}]}).kind,"attack");
  const full = {...hp,battleRecoveryAmount:-1};
  assert.equal(fight({inv:[full]}).doseGuard,"id:one:2");
  assert.equal(fight({...low,inv:[full,{...mp,battleRecoveryAmount:1}]}).doseGuard,"id:two:1");
  assert.equal(fight({inv:[{...full,instance:""}]}).kind,"attack");
  assert.equal(fight({inv:[{...full,slot:53}]}).doseGuard,"id:one:2");
  for (const slot of [8,24.5,54]) assert.equal(fight({inv:[{...full,slot}]}).kind,"attack");
});

test("130: a replacement reports its real command for missing opener and fallback skills", () => {
  const settings = { petFirst:{kind:"skill",name:"指定技"},petThen:{kind:"skill",name:"后续技"} };
  for (const [skills,command,label] of [
    [[],[-1,-1],"战宠无可用动作"],
    [[base],[0,19],"普攻"],
    [[{...base,id:10,name:"撕咬"}],[0,19],"撕咬"],
    [[{...rescue,slot:0}],[-1,-1],"首格救援，战宠跳过"],
    [[base,{...base,id:10,slot:2,name:"后续技"}],[2,19],"后续技"],
  ]) {
    const result=fight({settings,skills});
    assert.deepEqual(result.pet,command);
    assert.equal(result.petLabel,label);
    assert.ok(result.tacticFallback[0].endsWith(label));
  }
});

test("STW #2540 battle healing follows the server's effect and ordinary stock mark, not the memo", () => {
  // Same effect, one memo spelled out and one short. Whichever cell is first wins.
  const row = (slot, id, name, memo, more) => ({ slot, id, name, memo, field: 0, target: 1, usable: true, pile: 1,
    guard: "g" + id, instance: "i" + id, flags: 1536, battleRecovery: "hp", battleRecoveryAmount: 20, ...more });
  const short = [[12888, "小点心肉", "耐20回复(1体)"], [12896, "非常好吃的肉", "耐330回复(1体)"], [12897, "超级好吃的肉", "耐400回复(1体)"]];
  for (const [id, name, memo] of short) for (const slot of [9, 24, 53]) {
    const meat = row(slot, id, name, memo);
    const result = fight({ inv: [meat] });
    assert.deepEqual([result.kind, result.item, result.target, result.doseGuard], ["item", slot, 0, `g${id}:i${id}:1`]);
    assert.equal(fight({ inv: [{ ...meat, slot: 9 }, row(10, 1234, "小块肉", "耐久力20前后回复")] }).item, 9);
    assert.equal(fight({ inv: [row(9, 1234, "小块肉", "耐久力20前后回复"), { ...meat, slot: 10 }] }).item, 9);
    for (const [party, target] of [[[f(0), f(5, 40)], 5], [[f(0, 100, { rideHp: 10, rideMaxHp: 100 }), f(5)], 0]]) {
      const at = fight({ party, inv: [meat] });
      assert.deepEqual([at.kind, at.item, at.target], ["item", slot, target]);
    }
  }
  // Mixed meat is for 1375 only. A long memo, 256 or 1024 is no permission.
  const mixed = row(9, 12575, "坚硬的保存肉", "耐300回复(1体)", { flags: 1024 });
  for (const change of [{}, { flags: 0 }, { flags: undefined }, { flags: 1280 }, { memo: "耐久力300回复", flags: 1280 }]) {
    assert.equal(fight({ inv: [{ ...mixed, ...change }] }).kind, "attack");
  }
  const good = row(9, 12888, "小点心肉", "耐20回复(1体)");
  for (const change of [{ battleRecovery: undefined }, { battleRecoveryAmount: 0 }, { battleRecoveryAmount: undefined }, { instance: "" },
    { pile: 0 }, { usable: false }, { field: 2 }, { target: 3 }, { name: "阿布的水" }]) {
    assert.equal(fight({ inv: [{ ...good, ...change }] }).kind, "attack");
  }
  // The mark does not turn healing stock into MP stock.
  assert.equal(fight({ party: [f(0, 100, { mp: 0 })], inv: [good] }).kind, "attack");
});

test("STW #2540 every automatic dose needs the server's current mark and a full binding", () => {
  // The first and last bag cells hold two bottles that differ only in the mark
  // or the binding. The server refuses the first one, which costs the turn.
  const down = [f(0), f(5, 0)], low = [f(0, 100, { mp: 10 })];
  const lanes = {
    hp: { kind: "hp", name: "小块肉", ctx: {} },
    mp: { kind: "mp", name: "气力回复药", ctx: { party: low } },
    costMP: { kind: "mp", name: "气力回复药", memo: "药品", ctx: { party: low, rules: { reserveMP: true, spirit: spell.magic } }, more: [spell] },
    revive: { kind: "revive", name: "复活药(100)", ctx: { party: down } },
  };
  for (const [lane, { kind, name, memo, ctx, more = [] }] of Object.entries(lanes)) {
    const row = (slot, change) => ({ ...item(slot, kind, name), ...(memo ? { memo } : {}), ...change });
    const pick = (...inv) => {
      const got = fight({ ...ctx, inv: [...more, ...inv] });
      if (got.kind === "item") assert.equal(got.doseGuard, `g${got.item}:i${got.item}:1`, lane);
      else assert.equal(got.doseGuard, undefined, lane);
      return got.kind === "item" ? got.item : null;
    };
    assert.equal(pick(row(9)), 9, lane);
    assert.equal(pick(row(53)), 53, lane);
    assert.equal(pick(row(53), row(9)), 9, lane);
    const refused = { none: { flags: 0 }, absent: { flags: undefined }, disposal: { flags: 256 }, named: { flags: 1024 },
      both: { flags: 1280 }, guard: { guard: undefined }, instance: { instance: undefined }, unbound: { guard: "", instance: "" },
      pile: { pile: undefined }, spent: { pile: 0 }, level: { level: 11 }, field: { field: 2 }, target: { target: 3 } };
    for (const [why, change] of Object.entries(refused)) {
      assert.equal(pick(row(9, change)), null, lane + " only " + why);
      assert.equal(pick(row(9, change), row(53)), 53, lane + " then a good one, " + why);
    }
    assert.equal(pick(row(9, { level: 10 })), 9, lane);
    assert.equal(pick(row(9, { flags: 1792 })), 9, lane);
  }
});
