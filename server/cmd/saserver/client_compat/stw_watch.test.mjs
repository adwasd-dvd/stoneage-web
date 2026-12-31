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
  a.policy.watch.left = true;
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
  const live = { guard: "g", instance: "i", pile: 1, flags: 512, battleRecoveryAmount: 40 };
  const hp = { ...live, slot: 23, battleRecovery: "hp", target: 1, memo: "耐久力回复" };
  const mp = { ...live, slot: 9, battleRecovery: "mp", target: 0, name: "气力回复药", memo: "气力回复" };
  const revive = { ...live, slot: 10, battleRecovery: "revive", name: "复活药（小）", target: 101 };
  assert.deepEqual(check([{ slot: 9, fieldHPKey: "hp" }, { slot: 11, fieldMPKey: "mp" }, { ...revive, slot: 53 }]), ["battleMP","battleCostMP","battleHP"]);
  assert.deepEqual(check([hp, mp, revive]), []);
  for (const slot of [24,38,39,53]) assert.deepEqual(check([{ ...hp, slot }, mp, revive]), []);
  assert.deepEqual(check([{ ...hp, slot:54 }, mp, revive]), ["hp","battleHP"]);
  for (const diff of [{ field: 2 }, { pile: 0 }, { usable: false }, { target: 3 }, { name: "阿布的水" }, { memo: "", guard: "" }]) {
    assert.deepEqual(check([{ ...hp, ...diff }, mp, revive]), ["battleHP"]);
  }
  assert.deepEqual(check([hp, mp, { ...revive, target: 1 }]), ["battleRevive"]);
  assert.deepEqual(check([hp, mp, { ...revive, name: "纪念品" }]), ["battleRevive"]);
  assert.deepEqual(check([hp, { ...mp, name: "气力回复药（小）" }, revive]), ["battleCostMP"]);
  assert.deepEqual(check([hp, { ...mp, memo: "" }, revive]), ["battleMP"]);
  assert.deepEqual(check([hp, { ...mp, name: "阿布的水", memo: "" }, revive]), []);
});

test("STW #135 counts healing stock by effect and battle stock by the ordinary mark", () => {
  const check = row => stwWatchReasons({ stockHP: true, hp: true, battleHP: true }, { inventory: { items: [row] } }, {});
  const row = { slot: 53, name: "小点心肉", memo: "耐20回复(1体)", field: 0, target: 1, usable: true, pile: 1, guard: "g", instance: "i",
    flags: 1536, fieldHPKey: "hp", battleRecovery: "hp", battleRecoveryAmount: 20 };
  assert.deepEqual(check(row), []);
  // Owned, but only for the meat the player names in 1375.
  assert.deepEqual(check({ ...row, name: "坚硬的保存肉", flags: 1024 }), ["battleHP"]);
  assert.deepEqual(check({ ...row, flags: 256 }), ["battleHP"]);
  // Words without an effect are not stock.
  assert.deepEqual(check({ ...row, memo: "耐久力20回复", fieldHPKey: undefined, battleRecovery: undefined }), ["stockHP", "hp", "battleHP"]);
});

test("STW #135 an opted-in battle supply pause clears when the last slot gains a usable dose", () => {
  const { a, details } = example();
  const stock = details.inventory.items[0];
  Object.assign(stock, { slot: 24, field: 2, memo: "耐久力回复", target: 1, guard: "g", instance: "i", flags: 512, battleRecoveryAmount: 40 });
  Object.assign(a.policy.watch, { hp: true });
  assert.equal(stwWatchTick(a, 0), false);
  a.policy.watch.battleHP = true;
  assert.equal(stwWatchTick(a, 300), true);
  assert.match(a.stwWatchText, /战内缺补血药/);
  assert.equal(a.run.paused, true);
  Object.assign(stock, {slot:53, field:1});
  assert.equal(stwWatchTick(a, 600), false);
  assert.equal(a.run.paused, false);
});

test("STW #135 counts slots by name or memo on all three pages and gates fruit by timed use", () => {
  const cfg = { stockMP:true, stockHP:true, stockRevive:true, stockFruit:true, keyword:"蓝", matches:2 };
  const items = [
    { slot:9, pile:50, name:"蓝色阿布的水", memo:"耐久力 蓝" },
    { slot:10, name:"蓝色复活药", pile:0 },
    { slot:11, name:"陈年智慧之果" },
    { slot:54, name:"复活药（小）", memo:"耐久力 蓝", fieldHPKey:"hp" },
  ];
  const check = useFruit => stwWatchReasons(cfg,{inventory:{items}},{useFruit});
  assert.deepEqual(check(false), ["stockHP","stockRevive"]);
  assert.deepEqual(check(true), ["stockHP","stockRevive","stockFruit"]);
  items[2].name = "聪明的豆子（小）";
  items[3].slot = 53;
  assert.deepEqual(check(true), ["matches"]);
  items[3].slot = 24;
  assert.deepEqual(check(true), ["matches"]);
  items[0] = { slot:9, memo:"气力部分回复", usable:false };
  assert.deepEqual(check(true), []);
});

test("STW #135 low MP gates a missing-bottle pause but #1567 waits for stock to return", () => {
  const { a, details } = example();
  Object.assign(a.policy.watch, { stockMP:true, stockBelow:20 });
  assert.equal(stwWatchTick(a,0),false);
  details.status.mp = 19;
  assert.equal(stwWatchTick(a,300),true);
  details.status.mp = 100;
  assert.equal(stwWatchTick(a,600),true);
  const inv = details.inventory;
  delete details.inventory;
  stwWatchTick(a,900);
  assert.equal(a.run.paused,true);
  details.inventory = inv;
  inv.items.push({slot:23, name:"阿布的水"});
  stwWatchTick(a,1200);
  assert.equal(a.run.paused,false);
});

test("STW #135 independent equipment warning and #131 unequip with a full web bag", () => {
  const items = Array.from({length:45}, (_,i) => ({slot:i+9}));
  const hand = {slot:8, damage:"10%"};
  items.push({slot:1, damage:"1%"}, {slot:2, damage:"不会损坏"}, hand);
  const cfg = {wearFull:true, gear8:true, gear2:true, durability:10};
  const check = wear => stwWatchReasons(cfg,{inventory:{items}},{wear});
  assert.deepEqual(check(),[]);
  hand.damage = "9%";
  assert.deepEqual(check(),["durability"]);
  const wear = {wearMask:2, wear:2};
  assert.deepEqual(check(wear),["wearFull","durability"]);
  items[44].slot = 54;
  assert.deepEqual(check(wear),["durability"]);
});

test("STW #135 team and full pet checks wait for the field, #1567 waits for a real roster", () => {
  const { a, details } = example();
  details.pets.pets.push({slot:2},{slot:3},{slot:4});
  details.party = [null,null];
  const cfg = {members:2, left:true, full:true};
  assert.deepEqual(stwWatchReasons(cfg,details,{inBattle:true}),[]);
  assert.deepEqual(stwWatchReasons(cfg,details,{}),["full","left"]);
  assert.equal(stwWatchTick(a,0),false);
  details.party = [{}];
  assert.equal(stwWatchTick(a,300),true);
  details.party = [];
  assert.equal(stwWatchTick(a,600),true);
  details.party = [{},{}];
  stwWatchTick(a,900);
  assert.equal(a.run.paused,false);
  a.policy.watch.petLoyalty = 60;
  assert.equal(stwWatchTick(a,1200),true);
  details.pets.battle = -1;
  assert.equal(stwWatchTick(a,1500),true);
  details.pets.battle = 0;
  details.pets.pets[0].loyalty = 60;
  stwWatchTick(a,1800);
  assert.equal(a.run.paused,false);
});

test("STW #1054 continuous field timeout resets after quick battles and never auto-resumes", () => {
  const { a, state } = example();
  a.policy.watch.field = 1;
  stwWatchTick(a,0);
  a.stwBattleAt = 29900;
  assert.equal(stwWatchTick(a,30000),false);
  assert.equal(stwWatchTick(a,89999),false);
  assert.equal(stwWatchTick(a,90000,true),true);
  state.battle = {};
  stwWatchTick(a,90500);
  state.battle = null;
  stwWatchTick(a,91000);
  assert.equal(a.run.paused,true);
});

test("STW field timeout does not inherit idle time from before a training run", () => {
  const {a} = example(), run = a.run;
  a.run = null;
  a.policy.watch.field = 1;
  stwWatchTick(a,0);
  stwWatchTick(a,60000);
  a.run = run;
  assert.equal(stwWatchTick(a,61000,true),false);
  assert.equal(stwWatchTick(a,120999),false);
  assert.equal(run.paused,false);
  assert.equal(stwWatchTick(a,121000,true),true);
});

function shortage(authorized = true) {
  const data = example();
  const { a, state, details } = data;
  const sent = [];
  a.host.sendNearby = text => { sent.push(text); return true; };
  a.requested = a.entered = true;
  state.field.self.id = 7;
  details.party.pop();
  if (authorized) a.stwPauseSpeech = {
    cfg:a.policy.watch, key:a.key, self:7, floor:1, sequence:a.mapSequence, text:"请归队", run:a.run,
  };
  return { ...data, sent };
}

test("STW #135-1274 one explicit permit, four seconds from the owned pause, never a repeated message", () => {
  for (const permit of [true,false]) {
    const { a, sent } = shortage(permit);
    a.policy.watch.wait = 1;
    stwWatchTick(a,0);
    assert.equal(a.run.paused,false);
    stwWatchTick(a,1000);
    assert.equal(a.run.paused,true);
    stwWatchTick(a,4999);
    assert.deepEqual(sent,[]);
    stwWatchTick(a,5000,true);
    stwWatchTick(a,9000);
    assert.deepEqual(sent,permit ? ["请归队"] : []);
    assert.ok(!a.stwPauseSpeech);
  }
});

test("STW #135-1274 recovery, missing data, changed owner, other chat, blocked and delayed ticks cancel speech", () => {
  for (const invalidate of [
    ({details}) => details.party.push({}),
    ({details}) => details.party = [],
    ({details}) => details.inventory = null,
    ({state}) => state.battle = {},
    ({state}) => state.blocked = true,
    ({state}) => state.field.self.id++,
    ({a}) => a.mapSequence++,
    ({a}) => a.teamSession = {speech:{job:{}}},
    ({a}) => a.run = null,
    ({a}) => a.policy.watch.enabled = false,
    ({a}) => a.stwPauseSpeech.due -= 1100,
  ]) {
    const data = shortage();
    stwWatchTick(data.a,0);
    invalidate(data);
    stwWatchTick(data.a,4000);
    assert.ok(!data.a.stwPauseSpeech);
    assert.deepEqual(data.sent,[]);
  }
  const { a, sent } = shortage();
  a.pause();
  stwWatchTick(a,0);
  stwWatchTick(a,4000);
  assert.deepEqual(sent,[]);
});

test("STW #135-1560 only clears the local patrol anchor on the transition, not the persistent lock", () => {
  for (const enabled of [true,false]) {
    const { a } = shortage(false);
    a.policy.watch.cancelAnchor = enabled;
    a.policy.protectPoint = true;
    Object.assign(a.run,{anchor:[3,4], neighbor:[3,5], blockedSteps:2});
    stwWatchTick(a,0);
    assert.equal(a.policy.protectPoint,true);
    assert.deepEqual(a.run.anchor, enabled ? null : [3,4]);
    assert.deepEqual(a.run.neighbor, enabled ? null : [3,5]);
    assert.equal(a.run.blockedSteps, enabled ? 0 : 2);
    a.run.anchor = [5,6];
    stwWatchTick(a,500);
    assert.deepEqual(a.run.anchor,[5,6]);
  }
});

test("STW #135 a held dose the server refuses is stock, but not a usable one", () => {
  const cfg = { stockMP: true, stockHP: true, stockRevive: true, mp: true, hp: true, revive: true,
    battleMP: true, battleCostMP: true, battleHP: true, battleRevive: true };
  const check = (items, status) => stwWatchReasons(cfg, { inventory: { items }, status }, {});
  const live = { guard: "g", instance: "i", pile: 1, flags: 512, field: 0, target: 1, usable: true, battleRecoveryAmount: 40 };
  const rows = [{ ...live, slot: 9, name: "小块肉", memo: "耐久力40前后回复", battleRecovery: "hp", fieldHPKey: "hp" },
    { ...live, slot: 10, name: "气力回复药", memo: "气力60前后回复", battleRecovery: "mp", fieldMPKey: "mp" },
    { ...live, slot: 53, name: "复活药(100)", memo: "", field: 1, target: 101, battleRecovery: "revive", battleRecoveryAmount: undefined }];
  const unusable = ["battleMP", "battleCostMP", "battleHP", "battleRevive"];
  assert.deepEqual(check(rows), []);
  for (const change of [{ flags: 0 }, { flags: 1024 }, { guard: "" }, { instance: "" }]) {
    const held = rows.map(row => ({ ...row, ...change }));
    assert.deepEqual(check(held), unusable);
    assert.deepEqual(check([...held, ...rows.map((row, i) => ({ ...row, slot: 20 + i }))]), []);
  }
  // The level rule is the server's: a reborn player may use any of them.
  const high = rows.map(row => ({ ...row, level: 80 }));
  assert.deepEqual(check(high, { level: 79 }), unusable);
  assert.deepEqual(check(high, { level: 80 }), []);
  assert.deepEqual(check(high, { level: 1, trans: 1 }), []);
  // A memo alone, bound or not, is no healing stock. 13103 has no effect at all.
  const words = { slot: 9, name: "纪念品", memo: "耐久力100前后回复", usable: true, pile: 1 };
  for (const row of [words, { ...words, guard: "g", instance: "i", flags: 512 }]) {
    assert.deepEqual(stwWatchReasons({ stockHP: true, hp: true, battleHP: true }, { inventory: { items: [row] } }, {}),
      ["stockHP", "hp", "battleHP"]);
  }
});
