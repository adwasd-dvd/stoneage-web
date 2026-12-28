// One fighter strikes two others in turn, near them: the loop of attackSteps the
// profession patch adds a walk to. Whether a client got that patch or not, the
// turn must queue and play, and nothing in it may read what is not declared.
import assert from "node:assert/strict";
import { fighter, play } from "./battle_play.mjs";

const strike = { kind: "attack", actor: 10, guardian: -1, result: "normal", skill: "", att: "", name: "", actorHp: 100, petDamage: 0, rideHp: 0, mpDamage: 0,
  joint: 0, shoot: 0, fly: 0, status: 0, effect: 0, dead: false, fall: false, guarded: false };
const { popups, at } = play([{ ...strike, target: 0, damage: 17, hp: 83, combo: true }, { ...strike, target: 5, damage: 13, hp: 87 }], [0, 5, 10].map(fighter));
assert.deepEqual(popups, [{ slot: 0, text: "17" }, { slot: 5, text: "13" }]);
assert.deepEqual([at(0).hp, at(5).hp], [83, 87]);
