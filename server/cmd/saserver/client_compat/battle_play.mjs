import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.fetch = () => Promise.reject(new Error("no network in the harness"));
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: (t) => ({ width: String(t).length * 12 }), font: "" }) }) };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
assert.equal(typeof BattleScreen.prototype.jointSteps, "function", "the battle screen must know joint combos");

const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
export const fighter = (slot) => ({ slot, name: "f" + slot, sprite: 100000 + slot, level: 1, hp: 100, maxHp: 100, mp: 0, maxMp: 0,
  rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0 });

export function play(events, fighters = [0, 1, 5, 10].map(fighter)) {
  const host = stub({ quick: () => false, auto: () => false, root: "", ui: stub({ texts: [] }),
    assets: stub({ anim: () => null, tile: () => undefined }) });
  const screen = new BattleScreen(host, { mySlot: 0, watch: true, field: 0, speed: 100,
    fighters });
  let now = 1000;
  const tick = (n) => { for (let i = 0; i < n; i++) { screen.frame(now); now += 16; } };
  tick(80); // entry slide
  const at = (slot) => screen.fighters.get(slot);
  const home = (a) => Math.hypot(a.x - a.homeX, a.y - a.homeY) < 1;
  const near = (a, t) => Math.hypot(a.x - t.homeX, a.y - t.homeY) < 120;
  const hits = [], popups = [], applied = [];
  const snapshot = (actor, final) => {
    const t = at(10);
    return { actor, final, now, hp: t.hp, knocked: !!t.motion,
      near: Object.fromEntries([0, 5].map((slot) => [slot, near(at(slot), t)])) };
  };
  const applyHit = screen.applyHit, hitMark = screen.hitMark, popup = screen.popup;
  screen.applyHit = function (e, ...rest) {
    applied.push(e);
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
  return { hits, popups, at, home, applied };
}
