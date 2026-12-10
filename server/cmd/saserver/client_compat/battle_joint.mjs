// A multi-fighter combo (events sharing "joint") plays like the original
// ATT_SYNCHRONOUS on a real BattleScreen driven by its own frame clock: every
// member is at the target before the first strike lands, a non-final strike
// only freezes the target, each member walks home after its own swing, and
// the final strike lands the summed damage, also when the last member is not
// on screen. A member knocked down by a reflected strike finishes its own
// knockback and fall instead of walking. Both the H5 build and the patched
// v0.2.3 client run this.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.fetch = () => Promise.reject(new Error("no network in the harness"));
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: (t) => ({ width: String(t).length * 12 }), font: "" }) }) };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
assert.equal(typeof BattleScreen.prototype.jointSteps, "function", "the battle screen must know joint combos");

const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
const fighter = (slot) => ({ slot, name: "f" + slot, sprite: 100000 + slot, level: 1, hp: 100, maxHp: 100, mp: 0, maxMp: 0,
  rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0 });

function play(events) {
  const host = stub({ quick: () => false, auto: () => false, root: "", ui: stub({ texts: [] }),
    assets: stub({ anim: () => null, tile: () => undefined }) });
  const screen = new BattleScreen(host, { mySlot: 0, watch: true, field: 0, speed: 100,
    fighters: [0, 1, 5, 10].map(fighter) });
  let now = 1000;
  const tick = (n) => { for (let i = 0; i < n; i++) { screen.frame(now); now += 16; } };
  tick(80); // entry slide
  const at = (slot) => screen.fighters.get(slot);
  const home = (a) => Math.hypot(a.x - a.homeX, a.y - a.homeY) < 1;
  const near = (a, t) => Math.hypot(a.x - t.homeX, a.y - t.homeY) < 120;
  const hits = [], popups = [];
  const snapshot = (actor, final) => {
    const t = at(10);
    return { actor, final, now, hp: t.hp, knocked: !!t.motion,
      near: Object.fromEntries([0, 5].map((slot) => [slot, near(at(slot), t)])) };
  };
  const applyHit = screen.applyHit, hitMark = screen.hitMark, popup = screen.popup;
  screen.applyHit = function (e, ...rest) {
    const r = applyHit.call(this, e, ...rest);
    if (e.joint > 0) hits.push(snapshot(e.actor, true));
    return r;
  };
  screen.hitMark = function (...args) {
    // A non-final joint strike draws its spark without applyHit.
    if (!this.__inApply) hits.push(snapshot(null, false));
    return hitMark.apply(this, args);
  };
  const wrappedApply = screen.applyHit;
  screen.applyHit = function (...args) { this.__inApply = true; try { return wrappedApply.apply(this, args); } finally { this.__inApply = false; } };
  screen.popup = function (f, at0, o) { if (o?.text) popups.push({ slot: f.f.slot, text: o.text }); return popup.call(this, f, at0, o); };
  screen.onTurn({ turn: 1, events });
  for (let guard = 0; screen.queue.length > 0; guard++) {
    assert.ok(guard < 20000, "the turn must finish playing");
    tick(1);
  }
  tick(1200); // let knockback, walk-back and falls settle
  return { hits, popups, at, home };
}

const joint = { kind: "attack", target: 10, guardian: -1, result: "normal", skill: "合击", joint: 1 };
{
  const { hits, popups, at, home } = play([
    { ...joint, actor: 0, damage: 5, hp: 100 },
    { ...joint, actor: 5, damage: 6, hp: 89 },
    { actor: 1, kind: "attack", target: 10, guardian: -1, result: "normal", damage: 3, hp: 86 },
  ]);
  const [first, last] = hits.filter((h) => h.final !== undefined && (h.actor === null || h.actor === 5));
  assert.ok(first && !first.final && first.near[0] && first.near[5], "everyone stands at the target before the first strike lands");
  assert.ok(first.hp === 100 && !first.knocked, "a non-final strike only freezes the target");
  assert.ok(last && last.final && last.hp === 89, "the final strike lands the summed damage");
  assert.ok(!last.near[0], "the first member walks home after its own swing, before the final strike");
  assert.ok(popups.some((p) => p.slot === 10 && p.text === "5") && popups.some((p) => p.slot === 10 && p.text === "11"),
    `the first strike shows its own damage and the final one the sum: ${JSON.stringify(popups)}`);
  for (const slot of [0, 1, 5, 10]) assert.ok(home(at(slot)) && !at(slot).dead, `fighter ${slot} is home and standing`);
}
{
  // The last member is not on this screen: the last one present carries the sum.
  const { popups, at } = play([
    { ...joint, actor: 0, damage: 5, hp: 100 },
    { ...joint, actor: 7, damage: 6, hp: 89 },
  ]);
  assert.equal(at(10).hp, 89, "the summed damage still lands");
  assert.ok(popups.some((p) => p.slot === 10 && p.text === "11"), `the sum is shown: ${JSON.stringify(popups)}`);
}
{
  const { at, home } = play([
    { ...joint, actor: 0, damage: 5, hp: 100 },
    { ...joint, actor: 5, result: "reflect", damage: 150, hp: 95, actorHp: 0 },
  ]);
  const fallen = at(5);
  assert.ok(fallen.dead && !fallen.dying && fallen.deadAt > 0 && fallen.motion === null,
    `the reflected striker finishes its fall: dead=${fallen.dead} dying=${fallen.dying} deadAt=${fallen.deadAt}`);
  assert.ok(home(fallen), "the knockback carries the fallen striker home");
  assert.ok(home(at(0)) && !at(0).dead && at(10).hp === 95, "the other member walks home and the sum lands");
}
