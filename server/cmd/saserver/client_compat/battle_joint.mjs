// A multi-fighter combo (events sharing "joint") plays as one rush: every
// member is at the target before the first strike lands, the strikes land in
// server order, and everyone is back home afterwards.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

const { BattleScreen } = await import(pathToFileURL(process.argv[2]));
const P = BattleScreen.prototype;
assert.equal(typeof P.jointSteps, "function", "the battle screen must know joint combos");

function fighter(slot, x, y) {
  return {
    f: { slot, name: "f" + slot }, homeX: x, homeY: y, x, y, dir: 0, hp: 100, gone: false, hidden: false, hitMarker: 0,
    play(_anim, _now, _loop, onHit) { if (onHit) onHit(1, 1); },
    idle() { return true; }, freeze() {}, homeDir() { return 0; },
  };
}
const fighters = new Map([[0, fighter(0, 600, 400)], [5, fighter(5, 660, 460)], [1, fighter(1, 540, 440)], [10, fighter(10, 200, 150)]]);
const near = (a, t) => Math.hypot(a.x - t.homeX, a.y - t.homeY) < 120;
const home = (a) => a.x === a.homeX && a.y === a.homeY;
const hits = [], banners = [];
const screen = Object.create(P);
Object.assign(screen, {
  fighters, queue: [], vnow: 0, watch: true, quick: false, me: 0, fx: [], turns: 0,
  host: { assets: {}, ui: { texts: [] } },
  showSkill(name) { if (name) banners.push(name); }, skillIcon() {}, popup() {}, hitMark() {},
  applyHit(e) {
    const target = fighters.get(e.target);
    hits.push({ actor: e.actor, together: e.joint > 0 ? [0, 5].every((slot) => near(fighters.get(slot), target)) : null });
  },
});
const joint = { kind: "attack", target: 10, guardian: -1, result: "normal", skill: "合击", joint: 1 };
screen.onTurn({ turn: 1, events: [
  { ...joint, actor: 0, damage: 5, hp: 100 },
  { ...joint, actor: 5, damage: 6, hp: 89 },
  { actor: 1, kind: "attack", target: 10, guardian: -1, result: "normal", damage: 3, hp: 86 },
] });

let now = 0;
for (let guard = 0; screen.queue.length > 0; guard++) {
  assert.ok(guard < 100000, "the turn must finish playing");
  screen.vnow = now;
  if (screen.queue[0](now)) screen.queue.shift();
  now += 16;
}
assert.deepEqual(hits.map((h) => h.actor), [0, 5, 1], "strikes keep the server order");
assert.deepEqual(hits.slice(0, 2).map((h) => h.together), [true, true], "both members stand at the target for each joint strike");
assert.deepEqual(banners, ["合击"], "one combo banner for the group");
for (const a of fighters.values()) assert.ok(home(a), `fighter ${a.f.slot} walked home`);
