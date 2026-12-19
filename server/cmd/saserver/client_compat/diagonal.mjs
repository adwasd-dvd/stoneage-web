import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const url = pathToFileURL(process.argv[2]);
const { Field } = await import(url);
const { fillDefaults } = await import(new URL("proto.gen.js", url));

function walk(east, north, input, target = "1") {
  const handlers = {}, moves = [];
  const field = new Field({}, {
    on(t, h) { (handlers[t] ??= []).push(h); },
    send(m) { if (m.t === "Move") moves.push(m.dir); },
  });
  const emit = (t, msg) => handlers[t].forEach(h => h(fillDefaults({ t, ...msg })));
  emit("Self", { id:1, sprite:100000, name:"walker" });
  // Only four known tiles. A blocked edge must not mark the target visited.
  const landing = { x2:2, y2:2, tiles:[1,1,1,1], objs:[0,0,0,0], walk:north + target + "1" + east };
  emit("EnterFloor", { floor:100, width:2, height:2, x:0, y:1, name:"test", landing });
  if (input === "bfs") return field.findPath(0, 1, 1, 0);
  if (input === "key") field.wantDir = 4;
  else field.target = [1, 0];
  field.update(1000);
  if (input === "click") field.update(1500);
  assert.deepEqual([field.self.x, field.self.y], moves.length ? [1, 0] : [0, 1]);
  assert.equal(field.waitingWarp, target === "2" && moves.length > 0);
  return moves;
}

for (const input of ["key", "click", "bfs"]) {
  assert.deepEqual(walk("0", "0", input), []);
  assert.deepEqual(walk("1", "0", input), input === "key" ? [] : [5, 3]);
  assert.deepEqual(walk("0", "1", input), input === "key" ? [] : [3, 5]);
  assert.deepEqual(walk("1", "1", input), [4]);
  assert.deepEqual(walk("1", "1", input, "2"), [4]);
}
