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
