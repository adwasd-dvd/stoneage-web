// NODE_PATH pointing at Playwright, then node client/test/drop-modal.cjs <assets>
const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { stripTypeScriptTypes } = require("node:module");
const { join } = require("node:path");
const { chromium } = require("playwright");

// Keep main's frame loop, mouse handling, Menus callbacks and modal. Substitute
// just the field scene and network, without logging in or loading a world.
const fixture = `
window.startDrop = () => {
  const sent = [];
  app.net = { send: message => sent.push(message) };
  const bag = new FieldScreen().menus.items;
  bag.open = true;
  bag.inv.items = [{ slot: 9, image: 25151, name: "拼图", memo: "" }];
  app.go({ frame() { bag.frame(ui.mapLayer.rects); } });
  window.drop = { sent, bag, get modal() { return modal?.text; } };
};`;

(async () => {
  const assets = process.argv[2];
  // Optional capture of the compatibility handler's / and /dist/* responses.
  // Keep the real versioned imports, so a split Ui singleton breaks this test.
  const capture = process.env.STONEAGE_OVERLAY_CAPTURE;
  const browser = await chromium.launch({ args: ["--enable-unsafe-swiftshader"] });
  try {
    const page = await browser.newPage({ viewport: { width: 800, height: 600 } });
    const errors = [];
    page.on("pageerror", e => errors.push(e.message));
    page.on("console", m => { if (m.type() === "error") errors.push(m.text()); });
    const origin = "https://drop.invalid";
    await page.routeWebSocket("**/*", ws => ws.close());
    await page.route("**/*", route => {
      const url = new URL(route.request().url());
      if (url.origin !== origin) return route.abort();
      const file = url.pathname.slice(1);
      if (capture && !file) return route.fulfill({ contentType: "text/html",
        path: join(capture, "index.html") });
      if (capture && /^dist\/[\w.-]+\.(js|css)$/.test(file)) return route.fulfill({
        contentType: file.endsWith(".js") ? "text/javascript" : "text/css",
        body: readFileSync(join(capture, file), "utf8") + (file === "dist/main.js" ? fixture : "") });
      if (!file) return route.fulfill({ contentType: "text/html", body:
        readFileSync(join(__dirname, "../index.html"), "utf8").replace(/dist\/main\.js[^"]*/, "main.ts") });
      if (/^[\w.-]+\.ts$/.test(file)) return route.fulfill({ contentType: "text/javascript",
        body: stripTypeScriptTypes(readFileSync(join(__dirname, "../src", file), "utf8"))
          + (file === "main.ts" ? fixture : "") });
      if (/^assets\/[\w./-]+$/.test(file)) return route.fulfill({ path: join(assets, file.slice(7)) });
      return route.abort();
    });
    await page.goto(origin);
    await page.waitForFunction(() => document.querySelector("#view").style.cursor.startsWith("url("));
    // LoginScreen and main's frame loop must share InputBox.live.
    const password = page.locator('input[type="password"]');
    for (const width of [400, 800]) {
      await page.setViewportSize({ width, height: width * 3 / 4 });
      await page.waitForFunction(w => document.querySelector("#view").getBoundingClientRect().width === w, width);
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      assert.equal(await password.evaluate(el => el.getBoundingClientRect().width), 92 * width / 800);
    }
    await page.evaluate(() => window.startDrop());
    for (const choice of ["no", "yes"]) {
      await page.waitForFunction(() => sa.ui.hits.some(h => h.id === "inv-9") && !sa.assets.pending);
      // The second pick must not count as a double-click (use/equip).
      if (choice === "yes") await page.waitForFunction(() => performance.now() - drop.bag.lastClick.at >= 400);
      await page.mouse.click(...await page.evaluate(() => drop.bag.slotPos(9)));
      await page.waitForFunction(() => drop.bag.held === 9);
      await page.mouse.move(380, 290);
      await page.waitForFunction(() => sa.ui.drag && sa.ui.mouse.x === 380);
      assert.ok(await page.evaluate(() => {
        const target = document.elementFromPoint(380, 290);
        return target.id === "view" && getComputedStyle(target).cursor.includes("data:image/png");
      }));
      await page.mouse.click(380, 290);
      const id = "modal-" + choice;
      await page.waitForFunction(id => sa.ui.hits.some(h => h.id === id), id);
      assert.equal(await page.evaluate(() => drop.modal), "要丢掉拼图吗？");
      assert.deepEqual(await page.evaluate(() => drop.sent), []);
      const center = await page.evaluate(id => {
        const h = sa.ui.hits.find(h => h.id === id);
        return [(h.x1 + h.x2) / 2, (h.y1 + h.y2) / 2];
      }, id);
      await page.mouse.click(...center);
      await page.waitForFunction(() => !drop.modal && !sa.ui.hits.some(h => h.id === "modal-block"));
      assert.ok(await page.evaluate(() => !sa.ui.drag && drop.bag.held === -1));
      assert.deepEqual(await page.evaluate(() => drop.sent), choice === "yes" ? [{ t: "ItemDrop", slot: 9 }] : []);
    }
    assert.deepEqual(errors, []);
    console.log("drop modal: cancel 0, confirm 1 (slot 9), canvas cursor active");
  } finally {
    await browser.close();
  }
})();
