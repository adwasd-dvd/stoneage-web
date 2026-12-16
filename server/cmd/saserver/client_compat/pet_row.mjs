import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const load = name => import(pathToFileURL(join(process.argv[2], name + ".js")));
const { BattleScreen } = await load("battle");
const { AiWindow } = await load("aisetting");
const { smartChoose } = await load("aismart");

for (const me of [0, 10]) {
  const b = Object.create(BattleScreen.prototype);
  const sent = [];
  let click, hover, boxes;
  b.host = {
    sendPet: (...args) => sent.push(args),
    ui: {
      mouse: { y: 0 }, texts: [], text() {}, window() {}, image() {}, hovered: () => false,
      clicked: key => key === click, hitBox: (x, y, w, h, key) => key === hover,
      box: x => boxes.push(x),
    },
  };
  b.me = me;
  b.mem = { petSkill: -1 };
  b.fighters = new Map(Array.from({length: 20}, (_, slot) => [slot, {
    f: {slot}, rect: [slot, 2, 3, 4], dead: slot % 5 === 2, gone: slot % 5 === 3, hidden: slot % 5 === 4,
  }]));
  for (const type of [8, 11]) {
    b.myPet = () => ({info: {skills: [{slot: 3, target: type}]}});
    b.countdown = () => {};
    b.deadline = 1000;
    b.petSent = false;
    b.chooseSkill(3, type);
    b.host.ui.mouse.rightClicked = true;
    b.petMenu(1);
    assert.ok(!b.petSelecting && b.petWnd && !sent.length);
    b.host.ui.mouse.rightClicked = false;
    for (let i = 0; i < 20; i++) {
      b.petSent = false;
      b.chooseSkill(3, type);
      boxes = [];
      hover = "mt-" + i;
      click = "";
      b.petTarget(type);
      assert.deepEqual(boxes, i % 5 < 2 ? [i + (i % 5 ? -1 : 1)] : []);
      click = hover;
      b.petTarget(type);
      assert.deepEqual(sent.splice(0), i % 5 < 2 ? [[3, [26,25,23,24][Math.floor(i / 5)]]] : []);
    }
    for (const [target, row] of [["self", me ? 24 : 25], ["owner", me ? 23 : 26], ["enemy", me ? 26 : 23]]) {
      const skill = { id: type === 8 ? 645 : 644, slot: 3, field: 1, func: "PETSKILL_Barrier", target: type, name: "row" };
      const options = new AiWindow({}).targetsFor({kind:"skill", name:"row"}, true, [skill]);
      assert.ok(options.includes(target));
      const plan = smartChoose({first: {kind: "guard"}, petFirst: {kind: "skill", name: "row", target}}, {
        me, first: true, inv: [], myAtk: 50, pet: { name: "pet", atk: 50, skills: [skill] },
        fighters: new Map([me, me + 5, 10 - me].map(slot => [slot, {slot, hp: 100, maxHp: 100, level: 1, name: "test"}])),
        mem: {get: (_k, v) => v, threat: (_k, v) => v},
      });
      assert.deepEqual(plan.pet, [3, row]);
    }
  }
  b.petSent = false;
  b.chooseSkill(1, 1);
  click = "pt-10";
  b.petTarget(1);
  assert.deepEqual(sent, [[1,10]]);
}

for (const me of [0,10]) {
  for (const [target, to] of [[2, me ? 21 : 20], [3, me ? 20 : 21], [4,22]]) {
    const b = Object.create(BattleScreen.prototype);
    const sent = [];
    let click = "";
    b.host = {
      sendPet: (...args) => sent.push(args),
      ui: { mouse:{y:0}, texts:[], text(){}, window(){}, image(){}, hovered:()=>false,
        clicked: key => key === click, hitBox: () => false },
    };
    b.fighters = new Map([0,5,10,15].map(slot=>[slot,{f:{slot},rect:[slot,1,2,3]}]));
    b.me = me;
    b.mem = {petSkill: -1};
    b.deadline = 1000;
    b.countdown = () => {};
    b.myPet = () => ({info:{skills:[{slot:2,func:"PETSKILL_Combined",target}]}});
    b.chooseSkill(2,target);
    if (target !== 4) {
      click = to === 20 ? "mt-15" : "mt-5";
      b.petMenu(1);
      assert.deepEqual(sent, []);
    }
    click = to === 20 ? "mt-5" : "mt-15";
    b.petMenu(2);
    assert.deepEqual(sent, [[2,to]]);
  }
}
