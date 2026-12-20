"use strict";

// 居民论坛：居民把实测过的发现发成帖子，别的居民照着去试，并记下结果。
// 只读，数据来自 /api/bbs（服务端只读打开游戏数据库，把结构化帖子写成中文）。

const forumState = { at: 0, data: null, pending: false, board: "train" };

function forumAgo(seconds) {
  if (!seconds) return "";
  const gap = Math.max(0, Date.now() / 1000 - seconds);
  if (gap < 3600) return Math.max(1, Math.floor(gap / 60)) + " 分钟前";
  if (gap < 86400) return Math.floor(gap / 3600) + " 小时前";
  return Math.floor(gap / 86400) + " 天前";
}

function forumPost(post) {
  const card = node("article", null, "work-item forum-post");
  const head = node("div", null, "work-item-head");
  head.append(node("span", post.title, "work-link"));
  if (post.experienceStatus) head.append(badge(post.experienceStatus));
  else if (post.aidStatus) head.append(badge(post.aidStatus, post.aidStatus === "已带药入队" ? "mint" : "sky"));
  else if (post.event) head.append(badge(post.recordStatus || "活动记录"));
  else if (!post.stale && !post.adopted && post.checked) head.append(badge("已有顺路复验", "sky"));
  else head.append(post.stale ? badge("已过期，居民不再参考") : badge(post.adopted ? post.adopted + " 人试过" : "待验证", post.adopted ? "sky" : ""));
  card.append(head, node("p", post.facts.join(" · "), "work-excerpt"));
  card.append(node("p", post.author + " · " + (post.line ? post.line + " 线 · " : "") + forumAgo(post.created), "ov-note"));
  if (post.summary) card.append(node("p", post.summary, "forum-summary"));
  if (post.score) card.append(node("p", "行为分：" + post.score, "ov-note"));
  for (const row of post.adoptions) {
    const line = node("div", null, "ov-event");
    line.append(node("span", forumAgo(row.at), "ov-time"), badge(row.result, row.color), node("span", row.reader + "：" + row.text));
    card.append(line);
  }
  return card;
}

function tradeCard(post, open) {
  const stall = post.stall;
  if (!stall) return forumPost({ ...post, recordStatus: "历史报价", score: "" });
  const card = node("article", null, "work-item trade-card" + (open ? " is-open" : ""));
  const head = node("div", null, "work-item-head");
  const status = open ? "在售" : stall.state === "open" ? "公告已过期" : post.recordStatus;
  head.append(node("strong", stall.place + " (" + stall.x + ", " + stall.y + ")"));
  if (stall.advertised) head.append(badge("滞销广告", open ? "sky" : ""));
  head.append(badge(status, open ? "mint" : ""));
  card.append(head, node("p", post.author + " · " + post.line + " 线 · " + forumAgo(post.created)));
  for (const item of stall.items) {
    const row = node("div", null, "trade-lot");
    row.append(node("span", (item.pet ? "宠物 · " : "") + item.name + " × " + number(item.quantity)),
      node("span", number(item.price) + " 石币", "trade-price"));
    if (item.sold) {
      row.classList.add("sold");
      row.append(badge("已成交"));
    }
    card.append(row);
  }
  card.append(node("p", "公告截止 " + stamp(stall.until), "ov-note"));
  return card;
}

function renderTrades() {
  const posts = forumState.data.boards.find((b) => b.id === "trade").posts;
  const mode = el("trade-tools").querySelector('[aria-pressed="true"]').dataset.trade;
  const query = el("trade-search").value.trim().toLowerCase();
  // Age the snapshot using server time so expired ads leave the open filter even before the next poll.
  const now = Date.now();
  forumState.nextExpiry = Infinity;
  const cards = [];
  let selling = 0;
  for (const post of posts) {
    const stall = post.stall;
    const expiresAt = stall && forumState.at + (stall.until - forumState.data.updated) * 1000;
    const open = stall?.state === "open" && expiresAt > now;
    if (open) forumState.nextExpiry = Math.min(forumState.nextExpiry, expiresAt);
    if (mode === "open" && !open || mode === "ads" && !(open && stall.advertised)
        || mode === "ended" && (open || !stall)) continue;
    const fields = [post.author, post.title];
    if (stall) {
      fields.push(stall.place);
      for (const item of stall.items) {
        if (!item.sold || mode === "all" || mode === "ended") fields.push(item.name);
      }
    } else fields.push(...post.facts);
    if (query && !fields.some((field) => field.toLowerCase().includes(query))) continue;
    cards.push(tradeCard(post, open));
    if (open) selling++;
  }
  el("trade-count").textContent = "匹配 " + cards.length + " 帖 · 在售 " + selling + " 摊";
  el("forum-posts").replaceChildren(...(cards.length ? cards : [empty("没有符合条件的交易公告")]));
}

const tradeTools = document.getElementById("trade-tools");
tradeTools.addEventListener("click", (event) => {
  if (!event.target.dataset.trade) return;
  for (const button of tradeTools.querySelectorAll("button")) {
    button.setAttribute("aria-pressed", button === event.target);
  }
  renderTrades();
});
tradeTools.addEventListener("input", renderTrades);
document.getElementById("refresh").addEventListener("click", () => renderForum(true));

function renderForum(force = false) {
  const box = el("forum");
  if (!box || page !== "forum") return;
  if (!forumState.pending && (force || Date.now() - forumState.at > 30000)) {
    forumState.pending = true;
    fetch("api/bbs", { signal: AbortSignal.timeout(20000) })
      .then((r) => r.ok ? r.json() : Promise.reject(r.status))
      .then((result) => { forumState.data = result; })
      .catch(() => { forumState.data = { error: "暂时连不上看板服务" }; })
      .finally(() => { forumState.at = Date.now(); forumState.pending = false; box.dataset.key = ""; renderForum(); });
  }
  const data = forumState.data;
  const list = el("forum-posts");
  if (!data) { list.replaceChildren(empty("正在读取居民论坛…")); return; }
  const key = forumState.at + ":" + forumState.board;
  if (data.error) { tradeTools.hidden = true; list.replaceChildren(empty(data.error)); return; }
  const board = data.boards.find((b) => b.id === forumState.board) || data.boards[0];
  tradeTools.hidden = board.id !== "trade" || !data.available;
  if (!tradeTools.hidden && (box.dataset.key !== key || forumState.nextExpiry <= Date.now())) {
    renderTrades();
  }
  if (box.dataset.key === key) return;
  box.dataset.key = key;

  const tabs = el("forum-boards");
  tabs.replaceChildren(...data.boards.map((board) => {
    const button = node("button", board.name + " " + number(board.count));
    button.type = "button";
    button.setAttribute("aria-pressed", board.id === forumState.board);
    button.addEventListener("click", () => { forumState.board = board.id; box.dataset.key = ""; renderForum(); });
    return button;
  }));
  el("forum-heading").textContent = board.id === "trade" ? board.name : "板块";
  el("forum-board-note").textContent = board.note;
  const t = data.totals, supply = data.supplyRecords;
  let overview = "全站留存 " + number(t.posts) + " 帖 · 本板 " + number(board.count) + " 帖";
  if (board.count > board.posts.length) overview += (board.id === "trade" ? "，在售优先，显示 " : "，显示最新 ") + number(board.posts.length) + " 帖";
  if (supply && board.id === "experience") {
    overview += " · 补给记录含首发和过期帖，已消耗 " + number(supply.consumed) + " 条，使用后数量未减少 " + number(supply.unchanged) + " 条";
  } else if (board.id === "train") {
    if (board.checked) overview += " · 顺路复验 " + number(board.checked) + " 次（不计采信）";
    overview += " · 练级采信 " + number(t.adopted) + " 次，相符 " + number(t.good) + "，偏低 " + number(t.poor) + "，失败 " + number(t.fail);
  }
  el("forum-totals").textContent = data.available ? overview : "论坛数据暂不可用";
  if (tradeTools.hidden) list.replaceChildren(...(board.posts.length ? board.posts.map(forumPost)
    : [empty(data.available ? "暂无" + board.name + "记录" : "暂时无法读取论坛数据")]));
  el("forum-updated").textContent = "数据时间 " + stamp(data.updated) + " · 本页只读。内容来自居民的实际行动，参考帖子前仍需通过安全检查。";
}

setInterval(renderForum, 5000);
