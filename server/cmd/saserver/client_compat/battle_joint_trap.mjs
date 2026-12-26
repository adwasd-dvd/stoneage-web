// A trap (陷阱) turns one strike of a combo back on its attacker. That event's
// petDamage, rideHp and fall belong to the attacker's mount, not the target's
// (springProfessionTrap), so the attacker's mount must show the server's HP at
// once, while the target and its own mount wait for the final strike (#2727).
// Both the H5 build and the patched v0.2.3 client run this.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { fighter } from "./battle_play.mjs"; // also sets up the fake page

const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
const TARGET = 10, MOUNT = 90, OTHER = 60, TARGET_MOUNT = 50;

const fallen = (f) => f.f.sprite === f.f.fallSprite;
const view = (f) => ({ hp: f.hp, mount: f.f.rideMaxHp > 0 ? f.rideHp : 0, fallen: f.f.rideMaxHp > 0 && fallen(f) });

function start(slots, mounts, quick) {
  const host = stub({ quick: () => quick, auto: () => false, root: "", ui: stub({ texts: [] }),
    assets: stub({ anim: () => null, tile: () => undefined }) });
  const rider = (n) => (mounts[n] ? { ...fighter(n), rideHp: mounts[n], rideMaxHp: 100, fallSprite: 200000 + n } : fighter(n));
  const screen = new BattleScreen(host, { mySlot: 0, watch: true, field: 0, speed: 100, fighters: [...slots, TARGET].map(rider) });
  screen.quick = quick;
  const popups = [], popup = screen.popup;
  screen.popup = function (f, at, o) { if (o?.text) popups.push([f.f.slot, o.text]); return popup.call(this, f, at, o); };
  // Everyone's numbers right after each redirected strike landed.
  const landed = [], applyHit = screen.applyHit;
  screen.applyHit = function (e, ...rest) {
    const r = applyHit.call(this, e, ...rest);
    if (["trap", "reflect", "absorb", "vanish"].includes(e.result))
      landed.push([e.result, e.actor, Object.fromEntries([...slots, TARGET].map((n) => [n, view(screen.fighters.get(n))]))]);
    return r;
  };
  let now = 1000;
  const tick = (n) => { while (n--) { screen.frame(now); now += 16; } };
  tick(80); // entry slide
  return { popups, landed, at: (slot) => screen.fighters.get(slot), turn: (turn, events) => {
    screen.onTurn({ turn, events });
    for (let guard = 0; screen.queue.length > 0; guard++) { assert.ok(guard < 20000, "the turn must finish playing"); tick(1); }
    tick(1200); // knockback, walk-back and falls
  } };
}

// What the trap does to the attacker it catches: events as the server sends them.
const CAUGHT = {
  "on foot": { mount: 0, event: { damage: 30, actorHp: 70 }, hp: 70, left: 0 },
  "mount hurt": { mount: MOUNT, event: { damage: 30, petDamage: 62, rideHp: 28, actorHp: 70 }, hp: 70, left: 28 },
  "mount down": { mount: MOUNT, event: { damage: 30, petDamage: 95, rideHp: 0, fall: true, actorHp: 70 }, hp: 70, left: 0, fall: true },
  "killed, mount hurt": { mount: MOUNT, event: { damage: 100, petDamage: 62, rideHp: 28, actorHp: 0 }, hp: 0, left: 28 },
  "flown, mount hurt": { mount: MOUNT, event: { damage: 100, petDamage: 62, rideHp: 28, actorHp: 0, fly: 1 }, hp: 0, left: 28 },
};
// How the combo ends for the target: it keeps its mount, or the summed damage throws it off.
const TARGETS = { "on foot": 0, "keeps its mount": 1, "thrown off": 2 };

const strike = { kind: "attack", target: TARGET, guardian: -1, skill: "合击", joint: 1, status: 0, fall: false, dead: false, fly: 0, petDamage: 0, rideHp: 0 };
const wrong = [];
let scenes = 0;
for (const slots of [[0, 1, 5], [0, 5]]) for (let at = 0; at < slots.length; at++)
  for (const [caught, c] of Object.entries(CAUGHT)) for (const [ending, kind] of Object.entries(TARGETS)) for (const quick of [false, true]) {
    const last = slots.length - 1;
    // The strikes before a trap were each taken by a barrier: a trap answers
    // the first one that is not. So nothing is summed when the last is trapped.
    if (at === last && kind === 2) continue;
    scenes++;
    const name = `${slots.length} members, strike ${at + 1} trapped, attacker ${caught}, target ${ending}, ${quick ? "quick" : "normal"}`;
    const mounts = Object.fromEntries(slots.map((n, i) => [n, i === at ? c.mount : OTHER]));
    if (kind) mounts[TARGET] = TARGET_MOUNT;
    const sums = slots.map((_, i) => i > at), hits = sums.filter(Boolean).length;
    const petDamage = kind === 1 ? 2 : kind === 2 ? TARGET_MOUNT : 0;
    const end = { hp: 100 - 5 * hits, mount: kind === 1 ? TARGET_MOUNT - 2 * hits : 0, fallen: kind === 2 };
    const events = slots.map((actor, i) => {
      if (i === at) return { ...strike, actor, result: "trap", hp: 100, ...c.event };
      if (i < at) return { ...strike, actor, result: "vanish", damage: 0, hp: 100, actorHp: 100, rideHp: mounts[TARGET] ?? 0 };
      return { ...strike, actor, result: "normal", damage: 5, petDamage, actorHp: 100, hp: i === last ? end.hp : 100,
        rideHp: i === last ? end.mount : mounts[TARGET] ?? 0, fall: i === last && end.fallen };
    });
    const s = start(slots, mounts, quick);
    s.turn(1, events);
    try {
      const trap = s.landed.filter(([result]) => result === "trap");
      assert.deepEqual(trap.map(([, actor]) => actor), [slots[at]], "the trap plays once, on its attacker");
      const now = trap[0][2], caughtView = { hp: c.hp, mount: c.left, fallen: !!c.fall };
      assert.deepEqual(now[slots[at]], caughtView, "attacker when the trap springs");
      assert.deepEqual(now[TARGET], { hp: 100, mount: mounts[TARGET] ?? 0, fallen: false }, "target when the trap springs");
      slots.forEach((n, i) => assert.deepEqual(view(s.at(n)), i === at ? caughtView : { hp: 100, mount: OTHER, fallen: false }, `member ${n} after the turn`));
      assert.deepEqual(view(s.at(TARGET)), end, "target after the turn");
      assert.deepEqual(s.popups.filter(([p]) => p === slots[at]).map(([, text]) => text),
        [c.event.damage, ...(c.event.petDamage ? [c.event.petDamage] : [])].map(String), "attacker popups");
      const before = s.popups.length;
      s.turn(2, [{ ...strike, joint: 0, skill: "", actor: TARGET, target: slots.find((_, i) => i !== at), result: "miss", damage: 0, hp: 100, rideHp: OTHER, actorHp: end.hp }]);
      assert.equal(s.popups.length, before, "nothing replays on the next turn");
    } catch (err) {
      wrong.push(`${name}: ${err.message.split("\n")[0]} ${JSON.stringify(err.actual)} want ${JSON.stringify(err.expected)}`);
    }
  }

// The other three reactions report no attacker mount. A strike before the last
// must leave both mounts alone.
for (const result of ["reflect", "absorb", "vanish"]) for (const quick of [false, true]) {
  scenes++;
  const slots = [0, 1], s = start(slots, { 0: MOUNT, 1: OTHER, [TARGET]: TARGET_MOUNT }, quick);
  s.turn(1, [{ ...strike, actor: 0, result, damage: result === "vanish" ? 0 : 5, hp: 100, actorHp: result === "reflect" ? 95 : 100 },
    { ...strike, actor: 1, result: "normal", damage: 5, petDamage: 2, hp: 95, rideHp: 48, actorHp: 100 }]);
  try {
    assert.deepEqual([s.landed[0][2][0].mount, s.landed[0][2][TARGET].mount], [MOUNT, TARGET_MOUNT], "mounts when it lands");
    assert.deepEqual([s.at(0).rideHp, s.at(1).rideHp, s.at(TARGET).rideHp], [MOUNT, OTHER, 48], "mounts after the turn");
  } catch (err) {
    wrong.push(`${result} on strike 1, ${quick ? "quick" : "normal"}: ${err.message.split("\n")[0]} ${JSON.stringify(err.actual)} want ${JSON.stringify(err.expected)}`);
  }
}
assert.equal(wrong.length, 0, `${wrong.length} of ${scenes} scenes:\n${wrong.join("\n")}`);
