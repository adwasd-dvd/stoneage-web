import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const { ItemWindow } = await import(pathToFileURL(process.argv[2]));
const attack = { slot: 2, id: 664, field: 1, func: "PETSKILL_AttackCrazed" };
const repair = { slot: 3, id: 540, field: 2, func: "PETSKILL_Fixitem" };
const gear = { slot: 40, flags: 32 };
const material = { slot: 41, flags: 2 };
for (const skill of [undefined, repair, { ...repair, id: 664 }]) {
  const pet = { slot: 1, skills: [attack] };
  const sent = [];
  const items = new ItemWindow({ petList: () => [pet], petSkill: (...args) => sent.push(args) });
  items.item = n => [gear, material].find(it => it.slot === n);
  items.toggleMix(gear.slot, gear);
  assert.equal(items.mix.size, 0, "battle-only 664 enabled repair");
  if (!skill) continue;
  pet.skills.push(skill);
  items.toggleMix(gear.slot, gear);
  assert.equal(items.mix.get(gear.slot), 11);
  items.toggleMix(gear.slot, gear);
  assert.equal(items.mix.size, 0);
  items.toggleMix(gear.slot, gear);
  items.toggleMix(material.slot, material);
  assert.equal(items.startMix(pet, attack), false);
  assert.equal(items.startMix(pet, skill), true);
  for (let n = 0; n < 2000 && items.anim.state !== "wait"; n++) items.mixTick(items.anim);
  assert.deepEqual(sent, [[1, 3, "40|41"]]);
}
