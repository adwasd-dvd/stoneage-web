// Needle skin (针刺外皮) answers a combo strike at once, on whichever member
// triggered it. The non-final strikes of a combo skip applyHit, so the recoil
// must still land there exactly once: HP, mount, fall and damage popup, with
// the target's HP and the summed damage left to the final strike. Both the H5
// build and the patched v0.2.3 client run this.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { fighter } from "./battle_play.mjs"; // also sets up the fake page

const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
const TARGET = 10;

function start(slots, quick, ride) {
  const host = stub({ quick: () => quick, auto: () => false, root: "", ui: stub({ texts: [] }),
    assets: stub({ anim: () => null, tile: () => undefined }) });
  const rider = (n) => (ride ? { ...fighter(n), rideHp: 4, rideMaxHp: 50, fallSprite: 200000 + n } : fighter(n));
  const screen = new BattleScreen(host, { mySlot: 0, watch: true, field: 0, speed: 100,
    fighters: [...slots.map(rider), ride ? { ...fighter(TARGET), rideHp: 50, rideMaxHp: 50 } : fighter(TARGET)] });
  screen.quick = quick;
  const popups = [], popup = screen.popup;
  screen.popup = function (f, at, o) { if (o?.text) popups.push([f.f.slot, o.text]); return popup.call(this, f, at, o); };
  // The target's HP each time a member takes its recoil.
  const recoils = [], applyHit = screen.applyHit;
  screen.applyHit = function (e, t, ...rest) {
    const r = applyHit.call(this, e, t, ...rest);
    if (e.skill === "针刺外皮") recoils.push([t.f.slot, screen.fighters.get(TARGET).hp]);
    return r;
  };
  let now = 1000;
  const tick = (n) => { while (n--) { screen.frame(now); now += 16; } };
  tick(80); // entry slide
  return { popups, recoils, at: (slot) => screen.fighters.get(slot), turn: (turn, events) => {
    screen.onTurn({ turn, events });
    for (let guard = 0; screen.queue.length > 0; guard++) { assert.ok(guard < 20000, "the turn must finish playing"); tick(1); }
    tick(1200); // knockback, walk-back and falls
  } };
}
const strike = { kind: "attack", target: TARGET, guardian: -1, result: "normal", skill: "合击", joint: 1 };
const home = (f) => Math.hypot(f.x - f.homeX, f.y - f.homeY) < 1;

const KINDS = {
  none: {},
  plain: { recoil: { damage: 10 }, hp: 90 },
  ride: { recoil: { damage: 10, petDamage: 4, fall: true }, hp: 90 }, // a zero rideHp is omitted on the wire
  mounted: { recoil: { damage: 10, petDamage: 1, rideHp: 3 }, hp: 90 },
  unhurt: { recoil: { damage: 10, rideHp: 4 }, hp: 90 }, // the mount takes nothing; the target's share must not leak in
  dead: { recoil: { damage: 100, dead: true }, hp: 0 },
  fly: { recoil: { damage: 150, dead: true, fly: 1 }, hp: 0 },
};
for (const slots of [[0, 1, 5], [0, 5]]) for (const kind of Object.keys(KINDS)) for (let at = 0; at < slots.length; at++) for (const quick of [false, true]) {
  const name = `${slots.length} members, ${kind} on strike ${at + 1}, ${quick ? "quick" : "normal"}`;
  const { recoil, hp } = KINDS[kind], ride = ["ride", "mounted", "unhurt"].includes(kind), down = hp === 0;
  let left = 100;
  const events = slots.map((actor, i) => ({ ...strike, actor, damage: 5 + i, hp: (left -= 5 + i), status: 3,
    ...(ride ? { petDamage: 2, rideHp: 50 - 2 * (i + 1) } : {}), actorHp: i === at && recoil ? hp : 100, ...(i === at && recoil ? { recoil } : {}) }));
  const s = start(slots, quick, ride);
  s.turn(1, events);
  slots.forEach((slot, i) => {
    const f = s.at(slot), hit = i === at && recoil;
    assert.deepEqual([f.hp, !!f.dead, !!f.gone, f.status || 0], [hit ? hp : 100, !!hit && down, !!hit && kind === "fly", 0],
      `${name}: member ${slot} HP, dead, gone, status`);
    assert.deepEqual(s.popups.filter(([p]) => p === slot).map(([, text]) => text),
      hit ? [recoil.damage, ...(recoil.petDamage ? [recoil.petDamage] : [])].map(String) : [], `${name}: member ${slot} popups`);
    if (ride) assert.deepEqual([f.rideHp, f.f.sprite], hit ? [recoil.rideHp ?? 0, (recoil.fall ? 200000 : 100000) + slot] : [4, 100000 + slot],
      `${name}: member ${slot} mount`);
    if (!f.gone) assert.ok(home(f), `${name}: member ${slot} is back home`);
  });
  const sum = 100 - left, last = slots.length - 1;
  assert.deepEqual(s.recoils, recoil ? [[slots[at], at === last ? left : 100]] : [], `${name}: one recoil, target HP untouched before the final strike`);
  assert.deepEqual([s.at(TARGET).hp, s.at(TARGET).rideHp], [left, ride ? 50 - 2 * slots.length : 0], `${name}: target HP`);
  assert.deepEqual(s.popups.filter(([p]) => p === TARGET).map(([, text]) => text),
    [...slots.map((_, i) => String(i === last ? sum : 5 + i)), ...(ride ? [String(2 * slots.length)] : [])], `${name}: target popups`);
  const before = s.popups.length;
  s.turn(2, [{ kind: "attack", actor: TARGET, target: slots[at], guardian: -1, result: "miss", hp: recoil ? hp : 100, actorHp: left }]);
  assert.equal(s.popups.length, before, `${name}: nothing replays on the next turn`);
}

// A reflected, trapped, absorbed or nullified strike goes through applyHit and
// must not repeat another member's recoil. The server never sends a recoil on
// such a strike itself (attackOnce returns first); if one ever came, it must
// not play twice either.
for (const result of ["reflect", "trap", "absorb", "vanish"]) for (const redirect of [0, 1, 2]) for (const at of [0, 1, 2]) for (const quick of [false, true]) {
  const name = `${result} on strike ${redirect + 1}, recoil on strike ${at + 1}, ${quick ? "quick" : "normal"}`;
  const slots = [0, 1, 5], hurts = result === "reflect" || result === "trap", same = redirect === at;
  const s = start(slots, quick, false);
  s.turn(1, slots.map((actor, i) => ({ ...strike, actor, damage: 5 + i, hp: 90, actorHp: i === at ? 90 : i === redirect && hurts ? 95 - i : 100,
    ...(i === redirect ? { result, damage: result === "vanish" ? 0 : 5 + i } : {}), ...(i === at ? { recoil: { damage: 10 } } : {}) })));
  const shown = s.popups.filter(([p, text]) => p === slots[at] && text === "10").length;
  if (same) assert.ok(s.recoils.length <= 1 && shown <= 1, `${name}: the recoil never plays twice`);
  else assert.deepEqual([s.recoils.map(([slot]) => slot), shown], [[slots[at]], 1], `${name}: one recoil`);
  slots.forEach((slot, i) => assert.equal(s.at(slot).hp, i === at ? 90 : i === redirect && hurts ? 95 - i : 100, `${name}: member ${slot} HP`));
  assert.equal(s.at(TARGET).hp, 90, `${name}: target HP`);
}
