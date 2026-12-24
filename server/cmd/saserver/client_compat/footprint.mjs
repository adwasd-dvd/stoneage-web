import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const url = pathToFileURL(process.argv[2]);
const { Field } = await import(url);
const { fillDefaults } = await import(new URL("proto.gen.js", url));
const reply = fillDefaults(JSON.parse(readFileSync(0, "utf8")));
assert.equal(reply.floor, 21003);
const middle = (8 - reply.y1) * (reply.x2 - reply.x1) + 34 - reply.x1;

for (const input of ["key", "click"]) {
  const handlers = {}, moves = [];
  const field = new Field({}, {
    on(t, h) { (handlers[t] ??= []).push(h); },
    send(m) { if (m.t === "Move") moves.push(m.dir); },
  });
  const emit = m => handlers[m.t].forEach(h => h(fillDefaults(m)));
  emit({ t: "Self", id: 1, sprite: 100000, name: "walker" });
  const enter = mapVer => emit({ t: "EnterFloor", floor: reply.floor, width: 64, height: 64, x: 34, y: 7, mapVer });
  enter("previous");
  emit({ ...reply, ver: "previous", walk: reply.walk.slice(0, middle) + "1" + reply.walk.slice(middle + 1) });
  assert.equal(field.canEnter(34, 8), true);
  enter(reply.ver);
  assert.equal(field.loadedAt(34, 8), false);
  emit(reply);
  if (input === "key") field.wantDir = 7;
  else field.target = [34, 8];
  field.update(1000);
  field.update(1500);
  assert.deepEqual(moves, [], input + ": must not walk into the object");
  assert.deepEqual([field.self.x, field.self.y], [34, 7]);
  assert.equal(field.canEnter(34, 8), false);
}
