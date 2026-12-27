// A character on the front row or column of a wide object stands before it; one
// further in or beyond is behind it (map.cpp checkPrioPartsVsChar, #2762).
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const url = pathToFileURL(process.argv[2]);
const { Field } = await import(url);
const { fillDefaults } = await import(new URL("proto.gen.js", url));

const SIZE = 24, AX = 10, AY = 12, OBJECT = 2000, ACTOR = 1002;
const box = { ox: -220, oy: -260, w: 440, h: 300 }; // large enough to overlap every tested cell
function order(w, h, x, y) {
  const handlers = {};
  const assets = {
    tile: (n) => n, anim: () => null, page: () => ({}), flat: () => false, footprint: (n) => n === OBJECT ? [w, h] : [1, 1],
    image: (n) => n === OBJECT ? { page: 0, set: 0, x: n, y: 0, ...box }
      : n === 1001 || n === ACTOR ? { page: 0, set: 0, x: n, y: 0, ox: -22, oy: -80, w: 44, h: 84 } : null,
  };
  const field = new Field(assets, { on(t, f) { (handlers[t] ??= []).push(f); }, send() {} });
  const emit = (t, m) => handlers[t].forEach((f) => f(fillDefaults({ t, ...m })));
  const objs = Array(SIZE * SIZE).fill(0);
  objs[AY * SIZE + AX] = OBJECT;
  emit("Self", { id: 1, sprite: 1001, name: "self" });
  emit("EnterFloor", { floor: 7, x: 12, y: 16, width: SIZE, height: SIZE, step: 260,
    landing: { x2: SIZE, y2: SIZE, tiles: Array(SIZE * SIZE).fill(0), objs, walk: "1".repeat(SIZE * SIZE) } });
  emit("ObjAppear", { objs: [{ id: 2, kind: "npc", name: "npc", sprite: ACTOR, x, y, dir: 0, level: 1 }] });
  const drawn = field.build(5000, 800, 600, []).map((q) => q.u).filter((u) => u === OBJECT || u === ACTOR);
  assert.equal(drawn.length, 2, `both sprites drawn at ${x},${y}`);
  const [ex, ey] = [400 + (x - 12 + y - 16) * 32, 324 + (y - 16 - x + 12) * 24 - 20];
  if (drawn[1] === ACTOR) assert.equal(field.actorAt(ex, ey)?.id, 2, "the visible character is clickable");
  return drawn[1] === ACTOR ? "front" : "behind";
}

const failed = [];
for (const [w, h] of [[1, 1], [3, 1], [1, 3], [2, 2], [3, 2]]) {
  for (let dx = -2; dx <= 4; dx++) for (let dy = -4; dy <= 2; dy++) {
    const near = dy - dx >= 0; // no further from the viewer than the anchor
    const want = near || dx < 0 || dy > 0 || (dy === 0 && dx < w) || (dx === 0 && -dy < h) ? "front" : "behind";
    const got = order(w, h, AX + dx, AY + dy);
    if (got !== want) failed.push(`${w}x${h} at ${dx},${dy}: ${got}, want ${want}`);
  }
}
assert.equal(failed.length, 0, "\n" + failed.join("\n"));

// Real places and sprite boxes: standing on one object must not lift the
// character over another that covers it from in front.
const REAL = {
  10244: { size: [4, 4], ox: -94, oy: -219, w: 189, h: 234 }, 11053: { size: [1, 1], ox: -77, oy: -164, w: 147, h: 192 },
  15709: { size: [4, 4], ox: -97, oy: -228, w: 193, h: 227 }, 24731: { size: [1, 1], ox: -34, oy: -140, w: 67, h: 139 },
  12812: { size: [3, 1], ox: -27, oy: -84, w: 116, h: 102 },
  2001: { ox: -17, oy: -54, w: 34, h: 59 }, 2002: { ox: -19, oy: -52, w: 40, h: 65 }, // hero 100000, doctor 16024
  3000: { size: [1, 1], ox: -220, oy: -260, w: 440, h: 300 }, 3001: { size: [1, 6], ox: -200, oy: -260, w: 400, h: 264 }, // made up
};
function scene(name, objects, [sprite, x, y], want) {
  const handlers = {}, left = x - 12, top = y - 12;
  const field = new Field({
    tile: (n) => n, anim: () => null, page: () => ({}), flat: () => false, footprint: (n) => REAL[n]?.size ?? [1, 1],
    image: (n) => REAL[n] ? { page: 0, set: 0, x: n, y: 0, ...REAL[n] } : null,
  }, { on(t, f) { (handlers[t] ??= []).push(f); }, send() {} });
  const emit = (t, m) => handlers[t].forEach((f) => f(fillDefaults({ t, ...m })));
  const objs = Array(SIZE * SIZE).fill(0);
  for (const [n, ox, oy] of objects) objs[(oy - top) * SIZE + ox - left] = n;
  emit("Self", { id: 1, sprite: 1001, name: "self" });
  emit("EnterFloor", { floor: 7, x: 12, y: 12, width: SIZE, height: SIZE, step: 260,
    landing: { x2: SIZE, y2: SIZE, tiles: Array(SIZE * SIZE).fill(0), objs, walk: "1".repeat(SIZE * SIZE) } });
  emit("ObjAppear", { objs: [{ id: 2, kind: "npc", name: "npc", sprite, x: 12, y: 12, dir: 4, level: 1 }] });
  const got = field.build(5000, 800, 600, []).map((q) => q.u).filter((u) => REAL[u]);
  assert.deepEqual(got, want, name);
  assert.equal(field.actorAt(400, 300)?.id, 2, `${name}: the character is clickable`);
}
const wrong = [];
for (const args of [
  ["61100 (326,190)", [[10244, 326, 193], [11053, 324, 191]], [2001, 326, 190], [2001, 11053, 10244]],
  ["8107 (20,48)", [[15709, 20, 51], [24731, 18, 49]], [2001, 20, 48], [2001, 24731, 15709]],
  ["61100 without the front object", [[10244, 326, 193]], [2001, 326, 190], [10244, 2001]],
  ["6005 doctor", [[12812, 12, 15], [12812, 12, 17], [12812, 12, 19]], [2002, 13, 15], [12812, 2002, 12812, 12812]],
  ["an object elsewhere in between", [[10244, 326, 193], [24731, 314, 181]], [2001, 326, 190], [24731, 10244, 2001]],
  ["two objects underfoot", [[10244, 326, 193], [12812, 325, 190]], [2001, 326, 190], [12812, 10244, 2001]],
  ["a front object already passed", [[11053, 324, 191], [3000, 327, 195], [3001, 326, 195]], [2001, 326, 190], [11053, 3000, 3001, 2001]],
]) try { scene(...args); } catch (e) { wrong.push(e.message); }
assert.equal(wrong.length, 0, "\n" + wrong.join("\n"));
