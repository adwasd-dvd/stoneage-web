// A quick battle that has received its result stays on its invisible battle
// screen while the assist's quick combat log still replays the fight; it
// finishes (result, auto-drop, BattleDone) on the first frame after the log
// is done. Both the H5 build and the patched v0.2.3 client run this.
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.fetch = () => Promise.reject(new Error("no network in the harness"));
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: (t) => ({ width: String(t).length * 12 }), font: "" }) }) };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const battleURL = pathToFileURL(process.argv[2]);
const { BattleScreen } = await import(battleURL);
const { FieldAssist } = await import(new URL("./assist.js", battleURL));

const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
const fighter = (slot) => ({ slot, name: "f" + slot, sprite: 100000 + slot, level: 1, hp: 100, maxHp: 100, mp: 0, maxMp: 0,
  rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0 });

function quickScreen(finish, quickReplaying) {
  const base = { quick: () => true, auto: () => true, root: "", ui: stub({ texts: [] }), finish, quickReplaying,
    assets: stub({ anim: () => null, tile: () => undefined }), aiSettings: () => ({}), pets: () => null,
    inventory: () => ({ items: [] }), aiMemory: () => stub({}) };
  return new BattleScreen(stub(base), { mySlot: 0, watch: false, field: 0, speed: 100, fighters: [0, 10].map(fighter) });
}

for (const hooked of [true, false]) {
  let replaying = true;
  const finished = [];
  const screen = quickScreen(end => finished.push(end), hooked ? () => replaying : undefined);
  const end = { t: "BattleEnd", result: "win", exp: 10 };
  screen.onEnd(end);
  let now = 1000;
  screen.quickFrame(now += 16);
  if (!hooked) {
    assert.deepEqual(finished, [end], "without a combat log the quick battle finishes at once");
    continue;
  }
  for (let i = 0; i < 5; i++) screen.quickFrame(now += 16);
  assert.equal(finished.length, 0, "the result waits while the quick combat log replays the fight");
  replaying = false;
  screen.quickFrame(now += 16);
  assert.deepEqual(finished, [end], "the quick battle finishes once the log is done");
}
// Run the served finish callback with the actual log queue. Capture the
// outgoing EO and chat writes without connecting to a game server.
const main = readFileSync(new URL("./main.js", battleURL), "utf8");
const callback = main.match(/finish: (\(end\) => \{[\s\S]*?\n        \}),\n      \}, m\);/);
assert.ok(callback, "served battle finish callback");
for (const combatLog of [true, false]) {
  const events = [];
  const assist = Object.assign(Object.create(FieldAssist.prototype), {
    entered:true, requested:true, policy: { combatLog }, battleLog: {}, battleLogTitle: {}, battleRosters: {},
    battleLogDetail: { set textContent(value) { events.push(value); } },
    renderBattleRosters: noop, battleEnded: noop,
  });
  const finish = runInNewContext(callback[1], {
    assist, quick: true, battle: null, m: {}, settings: { showExp: true },
    selfStatus: null, loadAi: () => ({ meat: false }), pendingDuel: null,
    app: { net: { send: msg => events.push(msg.t + ":" + msg.seq) } },
    FONT: {}, chat: text => events.push(text),
  });
  for (const seq of [41, 42]) {
    events.length = 0;
    const screen = quickScreen(finish, () => assist.quickReplaying());
    assist.combat = { pending: ["首击", "末击"].map(text => ({ action: { text }, turn: 1 })), next: 0 };
    screen.onEnd({ t: "BattleEnd", result: "win", seq, exp: seq + 10 });
    assist.tickBattleLog(1000);
    screen.quickFrame(1016);
    if (combatLog) {
      assert.deepEqual(events, ["首击"], "no EO or experience with the last action queued");
      assist.tickBattleLog(1200);
      screen.quickFrame(1216);
    }
    assert.deepEqual(events, [
      ...(combatLog ? ["首击", "末击"] : []),
      "BattleDone:" + seq, "得到经验：[自己：" + (seq + 10) + "]",
    ]);
  }
}
console.log("quick battle end ok");

// Run the real auto-command and item submission code, including the battle host
// adapter. Only the transport and field inputs are synthetic.
const timedSender = main.match(/timedItem: (\(item, target, timed\) => \{[\s\S]*?\n        \}),/);
assert.ok(timedSender, "timed battle item host binding");
for (const quick of [true, false]) {
  const assist = new FieldAssist(null, { state: () => ({}) });
  assist.key = "甲";
  const { stwDefaults } = await import(new URL("./assist.js", battleURL));
  assist.policy.stw = { ...stwDefaults(), enabled: true };
  assist.timedItems.exp.enabled = true;
  const start = { wild: true, timedExpGuard: "fruit" };
  assist.battleStarted(start, quick);
  const sent = [];
  const app = { net: { send: msg => sent.push({ ...msg }) } };
  const screen = quickScreen(noop, noop);
  screen.quick = quick;
  Object.assign(screen.host, {
    place: () => [1000, 2, 3], assistOptions: () => assist.battleOptions(start),
    inventory: () => ({ items: [{ slot: 9, guard: "fruit", name: "智慧之果1", pile: 1 }] }),
    timedItem: runInNewContext(timedSender[1], { app, assist }),
    send: () => assert.fail("must not send an unguarded item"),
  });
  screen.sent = false;
  screen.petCount = () => 0;
  screen.afterPlayer = () => {};
  screen.autoCommand();
  assert.deepEqual(sent, [{ t: "BattleCommand", kind: "item", item: 9, target: 0, timedGuard: "fruit" }]);
  assert.match(assist.timedSummary(), /等待回合/);
}

const swapSender = main.match(/swapOnce: (request => \{[\s\S]*?\n        \}),/);
assert.ok(swapSender, "guarded swap host binding");
for (const quick of [true, false]) {
  const pets = { battle: 1, ride: 2, pets: [{ slot: 0, state: "standby", name: "乌力", hp: 40, feedGuard: "first" }] };
  const assist = new FieldAssist(null, { state: () => ({}), details: () => ({ pets }) });
  assist.key = "甲";
  const { stwDefaults } = await import(new URL("./assist.js", battleURL));
  assist.policy.stw = { ...stwDefaults(), enabled: true };
  const start = { wild: true, assistSwap: true };
  assist.battleStarted(start, quick);
  assist.swapRequest = { slot: 0, name: "乌力", guard: "first" };
  const sent = [];
  const app = { net: { send: msg => sent.push({ ...msg }) } };
  const screen = quickScreen(noop, noop);
  screen.quick = quick;
  Object.assign(screen.host, {
    place: () => [1000, 2, 3], assistOptions: () => assist.battleOptions(start),
    swapOnce: runInNewContext(swapSender[1], { app, assist }),
    send: (...args) => sent.push(args),
  });
  screen.sent = false;
  screen.petCount = () => 0;
  const petCommands = [];
  screen.host.sendPet = (...args) => petCommands.push(args);
  screen.petSent = false;
  screen.myPet = () => ({ info: { name: "旧宠", atk: 20, loyalty: 100, skills: [{ id: 1, slot: 0, name: "普攻", target: 1 }] } });
  screen.fighters.set(5, { ...screen.fighters.get(0), f: fighter(5) });
  screen.autoCommand();
  assert.deepEqual(petCommands, [[-1, -1]]);
  assert.deepEqual(sent, [{ t: "BattleCommand", kind: "pet", target: -1, item: 0, swapGuard: "first" }]);
  assert.equal(assist.swapRequest, null);
  assert.match(assist.swapStatus, /等待回合/);
  pets.battle = 0;
  pets.pets[0].state = "battle";
  assist.battleTurn([{ kind: "petout", target: 5 }], 0);
  assert.match(assist.swapStatus, /已出战/);
  screen.sent = false;
  screen.petSent = false;
  screen.host.auto = () => false;
  screen.submitPet(-1);
  assert.deepEqual(petCommands, [[-1, -1], [-1, -1]]);
  assert.deepEqual(sent[1], ["pet", -1, -1], "manual recall still uses the original command");
}

// Delay gates use real frame timestamps and do not run a polling timer.
for (const quick of [true, false]) {
  const assist = new FieldAssist(null, { state: () => ({}) });
  assist.key = "甲";
  const { stwDefaults } = await import(new URL("./assist.js", battleURL));
  assist.policy.stw = { ...stwDefaults(), enabled: true, bloodMP: 30, firstDelay: 3, attackDelay: 20, minBattle: 4 };
  const start = { wild: true };
  assist.battleStarted(start, quick);
  const sent = [];
  const screen = quickScreen(noop, noop);
  screen.quick = quick;
  screen.professionSkills = [{ name: "嗜血成性", slot: 4, mp: 0, selfTarget: true }];
  screen.turnMs = 30000;
  screen.fighters.get(0).f.maxMp = 50;
  Object.assign(screen.host, {
    place: () => [1000, 2, 3], assistOptions: () => assist.battleOptions(start),
    assistReady: (s, now) => assist.quickReady(s, now, start),
    send: (...args) => sent.push(args),
  });
  screen.petCount = () => 0;
  if (quick) {
    screen.quickFrame(1000);
    screen.quickFrame(1399);
    assert.equal(sent.length, 0);
    screen.quickFrame(1400);
    screen.quickFrame(1500);
  } else {
    screen.sent = false;
    screen.menuAt = 1000;
    assert.equal(screen.host.assistReady(screen, 1000), true);
    assert.equal(screen.stwStarted, undefined);
    screen.autoCommand();
  }
  assert.deepEqual(sent, [["profession", 0, 4]]);
}

// Only the automated hunt submission may opt a successful catch into the
// quality filter. A manual submission and an existing task never mark it.
const catchSender = main.match(/stwCatch: (\(slot\) => \{[\s\S]*?\n        \}),/);
assert.ok(catchSender, "guarded catch host binding");
for (const ordinary of [true, false]) {
  const sent = [], screen = quickScreen(noop, noop);
  const { stwDefaults } = await import(new URL("./assist.js", battleURL));
  const stw = stwDefaults();
  const hunt = { names: ["f10"], level: 1, player:"direct", pet:"guard", full:true, miss:true };
  const start = {wild:true, fighters:[fighter(0),fighter(10)]};
  const assist = new FieldAssist(null, {state:()=>({}), details:()=>({pets:{pets:[]}})});
  assist.key = "甲";
  assist.policy.stw = stw;
  assist.stwHunt = hunt;
  assist.careSession = {hunt, enabled:{release:true}};
  assist.battleStarted(start, true);
  const opts = { wild:true, stw, hunt, huntAttempts:0 };
  if (!ordinary) opts.capture = {name:"f10",level:1,attempts:0};
  Object.assign(screen.host, {
    place: () => [1000, 2, 3], assistOptions: () => opts,
    assistReady: (s, now) => assist.quickReady(s, now, start),
    stwCatch: runInNewContext(catchSender[1], { app: {net:{send:m=>sent.push([m.kind, m.target, m.stwCapture])}}, assist }),
    send: (kind,target) => sent.push([kind,target,false]),
  });
  screen.petCount = () => 0;
  screen.quickFrame(1000);
  assert.deepEqual(sent, [["capture",10,ordinary]]);
  assert.equal(assist.careSession.fight.sent, ordinary ? 10 : undefined);
}

// Exercise the real submission paths, including slot zero and the second
// frame of the same turn. No simulated result implies an inventory change.
for (const quick of [true, false]) {
  const { stwDefaults } = await import(new URL("./assist.js", battleURL));
  for (const scenario of ["magic", "attack", "capture", "medicine", "spirit"]) {
    const assist = new FieldAssist(null, {state:()=>({})});
    const screen = quickScreen(noop,noop);
    const sent = [];
    const start = {wild:true};
    const healing = scenario === "medicine" || scenario === "spirit";
    const items = [{slot:0,magic:"岩石撞击",magicField:1,magicTarget:1,magicFunc:"MAGIC_AttMagic",magicMp:10},
      {slot:3,magic:"滋润",magicField:1,magicTarget:1,magicFunc:"MAGIC_OtherRecovery",magicMp:10}];
    if (scenario === "medicine") items.push({slot:14,name:"肉",field:1,target:1,memo:"耐久力20前后回复",battleRecovery:"hp"});
    assist.key="甲";
    assist.policy.stw={...stwDefaults(),spirit:"滋润"};
    assist.stwHunt={names:["f10"],level:1,player:scenario==="attack"?"attack":"spirit",
      spell:{slot:0,name:"岩石撞击"},pet:"guard",hp:45};
    assist.battleStarted(start,quick);
    screen.quick=quick;
    screen.petCount=()=>0;
    screen.fighters.get(0).mp=40;
    screen.fighters.get(0).hp=healing?25:100;
    screen.fighters.get(10).hp=scenario==="capture"?45:46;
    Object.assign(screen.host, {
      assistReady:(s,now)=>assist.quickReady(s,now,start), assistOptions:()=>assist.battleOptions(start),place:()=>[1000,1,2], inventory:()=>({items}),
      send:(...args)=>sent.push(args),stwCatch:()=>false,
    });
    if (quick) {
      screen.quickFrame(1000);
      screen.quickFrame(1050);
    } else {
      screen.sent=false;
      screen.autoCommand();
    }
    const expected={magic:["magic",10,0],attack:["attack",10],capture:["capture",10],
      medicine:["item",0,14],spirit:["magic",0,3]};
    assert.deepEqual(sent,[expected[scenario]],scenario + " quick=" + quick);
  }
}

// Ambush: quickFrame is already painting while no menu is available. The
// first command waits until start + minBattle, not first menu + minBattle.
{
  const {stwDefaults}=await import(new URL("./assist.js",battleURL));
  const assist=new FieldAssist(null,{state:()=>({})});
  const start={wild:true};
  assist.key="甲";
  assist.policy.stw={...stwDefaults(),minBattle:10};
  assist.battleStarted(start,true);
  const screen=quickScreen(noop,noop);
  const sent=[];
  screen.surprise=2;
  screen.turnMs=30000;
  screen.petCount=()=>0;
  Object.assign(screen.host,{
    place:()=>[1000,1,2],assistOptions:()=>assist.battleOptions(start),
    assistReady:(s,now)=>assist.quickReady(s,now,start), send:(...args)=>sent.push(args),
  });
  screen.quickFrame(1000);
  assert.equal(screen.menuAt,0);
  assert.equal(screen.quickAt,1000);
  screen.turns=1;
  screen.quickFrame(1880);
  screen.quickFrame(1999);
  assert.equal(sent.length,0);
  assert.equal(screen.quickAt,1000);
  screen.quickFrame(2000);
  assert.deepEqual(sent,[["attack",10]]);
}

// #133. A free hunt survives the transition into the next battle. Advance
// only on a real local submission, not on preview or a second frame.
for (const quick of [true,false]) {
  const { stwDefaults } = await import(new URL("./assist.js", battleURL));
  const hunt={names:["f10"],level:1,player:"spirit",spell:{slot:0,name:"落石"},pet:"guard",hp:45};
  const items=[{slot:0,magic:"落石",magicField:1,magicTarget:1,magicFunc:"MAGIC_AttMagic",magicMp:10}];
  const stw=stwDefaults(), sent=[];
  for (const [hp,index,expected] of [[80,1,"magic:10"],[45,2,"capture:11"],[80,1,"magic:10"]]) {
    const screen=quickScreen(noop,noop);
    screen.quick=quick;
    screen.petCount=()=>3;
    screen.fighters.get(0).mp=40;
    const a=screen.fighters.get(10);
    screen.fighters.set(11,{...a,f:{...a.f,slot:11},hp});
    Object.assign(screen.host,{
      assistOptions:()=>({wild:true,stw,hunt}), place:()=>[1000,1,2],
      assistReady:()=>true,inventory:()=>({items}), stwCatch:()=>false,
      send:(kind,t)=>sent.push(kind+":"+t),
    });
    if (quick) { screen.quickFrame(1000); screen.quickFrame(1050); }
    else { screen.sent=false; screen.autoCommand(); screen.autoCommand(); }
    assert.deepEqual(sent.splice(0),[expected]);
    assert.equal(hunt.spellIndex,index);
  }
}
