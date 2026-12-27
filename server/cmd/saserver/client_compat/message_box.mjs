// The common message box must hold its text and OK inside the frame (#2763).
import assert from "node:assert/strict";
import fs from "node:fs";

const source = fs.readFileSync(process.argv[2], "utf8");
const from = source.indexOf('  if (modal.kind === "msg") {'), to = source.indexOf('  } else if (modal.kind === "npc") {', from);
assert.ok(from >= 0 && to > from, "message box code not found");
const FRAME = 12, GLYPH = 18; // border thickness and line height in pixels
for (let n = 1; n <= 10; n++) {
  const texts = [];
  let box, pressed = 0;
  const ui = {
    window: (x, y, w, h) => { box = { x, y, bottom: y + h * 48, right: x + w * 64 }; },
    text: (x, y, text) => { texts.push([x, y, text]); },
    textButton: (x, y, text) => { texts.push([x, y, text]); pressed++; return false; },
  };
  const run = new Function("modal", "ui", "measure", "FONT", "keyPressed", source.slice(from, to) + "  }");
  run({ kind: "msg", lines: Array.from({ length: n }, (_, i) => "line" + i) }, ui, (s) => s.length * 14, {}, new Set());
  assert.equal(texts.length, n + 1);
  assert.equal(pressed, 1);
  for (const [x, y, text] of texts) {
    assert.ok(y >= box.y + FRAME && y + GLYPH <= box.bottom - FRAME && x > box.x && x < box.right,
      `${n} lines: ${text} at ${y} leaves the frame ${box.y}-${box.bottom}`);
  }
}
