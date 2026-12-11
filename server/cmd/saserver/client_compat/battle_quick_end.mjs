// A quick battle that has received its result stays on its invisible battle
// screen while the assist's quick combat log still replays the fight; it
// finishes (result, auto-drop, BattleDone) on the first frame after the log
// is done. Both the H5 build and the patched v0.2.3 client run this.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.fetch = () => Promise.reject(new Error("no network in the harness"));
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: (t) => ({ width: String(t).length * 12 }), font: "" }) }) };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const { BattleScreen } = await import(pathToFileURL(process.argv[2]));

const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
const fighter = (slot) => ({ slot, name: "f" + slot, sprite: 100000 + slot, level: 1, hp: 100, maxHp: 100, mp: 0, maxMp: 0,
  rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0 });

for (const hooked of [true, false]) {
  let replaying = true;
  const finished = [];
  const base = { quick: () => true, auto: () => true, root: "", ui: stub({ texts: [] }), finish: (end) => finished.push(end),
    assets: stub({ anim: () => null, tile: () => undefined }), aiSettings: () => ({}), pets: () => null,
    inventory: () => ({ items: [] }), aiMemory: () => stub({}) };
  if (hooked) base.quickReplaying = () => replaying;
  const screen = new BattleScreen(stub(base), { mySlot: 0, watch: true, field: 0, speed: 100, fighters: [0, 10].map(fighter) });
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
console.log("quick battle end ok");
