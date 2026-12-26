// A click where sprites overlap must pick the one drawn on top (#2746), no
// matter which entered the view first. Picking still uses whole sprite
// rectangles, so transparent corners stay clickable.
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const url = pathToFileURL(process.argv[2]);
const { Field } = await import(url);
const { fillDefaults } = await import(new URL("proto.gen.js", url));

// Static sprites: the hundreds digit picks the box, the rest names the owner.
const BOX = {
  10: { ox: -22, oy: -80, w: 44, h: 84 },    // person, pet or board
  11: { ox: -70, oy: -80, w: 140, h: 84 },   // large mount
  12: { ox: -20, oy: -40, w: 40, h: 44 },    // item on the ground
  20: { ox: -100, oy: -150, w: 200, h: 160 }, // map object
  256: { ox: -150, oy: -50, w: 300, h: 300 }, // battle mark
};
const assets = {
  tile: (n) => n, anim: () => null, page: () => ({}), flat: () => false, footprint: () => [1, 1],
  image: (n) => BOX[Math.floor(n / 100)] && { page: 0, set: 0, x: n, y: 0, ...BOX[Math.floor(n / 100)] },
};
const SIZE = 20, HOME = [10, 10]; // drawn at (400, 324)
const actor = (id, kind, x, y, box = 10) => ({ id, kind, name: kind + id, sprite: box * 100 + id, x, y, dir: 0, level: 1 });

function stage(objs, building) {
  const handlers = {};
  const field = new Field(assets, { on(t, h) { (handlers[t] ??= []).push(h); }, send() {} });
  const emit = (t, m) => handlers[t].forEach((h) => h(fillDefaults({ t, ...m })));
  const cells = Array(SIZE * SIZE).fill(0);
  if (building) cells[building[1] * SIZE + building[0]] = 2000;
  emit("Self", { id: 1, sprite: 1001, name: "self" });
  emit("EnterFloor", { floor: 7, x: HOME[0], y: HOME[1], width: SIZE, height: SIZE, step: 260,
    landing: { x2: SIZE, y2: SIZE, tiles: Array(SIZE * SIZE).fill(0), objs: cells, walk: "1".repeat(SIZE * SIZE) } });
  for (const o of objs) emit("ObjAppear", { objs: [o] });
  return field;
}
const draw = (field) => field.build(5000, 800, 600, []);
const covers = (q, [x, y]) => x >= q.x && x < q.x + q.w && y >= q.y && y < q.y + q.h;
const topSprite = (field, at) => draw(field).filter((q) => q.u < 2000 && q.u !== 1001 && covers(q, at)).at(-1)?.u;

const npc = actor(2, "npc", 10, 8);
const AT = [336, 230], LOW = [336, 260];
const cases = {
  "villager before a player": [npc, actor(3, "player", 11, 7), AT, 2],
  "player before a villager": [npc, actor(3, "player", 9, 9), LOW, 3],
  "villager on an item": [npc, actor(4, "item", 10, 8, 12), LOW, 2],
  "villager on stone": [npc, actor(4, "gold", 10, 8, 12), LOW, 2],
  "villager before a pet": [npc, actor(5, "pet", 11, 7), AT, 2],
  "pet before a villager": [npc, actor(5, "pet", 9, 9), LOW, 5],
  "villager before a board": [npc, actor(6, "npc", 11, 7), AT, 2],
  // The building at (11, 10) hides 8 but not 7, so 7 is drawn last although it stands further back.
  "building between two mounts": [actor(7, "npc", 10, 7, 11), actor(8, "player", 11, 9, 11), [350, 230], 7, [11, 10]],
  "same mounts, no building": [actor(7, "npc", 10, 7, 11), actor(8, "player", 11, 9, 11), [350, 230], 8],
};
const failed = [];
const check = (name, got, want) => { try { assert.deepEqual(got, want); } catch { failed.push(`${name}: got ${got}, want ${want}`); } };

for (const [name, [a, b, at, want, building]] of Object.entries(cases)) {
  for (const objs of [[a, b], [b, a]]) {
    const label = `${name}, ${objs[1].kind} ${objs[1].id} arrives last`, field = stage(objs, building);
    // The scene itself must be what the name says, or the case proves nothing.
    assert.equal(topSprite(field, at), [a, b].find((o) => o.id === want).sprite, label + ": drawn on top");
    check(label, field.actorAt(...at)?.id, want);
  }
}

// Controls: these already hold and must stay.
for (const objs of [[npc, actor(3, "player", 10, 8)], [actor(3, "player", 10, 8), npc]]) { // same tile: the later arrival is on top
  const field = stage(objs);
  assert.equal(topSprite(field, AT), objs[1].sprite);
  check("same tile", field.actorAt(...AT)?.id, objs[1].id);
}
{
  const field = stage([npc]);
  draw(field);
  const hit = (x, y) => field.actorAt(x, y)?.id;
  check("whole rectangle", [hit(314, 196), hit(357, 279), hit(313, 196), hit(314, 195), hit(358, 279), hit(357, 280)],
    [2, 2, undefined, undefined, undefined, undefined]);
  check("empty ground", hit(600, 500), undefined);
  check("own character", hit(400, 300), undefined);
  field.actors.get(2).battle = 1;
  assert.equal(draw(field).filter((q) => covers(q, AT)).at(-1).u, 25610, "mark drawn on top");
  check("mark over the villager", hit(...AT), 2);
  check("mark beside the villager", hit(250, 230), undefined);
}
{
  const field = stage([npc, actor(3, "player", 9, 9)]);
  field.hideOthers = true;
  draw(field);
  check("hidden player", field.actorAt(...LOW)?.id, 2);
  field.hideOthers = false;
  draw(field);
  check("shown again", field.actorAt(...LOW)?.id, 3);
  field.actors.delete(3);
  draw(field);
  check("player left", field.actorAt(...LOW)?.id, 2);
}
assert.equal(failed.length, 0, "\n" + failed.join("\n"));
