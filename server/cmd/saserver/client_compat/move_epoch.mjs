import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const url = pathToFileURL(process.argv[2]);
const { Field } = await import(url);
const { fillDefaults } = await import(new URL("proto.gen.js", url));

for (const floor of [21003, 5106]) {
  const handlers = {}, moves = [];
  const field = new Field({}, {
    on(t, h) { (handlers[t] ??= []).push(h); },
    send(m) { if (m.t === "Move") moves.push(JSON.parse(JSON.stringify(m))); },
  });
  const emit = (t, msg) => handlers[t].forEach(h => h(fillDefaults({ t, ...msg })));
  const landing = { x2: 1, y2: 4, tiles: [1,1,1,1], objs: [0,0,0,0], walk: "1111" };
  const enter = (floor, y, moveEpoch) => emit("EnterFloor", { floor, x: 0, y, width: 1, height: 4, moveEpoch, landing });
  emit("Self", { id: 1, sprite: 100000, name: "walker" });
  enter(21003, 2, 11);
  field.wantDir = 7;
  field.update(1000);
  enter(floor, 0, 12);
  field.wantDir = 7;
  field.update(1010);
  field.wantDir = -1;
  field.update(2010);
  assert.deepEqual(moves, [
    { t: "Move", x: 0, y: 2, dir: 7, moveEpoch: 11 },
    { t: "Move", x: 0, y: 0, dir: 7, moveEpoch: 12 },
  ]);
  assert.deepEqual([field.self.x, field.self.y], [0, 1]);
  emit("PosCorrect", { x: 0, y: 0, dir: 7 });
  assert.equal(field.self.y, 0);
  enter(floor, 0, undefined);
  field.wantDir = 7;
  field.update(3010);
  assert.deepEqual(moves[2], { t: "Move", x: 0, y: 0, dir: 7 });
}
