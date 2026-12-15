import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

globalThis.localStorage = { getItem: () => null, setItem() {} };
const { FamilyWindow } = await import(pathToFileURL(process.argv[2]));

for (const schedule of ["无挑战排程", "1/2 20:00【石器时代二线】\n乙乙乙乙乙乙乙乙 ｖｓ 甲甲甲甲甲甲甲甲"]) {
  const texts = [], rects = [];
  let closing = false;
  const ui = {
    mouse: {}, window() {},
    text(x, y, label, color, key) {
      texts.push({ x, y, label });
      return closing && key === "fm-info-close";
    },
  };
  const win = new FamilyWindow({ ui, walking: () => false });
  const text = `甲|8|甲族长|1|100|80|3|0|${schedule}|123|45|0`;
  assert.ok(win.onWindow({ t: "NpcWindow", kind: "fmdetail", id: 0, seq: 0, buttons: 1, text }));
  win.frame(rects, false);
  const [[left, top, right, bottom]] = rects;
  const rows = schedule.split("\n");
  assert.equal(bottom - top, (rows.length === 2 ? 7 : 6) * 48);
  for (const label of [...rows, "家族气势：123", "个人气势：45", "  离  开  "]) {
    const t = texts.find(item => item.label === label);
    assert.ok(t, label);
    assert.ok(t.x >= left && t.x + 14 * label.length <= right && t.y >= top && t.y + 16 < bottom);
    if (rows.length === 2 && rows.includes(label)) {
      assert.ok(texts.every(other => other === t || Math.abs(other.y - t.y) >= 16));
    }
  }
  closing = true;
  win.frame([], false);
  assert.ok(!win.open);
}
