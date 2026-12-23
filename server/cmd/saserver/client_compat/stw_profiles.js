// #2540. A saved plan contains the STW panel plus the four fixed actions.
// It never carries permissions, capture requests, auto-drop, chat or route data.
const stwActionKeys = ["first", "then", "petFirst", "petThen"];
// Import only the four actions, never the legacy auto/capture/escape/item switches.
export function stwActionsOnly(source, rules) {
  return Object.fromEntries(stwActionKeys.map(key => {
    const a = source?.[key], pet = key.startsWith("pet");
    const kind = a?.kind;
    const allowed = pet ? ["auto","attack","guard","skill"] : ["auto","attack","guard","magic"];
    const target = a?.target ?? "auto";
    const name = typeof a?.name === "string" ? a.name : "";
    if ((!pet && rules?.[key + "Profession"]) || !allowed.includes(kind) ||
        !["auto","self","pet","owner","enemy","allies","enemies","all"].includes(target) ||
        (["skill","magic"].includes(kind) && !name.trim())) {
      return [key, {kind:"auto", name:"", target:"auto"}];
    }
    return [key, {kind, name, target}];
  }));
}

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
  else policy.stw.enabled = true; // compatibility field for older clients
  if (!Array.isArray(policy.stwPlans)) {
    delete policy.stwPlans;
    return;
  }
  policy.stwPlans = policy.stwPlans.filter(p => typeof p?.name === "string" && Array.isArray(p.tasks) &&
    p.tasks.every(id => typeof id === "string") && stwValidRules(p.rules) &&
    stwActionKeys.every(k => typeof p.actions?.[k]?.kind === "string"));
  for (const p of policy.stwPlans) {
    p.rules.enabled = true;
    p.actions = stwActionsOnly(p.actions, p.rules);
    if (p.maps) p.maps = Array.isArray(p.maps) ? p.maps.filter(m => typeof m?.id === "string" && Number.isInteger(m.floor)) : [];
    if (p.field && !stwFieldValues(p.field)) delete p.field;
  }
}

function stwPlan(assist) {
  const actions = stwActionsOnly(assist.policy.stwActions, assist.policy.stw);
  return structuredClone({ rules: assist.policy.stw ?? stwDefaults(), actions });
}

function stwPlanSummary(plan) {
  const r = plan.rules;
  const label = a => a?.name || ({ guard: "防御", attack: "攻击" })[a?.kind] || "跳过";
  return [
    plan.field && "任务战外线 · 人物 " + plan.field.healHP + "% · 战宠 " + plan.field.petHP + "% · 骑宠 " + plan.field.rideHP + "% · 补气 " + plan.field.stwMP + " · 保留 " + plan.field.keepMP + "%",
    r.bloodMP > 0 && "低气时嗜血回气，会消耗体力",
    r.reserveMP && "按出招耗气补气",
    r.lockEnabled === true && stwRoster(r.lockNames).length > 0 && "未遇锁定目标就撤退（" + r.lockNames.join("、") + "）",
    r.fleeEnabled === true && stwRoster(r.fleeNames).length > 0 && "遇敌撤退（" + r.fleeNames.join("、") + "）",
    r.fleeUnmounted === true && "未乘骑就撤退",
    "人物 " + ["first", "then"].map(key => {
      const override = r[key + "Profession"];
      return override === "#escape" ? "尝试逃跑" : override ? "职业技能 " + override : label(plan.actions[key]);
    }).join(" / "),
    "战宠 " + [plan.actions.petFirst, plan.actions.petThen].map(label).join(" / "),
    r.mpItem ? "用药补气 < " + r.mp : "不用补气药",
    r.hpItem ? "用药补血 < " + r.targets.hpItem.hp + "% / " + r.targets.hpItem.petHP + "%" : "不用补血药",
    r.reviveItem && "可用复活药", r.reviveSpirit && "可用复活精灵",
    r.hpSpirit && r.spirit && "精灵 " + r.spirit + (r.spiritSlot ? " · 装备格 " + r.spiritSlot : ""),
    r.petHeal === 573 ? "救援会消耗约一半战宠体力" : r.petHeal === 602 && "水灵滋润",
  ].filter(Boolean).join(" · ");
}

// A binding belongs to an exact saved revision. It is discarded on overwrite.
// Never write temporary values into sa.ai or the character's saved policy.
export function stwTaskPlan(assist) {
  const run = assist.run, task = assist.serverTask;
  if (!task && (!run || run.mode === "train" && !run.paused) && assist.stwActivePlan &&
      assist.stwScene?.plan === assist.stwActivePlan && assist.policy.stwPlans?.includes(assist.stwActivePlan)) return assist.stwActivePlan;
  const id = task?.id || run?.routeID;
  if (!id || (task ? task.requested || task.state !== "running" : run.paused) || assist.stwBypass === id) return null;
  const floor = assist.host.state?.()?.field?.floor, list = assist.policy.stwPlans;
  return list?.find(p => p.maps?.some(m => m.id === id && m.floor === floor)) ??
    list?.find(plan => plan.tasks.includes(id)) ?? null;
}

export function renderStwProfiles(page, assist) {
  page.replaceChildren();
  const key = assist.key;
  const list = assist.policy.stwPlans ??= [];
  const editor = stwGroup(page,"个人方案");
  const name = element("input", "", element("label", "方案名", editor), { maxlength: 24, placeholder: "抓宠、练级、养 MM…" });
  const includeField = stwBox(editor, "任务中套用当前战外补血和气力数值", false, "plan-field");
  const save = element("button", "保存当前出招和 STW 规则", editor, { type: "button" });
  const pick = element("select", "", element("label", "本角色方案", editor));
  const preview = element("output", "", editor);
  const actions = element("div", "", editor, { class: "sa-assist-checks" });
  const load = element("button", "载入", actions, { type: "button" });
  const drop = element("button", "删除方案", actions, { type: "button" });
  const task = element("output", "", editor);
  const bind = element("button", "", editor, { type: "button" });
  const cancel = element("button", "本次任务改用手动设置", editor, { type: "button" });
  const note = element("output", "", editor, { role: "status" });
  element("small", "仅在本设备保存。先从任务或带路页选中一项，再来绑定。运行时临时使用，暂停、结束、出错即恢复。手动修改出招或规则会停用本次套用。方案不改变自动战斗、抓宠、丢弃、战外补给开关或调参授权。", editor);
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
    bind.disabled = !entry || !plan || !!assist.run || !!assist.serverTask;
    cancel.hidden = !stwTaskPlan(assist);
  };
  const refresh = i => {
    pick.replaceChildren();
    list.forEach((plan, j) => element("option", plan.name, pick, { value: String(j) }));
    pick.value = String(i);
    show();
  };
  const setup = element("div","",page,{class:"stw-plan-setup"});
  const scene = stwSceneEditor(setup, assist, current, selected);
  const persist = (i, text) => {
    if (assist.stwScene && !list.includes(assist.stwScene.plan)) {
      assist.stwScene = assist.stwActivePlan = null;
      scene();
    }
    assist.savePolicy();
    refresh(i);
    mapSummary();
    try {
      const saved = JSON.parse(localStorage.getItem(key + ".policy"));
      note.textContent = JSON.stringify(saved?.stwPlans) === JSON.stringify(list) ? text : "仅本次登录生效，本地保存失败。";
    } catch { note.textContent = "仅本次登录生效，本地保存失败。"; }
  };
  const tools = element("div","",page,{class:"stw-plan-tools"});
  const mapSummary = stwPlanTools(tools, assist, current, selected, entry, list, persist, note);
  stwSections(page,[["场景",setup], ["任务与分享",tools]]);
  pick.onchange = show;
  refresh(0);
  mapSummary();
  save.onclick = () => {
    if (!current()) return;
    const title = name.value.trim();
    if (!title) { note.textContent = "请填写方案名"; return; }
    const i = list.findIndex(p => p.name === title);
    if (i >= 0 && !confirm("覆盖「" + title + "」并解除它已有的任务绑定？")) return;
    const plan = { ...stwPlan(assist), name: title, tasks: [] };
    if (includeField.checked) plan.field = stwFieldValues(assist.policy);
    if (i < 0) list.push(plan);
    else list[i] = plan;
    persist(list.indexOf(plan), "已保存");
  };
  load.onclick = () => {
    const plan = selected();
    if (!current() || !plan || !confirm("载入「" + plan.name + "」？\n" + stwPlanSummary(plan))) return;
    const { rules, actions } = structuredClone(plan);
    assist.bypassStwPlan();
    assist.policy.stw = { ...rules, enabled:true };
    assist.tactics = assist.policy.stwActions = stwActionsOnly(actions, rules);
    assist.savePolicy();
    show();
    scene();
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
    if (!current() || !entry || assist.catalogID !== taskID || !plan || assist.run || assist.serverTask) return;
    const removing = plan.tasks.includes(taskID);
    if (!removing && !confirm("运行「" + entry.title + "」期间套用「" + plan.name + "」并替换原绑定？\n" + stwPlanSummary(plan))) return;
    for (const p of list) p.tasks = p.tasks.filter(id => id !== taskID);
    if (!removing) plan.tasks.push(taskID);
    persist(list.indexOf(plan), removing ? "已解除" : "已绑定");
  };
  cancel.onclick = () => {
    if (!current()) return;
    assist.bypassStwPlan();
    assist.syncPolicy();
    show();
    note.textContent = "已恢复手动设置";
  };
}

// Single-login overlay for ordinary wild encounters. Match once, on the
// opening snapshot only. A changing roster never activates a second plan.
export function stwMatchScene(a, m) {
  const b = a.stwScene;
  if (!b || b.key !== a.key || a.serverTask || a.run && (a.run.paused || a.run.mode !== "train") ||
      !m.wild || m.pvp || m.event || m.watch || m.assistGuard || m.assistTraining || m.assistCapture ||
      !a.policy.stwPlans?.includes(b.plan) || a.host.state()?.field?.floor !== b.floor) return null;
  if (b.pet) {
    const bag = a.host.details?.()?.pets;
    if (!bag?.pets?.some(p => (p.slot ?? 0) === bag.battle && p.feedGuard === b.pet && p.hp > 0)) return null;
  }
  if (b.enemy && !m.fighters?.some(x => x.name === b.enemy && x.hp > 0 &&
      ((x.slot ?? 0) < 10) !== ((m.mySlot ?? 0) < 10))) return null;
  return b.plan;
}

function stwSceneEditor(page, a, current, selected) {
  const box = stwGroup(page, "按场景套用 · 仅本次登录");
  const enemy = element("input", "", element("label", "在场敌人", box), {
    placeholder: "完整名字，留空不限", maxlength: 32, "aria-label": "场景敌人",
  });
  const pet = stwBox(box, "只限当前战宠", false, "scene-pet");
  const buttons = element("div", "", box, { class: "sa-assist-checks" });
  const arm = element("button", "绑定当前地图", buttons, { type: "button" });
  const clear = element("button", "解除场景", buttons, { type: "button" });
  const note = element("output", "", box, { role:"status" });
  const show = () => {
    note.textContent = a.stwScene ? a.stwScene.label : "未绑定场景";
    clear.disabled = !a.stwScene;
  };
  arm.onclick = () => {
    if (!current()) return;
    const plan = selected(), state = a.host.state?.(), floor = state?.field?.floor;
    if (!plan || !Number.isInteger(floor) || state.battle || a.run || a.serverTask) {
      note.textContent = "请在空闲地图上选择方案。";
      return;
    }
    const bag = a.host.details?.()?.pets;
    const p = pet.checked && bag?.pets?.find(x => (x.slot ?? 0) === bag.battle && x.hp > 0);
    if (pet.checked && !p?.feedGuard) { note.textContent = "请先设置出战宠物。"; return; }
    const name = enemy.value.trim();
    const label = [plan.name, "地图 " + floor, name && "敌人 " + name, p && "战宠 " + (p.freeName || p.name)].filter(Boolean).join(" · ");
    if (!confirm("替换临时场景绑定？\n" + label + "\n" + stwPlanSummary(plan))) return;
    a.stwScene = { key: a.key, plan, floor, enemy: name, pet: p?.feedGuard, label };
    show();
  };
  clear.onclick = () => {
    if (!current()) return;
    a.stwScene = a.stwActivePlan = null;
    show();
  };
  element("small", "只在普通野外自动与快速战斗开场匹配。任务、观战和对战不套用。战宠身份变化、手动更改出招或重登后重新绑定。", box);
  show();
  return show;
}

// 5bd25f951 predates both retreat lists and profession/delay controls.
// Accept only complete historical shapes. Never treat a partial write, an
// unknown setting or a changed target as permission to enable auto spending.
function stwLegacyDefault(rules) {
  if (rules?.enabled !== false) return false;
  const expected = { ...stwDefaults(), enabled: false };
  if (!Object.hasOwn(rules, "spiritSlot")) delete expected.spiritSlot;
  if (!Object.hasOwn(rules, "bloodMP")) {
    for (const k of ["bloodMP", "reserveMP", "firstProfession", "thenProfession",
      "firstDelay", "attackDelay", "minBattle"]) delete expected[k];
    if (!Object.hasOwn(rules, "lockEnabled")) {
      for (const k of ["lockEnabled", "lockNames", "fleeEnabled", "fleeNames", "fleeUnmounted"]) delete expected[k];
    }
  }
  function equal(a, b) {
    if (a === b) return true;
    if (!a || !b || typeof a !== "object" || typeof b !== "object" ||
        Array.isArray(a) !== Array.isArray(b)) return false;
    const keys = Object.keys(b);
    return Object.keys(a).length === keys.length && keys.every(k => Object.hasOwn(a, k) && equal(a[k], b[k]));
  }
  return equal(rules, expected);
}

// STW 1.13 #130, 4229F7–422A57. Only seed a new role. Keep the neutral
// defaults used for plan import and legacy-default detection unchanged.
export function stwInitialRules(tactics, fresh = false) {
  const r = stwDefaults();
  if (fresh) {
    r.firstDelay = 10; // #1098, 100 ms units, quick battles only
    r.bloodMP = 30;    // #1569, still requires the skill and HP > 40
    return r;
  }
  const hp = tactics?.healAt;
  if (Number.isInteger(hp) && hp >= 0 && hp <= 100) {
    for (const t of [r.targets.hpItem, r.targets.hpSpirit]) t.hp = t.petHP = hp;
    if (hp === 0) r.hpItem = r.hpSpirit = false;
  }
  return r;
}

// A route may cross multiple hunting grounds. The active task and floor
// select a temporary policy. There is no extra movement or battle command.
const stwFieldKeys = ["healHP", "petHP", "rideHP", "stwMP", "keepMP"];
function stwFieldValues(p) {
  if (!p || !stwFieldKeys.every(k => Number.isInteger(p[k]) && p[k] >= 0 && p[k] <= 100)) return null;
  return Object.fromEntries(stwFieldKeys.map(k => [k, p[k]]));
}

export function stwEffectiveRecovery(a) {
  const p = a.policy;
  if (!p.recovery || !(a.serverTask || a.run?.routeID)) return p;
  const field = stwFieldValues(stwTaskPlan(a)?.field);
  return field ? { ...p, ...field } : p;
}

// Only transfer the visible combat controls. Omit team names, local bindings,
// care permissions, AI history and the role's inventory. Import is inert.
export function stwPortablePlan(source) {
  const invalid = () => { throw new Error("方案格式有误或超出设置范围"); };
  const str = (s, max = 40) => typeof s === "string" && s.length <= max && !/[\x00-\x1f]/.test(s) ? s : invalid();
  const num = (n, max) => Number.isInteger(n) && n >= 0 && n <= max ? n : invalid();
  const bool = v => typeof v === "boolean" ? v : invalid();
  const pick = (v, allowed) => allowed.includes(v) ? v : invalid();
  const r = source?.rules, rules = stwDefaults(), actions = {};
  if (!stwValidRules(r) || !source.name?.trim?.()) invalid();
  for (const [key, def] of Object.entries(rules)) {
    const value = r[key] ?? def;
    if (key === "targets" || key === "enabled") continue;
    if (typeof def === "boolean") rules[key] = bool(value);
    else if (key === "petHeal") rules[key] = pick(value, [0, 573, 602]);
    else if (key === "order") rules[key] = pick(value, ["default", "high", "low", "reverse"]);
    else if (typeof def === "string") rules[key] = str(value);
    else if (Array.isArray(def)) {
      if (!Array.isArray(value) || value.length > 20) invalid();
      rules[key] = value.map(s => str(s));
    } else {
      const max = { spiritSlot:9, nearLevel:9999999, mp:9999, bloodMP:9999, attackDelay:1000, minBattle:100,
        firstDelay:100, firstCount:20, thenCount:20, petFirstCount:10, petThenCount:10 }[key] ?? 200;
      rules[key] = num(value, max);
    }
  }
  for (const key of Object.keys(rules.targets)) {
    const t = r.targets[key];
    if (t === null) continue;
    if (t.slots.length > 20) invalid();
    rules.targets[key] = { self:bool(t.self), pet:bool(t.pet), any:bool(t.any), enemy:bool(t.enemy),
      hp:num(t.hp, 100), petHP:num(t.petHP, 100), slots:t.slots.map(v => num(v, 19)), team:[] };
  }
  for (const key of stwActionKeys) {
    const v = source.actions?.[key];
    if (!v) invalid();
    actions[key] = { kind:pick(v.kind, ["auto", "attack", "guard", key.startsWith("pet") ? "skill" : "magic"]),
      name:str(v.name), target:pick(v.target, ["auto","self","pet","owner","enemy","allies","enemies","all"]) };
  }
  return { name:str(source.name.trim(), 24), rules, actions, tasks:[] };
}

function stwPlanTools(page, a, current, selected, entry, list, persist, note) {
  const box = stwGroup(page, "分段方案 · 仅所选任务");
  const floor = element("input", "", element("label", "地图编号", box), {
    type:"number", min:1, max:99999999, "aria-label":"任务地图编号",
  });
  floor.value = String(a.host.state?.()?.field?.floor ?? "");
  const rows = element("output", "", box);
  const refresh = () => {
    rows.textContent = !entry ? "先在任务页选择任务" : list.flatMap(p => (p.maps ?? [])
      .filter(m => m.id === entry.id).map(m => "地图 " + m.floor + " → " + p.name)).join("\n") || "其他地图沿用任务方案或个人设置";
  };
  const buttons = element("div", "", box, {class:"sa-assist-checks"});
  const change = (remove) => {
    const plan = selected(), n = Number(floor.value);
    if (!current() || !entry || a.catalogID !== entry.id || !plan || a.run || a.serverTask ||
        !Number.isSafeInteger(n) || n < 1 || n > 99999999) {
      note.textContent = "请在任务开始前选定任务和已启用方案，填写有效的地图编号。";
      return;
    }
    if (!confirm((remove ? "解除" : "指定") + "「" + entry.title + "」地图 " + n +
        (remove ? " 的方案？" : " → " + plan.name + "？\n" + stwPlanSummary(plan)))) return;
    for (const p of list) p.maps = (p.maps ?? []).filter(m => m.id !== entry.id || m.floor !== n);
    if (!remove) plan.maps.push({id:entry.id, floor:n});
    persist(list.indexOf(plan), remove ? "已解除地图方案" : "到达指定地图时自动套用");
  };
  element("button", "绑定任务地图", buttons, {type:"button"}).onclick = () => change(false);
  element("button", "解除该地图", buttons, {type:"button"}).onclick = () => change(true);
  element("small", "指定地图优先。切图、暂停或结束后回到原方案。战外阈值只在自动恢复开启时生效，不覆盖药品限制。", box);

  const sharing = stwGroup(page, "分享出招方案");
  const data = element("textarea", "", sharing, {rows:3, maxlength:16384, "aria-label":"出招方案文本", placeholder:"粘贴其他玩家的 STW 方案"});
  const feedback = element("output", "", sharing);
  element("button", "导出并选中", sharing, {type:"button"}).onclick = () => {
    if (!current() || !selected()) return;
    try {
      data.value = JSON.stringify({stw:1, plan:stwPortablePlan(selected())});
      data.select();
      feedback.textContent = "可复制分享。队友姓名、任务绑定、战外阈值和操作授权均不包含。";
    } catch { feedback.textContent = "请检查方案的名称、动作和目标。"; }
  };
  element("button", "导入为新方案", sharing, {type:"button"}).onclick = () => {
    if (!current()) return;
    try {
      if (data.value.length > 16384) throw new Error();
      const payload = JSON.parse(data.value);
      if (payload.stw !== 1) throw new Error();
      const plan = stwPortablePlan(payload.plan);
      if (list.some(x => x.name === plan.name)) return void (feedback.textContent = "已存在同名方案，未覆盖。");
      if (!confirm("仅保存「" + plan.name + "」，不立即启用？\n" + stwPlanSummary(plan))) return;
      list.push(plan);
      persist(list.length - 1, "已导入");
      feedback.textContent = "已保存，请检查出招、目标及消耗后再载入。";
    } catch { feedback.textContent = "无法识别该方案，请检查版本和内容。"; }
  };
  return refresh;
}
