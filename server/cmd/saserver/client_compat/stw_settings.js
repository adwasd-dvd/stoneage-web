// Bundled with assist.js. Each of the seven #130 entry points owns its own
// selection. Null on an action means "use the action page's target".
function stwSelection(hp = 50, petHP = 50) {
  return { self: true, pet: true, any: false, enemy: false, slots: [], team: [], hp, petHP };
}

export function stwDefaults() {
  return {
    enabled: true, mp: 20, mpItem: true, reviveItem: true, reviveSpirit: true,
    bloodMP: 0, reserveMP: false, firstProfession: "", thenProfession: "",
    firstDelay: 0, attackDelay: 0, minBattle: 0,
    hpItem: true, hpSpirit: true, spirit: "", spiritSlot: 0, petHeal: 0, order: "default", names: [],
    lockEnabled: false, lockNames: [], fleeEnabled: false, fleeNames: [], fleeUnmounted: false,
    nearLevel: 2000, nearBattle: false, nearRide: false,
    firstCount: 0, firstLevel: 0, thenCount: 0, thenLevel: 0, petFirstCount: 0, petThenCount: 0,
    targets: {
      first: null, then: null, hpItem: stwSelection(60, 70), hpSpirit: stwSelection(),
      petHeal: stwSelection(), reviveItem: stwSelection(), reviveSpirit: stwSelection(),
    },
  };
}

// STW 40FB9B / 40FBC9 / 40FBF7. Quick play alone observes all three clocks.
// No timers or extra network calls. The menu timestamp is the ready point for
// this command, not the accelerated animation clock. Leave time to send.
export function stwQuickReady(screen, now, rules) {
  if (!screen.quick) return true;
  screen.stwStarted ??= screen.quickAt || now;
  if (!rules || screen.watch || screen.pvp || screen.event || screen.professionCharging) return true;
  const ticks = (n, unit) => Number.isInteger(n) && n > 0 ? Math.min(10000, n * unit) : 0;
  let at = screen.menuAt + Math.max(screen.aiFirst ? ticks(rules.firstDelay, 100) : 0, ticks(rules.attackDelay, 10));
  if (rules.minBattle) {
    let live = 0;
    for (const [slot, a] of screen.fighters) {
      if ((slot < 10) !== (screen.me < 10) && !a.dead && !a.gone && !a.hidden && a.hp > 0) live++;
    }
    if (live === 1) at = Math.max(at, screen.stwStarted + ticks(rules.minBattle, 100));
  }
  return now >= Math.min(at, Number.isFinite(screen.deadline) ? screen.deadline - 1000 : Infinity);
}

// Keep the controls mounted so changing sections never resets a draft,
// a selected recipient, or a one-shot authorization awaiting a receipt.
function stwSections(parent, groups) {
  const nav = element("div","",parent,{class:"stw-sections",role:"group","aria-label":"设置分组"});
  const buttons = groups.map(([title]) => element("button",title,nav,{type:"button","data-stw-section":title}));
  const show = index => {
    groups.forEach(([, ...panels],i) => {
      buttons[i].setAttribute("aria-pressed",String(i === index));
      for (const panel of panels) panel.hidden = !groups[index].includes(panel);
    });
    const scroller = parent.closest?.(".sa-assist-settings-body");
    if (scroller) scroller.scrollTop = 0;
  };
  buttons.forEach((button,i) => button.onclick = () => show(i));
  // Keep DOM and visual tab order identical on keyboard and touch.
  parent.prepend?.(nav);
  show(0);
  return show;
}

function stwGroup(parent, title) {
  const group = element("fieldset", "", parent);
  element("legend", title, group);
  return group;
}

function stwBox(parent, title, checked, id) {
  const row = element("label", title, parent, { class: "sa-assist-check" });
  const input = element("input", "", row, { type: "checkbox", autocomplete: "off", "data-stw": id });
  input.checked = checked === true;
  return input;
}

function stwSelect(parent, title, value, options, id) {
  const input = element("select", "", element("label", title, parent), { "aria-label": title, "data-stw": id });
  for (const [v, text] of options) element("option", text, input, { value: String(v) });
  input.value = String(value);
  return input;
}

function stwNumber(parent, title, value, max) {
  const input = element("input", "", element("label", title, parent),
    { type: "number", min: "0", max, step: "1", "aria-label": title });
  input.value = String(value);
  return input;
}

// A damaged list must not cause a retreat on every encounter.
function stwRoster(value) {
  return Array.isArray(value) && value.every(n => typeof n === "string" && n.trim() && n.trim() === n) ? value : [];
}

// #189-1374 only responds to an already started NPC battle. The server
// supplies BattleStart.event (room.npc), not the Windows event tuple.
// Scripted battles have separate guard/training consent in battleOptions.
export function stwChallenge(a, m) {
  return a.policy.autoChallenge === true && m.event === true && !m.wild && !m.pvp && !m.watch &&
    !a.serverTask && !a.run && !m.assistGuard && !m.assistTraining && !m.assistCapture;
}

export function stwAttackEnabled(r) {
  return r?.order === "default" && stwRoster(r.names).length > 0;
}

// #109 modes 1/2/3. Keep disabled attack names outside the active list,
// including on export to a client that does not know the new switch.
export function stwSetRoster(a, flag, on) {
  const r = a.policy.stw;
  if (!r) return false;
  if (flag === "attackEnabled") {
    const names = stwRoster(r.names).length ? r.names : stwRoster(r.inactiveNames);
    if (on && !names.length) return false;
    if (on) {
      r.order = "default";
      r.names = names;
      delete r.inactiveNames;
    } else {
      r.inactiveNames = names;
      r.names = [];
    }
  } else {
    const key = flag === "lockEnabled" ? "lockNames" : flag === "fleeEnabled" ? "fleeNames" : null;
    if (!key || (on && !stwRoster(r[key]).length)) return false;
    r[flag] = !!on;
  }
  a.bypassStwPlan?.();
  a.savePolicy();
  return true;
}

// Windows #130 uses a switch beside a picker. The stored web action
// already has an off value. Go through its normal change/confirm handlers,
// including Cancel. Never invent a skill when no previous choice exists.
function stwPickerSwitch(input, caption, off, id, target) {
  const label = input.parentElement;
  const wrap = element("div", "", label.parentElement, {class:"stw-pick-switch"});
  label.before(wrap);
  const check = stwBox(wrap, caption, false, id);
  check.title = "未指定时请先选择" + caption;
  if (caption === "首次动作") check.setAttribute("aria-label", (id === "130-1103" ? "战宠" : "人物") + caption);
  wrap.append(label);
  let last, lastTarget;
  const sync = () => {
    check.checked = input.value !== off;
    if (check.checked && !input.selectedOptions[0]?.disabled) {
      last = input.value;
      lastTarget = target?.value;
    }
  };
  sync();
  input.addEventListener("change", sync);
  target?.addEventListener("change", sync);
  check.onchange = () => {
    if (check.checked && last == null) {
      sync();
      input.focus();
      // iOS opens native selects on a direct tap only.
      try { input.showPicker?.(); } catch { /* leave focus on the select */ }
      return;
    }
    const restore = check.checked ? lastTarget : null;
    input.value = check.checked ? last : off;
    input.dispatchEvent(new Event("change", {bubbles:true}));
    if (target && restore && target.value !== restore && [...target.options].some(o => o.value === restore)) {
      target.value = restore;
      target.dispatchEvent(new Event("change", {bubbles:true}));
    }
  };
}

// #129/#130. Reuse the controls and their validation from the detailed
// editors. There is one set of live inputs and one combat configuration.
function stwBattleSheet(root, rules, set, note) {
  const sheet = element("div", "", root, {class:"stw-sheet"});
  const get = id => root.querySelector('[data-stw="' + (typeof id === "number" ? "130-" + id : id) + '"]');
  const field = (row, id, text) => {
    const input = get(id), label = input.parentElement;
    if (text != null) label.firstChild.textContent = text;
    row.append(label);
    return input;
  };
  const target = (row, id) => {
    const b = get(id);
    b.setAttribute("aria-label", b.textContent + "对象");
    b.textContent = "对象";
    row.append(b);
  };
  const actors = element("div", "", sheet, {class:"sa-stw-actions-pair"});
  const columns = root.querySelectorAll(".sa-stw-actions-pair > div");
  for (const pet of [false,true]) {
    const panel = stwGroup(actors, pet ? "宠物动作设定" : "人物动作");
    const col = columns[pet ? 1 : 0];
    panel.className = pet ? "stw-pet-rows" : "stw-player-rows";
    // Move the whole editor so its stale-page / hidden-page checks still apply.
    panel.append(col);
    for (const row of col.querySelectorAll("[data-action]")) {
      const first = row.dataset.action === "first" || row.dataset.action === "petFirst";
      const labels = row.querySelectorAll("label");
      const action = labels[0].querySelector("select");
      labels[0].firstChild.textContent = first ? "" : "一般动作";
      labels[1].firstChild.textContent = pet ? "目标" : "";
      labels[1].classList.add("stw-action-target");
      if (first) {
        const off = action.querySelector("[data-skip]");
        if (off) stwPickerSwitch(action, "首次动作", off.value, pet ? "130-1103" : "130-1082", labels[1].querySelector("select"));
        else labels[0].firstChild.textContent = "首次动作";
      }
      if (!pet) target(row, first ? 1044 : 1045);
      field(row, pet ? first ? 1028 : 1029 : first ? 1087 : 1026, "敌人数量");
      if (!pet) field(row, first ? 1099 : 1100, "等级");
    }
  }
  const lower = element("div", "", sheet, {class:"stw-lower"});
  const heal = stwGroup(lower, "贫血设定");
  for (const [name, id, title, pick, edit] of [
    ["hpSpirit",1091,"贫血精灵",1030,1053], ["hpItem",1092,"使用肉和物品补血",0,1054],
    ["petHeal",0,"宠物技",1590,1055]]) {
    const row = element("div", "", heal, {class:"stw-health-row"});
    if (id) field(row, id, title);
    if (pick) {
      const select = field(row, pick, "");
      if (!id) stwPickerSwitch(select, title, "0", "130-1102");
      if (id) {
        // Keep the full equipment name, cost and index in the option menu.
        const describe = () => { select.title = select.selectedOptions[0]?.textContent ?? ""; };
        describe();
        select.addEventListener("change", describe);
      }
    }
    if (!pick || !id) row.firstElementChild.style.gridColumn = "span 2";
    target(row,edit);
    for (const [stat,caption] of [["hp","人"],["petHP","宠"]]) {
      const input = stwNumber(row, caption, rules.targets[name]?.[stat] ?? 50, 100);
      element("span", "%", input.parentElement, { "aria-hidden":"true" });
      input.dataset.limit = name;
      input.dataset.stat = stat;
      input.setAttribute("aria-label", title + " · " + (stat === "hp" ? "人物" : "宠物") + "体力低于百分比");
      input.onchange = () => {
        const prev = rules.targets[name] ?? stwSelection();
        if (input.value && input.checkValidity()) set("targets", {...rules.targets, [name]:{...prev,[stat]:Number(input.value)}});
        input.value = String(rules.targets[name]?.[stat] ?? 50);
      };
    }
  }
  const near = element("div","",heal,{class:"stw-inline"});
  field(near,1368,"骑宠");
  field(near,1093,"战宠");
  field(near,"stw-nearLevel","升级经验少于");
  element("span","自动加满血",near);
  const revive = stwGroup(lower, "自动复活设定");
  for (const [id, caption, edit] of [[1095,"自动精灵复活",1060],[1096,"自动物品复活",1062]]) {
    const row = element("div", "", revive, {class:"stw-inline"});
    field(row,id,caption);
    target(row,edit);
  }
  const delay = stwGroup(lower, "战斗延时设定");
  for (const [id,caption] of [[1098,"首次延迟"], [1064,"攻击延迟"], [1101,"最少时间"]]) {
    const row = element("div", "", delay, {class:"stw-inline"});
    const box = stwBox(row, caption, false, "130-delay-" + id);
    const input = field(row, id, "");
    element("span", "秒", input.parentElement);
    // Zero is off. Retain the last interval only while this editor is open.
    let last = input.step;
    const sync = () => {
      box.checked = Number(input.value) > 0;
      if (box.checked) last = input.value;
      box.title = box.checked ? "关闭" + caption : "启用" + caption + " " + last + " 秒";
    };
    sync();
    input.addEventListener("change", sync);
    box.onchange = () => {
      input.value = box.checked ? last : "0";
      input.dispatchEvent(new Event("change", {bubbles:true}));
    };
  }
  const mp = element("div","",lower,{class:"stw-mp"});
  const energy = element("div","",mp,{class:"stw-inline"});
  field(energy,1097,"智能补气");
  field(energy,"stw-mp","气低于");
  const extra = element("div","",mp,{class:"stw-inline stw-conversion"});
  const blood = field(extra,1569,"气低于");
  element("span","时，使用嗜血成性",blood.parentElement);
  field(extra,"stw-reserveMP","按耗气补药");
  sheet.append(note);
  root.replaceChildren(sheet);
}

// #133 capture settings are session-only. A disabled list can be resumed
// in this character session, but never carry an automatic release permit.
export function stwSetHunt(a, on) {
  if (on && !a.stwHuntDraft) return false;
  if (a.stwHunt && !on) a.stwHuntDraft = a.stwHunt;
  a.stwHunt = on ? { ...a.stwHuntDraft } : null;
  const s = a.careSession;
  if (s?.enabled?.release) {
    s.enabled.release = false;
    if (s.box?.release) s.box.release.checked = false;
    s.hunt = s.fight = s.screen = null;
    if (s.filterBox) s.filterBox.checked = false;
    s.catches?.clear();
    s.note = "抓宠设置已变，自动放宠结束";
  }
  // Capture is a session permit. The old AI record is never read or written here.
  a.syncClassic?.();
  return true;
}

function stwSummary(t) {
  if (!t) return "沿用动作目标";
  if (t.enemy) return "敌人";
  if (t.slots.length) return "固定槽 " + t.slots.join("、");
  return [t.self && "自己", t.pet && "宠物", t.any && "我方任意",
    t.team.some(m => m.player || m.pet) && "队友"].filter(Boolean).join("、") || "未选对象";
}

export function stwTimedSettings(root, assist, current) {
  const timed = stwGroup(root, "定时道具 · 仅本次登录");
  const session = assist.timedItems ??= { exp: {}, water: {} };
  for (const [name, label, code] of [
    ["exp", "智慧之果或聪明的豆子（自己）", "131-1432"],
    ["water", "鱼鳃草、氧气草或水肺草（仅水下单件）", "131-1515"],
  ]) {
    const box = stwBox(timed, label, session[name].enabled, code);
    box.onchange = () => {
      if (current() && !root.hidden && session === assist.timedItems) session[name].enabled = box.checked;
    };
  }
  const help = element("details", "", timed);
  element("summary", "道具次序与限制", help);
  element("small", "野外自动或快速战斗先用果豆，再用呼吸草，优先于撤退和补血。按背包第 1–45 格顺序自用，每类每小时最多尝试一次，占人物本回合。已有相应效果时跳过。", help);
  assist.timedStatus = element("output", assist.timedSummary?.() ?? "", timed, { role: "status" });
}

// #109 / #151 are modal children of the current settings page. Dismissing
// the parent (including a character change) discards the uncommitted draft.
function stwSubwindow(page, assist, opener, id, title, host = assist.settings) {
  const win = element("dialog", "", page, {class:"stw-subwindow", "data-stw-window":id, "aria-label":title});
  const heading = element("div", "", win, {class:"sa-assist-heading"});
  element("strong", title, heading);
  const cancel = element("button","×",heading,{type:"button","aria-label":"关闭" + title});
  const body = element("div","",win,{class:"stw-subbody"});
  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    host.removeEventListener?.("close", close);
    win.close?.();
    win.remove();
    if (host.open && page.contains(opener)) opener.focus();
  };
  cancel.onclick = close;
  win.onkeydown = event => {
    // Escape belongs to the child. Leave the parent tab and its draft open.
    event.stopPropagation();
    if (event.key === "Escape" && !event.isComposing) { event.preventDefault(); close(); }
  };
  win.oncancel = event => { event.preventDefault(); close(); };
  win.onclose = close;
  host.addEventListener?.("close",close);
  return { body, close, show: () => win.showModal?.() };
}

function stwRosterEditor(page, assist, group, field, title, current, attack = false) {
  const open = element("button","整理名单",group,
    {type:"button","aria-label":"整理" + title});
  open.onclick = () => {
    if (!current()) return;
    const dialog = stwSubwindow(page,assist,open,109,title);
    const box = dialog.body;
    const help = attack ? "优先攻击排在前面的宠物，最多 20 个。" : "请输入完整宠物名称。";
    const hint = element("small",help,box,{role:"status"});
    const text = element("input","",box,{type:"text",maxlength:40,"aria-label":"编辑名称","data-stw":"109-1450"});
    const button = (parent,name,id,label=name) => element("button",name,parent,
      {type:"button","data-stw":"109-"+id,"aria-label":label,title:label});
    const tools = element("div","",box,{class:"stw-subactions"});
    const add = button(tools,"↓ 新增",1460);
    const remove = button(tools,"↑ 移除",1038);
    const rows = element("div","",box,{class:"stw-109-rows"});
    const list = element("select","",rows,{size:6,"data-stw":"109-1469","aria-label":"优先顺序"});
    const up = button(rows,"↑",1470,"上移");
    const down = button(rows,"↓",1471,"下移");
    const footer = element("div","",box,{class:"stw-subactions"});
    const ok = button(footer,"确定",1);
    button(footer,"取消",2).onclick = dialog.close;
    const original = field.value;
    const draft = [...new Set(original.split("\n").map(v=>v.trim()).filter(Boolean))];
    const sync = () => {
      const i = list.selectedIndex;
      up.disabled = i <= 0;
      down.disabled = i < 0 || i >= draft.length - 1;
      remove.disabled = i < 0;
    };
    const fill = index => {
      list.replaceChildren();
      for (const item of draft) element("option",item,list);
      list.selectedIndex = Math.min(index, draft.length - 1);
      sync();
    };
    list.onchange = sync;
    add.onclick = () => {
      const v = text.value.trim();
      if (!v || draft.includes(v) || (attack && draft.length >= 20)) {
        hint.textContent = !v ? "请输入名称" : draft.includes(v) ? "名单已有此名称" : "名单最多 20 个";
        return;
      }
      hint.textContent = help;
      draft.push(v);
      text.value = "";
      fill(draft.length-1);
      text.focus();
    };
    text.onkeydown = event => {
      if (event.key === "Enter" && !event.isComposing) { event.preventDefault(); add.onclick(); }
    };
    remove.onclick = () => {
      const i = list.selectedIndex;
      if (i < 0) return;
      text.value = draft.splice(i,1)[0];
      fill(i);
    };
    for (const [node,delta] of [[up,-1],[down,1]]) node.onclick = () => {
      const i = list.selectedIndex, j = i + delta;
      if (i < 0 || j < 0 || j >= draft.length) return;
      [draft[i],draft[j]] = [draft[j],draft[i]];
      fill(j);
    };
    ok.onclick = () => {
      if (!current() || !page.contains(box)) return;
      if (attack && draft.length > 20) { hint.textContent = "请将名单减至 20 个以内"; return; }
      const value = draft.join("\n");
      if (field.value === original && value !== original) {
        field.value = value;
        field.onchange();
      }
      dialog.close();
    };
    fill(0);
    dialog.show();
    text.focus();
  };
}

// #109 edits the three lists. The switches belong to the main panel (#189).
export function renderStwRosters(page, assist) {
  const root = element("details", "", page, {class:"stw-rosters"});
  element("summary", "锁定宠物、指定攻击与指定逃跑名单", root);
  const key = assist.key;
  const rules = assist.policy.stw ??= stwDefaults();
  const current = () => key === assist.key && rules === assist.policy.stw && assist.settings.open &&
    !page.hidden && page.contains(root);
  const set = (name, value) => {
    if (!current()) return;
    assist.bypassStwPlan?.();
    rules[name] = value;
    assist.savePolicy();
  };
  const lists = stwGroup(root, "野外撤退");
  for (const [flag, name, title] of [
    ["lockEnabled", "lockNames", "锁定宠物名单"],
    ["fleeEnabled", "fleeNames", "指定逃跑名单"],
  ]) {
    const field = element("textarea", "", element("label", title, lists),
      {rows:3, "aria-label":title, placeholder:"每行一个完整名字"});
    field.value = stwRoster(rules[name]).join("\n");
    stwRosterEditor(page, assist, lists, field, title, current);
    field.onchange = () => {
      if (!current()) return;
      const names = [...new Set(field.value.split("\n").map(s => s.trim()).filter(Boolean))];
      if (!names.length) rules[flag] = false;
      set(name, names);
      field.value = names.join("\n");
    };
  }
  element("small", "在主控勾选锁定宠物或指定逃跑。锁定目标未出现时撤退，指定逃跑则遇到目标时撤退。", lists);
  const attack = stwGroup(root, "普通攻击");
  const order = stwSelect(attack, "选敌顺序", rules.order,
    [["default", "先按名单，再按默认位置"], ["reverse", "位置从下往上"], ["high", "等级从高到低"], ["low", "等级从低到高"]], "189-1018");
  const names = element("textarea", "", element("label", "指定攻击名单，每行一个完整名字，最多 20 个", attack),
    { rows: 3, "aria-label": "指定攻击名单" });
  stwRosterEditor(page, assist, attack, names, "指定攻击名单", current, true);
  names.value = (rules.names.length ? rules.names : stwRoster(rules.inactiveNames)).join("\n");
  element("small", "首行可填「位置从下往上」「等级从高到低」「等级从低到高」。普通名单未命中时按默认站位。", attack);
  order.onchange = () => set("order", order.value);
  names.onchange = () => {
    if (!current() || root.hidden) return;
    const list = [...new Set(names.value.split("\n").map(s => s.trim()).filter(Boolean))].slice(0, 20);
    if (list.length) order.value = rules.order = "default";
    delete rules.inactiveNames;
    set("names", list);
    names.value = rules.names.join("\n");
  };
  return root;
}

export function renderStwSettings(page, assist) {
  page.replaceChildren();
  const root = element("div", "", page, { class: "sa-assist-page" });
  const key = assist.key;
  const rules = assist.policy.stw ??= stwDefaults();
  // A stale editor must not change a newly entered character or a replacement plan.
  const current = () => key === assist.key && rules === assist.policy.stw && assist.settings.open &&
    !page.hidden && page.contains(root);
  const set = (name, value) => {
    if (!current() || root.hidden) return;
    assist.bypassStwPlan?.();
    rules[name] = value;
    assist.savePolicy();
  };
  const toggle = (parent, name, label, code) => {
    const box = stwBox(parent, label, rules[name], code);
    box.onchange = () => set(name, box.checked);
  };
  const number = (parent, name, label, max, id, units = 1) => {
    const input = stwNumber(parent, label, (rules[name] ?? 0) / units, max / units);
    if (id) input.setAttribute("data-stw", id);
    if (units !== 1) {
      input.step = String(1 / units);
      input.inputMode = "decimal";
    }
    input.onchange = () => {
      if (input.value && input.checkValidity()) set(name, Math.round(Number(input.value) * units));
      input.value = String((rules[name] ?? 0) / units);
    };
  };
  element("small", "战内按顺序查找背包全部 45 格。行动、目标和补给条件即时保存。", root);

  // #130: keep first and regular actions beside their target selectors.
  // Reuse the original editors, including live target validation.
  if (assist.renderTactics && assist.tactics) {
    const actions = element("div", "", root, {class:"sa-stw-actions-pair"});
    for (const pet of [false, true]) {
      const col = element("div", "", actions, {class:"sa-assist-page"});
      assist.renderTactics(pet, col);
    }
  }

  const gate = stwGroup(root, "出招条件");
  const counts = Array.from({ length: 21 }, (_, n) =>
    [n, !n ? "不限" : n <= 10 ? "至少 " + n + " 个" : "少于 " + (n - 10) + " 个"]);
  const levels = Array.from({ length: 21 }, (_, n) => [10 * n, n ? (10 * n) + " 级以上" : "不限"]);
  const select = (parent, name, label, options, id) => {
    const input = stwSelect(parent, label, rules[name], options, "130-" + id);
    input.onchange = () => set(name, Number(input.value));
  };
  const grid = element("div", "", gate, { class: "sa-stw-grid" });
  select(grid, "firstCount", "人物首次 · 活敌数", counts, 1087);
  select(grid, "firstLevel", "敌方最高等级 · 首次", levels, 1099);
  select(grid, "thenCount", "人物通常 · 活敌数", counts, 1026);
  select(grid, "thenLevel", "敌方最高等级 · 通常", levels, 1100);
  select(grid, "petFirstCount", "战宠首次 · 活敌数", counts.slice(0, 11), 1028);
  select(grid, "petThenCount", "战宠通常 · 活敌数", counts.slice(0, 11), 1029);
  element("small", "最高等级包括倒地敌人。首次条件未满足，之后不补做。", gate);

  const pace = stwGroup(root, "快速战斗等待");
  const clocks = element("div", "", pace, { class: "sa-stw-grid" });
  // The only user-facing unit is seconds. Stored STW timers retain their original units.
  number(clocks, "firstDelay", "首次延迟（秒）", 100, "130-1098", 10);
  number(clocks, "attackDelay", "攻击延迟（秒）", 1000, "130-1064", 100);
  number(clocks, "minBattle", "单敌最少时间（秒）", 100, "130-1101", 10);
  element("small", "0 为关闭。重叠等待取最晚时间，预留至少 1 秒发送。普通模式沿用游戏节奏。", pace);

  const recovery = stwGroup(root, "战斗补给");
  const items = element("div", "", recovery, { class: "sa-stw-grid" });
  for (const [name, label, id] of [["reviveItem", "物品复活", 1096], ["reviveSpirit", "精灵复活", 1095],
    ["hpItem", "物品补血", 1092], ["hpSpirit", "精灵补血", 1091], ["mpItem", "物品补气", 1097]]) {
    toggle(items, name, label, "130-" + id);
  }
  number(items, "mp", "气力低于（点）", 9999, "stw-mp");
  number(items, "bloodMP", "嗜血成性 · 气低于（点）", 9999, "130-1569");
  toggle(items, "reserveMP", "按选定动作耗气补药", "stw-reserveMP");
  element("small", "嗜血成性会消耗自身耐力换气，0 为关闭。耐力须超过 40 点，先于用药。按耗气补药只查本阶段选定技能及补血精灵，不为抓宠削弱额外用药，需开启物品补气，额外只用气力回复药或阿布的水。", recovery);
  // Preserve by-name selection for existing plans. When the same spirit
  // occurs twice, also offer the exact equipment slot and display its cost.
  const spirits = () => (assist.host.details?.()?.inventory?.items ?? [])
    .filter(i => i.slot >= 0 && i.slot < 9 && i.magic && i.magicField !== 2 &&
      ["MAGIC_Recovery", "MAGIC_OtherRecovery"].includes(i.magicFunc)).sort((a,b)=>a.slot-b.slot);
  const available = spirits();
  const options = [["", "未指定"]];
  const pinned = new Map();
  for (const name of new Set(available.map(i=>i.magic))) {
    const group = available.filter(i=>i.magic === name);
    options.push([name, name + (group.length > 1 ? " · 按装备顺序" : "")]);
    for (const i of group) {
      if (group.length < 2 && rules.spiritSlot !== i.slot + 1) continue;
      const value = "@slot:" + i.slot;
      options.push([value, name + " · 装备格 " + (i.slot+1) + " · 气 " + i.magicMp]);
      pinned.set(value, {slot:i.slot, magic:i.magic});
    }
  }
  const savedSpell = rules.spiritSlot ? "@slot:" + (rules.spiritSlot-1) : rules.spirit;
  if (rules.spirit && !available.some(i=>i.magic === rules.spirit && (!rules.spiritSlot || i.slot+1 === rules.spiritSlot))) {
    options.push(["@missing", rules.spirit + "（未装备）"]);
  }
  const selectedSpell = options.some(([key])=>key==="@missing") ? "@missing" : savedSpell;
  const spell = stwSelect(items, "补血精灵", selectedSpell, options, "130-1030");
  const note = element("output", "", recovery, { role: "status" });
  spell.onchange = () => {
    if (!current() || root.hidden) return;
    const exact = pinned.get(spell.value);
    const name = exact?.magic ?? spell.value;
    if (name && !spirits().some(i => i.magic === name && (!exact || exact.slot === i.slot))) {
      note.textContent = "装备已变化，未保存。请重新打开战斗动作。";
      spell.value = rules.spiritSlot ? "@slot:" + (rules.spiritSlot-1) : rules.spirit;
      return;
    }
    rules.spiritSlot = exact ? exact.slot + 1 : 0;
    set("spirit", name);
    note.textContent = "";
  };
  element("small", "按背包第 1–45 格顺序选药。补血只用确实能回血的普通药和肉，不看说明写法，复活先查复活药，再查装备格 1–5 的复活精灵，普通补气查气力回复或阿布的水。还会核对实际药效。", recovery);
  select(items, "petHeal", "战宠补血", [[0, "关闭"], [602, "水之滋润（群体）"], [573, "救援（单体）"]], 1590);
  element("small", "水之滋润回复我方全体。救援要求战宠体力高于 20%，会消耗战宠当前约一半体力补给单体。人宠可能同时补同一目标。", recovery);
  const near = element("div", "", recovery, { class: "sa-stw-grid" });
  toggle(near, "nearBattle", "临升级先补战宠", "130-1093");
  toggle(near, "nearRide", "临升级先补骑宠", "130-1368");
  number(recovery, "nearLevel", "距升级经验少于（点）", 9999999, "stw-nearLevel");
  element("small", "临升级优先照料受伤的战宠、骑宠，可越过下面的对象和血线。", recovery);

  if (!assist.settingsPages) stwHuntSettings(root, assist, () => current() && !root.hidden);

  const targets = stwGroup(root, "选择对象");
  const buttons = element("div", "", targets, { class: "sa-stw-grid" });
  for (const [name, title, id] of [["first", "首次施法", 1044], ["then", "通常施法", 1045],
    ["hpItem", "物品补血", 1054], ["hpSpirit", "精灵补血", 1053], ["petHeal", "战宠补血", 1055],
    ["reviveItem", "物品复活", 1062], ["reviveSpirit", "精灵复活", 1060]]) {
    const button = element("button", title, buttons, { type: "button", "data-stw": "130-" + id });
    const summary = element("small", "", buttons);
    const refresh = () => {
      summary.textContent = stwSummary(rules.targets[name]);
      button.title = title + " · " + summary.textContent;
      for (const input of root.querySelectorAll?.('[data-limit="' + name + '"]') ?? [])
        input.value = String(rules.targets[name]?.[input.dataset.stat] ?? 50);
    };
    refresh();
    button.onclick = () => {
      if (!current() || root.hidden) return;
      const dialog = stwSubwindow(page, assist, button, 151, title + " · 选择对象");
      const editor = dialog.body;
      stwEditTarget(editor, name, rules.targets[name], assist, value => {
        if (!current() || !page.contains(editor)) return;
        if (value !== undefined) {
          assist.bypassStwPlan?.();
          rules.targets[name] = value;
          assist.savePolicy();
          refresh();
        }
        dialog.close();
      });
      dialog.show();
    };
  }

  if (root.querySelector && assist.tactics) {
    stwBattleSheet(root, rules, set, note);
  }
}

// #133: explicit, session-only permission. Never include a live capture
// request in a saved or borrowed plan.
function stwHuntMagic(a) {
  return (a.host.details?.()?.inventory?.items ?? []).filter(i =>
    i.slot >= 0 && i.slot < 9 && i.magicField !== 2 && i.magic && !i.magicDead &&
    i.magicFunc === "MAGIC_AttMagic" && [1,9].includes(i.magicTarget));
}
function stwHuntSkills(a) {
  const pets = a.host.details?.()?.pets;
  const pet = pets?.pets?.find(x => (x.slot ?? 0) === (pets.battle ?? 0));
  return (pet?.skills ?? []).filter(i => i.field !== 2 && i.id > 0 && [1,6,7].includes(i.target) &&
    ["PETSKILL_NormalAttack","PETSKILL_StatusChange","PETSKILL_Weaken","PETSKILL_Nocast",
      "PETSKILL_Barrier","PETSKILL_AttackMagic"].includes(i.func));
}

function stwHuntSettings(root, assist, current) {
  const box = stwGroup(root, "捕捉宠物设定 · 仅本次登录");
  const split = element("div", "", box, {class:"stw-catch"});
  const left = element("div", "", split, {class:"stw-catch-options"});
  const right = element("div", "", split, {class:"stw-catch-list"});
  const saved = assist.stwHunt ?? assist.stwHuntDraft;
  const lock = stwBox(left, "只抓名单中的宠物", saved?.lockNames ?? true, "133-1102");
  const names = element("textarea", "", element("label", "目标名单（每行一个全名）", right),
    { rows: 3, "aria-label": "抓宠名单", maxlength: 820, placeholder: "每行一个完整宠名，最多 20 个" });
  names.value = saved?.names.join("\n") ?? "";
  names.disabled = !lock.checked;
  const grid = left;
  const bySlot = stwSelect(grid, "捕捉顺序", !saved || saved.bySlot ? "slot" : "list",
    [["list","名单优先，同名按站位"],["slot","战场站位优先"]], "stw-huntOrder");
  bySlot.disabled = !lock.checked;
  const level = stwNumber(grid, "指定等级（0 不限）", saved?.level ?? 1, 999);
  level.setAttribute("data-stw", "133-1371");
  const minHP = stwNumber(grid, "最大耐力高于（0 不限）", saved?.minHP ?? 0, 999999);
  minHP.setAttribute("data-stw", "133-1103");
  const hp = stwNumber(grid, "削弱至（%）", saved?.hp ?? 50, 100);
  hp.setAttribute("data-stw", "133-1372");
  hp.min = 1;
  const magic = stwHuntMagic(assist).map(i=>({...i}));
  const skills = stwHuntSkills(assist).map(i=>({...i}));
  const selected = saved?.player === "spirit" ? "magic:" + saved.spell.slot : saved?.player ?? "soften";
  const selectedPet = saved?.pet === "skill" ? "skill:" + saved.skill : saved?.pet ?? "mercy";
  const choices = [["soften", "防御，等战宠削弱"], ["direct", "直接捕捉"], ["attack", "普攻削弱（可能击杀）"],
    ...magic.map(i=>["magic:"+i.slot, i.magic + " · 气 " + i.magicMp + "（可能击杀）"])];
  const petChoices = [["mercy", "手下留情"], ["guard", "防御"], ["skip", "待机"],
    ...skills.map(i=>["skill:"+i.id, i.name + "（可能击杀）"])];
  const missing = saved?.player === "spirit" && !magic.some(i => i.slot === saved.spell.slot && i.magic === saved.spell.name);
  if (missing) choices.push(["missing", saved.spell.name + "（未装备）"]);
  if (!petChoices.some(([key])=>key===selectedPet)) petChoices.push([selectedPet, "当前战宠没有此技能"]);
  const player = stwSelect(grid, "人物捕捉动作", missing ? "missing" : selected, choices, "stw-huntPlayer");
  const pet = stwSelect(grid, "战宠捕捉动作", selectedPet, petChoices, "133-1104");
  const miss = stwBox(grid, "没有目标就撤退", saved?.miss ?? true, "stw-huntMiss");
  const full = stwBox(grid, "宠物栏满就撤退", saved?.full ?? true, "stw-huntFull");
  const clearOthers = stwBox(left, "先清理不符合条件的野怪", saved?.clearOthers ?? false, "stw-clearOthers");
  const filter = stwGroup(right, "一级初筛 · 只看四维，不预测成长");
  const minima = element("div", "", filter, { class: "sa-stw-grid" });
  const limits = {};
  for (const [k, label] of [["hp","耐力"], ["atk","攻击"], ["def","防御"], ["agi","敏捷"]]) {
    const input = limits[k] = stwNumber(minima, "一级" + label + "至少", saved?.limits?.[k] ?? 0, 9999);
    input.setAttribute("data-stw", "133-" + k);
  }
  const links = element("div", "", filter, {class:"sa-assist-checks"});
  const stopFull = stwBox(links, "满宠停止遇敌", saved?.stopFull ?? true, "133-stop");
  const growth = element("button", "成长筛选…", links, {type:"button","data-stw":"133-growth"});
  const limitsHelp = element("details", "", filter);
  element("summary", "筛选条件", limitsHelp);
  element("small", "0 不限制。耐力看最大值，刚好达标就留。只筛本人自动抓到的名单一级宠，缺数据保留。先应用名单，再单独开启放宠。", limitsHelp);
  const buttons = element("div", "", right, { class: "stw-hunt-buttons" });
  const apply = element("button", "应用抓宠名单", buttons, { type: "button", "data-stw": "189-1016" });
  const stop = element("button", "停用名单", buttons, { type: "button" });
  const clear = element("button", "清空并停用", buttons, { type: "button", "data-stw": "133-1121" });
  const release = stwBox(right, "一级自动筛宠，任一不足立即放掉", false, "133-release");
  element("small", "放到地面 30 秒后消失。仅本次登录有效，修改条件即关闭。与背包放宠二选一。", right);
  const state = element("output", "", box, { role: "status" });
  const help = element("details", "", box);
  element("summary", "捕捉顺序、撤退与削弱说明", help);
  element("small", "仅自由野战及主控练级，禁逃时不启用。先按等级和最大耐力筛选，再按名单全名匹配。关闭名单可抓任意符合条件的宠物。", help);
  element("small", "高于血线才削弱，达到或低于就抓。想让战宠用指定技能，人物选防御。普攻和单体精灵可打死目标，组队、混乱或武器波及多人时跳过危险攻击。", help);
  element("small", "人物用单体精灵时，首只已到血线就抓。否则按剩余宠位轮换目标，轮到的已到线也直接抓。名单优先只轮换当前优先的同名目标。", help);
  element("small", "清怪限单人近战，由人物普攻，战宠不跟打。撤退可能离队，未勾选则按普通战斗。捕捉可能消耗专用道具，缺手下留情时直接尝试，每场最多 8 次。", help);
  let dirty = false;
  const report = () => {
    const h = assist.stwHunt, s = assist.careSession;
    const active = !!(s?.enabled.release && s.screen && s.hunt === h);
    if (active) s.filterBox = release;
    release.checked = active;
    release.disabled = !active && (dirty || !h?.lockNames || h.level !== 1 ||
      !Object.values(h.limits ?? {}).some(v => v > 0) || !!s?.enabled.release);
    state.textContent = h ? "已启用 · " + (h.lockNames === false ? "不限名称" : h.names.join("、")) +
      (h.bySlot || h.lockNames === false ? " · 站位优先" : " · 名单优先") + (h.level ? " Lv." + h.level : " 等级不限") + (h.minHP ? " 最大耐力 > " + h.minHP : "") :
      "未启用名单。应用或停用名单会关闭自动放宠。";
  };
  report();
  growth.onclick = () => {
    if (!current()) return;
    if (dirty) {
      state.textContent = "请先应用修改，避免丢失抓宠条件。";
      return;
    }
    assist.selectSettingsPage("care");
    assist.settingsPages.get("care").section.querySelector('[data-stw-section="筛选放宠"]')?.click();
  };
  release.onchange = () => {
    if (!current()) return;
    const h = assist.stwHunt, s = stwCareState(assist);
    if (release.checked && !release.disabled && !dirty && h?.lockNames && h.names.length &&
        h.level === 1 && Object.values(h.limits ?? {}).some(v => v > 0) && !s.enabled.release &&
        !s.pending && !assist.teamSession?.permit && assist.host.petDrop) {
      s.enabled.release = true;
      s.screen = { ...h.limits };
      s.filterBox = release;
      s.hunt = h;
      s.fight = null;
      s.catches = new Map();
      s.note = "一级筛宠已开启";
    } else if (!release.checked && s.screen) stwCareDisable(s, "release", "一级筛宠已关闭");
    report();
    if (!release.checked && !s.screen && (s.pending || assist.teamSession?.permit))
      state.textContent += " · 请先结束寄送或等待回执";
  };
  for (const el of [lock, names, bySlot, level, minHP, hp, player, pet, miss, full, clearOthers, stopFull, ...Object.values(limits)]) el.onchange = () => {
    if (!current()) return;
    names.disabled = !lock.checked;
    bySlot.disabled = !lock.checked;
    dirty = true;
    const s = assist.careSession;
    if (s?.enabled.release) stwCareDisable(s, "release", "抓宠条件已改，放宠关闭");
    report();
    state.textContent += " · 修改尚未应用";
  };
  stop.onclick = () => {
    if (!current()) return;
    stwSetHunt(assist, false);
    report();
  };
  clear.onclick = () => {
    if (!current()) return;
    names.value = "";
    lock.checked = true;
    names.disabled = bySlot.disabled = false;
    stop.onclick();
    assist.stwHuntDraft = null;
    for (const input of Object.values(limits)) input.value = "0";
    stopFull.checked = true;
  };
  apply.onclick = () => {
    if (!current()) return;
    const list = [...new Set(names.value.split("\n").map(s => s.trim()).filter(Boolean))];
    if (lock.checked && !list.length || list.length > 20 || list.some(s => s.length > 40) ||
        [level, minHP, hp].some(input => !input.value || !input.checkValidity())) {
      state.textContent = "未应用。锁名时请填 1–20 个宠名，等级 0–999，最大耐力门槛 0–999999，血线 1–100%。";
      return;
    }
    if (Object.values(limits).some(input => !input.value || !input.checkValidity())) {
      state.textContent = "未应用。一级筛宠下限请填写 0–9999 的整数。";
      return;
    }
    const spell = magic.find(i => player.value === "magic:" + i.slot);
    const skill = skills.find(i => pet.value === "skill:" + i.id);
    if ((!["attack","soften","direct"].includes(player.value) && (!spell ||
        !stwHuntMagic(assist).some(i => i.slot === spell.slot && i.magic === spell.magic))) ||
        (!["guard","skip","mercy"].includes(pet.value) && (!skill ||
        !stwHuntSkills(assist).some(i => i.id === skill.id && i.func === skill.func)))) {
      state.textContent = "未应用。精灵或战宠技能已变，请重新打开设置。";
      return;
    }
    if (skill && player.value !== "soften") {
      state.textContent = "未应用。指定战宠削弱时，人物请选择防御，避免同时攻击。";
      return;
    }
    dirty = false;
    assist.stwHuntDraft = { stopFull: stopFull.checked,
      limits: Object.fromEntries(Object.entries(limits).map(([k, input]) => [k, Number(input.value)])),
      names: list, bySlot: bySlot.value === "slot", lockNames: lock.checked, clearOthers: clearOthers.checked,
      level: Number(level.value), minHP: Number(minHP.value), hp: Number(hp.value),
      player: spell ? "spirit" : player.value, pet: skill ? "skill" : pet.value,
      ...(spell ? { spell: { name: spell.magic, slot: spell.slot } } : {}),
      ...(skill ? { skill: skill.id, skillFunc: skill.func } : {}), miss: miss.checked, full: full.checked };
    stwSetHunt(assist, true);
    names.value = list.join("\n");
    report();
  };
  return report;
}

// Inputs hold the draft until 确定. Read only controls in the chosen mode.
function stwEditTarget(editor, name, saved, assist, done) {
  const t = saved ?? stwSelection();
  const spell = name === "first" || name === "then";
  const heal = ["hpItem", "hpSpirit", "petHeal"].includes(name);
  const modes = [["allies", "我方与队友"], ["slots", "选择固定位置"]];
  if (spell) modes.unshift(["inherit", "沿用动作目标"], ["enemy", "敌人"]);
  const group = stwGroup(editor, "对象");
  const mode = stwSelect(group, "对象范围", !saved ? "inherit" : spell && t.enemy ? "enemy"
    : t.slots.length ? "slots" : "allies", modes, "151-1245");
  const thresholds = element("div", "", group, { class: "sa-stw-grid" });
  thresholds.hidden = !heal;
  const hp = stwNumber(thresholds, "人物低于 (%)", t.hp, 100);
  const petHP = stwNumber(thresholds, "宠物低于 (%)", t.petHP, 100);
  if (!heal && !spell) element("small", "只检查在场且已倒地的对象。", editor);

  const allies = element("div", "", editor, { class: "stw-151-allies" });
  const checks = element("div", "", allies, { class: "sa-assist-checks" });
  const self = stwBox(checks, "自己", t.self, "151-1266");
  const pet = stwBox(checks, "宠物", t.pet, "151-1267");
  const any = stwBox(checks, "我方任意", t.any, "151-1268");
  const team = stwBox(checks, "队友", t.team.length > 0, "151-1320");
  const list = stwGroup(allies, "队友");
  team.onchange = () => { list.hidden = !team.checked; };
  team.onchange();
  const members = Array.from({ length: 5 }, (_, i) => {
    const row = t.team[i];
    const line = element("div","",list,{class:"stw-151-member"});
    element("span", "队友" + (i + 1), line);
    const name = element("input", "", line, { placeholder: "姓名", maxlength: 24,
      "aria-label": "队友 " + (i + 1) + " 姓名", autocomplete: "off" });
    name.value = row?.name ?? "";
    const options = element("div", "", line, { class: "sa-assist-checks" });
    const player = stwBox(options, "人物", !!row?.player, "151-" + (1310 + 2 * i));
    const pet = stwBox(options, "宠物", !!row?.pet, "151-" + (1311 + 2 * i));
    return { name, player, pet };
  });
  const update = element("button", "更新名单", list, { type: "button", "data-stw": "151-1321" });
  element("small", "按顺序比对。战斗名是所填名字的前缀也会命中。", list);
  const roster = () => (assist.host.details?.()?.party ?? []).filter(p => p?.name).slice(0, 5);
  update.onclick = () => {
    const rows = roster();
    const old = members.map(m => ({ name: m.name.value.trim(), player: m.player.checked, pet: m.pet.checked }));
    members.forEach((m, i) => {
      const value = rows[i]?.name ?? "";
      const kept = value && old.find(row => row.name === value);
      m.name.value = value;
      m.player.checked = !!kept?.player;
      m.pet.checked = !!kept?.pet;
    });
  };

  const fixed = stwGroup(editor, "选择");
  const cells = element("div", "", fixed, { class: "stw-151-grid" });
  const slots = Array.from({ length: 20 }, (_, i) => {
    const label = (i < 5 ? "人物" : i < 10 ? "宠物" : "敌人") + "一二三四五六七八九十"[i < 10 ? i%5 : i-10];
    const input = stwBox(cells, label, t.slots.includes(i), "151-" + (1246 + i));
    input.title = "固定位置 " + i;
    return input;
  });
  element("small", "按绝对位置 0–19 选择。换边时敌我对调，位置不变。", fixed);
  const note = element("output", "", editor, { role: "status" });
  mode.onchange = () => {
    allies.hidden = mode.value !== "allies";
    fixed.hidden = mode.value !== "slots";
    note.textContent = "";
  };
  mode.onchange();
  const actions = element("div", "", editor, { class: "stw-subactions" });
  element("button", "确定", actions, { type: "button", "data-stw": "151-1" }).onclick = () => {
    if (mode.value === "inherit") return done(null);
    if (heal && [hp, petHP].some(input => !input.value || !input.checkValidity())) {
      note.textContent = "请填写 0 到 100 的整数。";
      return;
    }
    const value = { hp: Number(hp.value), petHP: Number(petHP.value), self: false, pet: false,
      any: false, enemy: mode.value === "enemy", slots: [], team: [] };
    if (mode.value === "slots") {
      value.slots = slots.flatMap((box, i) => box.checked ? [i] : []);
    } else if (mode.value === "allies") {
      value.self = self.checked;
      value.pet = pet.checked;
      value.any = any.checked;
      if (team.checked) {
        for (const m of members) {
          if (!m.player.checked && !m.pet.checked) continue;
          const name = m.name.value.trim();
          if (!name) { note.textContent = "已勾选的队友需要填写姓名。"; return; }
          value.team.push({ name, player: m.player.checked, pet: m.pet.checked });
        }
      }
    }
    if (!value.self && !value.pet && !value.any && !value.enemy && !value.slots.length && !value.team.length) {
      note.textContent = "请至少选择一个对象。";
      return;
    }
    done(value);
  };
  element("button", "取消", actions, { type: "button", "data-stw": "151-2" }).onclick = () => done();
  mode.focus();
}
