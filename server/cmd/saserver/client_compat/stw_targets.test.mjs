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
