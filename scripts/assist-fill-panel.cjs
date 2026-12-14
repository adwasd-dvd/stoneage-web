// #636: NODE_PATH pointing at a Playwright installation, then
// node scripts/assist-fill-panel.cjs <screenshot-directory>
const assert = require("node:assert/strict");
const path = require("node:path");
const { mkdirSync } = require("node:fs");
const { chromium } = require("playwright");

async function check(browser, out, refreshQuote = false) {
  const page = await browser.newPage({ viewport: { width: 800, height: 600 } });
  page.setDefaultTimeout(5000);
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  const origin = "https://panel.invalid/";
  await page.route("**/*", route => {
    const url = route.request().url();
    if (url === origin) return route.fulfill({ contentType: "text/html", body:
      '<meta charset="utf-8"><link rel="stylesheet" href="assist.css"><main></main>' });
    for (const name of ["assist.js", "assist_help.js", "assist.css"]) {
      if (url === origin + name) return route.fulfill({
        path: path.join(__dirname, "../server/cmd/saserver/client_compat", name),
      });
    }
    return route.abort();
  });
  await page.goto(origin);
  await page.evaluate(async () => {
    const { FieldAssist } = await import("./assist.js");
    window.commands = [];
    window.assist = new FieldAssist(document.querySelector("main"), {
      state: () => ({}), getBattleMode: () => "manual", takeMovement() {},
      controlTask: command => window.commands.push(command),
    });
    window.entry = {
      id: "s2-gap", title: "洞窟任务", native: true, reason: "缺少精灵羽毛",
      gaps: [{ kind: "item", name: "前往渔村的精灵羽毛", need: 1, have: 0, buyable: true,
        remedy: "到渔村的「羽毛商人」购买，单价 2000 石币" }],
      fillItems: [13062], fillGold: 2000, fillOrder: ["前往渔村的精灵羽毛 ×1（渔村的「羽毛商人」，2000 石币）"],
    };
    assist.visible(true, false);
    assist.togglePanel(true);
    assist.selectPage("script");
    assist.setCatalog([entry]);
  });
  await page.getByLabel("脚本搜索结果").selectOption("s2-gap");
  const panel = page.locator("#sa-assist-panel");
  const gap = panel.locator(".sa-assist-gaps");
  await gap.scrollIntoViewIfNeeded();
  assert.match(await gap.innerText(), /前往渔村的精灵羽毛[\s\S]*需要 1，现有 0[\s\S]*羽毛商人.*2000/);
  const button = name => panel.getByRole("button", { name, exact: true });
  const commands = () => page.evaluate(() => window.commands);
  async function click(name, accept, expected = /羽毛商人.*合计最多 2000 石币/) {
    let prompt;
    page.once("dialog", dialog => {
      prompt = dialog.message();
      return accept ? dialog.accept() : dialog.dismiss();
    });
    await button(name).click();
    assert.match(prompt, expected);
    return prompt;
  }
  if (refreshQuote) {
    // Same selected script, but a new catalog with no purchase order.
    assert.ok(await button("先补齐再开始").isVisible());
    await page.evaluate(() => assist.setCatalog([{
      id: entry.id, title: entry.title, native: true, reason: "缺少任务信物", startAnyway: true,
      gaps: [{ kind: "item", name: "任务信物", need: 2, have: 1, remedy: "由任务奖励获得" }],
    }]));
    await gap.scrollIntoViewIfNeeded();
    assert.match(await gap.innerText(), /任务信物[\s\S]*需要 2，现有 1[\s\S]*需自行获取[\s\S]*由任务奖励获得/);
    assert.doesNotMatch(await panel.innerText(), /羽毛商人|2000 石币/);
    assert.equal(await panel.getByRole("button", { name: /补齐/ }).count(), 0);
    const warning = /任务信物[\s\S]*仍然开始/;
    await click("仍然开始", false, warning);
    assert.deepEqual(await commands(), []);
    await click("仍然开始", true, warning);
    const sent = await commands();
    assert.equal(sent.length, 1);
    assert.partialDeepStrictEqual(sent[0], { action: "start", id: "s2-gap", startAnyway: true, goldLimit: 0 });
    assert.equal(sent[0].fillItems, undefined);
    assert.equal(sent[0].fillGold, undefined);
    assert.deepEqual(errors, []);
    return;
  }
  await panel.screenshot({ path: path.join(out, "before.png") });
  assert.match(await click("先补齐再开始", false), /买齐后开始「洞窟任务」/);
  assert.deepEqual(await commands(), []);
  assert.match(await click("先补齐再开始", true), /买齐后开始「洞窟任务」/);
  const started = await commands();
  assert.equal(started.length, 1);
  assert.partialDeepStrictEqual(started[0], {
    action: "fill", id: "s2-gap", fillItems: [13062], fillGold: 2000, goldLimit: 0,
  });
  assert.equal(started[0].startAnyway, undefined);
  await page.evaluate(() => {
    window.commands.length = 0;
    assist.setCatalog([]);
    assist.reportTask({ ...entry, state: "paused", pauseKind: "missing_item",
      detail: "缺少前往渔村的精灵羽毛。到渔村的「羽毛商人」购买，单价 2000 石币。" });
  });
  const detail = panel.locator(".sa-assist-body").getByText(/缺少前往渔村的精灵羽毛.*羽毛商人.*2000/);
  await detail.scrollIntoViewIfNeeded({ timeout: 2000 });
  for (const target of [detail, button("补齐后继续")]) {
    assert.ok(await target.evaluate(el => new Promise(resolve => {
      const observer = new IntersectionObserver(([entry]) => {
        observer.disconnect();
        resolve(entry.intersectionRatio === 1);
      });
      observer.observe(el);
    })), "pause quote and continue button must both be fully visible");
  }
  assert.match(await panel.locator(".sa-assist-actions").innerText(), /羽毛商人/);
  await panel.screenshot({ path: path.join(out, "paused.png") });
  assert.match(await click("补齐后继续", false), /买齐后继续「洞窟任务」/);
  assert.deepEqual(await commands(), []);
  await click("补齐后继续", true);
  assert.deepEqual(await commands(), [{ action: "fill", fillItems: [13062], fillGold: 2000 }]);
  // A second pause on the same script must replace both parts of the quote.
  await page.evaluate(() => {
    window.commands.length = 0;
    assist.reportTask({
      id: entry.id, title: entry.title, state: "paused", pauseKind: "missing_item",
      detail: "缺少补给药草。到药店购买，单价 150 石币。",
      fillItems: [101, 101], fillGold: 300, fillOrder: ["补给药草 ×2（药店，300 石币）"],
    });
  });
  assert.match(await panel.locator(".sa-assist-actions").innerText(), /补给药草.*药店.*150/);
  assert.doesNotMatch(await panel.innerText(), /羽毛商人|2000 石币/);
  const revised = /补给药草.*药店[\s\S]*合计最多 300 石币[\s\S]*买齐后继续「洞窟任务」/;
  assert.doesNotMatch(await click("补齐后继续", false, revised), /羽毛商人|2000 石币/);
  assert.deepEqual(await commands(), []);
  await click("补齐后继续", true, revised);
  assert.deepEqual(await commands(), [{ action: "fill", fillItems: [101, 101], fillGold: 300 }]);
  // A missing item may no longer have a purchase remedy on the next pause.
  await page.evaluate(() => {
    window.commands.length = 0;
    assist.reportTask({
      id: entry.id, title: entry.title, state: "paused", pauseKind: "missing_item",
      detail: "缺少任务信物。由任务奖励获得。",
    });
  });
  assert.match(await panel.locator(".sa-assist-actions").innerText(), /任务信物.*任务奖励/);
  assert.doesNotMatch(await panel.innerText(), /补给药草|药店|300 石币/);
  assert.equal(await panel.getByRole("button", { name: /补齐/ }).count(), 0);
  assert.deepEqual(await commands(), []);
  await button("继续").click();
  assert.deepEqual(await commands(), [{ action: "resume" }]);
  await page.evaluate(() => assist.reportTask({ id: entry.id, state: "paused", pauseKind: "user", detail: "已暂停" }));
  assert.equal(await panel.getByRole("button", { name: /补齐/ }).count(), 0);
  assert.deepEqual(errors, []);
}

(async () => {
  const out = process.argv[2];
  mkdirSync(out, { recursive: true });
  const browser = await chromium.launch();
  try {
    await check(browser, out);
    await check(browser, out, true);
  } finally { await browser.close(); }
})();
