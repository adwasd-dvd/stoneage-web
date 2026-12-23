import { stwBattleMedicine, stwBagSize, stwBagSlot } from "./battle_recovery.js";

// STW #135. Observe the client's existing snapshots. A local pause belongs to
// one particular run. A server pause always goes through the original controls.
const stwWatchGear = ["头部","身体","武器","饰品一","饰品二","腰带","盾","鞋","手套"];
const stwWatchGroups = [
  ["库存关键词 · 全部 45 格", [
    ["stockMP", "无气瓶"], ["stockBelow", "无气瓶且气力低于", 99999],
    ["stockHP", "无补血用品"], ["stockRevive", "无复活用品"], ["stockFruit", "定时用果时无智慧果或豆子"],
    ["keyword", "指定道具关键词", "text"], ["matches", "匹配格数达到", stwBagSize],
  ], "无气瓶可附加气力条件，填 0 时只看库存。指定道具按名称或说明包含关键词计格，同一格只计一次。"],
  ["装备耐久 · 只提醒或暂停", [
    ["wearFull", "自动卸装时背包 45 格已满"],
    ["durability", "选中部位耐久低于（%）", 100],
    ...stwWatchGear.map((name, i) => ["gear" + i, name]),
  ], "卸装无空位按副控卸装设置检查。耐久预警可独立选部位，不计不会损坏的装备。"],
  ["补给与空位 · 全部 45 格", [
    ["mp", "没有回气药"], ["hp", "没有补血药"], ["revive", "没有复活药"],
    ["fruit", "没有智慧果或豆子"], ["full", "宠物栏已满"], ["broken", "装备耐久为零且无空位"],
    ["free", "背包空位少于", 45], ["need", "缺少指定道具", "text"], ["until", "取得指定道具", "text"],
    ["lowMP", "气力低于", 99999],
  ]],
  ["战内可用药品 · 全部 45 格", [
    ["battleMP", "战内缺低气补药"], ["battleCostMP", "战内缺耗气补药"],
    ["battleHP", "战内缺补血药"], ["battleRevive", "战内缺复活药"],
  ], "低气补药要求说明含「气力」和「回复」，或名称含「阿布的水」。按耗气补药只认全名「气力回复药」和「阿布的水」。这里只检查库存，不判断本回合目标。"],
  ["队伍与时间", [
    ["left", "未组队或已离队"], ["members", "在队人数不足（含自己）", 5],
    ["field", "连续未战斗满（分钟）", 1440],
    ["battle", "单场战斗满（分钟）", 1440], ["runtime", "连续运行满（分钟）", 1440],
    ["at", "到本地时间停止", "time"],
  ]],
  ["角色与宠物", [
    ["gold", "石币达到", 99999999], ["poor", "石币少于", 99999999],
    ["level", "人物等级达到", 200], ["charm", "人物魅力低于", 101],
    ["petLevel", "战宠等级达到", 200], ["petLoyalty", "战宠忠诚低于", 101],
    ["rideLevel", "骑宠等级达到", 200], ["rideLoyalty", "骑宠忠诚低于", 101],
    ["noPet", "没有战宠"], ["noRide", "没有骑宠"],
  ]],
];
const stwWatchName = new Map(stwWatchGroups.flatMap(([, rows]) => rows.map(([k, name]) => [k, name])));

export function stwWatchReasons(cfg, state, time) {
  const { inventory, pets, status, party } = state;
  const found = [];
  const battle = !!(time.inBattle || state.battle);
  const waiting = id => time.waiting?.has(id);
  const check = (id, value) => { if (cfg[id] === true && value) found.push(id); };
  const limit = (id, value, low = false) => {
    if (Number.isFinite(value) && Number.isInteger(cfg[id]) && cfg[id] > 0 &&
        (low ? value < cfg[id] : value >= cfg[id])) found.push(id);
  };
  if (Array.isArray(inventory?.items)) {
    // #135 checks labels across the same bag as #130. Usability is
    // checked separately below; a field-only item still counts as stock.
    const bag = inventory.items.filter(i => stwBagSlot(i.slot));
    const stock = bag.filter(i => i.pile == null || i.pile > 0);
    const free = stwBagSize - bag.length;
    const water = i => i.name?.includes("阿布的水");
    const missingMP = !stock.some(i => water(i) || i.memo?.includes("气力") && i.memo.includes("回复"));
    // #1517 gates the initial warning only. 411C2F rechecks the bottle,
    // so restoring MP alone must not release a pause that we own.
    check("stockMP", missingMP && (waiting("stockMP") || !cfg.stockBelow ||
      Number.isFinite(status?.mp) && status.mp < cfg.stockBelow));
    check("stockHP", !stock.some(i => !water(i) && i.memo?.includes("耐久力")));
    check("stockRevive", !stock.some(i => i.name?.includes("复活药")));
    check("stockFruit", (time.useFruit || waiting("stockFruit")) &&
      !stock.some(i => /^(智慧之果|聪明的豆子)/.test(i.name)));
    const keyword = typeof cfg.keyword === "string" && cfg.keyword.trim();
    if (keyword) limit("matches", stock.filter(i =>
      i.name?.includes(keyword) || i.memo?.includes(keyword)).length);
    // 413ABC..413B07: no destination for #131. Match the web unequip bag (45 slots).
    check("wearFull", time.wear && !free && inventory.items.some(i => stwWorn(i, time.wear)));
    // #1454 413B22: independent equipment mask and strict comparison.
    if (cfg.durability > 0 && inventory.items.some(i => i.slot >= 0 && i.slot < stwWatchGear.length &&
        cfg["gear" + i.slot] === true && /^\d+%$/.test(i.damage) && parseInt(i.damage, 10) < cfg.durability)) {
      found.push("durability");
    }
    for (const key of ["mp", "hp", "revive"]) {
      check(key, !bag.some(it => it.battleRecovery === key || key === "mp" && it.fieldMPKey || key === "hp" && it.fieldHPKey));
    }
    for (const [id, kind] of [["battleMP", "mp"], ["battleCostMP", "costMP"], ["battleHP", "hp"], ["battleRevive", "revive"]]) {
      if (cfg[id] === true && !bag.some(it => stwBattleMedicine(it, kind))) found.push(id);
    }
    check("fruit", !bag.some(it => /智慧之果|聪明的豆子/.test(it.name)));
    check("broken", !free && inventory.items.some(it => it.slot < 9 && it.damage === "0%"));
    limit("free", free, true);
    if (cfg.need && !bag.some(it => it.name === cfg.need)) found.push("need");
    if (cfg.until && bag.some(it => it.name === cfg.until)) found.push("until");
    limit("gold", inventory.gold);
    limit("poor", inventory.gold, true);
  }
  if (status) {
    limit("level", status.level);
    limit("lowMP", status.mp, true);
    limit("charm", status.charm, true);
  }
  if (Array.isArray(pets?.pets)) {
    check("full", !battle && pets.pets.length >= 5);
    for (const [kind, slot] of [["pet", pets.battle], ["ride", pets.ride]]) {
      const p = pets.pets.find(x => (x.slot ?? 0) === (slot ?? 0));
      check(kind === "pet" ? "noPet" : "noRide", !p);
      // #1567: an empty role is not evidence of restored loyalty or level.
      for (const [suffix, value, low] of [["Level", p?.level, false], ["Loyalty", p?.loyalty, true]]) {
        const id = kind + suffix;
        if (waiting(id) && !Number.isFinite(value)) found.push(id);
        else limit(id, value, low);
      }
    }
  }
  // 413F23..413FC6: check roster and pet capacity outside battle.
  // 411AE0: leaving a short party cannot satisfy its resume condition.
  if (!battle && Array.isArray(party)) {
    const count = party.filter(Boolean).length;
    check("left", count === 0);
    if (count || waiting("members")) limit("members", count, true);
  }
  limit("field", time.fieldMinutes);
  limit("runtime", time.minutes);
  limit("battle", time.battleMinutes);
  if (cfg.at && time.due) found.push("at");
  return found;
}

function stwWatchReset(a) {
  a.stwWatch = a.stwWatchView = a.stwBattleAt = null;
  a.stwWatchText = "";
}

function stwWatchDisplay(a, text) {
  if (a.stwWatchText !== text) {
    a.stwWatchText = text;
    a.render?.();
  }
  const view = a.stwWatchView;
  const content = text || (a.policy.watch?.enabled ? "监测中 · 暂无异常" : "监测已关闭");
  if (view && view.textContent !== content) view.textContent = content;
}

// All clock values except the selected wall time are monotonic milliseconds.
export function stwWatchTick(a, now, immediate = false, wall = new Date()) {
  const cfg = a.policy?.watch;
  if (!cfg?.enabled || !a.key) {
    if (a.stwWatch || a.stwWatchText) {
      a.stwWatch = null;
      stwWatchDisplay(a, "");
    }
    return false;
  }
  const run = a.run, task = a.serverTask;
  const owner = run || task?.id || "";
  let s = a.stwWatch;
  if (!s || s.owner !== owner || s.key !== a.key) {
    s = a.stwWatch = { owner, key: a.key, started: now, next: 0 };
  }
  if (!immediate && s.next > now) return s.blocked;
  s.next = now + 250;
  const snap = a.host.details?.() ?? {};
  const state = a.host.state?.() ?? {};
  // #1054 41397B measures a continuous field interval. A complete quick
  // fight may fit between two 250 ms polls, so track its start marker too.
  if (state.battle || !state.field?.self) s.fieldSince = null;
  else if (s.fieldSince == null || s.battleAt !== a.stwBattleAt) s.fieldSince = now;
  s.battleAt = a.stwBattleAt;
  if (cfg.at !== s.clock) {
    s.clock = cfg.at;
    const date = new Date(wall);
    const [h, m] = String(cfg.at).split(":").map(Number);
    date.setHours(h, m, 0, 0);
    if (date.getTime() + 60000 <= +wall) date.setDate(date.getDate() + 1);
    s.alarm = +date;
  }
  const hits = stwWatchReasons(cfg, snap, {
    inBattle: !!state.battle, useFruit: !!a.timedItems?.exp?.enabled,
    wear: a.careSession?.enabled?.wear && a.policy.care,
    waiting: s.paused && run?.paused ? s.waiting : null,
    fieldMinutes: s.fieldSince == null ? 0 : (now - s.fieldSince) / 60000,
    minutes: owner ? (now - s.started) / 60000 : 0,
    battleMinutes: state.battle && a.stwBattleAt != null ? (now - a.stwBattleAt) / 60000 : 0,
    due: +wall >= s.alarm,
  });
  // #1567 has no automatic recovery for the two timeout reasons.
  for (const id of ["field","battle"]) {
    if (s.timeout?.has(id) && cfg[id] && !hits.includes(id)) hits.push(id);
  }
  if (s.paused && run?.paused && (!Array.isArray(snap.inventory?.items) || !Array.isArray(snap.pets?.pets) ||
      !Array.isArray(snap.party) || !snap.status)) {
    stwWatchDisplay(a, "暂停保护 · 等待资料更新");
    s.blocked = true;
    return true;
  }
  const id = hits.join(",");
  if (!hits.length) {
    s.last = "";
    s.blocked = false;
    s.requested = false;
    stwWatchDisplay(a, "");
    if (s.paused && !immediate && cfg.resume && run?.mode === "train" && run.paused &&
        !state.manual && !state.battle && !snap.battle && !state.blocked && !state.field?.locked && !state.field?.follower &&
        state.field?.self && state.field.floor === run.floor && run.mapSequence === a.mapSequence &&
        !state.field.target && !a.settings?.open && !a.encounterRecovery && !a.selectingPoint &&
        state.status?.hp > 0 && state.status.hp * 100 >= run.hp * state.status.maxHp) {
      s.paused = false;
      a.resume(now);
    }
    return false;
  }
  if (!s.last) {
    s.since = now;
    if (cfg.sound) a.host.alertSound?.();
  }
  s.last = id;
  const remaining = Math.max(0, Math.ceil((s.since + (cfg.wait || 0) * 1000 - now) / 1000));
  s.blocked = cfg.action === "pause" && remaining === 0;
  if (s.blocked && owner) {
    for (const hit of hits) {
      if (hit === "field" || hit === "battle") (s.timeout ??= new Set()).add(hit);
    }
  }
  if (s.blocked && run && !run.paused && !run.caught) {
    a.pause();
    s.paused = !!cfg.resume && run.mode === "train";
    s.waiting = s.paused ? new Set(hits) : null;
  }
  if (s.blocked && task?.state === "running" && !task.requested && !s.requested && !a.guard) {
    s.requested = true;
    a.host.controlTask?.({ action: "pause" });
  }
  if (!s.blocked) s.paused = false;
  if (task?.state === "paused") s.requested = false;
  const prefix = cfg.action !== "pause" ? "提醒" : remaining ? remaining + " 秒后暂停" :
    s.requested ? "请求暂停" : "暂停保护";
  const text = hits.map(k => {
    if (k === "matches") return "「" + cfg.keyword + "」匹配格数达到 " + cfg.matches;
    if (k === "stockMP" && cfg.stockBelow && s.paused) return "无气瓶，等待补货";
    return stwWatchName.get(k) + (cfg[k] === true ? "" : " " + cfg[k]);
  }).join("、");
  stwWatchDisplay(a, prefix + " · " + text);
  return s.blocked;
}

function renderStwWatch(page, a) {
  page.replaceChildren();
  const cfg = a.policy.watch ??= {};
  const key = a.key;
  const change = (id, v) => {
    if (a.key !== key || a.policy.watch !== cfg || page.hidden || !a.settings.open) return;
    cfg[id] = v;
    if (a.stwWatch) {
      a.stwWatch.paused = false;
      a.stwWatch.timeout = null;
    }
    a.savePolicy();
    stwWatchTick(a, performance.now(), true);
    if (!cfg.enabled) stwWatchDisplay(a, "");
  };
  const conditions = element("div", "", page, {class:"stw-conditions"});
  const box = stwGroup(page, "条件满足时处理");
  const toggle = (parent, id, title) => {
    const el = stwBox(parent, title, cfg[id], "watch-" + id);
    el.onchange = () => change(id, el.checked);
  };
  const number = (parent, id, label, max) => {
    const el = stwNumber(parent, label, cfg[id] || 0, max);
    el.onchange = () => {
      if (el.value && el.checkValidity()) change(id, Number(el.value));
      el.value = String(cfg[id] || 0);
    };
  };
  toggle(box, "enabled", "开启监测");
  const action = stwSelect(box, "触发时", cfg.action ?? "notice", [["notice", "仅提醒"], ["pause", "暂停遇敌与任务"]], "watch-action");
  action.onchange = () => change("action", action.value);
  number(box, "wait", "持续多少秒后暂停", 300);
  toggle(box, "sound", "首次命中播放提示音");
  toggle(box, "resume", "恢复后继续本次辅助练级");
  a.stwWatchView = element("output", "", box, { role: "status", class: "sa-stw-location" });
  element("small", "数值 0 或空白表示关闭。只检查现有资料，战斗照常结算。仅恢复由这里暂停的练级。脚本、抓宠和原生遇敌需手动继续。超时后请先取消对应条件。", box);
  const panels = [];
  for (const [title, rows, note] of stwWatchGroups) {
    const section = stwGroup(conditions, title);
    section.classList.add("sa-stw-watch");
    panels.push(section);
    if (note) {
      const help = element("details", "", section);
      element("summary", "条件说明", help);
      element("small", note, help);
    }
    for (const [id, label, type] of rows) {
      if (typeof type === "number") number(section, id, label, type);
      else if (!type) toggle(section, id, label);
      else {
        const el = element("input", "", element("label", label, section), {
          type, maxlength: "40", placeholder: id === "keyword" ? "名称或说明" : "完整名称", "aria-label": label,
        });
        el.value = cfg[id] ?? "";
        el.onchange = () => change(id, el.value.trim());
      }
    }
  }
  stwWatchDisplay(a, a.stwWatchText || "");
  return {conditions,box,panels};
}
