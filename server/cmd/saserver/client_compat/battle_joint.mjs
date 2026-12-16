// A multi-fighter combo (events sharing "joint") plays like the original
// ATT_SYNCHRONOUS on a real BattleScreen driven by its own frame clock: every
// member is at the target before the first strike lands, a non-final strike
// only freezes the target, each member walks home after its own swing, and
// the final strike lands the summed damage, also when the last member is not
// on screen. A member knocked down by a reflected strike finishes its own
// knockback and fall instead of walking. Both the H5 build and the patched
// v0.2.3 client run this.
import assert from "node:assert/strict";
import { play } from "./battle_play.mjs";

const joint = { kind: "attack", target: 10, guardian: -1, result: "normal", skill: "合击", joint: 1 };
{
  const { hits, popups, at, home } = play([
    { ...joint, actor: 0, damage: 5, hp: 100 },
    { ...joint, actor: 5, damage: 6, hp: 89 },
    { actor: 1, kind: "attack", target: 10, guardian: -1, result: "normal", damage: 3, hp: 86 },
  ]);
  const [first, last] = hits.filter((h) => h.final !== undefined && (h.actor === null || h.actor === 5));
  assert.ok(first && !first.final && first.near[0] && first.near[5], "everyone stands at the target before the first strike lands");
  assert.ok(first.hp === 100 && !first.knocked, "a non-final strike only freezes the target");
  assert.ok(last && last.final && last.hp === 89, "the final strike lands the summed damage");
  assert.ok(!last.near[0], "the first member walks home after its own swing, before the final strike");
  assert.ok(popups.some((p) => p.slot === 10 && p.text === "5") && popups.some((p) => p.slot === 10 && p.text === "11"),
    `the first strike shows its own damage and the final one the sum: ${JSON.stringify(popups)}`);
  for (const slot of [0, 1, 5, 10]) assert.ok(home(at(slot)) && !at(slot).dead, `fighter ${slot} is home and standing`);
}
{
  // The last member is not on this screen: the last one present carries the sum.
  const { popups, at } = play([
    { ...joint, actor: 0, damage: 5, hp: 100 },
    { ...joint, actor: 7, damage: 6, hp: 89 },
  ]);
  assert.equal(at(10).hp, 89, "the summed damage still lands");
  assert.ok(popups.some((p) => p.slot === 10 && p.text === "11"), `the sum is shown: ${JSON.stringify(popups)}`);
}
{
  const { at, home } = play([
    { ...joint, actor: 0, damage: 5, hp: 100 },
    { ...joint, actor: 5, result: "reflect", damage: 150, hp: 95, actorHp: 0 },
  ]);
  const fallen = at(5);
  assert.ok(fallen.dead && !fallen.dying && fallen.deadAt > 0 && fallen.motion === null,
    `the reflected striker finishes its fall: dead=${fallen.dead} dying=${fallen.dying} deadAt=${fallen.deadAt}`);
  assert.ok(home(fallen), "the knockback carries the fallen striker home");
  assert.ok(home(at(0)) && !at(0).dead && at(10).hp === 95, "the other member walks home and the sum lands");
}
