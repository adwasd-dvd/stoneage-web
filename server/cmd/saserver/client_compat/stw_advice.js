// #2540. Rule-based, local to one FieldAssist. The saved mode is a display
// preference. Permission, samples and undo never travel with a saved policy.
function adviceMode(policy) {
  const mode = policy?.stwAdviceMode;
  return mode === "B" || mode === "C" ? mode : "A";
}

function adviceEligible(assist) {
  const rules = assist.policy?.stw, t = rules?.targets?.hpItem;
  // A shared or fixed-slot threshold could cause spending on other actors.
  return !!assist.key && !assist.stwTemporary && rules?.enabled === true && rules.hpItem === true &&
    t?.self === true && !t.any && !t.enemy && !t.team?.length && !t.slots?.length &&
    Number.isInteger(t.hp) && t.hp > 0 && t.hp <= 75;
}

export function clearStwAdvice(assist) {
  assist.stwAdvice = null;
  assist.stwAdviceView = null;
}

function adviceReset(s) {
  s.armed = false;
  s.loss = s.pending = s.offer = null;
  s.dirty = true;
}

function adviceSession(assist) {
  const policy = assist.policy, rules = policy?.stw, target = rules?.targets?.hpItem;
  const signature = JSON.stringify(rules), mode = adviceMode(policy);
  let s = assist.stwAdvice;
  if (!s || s.key !== assist.key || s.policy !== policy) {
    s = assist.stwAdvice = { key: assist.key, policy, log: [], dirty: true };
  }
  if (rules !== s.rules || target !== s.target || signature !== s.signature || assist.stwTemporary) {
    adviceReset(s);
    s.undo = null;
    s.notice = "";
    Object.assign(s, { rules, target, signature });
  }
  if (s.mode !== mode) {
    adviceReset(s);
    s.mode = mode;
    s.notice = "";
  }
  return s;
}

// Called by savePolicy too, so changing a number and then changing it back
// does not revive an old authorisation or allow undo over a manual edit.
export function invalidateStwAdvice(assist) {
  try {
    if (assist.stwAdvice) adviceSession(assist);
  } catch { clearStwAdvice(assist); }
}

// Capture eligibility before the fight. A grant made during the fight or
// replay cannot be spent on a receipt that was already on its way.
export function startStwAdvice(assist) {
  try {
    if (!assist.key || !assist.policy) return;
    const s = adviceSession(assist), stats = assist.stwStats;
    s.offer = null;
    s.dirty = true;
    if (s.pending || !stats?.pending || s.loss?.row !== stats.current) s.loss = null;
    s.pending = stats?.pending && adviceEligible(assist) ? { stats, seq: stats.seq } : null;
  } catch { clearStwAdvice(assist); }
}

function adviceCommit(assist, s, change, undo = false) {
  if (assist.stwAdvice !== s || adviceSession(assist) !== s || assist.stwTemporary ||
      !assist.key || assist.host?.state?.()?.battle || assist.stwStats?.pending) return;
  const { from, to, seq, mode } = change;
  if (undo) {
    if (s.undo !== change || s.target.hp !== to) return;
  } else if (s.offer !== change || mode !== s.mode || !adviceEligible(assist) ||
    s.target.hp !== from || to !== from + 5 || assist.stwStats.seq !== seq ||
    assist.stwStats.current !== change.row || !(mode === "B" || mode === "C" && s.armed)) return;
  const before = s.target.hp, after = undo ? from : to;
  adviceReset(s);
  s.target.hp = after;
  s.signature = JSON.stringify(s.rules);
  try {
    assist.savePolicy();
  } catch {
    if (s.target.hp === after) s.target.hp = before;
    s.signature = JSON.stringify(s.rules);
    s.notice = "保存失败，已停止调整。";
    return;
  }
  s.undo = undo ? null : change;
  s.notice = undo ? "已撤回上次调整。" : "人物补血线已调整，下次判断时生效。";
  s.log.unshift("结算 #" + seq + " · " + (undo ? "撤回" : mode + " 连败") + "　" + before + "% → " + after + "%");
  s.log.length = Math.min(s.log.length, 8);
  s.dirty = true;
}

// settleStwStats has already excluded watchers, PvP, duplicates and aborted
// fights. Don't touch storage or render inside BattleScreen.finish.
export function settleStwAdvice(assist, end) {
  try {
    const s = assist.stwAdvice, stats = assist.stwStats;
    if (!s?.pending || s.pending.stats !== stats || stats.key !== assist.key || !end ||
        end.seq !== stats.seq || end.seq <= s.pending.seq || stats.pending || !stats.current) return;
    if (adviceSession(assist) !== s || !s.pending) return;
    s.pending = null;
    s.dirty = true;
    s.notice = "";
    if (end.result !== "lose" || !adviceEligible(assist)) {
      s.loss = null;
      return;
    }
    const prior = s.loss;
    s.loss = { seq: end.seq, row: stats.current };
    if (!prior || prior.row !== stats.current || prior.seq + 1 !== end.seq) return;
    const from = s.target.hp;
    const offer = s.offer = { mode: s.mode, seq: end.seq, row: stats.current, from, to: from + 5 };
    if (s.mode === "C" && s.armed) queueMicrotask(() => {
      try {
        // Never write behind an open target editor.
        if (assist.settings?.open && !adviceVisible(assist, s)) return;
        adviceCommit(assist, s, offer);
      } catch { clearStwAdvice(assist); }
    });
  } catch { clearStwAdvice(assist); }
}

function adviceVisible(assist, s) {
  const view = assist.stwAdviceView;
  return view?.session === s && !view.page.hidden && view.page.contains(view.box);
}

export function syncStwAdvice(assist) {
  const s = assist.stwAdvice, v = assist.stwAdviceView;
  if (!s || v?.session !== s || !s.dirty) return;
  if (s.offer && s.offer.row !== assist.stwStats?.current) adviceReset(s);
  const eligible = adviceEligible(assist), offer = s.offer;
  v.offer = offer;
  v.change = s.undo;
  v.mode.value = s.mode;
  v.mode.disabled = !assist.key || !!assist.stwTemporary;
  v.grant.hidden = s.mode !== "C";
  v.grant.disabled = !eligible;
  v.grant.textContent = s.armed ? "取消授权" : "授权一次自动调整";
  v.apply.hidden = s.mode !== "B" || !offer;
  v.apply.textContent = offer ? "确认调整到 " + offer.to + "%" : "确认调整";
  v.undo.disabled = !s.undo || !!assist.stwTemporary;
  v.summary.textContent = [s.notice, assist.stwTemporary ? "任务临时方案期间不调参。" :
    !eligible ? "仅适用于已开启 STW 和物品补血、人物血线 1–75%、勾选自己且未选队友、我方任意或固定位置的配置。" :
    offer ? "最近两场均战败，建议人物物品补血线从 " + offer.from + "% 提至 " + offer.to + "%。" :
    s.loss ? "上场战败，等待下一场结算。" : "等待同一配置连续两场战败。",
    s.armed ? "已授权一次，仅统计授权后新开的战斗。" : ""].filter(Boolean).join("\n");
  v.history.textContent = s.log.join("\n") || "本次登录暂无调整";
  s.dirty = false;
}

export function renderStwAdvice(page, assist) {
  page.replaceChildren();
  const s = adviceSession(assist);
  const box = element("fieldset", "", page);
  element("legend", "本地规则建议", box);
  const mode = element("select", "", element("label", "调参方式", box), { "aria-label": "调参方式" });
  for (const [value, title] of [["A", "A · 只看建议"], ["B", "B · 逐次确认"], ["C", "C · 限定自动调整"]]) {
    element("option", title, mode, { value });
  }
  element("small", "连续两场战败可尝试提前补血。每次只提高 5 个百分点，最高 80%。战败原因未知，可能增加用药。不会启用任何开关或换药。", box);
  const summary = element("output", "", box, { class: "sa-stw-location", role: "status" });
  const controls = element("div", "", box, { class: "sa-assist-checks" });
  const button = label => element("button", label, controls, { type: "button" });
  const apply = button("确认调整"), grant = button("授权一次自动调整"), undo = button("撤回上次调整");
  const records = element("fieldset", "", page);
  element("legend", "本次登录 · 最近 8 次变更", records);
  const history = element("output", "", records, { class: "sa-stw-location" });
  const view = assist.stwAdviceView = { page, box, session: s, mode, summary, apply, grant, undo, history };
  const live = () => assist.key && assist.settings?.open && !assist.stwTemporary && assist.stwAdviceView === view &&
    adviceVisible(assist, s) && adviceSession(assist) === s;
  mode.onchange = () => {
    if (!live() || !["A", "B", "C"].includes(mode.value)) return;
    assist.policy.stwAdviceMode = mode.value;
    adviceSession(assist);
    assist.savePolicy();
    syncStwAdvice(assist);
  };
  grant.onclick = () => {
    if (!live() || s.mode !== "C" || !adviceEligible(assist)) return;
    const hp = s.target.hp;
    if (!s.armed && (!confirm("仅本次登录，授权后新开的战斗若连续两败，自动将人物物品补血线从 " +
      hp + "% 调至 " + (hp + 5) + "% 一次。可能增加用药，是否授权？") || !live() || s.target?.hp !== hp)) return;
    const arm = !s.armed;
    adviceReset(s);
    s.armed = arm;
    s.notice = "";
    syncStwAdvice(assist);
  };
  apply.onclick = () => {
    if (live() && view.offer && s.mode === "B") adviceCommit(assist, s, view.offer);
    syncStwAdvice(assist);
  };
  undo.onclick = () => {
    if (live() && view.change) adviceCommit(assist, s, view.change, true);
    syncStwAdvice(assist);
  };
  s.dirty = true;
  syncStwAdvice(assist);
}
