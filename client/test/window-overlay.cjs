// NODE_PATH pointing at Playwright, then node client/test/window-overlay.cjs <assets> <output>
const assert = require("node:assert/strict");
const { mkdirSync, readFileSync, writeFileSync } = require("node:fs");
const { stripTypeScriptTypes } = require("node:module");
const { join } = require("node:path");
const { chromium } = require("playwright");

(async () => {
  const [assets, out] = process.argv.slice(2);
  mkdirSync(out, { recursive: true });
  const browser = await chromium.launch({ args: ["--enable-unsafe-swiftshader"] });
  try {
    const page = await browser.newPage({ viewport: { width: 800, height: 600 } });
    const origin = "https://windows.invalid";
    await page.route("**/*", route => {
      const url = new URL(route.request().url());
      if (url.origin !== origin) return route.abort();
      const file = url.pathname.slice(1);
      if (!file) return route.fulfill({ contentType: "text/html", body:
        '<style>canvas{position:absolute;inset:0}</style><canvas width="800" height="600"></canvas><canvas width="800" height="600"></canvas>' });
      if (/^(assets|renderer|ui|items|fieldpanel|trade)\.ts$/.test(file)) {
        return route.fulfill({ contentType: "text/javascript",
          body: stripTypeScriptTypes(readFileSync(join(__dirname, "../src", file), "utf8")) });
      }
      if (/^(manifest\.json|tiles\.json|palettes\.png|index\.bin\.gz|pages\/(i8|rgba)\/\d+\.(png|webp))$/.test(file))
        return route.fulfill({ path: join(assets, file) });
      return route.abort();
    });
    await page.goto(origin);
    await page.evaluate(async () => {
      const { Ui, Mouse, drawOverlay } = await import("./ui.ts");
      const { Renderer } = await import("./renderer.ts");
      const { Assets } = await import("./assets.ts");
      const { ItemWindow } = await import("./items.ts");
      const { TradeWindow } = await import("./trade.ts");
      const { FieldPanel } = await import("./fieldpanel.ts");
      const [canvas, overlay] = document.querySelectorAll("canvas");
      const ctx = overlay.getContext("2d");
      const renderer = new Renderer(canvas);
      const assets = new Assets("/", renderer);
      await assets.init();
      const ui = new Ui(assets, new Mouse());
      const host = { ui, canvas, items: () => [], pets: () => [], gold: () => 12345,
        etc: () => 0, hidden: () => true };
      const bag = new ItemWindow(host), settings = new FieldPanel(host), trade = new TradeWindow(host);
      bag.inv.gold = host.gold();
      trade.start("交易伙伴");
      window.drag = async () => {
        const image = 25151;
        const [icon, ox, oy] = await assets.imageCanvas(image);
        const { width: w, height: h } = icon;
        const x = 380, y = 290;
        const drops = [];
        Object.assign(host, { level: () => 1, trans: () => 0, drop: slot => drops.push(slot) });
        bag.open = true;
        bag.inv.items = [{ slot: 9, image, name: "拼图", memo: "" }];
        function paint(mx, my, clicked, modal = false) {
          Object.assign(ui.mouse, { x: mx, y: my, clicked });
          ui.begin();
          bag.frame(ui.mapLayer.rects);
          if (modal || drops.length) ui.drawModalLayer(() => {
            ui.window(272, 228, 4, 3);
            ui.text(x - 32, y - 8, "确认丢弃拼图吗？", "white");
          });
          ui.end();
          renderer.draw(ui.quads, [0, 0, 0]);
          ctx.clearRect(0, 0, 800, 600);
          drawOverlay(ctx, ui);
          return ctx.getImageData(x + ox, y + oy, w, h).data;
        }
        for (let i = 0; i < 100; i++) {
          paint(0, 0, false);
          if (!assets.pending) break;
          await new Promise(resolve => setTimeout(resolve, 40));
        }
        const baseline = paint(x, y, false, true);
        paint(...bag.slotPos(9), true);
        const first = paint(x, y, true);
        const shot = document.createElement("canvas");
        shot.width = 800; shot.height = 600;
        const g = shot.getContext("2d");
        g.drawImage(canvas, 0, 0);
        g.drawImage(overlay, 0, 0);
        const released = paint(x, y, false);
        const expected = icon.getContext("2d").getImageData(0, 0, w, h).data;
        let overlap = 0, mismatches = 0;
        for (let i = 0; i < expected.length; i += 4) {
          if (expected[i + 3] !== 255) continue;
          if (released[i + 3]) overlap++;
          if (expected.slice(i, i + 4).some((v, j) => v !== first[i + j])) mismatches++;
        }
        return { drops, overlap, mismatches, cleared: released.every((v, i) => v === baseline[i]), shot: shot.toDataURL() };
      };
      window.frame = async ([name, x, y, open]) => {
        // Use the same Ui across open and closed frames, including asset warmup.
        for (let attempt = 0; attempt < 100; attempt++) {
          ui.begin();
          const map = ui.mapLayer;
          // Below the visible trade art but inside its larger click target.
          map.texts.push({ x: 166, y: 496, text: "附近聊天", color: "red" });
          for (const [left, top] of [[x, y], [24, 510]]) {
            map.texts.push({ x: left, y: top, text: "村长", color: "red" });
            map.boxes.push({ x1: left, y1: top + 20, x2: left + 70, y2: top + 40, color: "red", fill: true });
            map.texts.push({ x: left + 4, y: top + 22, text: "你好！", color: "white" });
          }
          bag.open = open && name === "bag";
          settings.etcOpen = open && name === "settings";
          trade.open = open && name === "trade";
          for (const panel of [bag, settings, trade]) panel.frame(map.rects);
          ui.drawModalLayer(() => {
            if (!open || name !== "modal") return;
            ui.window(272, 228, 4, 3);
            ui.text(320, 275, "确认继续吗？", "white");
          });
          ui.end();
          if (assets.pending) {
            await new Promise(resolve => setTimeout(resolve, 40));
            continue;
          }
          if (open && !ui.quads.some(q => q.x <= x && q.y <= y && x < q.x + q.w && y < q.y + q.h))
            throw new Error(name + ": missing artwork over the test label");
          renderer.draw(ui.quads, [0.12, 0.23, 0.26]);
          ctx.clearRect(0, 0, 800, 600);
          drawOverlay(ctx, ui);
          const red = (left, top) => ctx.getImageData(left, top, 70, 18).data
            .some((v, i, pixels) => i % 4 === 0 && v > 160 && pixels[i + 1] < 50 && pixels[i + 2] < 50);
          return [red(x, y), red(x, y + 20), red(24, 510), red(24, 530), red(166, 496)];
        }
        throw new Error("window assets timed out");
      };
    });
    for (const sample of [["bag", 570, 104], ["settings", 35, 90], ["trade", 155, 130], ["modal", 320, 270]]) {
      const [name] = sample;
      assert.deepEqual(await page.evaluate(args => window.frame(args), [...sample, true]), [false, false, true, true, true], name);
      await page.screenshot({ path: join(out, name + ".png") });
      assert.deepEqual(await page.evaluate(args => window.frame(args), [...sample, false]), [true, true, true, true, true], name);
    }
    const result = await page.evaluate(() => window.drag());
    assert.deepEqual(result.drops, [9]);
    assert.ok(result.overlap > 0, "icon must overlap modal text");
    assert.ok(result.cleared, "released icon must disappear");
    assert.equal(result.mismatches, 0, "held icon must cover the first modal frame");
    writeFileSync(join(out, "drag.png"), Buffer.from(result.shot.split(",")[1], "base64"));
  } finally {
    await browser.close();
  }
})();
