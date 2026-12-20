"use strict";

const el = (id) => document.getElementById(id);
const nf = new Intl.NumberFormat("zh-CN");
const number = (value) => nf.format(value ?? 0);
const stamp = (seconds) => seconds ? new Date(seconds * 1000).toLocaleString("zh-CN", { hour12: false }) : "暂无";
const phases = { running: "运行中", complete: "完成", interrupted: "已中断",
  ready: "等待下一批", waiting: "等待资源", failed: "失败" };
const runPhases = { ...phases, complete: "本段轮次已跑完" };
const archivedGroups = {
  "residents-10000": "原组", "residents-lane-b": "乙组",
  "residents-lane-c": "丙组", "residents-lane-d": "丁组",
};
const liveArchiveSource = "live-8801";
const activityLabels = { train: "练级", rest: "休整", explore: "赶路", market: "卖货", gear_shop: "装备店",
  accessory_shop: "饰品店", pet_shop: "宠物店", pet_quest: "做任务领宠", help: "给同伴补给" };
const runLabel = (run) => archivedGroups[run.id]
  ? archivedGroups[run.id] + " · " + number(run.residents) + " 名居民"
  : run.id + " · " + (runPhases[run.status] || run.status);
const pages = {
  simulation: ["居民档案", "看居民的行动、目标和位置"],
  game: ["在线游戏服", "与真人同服的居民和实时行动"],
  interactions: ["游戏互动", "居民沟通、交易、邮件与 NPC 交互"],
  forum: ["居民论坛", "居民分享的实测发现，以及别的居民照着去试的结果（只读）"],
  work: ["工作进展", "等你处理的事、Claude 和 Codex 在做什么、最近完成了什么"],
  tests: ["测试结果", "查看独立测试中哪些游戏功能通过、失败或跳过"],
  development: ["开发与决策", "查看近期改动、调整原因和离线训练决策"],
};
let data;
let page = "game";
let filter = "全部";
let actorSelection = null;
let compactResidentCards = false;
let metric = "combat";
let chartPoints = null;
let liveSamples = [];
let lastRequest = 0;
let residentSortColumn = -1;
let residentSortDirection = 1;
let walletProfile, walletBox;
const residentCollator = new Intl.Collator("zh-CN", { numeric: true });
const gameHistory = createHistoryView();
const simulationHistory = createHistoryView();

function node(tag, text, cls) {
  const value = document.createElement(tag);
  if (text != null) value.textContent = text;
  if (cls) value.className = cls;
  return value;
}

function empty(text) { return node("div", text, "empty"); }
function badge(text, color = "") { return node("span", text, "badge " + color); }

function metricCard(label, value, detail, progress) {
  const card = el("metric-template").content.cloneNode(true);
  card.querySelector(".metric-label").textContent = label;
  card.querySelector("strong").textContent = value;
  card.querySelector(".metric-note").textContent = detail;
  if (progress != null) {
    const bar = node("div", null, "track");
    const fill = node("i");
    fill.style.width = Math.max(0, Math.min(100, progress)) + "%";
    bar.append(fill);
    card.querySelector("article").append(bar);
  }
  return card;
}

// Today's resident model calls and tokens per kind (#608), summed over lines.
function modelUsageCard(lines, total) {
  const names = { planning: "规划", stall: "卡住求助", decision: "练级决策", exchange: "兑换", behavior: "淘汰应对", chat: "聊天", dialogue: "NPC 对话" };
  const today = {};
  let day = "", cost = 0, month = 0, spike = false;
  for (const line of lines) {
    const usage = line.model_usage;
    if (!usage) continue;
    day = usage.day || day;
    cost += usage.cost_today_usd || 0;
    month += usage.projected_month_usd || 0;
    spike = spike || !!usage.usage_spike;
    for (const [kind, v] of Object.entries(usage.today || {})) {
      const t = today[kind] || (today[kind] = { calls: 0, input: 0, output: 0 });
      t.calls += v.calls || 0;
      t.input += v.input_tokens || 0;
      t.output += v.output_tokens || 0;
    }
  }
  if (!day) return null;
  if (total) { // the $40 budget applies to all lines together (server.py)
    cost = total.cost_today_usd;
    month = total.projected_month_usd;
    spike = total.usage_spike;
  }
  const kinds = Object.keys(today);
  const calls = kinds.reduce((n, k) => n + today[k].calls, 0);
  const input = kinds.reduce((n, k) => n + today[k].input, 0);
  const output = kinds.reduce((n, k) => n + today[k].output, 0);
  const detail = kinds.map((k) => (names[k] || k) + " " + number(today[k].calls) + " 次 · 输入 " +
    number(today[k].input) + " / 输出 " + number(today[k].output)).join("；");
  return metricCard("模型用量（" + day + " UTC）", number(calls) + " 次",
    "估算 $" + cost.toFixed(2) + "，按月 $" + month.toFixed(0) + (spike ? "（用量偏高）" : "") +
    " · token 输入 " + number(input) + " / 输出 " + number(output) + (detail ? "。" + detail : ""));
}

// game_world flattens the live residents across lines. The two groups can overlap.
function trainingProgress(game) {
  const { live, residents } = game || {};
  const at = live?.updated;
  if (!Number.isSafeInteger(at) || at <= 0 || !live.lines?.length || !Array.isArray(residents) ||
      !live.lines.every(line => Number.isSafeInteger(line.resident_count) && line.resident_count >= 0) ||
      live.lines.reduce((sum, line) => sum + line.resident_count, 0) !== residents.length ||
      residents.some(actor => !actor?.Profile || actor.Human) ||
      new Set(residents.map(actor => actor.Profile)).size !== residents.length) return null;
  const earned = residents.filter(({ LastBattleXPAt: time }) =>
    Number.isSafeInteger(time) && time > 0 && time >= at - 300 && time <= at);
  const waiting = residents.filter(actor => actor.TrainingWait);
  const reasons = new Map();
  for (const { TrainingWait } of waiting) {
    const reason = TrainingWait.reason || "原因待更新";
    reasons.set(reason, (reasons.get(reason) || 0) + 1);
  }
  return { earned, waiting, reasons: [...reasons].sort((a, b) => b[1] - a[1]) };
}

function renderTrainingProgress(game) {
  const panel = el("training-progress");
  if (!panel) return;
  const groups = trainingProgress(game);
  panel.hidden = !groups || !game.residents.length;
  if (panel.hidden) return;
  const total = game.residents.length;
  for (const key of ["earned", "waiting"]) {
    const card = el("progress-" + key);
    const group = groups[key];
    card.querySelector("strong").textContent = number(group.length) + " / " + number(total) + " 人";
    const bar = card.querySelector("meter");
    bar.max = total;
    bar.value = group.length;
    const list = card.querySelector("div");
    const focus = list.contains(document.activeElement) ? document.activeElement.dataset.profile : null;
    list.replaceChildren(...group.map(actor => {
      const button = node("button", actor.Name, "outline");
      button.type = "button";
      button.dataset.profile = actor.Profile;
      button.setAttribute("aria-controls", "game-history-panel");
      button.addEventListener("click", event => openResidentHistory(actor.Profile, event.detail === 0));
      return button;
    }));
    if (!group.length) list.append(node("span", "暂无符合条件的居民"));
    if (focus) {
      const match = [...list.children].find(button => button.dataset.profile === focus);
      (match || card.querySelector("summary")).focus({ preventScroll: true });
    }
  }
  el("progress-reasons").textContent = groups.reasons.length ?
    groups.reasons.map(([reason, count]) => reason + " " + number(count) + " 人").join(" · ") : "当前无人复查练级路线";
}

function renderLiveMetrics() {
  renderTrainingProgress(data.game);
  const live = data.game?.live;
  const lines = live?.lines || [];
  const sum = (key) => lines.reduce((total, item) => total + (item[key] || 0), 0);
  const settings = (key) => [...new Set(lines.map((item) => (item[key] ?? 1) + "×"))].join(" / ");
  const displayRate = (key) => sum(key).toLocaleString("zh-CN", { maximumFractionDigits: 1 });
  const overview = el("live-metrics");
  const detail = el("live-details");
  const resources = data.training?.resources;
  const gib = (bytes) => (bytes / 1024 ** 3).toFixed(1) + " GiB";
  const host = resources && metricCard("主机负载", resources.load_1m + " / " + resources.cpu_count + " 核",
    "1 分钟平均负载 · 可用内存 " + gib(resources.memory_available) + " · 磁盘剩余 " + gib(resources.disk_free));
  if (!lines.length) {
    overview.replaceChildren(metricCard("8801 游戏服", "等待实时状态",
      data.game?.updated ? "最近存档 " + stamp(data.game.updated) : "等待游戏服上报"));
    detail.replaceChildren(...(host ? [host] : [empty("等待主机状态")]));
    return;
  }
  const humans = sum("humans");
  const residents = sum("resident_count");
  const roster = sum("roster_size");
  const paused = sum("paused_residents");
  const limit = sum("admission_limit");
  const mode = [...new Set(lines.map((item) => {
    if (item.humans > 0) return "真人同服";
    if (item.mode === "idle-batch") return "空服加速";
    if (item.mode === "idle-grace") return "等待加速";
    if (item.mode === "idle-limited") return "主机限速";
    return "居民行动 " + item.speed + "×";
  }))].join(" / ");
  const maxLevel = Math.max(0, ...(data.game?.residents || []).map((actor) => actor.Level || 0));
  const fighting = (data.game?.residents || []).filter((actor) => actor.Activity === "战斗").length;
  const hasRates = lines.some((item) => typeof item.rounds_per_second === "number");
  const rosterDetail = [
    roster ? "名册 " + number(roster) + " 人" : "",
    paused ? "负载休眠 " + number(paused) + " 人" : "",
    limit > 0 && limit < roster ? "当前容量 " + number(limit) + " 人" : "",
    maxLevel ? "在线最高 Lv." + maxLevel : "",
  ].filter(Boolean).join(" · ");
  overview.replaceChildren(
    metricCard("真人在线", number(humans) + " 人", "8801 当前连接的真人玩家"),
    metricCard("居民在线", number(residents) + " 人", rosterDetail),
    metricCard("游戏节奏", mode, "同服居民走路 " + settings("resident_walk_speed") + " · 玩家走路 " + settings("walk_speed") + " · 战斗动画 " + settings("battle_speed")),
    metricCard("居民战斗", number(fighting) + " 人正在打",
      hasRates ? "最近每秒结算 " + displayRate("rounds_per_second") + " 个回合" : "等待回合统计")
  );
  const usage = modelUsageCard(lines, live?.model_usage_total);
  detail.replaceChildren(
    ...(host ? [host] : []),
    ...(usage ? [usage] : []),
    ...scriptHelpCards(lines),
    ...spendFunnelCards(live.spend_funnel),
    ...workBlockCards(live.work_blocks),
    ...(hasRates ? [
      metricCard("居民走步", displayRate("moves_per_second") + " 步/秒", "所有居民合计，每走一格计一步。"),
      metricCard("居民战斗回合", displayRate("rounds_per_second") + " 回合/秒", "纯居民队伍合计，一场战斗通常有多个回合。"),
      metricCard("居民行为调度", displayRate("actions_per_second") + " 次/秒", "派发走路、补给等行动的次数，部分行动会等待或没有进展。"),
    ] : [])
  );
}

// Process totals from ScriptHelpStats. A preview can stop at selected.
function scriptHelpCards(lines) {
  const stages = ["requested", "valid", "selected", "executed", "advanced"];
  const count = n => Number.isSafeInteger(n) && n >= 0;
  const complete = row => stages.every((key, i) =>
    count(row?.[key]) && (!i || row[key] <= row[stages[i - 1]]));
  const sum = (rows, key) => number(rows.reduce((n, row) => n + row[key], 0));
  // Validate both the subset and its complement on the same line.
  function subset(parent, requested, advanced) {
    return count(requested) && count(advanced) && requested <= parent.requested &&
      advanced <= Math.min(requested, parent.advanced) &&
      parent.advanced - advanced <= parent.requested - requested;
  }
  function describe(rows, label, requests = "requested", advances = "advanced") {
    return rows.length ? label + "（" + rows.length + "/" + lines.length + " 线）请求 " +
      sum(rows, requests) + "，越过原步 " + sum(rows, advances) + "。" : "";
  }
  function returnDetails(rows, key) {
    // A timeout cannot be a validated choice. Handback can follow execution,
    // but advancing the original step clears the outstanding request.
    function describeCount(field, excluded, label, verb) {
      const reports = rows.filter(r => count(r[field]) && r[field] <= r.requested - r[excluded]);
      if (!reports.some(r => r.requested)) return "";
      return label + "（" + reports.length + "/" + lines.length + " 线）请求 " +
        sum(reports, "requested") + "，" + verb + " " + sum(reports, field) + "。";
    }
    const timeout = describeCount("timeout", "valid", "诊断超时", "超时");
    if (key !== "resident") return timeout;
    const handback = describeCount("handback", "advanced", "交回台账", "交回");
    return timeout + handback + (timeout && handback ? "超时与交回可能重叠。" : "");
  }
  const usageFields = ["keep", "check", "retry", "fill", "executed"];
  const outcomeFields = ["retry_executed", "retry_advanced", "fill_executed", "fill_advanced"];
  function usageWithin(parent, usage) {
    const detail = {keep: 0, check: 0, retry: 0, fill: 0, executed: 0, ...usage};
    if (!usageFields.every(k => count(detail[k]))) return;
    detail.selected = detail.retry + detail.fill;
    detail.valid = detail.keep + detail.check + detail.selected;
    if (!complete(detail)) return;
    const rest = Object.fromEntries(stages.map(k => [k, parent[k] - detail[k]]));
    if (complete(rest)) return {...detail, remainder: rest};
  }
  function featherDetails(rows, detailedRows) {
    // Each signal can overlap flight evidence. Validate against the actor's
    // full funnel independently, including requests still awaiting a choice.
    function group(field, label) {
      const details = [];
      for (const row of rows) {
        const usage = usageWithin(row, row[field]);
        if (usage?.requested > 0) {
          details.push(usage);
          detailedRows.add(row);
        }
      }
      return describeUsage(details, label);
    }
    const text = group("travel_reference", "羽毛采购或柜台资料") +
      group("forum_fare_warning", "论坛异价提醒") +
      group("forum_feather_use", "论坛同价多人实耗") +
      group("feather_price_conflict", "羽毛历史异价") +
      group("feather_needs_recheck", "羽毛历史待复验");
    return text && text + "同一请求可携带多种线索，各组不相加。";
  }
  function guideDetails(rows, detailedRows) {
    const guides = [], exchanges = [], ordinary = [], mixed = [];
    for (const row of rows) {
      const guide = usageWithin(row, row.guide);
      if (!guide) continue;
      // Older guide reports omit all five optional counters. A separate
      // exchange_guide object identifies the newer schema even before a choice.
      const exchange = usageWithin(guide, row.exchange_guide);
      const hasExchange = exchange && exchange.requested > 0 &&
          exchange.requested === guide.exchange_requested && exchange.advanced === guide.exchange_advanced &&
          usageFields.every(k => exchange[k] <= guide[k]);
      // Forum and flight breakdowns shipped after guide choice counters.
      // They establish the schema for this endpoint, not a shared request.
      const noExchange = guide.requested > 0 && guide.exchange_requested === 0 &&
          guide.exchange_advanced === 0 && row.exchange_guide === undefined;
      const reported = hasFillReplies(guide) || usageFields.some(k => row.guide[k] !== undefined);
      if (!hasExchange && !reported && !(noExchange && detailedRows.has(row))) continue;
      guides.push(guide);
      // Missing guide data can also mean an older build. Only compare
      // mixed lines with verified stages for this actor and its guide group.
      if (guide.requested && guide.remainder.requested) mixed.push(guide);
      // Coverage differs across lines. Subtract only a validated subset
      // of this actor's guide counters before aggregating the remainder.
      if (noExchange) ordinary.push(guide);
      if (hasExchange) {
        const rest = Object.fromEntries(["requested", "advanced", ...usageFields, "fill_offered", "model_fill",
          "retry_offered", "model_retry", "model_keep", "model_check", ...outcomeFields]
          .map(k => [k, guide[k] - exchange[k]]));
        // Keep legacy choice totals even if the newer breakdown is incomplete.
        if (!hasFillReplies(guide) || !hasFillReplies(exchange) || !hasFillReplies(rest)) {
          delete exchange.model_fill;
          delete rest.model_fill;
        }
        if (!hasRetryReplies(guide) || !hasRetryReplies(exchange) || !hasRetryReplies(rest)) {
          delete exchange.model_retry;
          delete rest.model_retry;
        }
        if (![guide, exchange, rest].every(hasDiagnosticReplies)) {
          delete exchange.model_keep;
          delete rest.model_keep;
          delete exchange.model_check;
          delete rest.model_check;
        }
        if (!hasOutcomes(guide) || !hasOutcomes(exchange) || !hasOutcomes(rest)) {
          for (const key of outcomeFields) {
            delete exchange[key];
            delete rest[key];
          }
        }
        exchanges.push(exchange);
        if (rest.requested) ordinary.push(rest);
      }
    }
    function pairedStages(group, label) {
      return label + "（" + group.length + "/" + lines.length + " 线）请求 " + sum(group, "requested") +
        "，复核有效 " + sum(group, "valid") + "，选重试或补给 " + sum(group, "selected") +
        "，引擎执行 " + sum(group, "executed") + "，越过原步 " + sum(group, "advanced") + "。";
    }
    const comparison = mixed.length ? pairedStages(mixed, "同线携任务攻略") +
      pairedStages(mixed.map(g => g.remainder), "同线未携任务攻略") +
      "仅统计两类请求都有明细的线路。两组都可能携带其他线索，不能据此判断攻略效果。" : "";
    return describeUsage(guides, "携攻略明细") + describeUsage(exchanges, "交换攻略明细") +
      describeUsage(ordinary, "攻略不含交换记录") + comparison;
  }
  // Only compare offers and replies on lines reporting both. A stale
  // reply can precede rejection, but cannot also be a validated non-fill.
  function hasFillReplies(row) {
    return count(row.fill_offered) && count(row.model_fill) &&
      row.fill <= row.model_fill && row.model_fill <= row.fill_offered &&
      row.fill_offered <= row.requested - row.retry &&
      row.model_fill <= row.requested - row.keep - row.check - row.retry;
  }
  // Retry and fill offers are mutually exclusive. Neither reply can
  // also count as a validated keep or check, even on a mixed line.
  function hasRetryReplies(row) {
    return hasFillReplies(row) && count(row.retry_offered) && count(row.model_retry) &&
      row.retry <= row.model_retry && row.model_retry <= row.retry_offered &&
      row.retry_offered <= row.requested - row.fill_offered &&
      row.model_retry <= row.requested - row.keep - row.check - row.model_fill;
  }
  // Each request returns at most one offered choice, including replies
  // rejected during revalidation. Older reports only counted accepted diagnoses.
  function hasDiagnosticReplies(row) {
    return hasRetryReplies(row) && validDiagnoses(row, row.model_retry + row.model_fill);
  }
  function validDiagnoses(row, actionReplies) {
    return count(row.model_keep) && count(row.model_check) &&
      row.keep <= row.model_keep && row.check <= row.model_check &&
      row.model_keep <= row.requested - actionReplies - row.model_check;
  }
  // Check both actions on the same reports. A reduced purchase can resume
  // the step without entering the full-quote execution or advance totals.
  function hasOutcomes(row) {
    return hasFillReplies(row) && outcomeFields.every(k => count(row[k])) &&
      row.retry_advanced <= row.retry_executed && row.retry_executed <= row.retry &&
      row.fill_advanced <= row.fill_executed && row.fill_executed <= row.fill &&
      row.retry_executed + row.fill_executed === row.executed &&
      row.retry_advanced + row.fill_advanced === row.advanced;
  }
  function describeDiagnoses(diagnoses, label) {
    return diagnoses.some(r => r.model_keep || r.model_check) ?
      label + "诊断回复（" + diagnoses.length + "/" + lines.length + " 线）请求 " + sum(diagnoses, "requested") +
      "，模型返回维持 " + sum(diagnoses, "model_keep") + "、检查 " + sum(diagnoses, "model_check") +
      "，复核通过维持 " + sum(diagnoses, "keep") + "、检查 " + sum(diagnoses, "check") + "。" : "";
  }
  function describeUsage(details, label) {
    if (!details.length) return "";
    const reported = details.filter(hasFillReplies);
    const replies = reported.some(r => r.fill_offered) ?
      label + "补给回复（" + reported.length + "/" + lines.length + " 线）可选补给 " +
      sum(reported, "fill_offered") + "，模型返回补给 " + sum(reported, "model_fill") +
      "，复核通过 " + sum(reported, "fill") + "。" : "";
    const retries = reported.filter(hasRetryReplies);
    const retryReplies = retries.some(r => r.retry_offered) ?
      label + "重试回复（" + retries.length + "/" + lines.length + " 线）可选重试 " +
      sum(retries, "retry_offered") + "，模型返回重试 " + sum(retries, "model_retry") +
      "，复核通过 " + sum(retries, "retry") + "。" : "";
    const diagnosticReplies = describeDiagnoses(retries.filter(hasDiagnosticReplies), label);
    const split = reported.filter(hasOutcomes);
    const actions = [];
    if (split.some(r => r.retry)) actions.push("重试复核通过 " + sum(split, "retry") +
      "，执行 " + sum(split, "retry_executed") + "，越过原步 " + sum(split, "retry_advanced"));
    if (split.some(r => r.fill)) actions.push("补给复核通过 " + sum(split, "fill") +
      "，按原报价结算 " + sum(split, "fill_executed") + "，越过原步 " + sum(split, "fill_advanced"));
    const outcomes = actions.length ? label + "分项（" + split.length + "/" + lines.length +
      " 线）" + actions.join("。") + "。" : "";
    return diagnosticReplies + retryReplies + replies + outcomes + label + "（" + details.length + "/" + lines.length + " 线）请求 " + sum(details, "requested") +
      "，复核后维持 " + sum(details, "keep") + "、检查 " + sum(details, "check") +
      "、重试 " + sum(details, "retry") + "、补给 " + sum(details, "fill") +
      "，引擎执行 " + sum(details, "executed") + "，越过原步 " + sum(details, "advanced") + "。";
  }
  function choiceDetails(key) {
    const paths = key + "_paths";
    const specs = [
      [paths, "with_retry", "共享辅助路径", true],
      [paths, "without_retry", "共享辅助路径未提供重试", false],
    ];
    if (key === "resident") specs.push(
      ["interpreter_choices", "activity", "解释器活动", false],
      ["interpreter_choices", "npc", "解释器 NPC", false],
      ["interpreter_choices", "path_with_retry", "解释器路径", true],
      ["interpreter_choices", "path_without_retry", "解释器路径未提供重试", false],
    );
    const buckets = specs.map(() => []);
    const outcomes = specs.map(() => []);
    const fills = [];
    for (const {script_help: help} of lines) {
      let row = help?.[key];
      if (!complete(row)) continue;
      // Priced fills, shared paths and interpreter requests are disjoint.
      // Reserve the fill group before validating the remaining choices.
      const fill = help[key + "_fills"];
      if (fill !== undefined) {
        const steps = ["model_fill", "fill", "started", "paid", "executed", "advanced"];
        if (!["requested", "keep", "check", ...steps].every(k => count(fill?.[k])) ||
            fill.model_fill > fill.requested - fill.keep - fill.check ||
            steps.some((k, i) => i && fill[k] > fill[steps[i - 1]])) continue;
        const part = {...fill, valid: fill.keep + fill.check + fill.fill, selected: fill.fill};
        row = Object.fromEntries(stages.map(k => [k, row[k] - part[k]]));
        if (!complete(row)) continue;
      }
      const groups = specs.map(([source, name]) => help[source]?.[name]);
      if (groups.some((g, i) => g !== undefined && (
        !["requested", "keep", "check", "retry"].every(k => count(g?.[k])) ||
        g.keep + g.check + g.retry > g.requested || (!specs[i][3] && g.retry)))) continue;
      const total = k => groups.reduce((n, g) => n + (g?.[k] ?? 0), 0);
      const held = total("keep") + total("check");
      const retry = total("retry");
      // stepInterpreterHelp executes a validated retry immediately.
      if (total("requested") > row.requested || retry > row.selected ||
          (key === "resident" && help.interpreter_choices?.path_with_retry?.retry > row.executed) ||
          held > row.valid - row.selected ||
          total("requested") - held - retry > row.requested - row.valid) continue;
      groups.forEach((g, i) => {
        if (g?.requested) buckets[i].push(g);
      });
      // Older lines only report choices. Check the disjoint groups together
      // and leave enough selections and executions for all other requests.
      if (groups.some(g => g && (!count(g.executed) || !count(g.advanced) ||
          g.advanced > g.executed || g.executed > g.retry))) continue;
      const direct = key === "resident" && help.interpreter_choices?.path_with_retry;
      if (direct && direct.executed !== direct.retry) continue;
      const executed = total("executed"), advanced = total("advanced");
      if (advanced > row.advanced || row.advanced - advanced > row.executed - executed ||
          row.executed - executed > row.selected - retry) continue;
      if (fill?.requested) fills.push(fill);
      groups.forEach((g, i) => {
        if (g?.requested && specs[i][3]) outcomes[i].push(g);
      });
    }
    const purchases = fills.length ? "共享辅助可补给（" + fills.length + "/" + lines.length + " 线）请求 " +
      sum(fills, "requested") + "，模型返回补给 " + sum(fills, "model_fill") + "，复核通过 " +
      sum(fills, "fill") + "，启动 " + sum(fills, "started") + "，实际付款 " + sum(fills, "paid") +
      "，按原报价结算 " + sum(fills, "executed") + "，越过原步 " + sum(fills, "advanced") +
      "。每次请求只计首次扣款，减量购买也计付款。" : "";
    // A smaller debit is outside the full-quote totals. Older lines cannot
    // tell us whether the same task resumed or what happened afterwards.
    const reduced = fills.filter(f => count(f.reduced_resumed) && count(f.reduced_advanced) &&
      count(f.reduced_paused) && f.reduced_resumed <= f.paid - f.executed &&
      f.reduced_advanced + f.reduced_paused <= f.reduced_resumed);
    const returns = reduced.some(f => f.reduced_resumed) ? "减量付款后（" + reduced.length + "/" +
      lines.length + " 线）接回原步 " + sum(reduced, "reduced_resumed") + "，越过原步 " +
      sum(reduced, "reduced_advanced") + "，原步再暂停 " + sum(reduced, "reduced_paused") +
      "。未观察到后续结果的接回不计为失败。" : "";
    return purchases + returns + buckets.map((rows, i) => {
      const [, , label, retry] = specs[i];
      // These groups never offer fill. A diagnosis can be returned even
      // when the request becomes stale before any choice is accepted.
      const diagnoses = rows.filter(g => count(g.model_retry) && g.retry <= g.model_retry &&
        (retry || !g.model_retry) && validDiagnoses(g, g.model_retry));
      // A returned retry may still be pending or stale. Keep old lines
      // without reply counts separate and never infer a missing zero.
      const replies = outcomes[i].filter(g => count(g.model_retry) && g.retry <= g.model_retry &&
        g.model_retry <= g.requested - g.keep - g.check);
      const model = replies.length ? label + "回复（" + replies.length + "/" + lines.length + " 线）请求 " +
        sum(replies, "requested") + "，模型返回重试 " + sum(replies, "model_retry") +
        "，复核通过 " + sum(replies, "retry") + "，引擎执行 " + sum(replies, "executed") +
        "，越过原步 " + sum(replies, "advanced") + "。" : "";
      const results = outcomes[i].filter(g => g.model_retry === undefined && g.retry);
      const progress = results.length ? label + "重试结果" +
        "（" + results.length + "/" + lines.length + " 线）选重试 " + sum(results, "retry") +
        "，引擎执行 " + sum(results, "executed") + "，越过原步 " + sum(results, "advanced") + "。" : "";
      return !rows.length ? "" : label + (retry ? "可重试" : "") + "（" + rows.length + "/" + lines.length + " 线）请求 " +
        sum(rows, "requested") + "，复核后维持 " + sum(rows, "keep") + "、检查 " + sum(rows, "check") +
        (retry ? "、选重试 " + sum(rows, "retry") : "") + "。" +
        describeDiagnoses(diagnoses, label) + model + progress;
    }).join("");
  }
  function playerEntry() {
    // An offer can receive repeated attempts, even without a model request.
    // Both routing fields omit zero. Unrelated fields cannot prove coverage.
    const entries = [];
    for (const {script_help: help} of lines) {
      const r = help?.routing;
      if (!complete(help?.player) || !count(r?.player_offers)) continue;
      const attempts = r.player_attempts === undefined ? 0 : r.player_attempts;
      if (!count(attempts) || attempts < help.player.requested || (!r.player_offers && attempts)) continue;
      entries.push({offers: r.player_offers, attempts, requested: help.player.requested});
    }
    return entries.length ? "可求助停点（" + entries.length + "/" + lines.length + " 线）" +
      sum(entries, "offers") + " 次，尝试 " + sum(entries, "attempts") + " 次，发出请求 " +
      sum(entries, "requested") + " 次。同一停点可多次尝试。" : "";
  }
  function residentEntry() {
    const reports = lines.map(line => line.script_help).filter(h => complete(h?.resident));
    const parts = [];
    const coverage = rows => "（" + rows.length + "/" + lines.length + " 线）";
    // Each group shipped together and omits zero counters. A field from
    // another group alone does not establish coverage.
    function routingGroup(fields) {
      const defaults = Object.fromEntries(fields.map(k => [k, 0]));
      return reports.map(h => h.routing)
        .filter(r => fields.some(k => r?.[k] !== undefined))
        .map(r => ({...defaults, ...r}))
        .filter(r => fields.every(k => count(r[k])));
    }
    const routes = routingGroup(["interpreter_retries", "interpreter_item_handbacks", "interpreter_checks"]);
    const shared = routingGroup(["shared_gate_pauses", "shared_waits", "shared_unclassified", "shared_checks"]);
    let routing = "";
    if (routes.length) routing += "解释器求助前" + coverage(routes) + "自动重试 " +
      sum(routes, "interpreter_retries") + " 次，缺物交回 " + sum(routes, "interpreter_item_handbacks") +
      " 次，检查求助条件 " + sum(routes, "interpreter_checks") + " 次。";
    if (shared.length) routing += "共享辅助求助前" + coverage(shared) + "等开门 " +
      sum(shared, "shared_gate_pauses") + " 次，暂停等待 " + sum(shared, "shared_waits") +
      " 次，未分类交回 " + sum(shared, "shared_unclassified") + " 次，检查求助条件 " +
      sum(shared, "shared_checks") + " 次。同一暂停可先等待再检查。";
    if (routing) routing += "以上不计为模型调用。";
    // Routing omits individual zero counters. A reported wait establishes
    // support for this pair, but unrelated routing fields do not.
    const waits = reports.filter(({routing: r, resident}) =>
      count(r?.shared_budget_waits) &&
      (r.shared_budget_sent === undefined || (count(r.shared_budget_sent) &&
        r.shared_budget_sent <= Math.min(r.shared_budget_waits, resident.requested)))
    ).map(({routing: r}) => ({waits: r.shared_budget_waits, sent: r.shared_budget_sent ?? 0}));
    if (waits.length) parts.push("共享辅助" + coverage(waits) + "等额度 " + sum(waits, "waits") +
      " 次，等待后发出 " + sum(waits, "sent") + " 次");
    const reasons = [
      ["already_asked", "已求助"], ["disabled", "规划未启用"], ["ledger", "台账不可用"],
      ["cooldown", "冷却中"], ["expired", "脚本过期"], ["unsupported", "不支持求助"],
      ["provider", "模型服务不可用"], ["planning", "正在规划"], ["busy", "决策队列已满"],
    ];
    for (const [key, label] of [["shared_assist_skips", "共享辅助"], ["interpreter_skips", "解释器"]]) {
      const skips = reports.map(h => h[key]).filter(s => count(s?.shared_budget) && count(s.actor_budget));
      if (skips.length) parts.push(label + coverage(skips) + "额度跳过（共享 " +
        sum(skips, "shared_budget") + "，个人 " + sum(skips, "actor_budget") + "）");
      // The original reasons include explicit zeros. Newer call_limit
      // omits zero, so only count lines that actually reported it.
      const details = skips.filter(s => reasons.every(([field]) => count(s[field])) &&
        (s.call_limit === undefined || count(s.call_limit)));
      const active = reasons.filter(([field]) => details.some(s => s[field] > 0));
      if (active.length) parts.push(label + coverage(details) + "其他跳过（" +
        active.map(([field, name]) => name + " " + sum(details, field)).join("，") + "）");
      const limited = details.filter(s => s.call_limit > 0);
      if (limited.length) parts.push(label + coverage(limited) + "达到求助次数上限 " +
        sum(limited, "call_limit") + " 次");
    }
    return routing + (parts.length ? parts.join("。") + "。等待和跳过不计为求助失败。" : "");
  }
  return [["player", "真人"], ["resident", "居民"]].map(([key, label]) => {
    const rows = lines.map(line => line.script_help?.[key]).filter(complete);
    const title = label + "脚本求助";
    const coverage = "当前进程，完整上报 " + rows.length + "/" + lines.length + " 条线路。" +
      (key === "resident" ? residentEntry() : playerEntry());
    if (!rows.length) return metricCard(title, "暂无完整数据", coverage);
    if (!rows.some(row => row.requested)) return metricCard(title, "已报线路未发起", coverage);

    const guides = rows.filter(row => subset(row, row.guide?.requested, row.guide?.advanced))
      .map(row => row.guide);
    const exchanges = guides.filter(g => subset(g, g.exchange_requested, g.exchange_advanced));
    // Both feather counters use omitempty. Only a reported request count
    // makes an absent advance count interpretable as zero.
    const feathers = rows.map(row => ({
      parent: row, requested: row.with_feather_proof,
      advanced: row.advanced_with_feather_proof === undefined ? 0 : row.advanced_with_feather_proof,
    })).filter(g => subset(g.parent, g.requested, g.advanced));
    const flights = [];
    const detailedRows = new Set();
    for (const {parent, requested, advanced} of feathers) {
      const flight = usageWithin(parent, parent.feather_proof);
      if (requested > 0 && flight?.requested === requested && flight.advanced === advanced) {
        flights.push(flight);
        detailedRows.add(parent);
      }
    }
    const signals = featherDetails(rows, detailedRows);
    const knowledge = (describe(guides, "携任务攻略") || "暂无完整的任务攻略统计。") +
      describe(exchanges, "攻略含同阶段交换记录", "exchange_requested", "exchange_advanced") +
      describe(feathers, "携同票购飞凭据") + describeUsage(flights, "同票购飞凭据明细") +
      signals + (guides.length || feathers.length || signals ? "携带线索不代表采纳。" : "");
    return metricCard(title, "请求 " + sum(rows, "requested") + " 次", coverage +
      "复核有效 " + sum(rows, "valid") + " · 选重试或补给 " + sum(rows, "selected") +
      " · 引擎执行 " + sum(rows, "executed") + " · 越过原步 " + sum(rows, "advanced") +
      "。仅预览不计执行。" + returnDetails(rows, key) + knowledge + guideDetails(rows, detailedRows) + choiceDetails(key));
  });
}

// Behavior-point spend funnel (#608): aggregate counts summed over lines.
function spendFunnelCards(f) {
  if (!f) return [];
  const c = f.considered || {};
  const none = f.model_none || {};
  const lives = (group) => ["life_1", "life_2", "life_3_10", "life_11_plus"]
    .map((key, i) => ["第 1 世", "第 2 世", "第 3–10 世", "11 世以后"][i] + " " + number(group?.[key] || 0)).join(" · ");
  const blocks = (group) => [["pets_full", "宠物栏满"], ["bag_full", "背包满"], ["budget", "分数或预算不够"],
    ["cooldown", "冷却中"], ["life_cap", "本世已满"], ["taken", "本世换过"], ["unusable", "用不上"], ["other", "其他"]]
    .filter(([key]) => group?.[key]).map(([key, label]) => label + " " + number(group[key])).join(" · ") || "无";
  const noneTotal = ["rank_risk", "not_needed", "save", "no_fit", "other"].reduce((t, k) => t + (none[k] || 0), 0);
  return [
    metricCard("行为分兑换", number(f.exchanged || 0) + " 次",
      "考虑 " + number(c.total || 0) + " 次 · 问模型 " + number(f.asked_model || 0) + "（用预留额度 " + number(f.reserved_calls || 0) +
      "）· 模型选兑换 " + number(f.model_chose || 0) + " · 模型不换 " + number(noneTotal) + " · 规则兜底 " + number(f.fallback || 0) +
      "（无对症条目 " + number(f.fallback_none || 0) + "）· 没有候选 " + number(f.no_candidates || 0) +
      " · 额度不够 " + number(f.model_busy || 0) + " · 提交时被拦 " + number(f.commit_blocked || 0)),
    metricCard("兑换触发原因", number(c.rank_risk || 0) + " 次排名风险",
      "没有战宠 " + number(c.no_pet || 0) + " · 战宠落后 " + number(c.weak_pet || 0) + " · 练级卡住 " + number(c.stall || 0) +
      " · 分数富余 " + number(c.surplus || 0) + "；排名风险可与前四类重叠"),
    metricCard("模型不换的原因", number(noneTotal) + " 次",
      "怕掉排名 " + number(none.rank_risk || 0) + " · 现在不缺 " + number(none.not_needed || 0) + " · 留分 " + number(none.save || 0) +
      " · 候选不合适 " + number(none.no_fit || 0) + " · 其他 " + number(none.other || 0)),
    metricCard("按第几世", "兑换 " + number(f.exchanged || 0) + " 次",
      "考虑：" + lives(f.considered_by_life) + "；兑换：" + lives(f.exchanged_by_life)),
    metricCard("没有候选的原因", number(f.no_candidates || 0) + " 次",
      "宠物：" + blocks(f.no_candidates_pet) + "；道具：" + blocks(f.no_candidates_item) +
      "。按离兑换最近的那一条被哪项检查拦下统计。宠物栏满时先寄放闲置宠物：" + number(f.room_queued || 0) +
      " 次，寄放成功 " + number(f.room_stored || 0) + " · 放弃 " + number(f.room_dropped || 0) +
      "。预算保底：抬高预算 " + number(f.floor_raised || 0) + " 次，靠保底换到 " + number(f.floor_exchanged || 0) + " 次"),
  ];
}

function plannerCards(p) {
  if (!p) return [];
  const reporting = p.model_lines === p.lines ? "" : "仅 " + p.model_lines + "/" + p.lines + " 条线路上报调用。";
  const scope = row => row.lines + "/" + p.lines + " 条线路";
  const events = p.triggers;
  const triggers = !events ? "缺少完整触发统计。状态变化 " + number(p.changed) + " 次，工作完成 " + number(p.completed) + " 次。" :
    "触发统计覆盖 " + scope(events) + "，调用 " + number(events.calls) + " 次。" +
    (events.calls ? "触发原因可重叠。首次观察 " + number(events.life) + "、状态变化 " + number(events.changed) +
      "、工作完成 " + number(events.completed) + "、受阻 " + number(events.blocked) + "、复盘 " + number(events.reviews) + " 次。" :
      "暂无调用样本。") + (events.budget ? "预算拦截 " + number(events.budget) + " 次，未发起调用。" : "未发生预算拦截。");
  const calls = metricCard("台账模型 · 本次运行", "调用 " + number(p.calls) + " 次，派发 " + number(p.dispatched) + " 次",
    reporting + "派发也包括非脚本行动。" + triggers);
  const f = p.flights, forum = p.forum_flights;
  const orders = row => row.paid ? "付费 " + number(row.paid) + " 次，原步骤推进 " + number(row.advanced) + " 次" : "暂无付费样本";
  const flights = metricCard("模型直接补票 · 本次运行", f ? orders(f) : "暂无有效回执",
    f ? "直接补票覆盖 " + scope(f) + "。" + (forum ?
      "其中带论坛线索的回执覆盖 " + scope(forum) + "，" + orders(forum) + "，攻略升级 " + number(forum.promoted) +
      " 次。" + (p.other_flights ? "同批线路的其余补票，" + orders(p.other_flights) + "。" : "") +
      "无法据此判断选择原因。" : "未见有效论坛分项，可能无样本或版本未上报。") :
      "当前线路缺少有效补票统计，无法判断原步骤是否推进。");
  const d = p.decisions;
  const decisions = metricCard("规划选择 · 本次运行", !d ? "暂无有效回执" : d.calls ?
    "保留原计划 " + number(d.kept) + " 次，优先愿望 " + number(d.wishes) + " 次" : "暂无调用样本",
    !d ? "当前线路缺少完整的选择和派发统计。" : "覆盖 " + scope(d) + "，调用 " + number(d.calls) + " 次。" +
      (d.calls ? "无效回复 " + number(d.invalid) + " 次，超时 " + number(d.timeout) + " 次，失效 " + number(d.stale) +
        " 次。引擎派发 " + number(d.dispatched) + " 次，派发失败 " + number(d.dispatch_failed) +
        " 次。优先愿望可与派发重叠，无法判断原目标是否推进。" : ""));
  const c = p.callbacks;
  const callbacks = metricCard("规划回调 · 本次运行", !c ? "暂无有效回执" : c.received ?
    "收到回调 " + number(c.received) + " 次" : "暂无回调样本",
    !c ? "缺少有效分项，可能无样本或版本未上报。" : "覆盖 " + scope(c) + "，调用 " + number(c.calls) +
      " 次，派发 " + number(c.dispatched) + " 次。" + (c.received ?
      "请求耗时不足 2 秒 " + number(c.under_2s) + " 次，2 秒至不足 5 秒 " + number(c.from_2_to_under_5s) +
      " 次，5 秒及以上 " + number(c.from_5s) + " 次。其中请求到期 " + number(c.request_deadline) +
      " 次，丢弃 " + number(c.discarded) + " 次，两者可重叠。仅凭回调无法判断原目标是否推进。" : ""));
  const expiry = p.timeout_reasons;
  const timeout = metricCard("规划超时 · 本次运行", !expiry ? "暂无有效回执" : expiry.timeout ?
    "超时 " + number(expiry.timeout) + " 次" : "暂无超时样本",
    !expiry ? "缺少有效分项，可能无样本或版本未上报。" : "覆盖 " + scope(expiry) + "。" +
      (expiry.timeout ? "请求到期 " + number(expiry.request) + " 次，回调前 " + number(expiry.before_callback) +
        " 次，回调后 " + number(expiry.after_callback) + " 次。请求到期优先归类，超时规划未派发。" : ""));
  const r = p.stale_reasons;
  const stateDetail = (phase, counts) => counts ? phase + "新事件 " + number(counts.event) +
    "、换图 " + number(counts.floor) + "、等级或转数变化 " + number(counts.life) +
    "、目标变化 " + number(counts.goal) + "、意图期限变化 " + number(counts.intent_until) +
    "、未就绪 " + number(counts.busy) + "。" : "";
  const stale = metricCard("规划失效 · 本次运行", !r ? "暂无有效回执" : r.before || r.after ?
    "回调前 " + number(r.before) + " 次，回调后 " + number(r.after) + " 次" : "暂无失效样本",
    !r ? "当前线路缺少完整的失效分类。" : "覆盖 " + scope(r) + "。失效的规划未派发。" +
      (r.before ? stateDetail("回调前", r.before_state) : "") +
      (r.after ? stateDetail("回调后", r.after_state) : "") +
      (r.after ? "回调后因状态变化 " + number(r.after - r.wish - r.action - r.supply_need - r.supply_quote - r.training_quote) +
        " 次，选项复核未通过的次数为愿望 " + number(r.wish) + "、行动 " + number(r.action) +
        "、补给需求 " + number(r.supply_need) + "、补给报价 " + number(r.supply_quote) +
        "、练级方案 " + number(r.training_quote) + "。" : ""));
  const moved = p.floor_stale, retry = p.floor_rechecks;
  const floor = metricCard("换图作废 · 本次运行", moved ?
    "回调前 " + number(moved.before) + " 次，回调后 " + number(moved.after) + " 次" : "暂无有效回执",
    moved ? "作废统计覆盖 " + scope(moved) + "。" + (retry ?
      "原卡点重查覆盖 " + scope(retry) + "，排队 " + number(retry.queued) + " 次，发出 " + number(retry.sent) +
      " 次。发出已计入调用，无法据此判断行动派发或目标接回。" :
      "未见重查记录，可能无样本或版本未上报。") : "当前线路缺少有效的换图作废分类。");
  const s = p.supply;
  const supply = metricCard("模型补给 · 本次运行", !s ? "暂无有效回执" :
    s.bought || s.withdrawn || s.failed ? "购买 " + number(s.bought) + " 次，柜台取回 " + number(s.withdrawn) + " 次" :
    "暂无执行结果", s ? "覆盖 " + scope(s) + "。购买支出 " + number(s.gold) + " 石币，购买流程启动后失败 " +
      number(s.failed) + " 次。购买后流程仍可能失败。前往柜台不计取回，无法据此判断原目标是否推进。" : "当前线路缺少完整的补给统计。");
  const t = p.training;
  const training = metricCard("练级准备 · 本次运行", !t ? "暂无有效回执" : t.offers ?
    "提供方案 " + number(t.offers) + " 次，派发准备动作 " + number(t.preparations) + " 次" : "暂无可选方案样本",
    !t ? "当前线路缺少完整的练级统计。" : "覆盖 " + scope(t) + "。" + (t.preparations ?
      "售杂物后启动原路线 " + number(t.route_starts) + " 次，原出战宠在目标区域升级 " + number(t.pet_levels) +
      " 次。无法据此判断原目标是否接回。" : "未派发准备动作，无法判断练级成效。"));
  const o = p.outcomes;
  const cards = [calls, decisions, callbacks, timeout, stale, floor, flights];
  for (const [title, stages] of [["论坛补票决策", p.forum_flight_stages], ["本人经验补票决策", p.personal_flight_stages]]) {
    if (!stages) continue;
    cards.push(metricCard(title + " · 本次运行", stages.requests ?
      "带线索请求 " + number(stages.requests) + " 次，模型选中 " + number(stages.replies) + " 次" : "暂无请求样本",
      "完整分项覆盖 " + scope(stages) + "。" + (stages.requests ?
        "引擎派发 " + number(stages.dispatched) + " 次，实付 " + number(stages.paid) +
        " 次，原步骤推进 " + number(stages.advanced) + " 次。选中按复核前的回复计数，无法判断线索是否影响选择。" : "")));
  }
  cards.push(supply, training);
  const evidence = p.forum_training;
  if (evidence) {
    const stages = (action, row, milestone) => !row.offers ? action + "暂无方案样本。" :
      action + "方案 " + number(row.offers) + " 次，模型选中 " + number(row.replies) +
      " 次，引擎派发 " + number(row.dispatched) + " 次，" + milestone + " " + number(row.progressed) + " 次。";
    const offers = evidence.sale.offers + evidence.practice.offers;
    cards.push(metricCard("带论坛复验的练级准备 · 本次运行", offers ? "提供方案 " + number(offers) + " 次" : "暂无方案样本",
      stages("卖杂物", evidence.sale, "启动原路线") + stages("补练战宠", evidence.practice, "原宠在目标区域升级") +
      "覆盖 " + scope(evidence) +
      "。选中按复核前回复统计，无法判断复验是否影响了选择。"));
  }
  if (!o) return [...cards, metricCard("模型派发的脚本", "暂无分类", "当前线路未提供结果分类，无法判断脚本成效。")];
  const coverage = p.outcome_lines === p.lines ? "" : "仅 " + p.outcome_lines + "/" + p.lines + " 条线路有分类。";
  return [...cards, metricCard("模型派发的脚本", "有进展 " + number(o.useful) + " 次",
    coverage + "完成无进展 " + number(o.no_progress) + " · 尝试前暂停 " + number(o.before_attempt) +
    " · 补给暂停 " + number(o.supply_pause) + " · 战败 " + number(o.defeat) +
    " · 条件受阻 " + number(o.blocked) + " · 其他中断 " + number(o.interrupted))];
}

// Residents' blocked goals (#615 ledger phase 2): aggregate counts summed over lines.
function workBlockCards(b) {
  if (!b) return [];
  const a = b.resume;
  const misses = a?.misses;
  const causes = [["blocked", "再次受阻"], ["deadline", "超过接回时限"], ["activity_changed", "活动条件变化"],
    ["interrupted", "再次被打断"], ["superseded", "被其他接回请求替代"], ["closed", "原条目已结束"],
    ["queue_full", "排队已满"], ["life_ended", "本世结束"]];
  const detail = !misses ? "未接回原因缺报或计数不一致。" :
    "原因覆盖 " + misses.lines + "/" + a.total_lines + " 条线路，" +
    (misses.count ? "解释 " + number(misses.count) + "/" + number(a.resume_failed) + " 次未接回。" +
      causes.filter(([key]) => misses.reasons[key] > 0)
        .sort(([x], [y]) => misses.reasons[y] - misses.reasons[x])
        .map(([key, name]) => name + " " + number(misses.reasons[key])).join(" · ") + "。" :
      "覆盖线路暂无未接回记录。");
  const resume = metricCard("台账接回 · 各线当前进程", !a ? "暂无有效回执" : a.decided ?
    "已判定 " + number(a.decided) + " 次，接回 " + number(a.resumed) + " 次，未接回 " + number(a.resume_failed) + " 次" :
    "暂无已判定样本", a ?
    "覆盖 " + a.lines + "/" + a.total_lines + " 条线路。继承 " + number(a.resume_inherited) +
    " · 新排队 " + number(a.resume_queued) + " · 待定 " + number(a.resume_pending) +
    "。意图应用 " + number(a.resume_applied) + " 次，可重复。" + detail + "接回仅表示原任务恢复运行，越过断点需另行核实。" :
    "缺少完整且一致的接回计数。");
  const r = b.by_reason;
  const names = [["no_spot", "没有合适的练级点"], ["pet_weak", "宠物素质不够"], ["gold", "缺钱"], ["item", "缺道具"],
    ["quest_location", "任务接不上"], ["route", "路线走不通"]];
  const coverage = lines => "（覆盖 " + lines + "/" + b.total_lines + " 条线路）";
  const switches = b.switch_lines ? "改做别的 " + number(b.switched_after_block) + " 次" + coverage(b.switch_lines) :
    "改做次数暂无有效回执";
  const releases = b.release_lines ? (b.block_releases ?
    "已结束 " + number(b.block_releases) + " 次，平均受阻 " + b.average_blocked_minutes + " 分钟" :
    "暂无已结束样本") + coverage(b.release_lines) : "受阻时长暂无有效回执";
  const fillers = b.filler_lines ? "新开补缺目标 " + number(b.fillers) + " 个，按时补上 " +
    number(b.fillers_closed) + " 个" + coverage(b.filler_lines) : "补缺暂无有效回执";
  function fundingCard(fare, label) {
    if (!fare) return [];
    const expiry = fare.expired_short == null ? "" : "，到期未筹足 " + number(fare.expired_short) + " 次";
    return [metricCard("采猎筹款 · " + label + " · 各线当前进程", fare.requests ?
      "带" + label + "的请求 " + number(fare.requests) + " 次，模型选择采猎 " + number(fare.forage_replies) + " 次" :
      "暂无请求样本", "统计范围" + coverage(fare.lines) + "。" + (fare.requests ?
        "引擎派出 " + number(fare.trips) + " 次，筹足 " + number(fare.funded) + " 次" + expiry +
        "，接回原任务 " + number(fare.resumed) + " 次，完成原任务 " + number(fare.completed) +
        " 次。选择按复核前回复计。同一请求可带两种线索，不能相加或推断选择原因。" : ""))];
  }
  return [
    metricCard("居民受阻记账 · 各线当前进程", b.block_lines ?
      number(b.blocks) + " 次（覆盖 " + b.block_lines + "/" + b.total_lines + " 条线路）" : "暂无有效回执",
      (r && b.reason_lines ? "原因覆盖 " + b.reason_lines + "/" + b.total_lines + " 条线路：" +
        names.map(([key, label]) => label + " " + number(r[key])).join(" · ") : "暂无完整一致的原因分项") +
      "（台账 " + (b.mode || "—") + "）。同一目标重试可重复记账，不能据此推算人数、练级方案数或模型失败次数。"),
    metricCard("受阻后的去向 · 各线当前进程", switches, releases + " · " + fillers +
      "。改做、结束和补上可来自上个进程的目标，不能据此推算接回率。"),
    resume,
    ...fundingCard(b.planner?.peer_fare, "同伴完成先例"),
    ...fundingCard(b.planner?.own_fare_gap, "本人上趟差额"),
    ...plannerCards(b.planner),
  ];
}

function renderTrainingMetrics() {
  if (el("campaign").value === liveArchiveSource) {
    renderLiveArchiveMetrics();
    return;
  }
  const training = data.training;
  const s = data.selected;
  el("training-details-title").textContent = "训练统计与模型评估";
  el("training-details-caption").textContent = "来自所选的离线训练存档和历史评估批次。";
  const active = training?.active_lanes || 0;
  el("training-status").hidden = false;
  el("training-status").textContent = active
    ? "正在运行 " + number(active) + " 条离线训练线"
    : "当前没有离线训练运行。下方是保留的训练记录。";
  const lanes = data.campaigns.filter((lane) => /^residents-(10000|lane-[b-d])$/.test(lane.id));
  const completed = new Set(lanes.flatMap((lane) => Object.entries(lane.career?.profiles || {})
    .filter(([, actor]) => actor.complete).map(([key]) => key))).size;
  const careerTarget = lanes.find((lane) => lane.career?.target)?.career.target || 11;
  const phase = lanes.some((lane) => lane.training_phase === "ratio-evaluation") ? "模型比例评估" : "完整流程训练";
  const current = s && (data.live_round ?? s.completed_rounds);
  const summaries = [
    ...(training?.target ? [metricCard("累计离线训练", number(training.completed) + " 轮",
      "四条训练线的模拟循环累计 · 原计划 " + number(training.target) + " 轮",
      training.completed * 100 / training.target)] : []),
    ...(s ? [metricCard("所选训练线", number(current) + " 轮",
      (runPhases[s.status] || s.status) + " · 本段目标 " + number(s.target_rounds) + " 轮",
      s.target_rounds ? current * 100 / s.target_rounds : null)] : []),
    ...(lanes.length ? [metricCard("生涯达标", completed + " / " + careerTarget + " 人",
      phase + " · 六转后 Lv.140 并完成必做任务", completed * 100 / careerTarget)] : []),
  ];
  el("training-metrics").replaceChildren(...(summaries.length ? summaries : [empty("暂无训练记录")]));

  const modelRuns = data.tests.filter((item) => item.id.startsWith("model-wave-") && item.checkpoints > 0);
  const trials = modelRuns.reduce((total, item) => total + item.checkpoints, 0);
  const modeled = modelRuns.reduce((total, item) => total + item.modelled, 0);
  const plans = lanes.reduce((total, lane) => total + (lane.model_plans || 0), 0);
  const latest = lanes.map((lane) => lane.resident_planning).filter(Boolean)
    .sort((a, b) => b.updated - a.updated)[0];
  const planDetail = latest?.error === "subscription_limit" ? "最近一批因订阅额度回退到脚本"
    : latest?.accepted ? "最近一批收到 " + number(latest.accepted) + " 条可用建议"
    : latest ? "最近一批未取得可用建议" : "历次离线训练接受的模型建议";
  el("training-details").replaceChildren(
    ...(s ? [
      metricCard("所选训练线战斗", number(s.battles) + " 场",
        "含战宠 " + number(s.pet_battles_observed) + " 场 · 含骑乘 " + number(s.mounted_battles_observed) + " 场"),
      metricCard("所选训练线最高等级", s.max_level ? "Lv." + s.max_level : "—",
        "历史记录 · 最高战宠 " + (s.max_pet_level ? "Lv." + s.max_pet_level : "—")),
    ] : []),
    metricCard("历史模型建议", number(plans) + " 条", planDetail),
    metricCard("模型强化测试", trials ? number(modeled) + " / " + number(trials) : "—",
      trials ? "测试检查点中采用模型决策的次数 · 正式运行另有低于 15% 的目标" : "暂无强化测试记录")
  );
}

function renderLiveArchiveMetrics() {
  const game = data.game;
  const lines = game?.live?.lines || [];
  const residents = game?.residents || [];
  const sum = (key) => lines.reduce((total, line) => total + (line[key] || 0), 0);
  const trained = residents.filter((actor) => actor.Level >= data.rules.min_rebirth_level).length;
  const completed = residents.filter((actor) => actor.Level >= data.rules.max_level && actor.Trans >= data.rules.max_rebirths).length;
  const reborn = residents.filter((actor) => actor.Trans > 0).length;
  const maxLevel = Math.max(0, ...residents.map((actor) => actor.Level || 0));
  const roster = sum("roster_size") || residents.length;
  el("training-status").textContent = lines.length ? "" : "显示 8801 最近的存档快照，等待实时状态。";
  el("training-status").hidden = lines.length > 0;
  el("training-metrics").replaceChildren(
    metricCard("8801 居民", lines.length ? number(residents.length) + " / " + number(roster) : number(residents.length) + " 人",
      lines.length ? "在线人数 / 名册人数" + (sum("paused_residents") ? " · 休眠 " + number(sum("paused_residents")) + " 人" : "") : "最近存档"),
    metricCard("一转练级进度", maxLevel ? "Lv." + maxLevel : "—",
      number(trained) + " 人达到 Lv." + data.rules.min_rebirth_level + " · " + number(reborn) + " 人已转生"),
    metricCard("六转满级", number(completed) + " 人",
      data.rules.max_rebirths + " 转 Lv." + data.rules.max_level + " · 必做任务需另核对")
  );
  el("training-details-title").textContent = "运行统计与模型评估";
  el("training-details-caption").textContent = "战斗回合与行为调度从本次开服开始累计。";
  el("training-details").replaceChildren(
    metricCard("居民战斗回合", lines.length ? number(sum("battle_rounds")) : "—", "纯居民战斗合计"),
    metricCard("居民行为调度", lines.length ? number(sum("actions")) : "—", "走路、补给及其他行为调度合计"),
    metricCard("真服模型参与比例", "待统计", "离线训练结果可在右上角切换存档查看")
  );
}

function recordLiveSample(game) {
  const time = game?.live?.updated;
  if (!time || time <= (liveSamples.at(-1)?.round || 0)) return;
  const residents = game.residents || [];
  const fighting = residents.filter((actor) => actor.Activity === "战斗");
  const levels = residents.map((actor) => actor.Level || 0).filter((level) => level > 0);
  liveSamples = liveSamples.filter((point) => point.round >= time - 240);
  liveSamples.push({
    round: time,
    battles: fighting.length,
    pet_battles: fighting.filter((actor) => actor.BattlePet).length,
    mounted_battles: fighting.filter((actor) => actor.Mount).length,
    max_level: Math.max(0, ...levels),
    average_level: levels.length ? Math.round(levels.reduce((sum, level) => sum + level, 0) / levels.length * 10) / 10 : 0,
  });
}

function residentPointLedger(actor) {
  const state = actor.aiIntent?.state;
  const detailed = actor.TotalPoints != null || actor.aiTrainingPoints != null;
  if (!detailed && state) {
    return { total: state.total, train: state.training, aid: state.Aid, trade: state.Trade,
      milestones: state.Milestones, spent: state.spent ?? 0, fromDecision: true };
  }
  const train = actor.aiTrainingPoints ?? 0;
  const aid = actor.aiHelpPoints ?? 0;
  const trade = actor.TradePoints ?? actor.EconomyPoints ?? 0;
  const milestones = actor.MilestonePoints ?? 0;
  const spent = actor.BehaviorSpent ?? 0;
  return { total: actor.TotalPoints ?? (detailed ? train + aid + trade + milestones - spent : null),
    train, aid, trade, milestones, spent };
}

function signedBehaviorPoints(value) {
  if (value == null) return "—";
  const magnitude = Math.abs(value);
  const digits = magnitude < 1 ? 2 : 1;
  const amount = magnitude.toLocaleString("zh-CN", { maximumFractionDigits: digits });
  if (value === 0) return "0";
  return (value > 0 ? "+" : "−") + (amount === "0" ? "<0.01" : amount);
}

function residentCareer(actor) {
  // A live successor can supersede a saved predecessor still awaiting rebirth.
  const livelihood = actor?.Human ? null : actor?.Livelihood || actor?.aiLivelihood;
  const pending = livelihood?.reincarnate;
  const cause = ["末尾淘汰", "负分淘汰"].includes(pending?.cause) ? pending.cause : "";
  const due = Date.parse(livelihood?.due || "");
  const status = pending ? [cause, "待投胎"].filter(Boolean).join(" · ")
    : due > 0 ? "生计观察 · " + stamp(Math.floor(due / 1000)) + "复核" : "正常";
  return { livelihood, pending: Boolean(pending), observing: !pending && due > 0, status };
}

function residentTableRow(actor) {
  const map = actor.Map || actor.Floor || null;
  const position = map == null || actor.X == null || actor.Y == null ? map : map + " (" + actor.X + ", " + actor.Y + ")";
  const activity = actor.WaitSeconds ? actor.Activity + " " + actor.WaitSeconds + " 秒" : actor.Activity;
  const action = [...new Set([activity, actor.Goal || actor.aiGoal].filter(Boolean).map((key) => activityLabels[key] || key))].join(" · ");
  const health = actor.HP == null ? null : actor.HP + "/" + actor.MaxHP + " · " + actor.MP + "/" + actor.MaxMP;
  const rate = actor.aiTrainingRate;
  const { total } = residentPointLedger(actor);
  const { livelihood, pending, observing } = residentCareer(actor);
  const generation = Number.isInteger(livelihood?.generation) && livelihood.generation > 0 ? livelihood.generation : null;
  // Compact markers (#525): a negative balance, or a career under 生计观察 (recovery guidance, not a cull).
  const marks = [total != null && total < 0 ? "负分" : null, observing ? "生计观察" : null]
    .filter(Boolean);
  const totalText = total?.toFixed(1) ?? (actor.Human ? null : "待更新");
  const values = [actor.Name, actor.Level, actor.Trans, generation, rate, total, actor.BehaviorRate, actor.BehaviorChange, actor.Gold,
    map == null ? null : [String(map), actor.X, actor.Y], action || null,
    health == null ? null : [actor.HP, actor.MP], actor.BattlePet || null, actor.aiMount || null];
  const cells = [actor.Level, actor.Trans, generation == null ? null : "第 " + generation + " 世" + (pending ? " · 待投胎" : ""), rate?.toFixed(1),
    marks.length && totalText ? totalText + " · " + marks.join(" · ") : totalText,
    signedBehaviorPoints(actor.BehaviorRate),
    actor.BehaviorChange == null && actor.BehaviorRate != null ? "尚无变动" : signedBehaviorPoints(actor.BehaviorChange),
    actor.Gold,
    position, action || null, health, actor.BattlePet || null,
    actor.Human ? null : actor.aiMount === null ? "待新存档" : actor.aiMount || "步行"];
  return { actor, values, cells };
}

function compareResidentValues(a, b, direction) {
  if (a == null || b == null) return Number(a == null) - Number(b == null);
  if (Array.isArray(a) && Array.isArray(b)) {
    for (let i = 0; i < a.length; i++) {
      const order = compareResidentValues(a[i], b[i], direction);
      if (order) return order;
    }
    return 0;
  }
  return direction * (typeof a === "number" && typeof b === "number" ? a - b : residentCollator.compare(a, b));
}

function renderActivityPhases(live) {
  const box = el("activity-phases");
  if (!box) return;
  box.replaceChildren();
  box.hidden = !live;
  if (!live) return;
  const phases = live.activity_phases;
  if (!phases) {
    box.append(node("span", "暂无完整的在线活动统计"));
    return;
  }
  box.append(node("span", "当前活动 · 每人只计一次，未判定不代表空闲"));
  const labels = { route: "跑图", battle: "战斗", dialogue: "对话", trading: "交易",
    supply: "补给护理", waiting: "等待或暂停", script: "执行脚本", unknown: "未判定" };
  for (const [group, title] of [["humans", "真人"], ["residents", "居民"]]) {
    const row = node("div", null, "phase-row");
    row.append(node("strong", title));
    for (const [key, label] of Object.entries(labels)) {
      const count = phases[group][key];
      const cell = node("span", label);
      cell.append(node("b", count, count ? "occupied" : ""));
      row.append(cell);
    }
    box.append(row);
  }
}

function renderGameSaves() {
  renderActivityPhases(data.game?.live);
  const game = data.game;
  const residents = game?.residents || [];
  const live = game?.live;
  const scoreStatus = el("game-score-status");
  if (scoreStatus) {
    const needsReload = residents.length > 0 && !game.behavior_score_version &&
      residents.every((actor) => actor.BehaviorRate == null);
    scoreStatus.textContent = needsReload ? "8802 后台仍在使用旧版统计，请重启 stoneage-dashboard.service 以显示行为分。" : "";
    scoreStatus.hidden = !needsReload;
  }
  const table = el("game-save-rows");
  const focused = table.contains(document.activeElement) ? document.activeElement.dataset.residentProfile : null;
  let focusTarget;
  const humans = (live?.lines || []).flatMap((line) => line.human_players || [])
    .sort((a, b) => residentCollator.compare(a.Name, b.Name))
    .map((actor) => ({ ...actor, Human: true }));
  const rows = [...humans, ...residents].map(residentTableRow);
  if (residentSortColumn >= 0) {
    rows.sort((a, b) => compareResidentValues(a.values[residentSortColumn], b.values[residentSortColumn], residentSortDirection)
      || residentCollator.compare(a.actor.Name, b.actor.Name));
  }
  table.replaceChildren(...rows.map(({ actor, cells }) => {
    const row = node("tr");
    const nameCell = node("th");
    nameCell.scope = "row";
    if (actor.Human) {
      nameCell.append(node("span", actor.Name), node("span", "真人", "human-row-tag"));
    } else {
      row.dataset.residentProfile = actor.Profile;
      const name = node("button", actor.Name, "resident-row-button");
      name.type = "button";
      name.dataset.residentProfile = actor.Profile;
      name.setAttribute("aria-controls", "game-history-panel");
      nameCell.append(name);
      if (actor.Profile === focused) focusTarget = name;
    }
    row.append(nameCell);
    for (const [index, value] of cells.entries()) {
      const cell = node("td", value ?? "—");
      if (index === 6 && actor.BehaviorChangeAt) cell.title = stamp(actor.BehaviorChangeAt);
      if (index === 9 && actor.Decision) cell.title = actor.Decision;
      row.append(cell);
    }
    return row;
  }));
  const select = el("game-profile");
  const selected = select.value;
  if (residents.length !== select.options.length ||
      residents.some((actor, i) => actor.Profile !== select.options[i]?.value || actor.Name !== select.options[i]?.text)) {
    select.replaceChildren(...residents.map((actor) => new Option(actor.Name, actor.Profile)));
    if (residents.some((actor) => actor.Profile === selected)) select.value = selected;
  }
  select.disabled = !residents.length;
  if (focusTarget) focusTarget.focus({ preventScroll: true });
  renderGameHistory();
}

el("game-sort-headers").addEventListener("click", (event) => {
  const button = event.target.closest("button");
  if (!button) return;
  const heading = button.closest("th");
  const column = heading.cellIndex;
  if (column === residentSortColumn) {
    residentSortDirection *= -1;
  } else {
    residentSortColumn = column;
    residentSortDirection = button.hasAttribute("data-descending") ? -1 : 1;
  }
  el("game-sort-headers").querySelector("[aria-sort]")?.removeAttribute("aria-sort");
  heading.setAttribute("aria-sort", residentSortDirection === 1 ? "ascending" : "descending");
  renderGameSaves();
});

function openResidentHistory(profile, keyboard) {
  el("game-profile").value = profile;
  renderGameHistory();
  el("game-history-panel").scrollIntoView({ block: "start" });
  if (keyboard) el("game-history-title").focus({ preventScroll: true });
}

el("game-save-rows").addEventListener("click", (event) => {
  const row = event.target.closest("tr[data-resident-profile]");
  if (row) openResidentHistory(row.dataset.residentProfile, event.detail === 0);
});

const historyCategories = [
  ["成长与任务", ["升级", "转生", "满级结算", "任务", "挑战", "挑战战报", "培养", "改名"]],
  ["宠物与装备", ["捕获", "NPC 领宠", "战宠", "装备", "骑乘", "宠物转生", "合成", "制作", "初始配置", "旧版初始配置"]],
  ["互动与经济", ["互助", "交易", "摊位买入", "摊位售出", "出售", "经济", "拾取", "治疗", "借贷", "还款", "服主发放", "揽货", "交货", "货运结算", "公开喊话", "私信", "聊天", "组队", "练级分享", "练级复测", "家族", "NPC", "名片", "邮件", "仓库"]],
  ["日常行动", ["打算", "赶路", "换练级点", "补给", "整理背包", "存档基线", "检查点", "创建"]],
];

const routineHistoryKinds = new Set([...historyCategories[3][1], "公开喊话", "私信", "聊天", "NPC", "石币流水"]);

function matchingHistory(events, category, query) {
  const kinds = historyCategories.find(([name]) => name === category)?.[1];
  const needle = query.trim().toLowerCase();
  return events.filter((event) => (category === "重要进展" ? !routineHistoryKinds.has(event.kind) : !kinds || kinds.includes(event.kind)) &&
    (!needle || [event.kind, event.peer, event.text].some((value) => value?.toLowerCase().includes(needle))));
}

function foldHistory(events) {
  const entries = [];
  for (const event of events.slice().reverse()) {
    const previous = entries.at(-1);
    if (previous && !event.goldDelta && previous.event.kind === event.kind && previous.event.text === event.text &&
        previous.event.peer === event.peer && previous.event.points === event.points) {
      previous.repeats++;
    } else {
      entries.push({ event, repeats: 1 });
    }
  }
  return entries;
}

function historyEntry({ event, repeats }) {
  const position = event.round != null ? "第 " + number(event.round) + " 轮" : event.at ? stamp(event.at) : "日期未记录";
  const headline = event.kind + (event.peer ? " · " + event.peer : "");
  const cash = event.goldDelta ? " · " + (event.goldDelta > 0 ? "+" : "") + number(event.goldDelta) +
    " 石币，余额 " + number(event.goldBalance) : "";
  return listRow(headline, event.text + cash, repeats > 1 ? "×" + repeats : null, "sky", position);
}

function residentWallet(actor) {
  const box = node("details", null, "history-details");
  const summary = node("summary", "查看石币流水与成交");
  const body = node("div");
  box.append(summary, body);
  box.addEventListener("toggle", async () => {
    if (!box.open) return;
    body.replaceChildren(empty("读取账本中"));
    try {
      const response = await fetch("api/resident-history?view=money&profile=" + encodeURIComponent(actor.Profile));
      if (!response.ok) throw new Error(response.status);
      const wallet = await response.json();
      if (!Number.isFinite(wallet.income) || !Number.isFinite(wallet.spent) || !wallet.market) throw new Error("账本接口尚未更新");
      const market = wallet.market;
      const cash = node("details", null, "history-details");
      cash.append(node("summary", "最近石币流水"),
        ...(wallet.events.length ? wallet.events.map((event) => historyEntry({ event, repeats: 1 })) : [empty("暂无已核对的收支")]));
      const walletScope = (value) => value.generation == null ? "已记录期间" : "第 " + number(value.generation) + " 生涯";
      const balanceDetail = (value) => [
        Number.isFinite(value.opening_balance) ? "记录起点 " + number(value.opening_balance) : "期初未记录",
        "流入 " + number(value.income),
        "流出 " + number(value.spent),
        Number.isFinite(value.balance) ? "存档余额 " + number(value.balance) : "",
      ].filter(Boolean).join(" · ");
      const previous = wallet.previous;
      const savedLife = previous ? node("details", null, "history-details") : null;
      if (savedLife) {
        savedLife.append(
          node("summary", "上一生涯 · " + balanceDetail(previous)),
          node("p", "摆摊售出 " + number(previous.market.stall_sales) + " 笔 · 扣税后实收 " + number(previous.market.stall_income) + " 石币"),
          node("p", "摊位买入 " + number(previous.market.stall_buys) + " 笔 · 支出 " + number(previous.market.stall_spent) + " 石币"),
          node("p", "直接交易 " + number(previous.market.direct_trades) + " 笔"),
          ...(previous.unreconciled ? [node("p", "未能从已有账本归因的余额变化 " + number(previous.unreconciled) + " 石币")] : []),
        );
      }
      body.replaceChildren(
        node("p", walletScope(wallet) + " · " + balanceDetail(wallet)),
        ...(wallet.unreconciled ? [node("p", "未能从已有账本归因的余额变化 " + number(wallet.unreconciled) + " 石币")] : []),
        node("p", "摆摊售出 " + number(market.stall_sales) + " 笔 · 扣税后实收 " + number(market.stall_income) + " 石币"),
        node("p", "摊位买入 " + number(market.stall_buys) + " 笔 · 支出 " + number(market.stall_spent) + " 石币"),
        node("p", "直接交易 " + number(market.direct_trades) + " 笔"),
        node("strong", "最近成交"),
        ...(market.events.length ? market.events.map((event) => historyEntry({ event, repeats: 1 })) : [empty("没有已记录的成交")]),
        cash,
        ...(savedLife ? [savedLife] : []),
      );
    } catch {
      body.replaceChildren(empty("暂时无法读取账本，重新展开可重试"));
    }
  });
  return box;
}

function createHistoryView() {
  const root = node("div", null, "history-view");
  const overview = node("div", null, "history-overview");
  const details = node("details", null, "history-details");
  const summary = node("summary", "筛选与查看履历");
  const controls = node("div", null, "interaction-filters history-filters");
  const type = node("select");
  const typeLabel = node("label", "分类 ");
  type.append(...["重要进展", "全部", "成长与任务", "宠物与装备", "互动与经济", "日常行动"].map((name) => new Option(name)));
  typeLabel.append(type);
  const searchLabel = node("label", "搜索 ");
  const search = node("input");
  search.type = "search";
  search.placeholder = "事件、宠物或队友";
  searchLabel.append(search);
  controls.append(typeLabel, searchLabel);
  const count = node("p", null, "history-count");
  const list = node("div", null, "list");
  const more = node("button", "显示更多", "outline");
  more.type = "button";
  details.append(summary, controls, count, list, more);
  root.append(overview, details);

  let profile, events = [], limit = 15;
  function renderDetail() {
    const matches = matchingHistory(events, type.value, search.value);
    const folded = foldHistory(matches);
    count.textContent = "匹配 " + number(matches.length) + " 条" +
      (matches.length === folded.length ? "" : " · 合并后 " + number(folded.length) + " 条");
    list.replaceChildren(...(folded.length ? folded.slice(0, limit).map(historyEntry) : [empty("没有匹配的记录")]));
    more.hidden = folded.length <= limit;
  }
  for (const control of [type, search]) control.addEventListener("input", () => { limit = 15; renderDetail(); });
  more.addEventListener("click", () => { limit += 15; renderDetail(); });
  return { root, update(key, records, placeholder) {
    if (profile !== key) {
      profile = key;
      limit = 15;
      type.value = "重要进展";
      search.value = "";
      details.open = false;
    }
    events = records || [];
    const highlights = foldHistory(matchingHistory(events, "重要进展", ""));
    const seen = new Set();
    const latest = highlights.filter(({ event }) => {
      if (seen.has(event.kind)) return false;
      seen.add(event.kind);
      return true;
    }).slice(0, 3);
    overview.replaceChildren(...(events.length ? [
      node("p", "近期重要进展 · 已载入 " + number(events.length) + " 条", "history-count"),
      ...(latest.length ? latest.map(historyEntry) : [empty("暂无重要进展，展开可查看日常或互动")]),
    ] : [empty(placeholder)]));
    summary.textContent = "筛选与查看履历（" + number(events.length) + " 条）";
    details.hidden = !events.length;
    renderDetail();
  } };
}

function renderGameHistory() {
  const profile = el("game-profile").value;
  for (const row of el("game-save-rows").querySelectorAll("tr[data-resident-profile]")) {
    const selected = row.dataset.residentProfile === profile;
    row.classList.toggle("is-selected", selected);
    row.querySelector("button").setAttribute("aria-pressed", selected);
  }
  const actor = data?.game?.residents?.find((row) => row.Profile === profile);
  if (actor?.Profile !== walletProfile) {
    walletProfile = actor?.Profile;
    walletBox = actor ? residentWallet(actor) : null;
    el("game-history-wallet").replaceChildren(...(walletBox ? [walletBox] : []));
  }
  const download = el("game-history-export");
  download.hidden = !actor;
  if (actor) download.href = "api/resident-history?profile=" + encodeURIComponent(actor.Profile);
  else download.removeAttribute("href");
  const character = el("game-character-details");
  character.hidden = !actor;
  if (character.dataset.profile !== profile) {
    character.open = false;
    character.dataset.profile = profile;
  }
  el("game-character-data").replaceChildren(...(actor ? savedCharacterDetails(actor) : []));
  const container = el("game-history");
  if (!container.contains(gameHistory.root)) container.append(gameHistory.root);
  gameHistory.update(actor?.Profile, actor?.History, actor ? "等待游戏服写入履历" : "暂无角色");
  renderCareerBooks(actor);
  const overview = el("game-history-profile");
  const stats = el("game-history-stats");
  stats.hidden = !actor;
  if (actor) {
    overview.replaceChildren(...residentNow(actor));
  } else {
    overview.replaceChildren();
  }
  const rows = [];
  const score = actor?.aiTrainingScore;
  if (score?.baseline) {
    rows.unshift(actorFields("练级评分 · 待实测", [["实验基线", score.perMinute.toFixed(1) + " 分/分钟"]]));
  } else if (score) {
    const net = (score.perMinute * Math.max(1, score.minutes)).toFixed(1);
    rows.unshift(actorFields("练级评分 · 最近一段", [
      ["练级效率", score.perMinute.toFixed(1) + " 分/分钟"],
      ["这一段净分", net + " 分"],
      ...(score.stage ? [["结算阶段", score.stage]] : []),
      ["统计时长", score.minutes.toFixed(1) + " 分钟"],
      ["实测经验", actor.aiTrainingRate == null ? "暂无" : actor.aiTrainingRate.toFixed(1) + " 经验/分钟"],
      ["经验进度折算", "+" + score.xp.toFixed(1) + " 分"],
      ["有经验的胜场", number(score.wins)],
      ...(score.supplyValue ? [["补品消耗", number(score.supplyValue) + " 石币估值 · −" + score.supplyCost.toFixed(1) + " 分"]] : []),
      ...(score.lowYieldCost ? [["连续低效练级扣分", "−" + number(score.lowYieldCost)]] : []),
      ["升级 · 死亡 · 战败 · 撤退", [score.levels, score.deaths, score.defeats, score.escapes].join(" · ")],
      ["战宠与骑宠升级 · 倒下", number(score.petLevels) + " · " + number(score.petDowns)],
      ["空跑", score.dry ? "是" : "否"],
    ]));
  }
  if (actor?.CashReserve != null) rows.unshift(actorFields("石币预算", [
    ["现金", number(actor.Gold)], ["诊费预留", number(actor.CashReserve)],
    ["未还本金", number(actor.Debt)], ["可支配", number(actor.Spendable)],
  ]));
  const { livelihood, status } = residentCareer(actor);
  if (livelihood) {
    rows.unshift(actorFields("居民生涯", [
      ["当前生涯", "第 " + number(livelihood.generation) + " 次"],
      ["本生涯最高行为分", number(livelihood.best)],
      ["状态", status],
    ]));
  }
  if (actor) rows.unshift(actorFields("家族与声望", [
    ["家族", actor.aiFamilyName || "暂无"], ["个人声望", number(Math.floor((actor.Fame || 0) / 100))],
    ["决斗点", number(actor.DP)],
  ]));
  if (actor?.aiCareer) rows.unshift(actorFields("阶段目标", [["目标", actor.aiCareer.name], ["准备", actor.aiCareer.next]]));
  if (actor?.PlayStyle || actor?.aiDisposition?.style) rows.unshift(actorFields("游玩风格与合作", [
    ["游玩风格", actor.PlayStyle || actor.aiDisposition.style],
    ["有过合作的居民", number(actor.Contacts ?? actor.aiContactCount ?? 0)],
  ]));
  if (actor?.aiIntent) {
    const aims = { train: "沿用练级点", explore: "尝试路线", team: "找人合作", rest: "补给", quest: "推进任务", craft: "制作装备", market: "处理旧货", freight: "运货赚钱", forage: "村外打猎补给", help: "就近互助", pet: "抓宠或练宠", script: "尝试脚本", build: "分配能力点" };
    const ranking = (actor.aiIntent.ranking || []).filter((candidate) => candidate.goal);
    const state = actor.aiIntent.state;
    const formatDelta = (delta) => (delta > 0 ? "+" : "") + delta.toFixed(2);
    rows.unshift(actorFields("居民当前打算", [
      ["选择", aims[actor.aiIntent.goal] || actor.aiIntent.goal], ["依据", actor.aiIntent.reason],
      ...(state ? [
        ["决策时", state.Rebirth + " 转 · Lv." + state.Level + " · " + state.Career + " · 累计 " + state.total.toFixed(1) + " 分"],
        ["人物面板攻／防／敏", [state.Attack, state.Defense, state.Speed].join("／") + " · 待加点 " + state.Unspent],
        ...(state.CombatSpeed == null ? [] : [
          ["战斗攻／防／出手速度", [state.CombatAttack, state.CombatDefense, state.CombatSpeed].join("／")],
        ]),
        ["战宠", state.Pet ? state.Pet + " Lv." + state.PetLevel + " · 耐久 " + state.PetHP + "% · 攻防敏 " +
          [state.PetAttack, state.PetDefense, state.PetSpeed].join("／") : "无"],
        ["血气与补给", state.HP + "%／" + state.MP + "% · 回复 " + state.Recovery + " 件 · 补气 " + state.Energy + " 件"],
        ["装备与骑乘", state.Gear + " 件装备 · " + (state.Weapon ? "有武器" : "空手") + " · " + (state.Mounted ? "骑乘" : "步行")],
        ["现金与空间", number(state.Spendable) + "／" + number(state.Gold) + " 石币可用 · 背包空 " + state.FreeBag + " 格 · 羽毛 " + state.Feathers + " 件"],
        ...(state.reviewPoints == null ? [] : [
          ["本次生计观察", "行为分 " + formatDelta(state.reviewPoints) + " · " +
            (state.reviewShortfall > 0 ? "补给与还款缺 " + number(state.reviewShortfall) + " 石币" : "补给与还款资金充足")],
        ]),
      ] : []),
      ...ranking.map(({ goal, rate, base, factors, reason }) => [
        aims[goal] || goal,
        (reason ? reason + " · " : "") + rate.toFixed(2) + " 分/分钟" + (base == null ? "" : " · 基础 " + base.toFixed(2)) +
          (factors?.length ? " · " + factors.map(({ label, delta }) => label + " " + formatDelta(delta)).join("，") : ""),
      ]),
    ]));
  }
  if (actor?.aiMarefiaPlan) rows.unshift(actorFields("MM 计划", [["当前打算", actor.aiMarefiaPlan]]));
  const careerProgress = actor?.aiCareerProgress;
  if (careerProgress?.fromLevel) {
    const result = careerProgress.result;
    rows.unshift(actorFields("六转满级核算", [
      ["记录起点", careerProgress.fromRebirth + " 转 · Lv." + careerProgress.fromLevel],
      ["在线累计", (careerProgress.seconds / 3600).toFixed(2) + " 小时"],
      ["在线经验/小时", careerProgress.seconds > 0 ? number(Math.round(careerProgress.experience * 3600 / careerProgress.seconds)) : "待记录"],
      ["观察到的转生等级", careerProgress.rebirthLevels?.join(" → ") || "暂无"],
      ["最终基础点数", result ? number(result.basePoints) + " · 未分配 " + number(result.unspent) : "六转 Lv.140 时结算"],
    ]));
  }
  el("game-history-stats-content").replaceChildren(...rows);
  renderStory(actor?.Profile);
}

function renderRules() {
  const r = data.rules;
  const live = el("campaign").value === liveArchiveSource;
  const highest = live ? Math.max(0, ...(data.game?.residents || []).map((actor) => actor.Level || 0)) : data.selected?.max_level;
  const reborn = live ? (data.game?.residents || []).filter((actor) => actor.Trans > 0).length : 0;
  el("level-cap").textContent = "上限 Lv." + (r.max_level || "—");
  el("milestones").replaceChildren();
  const milestones = [
    ["出生村循环", "补给、战宠、骑乘和野外练级", "已验证", "mint"],
    ["推进到 Lv." + r.min_rebirth_level, "当前最高 Lv." + (highest || "—"),
      live && (reborn || highest >= r.min_rebirth_level) ? "已有人达到" : "练级中", "gold"],
    ["一转前置", "事件 " + r.event_ids.join(" / ") + " · 携带" + r.first_guardian, live ? "按角色核对" : "待串联", ""],
    ["精灵王转生", r.destination + " · 转生后回 Lv." + r.rebirth_level, live ? number(reborn) + " 人已转生" : "待验证", ""],
  ];
  milestones.forEach(([title, note, state, color]) => {
    const li = node("li");
    const text = node("div");
    text.append(node("strong", title), node("p", note));
    li.append(text, badge(state, color));
    el("milestones").append(li);
  });
  el("references").replaceChildren();
  [["任务攻略", r.references.guide], ["版本任务库", r.references.quest_index], ["练宠与捕捉", r.references.pet_guide]].forEach(([title, url]) => {
    const a = node("a", title);
    a.href = url;
    a.target = "_blank";
    a.rel = "noreferrer";
    el("references").append(a);
  });
}

const equipSlots = ["头部", "衣服", "手持", "饰品一", "饰品二", "腰部", "盾牌", "鞋", "手套"];
const goalNames = { train: "继续练级", explore: "试附近练级格", rest: "回村休整" };

function actorFields(title, entries) {
  const group = node("section", null, "profile-group");
  group.append(node("h3", title));
  const list = node("dl", null, "profile-fields");
  for (const [label, value] of entries) list.append(node("dt", label), node("dd", value));
  group.append(list);
  return group;
}

function itemGroup(title, items, slots) {
  const section = node("section", null, "profile-group profile-backpack");
  section.append(node("h3", slots ? title + " · " + items.length + " / " + slots + " 格" : title));
  if (slots && items.length) {
    const bag = node("ul", null, "bag-items");
    for (const item of items) {
      const line = node("li");
      line.append(node("span", item.Name || "#" + item.ID), node("b", "×" + number(item.Count)));
      bag.append(line);
    }
    section.append(bag);
  } else {
    section.append(node("p", slots ? "空" : "等待新检查点"));
  }
  return section;
}

function savedCharacterDetails(actor) {
  const saved = actor.SavedProfile;
  const value = (n) => n == null ? "—" : number(n);
  const values = (entries) => entries.map(value).join(" / ");
  const health = (current, max, fallback) => {
    const shown = current ?? fallback;
    return (shown === -1 ? "满" : value(shown)) + (max == null ? "" : " / " + value(max));
  };
  const profession = ["未就职", "白狼勇士", "闇灵法师", "追猎者"][saved?.Profession];
  const basics = actorFields("基本信息", [
    ["等级 / 转生", values([actor.Level, actor.Trans])],
    ["本级经验", value(actor.Exp)], ["石币", value(actor.Gold)],
    ["耐久 / 上限", health(actor.HP, actor.MaxHP, saved?.HP)],
    ["气力 / 上限", health(actor.MP, actor.MaxMP, saved?.MP)],
    ["声望 / DP", values([actor.Fame == null ? null : Math.trunc(actor.Fame / 100), actor.DP])],
    ...(profession ? [["职业", profession + (saved.Profession ? " · Lv." + value(saved.ProfessionLevel) : "")]] : []),
  ]);
  if (!saved) return [basics, empty("角色存档资料尚未写入")];
  const groups = [basics, actorFields("属性与加点（存档）", [
    ["体力 / 腕力 / 耐力 / 敏捷", values([saved.Vital, saved.Str, saved.Tgh, saved.Dex])],
    ["未分配点数", value(saved.Points)],
    ["地 / 水 / 火 / 风", values([saved.Earth, saved.Water, saved.Fire, saved.Wind])],
    ["基础魅力", value(saved.Charm)],
    ["基础运气", saved.Luck === 0 ? "未抽取（默认 1）" : value(saved.Luck)],
    ...(saved.BaseCombat ? [["裸装耐久 / 攻 / 防 / 敏", values(saved.BaseCombat)]] : []),
    ...(saved.Profession > 0 ? [["职业技能点", value(saved.ProfessionPoints)]] : []),
  ])];
  const equipment = new Map((saved.Equipment || []).map((item) => [item.Slot, item]));
  groups.push(actorFields("装备（存档）", saved.Equipment ? equipSlots.map((slot, index) => {
    const item = equipment.get(index);
    return [slot, item ? (item.Name || "#" + item.ID) +
      (item.Durability > 0 ? " · 耐久 " + value(item.Durability) : "") : "空"];
  }) : [["资料", "暂无"]]));
  const petTitle = "宠物（存档）" + (saved.Pets ? " · " + saved.Pets.length + " / 5 格" : "");
  const pets = node("section", null, "profile-group profile-pets");
  pets.append(node("h3", petTitle));
  const petGrid = node("div", null, "profile-pet-grid");
  for (const pet of saved.Pets || []) {
    const petState = [pet.Battle && "出战", pet.Riding && "骑乘", pet.Standby && "待命"].filter(Boolean);
    const entry = node("article", null, "profile-pet");
    entry.append(node("strong", (pet.Slot + 1) + "号位 · " + pet.Name + " · Lv." + value(pet.Level)),
      node("p", [pet.Species !== pet.Name && pet.Species, petState.join(" / ") || "休息",
        value(pet.Transmigration) + " 转", "耐久 " + (pet.HP === -1 ? "满" : value(pet.HP))].filter(Boolean).join(" · ")));
    if (pet.BaseCombat) entry.append(node("p", "基础耐久 / 攻 / 防 / 敏 " + values(pet.BaseCombat)));
    if (pet.Element) entry.append(node("p", "地 / 水 / 火 / 风 " + values(pet.Element)));
    petGrid.append(entry);
  }
  pets.append(saved.Pets?.length ? petGrid : node("p", saved.Pets ? "宠物栏为空" : "暂无资料"));
  groups.push(pets, saved.Backpack ? itemGroup("背包（存档）", saved.Backpack, 45) :
    actorFields("背包（存档）", [["资料", "暂无"]]));
  return groups;
}

function petProfile(pet, stored = false) {
  const row = node("article", null, "profile-pet");
  const title = node("div", null, "actor-top");
  title.append(node("strong", pet.Name + " · Lv." + pet.Level), badge(
    [pet.Battle && "出战", pet.Riding && "骑乘中", pet.Standby && "待命"].filter(Boolean).join(" / ") || (stored ? "寄放" : "休息"),
    pet.Battle ? "mint" : pet.Riding ? "sky" : ""));
  row.append(title, node("p", "耐久 " + pet.HP + (pet.MaxHP ? " / " + pet.MaxHP : "") + " · 忠诚 " + pet.Loyalty
    + " · " + pet.Transmigration + " 转"), node("p", "地水火风 " + pet.Element.join(" / ")));
  if (pet.RideState) {
    const states = { never: "不可骑", locked: "未满足骑乘条件", temporarily: "暂缓骑乘",
      ready: stored ? "可骑 · 需先领回" : "可骑", unknown: "骑乘资格待查" };
    row.append(node("p", [states[pet.RideState], pet.RideReason].filter(Boolean).join(" · ")));
  }
  if (pet.Combat) {
    row.append(node("p", "攻击 / 防御 / 敏捷 " + pet.Combat.join(" / ") + " · 成长档次 " + pet.Rank));
  }
  const growth = (values) => values.map((value) => (value / 100).toFixed(2)).join(" / ");
  if (pet.ExpectedGrowth?.length) {
    row.append(node("p", "每级成长（攻 / 防 / 敏 / 耐久）"), node("p", "预计 " + growth(pet.ExpectedGrowth)));
  }
  if (pet.ObservedGrowth?.length) {
    row.append(node("p", (pet.GrowthHasBaseline ? "实测 " : "旧档估算 ") + growth(pet.ObservedGrowth)));
  }
  if (pet.Skills?.length) row.append(node("p", "技能 " + pet.Skills.join("、")));
  return row;
}

function renderActorDetail(actor) {
  const view = el("actor-detail");
  if (!actor) {
    view.replaceChildren();
    view.hidden = true;
    return;
  }
  view.hidden = false;
  const header = node("header", null, "profile-header");
  const identity = node("div");
  identity.append(node("h3", actor.Name), node("p",
    [actor.Map, actor.Position?.join(", "), "Lv." + actor.LevelTo, number(actor.Transmigration) + " 转"]
      .filter(Boolean).join(" · ")));
  const close = node("button", "收起", "outline");
  close.type = "button";
  close.addEventListener("click", () => { actorSelection = null; renderActors(); });
  header.append(identity, close);
  const intention = node("div", null, "profile-intention");
  intention.append(node("div", "当前目标", "metric-label"),
    node("strong", actor.Goal || actor.Activity || "等待采样"),
    node("p", actor.Decision || "等待新检查点记录决策依据"));
  if (actor.TrainingDestination) intention.append(node("p", "练级目的地 · " + actor.TrainingDestination));
  if (actor.CreditRelay) intention.append(node("p", "居民周转金经手人"));
  if (actor.CreditPrincipal) intention.append(node("p", "未还本金 · " + actor.CreditPrincipal + " 石币"));
  if (actor.DungeonBattles) intention.append(node("p", "本批已参战 · " + Object.entries(actor.DungeonBattles)
    .map(([map, battles]) => map + " " + number(battles) + " 场").join(" · ")));
  const saved = data.selected?.career?.profiles?.[actor.Profile];
  const last = actor.ModelDecision ? {
    goal: actor.ModelGoal, summary: actor.ModelDecision, outcome: actor.ModelOutcome,
  } : saved?.last_plan;
  if (last) {
    const line = node("p", null, "model-intention");
    line.append(badge("Luna", "gold"), document.createTextNode(
      [goalNames[last.goal] || last.goal, last.summary, last.outcome].filter(Boolean).join(" · ")
    ));
    intention.append(line);
  }
  const mount = actor.Pets?.find((pet) => pet.Riding);
  if (actor.Pets) intention.append(node("p", "当前骑乘 · " + (mount ? mount.Name : "步行")));
  const grid = node("div", null, "profile-grid");
  if (actor.BaseStats && actor.Element) {
    const [vital, strength, toughness, speed] = actor.BaseStats;
    const [earth, water, fire, wind] = actor.Element;
    const lv = actor.LevelTo;
    const build = lv <= 30 ? "每级敏 2、耐 1" : lv <= 60 ? "每级敏 1、耐 1、腕 1" : "每级敏 1、耐 2";
    grid.append(actorFields("属性与加点", [
      ["地 / 水 / 火 / 风", [earth, water, fire, wind].join(" / ")],
      ["体 / 腕 / 耐 / 敏", [vital, strength, toughness, speed].join(" / ")],
      ...(actor.EffectiveElement ? [
        ["实战地 / 水 / 火 / 风", actor.EffectiveElement.join(" / ")],
        ["攻击 / 防御 / 敏捷", actor.Combat.join(" / ")],
        ["魅力 / 基础魅力", actor.Charm + " / " + actor.BaseCharm],
        ["运气", number(actor.Luck)], ["石币", number(actor.Gold)],
      ] : []),
      ["未分配", number(actor.Points) + " 点"], ["脚本加点", build],
      ["耐久 / 气力", actor.HP + "/" + actor.MaxHP + " · " + actor.MP + "/" + actor.MaxMP],
      ["任务进度", number(saved?.quests?.length ?? actor.CompletedQuests?.length)
        + (data.selected?.career?.required ? " / " + data.selected.career.required : "")],
    ]));
  } else {
    grid.append(actorFields("属性与加点", [["采样状态", "等待新检查点"]]));
  }
  const worn = new Map((actor.Equipment || []).map((item) => [item.Slot, item]));
  grid.append(actorFields("装备", actor.Equipment ? equipSlots.map((slot, i) => {
    const item = worn.get(i);
    return [slot, item ? (item.Name || "#" + item.ID) + (item.Durability > 0 ? " · 耐久 " + item.Durability : "")
      + (item.Spirit ? " · " + item.Spirit + "（" + item.SpiritMP + " 气）" : "") : "空"];
  }) : [["采样状态", "等待新检查点"]]));
  const petTitle = "宠物" + (actor.Pets ? " · " + actor.Pets.length + " / 5 格" : "");
  const pets = node("section", null, "profile-group profile-pets");
  pets.append(node("h3", petTitle));
  const petGrid = node("div", null, "profile-pet-grid");
  for (const pet of actor.Pets || []) petGrid.append(petProfile(pet));
  pets.append(actor.Pets?.length ? petGrid : node("p", actor.Pets ? "宠物栏为空" : "等待新检查点"));
  grid.append(pets);
  grid.append(itemGroup("背包", actor.Backpack, actor.BackpackCapacity),
    itemGroup("道具仓库", actor.ItemStorage, actor.ItemStorageCapacity));
  const stored = node("section", null, "profile-group");
  const held = actor.PetStorage;
  stored.append(node("h3", "宠物寄放" + (held ? " · " + held.length + " / " + actor.PetStorageCapacity : "")));
  if (held?.length) stored.append(...held.map((pet) => petProfile(pet, true)));
  else stored.append(node("p", held ? "暂无寄放的宠物" : "等待新检查点"));
  grid.append(stored, actorFields("名片簿", [["已交换", actor.AddressCards
    ? actor.AddressCards.length ? actor.AddressCards.join("、") : "暂无名片"
    : "等待新检查点"]]));
  let history = view.querySelector(".simulation-history");
  if (!history) {
    history = node("section", null, "profile-group profile-backpack simulation-history");
    history.append(node("h3", "角色履历"), simulationHistory.root);
    view.replaceChildren(header, intention, history, grid);
  } else {
    view.children[0].replaceWith(header);
    view.children[1].replaceWith(intention);
    view.children[3].replaceWith(grid);
  }
  const profile = actor.Profile || actor.Name;
  simulationHistory.update(data.selected?.id + "/" + profile, data.histories?.[profile], "最近检查点暂无履历");
}

function liveResidentCard(actor) {
  const position = Number.isInteger(actor.X) && Number.isInteger(actor.Y) ? [actor.X, actor.Y] : null;
  const activity = actor.Activity || actor.aiGoal;
  const goal = actor.Goal || actor.aiGoal;
  return {
    ...actor,
    Position: position, LevelTo: actor.Level, Transmigration: actor.Trans,
    Activity: activityLabels[activity] || activity,
    Goal: activityLabels[goal] || goal,
    Decision: actor.Decision || actor.aiIntent?.reason,
  };
}

function residentCardPosition(actor) {
  const map = actor.Map || (actor.Floor == null ? "" : "楼层 " + actor.Floor);
  return [map, actor.Position && "(" + actor.Position.join(", ") + ")"].filter(Boolean).join(" ");
}

function renderLiveActorDetail(actor) {
  const view = el("actor-detail");
  if (!actor) {
    view.replaceChildren();
    view.hidden = true;
    return;
  }
  view.hidden = false;
  const title = node("header", null, "profile-header");
  const identity = node("div");
  identity.append(node("h3", actor.Name), node("p", residentCardPosition(actor)));
  const close = node("button", "收起", "outline");
  close.type = "button";
  close.addEventListener("click", () => { actorSelection = null; renderActors(); });
  title.append(identity, close);
  const grid = node("div", null, "profile-grid");
  const at = (seconds) => new Date(seconds * 1000).toLocaleTimeString("zh-CN", { hour12: false });
  grid.append(
    actorFields("行动", [["正在做", actor.Activity || "暂无记录"], ["打算", actor.Goal || "暂无记录"],
      ...(actor.WaitSeconds ? [["休整剩余", actor.WaitSeconds + " 秒"]] : []),
      ...(actor.LastMovedAt ? [["上次移动", at(actor.LastMovedAt)]] : []),
      ...(actor.LastBattleXPAt ? [["上次战斗经验", "+" + number(actor.LastBattleXP) + " · " + at(actor.LastBattleXPAt)]] : []),
      ...(actor.Decision ? [["依据", actor.Decision]] : [])]),
    actorFields("状态", [["等级", "Lv." + (actor.Level ?? "—")], ["转生", number(actor.Trans)],
      ...(actor.HP != null ? [["耐久", actor.HP + "/" + actor.MaxHP]] : []),
      ...(actor.MP != null ? [["气力", actor.MP + "/" + actor.MaxMP]] : []),
      ["石币", number(actor.Gold)]]),
    actorFields("宠物", [["出战宠", actor.BattlePet || "—"], ["骑乘", actor.Mount || actor.aiMount || "步行"]])
  );
  if (actor.TrainingWait) {
    const { reason, checks = [], recheckAt } = actor.TrainingWait;
    grid.append(actorFields("练级复查", [
      ["原因", reason],
      ...(recheckAt ? [["计划复查", at(recheckAt)]] : []),
      ...checks.map(({ direction, result }) => [direction, result]),
    ]));
  }
  if (actor.Personality?.mbti) {
    const { mbti, zodiac, bloodType } = actor.Personality;
    grid.append(actorFields("性格", [["MBTI", mbti], ["星座", zodiac], ["血型", bloodType], ["游玩倾向", actor.PlayStyle || "—"]]));
  }
  if (actor.ActiveScript) {
    const script = actor.ActiveScript;
    grid.append(actorFields("当前脚本", [["名称", script.title], ["用途", script.purpose],
      ...(script.line ? [["原脚本行号", number(script.line)]] : []),
      ...(script.step ? [["这一行在做什么", script.step]] : []),
      ...(script.retryCount ? [["已重试", number(script.retryCount) + " 次"]] : []),
      ...(script.waitSeconds ? [["本步等待", number(script.waitSeconds) + " 秒"]] : []),
      ...(script.legacyNotes?.length ? [["旧版准备提示", script.legacyNotes.join(" · ")]] : [])]));
  } else {
    const outcome = (actor.History || []).findLast((event) => ["脚本暂停", "脚本结束"].includes(event.kind));
    if (outcome) grid.append(actorFields("上次脚本", [[outcome.kind, outcome.text], ...(outcome.at ? [["时间", stamp(outcome.at)]] : [])]));
  }
  if (actor.PetOffer) {
    const pet = actor.PetOffer;
    grid.append(actorFields("可交易宠物", [["试养宠物", pet.name + " · Lv." + number(pet.level)],
      ["报价", number(pet.price) + " 石币"], ["游戏内交易", "/pettrade " + actor.Name]]));
  }
  const history = node("section", null, "profile-group profile-backpack");
  const historyHead = node("div", null, "panel-head");
  const download = node("a", "下载完整履历");
  download.href = "api/resident-history?profile=" + encodeURIComponent(actor.Profile);
  historyHead.append(node("h3", "角色履历"), download);
  const character = node("details", null, "history-details");
  const previous = view.querySelector("#live-character-details");
  character.dataset.profile = actor.Profile;
  character.open = previous?.open === true && previous.dataset.profile === actor.Profile;
  character.id = "live-character-details";
  const characterGrid = node("div", null, "profile-grid");
  characterGrid.append(...savedCharacterDetails(actor));
  character.append(node("summary", "角色资料"), characterGrid);
  history.append(historyHead);
  const career = residentCareer(actor);
  if (career.pending) {
    history.append(node("p", career.status + "。当前世代尚未结束。未交货、未还款或仍在组队等情况都可能推迟投胎。"));
  }
  history.append(character, simulationHistory.root);
  view.replaceChildren(title, grid, history);
  simulationHistory.update(liveArchiveSource + "/" + actor.Profile, actor.History, "暂无履历");
}

function renderActors() {
  const live = el("campaign").value === liveArchiveSource;
  el("resident-archive-stats").hidden = compactResidentCards;
  el("resident-cards").classList.toggle("compact-cards", compactResidentCards);
  const residents = live ? (data.game?.residents || []).map(liveResidentCard) : data.residents || [];
  const labels = ["全部", ...new Set(residents.map((r) => r.Activity || "已存档"))];
  if (!labels.includes(filter)) filter = "全部";
  el("filters").replaceChildren(...labels.map((label) => {
    const b = node("button", label);
    b.type = "button";
    b.setAttribute("aria-pressed", filter === label);
    b.addEventListener("click", () => { filter = label; renderActors(); });
    return b;
  }));
  const lines = data.game?.live?.lines || [];
  const roster = lines.reduce((total, line) => total + (line.roster_size || 0), 0);
  el("actor-caption").textContent = live ? [
    "8801 真服",
    lines.length ? residents.length + (roster ? " / " + roster : "") + " 在线" : residents.length + " 名角色 · 最近存档",
  ].join(" · ") : [
    archivedGroups[data.selected?.id], residents.length + " 名角色",
    data.live_round ? "本批实时采样" : "最近存档快照",
  ].filter(Boolean).join(" · ");
  const identify = (actor) => (live ? liveArchiveSource : data.selected?.id || "") + "/" + (actor.Profile || actor.Name);
  const selected = residents.find((actor) => identify(actor) === actorSelection);
  const cards = residents.filter((r) => filter === "全部" || filter === (r.Activity || "已存档")).map((r) => {
    const card = node("button", null, "actor");
    card.type = "button";
    card.setAttribute("aria-expanded", String(r === selected));
    card.setAttribute("aria-controls", "actor-detail");
    card.addEventListener("click", () => {
      actorSelection = r === selected ? null : identify(r);
      renderActors();
      if (actorSelection) el("actor-detail").scrollIntoView({ block: "nearest" });
    });
    const heading = node("div", null, "actor-top");
    const a = r.Activity || "已存档";
    heading.append(node("span", r.Name, "actor-name"), badge(a, a === "战斗" ? "red" : a === "练级" ? "mint" : ["走图", "赶路"].includes(a) ? "sky" : "gold"));
    const meta = node("div", null, "actor-meta");
    const mount = r.Pets?.find((pet) => pet.Riding);
    const fields = [["角色", "Lv." + (r.LevelTo || "—")], ["转生", number(r.Transmigration)]];
    if (r.BattlePet || r.PetLevelTo) fields.push(["战宠", r.BattlePet || "Lv." + r.PetLevelTo]);
    const mountName = r.Mount || r.aiMount || mount?.Name;
    if (mountName) fields.push(["骑乘中", mountName]);
    fields
      .forEach(([k,v]) => { const detail = node("span", k + " "); detail.append(node("b", v)); meta.append(detail); });
    const location = node("p", residentCardPosition(r) || "暂无位置", "actor-map");
    location.title = location.textContent;
    card.append(heading, location);
    if (r.Goal) card.append(node("p", "打算 · " + r.Goal, "actor-goal"));
    if (r.Decision) card.append(node("p", r.Decision, "actor-reason"));
    card.append(meta);
    return card;
  });
  el("actors").replaceChildren(...(cards.length ? cards : [empty("暂无角色记录")]));
  if (live) renderLiveActorDetail(selected);
  else renderActorDetail(selected);
}

el("actor-density").addEventListener("click", () => {
  if (!data) return;
  compactResidentCards = !compactResidentCards;
  if (compactResidentCards) {
    actorSelection = null;
    filter = "全部";
  }
  const button = el("actor-density");
  button.textContent = compactResidentCards ? "返回详细卡片" : "一屏总览";
  button.setAttribute("aria-pressed", compactResidentCards);
  el("streams").hidden = compactResidentCards && page === "simulation";
  renderActors();
  if (compactResidentCards) window.scrollTo({ top: 0 });
  else draw();
});

function listRow(title, detail, marker, tint, foot) {
  const row = node("article", null, "row");
  const head = node("div", null, "row-top");
  head.append(node("strong", title));
  if (marker) head.append(badge(marker, tint));
  row.append(head);
  if (detail) row.append(node("p", detail));
  if (foot) row.append(node("p", foot, "subtle"));
  return row;
}

function observedResidentInteractions(lane) {
  const rows = lane.interactions || [];
  const isOldProbe = (row) =>
    (row.Category === "聊天" && row.Text === "下回出村碰到了打声招呼。") ||
    (row.Category === "邮件" && row.Text === "名片收到了，下回见。");
  const probeRounds = new Set(rows.filter(isOldProbe).map((row) => row.Round));
  return rows.filter((row) => !isOldProbe(row) && !(row.Category === "名片" && probeRounds.has(row.Round)) &&
    (!["聊天", "私信", "公开喊话"].includes(row.Category) || row.Actor !== row.Peer));
}

function renderInteractions() {
  if (!data) return;
  const source = el("interaction-source").value;
  const category = el("interaction-kind").value;
  const query = el("interaction-query").value.trim().toLowerCase();
  const lanes = data.campaigns.filter((lane) => /^residents-(10000|lane-[b-d])$/.test(lane.id));
  const sources = {
    game: () => [
      ...(data.game?.residents || []).flatMap((actor) => (actor.History || [])
        .filter((event) => (event.kind === "互助" && event.points) || ["公开喊话", "私信", "练级分享", "练级复测"].includes(event.kind))
        .map((event) => ({ Actor: actor.Name, Peer: event.peer || "", Text: event.text, Category: event.kind, At: event.at }))),
      ...(data.game?.financial_interactions || []).map((row) => ({
        ...row,
        Text: row.Text + (row.Kind === "交易" && row.Points ? " · " + (row.Points > 0 ? "+" : "") + row.Points + " 分" : ""),
      })),
    ],
    residents: () => lanes.flatMap((lane) => observedResidentInteractions(lane).map((row) => ({ ...row, Lane: lane.id }))),
    tests: () => lanes.find((lane) => lane.protocol_interactions?.length)?.protocol_interactions || [],
  };
  const rows = sources[source]().filter((row) => (category === "全部" || row.Category === category) &&
    (!query || (row.Actor + " " + row.Peer).toLowerCase().includes(query)));
  if (source !== "tests") rows.sort((a, b) => (b.At || 0) - (a.At || 0) || (b.Round || 0) - (a.Round || 0));
  el("interaction-caption").textContent = {
    game: "来自 8801 的互动、居民成交和货运结算。买卖双方的记录可按参与者筛选。",
    residents: "来自先前独立训练存档里的居民互动。",
    tests: "来自测试用角色验证交易、对话等流程时产生的记录。",
  }[source];
  const channels = { near: "附近", world: "世界", party: "队伍", family: "家族" };
  el("interaction-list").replaceChildren(...(rows.length ? rows.slice(0, 60).map((row) =>
    listRow(row.Actor + (row.Peer ? " → " + row.Peer : channels[row.Channel] ? " · " + channels[row.Channel] : ""), row.Text, row.Kind || row.Category,
      ["交易", "经济"].includes(row.Category) ? "gold" : row.Category === "NPC" ? "mint" : "sky",
      source === "game" ? stamp(row.At) : row.Run || [row.Lane, number(row.Round) + " 轮"].join(" · "))) : [
    empty("暂无符合条件的互动记录")
  ]));
}

for (const id of ["interaction-source", "interaction-kind", "interaction-query"]) {
  el(id).addEventListener("input", renderInteractions);
}

function renderQueues() {
  el("streams").replaceChildren(...[
    ["开发", "提交记录"], ["测试", data.tasks?.tests ? (phases[data.tasks.tests.status] || "见报告") : "按次留档"],
    ["居民", data.game?.unified ? (data.game.live ? "同服运行" : "等待游戏服") :
      (phases[data.tasks?.simulation?.status] || "等待运行")],
    ["Codex", data.tasks?.review ? (phases[data.tasks.review.status] || "见报告") : "等待运行"],
  ].map(([label, state]) => {
    const item = node("span", null, "stream");
    item.append(node("b", label), document.createTextNode(state));
    return item;
  }));
  const testItems = data.tests.map((t) =>
    listRow(t.id, [t.passed + " 通过", t.failed + " 失败", t.skipped + " 跳过", ...t.gaps].join(" · "),
            t.failed ? "有失败" : "已记录", t.failed ? "red" : "mint", stamp(t.updated)));
  el("test-runs").replaceChildren(...(testItems.length ? testItems : [empty("暂无测试结果")]));
  el("decisions").replaceChildren(...data.decisions.map((d) => listRow(d.title, d.detail, d.kind, "gold")));
  const review = data.tasks?.review;
  el("codex-report").replaceChildren(listRow(
    review?.detail || "等待首次分析", data.review || "", phases[review?.status] || "待命",
    review?.status === "failed" ? "red" : "sky", stamp(review?.updated)
  ));
  el("commits").replaceChildren(...data.development.map((d) => listRow(d.summary, "", d.commit, "sky", stamp(d.time))));
  const actualChoices = data.tests.flatMap((t) => t.decisions.map((d) => listRow(d.checkpoint, d.observation,
    ({ model: "模型", model_error: d.action ? "脚本接管" : "模型失败", script: "脚本" })[d.controller] || d.controller,
    ({ model: "gold", model_error: "red", script: "mint" })[d.controller] || "",
    (d.action ? "已选 " + d.action : "无有效选择") + " · " + (d.scenario_outcome === "pass" ? "通过" : d.scenario_outcome))));
  el("agent-decisions").replaceChildren(...(actualChoices.length ? actualChoices : [empty("暂无代理决策记录")]));
}

function draw() {
  const canvas = el("trend");
  const rect = canvas.getBoundingClientRect();
  if (!data || !rect.width || !rect.height) return;
  const ratio = Math.min(window.devicePixelRatio || 1, 2);
  canvas.width = Math.round(rect.width * ratio);
  canvas.height = Math.round(rect.height * ratio);
  const ctx = canvas.getContext("2d");
  ctx.scale(ratio, ratio);
  ctx.font = "11px system-ui";
  ctx.fillStyle = "#a0afb1";
  const live = el("campaign").value === liveArchiveSource;
  const points = live ? liveSamples : data.series || [];
  const keys = metric === "combat"
    ? [["battles", live ? "战斗中" : "战斗", "#82dabe"], ["pet_battles", live ? "战斗中有战宠" : "战宠入场", "#86b7e7"],
      ["mounted_battles", live ? "战斗中骑乘" : "骑乘入场", "#e5b26d"]]
    : [["max_level", "角色最高等级", "#82dabe"], live ? ["average_level", "角色平均等级", "#e5b26d"] :
      ["max_pet_level", "战宠最高等级", "#e5b26d"]];
  const xLabel = live ? (value) => new Date(value * 1000).toLocaleTimeString("zh-CN", { hour12: false }) : (value) => number(value) + " 轮";
  el("chart-title").textContent = live ? "8801 居民趋势" : "所选训练线趋势";
  el("chart-caption").textContent = live ? (metric === "combat" ? "最近 4 分钟战斗中的居民人数 · 页面采样" : "最近 4 分钟居民等级 · 页面采样")
    : (metric === "combat" ? "每批战斗与宠物入场次数" : "每个检查点的最高等级");
  el("legend").replaceChildren(...keys.map(([, label, color]) => {
    const item = node("span");
    const tick = node("i");
    tick.style.setProperty("--swatch", color);
    item.append(tick, document.createTextNode(label));
    return item;
  }));
  chartPoints = null;
  if (!points.length) { ctx.fillText(live ? "等待实时采样" : "暂无检查点数据", 10, 27); return; }
  const left = 38, top = 10, width = Math.max(10, rect.width - left - 10), height = rect.height - 37;
  const peak = Math.max(1, ...points.flatMap((p) => keys.map(([k]) => p[k])));
  const unit = Math.max(1, Math.pow(10, Math.floor(Math.log10(peak / 4))));
  const step = Math.ceil(peak / (4 * unit)) * unit;
  const max = step * 4;
  const start = points[0].round, end = points.at(-1).round;
  const xAt = (val) => left + (val - start) * width / Math.max(1, end - start);
  const yAt = (val) => top + height - val * height / max;
  ctx.strokeStyle = "#303c42";
  for (let i = 0; i <= 4; i++) {
    const y = yAt(i * step);
    ctx.beginPath(); ctx.moveTo(left, y); ctx.lineTo(left + width, y); ctx.stroke();
    ctx.textAlign = "right"; ctx.fillText(number(i * step), left - 7, y + 3);
  }
  const labels = [...new Set([0, Math.floor((points.length - 1) / 2), points.length - 1])];
  labels.forEach((index) => {
    ctx.textAlign = index === 0 ? "left" : index === points.length - 1 ? "right" : "center";
    ctx.fillText(xLabel(points[index].round), xAt(points[index].round), top + height + 18);
  });
  keys.forEach(([key, , color], i) => {
    ctx.beginPath(); ctx.lineWidth = 2; ctx.strokeStyle = color;
    ctx.setLineDash(metric === "combat" && i === 1 ? [5, 4] : []);
    points.forEach((p, k) => (k ? ctx.lineTo(xAt(p.round), yAt(p[key])) : ctx.moveTo(xAt(p.round), yAt(p[key]))));
    ctx.stroke(); ctx.setLineDash([]);
    const last = points.at(-1);
    ctx.fillStyle = color; ctx.beginPath(); ctx.arc(xAt(last.round), yAt(last[key]), 3, 0, Math.PI * 2); ctx.fill();
  });
  chartPoints = { points, keys, xAt, xLabel };
}
el("trend").addEventListener("pointermove", (event) => {
  if (!chartPoints) return;
  const current = event.clientX - event.target.getBoundingClientRect().left;
  const { points, keys, xAt, xLabel } = chartPoints;
  const point = points.reduce((best, p) => Math.abs(current - xAt(p.round)) < Math.abs(current - xAt(best.round)) ? p : best);
  const tip = el("tooltip");
  tip.textContent = xLabel(point.round) + " · " + keys.map(([key, label]) => label + " " + number(point[key])).join(" · ");
  tip.hidden = false;
  tip.style.left = Math.max(0, Math.min(current + 8, event.target.clientWidth - tip.offsetWidth)) + "px";
  tip.style.top = "4px";
});
el("trend").addEventListener("pointerleave", () => { el("tooltip").hidden = true; });
window.addEventListener("resize", draw);

document.querySelectorAll("[data-page]").forEach((button) => {
  button.addEventListener("click", () => {
    page = button.dataset.page;
    Object.keys(pages).forEach((id) => { el(id).hidden = id !== page; });
    document.querySelectorAll("nav [data-page]").forEach((b) => {
      if (b.dataset.page === page) b.setAttribute("aria-current", "page");
      else b.removeAttribute("aria-current");
    });
    [el("title").textContent, el("subtitle").textContent] = pages[page];
    el("campaign-picker").hidden = page !== "simulation";
    el("streams").hidden = compactResidentCards && page === "simulation";
    draw();
    renderWork();
    renderForum();
  });
});
document.querySelectorAll("[data-metric]").forEach((button) => {
  button.addEventListener("click", () => {
    metric = button.dataset.metric;
    document.querySelectorAll("[data-metric]").forEach((b) => b.setAttribute("aria-pressed", b === button));
    draw();
  });
});

// A slow connection (phone via the public proxy) can take longer than the
// refresh interval to load a snapshot. Skip ticks while a request is still in
// flight instead of starting a new one that discards it, and only show the
// stale banner after repeated failures.
let refreshInFlight = false;
let refreshFailures = 0;
async function refresh(force = false) {
  if (refreshInFlight && !force) return;
  refreshInFlight = true;
  const request = ++lastRequest;
  try {
    const selected = el("campaign").value || liveArchiveSource;
    const endpoint = selected === liveArchiveSource ? "api/snapshot" : "api/snapshot?campaign=" + encodeURIComponent(selected);
    const response = await fetch(endpoint, { signal: AbortSignal.timeout(20000) });
    if (!response.ok) throw new Error("snapshot failed");
    const result = await response.json();
    if (request !== lastRequest) return;
    data = result;
    recordLiveSample(data.game);
    const options = el("campaign");
    const ordered = [...data.campaigns.filter((s) => archivedGroups[s.id]),
      ...data.campaigns.filter((s) => !archivedGroups[s.id])];
    if (options.options.length !== ordered.length + 1 || options.options[0]?.value !== liveArchiveSource ||
        ordered.some((s, i) => options.options[i + 1]?.value !== s.id || options.options[i + 1]?.text !== runLabel(s))) {
      const groups = node("optgroup");
      groups.label = "迁入前的居民组";
      const trials = node("optgroup");
      trials.label = "其他离线试跑";
      for (const campaign of ordered) {
        const group = archivedGroups[campaign.id] ? groups : trials;
        group.append(new Option(runLabel(campaign), campaign.id));
      }
      options.replaceChildren(new Option("8801 真服", liveArchiveSource), ...[groups, trials].filter((group) => group.children.length));
    }
    options.value = selected === liveArchiveSource ? liveArchiveSource : data.selected?.id || liveArchiveSource;
    renderLiveMetrics(); renderTrainingMetrics(); renderGameSaves(); renderRules(); renderActors(); renderInteractions(); renderQueues(); draw();
    refreshFailures = 0;
    el("connection").textContent = "自动刷新";
    el("connection").className = "connection";
    el("updated").textContent = "最后刷新 " + stamp(data.updated);
  } catch {
    if (request !== lastRequest) return;
    renderTrainingProgress(null);
    refreshFailures++;
    if (refreshFailures >= 3) {
      el("connection").textContent = "暂时连不上看板";
      el("connection").className = "connection is-stale";
    }
  } finally {
    if (request === lastRequest) refreshInFlight = false;
  }
}
el("campaign").addEventListener("change", () => {
  filter = "全部";
  actorSelection = null;
  refresh(true);
});
el("game-profile").addEventListener("change", renderGameHistory);
el("refresh").addEventListener("click", () => refresh(true));
refresh();
setInterval(() => refresh(), 4000);
