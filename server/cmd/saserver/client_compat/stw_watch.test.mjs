import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
const { FieldAssist, stwWatchReasons, stwWatchTick, stwStatsTurn, startStwStats, settleStwStats, formatStwStats } =
  await import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));

function example() {
  const details = { party: [{ name:"甲" }, { name:"乙" }], status: { level:30, hp:40, maxHp:50, charm:90, mp:20 },
    inventory: { gold: 300, items: [{slot:9, id:1, pile:2, name:"药", battleRecovery:"hp"}] },
    pets:{ ride:1, battle:0, pets:[{slot:0, level:20, loyalty:50}, {slot:1, level:15, loyalty:90}] } };
  const state = { status:details.status, field:{ floor:1, self:{} } };
  const commands = [], sounds = [];
  const a = new FieldAssist(null, { state:()=>state, details:()=>details, controlTask:c=>commands.push(c),
    alertSound:()=>sounds.push(1), takeMovement:()=>{} });
  a.key = "甲";
  a.policy.watch = { enabled:true, action:"pause", sound:true, resume:true, members:2 };
  a.run = { mode:"train", hp:30, floor:1, mapSequence:a.mapSequence, steps:[], cursor:0, paused:false };
  a.tick = () => {};
  return { a, details, state, commands, sounds };
}

test("STW 135 independent limits, distinct mount, actual bag pages, simultaneous warnings", () => {
  const { details } = example();
  const cfg = { level:30, hp:true, mp:true, noPet:true, lowMP:20, need:"药", until:"药",
    petLoyalty:60, rideLoyalty:60, rideLevel:19, gold:300, poor:300, free:44, members:2, left:true };
  assert.deepEqual(stwWatchReasons(cfg, details, {joined:true}), ["mp","until","gold","level","petLoyalty"]);
  details.inventory.items = Array.from({length:45},(_,i)=>({slot:9+i}));
  details.inventory.items.push({slot:1,damage:"0%"});
  assert.deepEqual(stwWatchReasons({broken:true,free:1}, details, {}), ["broken","free"]);
});

test("STW 135 debounce, sound once, practice resume only for a pause we own", () => {
  const { a, details, sounds, state } = example();
  a.policy.watch.wait = 1;
  details.party.pop();
  assert.equal(stwWatchTick(a, 0), false);
  assert.equal(stwWatchTick(a, 1000), true);
  assert.ok(a.run.paused);
  assert.equal(sounds.length,1);
  a.resume(1700);
  assert.ok(a.run.paused);
  details.party.push({});
  state.battle = {};
  stwWatchTick(a,2100);
  assert.ok(a.run.paused);
  state.battle = null;
  stwWatchTick(a,2500);
  assert.equal(a.run.paused,false);
  a.pause();
  details.party.pop();
  stwWatchTick(a,2900);
  stwWatchTick(a,4000);
  details.party.push({});
  stwWatchTick(a,5000);
  assert.ok(a.run.paused);
});

test("STW 135 never auto-confirms a server task, never resends or crosses characters", () => {
  const { a, details, commands } = example();
  a.run = null;
  a.serverTask = { state:"running", id:"quest" };
  details.party = [];
  stwWatchTick(a,0);
  stwWatchTick(a,500);
  a.serverTask = { state:"paused", id:"quest", ticket:"羽毛" };
  details.party = [{},{}];
  stwWatchTick(a,1000);
  assert.deepEqual(commands,[{action:"pause"}]);
  a.character("乙");
  assert.equal(a.stwWatchText,"");
  assert.equal(a.stwWatch,null);
});

test("STW 135 time alarms use local wall time independently from battle timeout", () => {
  const { a, state } = example();
  Object.assign(a.policy.watch,{at:"10:00", battle:1, action:"notice"});
  a.stwBattleAt = 0;
  state.battle = {};
  stwWatchTick(a,0,false,new Date(2026,0,1,9,59));
  stwWatchTick(a,60000,false,new Date(2026,0,1,10,0));
  assert.match(a.stwWatchText,/单场战斗.*本地时间/);
  assert.equal(a.run.paused,false);
});

test("only signed-off round deltas and captures by self enter the receipt, only once", () => {
  const { a, details } = example();
  startStwStats(a,{fighters:[{mp:33}]},true,0);
  details.inventory.items[0].slot=24;
  stwStatsTurn(a,[{kind:"capture",actor:1,ok:true}],0,{mp:33});
  details.inventory.items[0].pile=1;
  details.inventory.gold+=30;
  stwStatsTurn(a,[{kind:"capture",actor:0,ok:true}],0,{mp:30});
  for(let i=0;i<2;i++) settleStwStats(a,{seq:1,result:"win"},60000);
  assert.match(formatStwStats(a.stwStats.current), /药品 1 · 气力 3[\s\S]*石币净变动 \+30 · 抓宠 1 \/ 1/);
});

test("STW #135 keeps 45-slot inventory conditions distinct from #130 battle stock", () => {
  const cfg = { mp: true, hp: true, revive: true, battleMP: true, battleCostMP: true, battleHP: true, battleRevive: true };
  const missing = ["battleMP", "battleCostMP", "battleHP", "battleRevive"];
  const check = items => stwWatchReasons(cfg, { inventory: { items } }, {});
  assert.deepEqual(check(undefined), []);
  assert.deepEqual(check([]), ["mp", "hp", "revive", ...missing]);
  const hp = { slot: 23, battleRecovery: "hp", target: 1, memo: "耐久力回复" };
  const mp = { slot: 9, battleRecovery: "mp", target: 0, name: "气力回复药", memo: "气力回复" };
  const revive = { slot: 10, battleRecovery: "revive", name: "复活药（小）", target: 101 };
  assert.deepEqual(check([{ slot: 9, fieldHPKey: "hp" }, { slot: 11, fieldMPKey: "mp" }, { ...revive, slot: 53 }]), missing);
  assert.deepEqual(check([hp, mp, revive]), []);
  for (const diff of [{ slot: 24 }, { field: 2 }, { pile: 0 }, { usable: false }, { target: 3 }, { name: "阿布的水" }, { memo: "" }]) {
    assert.deepEqual(check([{ ...hp, ...diff }, mp, revive]), ["battleHP"]);
  }
  assert.deepEqual(check([hp, mp, { ...revive, target: 1 }]), ["battleRevive"]);
  assert.deepEqual(check([hp, mp, { ...revive, name: "纪念品" }]), ["battleRevive"]);
  assert.deepEqual(check([hp, { ...mp, name: "气力回复药（小）" }, revive]), ["battleCostMP"]);
  assert.deepEqual(check([hp, { ...mp, memo: "" }, revive]), ["battleMP"]);
  assert.deepEqual(check([hp, { ...mp, name: "阿布的水", memo: "" }, revive]), []);
});

test("STW #135 an opted-in battle supply pause clears only after restocking the first page", () => {
  const { a, details } = example();
  const stock = details.inventory.items[0];
  Object.assign(stock, { slot: 24, memo: "耐久力回复", target: 1 });
  Object.assign(a.policy.watch, { hp: true });
  assert.equal(stwWatchTick(a, 0), false);
  a.policy.watch.battleHP = true;
  assert.equal(stwWatchTick(a, 300), true);
  assert.match(a.stwWatchText, /战内缺补血药/);
  assert.equal(a.run.paused, true);
  stock.slot = 23;
  assert.equal(stwWatchTick(a, 600), false);
  assert.equal(a.run.paused, false);
});
