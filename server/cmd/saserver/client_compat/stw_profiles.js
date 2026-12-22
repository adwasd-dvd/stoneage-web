// #2540. A saved plan contains the STW panel plus the four fixed actions.
// It never carries permissions, capture requests, auto-drop, chat or route data.
const stwActionKeys = ["first", "then", "petFirst", "petThen"];
// A stale or partially written browser entry must not stop autoCommand.
function stwValidRules(r) {
  if (!r || typeof r.enabled !== "boolean" || !Array.isArray(r.names)) return false;
  const keys = Object.keys(stwDefaults().targets);
  return keys.every(k => {
    const t = r.targets?.[k];
    if (t === null && (k === "first" || k === "then")) return true;
    return Array.isArray(t?.slots) && Array.isArray(t.team) && t.team.every(m => typeof m?.name === "string") &&
      Number.isInteger(t.hp) && Number.isInteger(t.petHP);
  });
}

function restoreStwPlans(policy) {
  if (!stwValidRules(policy.stw)) delete policy.stw;
  if (!Array.isArray(policy.stwPlans)) {
    delete policy.stwPlans;
    return;
  }
  policy.stwPlans = policy.stwPlans.filter(p => typeof p?.name === "string" && Array.isArray(p.tasks) &&
    p.tasks.every(id => typeof id === "string") && stwValidRules(p.rules) &&
    stwActionKeys.every(k => typeof p.actions?.[k]?.kind === "string"));
}

function stwPlan(assist) {
  const raw = assist.host.loadTactics();
  const actions = Object.fromEntries(stwActionKeys.map(k => [k, raw[k]]));
  return structuredClone({ rules: assist.policy.stw ?? stwDefaults(), actions });
}

function stwPlanSummary(plan) {
  const r = plan.rules;
  const label = a => a?.name || ({ guard: "防御", attack: "攻击" })[a?.kind] || "跳过";
  return [
    r.enabled ? "STW 已开" : "STW 未开",
    r.bloodMP > 0 && "低气时嗜血回气，会消耗体力",
    r.reserveMP && "按出招耗气补气",
    ...[r.firstProfession, r.thenProfession].filter(Boolean).map(v => v === "#escape" ? "尝试逃跑" : "职业技能 " + v),
    r.lockEnabled === true && stwRoster(r.lockNames).length > 0 && "未遇锁定目标就撤退（" + r.lockNames.join("、") + "）",
    r.fleeEnabled === true && stwRoster(r.fleeNames).length > 0 && "遇敌撤退（" + r.fleeNames.join("、") + "）",
    r.fleeUnmounted === true && "未乘骑就撤退",
    "人物 " + [plan.actions.first, plan.actions.then].map(label).join(" / "),
    "战宠 " + [plan.actions.petFirst, plan.actions.petThen].map(label).join(" / "),
    r.mpItem ? "用药补气 < " + r.mp : "不用补气药",
    r.hpItem ? "用药补血 < " + r.targets.hpItem.hp + "% / " + r.targets.hpItem.petHP + "%" : "不用补血药",
    r.reviveItem && "可用复活药", r.reviveSpirit && "可用复活精灵",
    r.hpSpirit && r.spirit && "精灵 " + r.spirit,
    r.petHeal === 573 ? "救援会消耗约一半战宠体力" : r.petHeal === 602 && "水灵滋润",
  ].filter(Boolean).join(" · ");
}

// A binding belongs to an exact saved revision. It is discarded on overwrite.
// Never write temporary values into sa.ai or the character's saved policy.
export function stwTaskPlan(assist) {
  const run = assist.run, task = assist.serverTask;
  const id = task?.id || run?.routeID;
  if (!id || (task ? task.requested || task.state !== "running" : run.paused) || assist.stwBypass === id) return null;
  return assist.policy.stwPlans?.find(plan => plan.tasks.includes(id) && plan.rules.enabled) ?? null;
}

export function renderStwProfiles(page, assist) {
  page.replaceChildren();
  const key = assist.key;
  const list = assist.policy.stwPlans ??= [];
  const name = element("input", "", element("label", "方案名", page), { maxlength: 24, placeholder: "抓宠、练级、养 MM…" });
  const save = element("button", "保存当前出招和 STW 规则", page, { type: "button" });
  const pick = element("select", "", element("label", "本角色方案", page));
  const preview = element("output", "", page);
  const actions = element("div", "", page, { class: "sa-assist-checks" });
  const load = element("button", "载入", actions, { type: "button" });
  const drop = element("button", "删除方案", actions, { type: "button" });
  const task = element("output", "", page);
  const bind = element("button", "", page, { type: "button" });
  const cancel = element("button", "本次任务改用手动设置", page, { type: "button" });
  const note = element("output", "", page, { role: "status" });
  element("small", "仅在本设备保存。先从任务或带路页选中一项，再来绑定。运行时临时使用，暂停、结束、出错即恢复。手动修改出招或规则会停用本次套用。方案不改变自动战斗、抓宠、丢肉、战外补给或调参授权。", page);
  const current = () => key && assist.key === key && assist.policy.stwPlans === list &&
    !page.hidden && assist.settings.open && page.contains(pick);
  const taskID = assist.catalogID;
  const entry = taskID && assist.catalog?.find(row => row.id === taskID && (row.native || row.steps?.length));
  const selected = () => list[Number(pick.value)];
  const show = () => {
    const plan = selected();
    name.value = plan?.name ?? "";
    preview.textContent = plan ? stwPlanSummary(plan) : "尚未保存方案";
    drop.disabled = load.disabled = !plan;
    const linked = entry && list.find(p => p.tasks.includes(taskID));
    task.textContent = entry ? (entry.title || taskID) + " · " + (linked?.name ?? "未绑定") : "未选任务";
    bind.textContent = plan && linked === plan ? "解除任务绑定" : "绑定到所选任务";
    bind.disabled = !entry || !plan?.rules.enabled || !!assist.run || !!assist.serverTask;
    cancel.hidden = !stwTaskPlan(assist);
  };
  const refresh = i => {
    pick.replaceChildren();
    list.forEach((plan, j) => element("option", plan.name, pick, { value: String(j) }));
    pick.value = String(i);
    show();
  };
  const persist = (i, text) => {
    assist.savePolicy();
    refresh(i);
    try {
      const saved = JSON.parse(localStorage.getItem(key + ".policy"));
      note.textContent = JSON.stringify(saved?.stwPlans) === JSON.stringify(list) ? text : "仅本次登录生效，本地保存失败。";
    } catch { note.textContent = "仅本次登录生效，本地保存失败。"; }
  };
  pick.onchange = show;
  refresh(0);
  save.onclick = () => {
    if (!current()) return;
    const title = name.value.trim();
    if (!title) { note.textContent = "请填写方案名"; return; }
    const i = list.findIndex(p => p.name === title);
    if (i >= 0 && !confirm("覆盖「" + title + "」并解除它已有的任务绑定？")) return;
    const plan = { ...stwPlan(assist), name: title, tasks: [] };
    if (i < 0) list.push(plan);
    else list[i] = plan;
    persist(list.indexOf(plan), "已保存");
  };
  load.onclick = () => {
    const plan = selected();
    if (!current() || !plan || !confirm("载入「" + plan.name + "」？\n" + stwPlanSummary(plan))) return;
    const { rules, actions } = structuredClone(plan);
    assist.bypassStwPlan();
    assist.policy.stw = rules;
    assist.tactics = { ...assist.host.loadTactics(), ...Object.fromEntries(stwActionKeys.map(k => [k, actions[k]])) };
    assist.host.saveTactics(assist.tactics);
    assist.savePolicy();
    show();
    note.textContent = "已载入，当前没有的技能会按规则跳过。";
  };
  drop.onclick = () => {
    const plan = selected();
    if (!current() || !plan || !confirm("删除「" + plan.name + "」及对应任务绑定？")) return;
    list.splice(list.indexOf(plan), 1);
    persist(0, "已删除");
  };
  bind.onclick = () => {
    const plan = selected();
    if (!current() || !entry || assist.catalogID !== taskID || !plan?.rules.enabled || assist.run || assist.serverTask) return;
    const removing = plan.tasks.includes(taskID);
    if (!removing && !confirm("运行「" + entry.title + "」期间套用「" + plan.name + "」并替换原绑定？\n" + stwPlanSummary(plan))) return;
    for (const p of list) p.tasks = p.tasks.filter(id => id !== taskID);
    if (!removing) plan.tasks.push(taskID);
    persist(list.indexOf(plan), removing ? "已解除" : "已绑定");
  };
  cancel.onclick = () => {
    if (!current()) return;
    assist.bypassStwPlan();
    show();
    note.textContent = "已恢复手动设置";
  };
}
