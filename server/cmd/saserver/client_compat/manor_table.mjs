// The manor occupancy table keeps three fixed columns whatever the family names
// are, and every other wide window is drawn exactly as before (#2763, #2764).
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

// A proportional font: W is wide, i is narrow, a half-width space is narrower than a digit.
const width = (text) => [...text].reduce((n, ch) => n + (ch.charCodeAt(0) > 0xff ? 14 : /[W@]/.test(ch) ? 13.5 : /[iIl .]/.test(ch) ? 4 : 8), 0);
const dir = process.argv[2], main = fs.readFileSync(path.join(dir, "main.js"), "utf8");
const pick = (name) => {
  const start = main.indexOf(`\nfunction ${name}(`);
  assert.ok(start >= 0, `missing ${name}`);
  return main.slice(start, main.indexOf("\n}\n", start) + 3);
};

// draw returns the texts, the window box and the replies; click presses one control.
let draw;
const recorder = (click) => {
  const texts = [];
  let box;
  return { texts, box: () => box, ui: {
    window: (x, y, w, h) => { box = { left: x, top: y, right: x + w * 64, bottom: y + h * 48 }; },
    text: (x, y, text, color, id) => { texts.push({ x, y, text, id }); return id !== undefined && id === click; },
  } };
};
if (!main.includes("\nfunction drawWideWindow(")) { // some older builds have serverwindow.js without the drawing
  globalThis.document = { createElement: () => ({ getContext: () => ({ measureText: (t) => ({ width: width(String(t)) }) }) }) };
  const { drawWideWindow, npcWindowLines } = await import(pathToFileURL(path.join(dir, "serverwindow.js")));
  draw = (win, click) => {
    const r = recorder(click), button = drawWideWindow(r.ui, { lines: npcWindowLines(win.text, 58), page: 0, win });
    return { texts: r.texts, box: r.box(), replies: button ? [button] : [] };
  };
} else {
  draw = (win, click) => {
    const r = recorder(click), replies = [];
    new Function("win", "ui", "app", "measure", "FONT", "NPC_BTN", "keyPressed", "modal",
      pick("npcWindowLines") + pick("drawWideWindow") + "drawWideWindow(win);")(
      win, r.ui, { net: { send: (m) => replies.push(m.button) } }, width, {}, ["确  定", "取  消", "确  定", "取  消", "上一页", "下一页"], new Set(), {});
    return { texts: r.texts, box: r.box(), replies };
  };
}

const cells = (s) => [...s].reduce((n, ch) => n + (ch.codePointAt(0) > 0xff ? 2 : 1), 0);
const pad = (s, n) => { n = Math.max(1, n - cells(s)); return s + "　".repeat(n >> 1) + " ".repeat(n % 2); };
const runes = (s, n) => s + " ".repeat(Math.max(0, n - [...s].length));
const NAMES = ["萨姆吉尔", "玛丽娜丝", "加加", "卡鲁它那", "伊甸", "塔耳塔", "尼克斯", "弗烈顿", "亚伊欧", "瑞尔亚斯"].map((n) => n + "庄园");
const TITLE = "               『庄园占据时间表』\n";
const NONE = "没有任何家族";
// The current line format, and the one older servers send.
const FORMATS = {
  now: (m, f, d) => pad(m, 14) + (d ? pad(f, 18) + d : f),
  old: (m, f, d) => `${runes(m, 14)} ${runes(f, 16)} ${d}`,
};
const time = (d, h) => `已占据 ${d} 天 ${h} 小时`;
const CASES = {
  screenshot: { 1: ["酸菜神教", time(7, 19)] },
  unowned: {},
  names: { 0: ["W".repeat(16), time(106751, 23)], 1: ["i".repeat(16), time(0, 23)], 2: ["八个汉字家族全名", time(1, 0)],
    3: ["I家", time(0, 0)], 4: ["Ié家", time(10000, 23)], 5: ["酸菜 7 天", time(3, 4)], 6: ["已占据 7 天", time(12, 5)],
    7: ["加加庄园　小时", time(5, 6)], 8: ["没有任何家族", time(8, 9)], 9: ["123 小时", time(1, 1)] },
};
for (const [format, line] of Object.entries(FORMATS)) {
  for (const [name, owned] of Object.entries(CASES)) {
    const want = NAMES.map((m, i) => [m, ...(owned[i] ?? [NONE, ""])]);
    const win = { id: 0, seq: -1, kind: "widemessage", buttons: 1, text: TITLE + want.map((r) => "\n" + line(...r)).join("") };
    const { texts, box, replies } = draw(win);
    const label = `${format}/${name}`;
    assert.deepEqual(replies, [], label);
    assert.equal(texts.shift().text.trim(), TITLE.trim(), label);
    const ok = texts.pop();
    assert.equal(ok.id, "npc-btn0", label);
    const rows = [];
    for (const t of texts) (rows.at(-1)?.[0].y === t.y ? rows.at(-1) : (rows.push([]), rows.at(-1))).push(t);
    assert.deepEqual(rows.map((r) => r.map((t) => t.text)), want.map((r) => r.filter(Boolean)), `${label}: every field stays whole on its own row`);
    for (const row of rows) {
      row.forEach((t, k) => {
        assert.equal(t.x, [139, 243, 483][k], `${label}: column ${k} moved for ${t.text}`);
        assert.ok(t.x + width(t.text) <= (k === 2 ? box.right - 27 : [0, 243, 483][k + 1] - 4), `${label}: ${t.text} runs into the next column`);
      });
    }
    assert.ok(rows.at(-1)[0].y + 20 <= ok.y && ok.y + 18 <= box.bottom - 12, `${label}: rows clear the button and the button clears the frame`);
    assert.deepEqual(draw(win, "npc-btn0").replies, [1], `${label}: OK still answers the window once`);
  }
}

// Other wide windows, and anything that only resembles the table, stay plain lines.
const row = FORMATS.now("加加庄园", "酸菜神教", time(7, 19));
for (const win of [
  { id: 0, seq: 5, text: TITLE + "\n" + row },
  { id: 9, seq: -1, text: TITLE + "\n" + row },
  { id: 0, seq: -1, text: "强者表\n\n" + row },
  { id: 0, seq: -1, text: TITLE + "\n" + row + "\n说明：每日更新" },
  { id: 0, seq: -1, text: TITLE + "\n" + FORMATS.now("加加庄园", "W".repeat(18), time(7, 19)) }, // wider than the column
]) {
  const { texts } = draw({ kind: "widemessage", buttons: 1, ...win });
  assert.deepEqual(texts.slice(0, -1).map((t) => [t.x, t.text]), win.text.split("\n").filter(Boolean).map((l) => [139, l]), "a plain wide window changed");
}
