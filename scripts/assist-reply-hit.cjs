// #2731. With Playwright on NODE_PATH, run on Node 24:
// node scripts/assist-reply-hit.cjs (SAME_PAGE=1 for the script page alone)
// A player aims at 暂停 or 停止 and the server's report lands before the press.
// The point is read before the change and never again, and the press must still
// reach the button it was aimed at. The button may not slide either, as a press
// near its edge would miss.
const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { join } = require("node:path");
const { chromium } = require("playwright");

const read = name => readFileSync(join(__dirname, "..", name), "utf8");
const compat = name => read("server/cmd/saserver/client_compat/" + name);
const origin = "https://assist.invalid/";
// The parts and their order are clientAssistJS in client_assist.go.
// battle_recovery.js is served with stw_battle.js (client_recovery.go).
const parts = ["assist", "guide", ...["settings", "stats", "profiles", "advice", "watch", "care", "team", "classic",
  "info", "chat", "quiz"].map(name => "stw_" + name)];
const files = new Map([
  ["", read("client/index.html").replace(/<script [^>]*src="dist\/main\.js[^"]*"><\/script>/,
    '<link rel="stylesheet" href="assist.css">')],
  ["assist.js", parts.map(name => compat(name + ".js")).join("\n")],
  ["assist_help.js", compat("assist_help.js")],
  ["battle_recovery.js", compat("battle_recovery.js") + "\n" + compat("stw_battle.js")],
  ["assist.css", compat("assist.css")],
]);
const sizes = [[500, 240], [568, 320], [667, 375], [740, 360], [844, 390], [1280, 720], [390, 844], [360, 740]];
const moves = [["waiting", "running"], ["late", "running"], ["waiting", "late"], ["running", "waiting"], ["running", "late"],
  ["waiting", "waiting"], ["long", "short"], ["short", "long"]];
// A running task also changes its own text, with no reply involved.
const running = { running: "进行中", long: "③ 柯尔克村姑到愿藏桥前", short: "愿藏桥" };
const tasks = [{ id: "quest:haro-herb", title: "塔姆塔姆的草药", step: 7 }, { id: "quest:mengde", title: "梦德洞窟", step: 3 },
  { id: "fishing-training-trio-140", title: "人物与双宠同练 1–140", step: 9 }];

// open leaves the task's saved step continued and the wait running.
async function open(page, task, place) {
  await page.goto(origin);
  await page.evaluate(async ([task, place]) => {
    window.now = 100000;
    performance.now = () => now;
    localStorage.clear();
    const { FieldAssist } = await import("./assist.js");
    window.sent = [];
    const link = {};
    const details = { status: { name: "验收", hp: 80, maxHp: 100, points: 0, level: 20, gold: 6000 },
      pets: { battle: -1, ride: -1, pets: [] }, party: [], inventory: { items: [] } };
    const a = window.assist = new FieldAssist(document.querySelector(".stage"), {
      connection: () => link, details: () => details, takeMovement() {},
      state: () => ({ field: { floor: 2000, self: { id: 1, x: 60, y: 50, moving: () => false } }, details }),
      getBattleMode: () => "manual", loadTactics: () => ({ healAt: 50 }),
      configure: c => queueMicrotask(() => a.reportPolicy({ recoveryPolicyId: c.recoveryPolicyId, applied: true })),
      controlTask: c => sent.push(c.action),
    });
    a.character("验收");
    a.visible(true, false);
    a.syncPolicy();
    await 0; await 0;
    a.togglePanel(true);
    a.selectPage("map");
    a.bookmarks.push({ id: "p1", floor: 2000, x: 60, y: 50, label: "测试点" });
    a.refreshBookmarks("");
    a.bookmarkList.value = "p1";
    a.syncStwTools();
    a.selectPage(place === "bar" ? "script" : place);
    window.report = (state, detail) => a.reportTask({ id: task.id, title: task.title, state, step: task.step, detail });
    report("checkpoint", `上次停在第 ${task.step} 步`);
    a.resumeButton.click();
    if (place === "bar") a.togglePanel(false);
    if (sent.join() !== "resume_checkpoint") throw new Error("not waiting: " + sent);
    sent.length = 0;
  }, [task, place]);
}

// "running" is short: long text fills the bar either way and hides a slide.
const enter = (page, state) => page.evaluate(([state, detail]) => {
  if (state === "late") { now += 8000; assist.tick(now); }
  if (detail) report("running", detail);
}, [state, running[state]]);

const aim = (page, name) => page.evaluate(name => {
  for (const button of document.querySelectorAll(".sa-assist button")) {
    if (button.textContent !== name || !button.checkVisibility()) continue;
    const r = button.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
    if (document.elementFromPoint(x, y) === button) return { x, y };
  }
}, name);

// The script page's own 暂停 (186-1044) and 停止 (186-1047) on one page, never
// reopened. "after" presses once the report is in, "held" lets it land mid-press.
const reports = {
  running: { state: "running", detail: "进行中" },
  paused: { state: "paused", pauseKind: "user", detail: "已暂停" },
  reason: { state: "paused", pauseKind: "path_unreachable", detail: "等候已结束，请核对位置后手动继续；通往目标格的路被其他人挡住" },
  short: { state: "paused", pauseKind: "resupply", detail: "缺少补给", fillItems: [{ name: "肉", need: 3, have: 0 }] },
};
const pageMoves = [["running", "paused"], ["paused", "running"], ["running", "reason"], ["reason", "running"],
  ["running", "short"], ["short", "running"], ["paused", "reason"], ["running", "running"]];

async function checkPage(page, touch, noise, size, failed) {
  let count = 0, stale = true;
  const cdp = await page.context().newCDPSession(page);
  const down = ({ x, y }) => touch ? cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y }] })
    : page.mouse.move(x, y).then(() => page.mouse.down());
  const up = () => touch ? cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] }) : page.mouse.up();
  const show = state => page.evaluate(m => { assist.reportTask({ id: "fishing-training-trio-140",
    title: "人物与双宠同练 1–140", step: 9, ...m }); sent.length = 0; }, reports[state]);
  const spot = (id, part) => page.evaluate(([id, part]) => {
    const button = document.querySelector(`[data-stw="186-${id}"]`), r = button.getBoundingClientRect();
    const x = r.x + r.width * part, y = r.y + r.height / 2;
    return document.elementFromPoint(x, y) === button ? { x, y } : null;
  }, [id, part]);
  for (const [from, to] of pageMoves) for (const how of ["after", "held"]) for (const id of [1044, 1047]) for (const part of [.15, .5, .85]) {
    noise.length = 0;
    if (stale) await open(page, tasks[2], "script");
    stale = false;
    await show(from);
    const at = await spot(id, part);
    if (at && how === "held") await down(at);
    await show(to);
    if (at && how === "after") await down(at);
    if (at) await up();
    await page.evaluate(() => new Promise(done => requestAnimationFrame(() => setTimeout(done, 0))));
    const now = await spot(id, part);
    const got = await page.evaluate(() => [sent.join(), assist.bookmarks.length, assist.page, assist.panel.hidden,
      !!document.querySelector(".sa-assist-settings[open]")].join());
    const does = state => state === "running" ? "pause" : "resume";
    const want = [id === 1047 ? "stop" : how === "after" || does(from) === does(to) ? does(to) : "", 1, "script", false, false].join();
    count++;
    const slid = at && now && Math.hypot(now.x - at.x, now.y - at.y) > .6;
    if (!at || !now || slid || got !== want || noise.length) {
      stale = true;
      failed.push([size, touch ? "touch" : "mouse", "same page", from + "→" + to, how, id, part,
        at ? at.x.toFixed(1) + "," + at.y.toFixed(1) : "out of reach", now ? "now " + now.y.toFixed(1) : "covered", got, ...noise].join(" "));
    }
  }
  return count;
}

async function check(browser) {
  const failed = [];
  let count = 0;
  // A fresh page for each size and kind: one page kept for every press has crashed.
  for (const touch of [true, false]) for (const [width, height] of sizes) for (const same of [true, false]) {
    if (!same && process.env.SAME_PAGE) continue;
    const context = await browser.newContext({ viewport: { width, height }, hasTouch: touch, isMobile: touch });
    const page = await context.newPage(), noise = [];
    page.on("pageerror", error => noise.push(error.message));
    page.on("dialog", dialog => { noise.push(dialog.message()); return dialog.dismiss(); });
    await page.route("**/*", route => {
      const url = route.request().url(), name = url.slice(origin.length);
      if (!url.startsWith(origin) || !files.has(name)) return route.abort();
      return route.fulfill({ body: files.get(name),
        contentType: (name.endsWith(".js") ? "text/javascript" : name ? "text/css" : "text/html") + "; charset=utf-8" });
    });
    if (same) {
      count += await checkPage(page, touch, noise, width + "×" + height, failed);
      await context.close();
      continue;
    }
    for (const task of tasks) for (const place of ["bar", "script", "map", "general"])
      for (const [from, to] of moves) for (const [name, action] of [["停止", "stop"], ["暂停", "pause"]]) {
        noise.length = 0;
        await open(page, task, place);
        await enter(page, from);
        const at = await aim(page, name);
        if (from === "running") await open(page, task, place); // the way back is a new request
        if (to !== from) await enter(page, to);
        const now = await aim(page, name);
        const slid = at && now && Math.hypot(now.x - at.x, now.y - at.y) > 1;
        if (at) await (touch ? page.touchscreen.tap(at.x, at.y) : page.mouse.click(at.x, at.y));
        const got = await page.evaluate(() => [sent.join(), assist.bookmarks.length, assist.page,
          assist.panel.hidden, !!document.querySelector(".sa-assist-settings[open]"), document.activeElement.tagName].join());
        const want = [action, 1, place === "bar" ? "script" : place, place === "bar", false, "BUTTON"].join();
        count++;
        if (!at || slid || got !== want || noise.length)
          failed.push([width + "×" + height, touch ? "touch" : "mouse", place, task.step, from + "→" + to, name,
            at ? Math.round(at.x) + "," + Math.round(at.y) : "out of reach", slid ? "slid to " + Math.round(now.x) + "," + Math.round(now.y) : "", got, ...noise].join(" "));
      }
    await context.close();
  }
  assert.deepEqual(failed, [], failed.length + " of " + count + " presses missed");
  console.log("reply hit", count, "presses");
}

(async () => {
  const browser = await chromium.launch();
  try { await check(browser); } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
