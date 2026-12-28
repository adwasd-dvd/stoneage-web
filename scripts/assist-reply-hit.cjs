// #2731. With Playwright on NODE_PATH, run on Node 24:
// node scripts/assist-reply-hit.cjs (SAME_PAGE=1 for the parts kept on one page)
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
const sizes = [[500, 240], [568, 320], [667, 375], [740, 360], [844, 390], [915, 412], [1280, 720], [390, 844], [360, 740]];
// The narrow screens with one pane, where the panel's foot is near its top.
const narrow = [[480, 320], [640, 360]];
const moves = [["waiting", "running"], ["late", "running"], ["waiting", "late"], ["running", "waiting"], ["running", "late"],
  ["waiting", "waiting"], ["long", "short"], ["short", "long"]];
// RADIUS is how wide a finger is. Chromium may give a wide one to a neighbour.
const radius = +process.env.RADIUS || 1;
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
  flag: { state: "paused", pauseKind: "sig_flag",
    detail: "席格要求黑色的旗。请留一格背包，在辅助面板点「原地打旗」遇敌，拿旗后自动停。点「继续」仅带路，不会自动挑战。" },
};
const pageMoves = [["running", "paused"], ["paused", "running"], ["running", "reason"], ["reason", "running"],
  ["running", "short"], ["short", "running"], ["paused", "reason"], ["running", "running"],
  ["running", "flag"], ["flag", "running"], ["waiting", "short"], ["waiting", "flag"]];

async function checkPage(page, touch, noise, size, failed, moves) {
  let count = 0, stale = true;
  const cdp = await page.context().newCDPSession(page);
  const down = ({ x, y }) => touch ? cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y, radiusX: radius, radiusY: radius }] })
    : page.mouse.move(x, y).then(() => page.mouse.down());
  const up = () => touch ? cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] }) : page.mouse.up();
  const show = state => page.evaluate(m => { m && assist.reportTask({ id: "fishing-training-trio-140",
    title: "人物与双宠同练 1–140", step: 9, ...m }); sent.length = 0; }, reports[state]);
  // Near the lower edge of a low button a finger can be given to its neighbour.
  const spot = (id, part, down) => page.evaluate(([id, part, down]) => {
    const button = document.querySelector(`[data-stw="186-${id}"]`), r = button.getBoundingClientRect();
    const x = r.x + r.width * part, y = r.y + r.height * down;
    return document.elementFromPoint(x, y) === button ? { x, y } : null;
  }, [id, part, down]);
  for (const [from, to] of moves) for (const how of ["after", "held"]) for (const id of [1044, 1047])
    for (const part of [.15, .5, .85]) for (const depth of [.15, .5, .85]) {
    noise.length = 0;
    if (stale || from === "waiting") await open(page, tasks[2], "script");
    stale = false;
    await show(from);
    const at = await spot(id, part, depth);
    if (at && how === "held") await down(at);
    await show(to);
    if (at && how === "after") await down(at);
    if (at) await up();
    await page.evaluate(() => new Promise(done => requestAnimationFrame(() => setTimeout(done, 0))));
    const now = await spot(id, part, depth);
    const got = await page.evaluate(() => [sent.join(), assist.bookmarks.length, assist.page, assist.panel.hidden,
      !!document.querySelector(".sa-assist-settings[open]")].join());
    const does = state => reports[state]?.state === "paused" ? "resume" : "pause";
    const want = [id === 1047 ? "stop" : how === "after" || does(from) === does(to) ? does(to) : "", 1, "script", false, false].join();
    count++;
    const slid = at && now && Math.hypot(now.x - at.x, now.y - at.y) > .6;
    if (!at || !now || slid || got !== want || noise.length) {
      stale = true;
      failed.push([size, touch ? "touch" : "mouse", "same page", from + "→" + to, how, id, part, depth,
        at ? at.x.toFixed(1) + "," + at.y.toFixed(1) : "out of reach", now ? "now " + now.y.toFixed(1) : "covered", got, ...noise].join(" "));
    }
  }
  return count;
}

const hands = async (page, touch) => {
  const cdp = await page.context().newCDPSession(page);
  return {
    down: ({ x, y }) => touch ? cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y, radiusX: radius, radiusY: radius }] })
      : page.mouse.move(x, y).then(() => page.mouse.down()),
    up: () => touch ? cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] }) : page.mouse.up(),
    settle: () => page.evaluate(() => new Promise(done => requestAnimationFrame(() => setTimeout(done, 0)))),
  };
};
// Where a button of the panel can be pressed, by the field that holds it.
const place = (page, name, part, depth = .5) => page.evaluate(([name, part, depth]) => {
  const button = assist[name], r = button.getBoundingClientRect(), x = r.x + r.width * part, y = r.y + r.height * depth;
  return button.checkVisibility() && document.elementFromPoint(x, y) === button ? { x, y } : null;
}, [name, part, depth]);
// Both ways, the middle and near each edge.
const grid = [.15, .5, .85].flatMap(part => [.15, .5, .85].map(depth => [part, depth]));
const outcome = page => page.evaluate(() => [sent.join(), assist.bookmarks.length, assist.page, assist.panel.hidden,
  !!document.querySelector(".sa-assist-settings[open]")].join());

// Two buttons come and go with a paused task: 补齐后继续 asks to buy and 原地打旗
// starts fights. Neither may appear under a press aimed at 暂停 or 停止.
const foot = {
  running: { state: "running", detail: "进行中" },
  fill: { state: "paused", pauseKind: "missing_item", detail: "缺少补给：肉 需要 3，现有 0", fillItems: [1], fillGold: 30,
    fillOrder: ["肉 ×3"], gaps: [{ kind: "item", itemId: 1, name: "肉", need: 3, have: 0, missing: 3, buyable: true }] },
  flag: reports.flag,
  hunting: { state: "paused", pauseKind: "sig_hunting", detail: "正在原地打旗" },
};
const footMoves = [["waiting", "fill"], ["waiting", "flag"], ["running", "fill"], ["running", "flag"],
  ["fill", "running"], ["flag", "running"], ["fill", "flag"], ["flag", "hunting"]];

async function checkFoot(page, touch, noise, size, failed, tab) {
  const { down, up, settle } = await hands(page, touch);
  const mouse = touch ? "touch" : "mouse";
  let count = 0, stale = true;
  const show = state => page.evaluate(m => { m && assist.reportTask({ id: "fishing-training-trio-140",
    title: "人物与双宠同练 1–140", step: 9, ...m }); sent.length = 0; }, foot[state]);
  for (const [from, to] of footMoves) for (const how of ["after", "held"])
    for (const name of ["panelPause", "panelStop"]) for (const [part, depth] of grid) {
      noise.length = 0;
      if (stale || from === "waiting") await open(page, tasks[2], tab);
      stale = false;
      await show(from);
      const at = await place(page, name, part, depth);
      if (at && how === "held") await down(at);
      await show(to);
      if (at && how === "after") await down(at);
      if (at) await up();
      await settle();
      const now = await place(page, name, part, depth), got = await outcome(page);
      const does = state => foot[state]?.state === "paused" ? "resume" : "pause";
      const want = [name === "panelStop" ? "stop" : how === "after" || does(from) === does(to) ? does(to) : "", 1, tab, false, false].join();
      count++;
      if (!at || !now || Math.hypot(now.x - at.x, now.y - at.y) > .6 || got !== want || noise.length) {
        stale = true;
        failed.push([size, mouse, "foot", tab, from + "→" + to, how, name, part, depth, at ? "" : "out of reach", got, ...noise].join(" "));
      }
    }
  // The one that takes the other's place works once a stray press is past.
  for (const [from, to, name, action] of [["fill", "flag", "sigButton", "sig-flag-start"], ["flag", "hunting", "sigButton", "sig-flag-stop"]]) {
    noise.length = 0;
    await open(page, tasks[2], tab);
    await show(from);
    await show(to);
    if (to === "flag") await page.waitForTimeout(1050);
    const at = await place(page, name, .5);
    if (at) { await down(at); await up(); }
    await settle();
    const got = await outcome(page);
    count++;
    if (!at || got !== [action, 1, tab, false, false].join() || noise.length)
      failed.push([size, mouse, "foot", tab, from + "→" + to, "later", name, at ? "" : "out of reach", got, ...noise].join(" "));
  }
  // The report lands while 补齐后继续 or 原地打旗 is held, or while the finger is
  // where one is about to appear. Letting go does nothing, and a later press works.
  // The task may also run for a moment between the two, with neither shown.
  for (const [from, to, gap] of [["fill", "flag"], ["flag", "fill"], ["fill", "running"], ["flag", "running"], ["running", "fill"], ["running", "flag"],
    ["fill", "flag", 20], ["flag", "fill", 20], ["fill", "flag", 150], ["flag", "fill", 150]])
    for (const [part, depth] of grid) {
      noise.length = 0;
      await open(page, tasks[2], tab);
      await show(from === "running" ? to : from);
      const field = state => state === "fill" ? "fillButton" : "sigButton";
      const at = await place(page, field(from === "running" ? to : from), part, depth);
      if (from === "running") { await show(from); await page.waitForTimeout(1050); }
      if (at) { await down(at); await page.waitForTimeout(70); }
      if (gap) { await show("running"); await page.waitForTimeout(gap); }
      await show(to);
      await page.waitForTimeout(70);
      if (at) await up();
      await settle();
      const got = await outcome(page), asks = noise.length;
      let later = "", want = "";
      if (to !== "running") {
        await page.waitForTimeout(1050);
        const again = await place(page, field(to), .5);
        if (again) { await down(again); await up(); }
        await settle();
        later = [(await outcome(page)).split(",")[0], noise.length - asks].join();
        want = to === "flag" ? "sig-flag-start,0" : ",1";
      }
      count++;
      if (!at || got !== ["", 1, tab, false, false].join() || asks || later !== want)
        failed.push([size, mouse, "foot", tab, from + (gap ? "→running " + gap + "ms→" : "→") + to, "held on it", part, depth, at ? "" : "out of reach", got, "later " + later, ...noise].join(" "));
    }
  stale = true;
  // Gone buttons leave nothing in their place, and still work when meant.
  for (const [state, name, action, part, depth, next] of [["fill", "fillButton", "", .5, .5], ["flag", "sigButton", "sig-flag-start", .5, .5],
    ["hunting", "sigButton", "sig-flag-stop", .5, .5], ...["fill", "flag"].flatMap(state => ["running", state === "fill" ? "flag" : "fill"].flatMap(next =>
      grid.map(at => [state, null, "", ...at, next])))]) {
    noise.length = 0;
    if (stale) await open(page, tasks[2], tab);
    stale = false;
    await show("running");
    await show(state);
    if (name) await page.waitForTimeout(1050); // the last one to leave was here
    const at = await place(page, name || (state === "fill" ? "fillButton" : "sigButton"), part, depth);
    if (!name) await show(next); // or the other one comes
    if (at) { await down(at); await up(); }
    await settle();
    const got = await outcome(page), asked = noise.filter(text => text.includes("允许自动支付")).length;
    count++;
    if (!at || got !== [action, 1, tab, false, false].join() || noise.length !== asked || asked !== (name === "fillButton" ? 1 : 0)) {
      stale = true;
      failed.push([size, mouse, "foot", tab, state, name || "gone for " + next, part, depth, at ? "" : "out of reach", got, ...noise].join(" "));
    }
  }
  return count;
}

// With the panel closed the saved step is offered beside the game. Its 继续 and
// 放弃 and the task's 暂停 and 停止 replace each other, so none may share a place.
const offers = {
  long: "上次的脚本「人物与双宠同练 1–140」停在第 9 步，可从这一步继续。离线期间任务进度有变化，继续时按当前进度接着做。",
  short: "上次停在第 9 步",
};
async function checkOffer(page, touch, noise, size, failed, [text, depth]) {
  const { down, up, settle } = await hands(page, touch);
  let count = 0;
  const offer = () => page.evaluate(text => { report("checkpoint", text); sent.length = 0; }, offers[text]);
  const press = async at => { await down(at); await up(); await settle(); };
  const cases = {
    continued: async part => { // both taps of a double tap
      const at = await place(page, "resumeButton", part, depth);
      if (!at) return [null];
      await press(at); await press(at);
      return [at, "resume_checkpoint"];
    },
    dropped: async part => {
      const at = await place(page, "discardButton", part, depth);
      if (!at) return [null];
      await press(at); await press(at);
      return [at, "discard_checkpoint"];
    },
  };
  for (const wait of ["waiting", "late"]) for (const name of ["pauseButton", "stopButton"]) for (const how of ["refused", "held", "meant"])
    cases[[wait, name, how].join(" ")] = async part => {
      await page.evaluate(late => { assist.resumeButton.click(); if (late) { now += 8000; assist.tick(now); } sent.length = 0; }, wait === "late");
      const at = await place(page, name, part, depth);
      if (!at) return [null];
      if (how === "held") await down(at);
      if (how !== "meant") await offer();
      if (how !== "held") await down(at);
      await up(); await settle();
      if (how === "meant") return [at, name === "stopButton" ? "stop" : "pause"];
      const quiet = await page.evaluate(() => sent.join());
      await page.evaluate(() => { sent.length = 0; });
      const again = await place(page, "resumeButton", .5); // a refusal can be tried again
      if (again) await press(again);
      return [again, "resume_checkpoint", quiet];
    };
  for (const [name, run] of Object.entries(cases)) for (const part of [.15, .5, .85]) {
    noise.length = 0;
    await open(page, tasks[2], "bar");
    await page.evaluate(() => { window.onGame = 0; document.querySelector(".stage").addEventListener("click", event => {
      if (event.target.tagName === "CANVAS") onGame++; }, true); });
    await offer();
    const [at, want, stray = ""] = await run(part);
    const got = await outcome(page), game = await page.evaluate(() => onGame);
    count++;
    if (!at || stray || game || got !== [want, 1, "script", true, false].join() || noise.length)
      failed.push([size, touch ? "touch" : "mouse", "offer", text, name, part, depth, at ? "" : "out of reach", stray, game ? "on the game" : "", got, ...noise].join(" "));
  }
  return count;
}

// With the panel open the box sits above it, and the panel moves up once the box is
// answered. The second tap of a double tap must not buy, start fights or drop the
// saved step, however far the box was scrolled. It may still reach a page tab.
async function checkOpenOffer(page, touch, noise, size, failed, tab) {
  const { down, up, settle } = await hands(page, touch);
  const press = async at => { await down(at); await up(); await settle(); };
  let count = 0;
  for (const to of ["waiting", "running", "fill", "flag"])
    for (const scroll of [0, .5, 1]) for (const part of [.15, .5, .85]) {
      noise.length = 0;
      await open(page, tasks[2], tab);
      const at = await page.evaluate(([scroll, part]) => {
        report("stopped", "请从渔村、村长家或本线路的练级点开始。");
        report("checkpoint", "上次的脚本「人物与双宠同练 1–140」停在第 9 步，是否继续？");
        sent.length = 0;
        const box = assist.resumeBox, button = assist.resumeButton;
        button.scrollIntoView({ block: "nearest" });
        const least = box.scrollTop;
        box.scrollTop = least + (box.scrollHeight - box.clientHeight - least) * scroll;
        const b = box.getBoundingClientRect(), r = button.getBoundingClientRect();
        const top = Math.max(b.top + 1, r.top), x = r.x + r.width * part, y = top + (Math.min(b.bottom - 1, r.bottom) - top) * part;
        return document.elementFromPoint(x, y) === button ? { x, y } : null;
      }, [scroll, part]);
      if (at) await press(at);
      const first = await page.evaluate(() => sent.splice(0).join());
      await page.evaluate(m => { m && assist.reportTask({ id: "fishing-training-trio-140",
        title: "人物与双宠同练 1–140", step: 9, ...m }); }, foot[to]);
      if (at) await press(at);
      const got = await page.evaluate(() => sent.join());
      count++;
      if (!at || first !== "resume_checkpoint" || got || noise.length)
        failed.push([size, touch ? "touch" : "mouse", "open offer", tab, to, scroll, part, at ? at.x.toFixed() + "," + at.y.toFixed() : "out of reach", first, got, ...noise].join(" "));
    }
  return count;
}

// Answering the saved step moves the panel up, and 主控's 自动回信 or 快速遇敌 may come
// under the finger. A double tap on 继续 or 放弃 must not take back a reply the player
// authorised, nor start a hunt when the server then refuses to continue.
async function checkReply(page, touch, noise, size, failed, tab) {
  const { down, up, settle } = await hands(page, touch);
  const press = async at => { await down(at); await up(); await settle(); };
  const reply = () => page.evaluate(() => {
    const p = assist.teamSession?.permit;
    return p ? [p.type, p.name, p.remaining, !!p.received].join() : "none";
  });
  const mail = () => page.evaluate(() => assist.teamMail({ index: 0, petSprite: -1, text: "补给吗" }));
  const state = () => page.evaluate(() => [sent.join(), assist.bookmarks.length, assist.page, assist.panel.hidden,
    !!document.querySelector(".sa-assist-settings[open]"), assist.run?.mode, JSON.stringify(assist.policy) === policy].join());
  let count = 0;
  for (const button of ["继续", "放弃", "关闭"]) for (const given of [true, false]) for (const wait of [0, 300])
    for (const [part, depth] of given && !wait ? grid : [[.5, .5]]) {
      noise.length = 0;
      await open(page, tasks[2], tab);
      await page.evaluate(() => {
        const cards = [{ slot: 0, used: true, online: true, name: "好友", level: 20, guard: "g1" }];
        const state = assist.host.state(); // the settings only answer the same character
        Object.assign(state, { status: state.details.status, slots: 1 });
        state.field.plainWalkable = () => true;
        Object.assign(assist.host, { state: () => state, teamReady: () => true, teamCards: () => cards, teamPost: () => true });
        report("stopped", "已停止");
        sent.length = 0;
      });
      if (given) { // through the settings, as the player does
        await page.evaluate(() => { window.confirm = () => true; assist.selectPage("general"); });
        await page.locator("label:has([data-stw='189-1011'])").click();
        await page.locator(".sa-assist-settings[open] .stw-mail").waitFor();
        await page.evaluate(() => {
          const root = document.querySelector(".sa-assist-settings[open] .stw-mail");
          const cards = [...root.querySelectorAll("select")].find(list => [...list.options].some(o => o.text.startsWith("好友")));
          cards.value = [...cards.options].find(o => o.text.startsWith("好友")).value;
          root.querySelector("[aria-label='信件正文']").value = "稍后送到";
        });
        await page.locator(".sa-assist-settings[open] button", { hasText: "自动回信一次" }).click();
        await page.evaluate(() => { delete window.confirm; document.querySelector(".sa-assist-settings[open]").close(); });
        await page.evaluate(tab => assist.selectPage(tab), tab);
      }
      const before = await reply();
      await page.evaluate(button => {
        report("checkpoint", "上次的脚本「人物与双宠同练 1–140」停在第 9 步，是否继续？");
        if (button === "关闭") { assist.checkpointOffer = null; assist.resumeError = "脚本已改动，断点不再对应原来的步骤，请从头开始"; assist.render(); }
        window.policy = JSON.stringify(assist.policy);
      }, button);
      const at = await place(page, button === "继续" ? "resumeButton" : "discardButton", part, depth);
      if (at) await press(at);
      if (button === "继续") await page.evaluate(() => report("stopped", "断点已不符合当前进度，请从头开始"));
      const first = await state(), kept = await reply();
      if (wait) await page.waitForTimeout(wait);
      if (at) await press(at);
      const second = await state(), after = await reply();
      if (given) await mail(); // the reply still waits for the same letter
      const received = await reply();
      await page.waitForTimeout(1050);
      await page.evaluate(() => { assist.selectPage("general"); document.querySelector("[data-stw='189-1011']").scrollIntoView({ block: "nearest" }); });
      const box = await page.evaluate(() => { const r = document.querySelector("[data-stw='189-1011']").getBoundingClientRect();
        return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; });
      await press(box); // meant: takes the reply back, or opens where one is given
      const meant = [await reply(), await page.evaluate(() => !!document.querySelector(".sa-assist-settings[open]"))].join();
      let hunt = "train";
      if (button === "继续" && !given) { // meant: 快速遇敌 still starts
        await page.evaluate(() => { document.querySelector(".sa-assist-settings[open]")?.close();
          document.querySelector("[data-stw='189-1009']").scrollIntoView({ block: "nearest" }); });
        await page.locator("label:has([data-stw='189-1009'])").click();
        await settle();
        hunt = await page.evaluate(() => assist.run?.mode);
      }
      const want = [{ 继续: "resume_checkpoint", 放弃: "discard_checkpoint", 关闭: "" }[button], 1, tab, false, false, "", true].join();
      const held = given ? "reply,好友,1,false" : "none";
      count++;
      if (!at || first !== want || second !== want || [before, kept, after].some(v => v !== held) ||
          received !== (given ? "reply,好友,1,true" : "none") || meant !== "none," + !given || hunt !== "train" || noise.length)
        failed.push([size, touch ? "touch" : "mouse", "reply", tab, button, given ? "given" : "none", wait, part, depth, at ? "" : "out of reach",
          first, second, before, kept, after, received, "meant " + meant, hunt, ...noise].join(" "));
    }
  return count;
}

// These steps ask for the fare again, so 继续 stays up until the task runs. A press
// on its old place, or on 放弃 next to it, must then do nothing for a second (#2734).
const fares = [["quest:marju-mail", 2000], ["quest:marju-approach", 0], ["quest:mm-kel-stock", 2000],
  ["quest:mm-ford-supply", 2000], ["quest:yam-trip", 2000]];
async function checkFare(page, touch, noise, size, failed, tab) {
  const { down, up, settle } = await hands(page, touch);
  const press = async at => { await down(at); await up(); await settle(); };
  const state = () => page.evaluate(() => [sent.join(), assist.bookmarks.length, assist.page, assist.panel.hidden,
    !!document.querySelector(".sa-assist-settings[open]"), JSON.stringify(assist.policy) === policy].join());
  let count = 0;
  for (const [id, goldBudget] of fares) for (const name of ["resumeButton", "discardButton"])
    for (const how of ["after", "later", "held", "meant"]) for (const [part, depth] of how === "after" ? grid : [[.5, .5]]) {
      noise.length = 0;
      await open(page, tasks[2], tab);
      await page.evaluate(([id, goldBudget]) => {
        report("stopped", "已停止");
        assist.gonePlaces = []; // open pressed 继续 here once already
        window.confirm = () => true; // the player agrees to the fare
        const row = { id, title: "马祖", native: true, category: "任务", goldBudget };
        assist.host.requestCatalog = seq => queueMicrotask(() => assist.setCatalog([row], [], seq));
        assist.setCatalog([row]);
        window.go = state => assist.reportTask({ id, title: "马祖", state, step: 6,
          detail: state === "running" ? "第 6 步" : "上次的脚本「马祖」停在第 6 步，是否继续？" });
        go("checkpoint");
        sent.length = 0;
        window.policy = JSON.stringify(assist.policy);
      }, [id, goldBudget]);
      const resume = await place(page, "resumeButton", part, depth), at = await place(page, name, part, depth);
      if (resume) await press(resume);
      const waiting = await page.evaluate(() => !assist.resumeButton.hidden && assist.resumeButton.disabled);
      if (at && how === "held") await down(at);
      await page.evaluate(() => go("running"));
      await settle();
      const left = await page.evaluate(() => assist.resumeButton.hidden && assist.discardButton.hidden);
      if (how === "later") await page.waitForTimeout(300);
      if (at && how === "held") { await up(); await settle(); }
      let want = "start";
      if (how === "meant") { // 停止 has its own place, and works at once
        const stop = tab === "script" ? await page.evaluate(() => { const r = document.querySelector("[data-stw='186-1047']").getBoundingClientRect();
          return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; }) : await place(page, "panelStop", .5);
        if (stop) await press(stop);
        want = "start,stop";
      } else if (at && how !== "held") await press(at);
      const got = await state();
      count++;
      if (!at || !waiting || !left || got !== [want, 1, tab, false, false, true].join() || noise.length)
        failed.push([size, touch ? "touch" : "mouse", "fare", tab, id, name, how, part, depth, at ? "" : "out of reach", waiting, left, got, ...noise].join(" "));
    }
  return count;
}

// Holding a key on 暂停 or 原地打旗 while the report turns it into the opposite.
async function checkKeys(page, touch, noise, size, failed) {
  let count = 0;
  const show = state => page.evaluate(m => { assist.reportTask({ id: "fishing-training-trio-140",
    title: "人物与双宠同练 1–140", step: 9, ...m }); }, foot[state] ?? reports[state]);
  const sent = () => page.evaluate(() => sent.splice(0).join());
  const does = { running: "pause", paused: "resume", flag: "sig-flag-start", hunting: "sig-flag-stop" };
  const spots = { script: ["script", "[data-stw='186-1044']"], bar: ["bar", "pauseButton"], map: ["map", "panelPause"], flag: ["map", "sigButton"] };
  for (const [name, [tab, target]] of Object.entries(spots)) {
    const both = name === "flag" ? ["flag", "hunting"] : ["running", "paused"];
    for (const [from, to] of [both, [...both].reverse()]) for (const key of ["Space", "Enter"])
      for (const how of ["held", "repeat", "same", "after", "left", "back", "plain"]) {
        noise.length = 0;
        await open(page, tasks[2], tab);
        await show(from);
        await sent();
        const focus = () => page.evaluate(target => { const b = assist[target] ?? document.querySelector(target);
          b.focus(); return document.activeElement === b; }, target);
        const ok = await focus();
        let want = key === "Enter" ? does[from] : "", got;
        if (how === "plain") { // a click with no key, as a screen reader sends
          await show(to);
          await page.evaluate(() => document.activeElement.click());
          want = does[to];
        } else {
          await page.keyboard.down(key);
          if (how === "repeat") await page.keyboard.down(key);
          if (how !== "same") await show(to);
          if (how === "repeat") await page.keyboard.down(key);
          if (how === "left" || how === "back") await page.evaluate(() => document.activeElement.blur());
          if (how === "back") { await focus(); await page.keyboard.down(key); } // still held, and repeating
          await page.keyboard.up(key);
          if (how === "same") want = does[from];
          if (how === "after" || how === "left" || how === "back") { // the next press is a new one
            if (how === "left") await focus();
            await page.keyboard.press(key);
            want = [want, does[to]].filter(Boolean).join();
          }
        }
        got = await sent();
        count++;
        if (!ok || got !== want || noise.length)
          failed.push([size, "keys", name, from + "→" + to, key, how, ok ? "" : "no focus", "got " + got, "want " + want, ...noise].join(" "));
      }
  }
  return count;
}

// A mouse and a key down on one button together: the first to act sends the one
// command, and letting go of the other sends nothing. What each step
// sends is counted on its own.
async function checkMixed(page, touch, noise, size, failed) {
  let count = 0;
  const show = state => page.evaluate(m => { assist.reportTask({ id: "fishing-training-trio-140",
    title: "人物与双宠同练 1–140", step: 9, ...m }); }, foot[state] ?? reports[state]);
  const sent = () => page.evaluate(() => sent.splice(0).join());
  const does = { running: "pause", paused: "resume", flag: "sig-flag-start", hunting: "sig-flag-stop" };
  const both = ["running", "paused"];
  for (const [tab, target, states] of [["script", "[data-stw='186-1044']", both], ["bar", "pauseButton", both],
    ["map", "panelPause", both], ["map", "sigButton", ["flag", "hunting"]]])
    for (const [from, to] of [states, [...states].reverse()]) for (const key of ["Space", "Enter"])
      for (const first of ["mouse", "key"]) for (const back of [false, true]) {
        noise.length = 0;
        await open(page, tasks[2], tab);
        await show(from);
        await sent();
        const at = await page.evaluate(target => { const b = assist[target] ?? document.querySelector(target);
          b.focus(); const r = b.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; }, target);
        await page.mouse.move(at.x, at.y);
        const got = [], want = [first === "key" && key === "Enter" ? does[from] : "", does[to], "", does[back ? from : to]];
        await (first === "mouse" ? page.mouse.down() : page.keyboard.down(key));
        got.push(await sent());
        await show(to);
        await (first === "mouse" ? page.keyboard.press(key) : page.mouse.down().then(() => page.mouse.up()));
        got.push(await sent());
        if (back) await show(from);
        await (first === "mouse" ? page.mouse.up() : page.keyboard.up(key));
        got.push(await sent());
        await page.mouse.click(at.x, at.y); // a new press works at once
        got.push(await sent());
        count++;
        if (got.join("|") !== want.join("|") || noise.length)
          failed.push([size, "mixed", target, from + "→" + to, key, first + " first", back ? "and back" : "", "got " + got.join("|"),
            "want " + want.join("|"), ...noise].join(" "));
      }
  return count;
}

async function check(browser) {
  const failed = [];
  let count = 0;
  // A fresh page for each size and kind: one page kept for every press has crashed.
  const variants = new Map([
    [checkPage, [pageMoves.filter(([from]) => from !== "waiting"), pageMoves.filter(([from]) => from === "waiting")]],
    [checkFoot, ["map", "general"]],
    [checkOpenOffer, ["script", "map"]],
    [checkReply, ["general", "script", "map"]],
    [checkFare, ["general", "script", "map"]],
    [checkOffer, Object.keys(offers).flatMap(text => [.15, .5, .85].map(depth => [text, depth]))],
  ]);
  const kept = [checkPage, checkFoot, checkOffer, checkOpenOffer, checkReply, checkFare, checkKeys, checkMixed].filter(part => !process.env.PART || part.name === process.env.PART)
    .flatMap(part => (variants.get(part) ?? [undefined]).map(variant => [part, variant]));
  for (const touch of [true, false]) for (const [width, height] of process.env.SIZES ? JSON.parse(process.env.SIZES) : [...sizes, ...narrow]) for (const [same, variant] of [...kept, []]) {
    if (narrow.some(size => size[0] === width) && same !== checkOpenOffer && same !== checkFoot) continue;
    if ((same === checkKeys || same === checkMixed) && touch) continue;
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
      count += await same(page, touch, noise, width + "×" + height, failed, variant);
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
