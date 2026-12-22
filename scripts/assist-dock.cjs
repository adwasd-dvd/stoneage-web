// #2540 / #2615. With Playwright on NODE_PATH, run on Node 24:
// node scripts/assist-dock.cjs [screenshot-directory]
const assert = require("node:assert/strict");
const { readFileSync, mkdirSync } = require("node:fs");
const { stripTypeScriptTypes } = require("node:module");
const { join } = require("node:path");
const { chromium } = require("playwright");

const read = name => readFileSync(join(__dirname, "..", name), "utf8");
const compat = name => read("server/cmd/saserver/client_compat/" + name);
const origin = "https://assist.invalid/";
const files = new Map([
  ["", read("client/index.html").replace(/<script [^>]*src="dist\/main\.js[^"]*"><\/script>/,
    '<link rel="stylesheet" href="assist.css">')],
  ["ui.js", stripTypeScriptTypes(read("client/src/ui.ts"))],
  ["assist.js", ["assist.js", "guide.js", "stw_settings.js", "stw_stats.js", "stw_profiles.js", "stw_advice.js"].map(compat).join("\n")],
  ["assist_help.js", compat("assist_help.js")],
  ["assist.css", compat("assist.css")],
]);

async function check(browser, out, mobile) {
  const page = await browser.newPage({ hasTouch: mobile, deviceScaleFactor: mobile ? 2 : 1 });
  page.setDefaultTimeout(4000);
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.route("**/*", route => {
    const url = route.request().url(), name = url.slice(origin.length);
    if (!url.startsWith(origin) || !files.has(name)) return route.abort();
    return route.fulfill({ body: files.get(name),
      contentType: (name.endsWith(".js") ? "text/javascript" : name ? "text/css" : "text/html") + "; charset=utf-8" });
  });
  await page.goto(origin);
  await page.evaluate(async () => {
    const { FieldAssist } = await import("./assist.js");
    const { Mouse } = await import("./ui.js");
    window.mouse = new Mouse();
    mouse.attach(document.querySelector("#view"));
    window.assist = new FieldAssist(document.querySelector(".stage"), {
      state: () => ({ field: { floor: 100, self: { x: 145, y: 632 } } }),
      getBattleMode: () => "manual", loadTactics: () => ({ healAt: 50 }),
    });
    assist.character("验收");
    assist.visible(true, false);
  });
  async function measure(selector) {
    const game = await page.locator("#view").boundingBox();
    const overlay = await page.locator("#overlay").boundingBox();
    assert.deepEqual(overlay, game, "overlay and game separated");
    assert.ok(Math.abs(game.width * .75 - game.height) < 1 && game.width > 0, "game aspect");
    const { width, height } = page.viewportSize();
    const dock = await page.locator(selector).boundingBox();
    for (const box of [game, dock]) {
      assert.ok(box && box.width > 0 && box.height > 0 && box.x >= -1 && box.y >= -1 &&
        box.x + box.width <= width + 1 && box.y + box.height <= height + 1,
      width + "×" + height + " clipped " + selector + " " + JSON.stringify(box));
    }
    assert.ok(width > height ? dock.x >= game.x + game.width : dock.y >= game.y + game.height,
      width + "×" + height + " overlap " + selector);
    return game;
  }
  for (const [width, height] of mobile ? [[390, 844], [844, 390], [568, 320], [320, 568]] :
    [[1920, 900], [1280, 720], [1024, 768], [768, 1024]]) {
    await page.setViewportSize({ width, height });
    const collapsed = await measure(".sa-assist-launch");
    await page.locator(".sa-assist-launch").click();
    const game = await measure(".sa-assist-panel");
    assert.ok(collapsed.width >= game.width, "minimising made the game smaller");
    assert.ok(await page.locator("#sa-assist-general").isVisible());
    assert.equal(await page.locator("#sa-assist-map").isVisible(),
      await page.evaluate(() => !assist.singleColumn.matches), "hidden pane and script refresh disagree");
    // Exercise the native mouse handler at three points away from the dock.
    for (const [x, y] of [[.1, .9], [.5, .5], [.9, .1]]) {
      await page.mouse.click(game.x + game.width * x, game.y + game.height * y);
      const [mx, my] = await page.evaluate(() => [mouse.x, mouse.y]);
      assert.ok(Math.abs(mx - 800*x) < 800/game.width + 1 && Math.abs(my - 600*y) < 600/game.height + 1,
        "native pointer mapping");
    }
    if (out) await page.screenshot({ path: join(out, "dock-" + width + "x" + height + ".png") });
    await page.locator('[data-stw="189-1035"]').click();
    await measure(".sa-assist-settings");
    const dialog = page.locator(".sa-assist-settings");
    await dialog.getByRole("button", { name: "STW 规则", exact: true }).click();
    await dialog.locator('[data-stw="stw-enabled"]').check();
    await dialog.locator('[data-stw="130-1054"]').click();
    await dialog.getByLabel("人物低于 (%)", { exact: true }).fill("55");
    await dialog.locator('[data-stw="151-1"]').click();
    await dialog.getByRole("button", { name: "方案", exact: true }).click();
    await dialog.getByPlaceholder("抓宠、练级、养 MM…").fill("方案" + width);
    await dialog.getByRole("button", { name: "保存当前出招和 STW 规则" }).click();
    assert.equal(await page.evaluate(() => JSON.parse(localStorage.getItem(assist.key + ".policy")).stwPlans.at(-1).rules.targets.hpItem.hp), 55);
    await dialog.getByRole("button", { name: "调参", exact: true }).click();
    assert.equal(await dialog.getByLabel("调参方式").inputValue(), "A");
    await dialog.getByRole("button", { name: "战斗", exact: true }).click();
    await page.locator(".sa-assist-settings .sa-assist-heading button").click();
    await page.evaluate(() => {
      assist.battleLog.hidden = false;
      assist.battleLogTitle.textContent = "快速战斗 · 第 2 回合";
      assist.battleRosters.hidden = false;
    });
    const report = await page.locator(".sa-assist-combat-log").boundingBox();
    assert.ok(report && report.x >= game.x && report.y >= game.y &&
      report.x + report.width <= game.x + game.width && report.y + report.height <= game.y + game.height,
    "battle report left game");
    await page.evaluate(() => { assist.battleLog.hidden = true; });
    await page.locator(".sa-assist-panel .sa-assist-heading button").click();
    assert.deepEqual(await measure(".sa-assist-launch"), collapsed);
    assert.deepEqual(errors, []);
    console.log("PASS assist dock", width, height);
  }
  await page.close();
}

(async () => {
  const out = process.argv[2];
  if (out) mkdirSync(out, { recursive: true });
  const browser = await chromium.launch();
  try {
    await check(browser, out, false);
    await check(browser, out, true);
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
