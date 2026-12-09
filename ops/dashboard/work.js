"use strict";

// 工作进展：所有者一眼看到要自己处理的事、Claude 和 Codex 在做什么、最近完成了什么。
// 数据来自 /api/work（服务端用 gh 读取 GitHub 工单，约 3 分钟刷新一次）。

const workState = { at: 0, data: null, pending: false };
const workAgents = { claude: "Claude", codex: "Codex" };
const workStatusColor = { "审过了等你批准": "gold", "已批准待合并": "gold", "草稿": "", "等 Codex 审": "sky", "等 Claude 审": "sky" };

function workAgo(iso) {
  if (!iso) return "";
  const gap = Math.max(0, Date.now() - Date.parse(iso)) / 1000;
  if (gap < 3600) return Math.max(1, Math.floor(gap / 60)) + " 分钟前";
  if (gap < 86400) return Math.floor(gap / 3600) + " 小时前";
  return Math.floor(gap / 86400) + " 天前";
}

function workLink(item, text) {
  const link = node("a", text ?? ((item.kind === "pr" ? "PR #" : "#") + item.number + " " + item.title), "work-link");
  link.href = item.url;
  link.target = "_blank";
  link.rel = "noopener";
  return link;
}

function workCard(item, showAgent) {
  const card = node("div", null, "work-item");
  const head = node("div", null, "work-item-head");
  head.append(workLink(item));
  if (item.status) head.append(badge(item.status, workStatusColor[item.status] || ""));
  else if (showAgent && item.agent) head.append(badge(workAgents[item.agent]));
  card.append(head);
  if (item.latest?.text) {
    const who = item.latest.by ? workAgents[item.latest.by] + " · " : "";
    card.append(node("p", item.latest.text, "work-excerpt"), node("p", who + workAgo(item.latest.at), "ov-note"));
  } else if (item.updated) {
    card.append(node("p", "更新于 " + workAgo(item.updated), "ov-note"));
  }
  return card;
}

function renderWork() {
  const box = el("work");
  if (!box || page !== "work") return;
  if (!workState.pending && Date.now() - workState.at > 60000) {
    workState.pending = true;
    fetch("api/work", { signal: AbortSignal.timeout(30000) })
      .then((r) => r.ok ? r.json() : Promise.reject(r.status))
      .then((result) => { workState.data = result; })
      .catch(() => { workState.data = { error: "暂时连不上看板服务" }; })
      .finally(() => { workState.at = Date.now(); workState.pending = false; box.dataset.key = ""; renderWork(); });
  }
  const data = workState.data;
  if (!data) { el("work-owner").replaceChildren(empty("正在读取 GitHub 工单…")); return; }
  const key = String(workState.at);
  if (box.dataset.key === key) return;
  box.dataset.key = key;
  if (data.error) {
    el("work-owner").replaceChildren(empty(data.error));
    return;
  }

  const owner = el("work-owner");
  owner.replaceChildren(...(data.owner.length ? data.owner.map((item) => workCard(item, true)) : [empty("现在没有需要你处理的事")]));
  el("work-owner-count").textContent = data.owner.length ? data.owner.length + " 件" : "";

  for (const agent of ["claude", "codex"]) {
    const items = data.active[agent] || [];
    const prs = items.filter((i) => i.kind === "pr");
    const issues = items.filter((i) => i.kind === "issue");
    const column = el("work-" + agent);
    column.replaceChildren();
    if (prs.length) column.append(node("h3", "PR（" + prs.length + "）"), ...prs.map((i) => workCard(i)));
    if (issues.length) column.append(node("h3", "工单（" + issues.length + "）"), ...issues.map((i) => workCard(i)));
    if (!items.length) column.append(empty("暂无进行中的工作"));
  }
  const unclaimed = el("work-unclaimed");
  unclaimed.replaceChildren(document.createTextNode("另有 " + number(data.unclaimed) + " 个开放工单尚未认领 · "),
    workLink({ url: data.unclaimed_url }, "在 GitHub 查看"));

  const done = el("work-done");
  done.replaceChildren(...(data.done.length ? data.done.slice(0, 15).map((item) => {
    const row = node("div", null, "ov-event");
    row.append(node("span", workAgo(item.at), "ov-time"), badge(item.kind === "pr" ? "合并" : "关闭"), workLink(item));
    return row;
  }) : [empty("近 7 天没有完成的工作")]));

  const research = el("work-research");
  research.replaceChildren(...data.research.map((note) => {
    const card = node("div", null, "work-item");
    const head = node("div", null, "work-item-head");
    head.append(workLink({ ...note, kind: "issue" }, "#" + note.number + " " + (note.title || "")));
    card.append(head, node("p", note.text || "暂无更新", "work-excerpt"), node("p", note.at ? "更新于 " + workAgo(note.at) : "", "ov-note"));
    return card;
  }));
  el("work-updated").textContent = "GitHub 数据时间 " + stamp(data.updated);
}

setInterval(renderWork, 5000);
