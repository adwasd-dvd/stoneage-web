import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
let now = 1000;
Object.defineProperty(globalThis, "performance", { value: { now: () => now } });
const url = pathToFileURL(process.argv[2]);
const { Field, MOVE } = await import(url);
const { fillDefaults } = await import(new URL("proto.gen.js", url));

// The fishing village front: the noon door (2,1) and the morning door (3,1)
// stand side by side. Inside, the landing tile (1,2) and (2,2) both lead out.
// On the wire 0 is blocked, 1 plain and 2 a portal.
const OUT = { id: 2000, w: 7, h: 5, walk: "0000000" + "1122111" + "1111111" + "1111111" + "1111111" };
const IN = { id: 2011, w: 4, h: 3, walk: "0211" + "0111" + "0220" };
const NOON = [2, 1], MORNING = [3, 1];

function stage(open, start) {
  const handlers = {}, moves = [], turns = [];
  let map = OUT, at = start, held = [];
  const emit = (t, m) => handlers[t].forEach((h) => h(fillDefaults({ t, ...m })));
  const enter = (m, x, y) => {
    map = m; at = [x, y];
    emit("EnterFloor", { floor: m.id, x, y, width: m.w, height: m.h, step: 260,
      landing: { x2: m.w, y2: m.h, tiles: Array(m.w * m.h).fill(1), objs: Array(m.w * m.h).fill(0), walk: m.walk } });
  };
  const field = new Field({}, {
    on(t, h) { (handlers[t] ??= []).push(h); },
    send(m) {
      if (m.t === "Turn") turns.push(m.dir);
      if (m.t !== "Move") return;
      assert.deepEqual([m.x, m.y], at, "sent from a stale tile");
      at = [m.x + MOVE[m.dir][0], m.y + MOVE[m.dir][1]];
      moves.push(`${at}`);
      const here = `${at}`;
      if (s.refuse === here) { s.refuse = ""; at = [m.x, m.y]; held.push(() => emit("PosCorrect", { x: m.x, y: m.y, dir: m.dir })); return; }
      if (map.walk[at[1] * map.w + at[0]] !== "2") return;
      if (map === IN) held.push(() => enter(OUT, ...open));
      else if (here === `${open}`) held.push(() => enter(IN, 1, 2));
      else held.push(() => emit("PosCorrect", { x: at[0], y: at[1], dir: m.dir }));
    },
  });
  const s = { field, moves, turns, refuse: "", key: -1, floor: () => map.id, at: () => [field.self.x, field.self.y],
    put(x, y) { at = [x, y]; field.self.warpTo(x, y, 0); },
    reply() { const h = held; held = []; h.forEach((f) => f()); },
    // One frame sets the held key first, exactly as FieldScreen.frame does.
    run(ms, reply = true) { for (const end = now + ms; now < end;) { now += 16; field.wantDir = s.key; field.update(now); if (reply) s.reply(); } } };
  emit("Self", { id: 1, sprite: 100000, name: "walker" });
  enter(OUT, ...start);
  return s;
}
const dir = (x, y) => MOVE.findIndex((m) => m[0] === x && m[1] === y);
const E = dir(1, 0), S = dir(0, 1), N = dir(0, -1);

// One click on the open door gets in, whichever closed door lies on the way.
for (const [open, start] of [[MORNING, [0, 1]], [NOON, [6, 1]]]) {
  const s = stage(open, start);
  s.field.target = [...open];
  s.run(3000);
  assert.equal(s.floor(), 2011, `stopped at ${s.at()} on the way to ${open}`);
  assert.equal(s.moves.length, new Set(s.moves).size, "a step was sent twice");
  assert.equal(s.moves.at(-1), `${open}`);
}
// The steps keep their normal pace across the closed door.
{
  const s = stage(MORNING, [1, 1]);
  s.field.target = [...MORNING];
  s.run(32);
  assert.deepEqual(s.moves, ["2,1"]);
  s.run(150);
  assert.deepEqual(s.moves, ["2,1"], "the next step left before this one ended");
  s.run(1000);
  assert.equal(s.floor(), 2011);
}
// A closed door that is itself the goal stops there and never retries.
{
  const s = stage(NOON, [3, 3]);
  s.field.target = [...MORNING];
  s.run(5000);
  assert.deepEqual([s.floor(), s.at(), s.field.target], [2000, MORNING, null]);
  assert.equal(s.moves.length, 2);
}
// The first click on a door used before works after walking away with the keys.
for (const open of [MORNING, NOON]) {
  const s = stage(open, [3, 3]);
  s.field.target = [...MORNING];
  s.run(2000);
  if (open === MORNING) { assert.equal(s.floor(), 2011); s.key = E; s.run(300); s.key = -1; }
  assert.equal(s.floor(), 2000);
  s.key = S; s.run(600); s.key = -1; s.run(400);
  const n = s.moves.length;
  s.field.target = [...MORNING];
  s.run(2000);
  assert.ok(s.moves.length > n, "the first click did nothing");
  assert.equal(s.moves.at(-1), `${MORNING}`);
}
// Pressing a key before the step onto a closed door has ended drops that walk
// too, so the next click on the door counts.
{
  const s = stage(NOON, [3, 2]);
  s.field.target = [...MORNING];
  s.run(32);
  assert.deepEqual([s.moves, s.field.target], [["3,1"], MORNING]);
  s.key = S; s.run(300); s.key = -1; s.run(300, true);
  assert.deepEqual(s.at(), [3, 2]);
  const n = s.moves.length;
  s.field.target = [...MORNING];
  s.run(100);
  assert.deepEqual(s.moves.slice(n), ["3,1"], "the first click after the key did nothing");
}
// The same click on the very next frame, with no idle frame in between.
{
  const s = stage(NOON, [3, 2]);
  s.field.target = [...MORNING];
  s.run(32);
  s.key = S;
  while (s.moves.length < 2) s.run(16);
  s.key = -1;
  s.field.target = [...MORNING];
  s.run(400);
  assert.equal(s.moves[2], "3,1", "the click on the next frame did nothing");
}
// A key only interrupts: once released, the interrupted walk does not resume.
{
  const s = stage(MORNING, [0, 4]);
  s.field.target = [6, 4];
  s.run(300);
  s.key = N; s.run(300); s.key = -1;
  const n = s.moves.length;
  s.run(2000);
  assert.deepEqual([s.moves.length, s.field.target], [n, null], "walked on after the key was released");
}
// Following a leader away also drops the old walk.
{
  const s = stage(MORNING, [0, 4]);
  s.field.target = [6, 4];
  s.run(300);
  s.field.follower = true;
  s.run(300);
  s.put(3, 3);
  s.field.follower = false;
  s.run(32);
  s.field.target = [6, 4];
  s.run(3000);
  assert.deepEqual(s.at(), [6, 4], "walked the old route from a new place");
}
// A refused step still gives the walk up, and the next click starts afresh.
{
  const s = stage(MORNING, [3, 4]);
  s.refuse = "3,2";
  s.field.target = [...MORNING];
  s.run(3000);
  assert.deepEqual([s.at(), s.field.target], [[3, 3], null]);
  s.field.target = [...MORNING];
  s.run(3000);
  assert.equal(s.floor(), 2011);
}
// The same holds when the refused step was the one onto the door.
{
  const s = stage(MORNING, [3, 4]);
  s.refuse = "3,1";
  s.field.target = [...MORNING];
  s.run(3000);
  assert.deepEqual([s.floor(), s.at(), s.field.target], [2000, [3, 2], null]);
}
// A click made while the closed door is answering wins over the old goal.
{
  const s = stage(MORNING, [0, 1]);
  s.field.target = [...MORNING];
  while (s.moves.at(-1) !== "2,1") s.run(16, false);
  s.field.target = [2, 4];
  s.run(3000);
  assert.deepEqual([s.floor(), s.at()], [2000, [2, 4]]);
}
// Dropping the goal while the closed door is answering (a paused or finished
// script, a battle) ends the walk there: no further step, no floor change.
for (const drop of [(f) => { f.target = null; }, (f) => { f.target = null; f.path = []; f.pathGoal = ""; }]) {
  const s = stage(MORNING, [1, 1]), point = [...MORNING];
  s.field.target = point;
  s.run(16, false);
  assert.deepEqual([s.moves, s.field.waitingWarp, s.field.target === point], [["2,1"], true, true]);
  drop(s.field);
  s.run(3000);
  assert.deepEqual([s.floor(), s.at(), s.moves], [2000, NOON, ["2,1"]], "a cancelled walk went on");
  s.field.target = [...MORNING];
  s.run(1000);
  assert.equal(s.floor(), 2011, "a new click after the cancel did nothing");
}
// A key held through the door does not carry the player straight out again.
{
  const s = stage(MORNING, [0, 1]);
  s.key = E;
  s.run(4000);
  assert.deepEqual([s.floor(), s.at()], [2011, [1, 2]]);
  s.key = -1; s.run(32); s.key = E; s.run(500);
  assert.equal(s.floor(), 2000, "a new press may leave");
  // Holding on past an ordinary first step may reach another door.
  const t = stage(MORNING, [3, 3]);
  t.key = N; t.run(3000);
  assert.deepEqual([t.floor(), t.at(), t.moves.at(-1)], [2000, MORNING, "1,0"]);
}
// Letting go while the door is still answering ends that press, even though no
// step may be taken yet. Pressing again, before the answer or on the first frame
// after landing, is a new press: exactly one step, and only from the new place.
for (const again of ["before", "after", "held", "released"]) for (const wait of [16, 160]) {
  const s = stage(MORNING, [2, 2]);
  s.put(...NOON);
  s.key = E;
  s.run(16, false);
  assert.deepEqual([s.moves, s.field.waitingWarp], [["3,1"], true]);
  s.key = again === "held" ? E : -1;
  s.run(wait, false);
  if (again === "before") { s.key = E; s.run(wait, false); }
  assert.deepEqual(s.moves, ["3,1"], "stepped before the floor change was answered");
  s.reply();
  assert.deepEqual([s.floor(), s.at()], [2011, [1, 2]]);
  if (again === "after") s.key = E;
  s.run(1500, false);
  assert.deepEqual(s.moves.slice(1), again === "before" || again === "after" ? ["2,2"] : [], `pressed ${again}`);
}
// The same while the player may not walk (a stall is open) right after landing.
{
  const s = stage(MORNING, [2, 2]);
  s.put(...NOON);
  s.key = E;
  s.run(32);
  assert.equal(s.floor(), 2011);
  s.field.locked = true;
  s.key = -1; s.run(32);
  s.field.locked = false;
  s.key = E; s.run(500, false);
  assert.deepEqual(s.moves, ["3,1", "2,2"], "a press after the stall did nothing");
}
