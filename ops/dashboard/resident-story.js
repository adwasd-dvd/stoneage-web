"use strict";

// 角色履历：上半部分用通俗语言讲"现在怎样"和"一路走来"，详细数据折叠在下面。
// 成长曲线和每日故事来自 /api/resident-history?view=story（服务端汇总完整存档履历）。

const storyCache = { profile: null, at: 0, data: null, pending: null };
const storyDaysShown = { profile: null, count: 3 };

function storyTime(seconds) {
  return new Date(seconds * 1000).toLocaleTimeString("zh-CN", { hour12: false, hour: "2-digit", minute: "2-digit" });
}

function storyDayLabel(day) {
  const today = new Date();
  const key = (d) => d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
  const yesterday = new Date(today.getTime() - 86400000);
  const [, month, date] = day.split("-").map(Number);
  const suffix = day === key(today) ? "（今天）" : day === key(yesterday) ? "（昨天）" : "";
  return month + " 月 " + date + " 日" + suffix;
}

function latestHistory(actor, kinds) {
  const history = actor.History || [];
  for (let i = history.length - 1; i >= 0; i--) if (kinds.includes(history[i].kind)) return history[i];
  return null;
}

function storyField(label, value, cls) {
  const row = node("div", null, "story-field " + (cls || ""));
  row.append(node("span", label, "story-label"), node("span", value));
  return row;
}

// "现在"区块：在做什么、为什么、卡在哪里、战宠。
function residentNow(actor) {
  if (!actor) return [];
  const head = node("div", null, "story-head");
  const title = node("strong", actor.Name);
  const tags = node("span", "Lv." + actor.Level + (actor.Trans ? " · " + actor.Trans + " 转" : "") +
    " · 在 " + (actor.Map || "未知地点"), "story-sub");
  head.append(title, tags);

  const now = node("div", null, "story-now");
  const doing = actor.TrainingWait ? "卡住了，在原地等待练级路线" :
    (activityLabels[actor.Activity] || activityLabels[actor.aiIntent?.goal] || actor.Activity || "暂无记录");
  now.append(storyField("在做什么", doing));
  if (actor.aiIntent?.reason) now.append(storyField("为什么", actor.aiIntent.reason));
  if (actor.aiCareer) now.append(storyField("阶段目标", actor.aiCareer.name + (actor.aiCareer.next ? "：" + actor.aiCareer.next : "")));

  const pet = (actor.SavedProfile?.Pets || []).find((p) => p.Battle);
  const petEvent = latestHistory(actor, ["战宠"]);
  const loyalty = petEvent && pet && petEvent.text.includes(pet.Name) ? /忠诚 (\d+)/.exec(petEvent.text)?.[1] : null;
  now.append(storyField("战宠", pet
    ? pet.Name + " Lv." + pet.Level + " · 耐久 " + number(pet.HP) + (loyalty ? " · 忠诚 " + loyalty : "")
    : "没有出战宠物", pet ? "" : "is-warn"));
  now.append(storyField("血量 / 石币", number(actor.HP) + " / " + number(actor.MaxHP) + " · " + number(actor.Gold) + " 石币"));

  const nodes = [head, now];
  const wait = actor.TrainingWait;
  if (wait) {
    const box = node("div", null, "story-stuck");
    box.append(node("strong", "卡住的原因：" + (wait.reason || "未说明")));
    const checks = wait.checks || [];
    if (checks.length) {
      box.append(node("p", "它检查过的去处，以及为什么不行："));
      const list = node("ul");
      for (const check of checks) {
        const item = node("li");
        item.append(node("b", check.direction || "检查"), document.createTextNode("：" + check.result));
        list.append(item);
      }
      box.append(list);
    }
    const attempt = latestHistory(actor, ["脱困尝试"]);
    if (attempt) box.append(node("p", "最近一次脱困尝试（" + storyTime(attempt.at) + "）：" + attempt.text));
    if (wait.recheckAt) box.append(node("p", "下次复查约在 " + storyTime(wait.recheckAt), "ov-note"));
    nodes.push(box);
  }
  return nodes;
}

// 成长曲线：等级随时间变化，转生处等级回到 1，用竖线标出。
function storyCurve(curve) {
  const box = node("div", null, "story-curve");
  if (curve.length < 2) {
    box.append(empty("升级记录还不够画曲线"));
    return box;
  }
  const W = 1000, H = 180, padL = 34, padR = 12, padT = 14, padB = 24;
  const t0 = curve[0][0], t1 = curve[curve.length - 1][0] || t0 + 1;
  const maxLevel = Math.max(...curve.map((p) => p[1]), 10);
  const x = (t) => padL + (W - padL - padR) * (t - t0) / Math.max(1, t1 - t0);
  const y = (l) => padT + (H - padT - padB) * (1 - l / maxLevel);
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.setAttribute("role", "img");
  svg.setAttribute("aria-label", "等级成长曲线");
  const add = (tag, attrs, text) => {
    const n = document.createElementNS(ns, tag);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v);
    if (text != null) n.textContent = text;
    svg.append(n);
    return n;
  };
  for (const level of [0, Math.round(maxLevel / 2), maxLevel]) {
    add("line", { x1: padL, x2: W - padR, y1: y(level), y2: y(level), class: "grid" });
    add("text", { x: padL - 6, y: y(level) + 4, class: "axis", "text-anchor": "end" }, level);
  }
  // 日期刻度：每天零点
  const first = new Date(t0 * 1000); first.setHours(24, 0, 0, 0);
  for (let d = first.getTime() / 1000; d < t1; d += 86400) {
    add("line", { x1: x(d), x2: x(d), y1: padT, y2: H - padB, class: "grid" });
    const date = new Date(d * 1000);
    add("text", { x: x(d), y: H - 6, class: "axis", "text-anchor": "middle" }, (date.getMonth() + 1) + "/" + date.getDate());
  }
  let lastTrans = curve[0][2], lastLabel = -Infinity;
  for (const [t, , trans] of curve) {
    if (trans !== lastTrans) {
      add("line", { x1: x(t), x2: x(t), y1: padT, y2: H - padB, class: "rebirth" });
      // 转生挨得太近时只标最后一次，避免文字重叠
      const tooClose = x(t) - lastLabel < 36;
      if (tooClose) svg.lastLabel?.remove();
      const label = add("text", { x: x(t) - 4, y: padT + 10, class: "axis", "text-anchor": "end" },
        tooClose ? "→" + trans + " 转" : trans + " 转");
      svg.lastLabel = label;
      lastLabel = x(t);
      lastTrans = trans;
    }
  }
  add("path", { d: curve.map(([t, l], i) => (i ? "L" : "M") + x(t).toFixed(1) + " " + y(l).toFixed(1)).join(""), class: "line" });
  const cross = add("line", { y1: padT, y2: H - padB, class: "cross", visibility: "hidden" });
  const dot = add("circle", { r: 4, class: "dot", visibility: "hidden" });
  const tip = node("div", null, "story-tip");
  tip.hidden = true;
  svg.addEventListener("pointermove", (event) => {
    const rect = svg.getBoundingClientRect();
    const t = t0 + (t1 - t0) * ((event.clientX - rect.left) / rect.width * W - padL) / (W - padL - padR);
    let point = curve[0];
    for (const p of curve) { if (p[0] <= t) point = p; else break; }
    cross.setAttribute("x1", x(point[0])); cross.setAttribute("x2", x(point[0]));
    dot.setAttribute("cx", x(point[0])); dot.setAttribute("cy", y(point[1]));
    cross.setAttribute("visibility", "visible"); dot.setAttribute("visibility", "visible");
    tip.textContent = stamp(point[0]) + " · " + (point[2] ? point[2] + " 转 " : "") + "Lv." + point[1];
    tip.hidden = false;
    tip.style.left = Math.min(rect.width - 190, Math.max(0, x(point[0]) / W * rect.width + 10)) + "px";
  });
  svg.addEventListener("pointerleave", () => {
    tip.hidden = true;
    cross.setAttribute("visibility", "hidden"); dot.setAttribute("visibility", "hidden");
  });
  box.append(svg, tip);
  return box;
}

function storyHighlightText(kind, text) {
  if (kind === "脚本结束") return text.split(" · ")[0] + " 任务走完" + (/任务阶段有进展/.test(text) ? "，有进展" : "");
  return text.length > 80 ? text.slice(0, 78) + "…" : text;
}

function storyDay(day) {
  const card = node("article", null, "story-day");
  card.append(node("h3", storyDayLabel(day.day)));
  const facts = node("ul", null, "story-facts");
  const levels = day.levels || [];
  if (levels.length) facts.append(node("li", "升级 " + levels.length + " 次，最后到 Lv." + levels[levels.length - 1]));
  if (day.rebirths) facts.append(node("li", "完成转生 " + day.rebirths + " 次"));
  if (day.places?.length) facts.append(node("li", "到过：" + day.places.join("、")));
  if (day.pet) facts.append(node("li", "战宠最后定为 " + day.pet.replace(/^选\s*/, "").replace(/\s*出战/, "") +
    (day.pet_swaps > 1 ? "（这天换了 " + day.pet_swaps + " 次）" : "")));
  const money = [];
  if (day.freight) money.push("运货 " + day.freight + " 趟，净赚 " + number(day.freight_gold) + " 石币");
  if (day.sales) money.push("卖东西 " + number(day.sales) + " 次");
  if (money.length) facts.append(node("li", money.join("；")));
  if (day.social) facts.append(node("li", "和其他居民打交道 " + day.social + " 次"));
  if (day.stuck) {
    const item = node("li", null, "is-warn");
    item.textContent = "卡住 " + day.stuck + " 次" + (day.stuck_reasons?.length
      ? "，主要因为：" + day.stuck_reasons.map(([reason, count]) => reason + "（" + count + "）").join("；") : "");
    facts.append(item);
  }
  if (!facts.children.length) facts.append(node("li", "这天没有值得一提的事"));
  card.append(facts);
  // 连续重复的同一件事（例如同一条货运脚本跑十几次）合并成一行
  const folded = [];
  for (const [at, kind, raw] of day.highlights || []) {
    const text = storyHighlightText(kind, raw);
    const last = folded[folded.length - 1];
    if (last && last.kind === kind && last.text === text) { last.count++; last.end = at; }
    else folded.push({ at, end: at, kind, text, count: 1 });
  }
  if (folded.length) {
    const list = node("div", null, "story-highlights");
    for (const item of folded.slice(-12)) {
      const row = node("div", null, "ov-event");
      const when = item.count > 1 ? storyTime(item.at) + "–" + storyTime(item.end) : storyTime(item.at);
      row.append(node("span", when, "ov-time"), badge(item.kind),
        node("span", item.text + (item.count > 1 ? " ×" + item.count : "")));
      list.append(row);
    }
    if (folded.length > 12) list.prepend(node("p", "这天共有 " + folded.length + " 件事，只显示最后 12 件", "ov-note"));
    card.append(list);
  }
  return card;
}

function renderStory(profile) {
  const box = el("game-story");
  if (!box) return;
  if (!profile) { box.replaceChildren(); box.dataset.key = ""; return; }
  if (storyCache.profile !== profile || Date.now() - storyCache.at > 60000) {
    // A long career can contain millions of rows. Keep one reader per
    // page and follow the latest selection, even if it changed mid-read.
    if (!storyCache.pending) {
      storyCache.pending = profile;
      fetch("api/resident-history?view=story&profile=" + encodeURIComponent(profile), { signal: AbortSignal.timeout(90000) })
        .then((r) => r.ok ? r.json() : Promise.reject(r.status))
        .then((result) => { Object.assign(storyCache, { profile, at: Date.now(), data: result }); })
        .catch((status) => {
          // A busy reader can be tried on a later refresh. Keep only this
          // resident's last good story while waiting.
          const data = storyCache.profile === profile ? storyCache.data : null;
          Object.assign(storyCache, { profile, at: Date.now() - (status === 503 ? 55000 : 0), data });
        })
        .finally(() => {
          storyCache.pending = null;
          renderStory(el("game-profile")?.value || "");
        });
    }
    if (storyCache.profile !== profile) {
      box.dataset.key = "";
      box.replaceChildren(empty("正在读取完整履历…"));
      return;
    }
  }
  const key = profile + "@" + storyCache.at;
  if (box.dataset.key === key && box.children.length) return;
  box.dataset.key = key;
  const story = storyCache.data;
  renderCooperation(story);
  if (!story) { box.replaceChildren(empty("暂时读不到完整履历")); return; }
  if (storyDaysShown.profile !== profile) Object.assign(storyDaysShown, { profile, count: 3 });
  const curveHead = node("div", null, "story-section-head");
  curveHead.append(node("h3", "成长曲线"), node("p", "从迁入开始的等级变化；竖线是转生，转生后等级从 1 重新练"));
  const daysHead = node("div", null, "story-section-head");
  daysHead.append(node("h3", "每天发生了什么"), node("p", "按天汇总；补给、治疗、记账这类日常琐事不单独列出"));
  const days = node("div", null, "story-days");
  days.append(...story.days.slice(0, storyDaysShown.count).map(storyDay));
  const nodes = [curveHead, storyCurve(story.curve), daysHead, days];
  if (story.days.length > storyDaysShown.count) {
    const more = node("button", "显示更早的 " + Math.min(3, story.days.length - storyDaysShown.count) + " 天", "outline");
    more.type = "button";
    more.addEventListener("click", () => { storyDaysShown.count += 3; box.dataset.key = ""; renderStory(profile); });
    nodes.push(more);
  }
  box.replaceChildren(...nodes);
}

// Keep the disclosure controls mounted through the four-second snapshot refresh.
function renderCareerBooks(actor) {
  const books = el("career-books");
  books.hidden = !actor;
  el("career-cooperation").hidden = !actor;
  const daily = actor?.HumanInteractions;
  el("coop-day").replaceChildren(...(daily?.events ? [bookNote(daily.day + " · 与 " + number(daily.characters) +
    " 个真人角色产生 " + number(daily.events) + " 次组队或交易互动（计分前统计，不等于加分次数）。")] : []));
  if (books.dataset.profile !== actor?.Profile) {
    books.dataset.profile = actor?.Profile || "";
    el("coop-details").open = false;
    renderCooperation(null, true);
    books.querySelectorAll("details").forEach((details) => { details.open = false; });
  }
  if (!actor) {
    for (const id of ["work-state", "points-state", "career-work", "career-log", "career-points", "career-exchanges"]) {
      el(id).replaceChildren();
    }
    return;
  }
  renderWorkBook(actor);
  renderPointBook(actor);
}

function bookNote(text) {
  return node("p", text, "book-note");
}

function bookLine(label, detail, cls = "") {
  const row = node("div", null, "book-line " + cls);
  row.append(node("span", label), node("strong", detail));
  return row;
}

function careerEvents(actor, kinds) {
  const history = actor.History || [];
  const start = history.map((event) => event.kind).lastIndexOf("新生涯") + 1;
  return history.slice(start).filter((event) => kinds.includes(event.kind)).slice(-5).reverse()
    .map((event) => {
      const entry = node("div", null, "book-entry");
      entry.append(bookNote(event.kind + " · " + stamp(event.at)), node("div", event.text));
      return entry;
    });
}

function renderWorkBook(actor) {
  const work = actor.WorkLedger;
  const rows = [];
  const blocks = work?.blocked || [];
  const lines = work?.lines || [];
  const wishes = work?.wishes || [];
  el("work-state").textContent = work ? lines.length + " 项任务 · " + blocks.length + " 项受阻" : "暂无实时台账";
  if (work?.interrupted) rows.push(bookLine("接回进度", work.interrupted, "book-resume"));
  for (const block of blocks) {
    const box = node("div", null, "book-block");
    const { goldTarget, goldShortfall } = block;
    const funding = Number.isSafeInteger(goldTarget) && Number.isSafeInteger(goldShortfall) &&
      goldShortfall > 0 && goldShortfall <= goldTarget;
    box.append(bookLine(block.title, funding ? "还差 " + number(goldShortfall) + " 石币" : block.reason || "受阻"));
    if (funding) {
      box.append(bookNote("当前 " + number(goldTarget - goldShortfall) + " 石币 · 需备足 " + number(goldTarget) + " 石币"));
    }
    const retry = block.retryInMinutes;
    const timing = retry == null ? "" : retry > 0 ? retry + " 分钟后可重试" : "可再次尝试";
    box.append(bookNote([block.filling && "正在补缺 · " + block.filling, timing].filter(Boolean).join(" · ")));
    rows.push(box);
  }
  for (const line of lines) {
    const item = node("div", null, "book-task");
    item.append(node("span", line.tier, "book-tag"), node("strong", line.title),
      node("span", line.status, line.status === "进行中" ? "book-active" : "book-note"));
    if (line.pause) item.append(bookNote(line.pause));
    rows.push(item);
  }
  if (wishes.length) rows.push(node("h4", "愿望进度"));
  for (const wish of wishes) {
    const item = node("div", null, "book-wish");
    const progress = wish.progressPercent;
    item.append(bookLine(wish.title, progress == null ? "待更新" : number(progress) + "%"));
    if (progress != null) {
      const bar = node("progress");
      bar.max = 100;
      bar.value = progress;
      bar.setAttribute("aria-label", wish.title);
      item.append(bar);
    }
    if (wish.now) item.append(bookNote(wish.now));
    rows.push(item);
  }
  if (work?.lastLifeLesson) rows.push(bookLine("上世经验", work.lastLifeLesson, "book-resume"));
  if (!rows.length) rows.push(bookNote(work ? "暂时没有任务和愿望。" : "尚未收到这名居民的实时任务，可查看下方履历记录。"));
  el("career-work").replaceChildren(...rows);
  const events = careerEvents(actor, ["台账", "脱困尝试", "任务补给", "脚本准备"]);
  el("career-log").replaceChildren(...(events.length ? events : [bookNote("近期履历中暂无记录。")]));
}

function exchangeLabel(kind) {
  return ({ pet: "宠物", item: "道具" })[kind] || kind || "兑换";
}

function renderPointBook(actor) {
  const points = residentPointLedger(actor);
  const score = actor.ScoreBook;
  const total = points.total;
  const counts = Object.entries(actor.BehaviorExchanges || {});
  const count = counts.reduce((sum, [, value]) => sum + value, 0);
  const receipts = actor.ExchangeReceipts || [];
  el("points-state").textContent = actor.BehaviorSource === "live" ? "本生涯 · 实时" :
    points.fromDecision ? "最近一次决策" : total == null ? "待更新" : "本生涯 · 存档";
  const rows = [bookLine("行为分余额", total == null ? "待更新" : number(total) + " 分", "book-balance")];
  if (score) {
    if (score.start != null) rows.push(bookLine("起始分", number(score.start)));
    rows.push(bookLine("累计加分", signedBehaviorPoints(score.earned)),
      bookLine("累计扣分", signedBehaviorPoints(-score.lost)));
  } else if (total != null) {
    rows.push(bookLine("战斗与练级", number(points.train)), bookLine("互助", number(points.aid)),
      bookLine("交易", number(points.trade)), bookLine("里程碑", number(points.milestones)));
  }
  if (total != null) rows.push(bookLine("兑换支出", signedBehaviorPoints(-points.spent)));
  if (actor.BehaviorRate != null) rows.push(bookNote("近 5 分钟平均 " + signedBehaviorPoints(actor.BehaviorRate) + " 分/分钟"));
  if (actor.BehaviorChange != null) rows.push(bookNote("最近变动 " + signedBehaviorPoints(actor.BehaviorChange) + " · " + stamp(actor.BehaviorChangeAt)));
  if (score?.lastEarn) rows.push(bookNote("上次加分 · " + stamp(Date.parse(score.lastEarn) / 1000)));
  if (score?.legacy != null) rows.push(bookNote("旧规则存档 · " + number(score.legacy) + " 分"));
  rows.push(node("h4", "已兑换" + (actor.BehaviorExchanges ? " · " + number(count) + " 次" : "")));
  if (counts.length) {
    const tags = node("div", null, "book-tags");
    for (const [key, times] of counts) {
      const [kind, tier] = key.split(":");
      tags.append(node("span", exchangeLabel(kind) + " " + tier + " 档 × " + number(times), "book-tag"));
    }
    rows.push(tags);
  } else rows.push(bookNote("暂无兑换次数记录。"));
  if (receipts.length) {
    const last = receipts[0];
    rows.push(bookNote("最近换到 " + exchangeLabel(last.kind) + " · " + (last.name || "#" + last.id) +
      "，花费 " + number(last.price) + " 分"));
  }
  el("career-points").replaceChildren(...rows);
  const entries = receipts.map((r) => {
    const item = node("div", null, "book-entry");
    item.append(bookNote(stamp(r.at)), bookLine(exchangeLabel(r.kind) + " · " + (r.name || "#" + r.id) + (r.grade ? " · " + r.grade + " 级" : ""),
      signedBehaviorPoints(-r.price) + " 分"));
    item.append(bookNote(["余额 " + number(r.before) + " → " + number(r.after), r.trigger, r.decider && r.decider + "决定"].filter(Boolean).join(" · ")));
    return item;
  });
  const events = careerEvents(actor, ["行为分兑换"]);
  el("career-exchanges").replaceChildren(
    ...(entries.length ? [node("h4", "最近成交 · " + entries.length + " 笔"), ...entries] : [bookNote(actor.BehaviorSource === "live" ? "成交明细将在存档后显示。" : "暂无成交明细。")]),
    ...(events.length ? [node("h4", "最近决策（含未兑换）"), ...events] : []));
}

const cooperationActions = {
  aid_requested: ["发帖求药", "响应真人召集时缺回复药，在论坛发出求助。"],
  aid_funded: ["支援到账", "真人队长已确认支援，居民收到购药款。"],
  aid_stocked: ["买到回复药", "居民收到真人队长支援后，已买到回复药。"],
  aid_joined: ["带药入队", "居民买好回复药，已加入发起召集的真人队长的队伍。"],
  joined: ["应邀入队", "响应真人玩家的邀请或召集，已加入队伍。"],
  learned: ["共享路线", "跟随真人走过公共路线，获胜并获得经验，已记入共用路线。"],
  created: ["陪练生成", "为真人召集生成临时陪练，尚不能确认已入队。"],
  returned: ["再次召集", "原玩家在等待期内再次召集，陪练正在返回。"],
};

function renderCooperation(story, loading = false) {
  const records = story?.cooperation;
  el("coop-source").textContent = records ? (story.has_archive ? "历次生涯 · 已归档" : "近期履历") : "";
  const tags = Object.entries(cooperationActions).filter(([key]) => records?.counts[key])
    .map(([key, [title]]) => node("span", title + " × " + number(records.counts[key]), "book-tag"));
  el("coop-counts").replaceChildren(...tags);
  const entries = (records?.recent || []).map(({ at, action }) => {
    const [title, text] = cooperationActions[action];
    const item = node("div", null, "book-entry");
    item.append(bookLine(title, at ? stamp(at) : "时间未记录"), bookNote(text));
    return item;
  });
  const emptyText = loading ? "正在核对合作记录…" : !records ? "暂时读不到合作记录。" :
    "暂无可确认的真人合作明细。无法区分队友身份的组队和互助不计入。";
  el("coop-latest").replaceChildren(entries.shift() || bookNote(emptyText));
  el("coop-details").hidden = !entries.length;
  el("coop-log").replaceChildren(...entries);
}
