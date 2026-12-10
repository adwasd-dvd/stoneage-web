// A multi-fighter combo (events sharing "joint") plays as one rush on a real
// BattleScreen driven by its own frame clock: every member is at the target
// before the first strike lands, the strikes land in server order through the
// real applyHit, and the members walk home together. A member knocked down by
// a reflected strike finishes its own knockback and fall instead of walking.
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
  const hits = [];
  const applyHit = screen.applyHit;
  screen.applyHit = function (e, ...rest) {
    hits.push({ actor: e.actor, together: e.joint > 0 ? [0, 5].every((slot) => near(at(slot), at(e.target))) : null });
    return applyHit.call(this, e, ...rest);
  };
  screen.onTurn({ turn: 1, events });
  for (let guard = 0; screen.queue.length > 0; guard++) {
    assert.ok(guard < 20000, "the turn must finish playing");
    tick(1);
  }
  tick(400); // let knockback, walk-back and falls settle
  return { hits, at, home, banner: screen.banner };
}

const joint = { kind: "attack", target: 10, guardian: -1, result: "normal", skill: "合击", joint: 1 };
{
  const { hits, at, home } = play([
    { ...joint, actor: 0, damage: 5, hp: 100 },
    { ...joint, actor: 5, damage: 6, hp: 89 },
    { actor: 1, kind: "attack", target: 10, guardian: -1, result: "normal", damage: 3, hp: 86 },
  ]);
  assert.deepEqual(hits.map((h) => h.actor), [0, 5, 1], "strikes keep the server order");
  assert.deepEqual(hits.slice(0, 2).map((h) => h.together), [true, true], "both members stand at the target for each joint strike");
  for (const slot of [0, 1, 5, 10]) assert.ok(home(at(slot)) && !at(slot).dead, `fighter ${slot} is home and standing`);
}
{
  const { hits, at, home } = play([
    { ...joint, actor: 0, damage: 5, hp: 100 },
    { ...joint, actor: 5, result: "reflect", damage: 150, hp: 100, actorHp: 0 },
  ]);
  assert.deepEqual(hits.map((h) => h.actor), [0, 5]);
  const fallen = at(5);
  assert.ok(fallen.dead && !fallen.dying && fallen.deadAt > 0 && fallen.motion === null,
    `the reflected striker finishes its fall: dead=${fallen.dead} dying=${fallen.dying} deadAt=${fallen.deadAt}`);
  assert.ok(home(fallen), "the knockback carries the fallen striker home");
  assert.ok(home(at(0)) && !at(0).dead, "the other member walks home normally");
}
