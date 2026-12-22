// #2540. Both display modes use the same BattleEnd. Keep totals independent
// of the 20-row quick log and never infer rewards from the current roster.
export function clearStwStats(assist) {
  assist.stwStats = { key: assist.key, seq: 0, pending: null, current: null, previous: null, dirty: true };
  syncStwStats(assist);
}

export function startStwStats(assist, message, quick, now = performance.now()) {
  if (!assist.stwStats || assist.stwStats.key !== assist.key) clearStwStats(assist);
  assist.stwStats.pending = assist.key && !message.watch && !message.pvp ? { now, quick: !!quick } : null;
  const f = assist.stwStats.pending;
  if (f) {
    const items = assist.host?.details?.()?.inventory;
    f.balance = stwBalance(items);
    f.mp = message.fighters?.find(x => (x.slot ?? 0) === (message.mySlot ?? 0))?.mp;
  }
  if (typeof startStwAdvice === "function") startStwAdvice(assist);
}

// Use snapshots that precede the turn receipt. An action proposal is
// never proof of an expenditure. Aggregate by item ID to ignore bag moves.
function stwBalance(inv) {
  if (!Array.isArray(inv?.items)) return null;
  const meds = new Map();
  for (const it of inv.items) {
    if (it.slot < 9 || !it.id || !(it.battleRecovery || it.fieldHPKey || it.fieldMPKey)) continue;
    meds.set(it.id, (meds.get(it.id) || 0) + (it.pile || 1));
  }
  return { meds, gold: inv.gold };
}

export function stwStatsTurn(a, events, slot, self) {
  const f = a.stwStats?.pending;
  if (!f) return;
  const count = f.count ??= { meds: 0, spent: 0, gold: 0, attempts: 0, captures: 0 };
  for (const e of events) {
    if ((e.actor ?? 0) !== slot || e.kind !== "capture") continue;
    count.attempts++;
    if (e.ok) count.captures++;
  }
  if (self && Number.isFinite(f.mp)) {
    count.spent += Math.max(0, f.mp - (self.mp ?? 0));
  }
  f.mp = self ? self.mp ?? 0 : null;
  const next = stwBalance(a.host?.details?.()?.inventory);
  if (f.balance && next) {
    for (const [id, qty] of f.balance.meds) count.meds += Math.max(0, qty - (next.meds.get(id) || 0));
  }
  if (!f.turns) f.gold = f.balance?.gold;
  f.turns = true;
  f.balance = next;
}

export function settleStwStats(assist, end, now = performance.now()) {
  const s = assist.stwStats;
  if (!s || s.key !== assist.key || !s.pending) return;
  // holdBattleScreen increments BattleEnd.seq for every human settlement.
  // A delayed duplicate must not consume the next fight's start.
  if (end && (!Number.isSafeInteger(end.seq) || end.seq <= s.seq)) return;
  const fight = s.pending;
  s.pending = null;
  if (!end || !["win", "lose", "escape"].includes(end.result)) return;
  s.seq = end.seq;
  const row = s.current ??= {
    start: fight.now, elapsed: 0, win: 0, lose: 0, escape: 0, quick: 0, exp: 0, petExp: 0,
  };
  if (fight.count) {
    const after = assist.host?.details?.()?.inventory?.gold;
    if (Number.isFinite(after) && Number.isFinite(fight.gold)) fight.count.gold = after - fight.gold;
    for (const [key, n] of Object.entries(fight.count)) row[key] = (row[key] ?? 0) + n;
  }
  row.elapsed = Math.max(row.elapsed, now - row.start);
  row[end.result]++;
  if (fight.quick) row.quick++;
  const xp = value => Number.isSafeInteger(value) && value > 0 ? value : 0;
  row.exp += xp(end.exp);
  // battlePetResults can include recalled pets, or one combined rider/fighter.
  if (Array.isArray(end.pets)) for (const pet of end.pets) row.petExp += xp(pet?.exp);
  s.dirty = true;
  if (typeof settleStwAdvice === "function") settleStwAdvice(assist, end);
}

export function resetStwStats(assist, compare = false) {
  const s = assist.stwStats;
  if (!s || s.key !== assist.key || compare && !s.current) return;
  // Keep the receipt watermark. The next sample starts on a new BattleStart.
  s.previous = compare ? s.current : null;
  s.current = s.pending = null;
  s.dirty = true;
  syncStwStats(assist);
}

export function formatStwStats(row) {
  if (!row) return "等待下一场战斗结算";
  const count = row.win + row.lose + row.escape;
  const sec = Math.floor(row.elapsed / 1000);
  const duration = sec ? [Math.floor(sec / 3600), Math.floor(sec / 60) % 60, sec % 60]
    .map(n => String(n).padStart(2, "0")).join(":") : "不足 1 秒";
  const rate = n => Math.round(n * 3600000 / row.elapsed);
  return [
    duration + " · " + count + " 场（快速 " + row.quick + "）",
    "胜 " + row.win + " · 败 " + row.lose + " · 逃跑 " + row.escape,
    "经验　人物 " + row.exp + " · 宠物 " + row.petExp,
    ...(row.attempts === undefined ? [] : [
      "回合净减少　药品 " + row.meds + " · 气力 " + row.spent,
      "战斗石币净变动 " + (row.gold > 0 ? "+" : "") + row.gold + " · 抓宠 " + row.captures + " / " + row.attempts + " 次",
      ...(sec < 60 ? [] : ["每小时　用药 " + rate(row.meds) + " · 石币净变动 " + rate(row.gold)]),
    ]),
    sec < 60 ? "满 1 分钟后估算每小时经验" :
      "每小时　人物 " + rate(row.exp) + " · 宠物 " + rate(row.petExp),
  ].join("\n");
}

export function syncStwStats(assist) {
  const s = assist.stwStats, view = assist.stwStatsView;
  if (!s?.dirty || !view) return;
  view.current.textContent = "本段　" + formatStwStats(s.current);
  view.previous.hidden = !s.previous;
  view.previous.textContent = s.previous ? "对照　" + formatStwStats(s.previous) : "";
  view.compare.disabled = !s.current;
  view.reset.disabled = !s.current && !s.previous;
  s.dirty = false;
}

export function renderStwStats(parent, assist) {
  const box = element("fieldset", "", parent);
  element("legend", "本次登录 · 战斗统计", box);
  const current = element("output", "", box, { class: "sa-stw-location" });
  const previous = element("output", "", box, { class: "sa-stw-location" });
  const buttons = element("div", "", box, { class: "sa-assist-checks" });
  const compare = element("button", "留作对照并重计", buttons, { type: "button" });
  const reset = element("button", "清空统计", buttons, { type: "button" });
  compare.onclick = () => resetStwStats(assist, true);
  reset.onclick = () => resetStwStats(assist);
  element("small", "普通与快速合计，不含观战、对战。首场开始至最近结算，含场间等待。宠物经验为所有宠物合计。药量按回合背包内回复品净减少，气力只计有本人回执的相邻数据，缺报不推算。换设置前可留作对照，从下一场重计。", box);
  assist.stwStatsView = { current, previous, compare, reset };
  if (!assist.stwStats) clearStwStats(assist);
  else {
    assist.stwStats.dirty = true;
    syncStwStats(assist);
  }
}
