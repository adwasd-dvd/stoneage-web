import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const load = name => import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, name + ".js")));
const { smartChoose } = await load("aismart");
const { stwDefaults } = await load("assist");
const cases = JSON.parse(readFileSync(new URL("../../../internal/world/testdata/stw_training.json", import.meta.url)));

test("default STW recovery matches resident training item and recipient", () => {
  const unit = (slot, hp = 1000) => ({ slot, hp, maxHp: 1000 });
  for (const c of cases) {
    const me = { ...unit(0, c.hp), mp: c.mp, maxMp: 100, rideHp: c.ride, rideMaxHp: 1000 };
    const fighters = new Map([[0, me], [5, unit(5, c.pet)], [15, unit(15)]]);
    const inv = ["耐久力100", "耐久力200", "气力60"].map((text, i) => ({
      slot: c.first + i, target: 1, field: 0, name: i === 2 ? "气力回复药" : "耐久力回复药",
      memo: text + "前后回复", battleRecovery: i === 2 ? "mp" : "hp",
      guard: "g" + i, instance: "i" + i, pile: 1, flags: 512, battleRecoveryAmount: [100, 200, 60][i],
    }));
    const cmd = smartChoose({}, { stw: stwDefaults(), me: 0, first: true, fighters, inv });
    assert.deepEqual(cmd.kind === "item" ? [cmd.item, cmd.target] : [-1, -1], [c.slot, c.target], c.name);
  }
});
