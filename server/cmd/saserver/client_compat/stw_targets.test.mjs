import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const { stwGate, stwEnemy, stwTarget } = await import(process.env.STONEAGE_ASSIST_MODULES
  ? pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "battle_recovery.js"))
  : "./battle_recovery.js");

const unit = (slot, hp = 100, fields = {}) =>
  ({ slot, name: String(slot), hp, maxHp: 100, gone: false, level: 1, ...fields });
const context = (me, ...rows) => ({ me, fighters: new Map(rows.map(x => [x.slot, x])) });

test("STW-04 to 07: alive count uses the strict upper band and valid fallen enemies raise the maximum", () => {
  for (const me of [0, 10]) {
    const other = 10 - me;
    const c = context(me, unit(me, 100, { level: 200 }), unit(other, 100, { level: 19 }),
      unit(other + 1), unit(other + 2, 100, { level: 70, gone: true }));
    assert.equal(stwGate(c, 3, 0), false);
    assert.equal(stwGate(c, 13, 0), true);
    assert.equal(stwGate(c, 2, 20), false);
    c.fighters.set(other + 3, unit(other + 3, 0, { level: 20 }));
    assert.equal(stwGate(c, 2, 20), true);
    assert.equal(stwGate(c, 2, 21), false);
    assert.equal(stwGate(c, 3, 20), false);
    c.fighters.set(other + 4, unit(other + 4));
    assert.equal(stwGate(c, 3, 20), true);
    assert.equal(stwGate(c, 13, 0), false);
  }
  assert.equal(stwGate(context(0), 11, 0), true);
  assert.equal(stwGate(context(0), 21, 0), false);
});

test("STW-08 and 12: absolute slot scan never substitutes a neighbor or the opposite side", () => {
  const c = context(10, unit(10, 20), unit(0, 40), unit(1, 10));
  assert.equal(stwTarget(c, { slots: [10, 1, 0] }, 50), 0);
  c.fighters.delete(0);
  assert.equal(stwTarget(c, { slots: [0] }, 50), -1);
  c.fighters.set(0, unit(0, 20, { gone: true }));
  assert.equal(stwTarget(c, { slots: [0] }, 101), -1);
  assert.equal(stwTarget(c, { slots: [0, 1] }, 101), 1);
  assert.equal(stwTarget(c, { slots: [], team: [] }, 101), -1);
  assert.equal(stwTarget(c, { any: true }, 50), 10);
});

test("STW-09 and 10: list order, battle-name prefix direction, duplicate names and current pet slot", () => {
  const player = { name: "丙", player: true };
  const c = context(10, unit(11, 31, { name: "丙甲" }), unit(12, 21, { name: "丁" }));
  assert.equal(stwTarget(c, { team: [player] }, 50), -1);
  c.fighters.set(11, unit(11, 40, { name: "丙" }));
  assert.equal(stwTarget(c, { team: [{ name: "丙甲", player: true }] }, 50), 11);
  assert.equal(stwTarget(c, { team: [{ name: "丁", player: true }, player] }, 50), 12);
  c.fighters.set(13, unit(13, 20, { name: "丙" }));
  assert.equal(stwTarget(c, { team: [player] }, 50), 11);
  c.fighters.get(11).hp = 100;
  assert.equal(stwTarget(c, { team: [player] }, 50), 13);
  c.fighters.get(11).gone = true;
  c.fighters.set(16, unit(16, 1));
  c.fighters.set(18, unit(18, 60));
  assert.equal(stwTarget(c, { team: [{ name: "丙", pet: true }] }, 50, 70), 18);
  assert.equal(stwTarget(c, { team: [{ name: "丙" }] }, 50, 70), -1);
});

test("STW-11 and 16: own fighter, active pet and attached mount resolve in priority order", () => {
  const c = context(2, unit(0, 1), unit(2, 45, { rideHp: 60, rideMaxHp: 100 }), unit(7, 65));
  const targets = { self: true, pet: true, any: true };
  assert.equal(stwTarget(c, targets, 50, 70), 2);
  c.fighters.get(2).hp = 100;
  assert.equal(stwTarget(c, targets, 50, 70), 7);
  c.fighters.get(7).gone = true;
  assert.equal(stwTarget(c, targets, 50, 70), 2);
  assert.equal(stwTarget(c, { self: true }, 50, 70), -1);
  assert.equal(stwTarget(c, { slots: [2] }, 50, 70), 2);
  c.fighters.get(2).rideHp = 70;
  assert.equal(stwTarget(c, targets, 50, 70), 0);
  assert.equal(stwTarget(c, { pet: true }, 50, 70), -1);
  c.fighters.set(7, unit(7, 65));
  assert.equal(stwTarget(c, { pet: true }, 50, 70), 7);
  assert.equal(stwTarget(c, { slots: [7] }, 50, 70), -1);
});

test("STW-14: ordinary healing is strict, revival needs zero HP and casting permits full health", () => {
  for (const hp of [0, 49, 50, 51, 100]) {
    const c = context(0, unit(0, hp));
    assert.equal(stwTarget(c, { self: true }, 50), hp === 49 ? 0 : -1);
    assert.equal(stwTarget(c, { self: true }, -1), hp === 0 ? 0 : -1);
    assert.equal(stwTarget(c, { self: true }, 101), hp > 0 ? 0 : -1);
  }
  const dead = context(0, unit(0), unit(5, 0));
  assert.equal(stwTarget(dead, { pet: true }, -1), 5);
  dead.fighters.get(5).gone = true;
  assert.equal(stwTarget(dead, { pet: true }, -1), -1);
});

test("STW 40EB20: position tables swap sides independently of map insertion order", () => {
  for (const me of [0, 10]) {
    const base = 10 - me;
    for (const [order, positions] of [
      ["default", [9, 7, 5, 6, 8, 4, 2, 0, 1, 3]],
      ["reverse", [8, 6, 5, 7, 9, 3, 1, 0, 2, 4]],
    ]) {
      const c = context(me, unit(me), ...Array.from({ length: 10 }, (_, i) => unit(base + i)));
      for (const i of positions) {
        assert.equal(stwEnemy(c, order), base + i);
        if (order === "default") assert.equal(stwTarget(c, { enemy: true }, 101), base + i);
        c.fighters.get(base + i).hp = 0;
      }
      assert.equal(stwEnemy(c, order), -1);
    }
  }
});

test("STW 40EB20: exact attack names fall back to live enemies and levels break ties by position", () => {
  const c = context(0, unit(0), unit(19, 60, { name: "甲", level: 20 }),
    unit(17, 90, { name: "乙", level: 20 }), unit(15, 80, { name: "丙", level: 12 }),
    unit(16, 0, { name: "丁", level: 100 }), unit(18, 1, { name: "戊", level: 1, gone: true }));
  assert.equal(stwEnemy(c, "default", ["乙甲"]), 19);
  assert.equal(stwEnemy(c, "default", ["戊", "丁", "丙", "甲"]), 15);
  assert.equal(stwEnemy(c, "default", ["乙"]), 17);
  assert.equal(stwEnemy(c, "high"), 19);
  assert.equal(stwEnemy(c, "low"), 15);
  assert.equal(stwTarget(c, { enemy: true }, 50), -1);
});

test("STW 40EB98: the first attack name alone can select the original ordering presets", () => {
  for (const me of [0, 10]) {
    const base = 10 - me;
    const c = context(me, unit(me),
      unit(base + 8, 80, {name: "甲", level: 18}),
      unit(base + 5, 50, {name: "乙", level: 60}),
      unit(base + 7, 30, {name: "丙", level: 60}),
      unit(base + 9, 10, {name: "丁", level: 45}),
      unit(base + 1, 30, {name: "戊", level: 2}),
      unit(base + 3, 0, {name: "己", level: 99}));
    for (const [line, offset] of [["位置从下往上", 8], ["等级从高到低", 7], ["等级从低到高", 1]]) {
      assert.equal(stwEnemy(c, "default", [line, "丁"]), base + offset);
      assert.equal(stwEnemy(c, "default", ["无", line, "乙"]), base + 5);
      assert.equal(stwEnemy(c, "default", [line + "甲", "乙"]), base + 5);
      assert.equal(stwEnemy(c, "reverse", [line]), base + 8);
    }
    // The #151 selector is independent of the attack list.
    assert.equal(stwTarget(c, {enemy:true}, 101), base + 9);
  }
});

test("STW 40DD76: enemy mount uses the pet line before the next body and is never revived", () => {
  for (const me of [0, 10]) {
    const base = 10 - me;
    const rider = unit(base + 9, 100, {rideHp:139, rideMaxHp:200});
    const next = unit(base + 7, 10);
    const c = context(me, unit(me), rider, next);
    assert.equal(stwTarget(c, {enemy:true}, 50, 70), rider.slot);
    rider.rideHp = 140;
    assert.equal(stwTarget(c, {enemy:true}, 50, 70), next.slot);
    rider.rideHp = 1;
    rider.gone = true;
    assert.equal(stwTarget(c, {enemy:true}, 50, 70), next.slot);
    rider.gone = false;
    next.hp = 0;
    assert.equal(stwTarget(c, {enemy:true}, -1, 70), next.slot);
    rider.hp = 0;
    assert.equal(stwTarget(c, {enemy:true}, 50, 70), -1);
  }
});

test("STW 40D9E2: revival uses the primary sentinel for deployed pets, including teammate pets", () => {
  const owner = unit(1, 100, {name:"甲",rideHp:1,rideMaxHp:100});
  const c = context(1, owner, unit(6, 40));
  for (const selection of [{pet:true}, {team:[{name:"甲",pet:true}]}, {slots:[1,6]}, {any:true}]) {
    c.fighters.get(6).hp = 40;
    assert.equal(stwTarget(c, selection, -1, 70), -1);
    c.fighters.get(6).hp = 0;
    assert.equal(stwTarget(c, selection, -1, 70), 6);
  }
});
