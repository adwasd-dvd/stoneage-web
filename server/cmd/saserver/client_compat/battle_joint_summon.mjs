// A watcher who lags a turn behind gets the next turn before the summons of
// this one have played. The combo in it must still find the pets just called
// out: they strike, they take what the trap gives back, and the target keeps
// its own mount (#2751, found in the review of #2750).
// Every client entry runs this through the compatibility layer.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { fighter } from "./battle_play.mjs"; // also sets up the fake page

const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
const RIDER = { ...fighter(10), hp: 3000, maxHp: 3000, rideHp: 250, rideMaxHp: 400, fallSprite: 200010 };
const view = (f) => f && { hp: f.hp, mount: f.rideHp, fallen: f.f.rideMaxHp > 0 && f.f.sprite === f.f.fallSprite, dead: f.dead };
const mounted = (hp, mount = 250) => ({ hp, mount, fallen: false, dead: false });
const pet = (hp) => ({ hp, mount: 0, fallen: false, dead: false });

function start(fighters) {
  const host = stub({ quick: () => false, auto: () => false, root: "", ui: stub({ texts: [] }),
    assets: stub({ anim: () => null, tile: () => undefined }) });
  const screen = new BattleScreen(host, { mySlot: 0, watch: true, field: 0, speed: 100, fighters });
  const popups = [], popup = screen.popup, landed = [], applyHit = screen.applyHit;
  // The number must be over the fighter the watcher sees in that place.
  screen.popup = function (f, at, o) {
    if (o?.text) popups.push(`${f.f.slot}${this.fighters.get(f.f.slot) === f ? "" : " (not on screen)"}: ${o.text}`);
    return popup.call(this, f, at, o);
  };
  screen.applyHit = function (e, ...rest) {
    const r = applyHit.call(this, e, ...rest);
    landed.push(`${e.actor} ${e.result}`);
    return r;
  };
  let now = 1000;
  const tick = () => { screen.frame(now); now += 16; };
  for (let i = 0; i < 80; i++) tick(); // entry slide
  const until = (done, what) => { for (let n = 0; !done(); n++) { assert.ok(n < 20000, what); tick(); } };
  return { screen, popups, landed, at: (slot) => screen.fighters.get(slot), until,
    settle() { until(() => screen.queue.length === 0, "the turn must finish playing"); for (let i = 0; i < 1200; i++) tick(); } };
}

const petout = (actor, slot, hp = 1000) => ({ kind: "petout", actor, target: slot, name: "new" + slot, sprite: 100900 + slot, level: 1, hp, maxHp: 1000 });
const petin = (actor, slot) => ({ kind: "petin", actor, target: slot });
const strike = { kind: "attack", target: 10, guardian: -1, skill: "合击", joint: 1, status: 0, fall: false, dead: false, fly: 0, petDamage: 0, rideHp: 0, damage: 0 };

// The two servers report the same combo differently. Before #2750 a nullified
// strike on a rider cost it one point and the last event carried the target's
// mount. Since then nothing is lost and the event carries the attacker's.
const SERVERS = { "server before #2750": { lost: 1, mount: 250 }, "server since #2750": { lost: 0, mount: 0 } };
const barrier = ({ lost }) => ({ ...strike, actor: 5, result: "vanish", damage: lost, hp: 3000, actorHp: 1000, rideHp: 250 });
const trap = ({ lost, mount }) => ({ ...strike, actor: 6, result: "trap", damage: 400, hp: 3000 - lost, actorHp: 600, rideHp: mount });
const summons = [petout(0, 5), petout(1, 6)];
const people = [fighter(0), fighter(1), RIDER];

const wrong = [];
let scenes = 0;
function scene(name, run) {
  scenes++;
  try { run(); } catch (err) {
    if (err.code !== "ERR_ASSERTION") throw err;
    wrong.push(`${name}: ${err.message.split("\n")[0]} ${JSON.stringify(err.actual)} want ${JSON.stringify(err.expected)}`);
  }
}
// The turn that ends a scene shows nothing twice.
function quiet(s) {
  const before = s.popups.length;
  s.screen.onTurn({ turn: 9, events: [{ ...strike, joint: 0, skill: "", actor: 0, result: "miss", hp: s.at(10).hp, rideHp: s.at(10).rideHp, actorHp: 100 }] });
  s.settle();
  assert.equal(s.popups.length, before, "nothing replays on the next turn");
}

// When the combo's turn arrives: how many of the two pets are on screen.
const ARRIVES = {
  "no pet out yet": () => false,
  "one pet out": (s) => (s.at(5)?.f.name === "new5") !== (s.at(6)?.f.name === "new6"),
  "both pets out": (s) => s.at(5)?.f.name === "new5" && s.at(6)?.f.name === "new6",
  "the turn is over": (s) => s.screen.queue.length === 0,
};
const LINEUPS = {
  "empty places": { fighters: people, events: summons },
  "empty places, the striker of the trap first": { fighters: people, events: [...summons].reverse() },
  "pets swapped": { fighters: [fighter(0), fighter(1), { ...fighter(5), hp: 77 }, { ...fighter(6), hp: 66 }, RIDER], old: { 5: 77, 6: 66 },
    events: [petin(0, 5), ...summons.slice(0, 1), petin(1, 6), ...summons.slice(1)] },
};
for (const [server, numbers] of Object.entries(SERVERS)) for (const [lineup, l] of Object.entries(LINEUPS)) for (const [when, ready] of Object.entries(ARRIVES))
  scene(`${server}, ${lineup}, ${when}`, () => {
    const s = start(l.fighters);
    const old = Object.keys(l.old ?? {}).map((slot) => [slot, s.at(+slot)]);
    s.screen.onTurn({ turn: 1, events: l.events });
    if (when !== "no pet out yet") s.until(() => ready(s), when);
    s.screen.onTurn({ turn: 2, events: [barrier(numbers), trap(numbers)] });
    s.until(() => s.landed.includes("6 trap") || s.screen.queue.length === 0, "the combo must play");
    assert.deepEqual(s.landed, ["5 vanish", "6 trap"], "both pets strike, in order");
    assert.deepEqual(view(s.at(10)), mounted(3000 - numbers.lost), "target when the trap springs");
    s.settle();
    assert.deepEqual(view(s.at(10)), mounted(3000 - numbers.lost), "target after the turn");
    assert.deepEqual([5, 6].map((slot) => [s.at(slot).f.name, view(s.at(slot))]), [["new5", pet(1000)], ["new6", pet(600)]], "the new pets");
    assert.deepEqual(old.map(([slot, f]) => [slot, f.hp]), Object.entries(l.old ?? {}), "the recalled pets");
    assert.deepEqual(s.popups, ["6: 400"], "numbers shown");
    quiet(s);
  });

// The other two barriers before the trap. Neither server counts them.
for (const [result, first, hp5] of [["absorb", { damage: 50, hp: 3000, rideHp: 250, actorHp: 1000 }, 1000], ["reflect", { damage: 70, hp: 3000, actorHp: 930 }, 930]])
  for (const late of [true, false]) scene(`${result}, then the trap, ${late ? "no pet out yet" : "the turn is over"}`, () => {
    const s = start(people);
    s.screen.onTurn({ turn: 1, events: summons });
    if (!late) s.settle();
    s.screen.onTurn({ turn: 2, events: [{ ...strike, actor: 5, result, ...first }, { ...trap(SERVERS["server since #2750"]) }] });
    s.settle();
    assert.deepEqual([10, 5, 6].map((slot) => view(s.at(slot))), [mounted(3000), pet(hp5), pet(600)], "after the turn");
    assert.deepEqual(s.popups, [result === "absorb" ? "10: 50" : "5: 70", "6: 400"], "numbers shown");
    quiet(s);
  });

// Ordinary hits: the pets just called out bring the sum to the target.
scene("two ordinary hits, no pet out yet", () => {
  const s = start(people);
  s.screen.onTurn({ turn: 1, events: summons });
  const hit = { ...strike, result: "normal", damage: 30, petDamage: 20, actorHp: 1000 };
  s.screen.onTurn({ turn: 2, events: [{ ...hit, actor: 5, hp: 3000, rideHp: 250 }, { ...hit, actor: 6, hp: 2940, rideHp: 210 }] });
  s.settle();
  assert.deepEqual(view(s.at(10)), mounted(2940, 210), "target after the turn");
  assert.deepEqual(s.landed, ["6 normal"], "only the last strike settles");
  assert.deepEqual(s.popups, ["10: 30", "10: 60", "10: 40"], "numbers shown");
  quiet(s);
});

// The target is the pet just called out, in an empty place or in another's.
for (const swapped of [false, true]) scene(`the target is a pet ${swapped ? "just swapped in" : "not out yet"}`, () => {
  const s = start([...people, ...(swapped ? [{ ...fighter(15), hp: 55 }] : [])]), old = s.at(15);
  s.screen.onTurn({ turn: 1, events: [...(swapped ? [petin(10, 15)] : []), petout(10, 15, 500)] });
  const hit = { ...strike, target: 15, result: "normal", damage: 40, actorHp: 100 };
  s.screen.onTurn({ turn: 2, events: [{ ...hit, actor: 0, hp: 500 }, { ...hit, actor: 1, hp: 420 }] });
  s.settle();
  assert.deepEqual([s.at(15).f.name, view(s.at(15)), old?.hp], ["new15", pet(420), swapped ? 55 : undefined], "the target");
  assert.deepEqual(s.popups, ["15: 40", "15: 80"], "numbers shown");
  quiet(s);
});

// Two swaps behind: the pet called out last strikes, also when the turn comes
// with the first ones already on screen.
for (const first of [false, true]) scene(`called out, recalled and replaced, ${first ? "the first pets out" : "no pet out yet"}`, () => {
  const s = start(people);
  s.screen.onTurn({ turn: 1, events: [petout(0, 5, 900), petout(1, 6, 900)] });
  s.screen.onTurn({ turn: 2, events: [petin(0, 5), petout(0, 5), petin(1, 6), petout(1, 6)] });
  if (first) s.until(() => s.at(5)?.hp === 900 && s.at(6)?.hp === 900, "the first pets");
  s.screen.onTurn({ turn: 3, events: [barrier({ lost: 0 }), trap({ lost: 0, mount: 0 })] });
  s.settle();
  assert.deepEqual([10, 5, 6].map((slot) => view(s.at(slot))), [mounted(3000), pet(1000), pet(600)], "after the turn");
  assert.deepEqual(s.popups, ["6: 400"], "numbers shown");
});

// A rescuer takes a place at once, before the combo that emptied it has played.
// That combo still belongs to the one who stood there.
scene("a rescuer arrives before the combo plays", () => {
  const s = start([...people, fighter(11)]), old = s.at(1);
  const hit = { ...strike, target: 1, result: "normal", damage: 50, actorHp: 100 };
  s.screen.onTurn({ turn: 1, events: [{ ...hit, actor: 10, actorHp: 3000, hp: 100 }, { ...hit, actor: 11, hp: 0, dead: true }] });
  s.screen.join({ fighters: [{ ...fighter(1), name: "rescuer" }] });
  s.settle();
  assert.deepEqual([s.at(1).f.name, view(s.at(1)), old.dead], ["rescuer", pet(100), true], "the rescuer and the one before");
});

// Once a summoned pet is on screen, whoever takes its place later is hit there.
scene("a rescuer's pet takes the place of a summoned one", () => {
  const s = start([...people, fighter(11)]);
  s.screen.onTurn({ turn: 1, events: [petout(0, 5)] });
  s.settle();
  const old = s.at(5);
  s.screen.join({ fighters: [{ ...fighter(0), name: "rescuer" }, { ...fighter(5), name: "rescuer's pet" }] });
  s.settle();
  const hit = { ...strike, target: 5, result: "normal", damage: 20 };
  s.screen.onTurn({ turn: 2, events: [{ ...hit, actor: 10, actorHp: 3000, hp: 100 }, { ...hit, actor: 11, actorHp: 100, hp: 60 }] });
  s.settle();
  assert.deepEqual([s.at(5).f.name, view(s.at(5)), old.hp], ["rescuer's pet", pet(60), 1000], "the rescuer's pet and the one before");
  assert.deepEqual(s.popups, ["5: 20", "5: 40"], "numbers shown");
});

// Nobody to show: the strikers never appeared. The target's numbers still
// settle, and the mount in a trap's event is not the target's to take.
for (const [server, numbers] of Object.entries(SERVERS)) {
  for (const [who, extra] of Object.entries({ "both strikers": [], "the trapped striker": [{ ...fighter(5), hp: 1000 }] }))
    scene(`${server}, ${who} missing`, () => {
      const s = start([...people, ...extra]);
      s.screen.onTurn({ turn: 1, events: [barrier(numbers), trap(numbers)] });
      s.settle();
      assert.deepEqual(view(s.at(10)), mounted(3000 - numbers.lost), "target after the turn");
      assert.deepEqual(s.popups, [], "numbers shown");
    });
}
scene("both strikers missing, ordinary hits", () => {
  const s = start(people);
  const hit = { ...strike, result: "normal", damage: 30, petDamage: 20, actorHp: 1000 };
  s.screen.onTurn({ turn: 1, events: [{ ...hit, actor: 5, hp: 3000, rideHp: 250 }, { ...hit, actor: 6, hp: 2940, rideHp: 210 }] });
  s.settle();
  assert.deepEqual(view(s.at(10)), mounted(2940, 210), "target after the turn");
  assert.deepEqual(s.popups, ["10: 60"], "numbers shown");
});
assert.equal(wrong.length, 0, `${wrong.length} of ${scenes} scenes:\n${wrong.join("\n")}`);
