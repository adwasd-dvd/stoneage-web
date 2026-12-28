// The owner calls out or swaps his pet and somebody strikes in the same turn.
// The whole turn is queued as it arrives, so the strike must find who stands in
// the place when it plays, not who is on screen by then (#2751). The same goes
// for a turn that arrives before the one with the summons has played.
// Every client entry runs this through the compatibility layer.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { fighter } from "./battle_play.mjs"; // also sets up the fake page

const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
const F = (slot, name = "f" + slot, hp = 100) => ({ ...fighter(slot), name, hp });
const petin = (slot = 5) => ({ kind: "petin", actor: slot - 5, target: slot, guardian: -1 });
const petout = (slot = 5, name = "new" + slot, hp = 100) => ({ kind: "petout", actor: slot - 5, target: slot, guardian: -1, name, sprite: 100900 + slot, level: 1, hp, maxHp: 100 });
const E = (e) => ({ kind: "attack", guardian: -1, result: "normal", skill: "", att: "", name: "", damage: 17, hp: 83, actorHp: 100, petDamage: 0, rideHp: 0, mpDamage: 0, joint: 0, shoot: 0, fly: 0, status: 0, effect: 0,
  dead: false, fall: false, combo: false, guarded: false, ...e });

// Plays the steps, each a turn or a function of the screen. "wait" lets every
// turn play out before the next arrives.
function play(fighters, steps, { wait = false, speed = 100, quick = false } = {}) {
  const host = stub({ quick: () => quick, auto: () => false, root: "", ui: stub({ texts: [] }), assets: stub({ anim: () => null, tile: () => undefined }) });
  const screen = new BattleScreen(host, { mySlot: 0, watch: true, field: 0, speed, fighters });
  const numbers = [], popup = screen.popup;
  screen.popup = function (f, at, o) { if (o?.text) numbers.push(`${f.f.name}:${o.text}`); return popup.call(this, f, at, o); };
  let now = 1000;
  const tick = (n) => { while (n--) { screen.frame(now); now += 16; } };
  const settle = () => { for (let n = 0; screen.queue.length > 0; n++) { assert.ok(n < 20000, "the turn must finish playing"); tick(1); } tick(1200); };
  tick(80); // entry slide
  for (const step of steps) {
    if (typeof step === "function") step(screen, tick); else screen.onTurn({ turn: 1, events: step });
    if (wait) settle();
  }
  settle();
  const there = [...screen.fighters.values()].filter((f) => !f.gone).sort((a, b) => a.f.slot - b.f.slot);
  return { hp: there.map((f) => `${f.f.name}=${f.hp}${f.dead ? " dead" : ""}`).join(" "), numbers: numbers.join(" ") };
}

const wrong = [];
let scenes = 0;
function scene(name, got, want) {
  scenes++;
  if (got.hp !== want.hp || got.numbers !== want.numbers) wrong.push(`${name}: ${got.hp} [${got.numbers}], want ${want.hp} [${want.numbers}]`);
}
const PLAYS = { normal: {}, "4x": { speed: 400 }, quick: { quick: true } };
// The summons and the strikes in one turn, or in two that arrive together.
function both(name, fighters, before, strikes, want) {
  for (const [how, o] of Object.entries(PLAYS)) {
    scene(`${name}, same turn, ${how}`, play(fighters, [[...before, ...strikes]], o), want);
    scene(`${name}, next turn, ${how}`, play(fighters, [before, strikes], o), want);
    scene(`${name}, next turn after this one, ${how}`, play(fighters, [before, strikes], { ...o, wait: true }), want);
  }
}

const PLACES = { "empty place": [[F(0), F(1), F(10)], [petout()]], "pet swapped": [[F(0), F(1), F(5, "old5", 77), F(10)], [petin(), petout()]] };
const KINDS = { near: {}, counter: { kind: "counter" }, bow: { shoot: 1 }, axe: { shoot: 2 }, stone: { shoot: 3 }, boomerang: { shoot: 4 } };
for (const [place, [fighters, before]] of Object.entries(PLACES)) {
  for (const [kind, k] of Object.entries(KINDS)) {
    both(`${place}, ${kind} at the pet`, fighters, before, [E({ actor: 10, target: 5, ...k })], { hp: "f0=100 f1=100 new5=83 f10=100", numbers: "new5:17" });
    both(`${place}, ${kind} by the pet`, fighters, before, [E({ actor: 5, target: 10, ...k })], { hp: "f0=100 f1=100 new5=100 f10=83", numbers: "f10:17" });
  }
  both(`${place}, two hits`, fighters, before, [E({ actor: 10, target: 5, combo: true }), E({ actor: 10, target: 5, damage: 13, hp: 70 })], { hp: "f0=100 f1=100 new5=70 f10=100", numbers: "new5:17 new5:13" });
  both(`${place}, hit and counter`, fighters, before, [E({ actor: 10, target: 5 }), E({ kind: "counter", actor: 5, target: 10, damage: 9, hp: 91, actorHp: 83 })], { hp: "f0=100 f1=100 new5=83 f10=91", numbers: "new5:17 f10:9" });
  for (const [kind, shoot] of [["near", 0], ["bow", 1]])
    both(`${place}, the pet guards his owner, ${kind}`, fighters, before, [E({ actor: 10, target: 0, guardian: 5, shoot })], { hp: "f0=100 f1=100 new5=83 f10=100", numbers: "new5:17" });
  // The v0.2.3 client never shows who guards against a boomerang: here the pet
  // only has to count like one who was there from the start.
  const guard = [E({ actor: 10, target: 0, guardian: 5, shoot: 4 })];
  both(`${place}, the pet guards his owner, boomerang`, fighters, before, guard, play([F(0), F(1), F(5, "new5"), F(10)], [guard]));
  both(`${place}, reflected to the pet`, fighters, before, [E({ actor: 5, target: 10, result: "reflect", hp: 100, actorHp: 83 })], { hp: "f0=100 f1=100 new5=83 f10=100", numbers: "new5:17" });
  both(`${place}, the pet falls`, fighters, before, [E({ actor: 10, target: 5, damage: 100, hp: 0, dead: true })], { hp: "f0=100 f1=100 new5=0 dead f10=100", numbers: "new5:100" });
  // The foe is first and strikes the owner: the summons change nothing.
  for (const [how, o] of Object.entries(PLAYS)) {
    const old = fighters.length > 3;
    scene(`${place}, the foe strikes the owner first, ${how}`, play(fighters, [[E({ actor: 10, target: 0 }), ...before]], o), { hp: "f0=83 f1=100 new5=100 f10=100", numbers: "f0:17" });
    if (old) scene(`${place}, the foe strikes the old pet first, ${how}`, play(fighters, [[E({ actor: 10, target: 5, hp: 60 }), ...before, E({ actor: 10, target: 5 })]], o), { hp: "f0=100 f1=100 new5=83 f10=100", numbers: "old5:17 new5:17" });
  }
}

// Nobody stands there: no number, and nobody else takes the hit.
const base = [F(0), F(1), F(10)], swapped = [F(0), F(1), F(5, "old5"), F(10)];
const nobody = { hp: "f0=100 f1=100 f10=100", numbers: "" };
for (const [kind, k] of Object.entries(KINDS)) {
  both(`nobody there, ${kind} at him`, base, [], [E({ actor: 10, target: 5, ...k })], nobody);
  both(`nobody there, ${kind} by him`, base, [], [E({ actor: 5, target: 10, ...k })], nobody);
  both(`recalled, ${kind} at him`, swapped, [petin()], [E({ actor: 10, target: 5, ...k })], nobody);
  both(`recalled, ${kind} by him`, swapped, [petin()], [E({ actor: 5, target: 10, ...k })], nobody);
}
both("nobody there to guard", base, [], [E({ actor: 10, target: 0, guardian: 5 })], { hp: "f0=83 f1=100 f10=100", numbers: "f0:17" });
both("recalled, no longer guards", swapped, [petin()], [E({ actor: 10, target: 0, guardian: 5 })], { hp: "f0=83 f1=100 f10=100", numbers: "f0:17" });
both("called out and recalled", base, [petout(), petin()], [E({ actor: 10, target: 5 })], nobody);
both("called out and recalled, a combo", [...base, F(11)], [petout(), petin()], [E({ actor: 10, target: 5, joint: 1 }), E({ actor: 11, target: 5, joint: 1, hp: 66 })], { hp: "f0=100 f1=100 f10=100 f11=100", numbers: "" });
both("recalled, a combo with him", swapped, [petin()], [E({ actor: 5, target: 10, joint: 1 }), E({ actor: 1, target: 10, joint: 1, damage: 9, hp: 74 })], play([F(0), F(1), F(10)], [[E({ actor: 5, target: 10, joint: 1 }), E({ actor: 1, target: 10, joint: 1, damage: 9, hp: 74 })]]));
both("swapped twice", swapped, [petin(), petout(5, "mid5"), petin(), petout()], [E({ actor: 10, target: 5 })], { hp: "f0=100 f1=100 new5=83 f10=100", numbers: "new5:17" });
both("a pet beside the summoned one", [...base, F(6)], [petout()], [E({ actor: 10, target: 6 })], { hp: "f0=100 f1=100 new5=100 f6=83 f10=100", numbers: "f6:17" });
both("the foe swaps, too", [F(0), F(5), F(10), F(15, "old15")], [petin(15), petout(15)], [E({ actor: 5, target: 15 })], { hp: "f0=100 f5=100 f10=100 new15=83", numbers: "new15:17" });

// Whichever swap has played when the strike arrives, the last one counts.
const SCREEN = { "nothing played yet": () => true, "the old pet gone": (now) => now === undefined, "the first swap on screen": (now) => now === "mid5" };
for (const [when, ready] of Object.entries(SCREEN)) {
  const until = (screen, tick) => { for (let n = 0; !ready(screen.fighters.get(5)?.f.name); n++) { assert.ok(n < 20000, when); tick(1); } };
  const first = [petin(), petout(5, "mid5")], strike = [E({ actor: 10, target: 5 })];
  scene(`swapped, ${when}`, play(swapped, [first, until, strike]), { hp: "f0=100 f1=100 mid5=83 f10=100", numbers: "mid5:17" });
  scene(`recalled again, ${when}`, play(swapped, [first, [petin()], until, strike]), nobody);
  scene(`swapped again, ${when}`, play(swapped, [first, [petin()], [petout()], until, strike]), { hp: "f0=100 f1=100 new5=83 f10=100", numbers: "new5:17" });
}

// Two pets called out in one turn, and the next turn comes so many frames later:
// before either is on screen, between the two, or after both. One of them is
// recalled then, or strikes, or is struck. The one called out last is still
// queued some 90 frames (1.4 seconds) on.
for (const frames of [0, 25, 26, 90, 96, 97, 150]) for (const [how, o] of Object.entries(PLAYS)) {
  await new Promise(setImmediate); // lets go of the screens already played
  const owners = [F(0), F(1), F(10)], gap = (_, tick) => tick(frames);
  const next = (what, turns, want) => scene(`two called out, ${frames} frames, ${what}, ${how}`, play(owners, [[petout(5), petout(6)], gap, ...turns], o), want);
  for (const [slot, other] of [[5, 6], [6, 5]]) {
    const which = slot === 5 ? "the first" : "the last", left = `f0=100 f1=100 new${other}=100 f10=100`;
    next(`${which} recalled`, [[petin(slot)]], { hp: left, numbers: "" });
    next(`${which} recalled and struck at`, [[petin(slot), E({ actor: 10, target: slot })]], { hp: left, numbers: "" });
    next(`${which} recalled, the other struck`, [[petin(slot), E({ actor: 10, target: other })]], { hp: left.replace(`new${other}=100`, `new${other}=83`), numbers: `new${other}:17` });
    next(`${which} strikes`, [[E({ actor: slot, target: 10 })]], { hp: "f0=100 f1=100 new5=100 new6=100 f10=83", numbers: "f10:17" });
    next(`${which} struck`, [[E({ actor: 10, target: slot })]], { hp: `f0=100 f1=100 new5=${slot === 5 ? 83 : 100} new6=${slot === 6 ? 83 : 100} f10=100`, numbers: `new${slot}:17` });
  }
  // The two strike together first, and then one of them strikes or falls, all in
  // one turn. It must look as if both had stood there from the start.
  const together = [E({ actor: 5, target: 10, joint: 1, damage: 9, hp: 91 }), E({ actor: 6, target: 10, joint: 1, damage: 8, hp: 83 })];
  const there = [F(0), F(1), F(5, "new5"), F(6, "new6"), F(10)];
  for (const [which, slot] of [["the first", 5], ["the last", 6]]) for (const [what, e] of Object.entries({
    strikes: E({ actor: slot, target: 10, damage: 13, hp: 70 }), "is struck down": E({ actor: 10, actorHp: 83, target: slot, damage: 100, hp: 0, dead: true }),
  })) {
    const want = play(there, [[...together, e]], o);
    assert.match(want.numbers, new RegExp(` ${e.target === 10 ? "f10:13" : `new${slot}:100`}$`));
    next(`a combo, then ${which} ${what}`, [[...together, e]], want);
  }
  next("both recalled", [[petin(5), petin(6)]], { hp: "f0=100 f1=100 f10=100", numbers: "" });
}

// A rescuer's pet takes the place at once, so he is the one struck there.
{
  const join = (screen) => screen.join({ fighters: [F(0, "rescuer"), F(5, "his pet")] });
  const got = play(base, [[petout()], join, [E({ actor: 10, target: 5 })]]);
  scene("a rescuer's pet in the place of the summoned one", { hp: "", numbers: got.numbers }, { hp: "", numbers: "his pet:17" });
}

// Turns of the battle engine: the owner is quicker than the foe, or slower.
const REAL = [
  {"seed": 0, "swap": true, "events": [{"actor": 0, "guardian": -1, "hp": 44, "kind": "petin", "target": 5}, {"actor": 0, "guardian": -1, "hp": 70, "kind": "petout", "level": 1, "maxHp": 70, "name": "new5", "target": 5}, {"actor": 10, "actorHp": 44, "damage": 1, "guardian": -1, "hp": 69, "kind": "attack", "result": "normal", "target": 5}], "hp": {"0": 44, "10": 44, "5": 69}},
  {"seed": 0, "swap": true, "events": [{"actor": 10, "actorHp": 44, "damage": 6, "guardian": -1, "hp": 64, "kind": "attack", "result": "critical", "target": 5}, {"actor": 0, "guardian": -1, "hp": 44, "kind": "petin", "target": 5}, {"actor": 0, "guardian": -1, "hp": 70, "kind": "petout", "level": 1, "maxHp": 70, "name": "new5", "target": 5}], "hp": {"0": 44, "10": 44, "5": 70}},
  {"seed": 0, "swap": false, "events": [{"actor": 0, "guardian": -1, "hp": 70, "kind": "petout", "level": 1, "maxHp": 70, "name": "new5", "target": 5}, {"actor": 10, "actorHp": 44, "damage": 1, "guardian": -1, "hp": 69, "kind": "attack", "result": "normal", "target": 5}], "hp": {"0": 44, "10": 44, "5": 69}},
  {"seed": 0, "swap": false, "events": [{"actor": 10, "actorHp": 44, "damage": 6, "guardian": -1, "hp": 38, "kind": "attack", "result": "critical", "target": 0}, {"actor": 0, "guardian": -1, "hp": 70, "kind": "petout", "level": 1, "maxHp": 70, "name": "new5", "target": 5}], "hp": {"0": 38, "10": 44, "5": 70}},
];
for (const { seed, swap, events, hp } of REAL) for (const [how, o] of Object.entries(PLAYS)) {
  const people = [F(0, "f0", 44), F(10, "f10", 44), ...(swap ? [F(5, "old5", 70)] : [])];
  const hit = events.find((e) => e.kind === "attack"), first = events[0] === hit;
  const struck = hit.target === 0 ? "f0" : first ? "old5" : "new5";
  scene(`engine, seed ${seed}, ${swap ? "swap" : "summons"}, ${first ? "foe" : "owner"} first, ${how}`, play(people, [events.map((e) => E({ damage: 0, hp: 0, actorHp: 0, ...e }))], o),
    { hp: `f0=${hp[0]} new5=${hp[5]} f10=${hp[10]}`, numbers: `${struck}:${hit.damage}` });
}
assert.equal(wrong.length, 0, `${wrong.length} of ${scenes} scenes:\n${wrong.join("\n")}`);
