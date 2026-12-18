import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
globalThis.localStorage = { getItem: () => null, setItem() {} };
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: () => ({ width: 42 }) }) }) };
const { FieldPanel } = await import(pathToFileURL(process.argv[2]));
let hidden = true, walking = false, requests = 0;
const labels = [];
const ui = { quads: [], mouse: {}, image() {}, box() {}, hovered: () => false,
  hitBox: () => false, clicked: id => id === "fp-ride-query", text(x,y,label) { labels.push(label); } };
const panel = new FieldPanel({ ui, hidden: () => hidden, walking: () => walking,
  inParty: () => false, mailLamp: () => false, broadcast: () => false, floor: () => 100,
  rideQuery: () => ++requests });
panel.pushAt = -1000;
panel.frame([]);
assert.deepEqual(labels, []);
hidden = false;
walking = true;
panel.frame([]);
assert.equal(requests, 0);
walking = false;
const rects = [];
panel.frame(rects);
assert.ok(rects.some(([x,y,r,b]) => x===207 && y===5 && r===283 && b===37));
assert.equal(requests, 1);
panel.frame([]);
assert.equal(requests, 1);
assert.deepEqual(labels, Array(3).fill("骑宠查询"));

let handoffs = 0;
ui.clicked = id => id === "fp-leader";
panel.host.partyLeader = () => handoffs++;
panel.pushAt = -1000;
panel.frame([]);
assert.equal(handoffs, 0);
panel.host.inParty = () => true;
panel.frame([]);
panel.frame([]);
assert.equal(handoffs, 1);
assert.equal(labels.at(-1), "换队长");
