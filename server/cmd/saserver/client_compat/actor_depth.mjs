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
