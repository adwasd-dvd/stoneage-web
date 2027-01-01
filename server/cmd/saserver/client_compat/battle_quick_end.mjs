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
    if (scenario === "medicine") items.push({slot:14,name:"肉",field:1,target:1,memo:"耐久力20前后回复",battleRecovery:"hp",
      battleRecoveryAmount:20,guard:"g",instance:"i",pile:1,flags:512});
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
      doseItem:(item,target)=>sent.push(["item",target,item]),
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

// Run the delivered BattleTurn listener as well as the two real command
// paths. Only transport, clock samples and authoritative snapshots are input.
const onBattleTurn = main.match(/c\.on\("BattleTurn", (\(m\) => \{[\s\S]*?\n    \})\);/);
assert.ok(onBattleTurn, "served BattleTurn listener");
const { stwDefaults } = await import(new URL("./assist.js", battleURL));

const sendDose = main.match(/doseItem: (\(item, target, doseGuard\) => \{[\s\S]*?\n        \}),/);
assert.ok(sendDose, "served medicine transport");
function pairedBattle(quick, rules, hunt, items = [], noEscape = false, enemies = [fighter(10)]) {
  const inventory = { items };
  const pets = { battle: 1, ride: -1, pets: [{ slot: 1, name: "战宠", loyalty: 100, skills: [
    { id: 1, slot: 0, name: "普攻", target: 1 },
    { id: 2, slot: 1, name: "防御", target: 0 },
    { id: 573, slot: 2, name: "救援", target: 1 },
  ] }] };
  const start = { wild: true, noEscape, mySlot: 0, watch: false, field: 0, speed: 100, turnTime: 30000,
    fighters: [{ ...fighter(0), maxMp: 50 }, { ...fighter(5), pet: true }, ...enemies] };
  const assist = new FieldAssist(null, { state: () => ({}), details: () => ({ pets, inventory }) });
  assist.key = "甲";
  assist.policy.stw = { ...stwDefaults(), ...rules };
  assist.stwHunt = hunt;
  assist.battleStarted(start, quick);
  const commands = [];
  const c = { send:m=>commands.push([m.t,m.kind,m.target,m.item,m.doseGuard]) }, app = { net: c };
  const host = stub({
    doseItem: runInNewContext(sendDose[1], { app }),
    // Skip the map download and entry animation, then drive the selected mode.
    quick: () => true, auto: () => true, root: "", ui: stub({ texts: [] }),
    assets: stub({ anim: () => null, tile: () => undefined }),
    aiMemory: () => assert.fail("STW must not open the legacy damage log"),
    pets: () => pets, inventory: () => inventory, place: () => [1000, 1, 2],
    aiSettings: () => ({ first: {kind:"attack"}, petFirst: {kind:"attack"} }),
    assistReady: (screen, now) => assist.quickReady(screen, now, start),
    assistOptions: () => assist.battleOptions(start),
    send: (...args) => commands.push(["human", ...args]),
    sendPet: (...args) => commands.push(["pet", ...args]),
  });
  const battle = new BattleScreen(host, start);
  battle.quick = quick;

  const receive = runInNewContext(onBattleTurn[1], { battle, assist, app, c });
  function frame(now) {
    if (quick) return battle.quickFrame(now);
    if (!battle.menuAt) battle.openMenu(now);
    battle.menu(now + 2000);
  }
  return { battle, assist, commands, receive, frame, app, c, me: battle.fighters.get(0) };
}

// Drive #189 through the actual client dispatcher and read #141. No
// prefilled decision text, even for the first menu after an escape attempt.
const { stwBattleBoard } = await import(new URL("./assist.js", battleURL));
for (const quick of [true, false]) {
  for (const [name, blocked, escapes] of [["missing",false,true],["f10",false,false],["missing",true,false]]) {
    const { battle, commands, frame, receive } = pairedBattle(quick,
      { lockEnabled: true, lockNames: [name] }, null, [], blocked);
    frame(1000);
    frame(1016);
    assert.equal(commands.filter(c => c[0] === "human").length, 1);
    assert.equal(commands[0][1], escapes ? "escape" : "attack");
    if (escapes) assert.deepEqual(commands[1], ["pet",-1,-1]);
    const first = stwBattleBoard(battle);
    assert.equal(first.turn, 1);
    assert.equal(first.hint.includes("未遇到锁定目标"), escapes);
    if (escapes) assert.match(first.hint, /未遇到锁定目标 → 撤退/);
    receive({turn:1,events:[]});
    assert.equal(stwBattleBoard(battle).hint, first.hint);
    battle.openMenu(4000);
    assert.equal(stwBattleBoard(battle).turn, 2);
    assert.equal(stwBattleBoard(battle).hint, "等待本回合行动");
  }
}

// #189-1466 checks the live roster again after a failed escape. A
// similarly named survivor must not keep either fighter in retreat.
for (const quick of [true, false]) {
  for (const exit of [
    { kind: "poison", actor: 10, hp: 0, damage: 100, dead: true },
    { kind: "escape", actor: 10, ok: true },
  ]) {
    const enemies = [fighter(10), { ...fighter(11), name: "f10甲" }];
    const { battle, commands, frame, receive } = pairedBattle(quick,
      { fleeEnabled: true, fleeNames: ["f10"] }, null, [], false, enemies);
    frame(1000);
    assert.deepEqual(commands.splice(0), [["human", "escape", -1], ["pet", -1, -1]]);
    assert.match(stwBattleBoard(battle).hint, /遇到指定敌人 → 撤退/);
    receive({ turn: 1, events: [{ kind: "escape", actor: 0, ok: false }, exit] });
    // The ordinary menu harness skips rendering. Resolve the same queued
    // events that quickFrame processes itself before opening turn two.
    if (!quick) {
      for (let t = 1100; battle.queue.length && t < 10000; t += 50) {
        if (battle.queue[0](t)) battle.queue.shift();
      }
      assert.equal(battle.queue.length, 0);
    }
    frame(10000);
    assert.deepEqual(commands, [["human", "attack", 11], ["pet", 0, 11]]);
    const board = stwBattleBoard(battle);
    assert.equal(board.turn, 2);
    assert.doesNotMatch(board.hint, /撤退|指定敌人/);
    assert.match(board.hint, /攻击/);
  }
}

for (const quick of [true, false]) {
  // The two openers must not hit the selected prey. MP takes the human
  // action first. The pet can independently choose to rescue the owner.
  const hunt = { names: ["f10"], level: 1, player: "direct", pet: "guard", hp: 45 };
  const mp = { slot: 10, id: 31, flags:512, guard:"mp", instance:"a", battleRecoveryAmount:20, pile: 1, name: "气力回复药", target: 1, memo: "气力回复", battleRecovery: "mp" };
  const hp = { slot: 13, id: 32, flags:512, guard:"hp", instance:"b", battleRecoveryAmount:40, pile: 2, name: "肉", target: 1, memo: "耐久力回复", battleRecovery: "hp" };
  const { battle, assist, commands, receive, frame, app, c, me } =
    pairedBattle(quick, { petHeal: 573 }, hunt, [{ ...hp, slot: 23, id: 33 }, hp, mp]);
  me.hp = 40;
  me.mp = 19;
  frame(1000);
  frame(1016);
  assert.deepEqual(commands.splice(0), [["BattleCommand","item",0,10,"mp:a:1"],["pet",2,0]]);
  assert.equal(mp.pile, 1, "submission alone does not consume the item");

  // Reject a stale connection before it can reserve the same turn number.
  const miss = { kind: "capture", actor: 0, target: 10, ok: false };
  app.net = {};
  receive({ turn: 1, events: [miss] });
  assert.equal(battle.turns, 0);
  assert.equal(assist.stwHuntAttempts, 0);
  app.net = c;
  me.mp = 20;
  receive({ turn: 1, events: [] });
  frame(4000);
  assert.deepEqual(commands.splice(0), [["BattleCommand","item",0,13,"hp:b:2"],["pet",2,0]]);
  assert.equal(assist.stwStats.pending.count.meds, 0);
  receive({ turn: 1, events: [] });
  frame(4016);
  assert.deepEqual(commands, [], "a duplicate receipt cannot open a second item turn");
  assert.equal(battle.turns, 1);

  hp.pile--;
  me.hp = 60;
  receive({ turn: 2, events: [] });
  frame(7000);
  assert.deepEqual(commands.splice(0), [["human","capture",10],["pet",1,5]]);
  assert.equal(assist.stwStats.pending.count.meds, 1, "count only the observed change");
  receive({ turn: 1, events: [miss] });
  frame(7016);
  assert.deepEqual(commands, [], "a late receipt cannot open a second capture turn");
  assert.equal(assist.stwHuntAttempts, 0);
  receive({ turn: 3, events: [miss] });
  receive({ turn: 3, events: [miss] });
  battle.onEnd({result:"win"});
  receive({ turn: 4, events: [miss] });
  assert.equal(assist.stwHuntAttempts, 1);
  assert.equal(assist.stwStats.pending.count.attempts, 1);
  assert.equal(battle.turns, 3);
}

for (const quick of [true, false]) {
  const cast = pairedBattle(quick, { firstCount: 2, bloodMP: 30 });
  cast.battle.professionSkills = [{ name: "嗜血成性", slot: 4, mp: 0, selfTarget: true }];
  cast.frame(1000);
  cast.battle.autoCommand();
  assert.deepEqual(cast.commands, [["human","profession",0,4],["pet",0,10]]);

  // openMenu marks the dead owner as sent before entering autoCommand.
  // The pet must still get exactly one legal action.
  const down = pairedBattle(quick, {});
  down.me.dead = true;
  down.me.hp = 0;
  down.frame(1000);
  down.frame(1016);
  assert.deepEqual(down.commands, [["pet",0,10]]);
}
