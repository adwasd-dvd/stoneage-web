import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: () => ({ width: 24 }) }) }) };
const load = name => import(pathToFileURL(join(process.argv[2], name + ".js")));
const { BattleScreen } = await load("battle");
const { smartChoose } = await load("aismart");

for (const id of [623, 706]) {
  const b = Object.create(BattleScreen.prototype);
  const skill = { id, name: "浴血狂袭", slot: 1, func: "PETSKILL_DamageToHp2", field: 1, target: 6 };
  const other = { ...skill, slot: 0, name: "其他技能" };
  const info = { name: "pet", slot: 2, maxSkill: 2, hp: 10, maxHp: 100, skills: [other, skill] };
  const fighter = { f: { maxHp: 101 } };
  b.me = 0;
  b.fighters = new Map([[5, fighter]]);
  b.host = {
    pets: () => ({ battle: 2, pets: [info] }),
    ui: { image() {}, hovered: () => false, text: (...args) => args[4] === "pw-1" },
  };
  for (const [hp, usable] of [[50, true], [51, false], [49, true]]) {
    fighter.hp = hp;
    b.mem = { petSkill: 1 };
    const pet = b.myPet();
    b.openPetMenu(1, pet);
    assert.equal(b.petSelecting, usable);
    assert.equal(b.petSkill, usable ? 1 : -1);
    let selected;
    b.chooseSkill = (...args) => { selected = args; };
    b.petWindow(pet.info);
    assert.deepEqual(selected, usable ? [1, 6] : undefined);
    assert.equal(pet.info.skills[0].field, 1);
    assert.equal(skill.field, 1);
    assert.equal(skill.target, 6);
    const plan = smartChoose({ first: { kind: "guard" }, petFirst: { kind: "skill", name: skill.name, target: "enemy" } }, {
      me: 0, first: true, inv: [], myAtk: 50, pet: pet.info,
      fighters: new Map([0, 5, 10].map(slot => [slot, { slot, hp: slot === 5 ? hp : 100, maxHp: 101, level: 1, name: "test" }])),
      mem: { get: (_k, v) => v, threat: (_k, v) => v },
    });
    assert.equal(plan.pet?.[0] === 1, usable);
  }
}
