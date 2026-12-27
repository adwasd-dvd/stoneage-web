// Window texts must stay inside their frames (#2763): the family motto in the
// left column, the stall hints inside the stall window.
import assert from "node:assert/strict";
import path from "node:path";
import { pathToFileURL } from "node:url";

const width = (text) => [...text].reduce((n, ch) => n + (ch.charCodeAt(0) < 0x100 ? 8 : 14), 0);
globalThis.localStorage = { getItem: () => null, setItem() {} };
globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: (t) => ({ width: width(String(t)) }) }) }) };
const load = (name) => import(pathToFileURL(path.join(process.argv[2], name + ".js")));
const { FamilyWindow } = await load("family");
const { VendorWindow } = await load("vendor");

function record() {
  const texts = [];
  const ui = new Proxy({ texts, mouse: {}, text: (x, y, text) => { texts.push({ x, y, text }); return false; } },
    { get: (o, k) => k in o ? o[k] : () => false });
  return ui;
}

for (const rule of ["", "短", "支持酸菜饺子、酸菜包子、酸菜馅饼、酸菜火锅、等等。", "字".repeat(72), "字".repeat(24) + "。", "字".repeat(120), "a".repeat(120),
  "字".repeat(23) + "！！看", "字".repeat(24) + "！！看", "字".repeat(22) + "……！！！看", "字".repeat(23) + "，" + "字".repeat(22) + "！？」看",
  "a" + "字".repeat(23) + "。”看", "字" + "！".repeat(30), "！".repeat(120), ("字" + "！".repeat(12)).repeat(9), ("字".repeat(23) + "！！").repeat(4)]) {
  const ui = record(), rects = [];
  const win = new FamilyWindow({ ui, walking: () => false, pets: () => [], family: () => null, status: () => null, now: () => 0 });
  Object.assign(win, { x0: () => 100, y0: () => 100, ownLeader: () => false, inFamily: () => true, drawPetAnim() {},
    detail: { name: "族", leader: "长", members: 1, rule, sprite: 0, pet: "", petSprite: 0, face: 0 } });
  win.drawDetail(rects);
  const rows = ui.texts.filter((t) => t.y >= 250);
  assert.equal(rows.map((t) => t.text).join(""), rule, "the whole motto is shown");
  for (const t of rows) assert.ok(t.x >= 110 && t.x + width(t.text) <= 455 && t.y + 14 <= 350, `motto leaves the column: ${JSON.stringify(t)}`);
  // Runs longer than a row can carry have to break somewhere; the whole motto comes first.
  if (!/[，。、；：！？）」』”]{12}/.test(rule)) for (const t of rows) assert.ok(!/^[，。、；：！？）」』”]/.test(t.text), `a row starts with punctuation: ${t.text}`);
  rows.forEach((t, i) => assert.ok(i === 0 || t.y - rows[i - 1].y >= 15, "rows overlap"));
}

{
  const ui = record(), rects = [];
  const win = new VendorWindow({ ui, items: () => [], pets: () => [], ridePet: () => -1 });
  Object.assign(win, { open: true, mode: "setup" });
  win.frame(rects, false);
  const [[left, top, right, bottom]] = rects;
  assert.ok(ui.texts.some((t) => t.text.includes("欢迎光临")) && ui.texts.some((t) => t.text.includes("守护兽")));
  for (const t of ui.texts) {
    assert.ok(t.x >= left + 22 && t.x + width(t.text) <= right - 22 && t.y >= top && t.y + 14 <= bottom, `stall text leaves the window: ${t.text}`);
  }
}
