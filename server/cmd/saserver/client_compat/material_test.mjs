import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
globalThis.localStorage = { getItem: () => null, setItem() {} };
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: () => ({ width: 42 }) }) }) };
const { Menus } = await import(pathToFileURL(process.argv[2]));
const m = Object.create(Menus.prototype);
m.statusDetail = true;
m.host = { status: { name: "石头", level: 20, attrs: [0,0,0,0], detail: ["人物能力"] } };
function show(click) {
  const lines = [];
  m.rects = [];
  m.ui = { hitBox() {}, image() {}, window() {}, hovered: () => false,
    text(x,y,t,color,id) { lines.push(t); return id !== undefined && id === click; } };
  m.statusWindow();
  return lines;
}
show("st-material");
assert(show().some(t => t.includes("暂无熟度")));
const exp = m.host.status.materialExp = Array(25).fill(0);
exp[0] = 999; exp[15] = 19400; exp[16] = 2000; exp[24] = 100000;
const first = show("st-material-next");
for (const label of ["石","0%","混乱","19%"]) assert(first.includes(label),label);
assert(!first.includes("风") && !first.includes("木"));
const second = show("st-material-next");
for (const label of ["酒醉","2%","风","100%"]) assert(second.includes(label),label);
assert(!second.includes("混乱"));
assert(show("st-material").includes("石"));
assert(show().includes("人物能力"));
