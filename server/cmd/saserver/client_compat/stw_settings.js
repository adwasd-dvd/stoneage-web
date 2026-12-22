// Bundled with assist.js. Each of the seven #130 entry points owns its own
// selection. Null on an action means "use the action page's target".
function stwSelection(hp = 50, petHP = 50) {
  return { self: true, pet: true, any: false, enemy: false, slots: [], team: [], hp, petHP };
}

export function stwDefaults() {
  return {
    enabled: false, mp: 20, mpItem: true, reviveItem: true, reviveSpirit: true,
    hpItem: true, hpSpirit: true, spirit: "", petHeal: 0, order: "default", names: [],
    lockEnabled: false, lockNames: [], fleeEnabled: false, fleeNames: [], fleeUnmounted: false,
    nearLevel: 2000, nearBattle: false, nearRide: false,
    firstCount: 0, firstLevel: 0, thenCount: 0, thenLevel: 0, petFirstCount: 0, petThenCount: 0,
    targets: {
      first: null, then: null, hpItem: stwSelection(60, 70), hpSpirit: stwSelection(),
      petHeal: stwSelection(), reviveItem: stwSelection(), reviveSpirit: stwSelection(),
    },
  };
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

function stwSummary(t) {
  if (!t) return "沿用行动页";
  if (t.enemy) return "敌人";
  if (t.slots.length) return "固定槽 " + t.slots.join("、");
  return [t.self && "自己", t.pet && "宠物", t.any && "我方任意",
    t.team.some(m => m.player || m.pet) && "队友"].filter(Boolean).join("、") || "未选对象";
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
  const number = (parent, name, label, max) => {
    const input = stwNumber(parent, label, rules[name], max);
    input.onchange = () => {
      if (input.value && input.checkValidity()) set(name, Number(input.value));
      input.value = String(rules[name]);
    };
  };
  toggle(root, "enabled", "启用 STW 回合规则", "stw-enabled");
  element("small", "战内只查背包前 15 格，可按规则消耗药品与气力。人物、战宠的具体行动在各自出招页设置。", root);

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
  element("small", "启用 STW 回合规则后，野外自动或快速战斗先用果豆，再用呼吸草，优先于撤退和补血。按前 15 格顺序自用，每类每小时最多尝试一次，占人物本回合。已有相应效果时跳过。", timed);
  assist.timedStatus = element("output", assist.timedSummary?.() ?? "", timed, { role: "status" });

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

  const retreat = stwGroup(root, "野外撤退");
  element("small", "普通自动和快速战斗在首动前检查。任务战、指定遇敌、抓宠和禁逃时不生效。组队撤退可能离队。", retreat);
  const lists = element("div", "", retreat, { class: "sa-stw-grid" });
  for (const [flag, key, title, id] of [
    ["lockEnabled", "lockNames", "锁定宠物", "189-1462"],
    ["fleeEnabled", "fleeNames", "指定逃跑", "189-1466"],
  ]) {
    const group = element("div", "", lists);
    toggle(group, flag, title, id);
    const label = title + "名单";
    const field = element("textarea", "", group, { rows: 3, "aria-label": label, placeholder: "每行一个完整名字" });
    field.value = stwRoster(rules[key]).join("\n");
    field.onchange = () => {
      const names = [...new Set(field.value.split("\n").map(s => s.trim()).filter(Boolean))];
      set(key, names);
      field.value = names.join("\n");
    };
  }
  element("small", "空名单无效。锁定名单中没有存活目标就撤退，本场找到过就算命中。指定逃跑每回合检查，遇到名单中的活敌就撤退。", retreat);
  toggle(retreat, "fleeUnmounted", "落马逃跑（开战时没骑也会撤退）", "189-1463");

  const recovery = stwGroup(root, "战斗补给");
  const items = element("div", "", recovery, { class: "sa-stw-grid" });
  for (const [name, label, id] of [["reviveItem", "物品复活", 1096], ["reviveSpirit", "精灵复活", 1095],
    ["hpItem", "物品补血", 1092], ["hpSpirit", "精灵补血", 1091], ["mpItem", "物品补气", 1097]]) {
    toggle(items, name, label, "130-" + id);
  }
  number(items, "mp", "气力低于（点）", 9999);
  const spirits = () => [...new Set((assist.host.details?.()?.inventory?.items ?? [])
    .filter(i => i.slot >= 0 && i.slot < 9 && i.magic && i.magicField !== 2 &&
      ["MAGIC_Recovery", "MAGIC_OtherRecovery"].includes(i.magicFunc)).map(i => i.magic))];
  const available = spirits();
  const options = [["", "未指定，不施放"], ...available.map(s => [s, s])];
  if (rules.spirit && !available.includes(rules.spirit)) options.push([rules.spirit, rules.spirit + "（未装备）"]);
  const spell = stwSelect(items, "补血精灵", rules.spirit, options, "130-1030");
  const note = element("output", "", recovery, { role: "status" });
  spell.onchange = () => {
    if (spell.value && !spirits().includes(spell.value)) {
      note.textContent = "装备已变化，未保存。请重新打开规则页。";
      spell.value = rules.spirit;
      return;
    }
    set("spirit", spell.value);
    note.textContent = "";
  };
  select(items, "petHeal", "战宠补血", [[0, "关闭"], [602, "水之滋润（群体）"], [573, "救援（单体）"]], 1590);
  element("small", "水之滋润回复我方全体。救援要求战宠体力高于 20%，会消耗战宠当前约一半体力补给单体。人宠可能同时补同一目标。", recovery);
  const near = element("div", "", recovery, { class: "sa-stw-grid" });
  toggle(near, "nearBattle", "临升级先补战宠", "130-1093");
  toggle(near, "nearRide", "临升级先补骑宠", "130-1368");
  number(recovery, "nearLevel", "距升级经验少于（点）", 9999999);
  element("small", "临升级优先照料受伤的战宠、骑宠，可越过下面的对象和血线。", recovery);

  const targets = stwGroup(root, "选择对象");
  const buttons = element("div", "", targets, { class: "sa-stw-grid" });
  for (const [name, title, id] of [["first", "首次施法", 1044], ["then", "通常施法", 1045],
    ["hpItem", "物品补血", 1054], ["hpSpirit", "精灵补血", 1053], ["petHeal", "战宠补血", 1055],
    ["reviveItem", "物品复活", 1062], ["reviveSpirit", "精灵复活", 1060]]) {
    const button = element("button", title, buttons, { type: "button", "data-stw": "130-" + id });
    const summary = element("small", "", buttons);
    const refresh = () => { summary.textContent = stwSummary(rules.targets[name]); };
    refresh();
    button.onclick = () => {
      if (!current() || root.hidden) return;
      root.hidden = true;
      const editor = stwGroup(page, title + " · 选择对象");
      stwEditTarget(editor, name, rules.targets[name], assist, value => {
        if (!current() || !page.contains(editor)) return;
        if (value !== undefined) {
          assist.bypassStwPlan?.();
          rules.targets[name] = value;
          assist.savePolicy();
          refresh();
        }
        editor.remove();
        root.hidden = false;
        button.focus();
      });
    };
  }

  const attack = stwGroup(root, "普通攻击");
  const order = stwSelect(attack, "选敌顺序", rules.order,
    [["default", "先按名单，再按默认位置"], ["reverse", "位置从下往上"], ["high", "等级从高到低"], ["low", "等级从低到高"]], "189-1018");
  const names = element("textarea", "", element("label", "指定攻击名单，每行一个完整名字，最多 20 个", attack), { rows: 3 });
  names.value = rules.names.join("\n");
  names.disabled = rules.order !== "default";
  order.onchange = () => {
    set("order", order.value);
    names.disabled = order.value !== "default";
  };
  names.onchange = () => {
    set("names", [...new Set(names.value.split("\n").map(s => s.trim()).filter(Boolean))].slice(0, 20));
    names.value = rules.names.join("\n");
  };
}

// Inputs hold the draft until 确定. Read only controls in the chosen mode.
function stwEditTarget(editor, name, saved, assist, done) {
  const t = saved ?? stwSelection();
  const spell = name === "first" || name === "then";
  const heal = ["hpItem", "hpSpirit", "petHeal"].includes(name);
  const modes = [["allies", "我方与队友"], ["slots", "选择固定位置"]];
  if (spell) modes.unshift(["inherit", "沿用人物出招页"], ["enemy", "敌人"]);
  const mode = stwSelect(editor, "对象范围", !saved ? "inherit" : spell && t.enemy ? "enemy"
    : t.slots.length ? "slots" : "allies", modes, "151-1245");
  const thresholds = element("div", "", editor, { class: "sa-stw-grid" });
  thresholds.hidden = !heal;
  const hp = stwNumber(thresholds, "人物低于 (%)", t.hp, 100);
  const petHP = stwNumber(thresholds, "宠物低于 (%)", t.petHP, 100);
  if (!heal && !spell) element("small", "只检查在场且已倒地的对象。", editor);

  const allies = element("div", "", editor, { class: "sa-assist-page" });
  const checks = element("div", "", allies, { class: "sa-assist-checks" });
  const self = stwBox(checks, "自己", t.self, "151-1266");
  const pet = stwBox(checks, "宠物", t.pet, "151-1267");
  const any = stwBox(checks, "我方任意", t.any, "151-1268");
  const team = stwBox(checks, "队友", t.team.length > 0, "151-1320");
  const list = element("div", "", allies, { class: "sa-stw-grid" });
  team.onchange = () => { list.hidden = !team.checked; };
  team.onchange();
  const members = Array.from({ length: 5 }, (_, i) => {
    const row = t.team[i];
    const name = element("input", "", list, { placeholder: "队友 " + (i + 1), maxlength: 24,
      "aria-label": "队友 " + (i + 1) + " 姓名", autocomplete: "off" });
    name.value = row?.name ?? "";
    const options = element("div", "", list, { class: "sa-assist-checks" });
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

  const fixed = element("div", "", editor, { class: "sa-assist-page" });
  element("small", "绝对位置 0–19，换边仍选原位，可能选到对手。按位置从小到大检查。", fixed);
  const cells = element("div", "", fixed, { class: "sa-stw-grid" });
  const slots = Array.from({ length: 20 }, (_, i) =>
    stwBox(cells, i + (i % 10 < 5 ? " · 人物位" : " · 宠物位"), t.slots.includes(i), "151-" + (1246 + i)));
  const note = element("output", "", editor, { role: "status" });
  mode.onchange = () => {
    allies.hidden = mode.value !== "allies";
    fixed.hidden = mode.value !== "slots";
    note.textContent = "";
  };
  mode.onchange();
  const actions = element("div", "", editor, { class: "sa-assist-checks" });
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
