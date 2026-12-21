// NODE_PATH pointing at Playwright, then node client/test/map-overlay.cjs
const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { stripTypeScriptTypes } = require("node:module");
const { chromium } = require("playwright");

(async () => {
  const source = stripTypeScriptTypes(readFileSync(require.resolve("../src/ui.ts"), "utf8"));
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    const results = await page.evaluate(async code => {
      const { Ui, Mouse, drawOverlay } = await import(URL.createObjectURL(new Blob([code], { type: "text/javascript" })));
      const ui = new Ui(null, new Mouse());
      const canvas = document.createElement("canvas");
      canvas.width = 800;
      canvas.height = 600;
      const ctx = canvas.getContext("2d");
      function pixels(x, y, channel) {
        const data = ctx.getImageData(x, y, x === 0 ? 12 : 75, 18).data;
        return data.some((v, i) => i % 4 === channel && v > 128);
      }
      function frame(rect, open) {
        const [left, top] = rect, x = left + 5, y = top + 10;
        ui.begin();
        ctx.clearRect(0, 0, 800, 600);
        const layer = ui.mapLayer;
        layer.texts.push({ x, y, text: "NPC", color: "red" });
        layer.boxes.push({ x1: x, y1: y + 22, x2: x + 75, y2: y + 40, color: "red", fill: true });
        layer.texts.push({ x: 0, y: 208, text: "M".repeat(70), color: "red" });
        if (open) {
          layer.rects = [rect, [x, y, x + 75, y + 18]]; // overlapping windows must stay opaque
          ui.text(x, y + 44, "Panel", "lime");
        }
        drawOverlay(ctx, ui);
        return [pixels(x, y, 0), pixels(x, y + 22, 0), pixels(x, 208, 0),
          pixels(x, y + 44, 1), pixels(0, 208, 0)];
      }
      // Use the actual tiled window and hit blocker with synthetic tile metadata.
      ui.assets = {
        tile: n => n, image: () => ({ page: 0, ox: -32, oy: -24, w: 64, h: 48 }),
        page: () => ({}),
      };
      function modalFrame(open) {
        ui.begin();
        ctx.clearRect(0, 0, 800, 600);
        ui.mapLayer.texts.push({ x: 0, y: 208, text: "M".repeat(70), color: "red" });
        ui.image(1, 32, 216); // already drawn map tile must not clip the outside text
        ui.text(330, 262, "History", "blue");
        ui.box(0, 228, 420, 235, "blue", true);
        ui.drawModalLayer(() => {
          if (!open) return;
          ui.hitBox(0, 0, 800, 600, "modal-block", false);
          ui.window(320, 192, 3, 2);
          ui.text(330, 240, "Dialog", "lime");
        });
        drawOverlay(ctx, ui);
        return [pixels(330, 208, 0), pixels(0, 208, 0), pixels(330, 240, 1),
          pixels(330, 262, 2), pixels(330, 228, 2), pixels(0, 228, 2)];
      }
      const modal = [modalFrame(true), modalFrame(false)];
      // Items, game settings and trade at 800 × 600.
      const panels = [[525, 4, 796, 444], [16, 16, 208, 256], [90, 72, 710, 528]]
        .map(rect => [frame(rect, true), frame(rect, false)]);
      return { panels, modal };
    }, source);
    assert.deepEqual(results.modal, [[false, true, true, false, false, true], [true, true, false, true, true, true]]);
    for (const [open, closed] of results.panels) {
      assert.deepEqual(open, [false, false, false, true, true]);
      assert.deepEqual(closed, [true, true, true, false, true]);
    }
  } finally {
    await browser.close();
  }
})();
