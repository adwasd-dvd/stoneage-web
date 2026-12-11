// A capture (BT) plays like the original client's capture states (oft.cpp
// 35..46) on a real BattleScreen driven by its own frame clock: "Capture"
// appears at the hit with the target seized in place and spinning; the
// capturer drags it home slowly; a success shows "Success" at home and the
// target leaves only after the happy motion; a failure shows "Fail", the
// target walks back home and stays in the fight. Both the H5 build and the
// patched v0.2.3 client run this.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.fetch = () => Promise.reject(new Error("no network in the harness"));
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: (t) => ({ width: String(t).length * 12 }), font: "" }) }) };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const { BattleScreen } = await import(pathToFileURL(process.argv[2]));

const ICON = { capture: 26512, success: 26506, fail: 26505 };
const FRAME = 1000 / 60;
const noop = () => false;
const stub = (base) => new Proxy(base, { get: (t, k) => (k in t ? t[k] : noop) });
const fighter = (slot) => ({ slot, name: "f" + slot, sprite: 100000 + slot, level: 1, hp: 100, maxHp: 100, mp: 0, maxMp: 0,
  rideName: "", rideLevel: 0, rideHp: 0, rideMaxHp: 0 });

function play(ok, random) {
  const realRandom = Math.random;
  Math.random = random;
  let music = 0;
  const host = stub({ quick: () => false, auto: () => false, root: "", ui: stub({ texts: [] }), captured: () => { music++; },
    assets: stub({ anim: () => null, tile: () => undefined }) });
  const screen = new BattleScreen(host, { mySlot: 0, watch: true, field: 0, speed: 100, fighters: [0, 10].map(fighter) });
  let now = 1000;
  const frames = [];
  const at = (slot) => screen.fighters.get(slot);
  const snap = () => {
    const a = at(0), t = at(10);
    return { now, ax: a.x, ay: a.y, aHome: Math.hypot(a.x - a.homeX, a.y - a.homeY) < 1,
      tx: t.x, ty: t.y, tHome: Math.hypot(t.x - t.homeX, t.y - t.homeY) < 1, tDir: t.dir, tGone: t.gone, music };
  };
  const tick = (n) => { for (let i = 0; i < n; i++) { screen.frame(now); frames.push(snap()); now += FRAME; } };
  try {
    tick(80); // entry slide
    const popups = [];
    const popup = screen.popup;
    screen.popup = function (f, at0, o) { if (o?.icon) popups.push({ slot: f.f.slot, icon: o.icon, ...snap() }); return popup.call(this, f, at0, o); };
    screen.onTurn({ turn: 1, events: [{ actor: 0, kind: "capture", target: 10, ok, guardian: -1, hp: 100 }] });
    const start = frames.length;
    for (let guard = 0; screen.queue.length > 0; guard++) {
      assert.ok(guard < 20000, "the capture must finish playing");
      tick(1);
    }
    tick(10);
    return { popups, frames: frames.slice(start), at };
  } finally {
    Math.random = realRandom;
  }
}

{
  const { popups, frames, at } = play(true, () => 0.5);
  const [seize, success] = popups;
  assert.deepEqual(popups.map((p) => [p.slot, p.icon]), [[0, ICON.capture], [0, ICON.success]], "Capture at the hit, Success at home");
  assert.ok(seize.tHome && !seize.aHome, "the target is still at its place when it is seized");
  const held = frames.filter((f) => f.now >= seize.now && f.now < seize.now + 8 * FRAME);
  assert.ok(new Set(held.map((f) => f.tDir)).size >= 6, `the seized target spins: ${held.map((f) => f.tDir)}`);
  const dragging = frames.filter((f) => f.now > seize.now && f.now < success.now && !f.tHome);
  assert.ok(dragging.length > 0, "the target is dragged along");
  const pace = Math.hypot(dragging[1].ax - dragging[0].ax, dragging[1].ay - dragging[0].ay);
  assert.ok(pace > 1 && pace < 3, `the drag is slow, about 2 pixels a frame: ${pace}`);
  assert.ok(success.aHome && !success.tGone, "Success shows at home while the target is still beside the capturer");
  const left = frames.find((f) => f.tGone);
  assert.ok(left && left.now - success.now >= 250 * FRAME, `the target leaves after the happy motion: ${left && (left.now - success.now) / FRAME} frames`);
  assert.equal(frames.at(-1).music, 1, "the capture music plays once");
  assert.ok(at(10).gone, "the captured target has left");
}
{
  // Never breaks free on the way: fails at home.
  const { popups, at } = play(false, () => 0.5);
  assert.deepEqual(popups.map((p) => [p.slot, p.icon]), [[0, ICON.capture], [0, ICON.fail]], "Capture, then Fail");
  assert.ok(popups[1].aHome && !popups[1].tHome, "without breaking free the failure shows at home");
  const t = at(10), a = at(0);
  assert.ok(!t.gone && Math.hypot(t.x - t.homeX, t.y - t.homeY) < 1 && t.dir === t.homeDir(), "the target walks back home and stays");
  assert.ok(Math.hypot(a.x - a.homeX, a.y - a.homeY) < 1 && a.dir === a.homeDir(), "the capturer is home facing forward");
}
{
  // Breaks free at the first step of the drag.
  const { popups, at } = play(false, () => 0);
  assert.equal(popups[1]?.icon, ICON.fail, "Fail when the target breaks free");
  assert.ok(!popups[1].aHome, "the target breaks free on the way");
  const t = at(10), a = at(0);
  assert.ok(!t.gone && Math.hypot(t.x - t.homeX, t.y - t.homeY) < 1, "the target walks back home");
  assert.ok(Math.hypot(a.x - a.homeX, a.y - a.homeY) < 1 && a.dir === a.homeDir(), "the capturer walks home after the anger");
}
console.log("capture playback ok");
