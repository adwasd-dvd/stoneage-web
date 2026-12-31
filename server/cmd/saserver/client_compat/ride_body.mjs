// A player who mounts, turns or starts walking while the riding art is still
// loading keeps one visible, clickable body (#2778). Uses the served field and
// asset modules; only textures and the network are stand-ins.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
let clock = 0;
Object.defineProperty(performance, "now", { value: () => clock });
console.warn = () => {};
const url = pathToFileURL(process.argv[2]);
const { Field } = await import(url);
const { Assets } = await import(new URL("assets.js", url));
const { fillDefaults } = await import(new URL("proto.gen.js", url));

const FOOT = 100121, FOOT2 = 100122, RIDE = 101064, RIDE2 = 101060, ABSENT = 101999, GONE = 101000, NPC = 100900;
const STAND = 3, WALK = 4, SIZE = 40, HOME = [20, 20], AT = [20, 22];
const settle = () => new Promise(setImmediate);

// Image id = sprite * 1000 + dir * 100 + action * 10 + frame. A riding action
// has its even and odd frames on different pages, as 101060 does.
const spriteOf = image => Math.floor(image / 1000);
const pageOf = image => {
  const sprite = spriteOf(image), key = Math.floor(image / 10) % 100 + (sprite % 100) * 100;
  return key * 2 + (sprite > 101000 ? image % 2 : 0);
};
const pagesOf = (sprite, dir, type) => [0, 1, 2, 3].map(f => pageOf(sprite * 1000 + dir * 100 + type * 10 + f));

function stage() {
  const waiting = new Map(), requests = new Map(), timers = [], handlers = {};
  const renderer = { deleteTexture() {}, loadTexture: src => new Promise((ok, fail) => {
    const page = Number(src.match(/(\d+)\.png/)[1]);
    requests.set(page, (requests.get(page) ?? 0) + 1);
    waiting.set(page, { ok: () => ok({ w: 1, h: 1, indexed: true, page }), fail: () => fail(new Error("interrupted")) });
  }) };
  globalThis.setTimeout = (fn, ms = 0) => { timers.push({ at: clock + ms, fn }); };
  const assets = new Assets("/assets/", renderer);
  assets.manifest = { pageFormat: "png", chunkShift: 12 };
  assets.index = {};
  assets.tile = n => n;
  assets.image = id => spriteOf(id) === GONE ? null : ({ set: 0, page: pageOf(id), x: id, y: 0, w: 40, h: 80, ox: -20, oy: -76 });
  const defs = new Map();
  assets.anim = id => {
    if (id < 100000 || id === ABSENT) return null;
    if (!defs.has(id)) defs.set(id, { id, pages: [], actions: [0, 1, 2, 3, 4, 5, 6, 7].flatMap(dir => [STAND, WALK].map(type =>
      ({ dir, type, ticks: 3, frames: [0, 1, 2, 3].map(f => [id * 1000 + dir * 100 + type * 10 + f, 0, 0, 0]) }))) });
    return defs.get(id);
  };
  let field;
  const emit = (t, m) => (handlers[t] ?? []).forEach(h => h(fillDefaults({ t, ...m })));
  const floor = n => emit("EnterFloor", { floor: n, x: HOME[0], y: HOME[1], width: SIZE, height: SIZE, step: 260,
    landing: { x2: SIZE, y2: SIZE, tiles: Array(SIZE * SIZE).fill(0), objs: Array(SIZE * SIZE).fill(0), walk: "1".repeat(SIZE * SIZE) } });
  const join = () => {
    for (const k in handlers) delete handlers[k];
    field = new Field(assets, { on(t, h) { (handlers[t] ??= []).push(h); }, send() {} });
    emit("Self", { id: 1, sprite: 99, name: "self" });
    floor(7);
  };
  join();
  const appear = (sprite, more = {}) => emit("ObjAppear", { objs: [{ id: 2, kind: "player", name: "拾贝", sprite, x: AT[0], y: AT[1], dir: 4, level: 1, action: -1, ...more }] });
  // One drawn frame: the body on screen, and whether its middle picks the player.
  const draw = (id = 2) => {
    clock += 16;
    for (const t of timers.splice(0).filter(t => t.at > clock || (t.fn(), false))) timers.push(t);
    const labels = [], quads = field.build(clock, 800, 600, labels), rect = field.actorRects.find(r => r[0].id === id);
    const q = rect && quads.find(q => q.u > 1e6 && q.x === rect[1] && q.y === rect[2]);
    return { body: q ? spriteOf(q.u) : 0, image: q?.u, tex: q?.tex?.page, at: rect && [rect[1], rect[2]],
      hit: !!rect && field.actorAt(rect[1] + 20, rect[2] + 40)?.id === id, name: labels.some(l => l.text === "拾贝") };
  };
  const run = async (n = 40, id) => { const out = []; for (let i = 0; i < n; i++) { out.push(draw(id)); await settle(); } return out; };
  const land = async (...pages) => { for (const p of pages.flat()) { waiting.get(p)?.ok(); waiting.delete(p); } await settle(); };
  const drop = async (...pages) => { for (const p of pages.flat()) { waiting.get(p)?.fail(); waiting.delete(p); } await settle(); };
  const all = async () => { for (let i = 0; i < 4; i++) { draw(); await settle(); await land([...waiting.keys()]); } };
  const foot = async (sprite = FOOT) => { appear(sprite); await all(); assert.equal(draw().body, sprite); };
  return { wait: ms => { clock += ms; }, emit, appear, draw, run, land, drop, all, foot, floor, join, requests, waiting, get field() { return field; } };
}

const bodies = frames => [...new Set(frames.map(f => f.body))];
const solid = (frames, ...want) => {
  assert.deepEqual(bodies(frames), want);
  assert.ok(frames.every(f => f.hit && f.name), "every frame is clickable");
};
const mount = (s, sprite = RIDE) => s.emit("ObjSprite", { id: 2, sprite });
const failed = [];
const test = async (name, fn) => { try { await fn(); } catch (e) { failed.push(`${name}: ${e.message.split("\n").slice(0, 12).join(" ")}`); } };

for (const order of ["in order", "reversed"]) await test("mount, two pages " + order, async () => {
  const s = stage(); await s.foot(); mount(s);
  const pages = [...new Set(pagesOf(RIDE, 4, STAND))];
  assert.equal(pages.length, 2);
  if (order === "reversed") pages.reverse();
  const early = await s.run(); solid(early, FOOT);
  assert.ok(new Set(early.map(f => f.image)).size > 1, "the old body keeps moving");
  await s.land(pages[0]); solid(await s.run(), FOOT);
  await s.land(pages[1]); solid(await s.run(), RIDE);
  assert.ok(pages.every(p => s.requests.get(p) === 1), "each page is asked for once");
  assert.equal(s.requests.has(pagesOf(RIDE, 0, STAND)[0]), false, "other directions are not fetched");
});

await test("mounting body follows the player", async () => {
  const s = stage(); await s.foot(); const from = s.draw().at; mount(s);
  s.emit("ObjMove", { id: 2, x: AT[0], y: AT[1] - 1, dir: 1 });
  const frames = await s.run(60); solid(frames, FOOT);
  assert.deepEqual(frames.at(-1).at, [from[0] - 32, from[1] - 24]);
  assert.equal(s.field.actorAt(from[0] + 39, from[1] + 79), null, "nothing left where the player stood");
});

for (const what of ["turn", "walk"]) await test(`riding, ${what} with missing pages`, async () => {
  const s = stage(); await s.foot(); mount(s); await s.all(); solid(await s.run(20), RIDE);
  // A walk is renewed before each step ends, or the player would stand again.
  let x = AT[0];
  const go = async (frames, body = RIDE) => {
    const out = [];
    for (let i = 0; i < frames; i += 12) {
      if (what === "walk") s.emit("ObjMove", { id: 2, x: ++x, y: AT[1], dir: 4 });
      else s.emit("ObjTurn", { id: 2, dir: 6 });
      out.push(...await s.run(12));
    }
    solid(out, body);
    return out;
  };
  await go(12);
  const wanted = [...s.waiting.keys()];
  assert.deepEqual(wanted, [...new Set(what === "walk" ? pagesOf(RIDE, 4, WALK) : pagesOf(RIDE, 6, STAND))]);
  await s.drop(wanted); await go(24);
  assert.ok(wanted.every(p => s.requests.get(p) === 1), "no retry before the pause");
  s.wait(2000); await go(12);
  assert.ok(wanted.every(p => s.requests.get(p) === 2), "a failed page is asked for again");
  const target = what === "walk" ? 44 : 63, playing = f => Math.floor(f.image / 10) % 100 === target;
  await s.land(wanted[1]); assert.ok(!(await go(24)).some(playing), "half an action is not shown");
  await s.land(wanted[0]); const after = (await go(36)).filter(playing);
  assert.ok(after.length > 24 && new Set(after.map(f => f.image)).size > 1, "the wanted action plays");
});

await test("first seen riding: no borrowed body, then steady", async () => {
  const s = stage(); s.appear(RIDE);
  assert.deepEqual(bodies(await s.run()), [0]);
  const pages = [...new Set(pagesOf(RIDE, 4, STAND))];
  await s.land(pages[0]);
  const frames = await s.run(); const first = frames.findIndex(f => f.body);
  assert.ok(first >= 0); solid(frames.slice(first), RIDE);
  await s.land(pages[1]); solid(await s.run(), RIDE);
});

await test("a mounting npc keeps its body too", async () => {
  const s = stage(); s.appear(NPC, { kind: "npc" }); await s.all(); mount(s); solid(await s.run(), NPC); await s.all(); solid(await s.run(), RIDE);
});

await test("dismount before the art lands", async () => {
  const s = stage(); await s.foot(); mount(s); await s.run(10);
  mount(s, FOOT); solid(await s.run(5), FOOT); await s.all(); solid(await s.run(), FOOT);
});

await test("dismount never keeps the mount", async () => {
  const s = stage(); await s.foot(); mount(s); await s.all(); solid(await s.run(5), RIDE);
  mount(s, FOOT2); assert.ok(!bodies(await s.run(10)).includes(RIDE)); await s.all(); solid(await s.run(), FOOT2);
});

await test("another mount replaces the first in one step", async () => {
  const s = stage(); await s.foot(); mount(s); await s.all(); await s.run(5);
  mount(s, RIDE2); solid(await s.run(), RIDE); await s.all(); solid(await s.run(), RIDE2);
});

await test("a level-up while waiting keeps the body", async () => {
  const s = stage(); await s.foot(); mount(s); await s.run(5);
  s.appear(RIDE, { level: 2 }); solid(await s.run(), FOOT); await s.all(); solid(await s.run(), RIDE);
});

for (const [what, change] of Object.entries({
  "left and came back": s => { s.emit("ObjDisappear", { ids: [2] }); assert.equal(s.draw().body, 0); s.appear(RIDE); },
  "another player, same id": s => s.appear(RIDE, { name: "别人" }),
  "npc, same id": s => s.appear(RIDE, { kind: "npc" }),
  "changed map": s => { s.floor(8); assert.equal(s.draw().body, 0); s.appear(RIDE); },
  "reconnected": s => { s.join(); s.appear(RIDE); },
})) await test(what, async () => {
  const s = stage(); await s.foot(); mount(s); solid(await s.run(5), FOOT); change(s);
  const frames = await s.run(10); assert.deepEqual(bodies(frames), [0]); assert.ok(frames.every(f => !f.hit));
  await s.all(); assert.deepEqual(bodies(await s.run()), [RIDE]);
});

await test("gone for good: late art draws nothing", async () => {
  const s = stage(); await s.foot(); mount(s); await s.run(5);
  s.emit("ObjDisappear", { ids: [2] }); await s.all(); assert.deepEqual(bodies(await s.run()), [0]);
});

// Everything that is not a mount behaves as shipped.
await test("weapon change and unknown art are untouched", async () => {
  const s = stage(); await s.foot(); mount(s, FOOT2); assert.deepEqual(bodies(await s.run(5)), [0]);
  await s.all(); solid(await s.run(5), FOOT2);
  mount(s, ABSENT); assert.deepEqual(bodies(await s.run(5)), [0]);
  mount(s, GONE); assert.deepEqual(bodies(await s.run(5)), [0]);
  s.appear(NPC, { kind: "npc" }); await s.all(); mount(s, NPC + 1); assert.deepEqual(bodies(await s.run(5)), [0]);
});

if (failed.length) { console.error(failed.join("\n")); process.exit(1); }
console.log("ride body: all cases passed");
