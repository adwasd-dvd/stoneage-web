import { ScriptHelp } from "./assist_help.js";

const labels = { train: "练级", capture: "抓宠", route: "路线" };
const initial = {
  mode: "train", hp: 30, name: "", level: 1, captureHp: 45,
  destination: null,
  points: [],
  route: "# walkpos X Y\n# waitmap 楼层号\nencounter 1\nwaitbattle\nend",
};
const recoveryKinds = [["fieldSpiritKey", "恢复精灵"], ["fieldHPKey", "补血道具"], ["fieldMPKey", "回气道具"]];

export function recoveryChoices(items, key) {
  const choices = new Map();
  for (const item of items) {
    const id = item[key];
    if (!id || choices.has(id)) continue;
    const label = key === "fieldSpiritKey"
      ? [item.magic, item.name, `耗气 ${item.magicMp ?? 0}`, item.magicMemo]
      : [item.name, item.memo];
    const spirit = key === "fieldSpiritKey";
    choices.set(id, { key: id, itemID: item.id, name: spirit ? item.magic : item.name,
      memo: (spirit ? item.magicMemo : item.memo) ?? "", label: label.filter(Boolean).join(" · ") + ` (#${item.id})` });
  }
  return [...choices.values()];
}

// A search narrows the list only. Exact selectors use the same name and
// description fields as bindRecoveryChoices, including the magic on gear.
export function matchesSupply(choice, query) {
  if (!query.trim()) return true;
  return query.split("|").some(part => {
    const text = part.trim();
    if (!text) return false;
    // Only an explicit ? enables substring search within specific fields.
    // Keep #123 as a label search for an item number.
    const partial = /^(?:(\d+)@)?\?([^#]*)(?:#(.*))?$/u.exec(text);
    if (partial) {
      const [, id, name, memo = ""] = partial;
      return !!(name || memo) && (!id || Number(id) === choice.itemID) &&
        (choice.name ?? "").includes(name) && choice.memo.includes(memo);
    }
    const exact = /^(?:(\d+)@)?([^@#]+)(?:#(.*))?$/u.exec(text);
    if (exact && (exact[1] || exact[3] !== undefined)) {
      return (!exact[1] || Number(exact[1]) === choice.itemID) &&
        exact[2] === choice.name && (exact[3] === undefined || exact[3] === choice.memo);
    }
    const label = choice.label.toLowerCase();
    return text.toLowerCase().split(/\s+/u).every(word => label.includes(word));
  });
}

// Older clients read this same record. Leave restricted channels off
// for them and restore their opt-in only on clients that enforce filters.
export function storedRecoveryPolicy(policy) {
  const saved = { ...policy };
  if (Object.hasOwn(policy, "stwField")) saved.stwField = true;
  if (policy.stw) {
    saved.stw = {...policy.stw, enabled:true};
    saved.stwVersion = 3;
  }
  saved.cappedMedicine = !!(policy.medicine && policy.limitMedicineHP);
  saved.limitedMedicine = !!(policy.medicine && !saved.cappedMedicine && (policy.fieldHPKey || policy.fieldMPKey));
  saved.limitedSpirits = !!(policy.spirits && policy.fieldSpiritKey);
  if (saved.cappedMedicine || saved.limitedMedicine) saved.medicine = false;
  if (saved.limitedSpirits) saved.spirits = false;
  return saved;
}

export function restoreRecoveryPolicy(saved) {
  if (!saved) return {};
  if (saved.limitedMedicine && (saved.fieldHPKey || saved.fieldMPKey)) saved.medicine = true;
  if (saved.limitedSpirits && saved.fieldSpiritKey) saved.spirits = true;
  if (saved.cappedMedicine && saved.limitMedicineHP) saved.medicine = true;
  delete saved.cappedMedicine;
  delete saved.limitedMedicine;
  delete saved.limitedSpirits;
  return saved;
}

const defaultPolicy = { stwField: true, stwMP: 30, reduce: true, stationary: true, protectPoint: false, recovery: false, autoFlee: false, medicine: true, spirits: true, waterBreath: false,
  limitMedicineHP: false, medicineHP: 40, petMedicineHP: 40, healHP: 65, petHP: 70, separateRideHP: false, rideHP: 70, keepMP: 25, pauseEncounterHP: 0, resumeEncounterHP: 85, combatLog: true,
  petSwap: false, petSwapHP: 30, petSwapLoyalty: 60, petSwapDown: true, petSwapRide: false };
const battleModes = { manual: "手动战斗", auto: "自动战斗", quick: "快速战斗" };
const actionLabels = {
  attack: "攻击", counter: "反击", heal: "治疗", revive: "复活", magic: "施法", item: "使用道具",
  capture: "捕捉", guard: "防御", poison: "中毒", regen: "持续效果", charge: "蓄力",
  petin: "收回战宠", petout: "派出战宠", escape: "撤退", leave: "离场", flee: "离场", stun: "无法行动",
};

export function quickBattleAction(event, before, roster, actualTarget = event.target) {
  const actor = before.get(event.actor) ?? roster.get(event.actor);
  const selfEffect = ["poison", "regen"].includes(event.kind);
  if (selfEffect) actualTarget = event.actor;
  if (["guard", "charge", "stun", "escape", "leave", "flee", "disobey"].includes(event.kind)) actualTarget = undefined;
  const target = roster.get(actualTarget) ?? before.get(actualTarget);
  const source = actor?.name || "场上效果";
  const label = event.skill || (event.combo ? "合击" : actionLabels[event.kind]) || "行动";
  const effects = [];
  const changed = (slot) => {
    const old = before.get(slot), current = roster.get(slot);
    if (!old || !current || old.hp === current.hp) return;
    const delta = current.hp - old.hp;
    effects.push(`${current.name} ${delta > 0 ? "+" : "−"}${Math.abs(delta)} HP`);
    if (current.hp === 0) effects.push("倒下");
  };
  for (const slot of new Set([actualTarget, event.actor])) changed(slot);
  if (event.kind === "poison" && event.mpDamage > 0) effects.push(`${source} −${event.mpDamage} 气力`);
  const previousTarget = before.get(actualTarget), nextTarget = roster.get(actualTarget);
  if (nextTarget?.rideName && previousTarget && previousTarget.rideHp !== nextTarget.rideHp) {
    const delta = nextTarget.rideHp - previousTarget.rideHp;
    if (delta) effects.push(`${nextTarget.rideName} ${delta > 0 ? "+" : "−"}${Math.abs(delta)} HP`);
  }
  if (event.kind === "capture" || event.kind === "escape") effects.push(event.ok ? "成功" : "失败");
  else if (event.result === "dodge" || event.result === "miss") effects.push("未命中");
  else if (event.result === "reflect") effects.push("反射");
  else if (event.result === "fail") effects.push("失败");
  const redirected = event.result === "reflect" || event.result === "trap";
  const affected = redirected ? actor : target;
  if (event.fly > 0 && affected) effects.push(`${affected.name} 被击飞`);
  const targetLabel = target && (actualTarget !== event.actor || !selfEffect) ? ` → ${target.name}` : "";
  return { actor: event.actor, target: selfEffect || redirected ? event.actor : target?.slot, text: [
    `${source} · ${label}${targetLabel}`, ...effects,
  ].join(" · ") };
}
const instructions = {
  walkpos: ["walk", 2, 4095], chmap: ["exit", 2, 4095],
  waitmap: ["floor", 1, 65535], waitpos: ["position", 2, 4095],
  encounter: ["hunt", 1, 100], waitbattle: ["battle", 0, 0], end: ["stop", 0, 0],
};
const aliases = {
  "走到": "walkpos", "等待地图": "waitmap", "遇敌": "encounter", "等待战斗": "waitbattle", "停止": "end", "丢弃道具": "dropitem",
  "movement.walk_to": "walkpos", "movement.take_exit": "chmap", "movement.wait_map": "waitmap",
  "movement.wait_position": "waitpos", "combat.encounter_rounds": "encounter", "combat.wait_end": "waitbattle", "flow.finish": "end",
};

export function parseRoute(source) {
  const steps = [];
  for (const [index, original] of source.split(/\r?\n/).entries()) {
    const line = index + 1;
    const [code, ...comment] = original.split("#");
    const text = code.trim();
    if (!text) continue;
    const [word, ...args] = text.split(/[\s,]+/);
    const name = Object.hasOwn(aliases, word) ? aliases[word] : word.toLowerCase();
    if (name === "dropitem") {
      // dropitem 名称[|名称…]（别名 丢弃道具）：把道具栏里名字与其中一个名称完全相同的道具整格丢掉，
      // 不做部分匹配（「石」不会丢「石斧」）。与面板共用丢弃队列，不再确认；队列被停止或服务端不接受时脚本报失败。
      const names = text.slice(word.length).trim().split("|").map((part) => part.trim()).filter(Boolean);
      if (!names.length || names.some((part) => /[\s,]/.test(part))) throw new Error(`第 ${line} 行：「${name}」参数有误`);
      steps.push({ op: "drop", args: [], names, line, text });
      continue;
    }
    const spec = Object.hasOwn(instructions, name) && instructions[name];
    if (!spec) throw new Error(`第 ${line} 行：未知指令「${name}」`);
    const [op, count, max] = spec;
    if (args.length !== count || args.some((value) => !/^\d+$/.test(value) || Number(value) > max) ||
        op === "hunt" && Number(args[0]) === 0) {
      throw new Error(`第 ${line} 行：「${name}」参数有误`);
    }
    const step = { op, args: args.map(Number), line, text };
    // A point picked on the map page carries its map: "walkpos X Y # 地图 N 名称" (#670).
    const floor = ["walk", "exit", "position"].includes(op) && /^\s*地图\s+(\d+)\s*(.*)$/.exec(comment.join("#"));
    if (floor) Object.assign(step, { floor: Number(floor[1]), floorName: floor[2].replace(pointMark, "").trim() });
    steps.push(step);
  }
  if (!steps.length || steps.length > 50) throw new Error("请输入 1 至 50 条路线指令");
  return steps;
}

// routeFingerprint identifies a route by what its steps do (instruction,
// arguments and map), so a checkpoint is never resumed on a route whose
// steps were rewritten under the same ID (#659). FNV-1a, 32 bits.
export function routeFingerprint(steps) {
  const text = steps.map((step) => [step.op, ...step.args, ...(step.names ? [JSON.stringify(step.names)] : []), step.floor ?? ""].join(" ")).join("\n");
  let hash = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) {
    hash ^= text.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193) >>> 0;
  }
  return `${steps.length}:${hash.toString(16).padStart(8, "0")}`;
}

// floorLabel names a floor for the player: the current map's name, a map
// the client has visited, the name saved with the point, or its number.
export function floorLabel(field, floor, saved = "") {
  if (floor === field?.floor && field.floorName) return field.floorName;
  try { field?.loadMeta?.(); } catch { /* the visited-map list is optional */ }
  return field?.meta?.get?.(floor)?.name || saved || `地图 ${floor}`;
}

// routeFloorProblem checks the points a route reaches from its starting line
// before any map change: a point saved on another map is a mismatch; an old
// point without its map is unknown when it cannot be reached here (#670).
export function routeFloorProblem(steps, field, { cursor = 0, local = false } = {}) {
  for (const step of steps.slice(cursor)) {
    if (step.op === "floor" || step.op === "stop") return null; // lines after end never run
    if (!["walk", "exit", "position"].includes(step.op)) continue;
    if (step.floor !== undefined) {
      if (step.floor !== field.floor) {
        return { kind: "mismatch", step, message: `选点在 ${floorLabel(field, step.floor, step.floorName)}（当前在 ${floorLabel(field, field.floor)}）` };
      }
    } else if (local) {
      const [x, y] = step.args;
      if (!(step.op === "walk" ? field.plainWalkable(x, y) : field.canEnter(x, y))) {
        return { kind: "unknown", step, message: `选点 (${x}, ${y}) 没有记录地图，在当前地图 ${floorLabel(field, field.floor)} 走不到，可能在别的地图` };
      }
      // Only the first old point can be checked here.
      local = false;
    }
    if (step.op === "exit") return null;
  }
  return null;
}

// A map-page point carries its own id at the end of the line's comment
// ("选点:<id>"), and the profile's points record the ids the map page
// issued. A line is a map-page point only by that id, never by its text, so
// a hand-written line with the same words is never taken for one.
const pointMark = /\s*选点:([0-9a-z]+)\s*$/;

export function routePointID(line) {
  const comment = line.split("#").slice(1).join("#");
  return pointMark.exec(comment)?.[1] ?? "";
}

export function newPointID(points = []) {
  let id;
  do id = (Date.now() % 1679616).toString(36) + Math.floor(Math.random() * 1296).toString(36);
  while (points.includes(id));
  return id;
}

// mapPointLines lists the line numbers of the route's map-page points.
export function mapPointLines(route, points = []) {
  const issued = new Set(points);
  const found = new Set();
  route.split(/\r?\n/).forEach((line, index) => {
    const id = routePointID(line);
    if (id && issued.has(id)) {
      issued.delete(id); // a pasted copy of the same id stays hand-written
      found.add(index + 1);
    }
  });
  return found;
}

// livePoints keeps only the ids still present in the route, so a point the
// player deleted by hand is forgotten.
export function livePoints(route, points = []) {
  const present = new Set(route.split(/\r?\n/).map(routePointID).filter(Boolean));
  return points.filter((id) => present.has(id));
}

// clearRoutePoints removes the map-page points from a route and keeps every
// other line, hand-written lines and comments included.
export function clearRoutePoints(route, points = []) {
  const marked = mapPointLines(route, points);
  const kept = route.split(/\r?\n/).filter((_, index) => !marked.has(index + 1));
  return kept.some((line) => line.trim()) ? kept.join("\n") : initial.route;
}

const chainLabels = { ready: "已满足", supplied: "由前段提供", missing: "还缺条件" };

// scriptContractView turns a catalog entry's contract (#540) into what the
// panel shows: the status, the needs, consumes and produces, the items still
// missing (highlighted), and for a stitched or imported composite each part
// in run order with whether it is ready.
export function scriptContractView(entry) {
  if (!entry?.contract) return null;
  const confirmed = entry.contract.endsWith("已确认");
  const sections = [["需要", entry.needs], ["消耗", entry.consumes], ["产出", entry.produces]]
    .filter(([, items]) => items?.length)
    .map(([label, items]) => ({ label, items }));
  const chain = (entry.chain ?? []).map((step, index) => ({
    ...step,
    index: index + 1,
    label: chainLabels[step.state] ?? step.state,
  }));
  return {
    status: confirmed ? "confirmed" : "pending",
    statusText: confirmed ? "契约已确认（实测相符）" : "契约待确认（尚未实测确认）",
    sections,
    missing: entry.missing ?? [],
    chain,
    ready: chain.filter((step) => step.state !== "missing").length,
  };
}

// scriptGapView turns the gaps of a catalog entry or a paused task (#636)
// into what the panel shows: each missing thing with how many are needed
// and held and where to get it (the server's shared remedy planner), the
// fill order when the resupply script can buy all of it, and whether the
// entry may start anyway.
export function scriptGapView(entry) {
  const gaps = (entry?.gaps ?? []).map((gap) => ({
    ...gap,
    count: ["item", "bag", "pet_slot"].includes(gap.kind) && gap.need > 0 ? `需要 ${gap.need}，现有 ${gap.have ?? 0}` : "",
    source: gap.buyable ? "可自动补齐" : gap.kind === "item" ? "需自行获取" : "",
  }));
  const fill = entry?.fillItems?.length
    ? { items: entry.fillItems, gold: entry.fillGold ?? 0, order: entry.fillOrder ?? [] }
    : null;
  return { gaps, fill, startAnyway: !!entry?.startAnyway };
}

// fillPrompt asks for the fill order's purchases and gold limit before
// anything is bought.
export function fillPrompt(fill, then) {
  return `先按原生商店报价购买：${fill.order.join("、")}，合计最多 ${fill.gold} 石币。允许自动支付？\n买齐后${then}。`;
}

function element(tag, text, parent, attributes = {}) {
  const node = document.createElement(tag);
  node.textContent = text;
  for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
  parent.append(node);
  return node;
}

// STW 189-1014 / 189-1020. The host owns the preference for the next fight.
export function mountStwBattle(parent, host) {
  const boxes = new Map();
  function sync() {
    const current = host.getBattleMode?.() ?? "manual";
    for (const [mode, box] of boxes) {
      box.checked = current === mode;
      box.disabled = !host.setBattleMode;
    }
    return current;
  }
  for (const mode of ["auto", "quick"]) {
    const row = element("label", "", parent, { class: "sa-assist-check" });
    const box = element("input", "", row, { type: "checkbox", autocomplete: "off", "data-stw": mode === "auto" ? "189-1014" : "189-1020" });
    element("span", battleModes[mode], row);
    boxes.set(mode, box);
    box.onchange = () => {
      host.setBattleMode(box.checked ? mode : "manual");
      sync();
    };
  }
  sync();
  return sync;
}

// Keep the form across catalog refreshes. Recheck its roster before sending.
function rosterKey({ status, pets }) {
  return JSON.stringify([status?.name, status?.level, pets?.ride,
    (pets?.pets ?? []).map(p => [p.slot, p.sprite, p.name, p.freeName, p.level, p.trans])]);
}

export function trainingEditor(details) {
  const root = document.createElement("fieldset");
  element("legend", "自选练级目标", root);
  element("div", "勾选任意组合，按当前等级开始。宠物按等级从低到高轮换出战。", root);
  const subjects = [];
  const add = (index, name, level) => {
    const row = element("div", "", root);
    const label = element("label", "", row);
    const box = element("input", "", label, { type: "checkbox" });
    element("span", name + " Lv." + level + " → ", label);
    const target = element("input", "", row, { type: "number", min: 1, max: 140, step: 1, "aria-label": name + "目标等级" });
    target.style.width = "5em";
    box.disabled = level >= 140;
    box.checked = index === 0 && !box.disabled;
    target.value = index ? Math.min(140, level + 10) : 140;
    target.disabled = !box.checked;
    box.onchange = () => { target.disabled = !box.checked; refresh(); };
    subjects.push({ index, level, box, target });
  };
  add(0, "人物", details.status?.level ?? 0);
  for (const p of details.pets?.pets ?? []) add(p.slot + 1, "宠物 " + (p.slot + 1) + " · " + (p.freeName || p.name), p.level);
  const stats = element("div", "", root);
  const mode = element("select", "", stats, { "aria-label": "人物升级加点" });
  for (const [value, title] of [["", "手动加点"], ["0,1,0,1", "攻敏"], ["1,1,0,0", "体攻"], ["1,1,1,1", "均衡"], ["custom", "自定比例"]]) {
    element("option", title, mode, { value });
  }
  const ratios = element("div", "", stats);
  const fields = ["体", "腕", "耐", "敏"].map(name => {
    const field = element("input", "", element("label", name, ratios), { type: "number", min: 0, max: 100, step: 1, value: 1 });
    field.style.width = "4em";
    return field;
  });
  const label = element("label", "", stats);
  const saved = element("input", "", label, { type: "checkbox" });
  element("span", "同时分配已有点数（另行确认）", label);
  const refresh = () => {
    stats.hidden = !subjects[0].box.checked;
    ratios.hidden = mode.value !== "custom";
    label.hidden = !mode.value;
    if (stats.hidden || label.hidden) saved.checked = false;
  };
  mode.onchange = refresh;
  refresh();
  const key = rosterKey(details);
  return { key, root, read(current) {
    if (rosterKey(current) !== key) throw new Error("等级或宠物已变化，请重新选择目标");
    const trainGoals = Array(6).fill(0);
    for (const { index, level, box, target } of subjects) {
      if (!box.checked) continue;
      const n = Number(target.value);
      if (!Number.isInteger(n) || n <= level || n > 140) throw new Error("目标等级须高于当前等级且不超过 140");
      trainGoals[index] = n;
    }
    if (!trainGoals.some(Boolean)) throw new Error("请勾选人物或至少一只宠物");
    const cmd = { trainGoals };
    if (trainGoals[0] && mode.value) {
      const weights = mode.value === "custom" ? fields.map(f => Number(f.value)) : mode.value.split(",").map(Number);
      if (weights.some(n => !Number.isInteger(n) || n < 0 || n > 100) || !weights.some(Boolean)) throw new Error("请输入至少一个正权重，范围 0 至 100");
      cmd.trainStats = weights;
      const points = current.status?.points ?? 0;
      if (saved.checked && points > 0) {
        if (!confirm("确认同时分配现有 " + points + " 点？体腕耐敏比例为 " + weights.join("∶") + "，不能撤销。")) return null;
        cmd.trainSaved = points;
      }
    }
    return cmd;
  }};
}

// #2709. Early field recovery is a choice for one training start. It applies
// only while field recovery may use medicine or spirits and no pause line is
// set. The key covers every setting that decides what may be consumed, so a
// changed setting needs a fresh choice. An empty key means not applicable.
export function earlyRecoveryKey(p) {
  if (!p?.recovery || !(p.medicine || p.spirits) || p.pauseEncounterHP > 0) return "";
  return JSON.stringify(["medicine", "spirits", "limitMedicineHP", "medicineHP", "petMedicineHP", "fieldHPKey", "fieldMPKey",
    "fieldSpiritKey", "healHP", "petHP", "separateRideHP", "rideHP", "keepMP", "stwMP"].map(k => p[k] ?? null));
}

// Every AssistConfig carries a number that the server confirms once it has
// applied the settings. A new connection starts a new series.
const policyConfirmMs = 3000;
function policySeries() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, "0")).join("");
}

// The scripts of the server's training campaign, in all its lineups and zones.
const campaignScript = id => !!id?.startsWith("fishing-training-");
const trainingCampaign = entry => !!entry?.native && campaignScript(entry.id);

function earlyRecoveryChoice(id) {
  const root = document.createElement("div");
  root.className = "sa-early-recovery";
  const label = element("label", "", root, { class: "sa-assist-check" });
  const box = element("input", "", label, { type: "checkbox" });
  element("span", "本次允许提前恢复到 85%", label);
  element("small", "默认不勾。勾选后，人物或宠物体力不足 85% 时，即使没到补血线，也会使用恢复设置里允许的药品或精灵。" +
    "施法气力不足时，会提前喝指定气瓶。这些补给可能比平时更早用掉。\n" +
    "不勾也能开练，遇到设置冲突会停在原地并说明原因。只对这次开练有效，不包含诊费授权。", root);
  const note = element("small", "目录或设置已更新，刚才的勾选已取消。需要时请重新勾选。", root, { role: "status" });
  note.hidden = true;
  const early = { id, root, box, note, key: "", token: "", dropped: false };
  box.onchange = () => { early.dropped = false; note.hidden = true; };
  return early;
}

// The inventory starts after nine equipment slots. Use one-based labels
// for players and keep the original protocol slots for every request.
export function itemDisplayName(item, items) {
  const duplicate = items.some(other => other.slot !== item.slot && other.name === item.name);
  if (!duplicate) return item.name;
  const where = item.slot < 9 ? `装备 ${item.slot + 1}` : `背包 ${item.slot - 8}`;
  return `${item.name}（${where}）`;
}

function itemHint(item, action) {
  return [action, item.memo, item.params, item.magicMemo].filter(Boolean).join("\n");
}

// itemActionKind mirrors the item window's double click (items.ts click /
// useItem): an equipped item comes off, a bag equipment piece goes on, a
// usable item is used on the character or, for "self or pet" items, on a
// chosen target. Battle-only items, pet equipment (it needs a pet picked in
// the item window) and jigsaw pieces get no button.
function dropIdentity(item) {
  return JSON.stringify({ ...item, pile: 0 });
}

export function itemActionKind(item, status) {
  if (item.slot < 9) return "unequip";
  if (item.type >= 29 && item.type <= 37) return "";
  if (!status?.trans && item.level > (status?.level ?? 1)) return "";
  if (item.equip >= 0) return "equip";
  if (!item.usable || item.field === 1 || item.image >= 25150 && item.image <= 25240) return "";
  const target = item.target % 100;
  return target === 0 ? "use" : target === 1 ? "useOn" : "";
}

// Pet status squares on the 人物 tab (#623, owner layout 2026-12-11). The
// server keeps the native states: the battle pet (lssproto_KS), standby
// (lssproto_SPET, 待), rest (休), the ride pet (FAMILY_RidePet) and a pet
// away with mail. 战骑 is the battle pet that is also ridden.
const petStatusLabels = { battleRide: "战骑", battle: "战", ride: "骑", standby: "待", rest: "休", mail: "邮" };
const petStatusNames = { battleRide: "出战并乘骑", battle: "出战", ride: "乘骑", standby: "待命", rest: "休息", mail: "邮件中" };

export function petStatus(pet, pets) {
  if (pet.state === "mail") return "mail";
  const fights = pets?.battle === pet.slot, rides = pets?.ride === pet.slot;
  if (fights && rides) return "battleRide";
  if (fights) return "battle";
  if (rides) return "ride";
  return pet.state === "standby" ? "standby" : "rest";
}

// The server ranks zero-based pet slots. Never persist a pet name or
// silently convert a string or null from local storage into a slot.
function preferredSlots(order) {
  return Array.isArray(order) ? [...new Set(order.filter(slot => Number.isInteger(slot) && slot >= 0 && slot < 5))] : [];
}

function standbyLimits({ petSwapHP, petSwapLoyalty }) {
  return {
    hp: petSwapHP > 0 ? Math.min(100, petSwapHP + 20) : 50,
    loyalty: petSwapLoyalty > 0 ? Math.min(100, petSwapLoyalty + 10) : 0,
  };
}

export function standbyHint(pet, policy) {
  const { hp, loyalty } = standbyLimits(policy);
  if (!(pet.maxHp > 0)) return "等待体力数据";
  const missing = Math.ceil(hp * pet.maxHp / 100) - (pet.hp ?? 0);
  const gap = loyalty - (pet.loyalty ?? 0);
  const needs = [];
  if (missing > 0) needs.push(`体力差 ${missing}`);
  if (gap > 0) needs.push(`忠诚差 ${gap}`);
  return needs.join(" · ") || (loyalty ? "体力、忠诚达标" : "体力达标");
}

// petCycle is the order a click walks through, by what the other pets
// hold: with no battle and no ride pet a rideable pet goes 休 → 待 → 战 →
// 骑 → 战骑 → 休 and another 休 → 待 → 战 → 休; once another pet fights
// the rest go 休 → 待 → 骑 → 休 (休 → 待 → 休 when they cannot be ridden);
// once another pet is ridden 休 → 待 → 战 → 休; with both taken 休 → 待 → 休.
// A status this pet cannot take now (an egg, a fallen pet, no ride
// permission, four pets already waiting) is skipped.
export function petCycle(pet, pets) {
  const list = pets?.pets ?? [];
  const otherBattle = pets?.battle >= 0 && pets.battle !== pet.slot;
  const otherRide = pets?.ride >= 0 && pets.ride !== pet.slot;
  const rideable = pets?.ride === pet.slot || (pet.rideInfo ? pet.rideInfo === "ok" : !!pet.rideable && pet.loyalty >= 100);
  let cycle;
  if (otherBattle && otherRide) cycle = ["rest", "standby"];
  else if (otherBattle) cycle = rideable ? ["rest", "standby", "ride"] : ["rest", "standby"];
  else if (otherRide) cycle = ["rest", "standby", "battle"];
  else cycle = rideable ? ["rest", "standby", "battle", "ride", "battleRide"] : ["rest", "standby", "battle"];
  const egg = !!pet.egg;
  const waiting = list.filter((it) => it.slot !== pet.slot && it.state === "standby" &&
    it.slot !== pets?.battle && it.slot !== pets?.ride).length;
  return cycle.filter((status) => status === "rest" ||
    !egg && (status !== "standby" || waiting < 4) && (!status.startsWith("battle") || pet.hp > 0));
}

export function nextPetStatus(pet, pets) {
  const cycle = petCycle(pet, pets);
  const at = cycle.indexOf(petStatus(pet, pets));
  return cycle[(at + 1) % cycle.length];
}

// petTransition lists the native requests that take the pet from its
// status to the wanted one. The server refuses the ride pet as the battle
// pet (lssproto_KS), so 战骑 is reached by fighting first and mounting
// after (the kept "卡骑战" order); getting off comes first. A pet that
// loses the battle or ride role to this one is put on standby (待).
export function petTransition(pet, pets, wanted) {
  const from = petStatus(pet, pets);
  if (!wanted || wanted === from || from === "mail") return [];
  const slot = pet.slot;
  const wasBattle = from.startsWith("battle"), wasRide = from === "ride" || from === "battleRide";
  const wantBattle = wanted.startsWith("battle"), wantRide = wanted === "ride" || wanted === "battleRide";
  const steps = [];
  const displacedRide = wantRide && pets?.ride >= 0 && pets.ride !== slot ? pets.ride : -1;
  const displacedBattle = wantBattle && pets?.battle >= 0 && pets.battle !== slot ? pets.battle : -1;
  const dismount = wasRide && (!wantRide || wantBattle && !wasBattle);
  if (dismount || displacedRide >= 0) steps.push(["PetRide", -1]);
  if (wantBattle && !wasBattle) steps.push(["PetState", slot, "battle"]);
  else if (!wantBattle && wanted === "standby") steps.push(["PetState", slot, "standby"]);
  else if (!wantBattle && (wasBattle || from === "standby" || wanted === "rest")) steps.push(["PetState", slot, "rest"]);
  if (wantRide && (!wasRide || dismount)) steps.push(["PetRide", slot]);
  if (displacedBattle >= 0) steps.push(["PetState", displacedBattle, "standby"]);
  if (displacedRide >= 0 && displacedRide !== displacedBattle) steps.push(["PetState", displacedRide, "standby"]);
  return steps;
}

// catalogListed decides whether the panel lists a catalogue entry. An entry
// blocked only by gaps the panel can fill, or may start without, stays in
// the list; so does a script with progress (a quest taken, a campaign partly
// done), with why it is blocked and what it needs (#660).
export function catalogListed(entry, showUnavailable) {
  return (entry.native && (preparationLinks.has(entry.id) || entry.folder === "玛蕾菲雅 › 专训")) || !entry.reason || !!entry.progress || !!entry.fillItems?.length || !!entry.startAnyway || !!showUnavailable;
}

function levelWarning(entry) {
  return entry.gaps?.some((gap) => gap.kind === "level_low") || /等级|\d\s*级/.test(entry.reason);
}

// For supply orders the IDs lock the shopping list shown in the gold prompt.
function isSupplyOrder(id) {
  return /^quest:sot-C-9-buy-(?:hotel|katan|sa)$/.test(id) ||
    /^quest:sot-D-(?:(?:[1467]|10|12|13)-buy|12-buy-sa)$/.test(id) ||
    id === "native-village-supply" || id === "quest:mm-ford-supply" ||
    id.startsWith("experience-supply-");
}

function confirmsMaterials(entry) {
  return !!entry.materialIDs?.length && !isSupplyOrder(entry.id);
}

function preparationText(entry) {
  const { gaps } = scriptGapView(entry);
  const lines = gaps.map((g) => [g.name, g.count, g.remedy].filter(Boolean).join(" · "));
  if (!lines.length) lines.push(...(entry.missing ?? []));
  return [`「${scriptLabel(entry)}」`, entry.progress, entry.reason, ...lines].filter(Boolean).join("\n");
}

function confirmAttempt(entry) {
  if (entry.id === "native-dark-rebirth") {
    return confirm(preparationText(entry) + "\n启动后会先暂停，补齐条件才能出发。仍然启动？");
  }
  const names = (entry.gaps ?? []).map((gap) => gap.name).filter(Boolean).join("、");
  const warning = levelWarning(entry)
    ? `等级提醒：${entry.reason}\n可以先出发，游戏仍会检查任务条件。`
    : names ? `还缺：${names}。\n途中需要时会暂停并说明怎么补。` : entry.reason;
  if (entry.gaps?.some((g) => ["bag", "pet_slot"].includes(g.kind))) {
    return confirm(preparationText(entry) + "\n建议先整理空位。不会自动丢弃道具或宠物，途中可能需要暂停整理。仍然开始？");
  }
  return confirm(`「${entry.title}」\n${warning}\n仍然开始？`);
}

function scriptAvailability(entry) {
  if (gardenLinks.has(entry.id) && entry.progress && entry.reason) return { rank: 2, label: "查看准备条件" };
  if (!entry.reason) return { rank: 0, label: "可运行" };
  if (entry.fillItems?.length) return { rank: 1, label: "可先补齐" };
  if (entry.id === "native-dark-rebirth" && entry.startAnyway) return { rank: 1, label: "启动后先暂停补齐" };
  if (entry.startAnyway) return { rank: 1, label: levelWarning(entry) ? "等级不足，可尝试" : "可带缺项开始" };
  if (entry.native && entry.gaps?.length) return { rank: 2, label: "查看准备条件" };
  return { rank: 3, label: "暂不可运行" };
}

// Presentation only. The server's ID, eligibility, costs and progress remain authoritative.
const rebirthSteps = new Map([
  ["quest:adult-rite", ["成人仪式", "01 成人礼（成人仪式）", "成年礼"]],
  ["quest:elemental-caves", ["转生四洞", "02 四大精灵洞窟连做", "四洞 四大洞 四大洞穴 自动解四洞"]],
  ["quest:genou-cave", ["转生四洞", "玄黄洞窟（风洞）", "四大洞 风之竖琴 风之洞窟"]],
  ["quest:ruri-cave", ["转生四洞", "琉璃洞窟（地洞）", "四大洞 大地之羽 地之洞窟"]],
  ["quest:shinku-cave", ["转生四洞", "深红洞窟（火洞）", "四大洞 红洞 火之洞窟"]],
  ["quest:hekisei-cave", ["转生四洞", "碧青洞窟（水洞）", "四大洞 蓝洞 碧清 水之洞窟"]],
  ["native-dark-rebirth", ["漆黑洞穴", "03 漆黑洞穴连做 · 到精灵王", "黑洞 漆黑洞窟 人物转生 守护兽"]],
  ["quest:dark-cave-entry", ["漆黑洞穴", "漆黑洞窟 · 入洞", "黑洞"]],
  ["quest:dark-cave-maze", ["漆黑洞穴", "漆黑洞窟 · 迷宫", "黑洞"]],
  ["quest:dark-cave-upper", ["漆黑洞穴", "漆黑洞窟 · 深处", "黑洞"]],
  ["native-character-rebirth", ["精灵王", "已备好宠物 · 精灵王人物转生", "角色转生"]],
]);
// Navigation only. Never queue a second rebirth or bypass a confirmation.
const rebirthLinks = new Map([
  ["quest:adult-rite", [["完成后", "quest:elemental-caves"]]],
  ["quest:elemental-caves", [["前置", "quest:adult-rite"], ["完成后", "native-dark-rebirth"]]],
  ["native-dark-rebirth", [["前置", "quest:elemental-caves"], ["也可选", "native-character-rebirth"]]],
  ["native-character-rebirth", [["也可选", "native-dark-rebirth"]]],
]);

export function rebirthChoices(id, catalog) {
  return (rebirthLinks.get(id) || []).filter(([, target]) => catalog.some(e => e.id === target))
    .map(([role, target]) => ({ target, label: role + " · 查看" + rebirthSteps.get(target)[1] }));
}
// These are independent actions. Digging can yield the wrong quality.
const gardenLinks = new Map([
  ["quest:eden-radish-trade", { target: "quest:eden-white-radish", label: "查看挖白萝卜的条件" }],
  ["quest:eden-white-radish", { target: "quest:eden-radish-trade", label: "查看园丁兑换条件" }],
]);

// These are choices, never a queue. Trading the permit prevents its use for Water.
const permitSource = { target: "quest:forestry-permit", label: "查看采伐许可证办理条件" };
const poleSource = { target: "quest:hero-kamei-pole", label: "查看仙人钓竿制作条件" };
const heroReturn = { target: "quest:hero-island-campaign", label: "查看英雄岛连做进度" };
const preparationLinks = new Map([
  ["quest:jan-family", [
    { target: "marlon-jan", label: "查看马伦的红虎（交信后从吉德家步行出门，无需羽毛）" },
    { target: "quest:goaya-mail", label: "查看哥亚山送信（从哥亚山一层或卡鲁它那牧场出发需交回信，已在奇喀喀村可直接开始）" },
    { target: "quest:forestry-permit", label: "查看采伐许可证（交信后可从吉德家飞到乌鲁力村，另备加加羽毛）" }]],
  ["quest:dragon-return", [{ target: "quest:haro-herb", label: "查看塔姆塔姆的草药（龙洞领奖返加加后可步行前往）" }]],
  ["quest:haro-herb", [{ target: "quest:goaya", label: "查看哥亚山领宠（交药后可从小姑娘家飞往卡鲁它那，保留护身符）" }]],
  ["quest:ranch-blue", [{ target: "quest:goaya-mail", label: "查看哥亚山送信（仅从哥亚山一层出发需交回信，已在卡鲁它那村可直接步行）" },
    { target: "quest:jan-family", label: "查看强恩一族（交过回信，牧场领薪后无待兑证明，带介绍信和奇喀喀羽毛出发）" }]],
  ["quest:goaya-mail", [
    { target: "quest:goaya", label: "查看哥亚山领宠（另需宠位，领宠会交出一枚贝壳）" },
    { target: "quest:jan-family", label: "查看强恩一族（交回信后可从一层飞往奇喀喀村）" },
    { target: "quest:ranch-blue", label: "查看牧场打工（哥亚山交回信后可持羽毛飞卡鲁它那，再步行入场）" },
  ]],
  ["quest:goaya", [{ target: "quest:goaya-mail", label: "查看哥亚山送信（需随身带贝壳，不消耗）" }]],
  ["quest:hero-island-campaign", [permitSource, poleSource]],
  ["quest:hero-water-stone", [permitSource, heroReturn]],
  ["quest:hero-wind-stone", [poleSource, heroReturn]],
  ["quest:cedar-bracelet", [permitSource, { target: "quest:fooba-antidote", label: "查看逃走的呼拔拔（从加加出发需两张乌鲁力羽毛）" }]],
  ["quest:fooba-father", [
    { target: "quest:fooba-antidote", label: "查看呼拔拔制药（已有麻痹解药可直接送药，父亲只收一份）" },
    { target: "quest:marlon-flight", label: "查看马伦的红虎（从乌鲁力持羽毛飞奇喀喀）" }]],
  ["quest:fooba-antidote", [{ target: "quest:fooba-father", label: "查看送药给小孩的父亲（会用掉一份解药）" }]],
  ["quest:forestry-permit", [
    { target: "quest:hero-water-stone", label: "留证给英雄岛 · 查看涛之圣石" },
    { target: "quest:cedar-bracelet", label: "查看加加伐木换手环（会用掉许可证）" },
    heroReturn,
  ]],
  ["quest:hero-kamei-pole", [
    { target: "quest:hero-wind-stone", label: "查看岚之圣石与加美训练" },
    heroReturn,
  ]],
]);
const preparationHints = new Map([
  ["quest:forestry-permit", "可在强恩交信后持羽毛从吉德家飞往乌鲁力村，找樵夫巴尔办起，到加加村交介绍信领证。涛之圣石要交 30 级迪欧和许可证，准备去英雄岛请留证。"],
  ["quest:hero-kamei-pole", "白天带曼模竿和超级姆依到渔村（77,109）找钓竿专家。岚之圣石要交 33 级加美和仙人钓竿。"],
]);

function sotOrderStation(id) {
  return id?.startsWith("quest:sot-") && isSupplyOrder(id) ? id.split("-buy")[0] : "";
}

export function relatedScriptChoices(id, catalog, sixthRescue) {
  if (id.startsWith("quest:sot-")) {
    const station = sotOrderStation(id);
    const available = row => row.native && !referenceOnly(row);
    if (!catalog.some(row => row.id === id && available(row))) return [];
    if (station) {
      const step = catalog.find(row => row.id === station && available(row));
      return step ? [{ target: station, label: "查看本站 · " + scriptLabel(step) }] : [];
    }
    return catalog.filter(row => available(row) && sotOrderStation(row.id) === id).map(row => ({
      target: row.id, label: "查看可选补购 · " + (row.produces?.[0] || scriptLabel(row)),
    }));
  }
  const garden = gardenLinks.get(id);
  const choices = garden ? [garden] : preparationLinks.get(id);
  if (choices) return choices.filter(link => catalog.some(row => row.id === link.target && row.native));
  const links = rebirthChoices(id, catalog);
  const available = target => catalog.some(row => row.id === target && row.native && !referenceOnly(row));
  // Navigation only. Even reaching the king must never confirm a handover.
  if (available(id)) {
    if (["fishing-training-trio-140", "fishing-training-140", "fishing-training-pets-140"].includes(id) &&
        available("quest:adult-rite")) {
      links.push({ target: "quest:adult-rite", label: "练级后 · 查看成人礼，领仪玉前留 15 格" });
    }
    if (["quest:elemental-caves", "native-dark-rebirth", "native-character-rebirth"].includes(id)) {
      const target = ["quest:mm-bless-battle", "quest:mm-full-79", "quest:mm-claim", "shinzo-grandfather"].find(available);
      if (target) links.push({ target, label: "先转宠 · 查看 MM 进度，人物转生会回到 1 级" });
    }
  }
  if ((id === "native-dark-rebirth" || id === "native-character-rebirth") &&
      sixthRescue?.script === "quest:hero-island-rescue" && catalog.some(row => row.id === sixthRescue.script && row.native)) {
    links.push({ target: sixthRescue.script, label: sixthRescue.hint });
  }
  return links;
}

// An authorized material is not necessarily missing. Offer inspection only.
export function materialSourceChoices(chosen, catalog, related = []) {
  if (!chosen.native || !chosen.materialIDs?.length || referenceOnly(chosen) || isSupplyOrder(chosen.id)) return [];
  const seen = new Set([chosen.id, ...related.map(link => link.target)]);
  const links = [];
  for (const source of catalog) {
    if (!source.native || seen.has(source.id) || !source.products?.length || referenceOnly(source)) continue;
    const materials = source.products.filter(p => p.id > 0 && chosen.materialIDs.includes(p.id));
    if (!materials.length) continue;
    seen.add(source.id);
    const names = materials.map(p => p.name + "（#" + p.id + "）").join("、");
    links.push({ target: source.id, label: "查看" + names + "来源 · " + scriptLabel(source) });
  }
  return links;
}

const rebirthOrder = [...rebirthSteps.keys()];
const catalogGroups = ["转生", "任务", "MM", "交通", "抓宠", "素材", "练级", "料理合成", "养宠", "赚钱与补给", "其他", "旧版参考"];

// Group only known server IDs. A shortcut selects a target, never starts a
// script or supplies consent. A route is not a substitute for a missing quest.
const compassParts = ["quest:compass-guardians", "quest:compass-summit", "quest:compass-prize"];
// Original packs mostly supply walks. Native replacements can finish a whole
// quest or a single step, even when they share the same version folder.
const sotLines = [
  ["C", ["sot-c1-to-c2", "s2-3bb8e4bc7e27", "s2-3bb8e4bc7e27-p230", "sot-c3-to-c4", "sot-c4-to-c5", "s2-3bb8e4bc7e27-p570", "s2-a9c9f7b8e829", "sot-c5-to-c6", "sot-c6-to-c7", "sot-c7-to-c8", "sot-c8-to-c9", "sot-c9-via-katan", "sot-c9-via-sa", "sot-c9-to-c10", "sot-c10-to-c11", "sot-c11-to-c12", "s2-a9c9f7b8e829-p2342"]],
  ["D", ["sot-d0-to-d1", "sot-d1-to-d2", "sot-d2-to-d3", "sot-d3-via-sa", "sot-d4-to-katan", "s2-d920df65e05f-p771", "sot-d5-to-mine", "s2-43788513dec5", "sot-d6-via-sa", "sot-d7-to-d8", "s2-d920df65e05f-p1048", "sot-d8-to-d9", "s2-43788513dec5-p1015", "sot-d9-to-d10", "sot-d10-via-marina", "s2-43788513dec5-p1437", "sot-d10-to-guard", "sot-d11-return-to-guard", "sot-guard-to-d11", "sot-d11-to-d12", "sot-marina-to-d12", "sot-sa-to-d12", "sot-d12-to-marina", "sot-marina-to-prize"]]
].map(([line, routes]) => ({
  title: "萨岛环岛 SOT-" + line, aliases: "萨伊那斯 检查石", ordered: true, routes,
  walks: line === "C" ? [
    ["quest:sot-C-9", "sot-c9-via-katan", "萨岛环岛 SOT-C · 卡坦到第九站"],
    ["quest:sot-C-9", "sot-c9-via-sa", "萨岛环岛 SOT-C · 萨村到第九站"],
    ...["sot-c1-to-c2", "s2-3bb8e4bc7e27-p230", "sot-c3-to-c4", "sot-c4-to-c5", "sot-c5-to-c6", "sot-c6-to-c7", "sot-c7-to-c8", "sot-c8-to-c9", "sot-c9-to-c10", "sot-c10-to-c11", "sot-c11-to-c12"]
    .map((id, i) => ["quest:sot-C-" + (i + 2), id])] : [["quest:sot-D-1", "quest:sot-D-1-buy", "补购返程羽毛"], ["quest:sot-D-1", "sot-d0-to-d1"], ["quest:sot-D-2", "sot-d1-to-d2"], ["quest:sot-D-3", "sot-d2-to-d3"], ["quest:sot-D-4", "quest:sot-D-4-buy", "补购返程羽毛"], ["quest:sot-D-4", "sot-d3-via-sa"], ["quest:sot-D-5", "sot-d4-to-katan", "出井到卡坦"], ["quest:sot-D-5", "s2-d920df65e05f-p771", "卡坦村到第五站"], ["quest:sot-D-6", "quest:sot-D-6-buy", "补购返程羽毛"], ["quest:sot-D-6", "sot-d5-to-mine", "萨村到坑道"], ["quest:sot-D-6", "s2-43788513dec5", "坑道到第六站"], ["quest:sot-D-7", "quest:sot-D-7-buy", "补购返程羽毛"], ["quest:sot-D-7", "sot-d6-via-sa", "萨村到第七站"], ["quest:sot-D-8", "sot-d7-to-d8", "第七站到第八站"], ["quest:sot-D-9", "sot-d8-to-d9", "第八站到第九站"], ["quest:sot-D-10", "quest:sot-D-10-buy", "补购返程羽毛"], ["quest:sot-D-10", "sot-d9-to-d10", "第九站步行到第十站"], ["quest:sot-D-10", "sot-d10-via-marina", "渔村到第十站"], ["quest:sot-D-11", "sot-d10-to-guard", "第十站到查罕关前"], ["quest:sot-D-11", "sot-d11-return-to-guard", "渔村重返查罕关前"], ["quest:sot-D-11", "sot-guard-to-d11", "查罕关后到第十一站"],
      ["quest:sot-D-12", "quest:sot-D-12-buy", "补购返程羽毛"],
      ["quest:sot-D-12", "quest:sot-D-12-buy-sa", "补购返程羽毛"],
      ["quest:sot-D-12", "sot-d11-to-d12", "第十一站步行到第十二站"],
      ["quest:sot-D-12", "sot-marina-to-d12", "渔村到第十二站"],
      ["quest:sot-D-12", "sot-sa-to-d12", "萨村到第十二站"],
      ["quest:sot-D-13", "quest:sot-D-13-buy", "补购返程羽毛"],
      ["quest:sot-D-13", "sot-d12-to-marina", "第十二站步行回渔村"],
      ["quest:sot-D-13", "sot-marina-to-prize", "渔村到领奖处"]],
  parts: Array.from({ length: 15 }, (_, i) => "quest:sot-" + line + "-" + (i - 1)).concat(line === "D" ? ["quest:sot-D-1-buy", "quest:sot-D-4-buy", "quest:sot-D-6-buy", "quest:sot-D-7-buy", "quest:sot-D-10-buy", "quest:sot-D-12-buy", "quest:sot-D-12-buy-sa", "quest:sot-D-13-buy"] : ["quest:sot-C-9-hotel", "quest:sot-C-9-buy-hotel", "quest:sot-C-9-buy-katan", "quest:sot-C-9-buy-sa"]),
  hint: "按角色分线和检查石显示当前单段。到对应地图后可执行本站，完成后刷新。带路只覆盖部分站点，不代答。持石回报名柜台会询问退赛。"
}));
// Mirror the tasks that retire a pending same-ID login checkpoint only
// after a fresh start succeeds on the server.
const requoteCheckpoint = new Set([
  "quest:marju-approach", "quest:marju-mail", "quest:mm-kel-stock", "quest:mm-ford-supply",
]);
const replacesCheckpoint = new Set([
  ...requoteCheckpoint, "quest:yam-trip",
  "quest:eden-white-radish", "quest:eden-radish-trade", "quest:haro-herb", "quest:goaya-mail",
  "quest:sadon", "quest:rex-mine", "quest:jan-family", "quest:garuna-bon", "quest:garuna-paru",
  "quest:four-gems", "quest:dragon-spear", "quest:dragon-mail", "quest:dragon-robe", "quest:cedar-bracelet", "quest:mine-certificate", "quest:meng-cave", "quest:golden-antelope", "quest:dream-trip"
]);
const versionRoles = new Map([
  ["capture:74", "单段"], ["quest:shell-flower", "目标"],
  ...sotLines.flatMap(group => group.parts.map(id => [id, "单段"])),
  ["katan-well-merchant", "目标"], ["katan-well-return", "带路"],
  ...compassParts.map(id => [id, "单段"]),
  ["quest:eden-white-radish", "单段"],
  ["quest:eden-radish-trade", "单段"],
  ["quest:kraken-rescue", "单段"],
  ["quest:princess-escort", "单段"], ["quest:princess-training", "单段"], ["quest:princess-kidd", "单段"], ["quest:princess-ring", "单段"],
  ["quest:love-power", "连做"], ["quest:love-heart", "连做"],
  ["quest:kuga-journey", "目标"],
  ["quest:salt-merchant", "目标"],
  ["quest:jiajia-mouse", "目标"],
  ["quest:haro-herb", "目标"], ["quest:jot-a", "目标"], ["quest:jot-b", "目标"],
]);
const dreamEntrance = "s2-a92af8604141-night874";
const dreamMaze = "s2-a92af8604141-maze874";
const dreamDay = "s2-dde9cbd97260-day874";
const dreamHandoff = "连做会直接经过老人，不停下接任务。若还没领取「先见之光」，请取消，先带路到老人处，再选「向老人领取先见之光」或手动对话。已有先见之光或只需带路，确认继续带路？";
const dreamLabels = new Map([
  ["s2-a92af8604141-walk874", "梦幻洞窟 · 福村直达村中的老人"],
  ["s2-a92af8604141", "梦幻洞窟 · 福村到巫女（可选）"],
  ["s2-a92af8604141-p19", "梦幻洞窟 · 巫女处到村中的老人"],
  [dreamEntrance, "梦幻洞窟 · 老人处到夜间洞口"],
  [dreamMaze, "梦幻洞窟 · 夜间洞口到守卫"],
  [dreamDay, "梦幻洞窟 · 老人处经日间洞口到守卫"],
]);
// Alternative starts lead to the same stop. Keep these as individual walks,
// including the two legs shared by the shell and letter quests.
const goayaAccess = ["s2-f5b92be51676-w1536", "s2-72f727eb1cba"];
const goayaMail = new Map([
  ["s2-72f727eb1cba-p387", "哥亚山 · 二楼到乌力斯凯（领信或交回信）"],
  ["s2-084756929727-p464", "哥亚山 · 一楼到乌力斯凯（领信或交回信）"],
  ["s2-72f727eb1cba-p237", "哥亚山 · 二楼到乌力花店（取月光花）"],
  ["s2-084756929727", "哥亚山 · 四楼到乌力花店（取月光花）"],
  ["s2-084756929727-p354", "哥亚山 · 六楼到乌力美（送花取回信）"],
]);
const banditGates = new Map([
  ["s2-9b69bcbb7767", ["二楼到第一关", "红色月亮的光芒"]],
  ["s2-47d27aa1b764", ["四楼到第一关", "红色月亮的光芒"]],
  ["s2-9b69bcbb7767-p211", ["五楼到第二关", "蓝色山脉即力量"]],
  ["s2-9b69bcbb7767-p242", ["六楼到第三关", "白色之风即速度"]],
]);
const garunaWalks = new Map([
  ["s2-48dfa15251f0", "福村到巫女（自选补给）"],
  ["s2-48dfa15251f0-p751", "洞内到美鲁、加洛（见面或合成）"],
  ["s2-48dfa15251f0-p263", "美鲁、加洛到邦恩达鲁（13,9 出发）"],
  ["s2-010c8eb04de3", "美鲁、加洛到邦恩达鲁（15,10 出发）"],
  ["s2-010c8eb04de3-p340", "邦恩达鲁到帕鲁"],
  ["s2-010c8eb04de3-p441", "帕鲁到邦恩达鲁"]
]);
const preparedFish = "airline-fish-prepared";
const airlineFish = new Map([
  ["s2-9e9e6aa16234", "奇喀喀"],
  ["s2-a8e86cb82e2b-walk828", "萨村"],
  ["airline-fish-kuo", "柯奥"],
]);
const gemWalkLabels = new Map([
  ["s2-a65c5fcf6a58", "⑦ 渔村外到愿藏桥前"],
  ["s2-ff933a40e9ef-p970", "途中接续 · 吉鲁海底通路到奇努伊学者"],
  ["s2-a65c5fcf6a58-p1265", "途中接续 · 奇努伊关卡到村内学者"],
  ["s2-a65c5fcf6a58-p1142", "备选 · 福村（45,49）到巫女"],
  ["s2-ff933a40e9ef", "备选 · 福村（50,31）到巫女"],
  ["s2-ff933a40e9ef-p1282", "备选 · 达那到巫女"],
]);
const manualGateRoutes = new Map([
  ["s2-864e072cc5ae", ["暗之界 · 找柯黑穆肯过门，再走迷宫",
    "从暗之界（28,45）出发。先完成成人礼和四位守护的挑战，推进到柯黑穆肯的考验。脚本在门口暂停，亲自与柯黑穆肯（31,15）对话。到地图 30689（12,34）再点「继续」，到站后手动挑战。"]],
  ["s2-864e072cc5ae-walk828", ["暗之界 · 已过门，前往柯黑穆肯挑战处",
    "已在地图 30689 且没有待续脚本时，从（12,33）带路到挑战处。若刚通过守门对话，点原脚本的「继续」即可。"]],
  ["s2-e1fb0e978102", ["伊甸地下通道 · 找少年过门，再到席格",
    "从地下通道（17,16）出发，带好咬过的白萝卜。脚本在门口暂停，亲自与少年（21,10）对话。到地图 60041（3,29）再点「继续」。若直接到 60045，请先核对任务进度。"]],
  ["s2-e1fb0e978102-walk828", ["伊甸地下通道 · 已过门，前往席格",
    "已在地下通道前三层可从当前层续走到席格。若刚通过少年对话，要续走请用原脚本。"]],
]);

function pastSigGate(row) {
  // A later Sig stage has its own instructions and no gate walk to resume.
  return (row.id === "s2-e1fb0e978102" || row.id === "s2-e1fb0e978102-walk828") && row.progress && !row.steps?.length;
}

export function manualGateHint(row) {
  if (pastSigGate(row)) return "";
  return manualGateRoutes.get(row.id)?.[1] ?? "";
}

function classicWalkLabel(id) {
  if (manualGateRoutes.has(id)) return manualGateRoutes.get(id)[0];
  if (id === "s2-1f6dc5a293e1-p147") return "亚姆亚姆的斧头 · ① 卡坦领斧或交信";
  if (id === "s2-1f6dc5a293e1") return "亚姆亚姆的斧头 · 备选 · 霍特尔到巫女处";
  if (id === "s2-1f6dc5a293e1-p109") return "亚姆亚姆的斧头 · 备选 · 从巫女店到马提";
  if (id === "s2-e047ddc2b05b") return "马伦的红虎 · ③ 屋外往奇喀喀北门";
  if (id === "s2-465b06ba6ae5-p968") return "梦德洞窟 · ② 柯尔克村姑接任务或领最后谢礼";
  if (id === "s2-465b06ba6ae5") return "梦德洞窟 · ⑥ 卡坦年轻人接任务或还保护石";
  if (id === "s2-465b06ba6ae5-p435") return "梦德洞窟 · ⑧ 沙漠找盗贼说暗语";
  if (id === "assa-7354434cde9a") return "梦德洞窟 · 旧版参考，卡坦到族长前（交互未开放）";
  if (gemWalkLabels.has(id)) return "四宝玉 · " + gemWalkLabels.get(id);
  if (id === "s2-b8d9ced18240") return "萨顿家秘药 · ④ 三层找铁壁的小守";
  if (id === "s2-b8d9ced18240-p590") return "萨顿家秘药 · ⑥ 五层找疾风的咪雅";
  if (id === "s2-92a7e1c2a66c") return "龙洞任务 · 任选一件 · 刚气龙换龙之枪";
  if (id === "s2-cba73505bdcd") return "超特级矿证书 · ③ 三层入口到落石";
  if (id === preparedFish) return "金飞捉鱼 · 奇喀喀备羽毛去捉鱼点";
  if (airlineFish.has(id)) return "金飞捉鱼 · " + airlineFish.get(id) + "到捉鱼点";
  if (garunaWalks.has(id)) return "加鲁娜矿石 · " + garunaWalks.get(id);
  const gate = banditGates.get(id);
  return gate ? "强恩一族 · " + gate[0] + "（山贼守卫）" : goayaMail.get(id);
}
const taskGroups = [
  ...sotLines,
  { title: "恐龙博士①", aliases: "哈鲁 鲁尼帖斯 卡坦 愿藏 北岛", parts: ["capture:74"],
    hint: "渔村出发，持卡坦单人羽毛可选飞行或步行，无票步行至愿藏桥，手动挑战后继续。也可在卡坦启动。只捕获 15–16 级鲁尼帖斯。回渔村搜哈鲁带路，交付前核对宠物栏位和等级。" },
  { title: "恐龙博士②", aliases: "哈鲁 鲁尼帖斯 贝鲁卡 布克布克 乌鲁力 阿布洞窟", ordered: true,
    approach: ["s2-97af12c2955a"], parts: ["capture:191"],
    hint: "完成鲁尼帖斯委托后，从渔村带路到哈鲁，手动接第二项。留一格宠物栏，到乌鲁力村启动抓宠，捕获 1 级贝鲁卡后停止。回渔村，带它出战，在阿布洞窟一、五、六层分段练到 20、25、30 级。再从渔村带路回哈鲁。交宠前核对栏位、名字和等级，选错就取消。确认交付后获得布克布克。" },
  { title: "四宝玉", main: "quest:four-gems", aliases: "四宝珠 村子的学者 结晶石 风的宝玉 火的宝珠 水的宝珠 地的宝珠 月光的手镯", handoff: "four-gems", ordered: true,
    approach: ["gems-scholar", "gems-karuta", "gems-fish", "gems-dana", "gems-dana-walk", "gems-wind", "gems-gate", "gems-fire", "gems-water", "gems-marina", "s2-a65c5fcf6a58", "gems-earth", "s2-ff933a40e9ef-p970", "s2-a65c5fcf6a58-p1265", "s2-a65c5fcf6a58-p1142", "s2-ff933a40e9ef", "s2-ff933a40e9ef-p1282"],
    hint: "学者要求 60 级，建议留 5 格。按学者位置选路接取或交付。② 奇努伊打风，③④ 福村打火（65 级、成人仪式、单人过门），⑤ 卡鲁它那打水，⑥至⑧ 渔村打地（手动过愿藏桥）。跨村自行备羽毛，到点关闭逃跑、原地遇敌。交四玉和结晶石换月光的手镯。到站找不到学者请刷新。" },
  { title: "萨顿家秘药", main: "quest:sadon", aliases: "萨顿家的秘药 盗贼洞窟 盗贼的洞窟 三件传家宝 老人萨顿 盗贼们的足迹 怪力的小阵 铁壁的小守 疾风的咪雅", ordered: true,
    approach: ["sadon-elder", "sadon-sam", "sadon-first", "sadon-marina", "sadon-third", "s2-b8d9ced18240", "sadon-fifth", "s2-b8d9ced18240-p590", "sadon-return"],
    hint: "16 级起可接，至少留 4 格。对手最高 40 级且带宠，请带战宠和回复药。① 从柯奥或萨村出发，找老人萨顿领足迹。② 从老人家进洞，已带足迹也可从渔村走。分别在一层找小阵、三层找小守、五层找咪雅，选目标会依次挑战，单选带路则停下后手动挑战。⑦ 步行回柯奥交三宝和足迹换秘药。多余的请先寄存，已穿戴的先卸下。" },
  { title: "龙洞任务", aliases: "智能解龙洞 龙的巢穴 乌鲁力 龙的魅力之笛 疾速的龙的玉 刚气的龙的玉 钢格的龙的玉 龙之衣 龙之枪 龙之盔甲", ordered: true,
    finish: ["quest:dragon-return"], rewards: ["quest:dragon-spear", "quest:dragon-mail", "quest:dragon-robe"],
    routeHint: choices => [...choices.values()].includes("连做") ? "单人从乌鲁力村或医院出发，或在奇喀喀村、马伦家使用乌鲁力单人羽毛，留 4 格，备战宠和回复药。选一件奖励启动连做，领笛后在四至六层打三玉，过七楼守卫后自动兑换。领奖后可另选单人羽毛返回加加村。多余的玉和笛子请先寄存。只选带路时需自行对话、战斗和兑换。" : "",
    approach: ["dragon-flute", "dragon-speed", "dragon-power", "dragon-armor", "dragon-gate", "dragon-elder", "dragon-robe", "s2-92a7e1c2a66c", "dragon-mail"],
    hint: "建议留 4 格。① 乌鲁力出发，到一层找守护者领龙的魅力之笛。②③④ 带笛在四、五、六层分别停下，关闭逃跑，原地遇敌打疾速、刚气、钢格三玉。⑤ 集齐后找七层守卫，单人过关。可先听说明，再从衣、枪、盔甲中任选一件。确认兑换会收走三玉和笛子。" },
  { title: "超特级矿证书", main: "quest:mine-certificate",
    mainHint: "萨村单人出发，空包预留 6 格。缺权利书时先确认 1000 石币。打落石、找矿工、到第二矿点打齐五块，去五层换一张鉴定书。已有矿石可续跑，八块以上请手动鉴定。下方五段只带路。",
    aliases: "萨村 金虎打矿 超特级采石权利书 柯尔克矿坑 超特级矿石 采石鉴定书 落石", ordered: true,
    approach: ["ore-shop", "ore-lower", "s2-cba73505bdcd", "ore-second", "ore-exchange"],
    hint: "建议留 5 格，矿坑有小偷。① 萨村出发，在柜台自行购买超特级采石权利书，往南两格找入口（412,339）。② 单人入坑后上三层。③ 到落石，关闭逃跑，自行战斗和对话。④ 到第二处继续打矿。⑤ 集齐 5 块超特级矿石后去五层，确认数量再换采石鉴定书。" },
  { title: "黄金羚羊", main: "quest:golden-antelope",
    mainHint: "完成成人礼，五兄弟任选一宠后可带达那和福村羽毛飞往达那。也可单人从福村或带福村羽毛从达那巫女处出发，留四格和一个宠位。优先使用单人羽毛，也可用同村集体羽毛。自动借镜、七层打真实之眼、领衣、还原镜换摩娜西普。分段带路需手动交互。",
    aliases: "金羊 吉鲁采石场 采石所管理人 采石场的钥匙 看门者 心性之镜 真实之眼 精灵之石 精灵的使者 库伊老爷爷 福尔德村 摩娜西普 真知之间 哈恩的使者 精灵之木 守护精灵的衣服", ordered: true,
    approach: ["antelope-dana-manager", "antelope-manager-gate", "antelope-first-stone", "antelope-ford-kui", "antelope-mirror-eye", "antelope-return-stone", "antelope-hahn", "antelope-truth", "antelope-tree", "s2-73628024b7ee-p1236", "s2-73628024b7ee-p1590", "s2-73628024b7ee"],
    hint: "首次调查先完成成人礼。① 从达那到管理人，手动接调查拿钥匙。② 到三层找看门者，单人确认入场。③ 首次直上九层接委托，再从福村找库伊借镜。④ 借心性之镜后去七层，自行遇敌。⑤ 完成借镜并拿到真实之眼再回九层。⑥ 找哈恩的使者。⑦ 选（8,9）的使者，确认消耗真实之眼。⑧ 找精灵之木领衣服。保留原镜，补借的镜子不能换宠。" },
  { title: "暴龙之路 · 采矿权之争", main: "quest:rex-mine", aliases: "阿斯玛鲁矿石 阿斯玛鲁原石 阿斯马尔原石 矿工巴卡斯", ordered: true,
    approach: ["s2-2634425c03e1", "rex-dana-mine", "s2-b4b6788d6e37", "s2-b4b6788d6e37-p346",
      "rex-mine-ore", "rex-mine-return", "s2-2634425c03e1-p314"],
    hint: "先找帖尼姆接委托，再找巴巴洛领证。三层采矿后回五层换参加证，挑战矿工，再找帖尼姆交权利书。目标会遇敌并挑战矿工，建议先在达那存点，65 级以上带战宠和回复药，至少留三格。被击飞到别村需先回达那。换到入场证就停，使用和补票需手动确认。也可单独选带路。" },
  { title: "小猪爱情故事 · 加鲁娜矿石", aliases: "卡鲁娜矿石 美鲁娜矿石 加都洛矿石 雪鲁 左恩巴", ordered: true,
    goals: ["quest:garuna-bon", "quest:garuna-paru"], approach: [...garunaWalks.keys()],
    mainHint: "31 级起单人从福村出发。选邦恩达鲁发信，先帮雪鲁找美鲁。选帕鲁发信，先帮左恩巴找加洛。已经见面可另选族长。缺另一种矿石时需 3000 石币。合成后保留贝壳。",
    hint: "31 级起接委托。按当前进度选一段，送信和回信方向相反。到站后手动对话，缺另一种矿石时可花 3000 石币购买。刷新查看下一步。" },
  { title: "迷幻洞窟", aliases: "卡坦 水井 骗子商人 欺骗", ordered: true,
    main: "katan-well-merchant", approach: ["s2-a9a418f43ec5", "s2-a9a418f43ec5-p27"], routes: ["katan-well-return"],
    routeHint: (choices, target) => choices.has("katan-well-return") ?
      (target ? "选目标经水井到商人旁停止，买卖由你决定。" : "") + (choices.has("s2-a9a418f43ec5-p27") ? "已进井可直接选洞内段。" : "") + "在商人旁可另选「从商人旁步行返回卡坦村」，走东南出口，无需羽毛。" : "",
    mainHint: "从卡坦村出发可选经水井直达商人。已进井可直接选洞内段。到商人旁停止，买卖由你决定。",
    hint: "分段带路到井口后请自行与看守对话，已进井可直接选洞内段。到商人旁停止，买卖由你决定。" },
  { title: "亚姆亚姆的斧头", main: "quest:yam-axe", aliases: "卡坦 霍特尔 马提 送斧 感谢信 改良斧头", ordered: true,
    prep: ["quest:yam-trip"], progressID: "quest:yam-trip",
    approach: ["s2-1f6dc5a293e1-p147", "yam-out", "yam-back", "yam-local", "s2-1f6dc5a293e1", "s2-1f6dc5a293e1-p109"],
    routeHint(choices, target, entry) {
      if (entry?.progress && choices.has(entry.id)) {
        const walk = this.approach.slice(0, 3).every(id => choices.has(id)) ? "在卡坦也可选分段带路，手动对话，无需羽毛。" : "";
        if (entry.reason) return [entry.progress, entry.reason, walk].filter(Boolean).join(" · ");
        const fare = entry.goldBudget > 0 ? "确认后补票 " + entry.goldBudget + " 石币" : "两村票已备齐";
        return entry.progress + " · " + fare + "。" + (target ? "到卡坦后选亚姆亚姆的斧头，交斧后取信，回卡坦交信。" : "备票后需自行接任务。") + walk;
      }
      const start = target ? "单人从卡坦出发，留 1 格。选目标自动送斧和交信，备霍特尔、卡坦羽毛各一张。" : "留 1 格。";
      if (!this.approach.slice(0, 3).every(id => choices.has(id))) {
        return start + (choices.size === 1 && target ? "" : "当前步行段不全，可按进度选已有路段，缺段自行前往。交斧后再和马提对话拿感谢信，回卡坦交信。");
      }
      return start + "① 在卡坦领斧，② 步行到霍特尔交斧，再和马提对话拿感谢信，③ 步行回卡坦交信换改良斧头。分段只带路，手动对话，无需羽毛。";
    } },
  { title: "水田家送信", main: "quest:marju-mail", aliases: "马祖 邮寄物 卡伊特 切绳石", ordered: true,
    mainHint: "50 级起，单人从霍特尔村出发，备萨村和霍特尔村羽毛各一张。选目标可接信、穿过迷宫、找卡伊特换切绳石，再回村找马祖领一件随机武器。单选带路只到站。",
    approach: ["quest:marju-approach", "s2-6cee9cb58348", "s2-4166679c078f-p1388", "s2-6a843af81948", "s2-4166679c078f"],
    progressID: "quest:marju-approach",
    routeHint: (choices, target, entry) => entry?.progress && choices.has(entry.id)
      ? entry.progress + " · " + (entry.reason || (entry.goldBudget > 0 ? "选马祖送信备票，确认后补票 " + entry.goldBudget + " 石币。" : "已备好羽毛，无需补票。") + (target ? "到马祖身边再选水田家送信。" : "到马祖身边后自行接信。"))
      : choices.has("quest:marju-approach")
      ? "50 级起单人从卡坦步行备票，带萨村羽毛。两地羽毛单人、全体均可。已有霍特尔羽毛留 1 格，缺票留 2 格，确认后花 2000 石币买一张。" +
        (target ? "到马祖身边再选水田家送信，穿过迷宫找卡伊特交信，回霍特尔领随机武器。" : "备票只到马祖身边，需自行接信。")
      : "",
    hint: "霍特尔找马祖接信，回萨村选迷宫入口。50 级起单人进迷宫，手动找卡伊特交信，再回霍特尔找马祖领奖。" },
  { title: "逃走的呼拔拔", main: "quest:fooba-antidote", aliases: "麻痹解药 竖琴 果实鸡尾酒", ordered: true,
    mainHint: "单人从加加出发备两张乌鲁力羽毛，或从乌鲁力、多多出发备一张。从零开始留 11 格，已有竖琴或骨头只需留剩余空位。领竖琴后放在背包即可，在野外战斗收骨。药剂师会收走全部同种骨头（至少 10 根），给一份麻痹解药。想换阿萨Lv3鸣子请另选送药。单选带路只到站。",
    approach: ["s2-7e8d53dcfeb5", "s2-72bc7913ac23", "s2-72bc7913ac23-p174", "s2-2e21a5bb76c3", "s2-72bc7913ac23-p345"],
    hint: "按需选交通。多多村找吉萨拉奇说「果实鸡尾酒」领竖琴，手动收集 10 根骨头，再到乌鲁力村找药剂师换麻痹解药。" },
  { title: "送药给小孩的父亲", main: "quest:fooba-father", aliases: "呼拔拔 麻痹解药 阿萨Lv3鸣子",
    hint: "在乌鲁力药剂师家交一份麻痹解药换阿萨Lv3鸣子。想留药请勿启动。" },
  { title: "卡鲁它那牧场", main: "quest:ranch-blue",
    mainHint: "蓝手环打工。30 级起单人可从卡鲁它那村步行入场，或在牧场出发。哥亚山一层交回信后可用卡鲁它那村羽毛（单人或集体）。已有证明可直接走结算流程。首次打工备三个道具空位和一个宠物空位。建议带忠诚 80 以上会手下留情的战宠。核对栏位后亲自确认交出本次捕获的克克洛斯，领取 450 石币。单选带路只到站。",
    aliases: "卡鲁他那牧场 克克洛斯", ordered: true,
    approach: ["s2-b4f2b0f77452", "s2-b4f2b0f77452-p94", "s2-b4f2b0f77452-p154"],
    hint: "按进度选择一段带路。领信、进洞、领手环、抓宠、换证和领工钱都要手动操作。换证前先寄存要保留的克克洛斯。" },
  { title: "梦幻洞窟", ordered: true, main: "quest:dream-trip",
    mainHint: "成人单人从福村出发，留一格，带战宠和药。自动领光、按昼夜进洞、挑战卡卡金宝并向仙人送信。每次只送一趟，前三次可用。先见之光登出会消失，放弃旧委托重接可能扣 1 点魅力。分段带路仍需自行交互。",
    approach: [...dreamLabels.keys()].slice(0, 3), parts: ["quest:dream-light"], routes: [dreamEntrance, dreamMaze, dreamDay],
    finish: ["quest:dream-deliver-1", "quest:dream-deliver-2", "quest:dream-deliver-3"],
    hint: "先带路到老人处。成人礼后，前三次送信可选领取先见之光，需留一格。已有道具可直接去洞口。日间从老人处直达守卫，夜间分两段带路。两条路线都停在守卫前。日夜均可按送信次数选挑战，开战时不扣道具，胜后仙人会收走背包中全部先见之光。已过守卫可继续交付。买羽毛请自行操作。" },
  { title: "方位之祀", aliases: "方位之祠 勾玉", approach: ["s2-163beb2c0536-walk874"], parts: compassParts,
    hints: ["从福村带路到三楼。", "三楼和六楼各交四种勾玉，到九楼停止。", "九楼战后对话领玉。到十楼后由你决定是否向石像兑奖。", "十楼可另外交四种勾玉各一枚，随机获得一件物品。"] },
  { title: "成人仪式", main: "quest:adult-rite" },
  { title: "四大精灵洞窟", main: "quest:elemental-caves", aliases: "四大洞 四洞",
    parts: ["quest:genou-cave", "quest:ruri-cave", "quest:shinku-cave", "quest:hekisei-cave"],
    hint: "连做会跳过已完成的洞窟，也可单选一洞。" },
  { title: "漆黑洞穴与精灵王", main: "native-dark-rebirth", aliases: "漆黑洞窟 守护兽",
    parts: ["quest:dark-cave-entry", "quest:dark-cave-maze", "quest:dark-cave-upper", "native-character-rebirth"],
    hint: "一至五转连做缺守护兽时会暂停，交宠前再确认。已备齐也可选人物转生。" },
  { title: "英雄岛 · 四圣石与金虎", main: "quest:hero-island-campaign", aliases: "金格萨贝鲁",
    parts: ["quest:hero-shell", "quest:hero-island-entry", "quest:hero-island-rescue", "quest:hero-water-stone",
      "quest:hero-wind-stone", "quest:hero-fire-stone", "quest:hero-four-stones"],
    prep: ["quest:forestry-permit", "quest:hero-kamei-pole"],
    hint: "先选连做查看进度和缺项。需要单独备料时，选下方的准备脚本。" },
  // Keep handoffs in story order, even if a later route is closer.
  { title: "金飞航空", handoff: "airline", ordered: true, finish: ["quest:airline-formation"], prep: [preparedFish], routes: [
    ...airlineFish.keys(), "s2-a56fc31e6126", "s2-07e5407727dd", "s2-7c9967613968", "s2-c8386b321425",
    "s2-283d64a4835a", "s2-84e84d2df025", "s2-989cc32a8c74"],
    hint: "按进度选一段。抓飞龙后回福村，坐加美航空到米兰达机场，找克拉克拿推荐函。进公司先换捕捉说明书，再核对要交的飞龙。金刚阵可选连续挑战。打老大和交付由你操作。" },
  { title: "红暴任务", handoff: "red-rex", ordered: true, parts: ["quest:hero-island-rescue", "quest:hero-water-stone", "quest:hero-fire-stone"], routes: [
    "s2-dff4ea3ecc0e", "s2-eb5a6bc1d187", "s2-11a8c1c282ae", "s2-07e5407727dd", "s2-3e6d2af1dcb6"],
    hint: "寻找失踪的孙女可做到龙王。涛之圣石可接公文任务，炎之圣石可接换钥匙与乘机。带路段到站即停。埋好守护后自行回福村，确认票价再乘机，到米兰达机场后选取石路线。" },
  { title: "五兄弟之谜", main: "quest:five-brothers", aliases: "五兄弟人龙 5兄弟 黄人龙",
    mainHint: "方位之祀十楼可确认使用一张达那羽毛，石像兑奖另选。选目标可从达那村东门步行去五兄弟洞窟，无需福尔德羽毛。留一个宠物空位，交智慧晶石前可选奖励。单选带路只走所选路段。",
    routes: ["assa-94b0d99e1d35"], hint: "交付智慧晶石前可选择奖励。达那路线只负责带路。" },
  { title: "哥亚山领宠", main: "quest:goaya", approach: goayaAccess, ordered: true,
    hint: "领宠任务需 10 级，留一个宠物空位。从塔姆塔姆村小姑娘家出发时，单人使用一张卡鲁它那羽毛。先接青年委托，再向商人取贝壳，最后回山交付。单选带路只到站，送花送信是另一项任务。" },
  { title: "哥亚山送信", main: "quest:goaya-mail", aliases: "哥亚山送花", ordered: true, approach: [...goayaAccess, ...goayaMail.keys()],
    mainHint: "单人可从卡鲁它那村出发。首次领信前，已有不可思议的贝壳留两格背包。缺贝壳时，领宠任务已完成可补一枚，留三格。已接未完成可领两枚，留四格。选目标可领信、取月光花、送给乌力美，再对话一次取回信，回一层换红玉的手环。贝壳保留。单选带路只走所选路段。",
    hint: "带上贝壳，找乌力斯凯领信，到花店取月光花，找乌力美交花和信，再对话一次取回信，最后交给乌力斯凯。按所在楼层选带路段，换层缺口和对话需手动完成。" },
  { title: "强恩一族", main: "quest:jan-family", aliases: "阿鲁姆山", ordered: true,
    approach: ["s2-47d27aa1b764-p389", "s2-47d27aa1b764-p407", "s2-3ed755dc0919-w1621", ...banditGates.keys()],
    mainHint: "从奇喀喀村单人出发，备好战宠和三格背包。哥亚山交回信后也可从一层出发，或在卡鲁它那牧场领薪后确认无待兑证明，携介绍信出发，去程另用一张奇喀喀羽毛。选目标可接委托、过三关、挑战山贼三人组，再向沙拉送发饰，回村交信。返村优先用单人羽毛，也可用奇喀喀村集体羽毛。缺返村羽毛时会先确认 2000 石币。分段带路只到站。",
    hint: "先找吉德的朋友、吉德，再向吉德的儿子拿发饰。自行到近藏桥南或洞内，第一关按起点二选一。单人面对守卫说暗号，过关后按下一段起点补走几步。过三关后先挑战山贼三人组，再手动找强恩和妻子，给沙拉送发饰，回去向强恩转告她的决定，再找沙拉拿信，回村交给吉德。" },
  { title: "采伐许可证", main: "quest:forestry-permit", aliases: "伐木许可证 加加伐木",
    hint: "从吉德家起步需乌鲁力和加加羽毛各一张，分次确认。领到采伐许可证即停。英雄岛涛之圣石需要这张证，想换手环请另选加加伐木。" },
  { title: "加加伐木", main: "quest:cedar-bracelet", prep: ["quest:forestry-permit"], aliases: "伐木任务 杉之手环 杉的手环 良质的木材 木材商人赛尚",
    hint: "缺证可先选「准备」办证，领证后停下。单人带一张采伐许可证。从零收集需 14 格，已有木材只需为剩余份数留空位。到加加村外打木，集满 14 份良质的木材自动回村换杉的手环和 20000 石币。要去英雄岛请留证，介绍信和多余木材请先寄存。" },
  { title: "制作仙人钓竿", main: "quest:hero-kamei-pole", aliases: "仙人钓杆" },
  { title: "找里奥", parts: ["s2-4f5ef1251d07", "s2-d4d1cd857e3e", "s2-0b25b3769c56", "s2-be508ffabb98"] },
  { title: "精灵王后传 · 天空岛", handoff: "sky", aliases: "天空之岛 地之界 水之界 火之界 风之界 守护戒指", ordered: true, parts: ["assa-a84733e61e00", "assa-28a6c9dc244d", "assa-72f41fd885d1",
      "assa-b5cd68b63434", "assa-563526c0399f", "s2-864e072cc5ae", "assa-39db5749e34a"],
    routes: ["s2-67642837bffc", "sky-after-1", "s2-439915c9a12b-walk828", "sky-after-2",
      "s2-47740723ff42-walk828", "sky-after-3", "s2-96fa283747f4-walk828", "sky-after-4", "s2-864e072cc5ae-walk828"],
    hint: "首次落地找地精灵（85,66）交谈两次，接委托并领羽毛。按地、水、火、风依次带路，手动挑战，战后找同名守护领戒指再去下一界。暗之界按是否已过门选起点，脚本暂停时由你对话。最终领奖留一个宠物空位。" },
  { title: "封印之间", handoff: "seal", aliases: "精灵王后传 福村 暗语水池 地精灵", ordered: true, routes: ["seal-ford-pool", "s2-4692bcf73b25", "s2-bb076ffd7c36-walk828",
      "s2-2854421f3e55", "seal-water", "seal-fire", "seal-wind", "s2-e40d2567176b"],
    hints: ["从福村直接走到水池，离队面向水池（10,9），在附近频道说「地为界水为凭火为引风为信」。", "已在海底通道可从这里续走，到地图 40 水池旁离队面向水池（10,9），在附近频道说「地为界水为凭火为引风为信」。", "穿过入口迷宫后，单人找地精灵（21,15）。确认她请你帮助十年前的地震才进大厅，若提到天空之岛请先核对任务进度。",
      "从大厅下到材料区一层打材料，按地、水、火、风的顺序收集。", "二层打水原石或水之宝石。", "三层打火原石或火之宝石。", "四层打风原石或风之宝石。带四色原石才会出宝石。", "备齐材料后从一层返回大厅，换装备或挑战由你决定。"] },
  { title: "顽皮公主", aliases: "伊蕾丝 水魔法戒指 娜丽斯 多莉 吉德 阿葵丽雅", ordered: true,
    parts: ["quest:princess-escort", "quest:princess-training", "quest:princess-kidd", "quest:princess-ring"],
    routes: ["s2-01f33e83882b", "s2-01f33e83882b-p290", "s2-08b300038183", "s2-08b300038183-p110"],
    hint: "90 级起，完成任务 4、81、112 后单人从尼克斯城领伊蕾丝，留一个宠位。在萨伊那斯（598,567）开始练到 50 级，建议装备免气回复精灵并启用人宠回复。到风城（96,51）选找吉德。吉德会收走所有符合条件的伊蕾丝，只带一只，设为休息并卸下宠装。核对窗口后自行确认。回尼克斯城找阿葵丽雅领戒指，留一格道具栏。" },
  { title: "水城水怪", aliases: "巴克 小水怪 克拉肯", finish: ["quest:kraken-rescue"],
    routeHint: choices => choices.has("quest:kraken-rescue") ? "从水城旅馆找邬莉叶，手动接任务。第二条路线打赢巴克后留一个宠位，在 60212 选战后领宠或直接对话。带不可思议的贝壳找克拉肯，交宠请自行确认。" : "",
    parts: ["assa-06da460b2694"], routes: ["s2-28d8865ed810-walk828",
      "assa-ef0461910e30", "s2-44976d419fdf-walk828", "s2-a30de9367608"],
    hint: "从水城旅馆找邬莉叶，手动接任务。按所在旅馆选择巴克路线，到站后手动对话挑战。" },
  { title: "阿布洞", routes: ["s2-baaa2b28a61e", "s2-d666e41adbe5"] },
  { title: "马伦的红虎", aliases: "少女红虎 红虎任务智能版 奇喀喀 卡特利奴 加特力奴", ordered: true, prep: ["quest:marlon-flight"],
    routes: ["marlon-jan", "marlon-house", "marlon-exit", "s2-e047ddc2b05b", "marlon-field", "marlon-return"],
    hint: "强恩交信后可从吉德家步行到村内起点，无需羽毛。乌鲁力村或药剂师家可选准备，确认消耗一张奇喀喀羽毛。到村后选第①段，从奇喀喀（60,50）附近出发。抓捕需要人物至少 10 级，装备驯兽戒指可免等级差。建议留 1 格道具、1 格宠物，先寄存已有的同种宠。向马伦领食物后再出村。到（298,928）关闭逃跑，手动设置原地遇敌，抓 15 级卡特利奴。抓到后停止遇敌，第⑤段可步行返回。只将本次捕获的宠物改名为「加特力奴」，和马伦对话时核对宠物栏位，确认交出会失去该宠物。" },
  { title: "梦德洞窟", main: "quest:meng-cave",
    mainHint: "30 级完成成人仪式，单人从渔村或萨村出发。建议留五格，渔村路线补票最多 11500 石币，萨村路线最多 6000 石币。按路线自动挑战守卫，交还保护石并回柯尔克领奖。分段带路需手动交互。",
    routeHint(choices, target, entry) {
      if (!target || !entry?.progress) return "";
      if (entry.reason) return [entry.progress, entry.reason].join(" · ");
      const fare = entry.goldBudget > 0 ? "需补票 " + entry.goldBudget + " 石币" : "无需补购羽毛";
      return [entry.progress, fare, "选梦德洞窟继续，分段带路需手动交互。"].join(" · ");
    },
    aliases: "梦德洞 盗贼的基地 梦德族长 在卡坦有梦德 霍特尔的保护石 卡坦的保护石 黄色大首饰", ordered: true,
    routes: ["meng-marina", "s2-465b06ba6ae5-p968", "meng-bridge", "meng-hotter", "meng-katan", "s2-465b06ba6ae5", "meng-desert", "s2-465b06ba6ae5-p435", "meng-base", "meng-chief", "meng-hotter-local"],
    hint: "30 级并完成成人仪式，建议留 4 格。先后找柯尔克村姑、霍特尔村姑和卡坦年轻人接委托。愿藏桥手动过。面对盗贼说「在卡坦有梦德」，进基地后到七层挑战悟。胜后找族长拿两块保护石。自行回卡坦和霍特尔分别交还，再回柯尔克领谢礼。可备三村羽毛，脚本不自动购买。" },
  { title: "黑蛙王 · 找新藏", handoff: "shinzo", aliases: "精灵王后传 渔村 愿藏的祖父 福尔德村 库伊老爷爷 护身符 卡卡金宝 金珠 里昂蛙王 黑玉 祖母 玛蕾菲雅 项链", ordered: true,
    routes: ["shinzo-grandfather", "shinzo-ford-kui", "s2-14c74183f88b", "s2-14c74183f88b-p105",
      "s2-af26f6ab71d3", "s2-af26f6ab71d3-p260", "shinzo-jade-return", "shinzo-walk-ford", "shinzo-grandmother", "s2-af26f6ab71d3-p383", "s2-14c74183f88b-p131"],
    routeHint(choices) {
      if (!this.routes.slice(0, 9).every(id => choices.has(id))) return "只列当前已有的路线。自己做任务从渔村祖父处接委托，帮打者按所处地图选择返程。";
      return "自己做任务时，成人礼后在渔村接委托，先备好返程用的渔村羽毛，再选交通「渔村-福村」。②按所在地图二选一。找库伊领护身符，交给卡卡金宝。单人过门，洞内重新组队。先找新藏领金珠，再打蛙王换黑玉。交玉后再与新藏对话一次。帮打者跟持金珠的队长，返程到新藏处后选⑦出洞。自己完成委托后选⑧回渔村找祖母，预留一个宠位和一个道具格。";
    } },
  { title: "尼克斯城手环", aliases: "力之手环 心之手环 喀尔斯 莉娜 麦特 卡蜜儿 花贝项链", ordered: true,
    rewards: ["quest:love-power", "quest:love-heart"],
    hint: "100 级起，完成金飞后单人找喀尔斯。千年花、草的蔓、柔软的黏土、圣兽之鳞各带一份，留两格。力加攻减敏，心加敏减攻。还花圈后向莉娜说卡蜜儿选力，向麦特说卡蜜儿选心。已选请续走原线。" },
  { title: "古瓜委托", main: "quest:kuga-journey", aliases: "小小战士大大志向 汉斯 伊吉欧 地城 古瓜", ordered: true,
    routes: ["s2-c05a159704b2"],
    routeHint: (_, target, entry) => target && entry?.reason?.startsWith("带路已结束。") ? entry.reason : "",
    mainHint: "101 级起，完成精灵王、金飞和神秘老人任务后单人从地城出发。香味浓厚的香草、新米、毛蟹、深海鱼、新鲜的贝各带一份，留一个宠位。交料后找汉斯领古瓜，向伊吉欧接取委托即停，不交宠。",
    hint: "单段只带路到汉斯附近。" },
  { title: "盐矿委托", main: "quest:salt-merchant", aliases: "沙尔特 比兹 地城 岩盐 采盐证", ordered: true,
    routes: ["s2-47b1ed0eca88", "s2-300170971948", "s2-300170971948-p27", "s2-e213c7485afe", "s2-1a1ca74050d3"],
    mainHint: "91 级并完成金飞航空后，单人从地城出发，找沙尔特再找比兹。到比兹处结束。后续寻药、交香草和采盐请自行确认，香草也用于哈罗任务。",
    hint: "分段带路到站即停，交材料请自行确认。" },
  { title: "偷吃粮食的老鼠", main: "quest:jiajia-mouse", routes: ["s2-6c710877dbd0", "s2-6c710877dbd0-p13", "s2-6c710877dbd0-p25", "s2-851a3c3f5211", "s2-851a3c3f5211-p14", "s2-851a3c3f5211-p20"], hint: "建议50级。带不可思议的贝壳到加加村找帕尔多，留两个背包空位。拿到鼠牙后进村长家打吉比，集齐鼠牙和鼠骨再交任务。" },
  { title: "塔姆塔姆的草药", main: "quest:haro-herb", routes: ["s2-f3bc5f1b10cd"],
    hint: "单人从塔姆塔姆村出发，或在龙洞领奖返加加后带上奖品，从加加步行前往塔姆塔姆。返程优先用单人羽毛，也可用同村集体羽毛。没有羽毛时可确认花 2000 石币购买。带路只走哈罗山五层，取药交付请选择目标。不要指定香草补血。" },
  { title: "动物园", aliases: "伊甸地下通道 席格 拉斯基 黑色的旗", parts: ["quest:eden-white-radish", "quest:eden-radish-trade"], routes: ["s2-e1fb0e978102", "assa-edde04017516", "s2-e1fb0e978102-walk828", "sig-return-for-flag", "s2-b7eeccf1f04b"] },
  { title: "金暴洞练级", main: "assa-7d3e5e02c968", hint: "使用金飞航空机票，再经普通出口步行到练级区。" },
  { title: "伊甸五城步行", routes: [
    "s2-ecae96cced88", "s2-8435b20d0ee5", "s2-f69120f869c8", "s2-c519c02a6f7e",
    "s2-a4d8c2aa6409", "s2-909c056a99c3", "s2-cd27f8f0b167", "s2-9ac94c2c60fe",
    "s2-139671017398", "s2-2cc41078f457", "s2-c81ada6a89a5",
    "s2-a09804d59626", "s2-b9ddb26bdf8a", "s2-c560f03b63b3", "s2-4deff8787978",
    "s2-ba94ae3d1061", "s2-bc46fd818154", "s2-076ed88aadf9", "s2-b77b5cbb4bd9",
    "s2-0ee8e6770b21", "s2-ccb7b395f20a", "s2-1adba205b340", "s2-cb08f04eb095",
    "s2-1caf1e01949e", "s2-ec10d037a2a1", "s2-1eb74037030e", "s2-f16529725b7c",
    "s2-58204c3c9200", "s2-59b97a9e4281", "s2-52bb2d88cf3e", "s2-21e2d7658c39",
    "s2-a6fffcc57fd9", "s2-bdf99a120198", "s2-4d8b06b90f22", "s2-8890697e6396",
    "s2-c2192af2404d", "s2-819b232fd18a", "s2-5975859a636d", "s2-56439b1c05de",
  ],
    hint: "按出发城市选步行路线，不调用传送大师。请先查看起点和落点。" },
];

const oldTransit = new Set(["assa-e52e9359865f", "assa-f19bc9d56fef"]);
function referenceOnly(entry) {
  return entry.id === "assa-ebde14f98a36" || entry.id === "assa-7354434cde9a" || oldTransit.has(entry.id) || /尚未开放给真人|旧服.*没有对应|旧脚本在渔村.*菜单/.test(entry.reason || "");
}

const materialHint = "先留好背包空位。「带路」到站后自行设置原地遇敌。「单段」请核对末步，标有自动战斗的路线到站后会继续打怪。";
const routeFolders = new Map([
  ["MM · 专训", ["任务", "单人选一项目标。普通培养不等满石，满石培养到 70 级先补成长。单选看风景只解当前上限，镶嵌与喂养只用已有材料、逐次确认。打石新增一颗即停。转宠前把指定宠物设为战宠，精灵王处本人确认。可暂停或停止接管。"]],
  ["庄园交通", ["交通", "按出发地点和目的地选择一条路线。请核对起点坐标，伊甸庄途中会暂停询问是否换训兽戒指。"]],
  ["尼斯大陆交通", ["交通", "按出发村和目的地选一条路线。途中若提示调整太阳神首饰，处理后点「继续」。"]],
  ["伊甸大陆交通", ["交通", "先核对出发城市和坐标，站点步行路线从站旁出发，到站后停止。"]],
  ["村庄交通", ["交通", "核对出发村和目的地。过海底关卡请单人出发，提前留好通行费。"]],
  ["打素材系列脚本", ["素材", materialHint]],
  ["打喂蛋药材料", ["素材", materialHint]],
]);

// The original north island menu branches once. Its first and last
// choices belong to the same assignment and must not auto-chain.
const northIslandMenu = [
  ["s2-97af12c2955a", "① 恐龙博士", "带路"],
  ["quest:sadon", "② 老人的请求", "目标"],
  ["quest:yam-axe", "③ 亚姆的斧头", "目标"],
  ["quest:meng-cave", "④ 梦德洞窟", "目标", "梦得"],
  ["quest:marju-mail", "⑤ 信差马祖", "目标"],
  ["capture:74", "⑥ 抓宠", "单段"],
];

function northIslandChoices(catalog) {
  const available = new Set(catalog.filter(e => e.native && !referenceOnly(e)).map(e => e.id));
  const choices = new Map(), captions = new Map(), aliases = new Map();
  const missing = [];
  for (const [id, name, role, alias = ""] of northIslandMenu) {
    if (!available.has(id)) {
      missing.push(name);
      continue;
    }
    choices.set(id, role);
    captions.set(id, name);
    aliases.set(id, name + " " + alias);
  }
  if (!choices.size) return [];
  const title = "北岛小任务整合";
  const hint = [
    "每次选一项。请先查看出发村、道具和交付条件。",
    choices.has("s2-97af12c2955a") && "① 从渔村带路到哈鲁。手动接任务或交宠，先核对宠物栏位和等级。",
    choices.has("capture:74") && "⑥ 抓到 15–16 级鲁尼帖斯后停止。回渔村再找哈鲁。",
    missing.length && "当前目录缺少 " + missing.join("、") + "。",
  ].filter(Boolean).join("");
  return [{ title, label: title + "（任选一项）", hint, choices, captions, entryAliases: aliases, ordered: true, target: "" }];
}

const journeys = new Map([["marefia", "MM"], ["marefia-stones", "MM"], ["doctor", "恐龙博士"], ["north-37", "北岛六连"], ["north-34", "北岛十连"], ["giiru-39", "吉鲁岛五连"], ["south-38", "南岛七连"], ["south-35", "南岛八连"]]);

export function taskChoices(catalog, handoffs = []) {
  const available = new Set(catalog.filter(e => !referenceOnly(e)).map(e => e.id));
  // Older catalogs have no personal fish hint. Preserve their combined entry.
  const splitFish = handoffs.some(h => h.group === "katan-fish");
  const groups = splitFish ? taskGroups.flatMap(group => group.handoff === "airline" ? [
    { title: "卡坦捉鱼（旧稿金飞捉鱼）", handoff: "katan-fish", ordered: true, prep: [preparedFish], routes: [...airlineFish.keys()], finish: ["quest:katan-contact", ...[223, 224, 222, 221].map(n => "quest:katan-site-" + n), "capture:223", "capture:224", "capture:222", "capture:221", "quest:katan-abu", "quest:katan-flight", ...[223, 224, 222, 221].map(n => "quest:katan-train-" + n)] },
    { ...group, prep: [], routes: group.routes.filter(id => !airlineFish.has(id)) },
  ] : [group]) : taskGroups;
  const fixed = groups.flatMap(group => {
    const choices = new Map();
    const add = (ids, role) => {
      for (const id of ids || []) if (available.has(id)) choices.set(id, role);
    };
    if (group.main) add([group.main], group.parts ? "连做" : "目标");
    add(group.goals, "目标");
    add(group.rewards, "连做");
    add(group.approach, "带路");
    add(group.parts, "单段");
    add(group.prep, "准备");
    add(group.routes, "带路");
    add(group.finish, "单段");
    if (!choices.size) return [];
    const target = choices.has(group.main) ? group.main : group.goals?.find(id => choices.has(id) &&
      !catalog.find(e => e.id === id)?.reason) || group.goals?.find(id => choices.has(id)) || "";
    const label = group.rewards?.some(id => choices.has(id)) ? group.title + (group.rewards.length === 2 ? "（二选一）" : "（三选一）") : target ? group.title : group.title + ((group.parts?.some(id => choices.has(id)) || group.finish?.some(id => choices.has(id))) ? "（分段）" :
      group.prep?.some(id => choices.has(id)) ? "（准备）" : "（仅带路）");
    const advice = group.handoff && handoffs.find(h => h.group === group.handoff);
    const fishStarts = ["airline", "katan-fish"].includes(group.handoff) ? [...choices.keys()]
      .map(id => id === preparedFish ? "奇喀喀" : airlineFish.get(id)).filter(Boolean) : [];
    const segments = group.hints && [...(group.approach || []), ...(group.parts || []), ...(group.routes || [])]
      .map((id, i) => choices.has(id) ? group.hints[i] : "").join("");
    const walk = group.walks?.find(([step, id, title]) => choices.has(step) && choices.has(id) &&
      catalog.some(e => e.id === step && e.reason?.includes(title ? "可选「" + title + "」" : "可选「")));
    const prize = group.walks && catalog.find(e => (e.id === "quest:sot-C-9" || e.id === "quest:sot-C-13" || e.id === "quest:sot-D-2" || e.id === "quest:sot-D-4" || e.id === "quest:sot-D-5" || e.id === "quest:sot-D-6" || e.id === "quest:sot-D-7" || e.id === "quest:sot-D-8" || e.id === "quest:sot-D-9" || e.id === "quest:sot-D-10" || e.id === "quest:sot-D-11" || e.id === "quest:sot-D-12" || e.id === "quest:sot-D-13") && choices.has(e.id));
    const walkHint = prize ? prize.reason || prize.purpose : walk ? catalog.find(e => e.id === walk[0]).reason :
      group.walks && catalog.find(e => e.id === "quest:sot-C-6" && choices.has(e.id))?.reason;
    const handoffHint = ["airline", "seal", "sky", "shinzo"].includes(group.handoff) && advice?.script && !choices.has(advice.script)
      ? "当前目录缺少建议路线，请按任务进度选择已有路段或手动前往。"
      : advice?.hint;
    const progress = (group.handoff === "shinzo" && handoffHint) || group.routeHint?.(choices, target, (group.progressID || target) && catalog.find(e => e.id === (group.progressID || target))) || (group.handoff === "four-gems" && handoffHint
      ? handoffHint + (target ? "学者 60 级可接，留 5 格以上。目标按缺玉进度走风、火、水、地四处，火珠要求 65 级且完成成人仪式。备好战宠和回复药。羽毛优先用单人，不足时可用同村集体羽毛。愿藏守桥时会挑战。也可选分段带路，自己接任务和遇敌。" : group.hint)
      : walkHint || (target && group.mainHint) || (group.handoff === "seal" && handoffHint) || segments || handoffHint || group.hint);
    const hint = fishStarts.length
      ? (group.handoff === "katan-fish" ? advice.hint + " " : "") + "捉鱼可从" + [...new Set(fishStarts)].join("、") + "出发，按所在村选一条。预留宠位，到站后手动遇敌捉鱼。" +
        (choices.has(preparedFish) ? "奇喀喀备羽毛路线缺少时可花 2000 石币补一根，已有单人或集体羽毛就跳过。" : "") +
        (fishStarts.includes("奇喀喀") ? "奇喀喀外有 15–17 级克邦凯斯和邦恩吉。" : "") +
        (fishStarts.some(v => v !== "奇喀喀") ? "洞内有 18–22 级加克拉和加格。" : "") +
        (group.handoff === "katan-fish" ? "接委托后可从卡坦或阿布一层步行去抓鱼，去奇喀喀外缺证请在柯奥（86,107）购买 2422。到站后刷新目录核对随身宠物，选择对应抓宠单段，抓到一只即停。抓到后刷新选步行去阿布，奇喀喀外需通行证 2422，也可确认用一张渔村羽毛。到阿布一层（40,7）附近设为战宠，刷新后选练到 25 级，交宠前核对格位。"+(choices.has("quest:katan-contact") ? "在阿布一层或地图 100 选找卡坦，遇愿藏请手动挑战再继续，抵达后自行对话。" : "") : "卡坦只收恰好 25 级的鱼。") +
        (group.handoff === "katan-fish" || fishStarts.length === choices.size ? "" : "航空委托：" + progress)
      : progress;
    const suggested = walk?.[1] || (advice && choices.has(advice.script) ? advice.script : "");
    return [{ ...group, label, choices, target, suggested, hint }];
  });
  for (const [key, name] of journeys) {
    const journey = handoffs.find(h => h.group === key);
    if (!journey) continue;
    const title = key === "marefia-stones" ? "MM · 满石培养" : name + " · 按进度继续";
    const target = catalog.find(e => e.native && available.has(e.id) && e.id === journey.script)?.id || "";
    const hint = journey.hint + (journey.script && !target ? "当前目录缺少建议路线，请手选分段。" : "");
    const choices = new Map(target ? [[target, "下一步"]] : []);
    if ((key === "south-38" || key === "south-35") && !journey.script) {
      const options = handoffs.filter(h => h.group === key + "-choice").map(h => h.script);
      const allowed = new Set(["quest:fooba-antidote","quest:dragon-spear","quest:dragon-mail","quest:dragon-robe",
        "quest:dragon-return","quest:marlon-flight","marlon-jan","marlon-house","marlon-return"]);
      if (key === "south-35") {
        for (const id of ["quest:ranch-blue","quest:jan-family","quest:haro-herb","south-jaja-tam","quest:goaya","quest:goaya-mail"]) allowed.add(id);
      }
      if (options.every(id => allowed.has(id))) {
        for (const id of options) {
          if (available.has(id) && catalog.some(e => e.native && e.id === id)) choices.set(id, "另选");
        }
      }
    }
    if (key === "giiru-39" && target) {
      const option = handoffs.find(h => h.group === "giiru-39-optional")?.script;
      const allowed = new Map([["quest:five-brothers", "quest:compass-prize"],
        ["s2-163beb2c0536-walk874", "quest:five-brothers"], ["quest:garuna-bon", "quest:garuna-paru"]]);
      if (option && allowed.get(target) === option && available.has(option) && catalog.some(e => e.id === option && e.native)) {
        choices.set(option, "另选");
      }
    }
    if (key === "north-34") {
      const side = handoffs.find(h => h.group === "north-34-optional")?.script;
      if (target && side && side !== target && available.has(side) && catalog.some(e => e.id === side && e.native)) choices.set(side, "可选带路");
      // Carry over only the walks explicitly offered at this checkpoint.
      const reason = catalog.find(e => e.id === target)?.reason || "";
      for (const line of sotLines) {
        for (const [step, id] of line.walks) {
          if (step !== target || id.startsWith("quest:") || !available.has(id)) continue;
          const entry = catalog.find(e => e.native && e.id === id);
          const title = entry?.title?.replace(/^萨岛环岛 SOT-[CD] · /, "");
          if (title && (reason.includes("可选「" + title + "」") || reason.includes("可选「" + entry.title + "」"))) {
            choices.set(id, "可选带路");
          }
        }
      }
    }
    fixed.push({ title, label: title, handoff: key, target, hint, choices });
  }
  fixed.push(...northIslandChoices(catalog));
  // A source folder contains alternatives, never an automatic chain.
  const folders = new Map();
  for (const entry of catalog) {
    if (!entry.native || !available.has(entry.id)) continue;
    const path = packFolder(entry);
    if (!path) continue;
    const title = path[0] === "MM" ? "MM · " + path[1] : path[1];
    if (!folders.has(title)) folders.set(title, new Map());
    // Material routes may keep fighting at the destination. Only an
    // explicit stop in the server preview qualifies as travel alone.
    const role = title === "MM · 专训" ? "目标" :
      path[0] === "素材" && entry.steps?.at(-1) !== "到站后停止" ? "单段" : "带路";
    // The version picker must disclose the same native quest action as
    // the dedicated picker. Keep explicit single-step labels authoritative.
    const goal = title === "1.82 任务" && entry.id.startsWith("quest:") &&
      fixed.some(g => g.choices.get(entry.id) === "目标" || g.choices.get(entry.id) === "连做");
    folders.get(title).set(entry.id, versionRoles.get(entry.id) || (goal ? "目标" : role));
  }
  return fixed.concat([...folders].sort(([a], [b]) => a.localeCompare(b, "zh-CN", { numeric: true }))
    .map(([title, choices]) => {
      const roles = new Set(choices.values());
      const goal = roles.has("目标");
      const mixed = goal || roles.has("单段");
      const label = title + (mixed || title === "抓宠带路" ? "（" : "（带路 ") + choices.size + "）";
      const hint = routeFolders.get(title)?.[1] ?? (mixed ? [
        goal && "选「目标」按任务进度继续。",
        roles.has("单段") && "选「单段」只做这一步。",
        roles.has("带路") && "选「带路」只走对应路段。",
        "运行前请查看交付条件。",
      ].filter(Boolean).join("") :
        "按起点和进度选一段。抵达后停下，对话、遇敌和交付由你操作。");
      return { title, choices, label, target: "", hint };
    }));
}

function packFolder(entry) {
  if (compassParts.includes(entry.id)) return ["任务", "1.82 任务"];
  // Older servers use "版本任务 / 1.82" for the South Island circuit.
  const folder = (entry.folder || "").replace(/^版本任务 \/ /u, "版本任务 › ");
  const version = folder.match(/^(?:版本任务|石器时代1\.82→7\.5任务) › (\d+\.\d+)(?:任务)?(?= › |$)/u);
  if (version) return ["任务", version[1] + " 任务", ...folder.split(" › ").slice(2)];
  if (/^(?:玛蕾菲雅 › |带MM看风景脚本)/u.test(folder)) return ["MM", folder.replace(/^玛蕾菲雅 › /u, "")];
  const parts = folder.split(" › ");
  const route = routeFolders.get(parts[0]);
  if (route && route[0] === entry.category) return [entry.category, ...parts];
  if (/^8\.0无毛交通/u.test(folder)) return ["交通", "8.0 无毛交通", ...folder.split(" › ").slice(1)];
  if (entry.category === "抓宠" && /^(?:捕捉脚本|捉宠|捉骑宠)(?: › |$)/u.test(folder)) return ["抓宠", "抓宠带路", ...folder.split(" › ").slice(1)];
}

function scriptFolder(entry) {
  const stage = rebirthSteps.get(entry.id);
  if (stage) return ["转生", stage[0]];
  const { category, title = "", id = "" } = entry;
  if (referenceOnly(entry)) return ["旧版参考", category || "其他"];
  const path = packFolder(entry);
  if (path) return [path[0], path.slice(1).join(" › ")];
  if (entry.folder?.startsWith("任务带路 › ")) return ["任务", entry.folder.slice("任务带路 › ".length)];
  if (entry.folder) {
    const group = { 宠物培养: "养宠", 赚钱: "赚钱与补给", 贝壳: "赚钱与补给", 红暴: "任务" }[category] || category;
    if (/六转任务|转生任务/.test(entry.folder)) return ["转生", entry.folder];
    return [catalogGroups.includes(group) ? group : "其他", entry.folder];
  }
  if (category === "任务" || category === "居民任务") {
    if (id.startsWith("quest:hero-")) return ["任务", "英雄岛"];
    if (/玛蕾菲雅|玛雷菲雅|玛蕾菲亚|喂MM/.test(title)) return ["任务", "玛蕾菲雅"];
    return ["任务", id.startsWith("quest:") ? "剧情任务" : "其他任务"];
  }
  if (["日常", "声望", "跑环"].includes(category)) return ["任务", category];
  if (category === "交通") {
    if (/庄园/.test(title)) return ["交通", "庄园交通"];
    if (/伊甸|火城|地城|风城|水城/.test(title)) return ["交通", "伊甸大陆"];
    return ["交通", "村庄与其他路线"];
  }
  if (category === "抓宠") return ["抓宠", /下海|海底/.test(title) ? "海底抓宠" : "其他抓宠"];
  if (category === "素材") {
    if (/珊瑚|火山岩|海底/.test(title)) return ["素材", "海底素材"];
    if (/矿|打铁/.test(title)) return ["素材", "矿石与打铁"];
    if (/级[攻防敏血]/.test(title)) return ["素材", "喂蛋药材料"];
    return ["素材", "其他素材"];
  }
  if (category === "练级") return ["练级", /海底|下海/.test(title) ? "海底练级" : "其他练级"];
  if (["合成", "料理"].includes(category)) return ["料理合成", category];
  if (["养宠", "宠物培养", "宠物转生"].includes(category)) return ["养宠", category];
  if (["生计", "补给"].includes(category)) return ["赚钱与补给", category === "生计" ? "赚钱" : "补给"];
  if (category === "拼接" || category === "片段") return ["其他", category === "拼接" ? "连做路线" : "分段路线"];
  return category === "转生" ? ["转生", "其他转生"] : ["其他", category || "其他"];
}

function inFolder(entry, group) {
  if (!group) return true;
  if (group === "养宠" && scriptFolder(entry)[0] === "MM") return true;
  if (group === "任务" && entry.category === "任务" && entry.folder) return true;
  if (group === "任务" && rebirthSteps.has(entry.id)) return entry.id.startsWith("quest:");
  return scriptFolder(entry)[0] === group;
}

// Match only the server's exact MM extensions. Keep ordinary transport
// and the different departure from the training camp independent.
const sceneryRoutes = new Map([
  ["mm-katan-15", { parts: ["s2-dbbdab93d932"], guard: "愿藏", requireReady: true }],
  ["mm-kinzo-35-jaja", { parts: ["s2-55fcabfba6d3", "mm-kinzo-35"], guard: "近藏" }],
  ["mm-kinzo-40-jaja", { parts: ["s2-c51875862d9a", "mm-kinzo-40"], guard: "近藏" }],
  ["mm-blue-45", { parts: ["s2-182c05b12c2c"], requireReady: true }],
]);
const sceneryParts = new Set([...sceneryRoutes.values()].flatMap(route => route.parts));

function foldedSceneryParts(entries, keep) {
  const folded = new Set();
  const ready = entry => !entry.reason || entry.startAnyway;
  for (const [id, route] of sceneryRoutes) {
    const full = entries.find(e => e.id === id && e.native && playerScript(e));
    // Keep the Katan approach until the village departure is available.
    // Blue Cave also needs the adult rite, even with a level override.
    if (!full || (route.requireReady && full.reason)) continue;
    for (const leg of route.parts) {
      const part = entries.find(e => e.id === leg && e.native);
      if (!part || part.progress || keep.includes(leg) || (!ready(full) && ready(part))) continue;
      folded.add(leg);
    }
  }
  return folded;
}

function scriptLabel(entry) {
  const guard = entry.native && sceneryRoutes.get(entry.id)?.guard;
  if (guard) return entry.title + " · " + guard + "默认手动挑战，胜后点继续，也可开启守桥接管";
  if (pastSigGate(entry)) return "伊甸地下通道 · 席格后续进度";
  if (entry.category === "素材" && entry.steps?.at(-1) === "抵达指定遇敌区，完成 10 场野怪胜利") {
    return entry.title + "（到站自动战斗至 10 胜）";
  }
  return classicWalkLabel(entry.id) || dreamLabels.get(entry.id) || rebirthSteps.get(entry.id)?.[1] || entry.title;
}

// Index the actual picker, including version folders and shared travel legs.
// Keep the task name and the role together: a standalone goal can also be
// preparation for a different quest.
function searchTasks(entries, terms, normalize, taskOptions) {
  const index = new Map();
  if (!terms.length) return index;
  for (const group of taskOptions ?? taskChoices(entries)) {
    const title = normalize([group.title, group.aliases].join(" "));
    for (const [id, kind] of group.choices) {
      if (!index.has(id)) index.set(id, []);
      const alias = group.entryAliases?.get(id);
      index.get(id).push({ title: alias ? title + " " + normalize(alias) : title, kind, main: group.target === id });
    }
  }
  return index;
}

const isItemTerm = term => /^#?[0-9]+$/.test(term);
const itemTermID = term => Number(term.replace(/^#/, ""));

// The shell is checked but never handed in. Keep it out of spending consent.
function retainedItem(entry, id) {
  return entry.native && entry.id === "quest:goaya-mail" && id === 2414;
}

function searchedItemRoles(entry, ids) {
  const labels = [];
  for (const id of ids) {
    const roles = [];
    const product = entry.products?.some(p => p.id === id);
    // Supply scripts use materialIDs to confirm the shopping list.
    const listed = entry.materialIDs?.includes(id);
    const supply = (listed || product) && isSupplyOrder(entry.id);
    if (product && !supply) roles.push("获得");
    if (retainedItem(entry, id)) roles.push("随身保留");
    if (listed && !supply) roles.push("用料");
    if (entry.fillItems?.includes(id) || supply) roles.push("补购");
    if (roles.length) labels.push(roles.join("、") + " #" + id);
  }
  return labels;
}

// A script can be the goal of one task and preparation for another.
// Use the picker and the server's explicit stop, never the filename.
function catalogRoles(entries, groups) {
  const roles = new Map();
  const add = (id, role) => {
    if (!roles.has(id)) roles.set(id, new Set());
    roles.get(id).add(role);
  };
  for (const group of groups) {
    for (const [id, kind] of group.choices) {
      if (kind === "下一步" || kind === "另选") continue;
      add(id, kind === "可选带路" ? "带路" : kind);
    }
  }
  for (const entry of entries) {
    if (entry.steps?.at(-1) === "到站后停止" || entry.purpose?.startsWith("仅带路")) add(entry.id, "带路");
    if (entry.category === "补给" || isSupplyOrder(entry.id)) add(entry.id, "准备");
    if (entry.native && sceneryParts.has(entry.id)) add(entry.id, "单段");
  }
  return roles;
}

function scriptSource(id) {
  return id.startsWith("s2-") ? "STW" : id.startsWith("assa-") ? "ASSA" : "";
}

// Missing a starting map, level or item is still useful for planning.
// Old scripts remain searchable without changing the server's permissions.
function playerScript(entry) {
  return !referenceOnly(entry) && !["片段", "居民任务"].includes(entry.category) &&
    !/暂只供居民使用|真人面板暂不运行|旧脚本依赖未映射|旧脚本.*没有对应/.test(entry.reason || "");
}

export function filterScriptCatalog(entries, query, category, showUnavailable, folder = "", taskOptions, view) {
  const normalize = (text) => text.normalize("NFKC").toLowerCase();
  const terms = normalize(query).trim().split(/\s+/u).filter(Boolean);
  // A #number matches only an explicit item ID, never a map, price or script hash.
  const itemTerms = terms.filter(isItemTerm);
  const memberships = searchTasks(entries, terms, normalize, taskOptions);
  const roleTerm = terms.length > 1 && terms.find(term => ["准备", "带路", "目标", "单段", "连做"].includes(term));
  const score = new Map();
  return entries.filter((entry) => {
    if (view) {
      if (!terms.length && !folder && view.use !== "all" && entry.id !== view.selected &&
          /^fishing-training-(?:pets-|trio-)?(?:140|zone-\d+)$/.test(entry.id) && entry.id !== "fishing-training-140") return false;
      if (view.source && scriptSource(entry.id) !== view.source) return false;
      // An explicit source excludes native extensions. Keep their original
      // walks visible instead of showing neither route under STW.
      if (!view.source && !terms.length && !["all", "单段"].includes(view.use) &&
          view.folded.has(entry.id) && entry.id !== view.selected) return false;
      if (view.use !== "all" && !playerScript(entry)) return false;
      if (view.use && view.use !== "all" && !view.roles.get(entry.id)?.has(view.use)) return false;
    }
    if (!catalogListed(entry, showUnavailable) || !inFolder(entry, category)) return false;
    const [group, section] = scriptFolder(entry);
    if (folder && section !== folder) return false;
    const itemMatch = term => {
      const id = itemTermID(term);
      return id > 0 && (retainedItem(entry, id) || entry.products?.some(p => p.id === id) || entry.materialIDs?.includes(id) || entry.fillItems?.includes(id));
    };
    if (itemTerms.some(term => term.startsWith("#") && !itemMatch(term))) return false;
    const stage = rebirthSteps.get(entry.id);
    const ownName = normalize([entry.title, classicWalkLabel(entry.id), banditGates.get(entry.id)?.[1], scriptLabel(entry), dreamLabels.get(entry.id), ...(stage || [])].join(" "));
    const name = normalize([ownName, ...(entry.products ?? []).map(p => p.name), group, section, entry.folder, group === "MM" ? "玛蕾菲雅 玛雷菲雅 玛蕾菲亚" : ""].join(" "));
    let tasks = memberships.get(entry.id) || [];
    const namedRole = roleTerm && tasks.some(task => terms.some(term => term !== roleTerm && task.title.includes(term)));
    if (namedRole) {
      // A task qualifier cannot come from an unrelated folder or another
      // membership. The script's own words can still narrow a named task.
      const qualifiers = terms.filter(term => term !== roleTerm && !ownName.includes(term) &&
        tasks.some(task => task.title.includes(term)));
      tasks = tasks.filter(task => task.kind === roleTerm && qualifiers.every(term => task.title.includes(term)));
      if (!tasks.length) return false;
    }
    const matches = (text, task) => terms.every(term => (itemTerms.includes(term) && itemMatch(term)) || text.includes(term) || task?.title.includes(term) || task?.kind === term);
    if (terms.length && (namedRole || !matches(name))) {
      const hits = tasks.filter(task => matches(name, task));
      if (hits.length) {
        score.set(entry, hits.some(task => task.main) ? 0 : 50);
      } else {
        const text = normalize([name, entry.id, entry.purpose, ...(entry.maps ?? []), ...(entry.steps ?? []),
          ...(entry.needs ?? []), ...(entry.consumes ?? []), ...(entry.produces ?? []),
          ...(entry.missing ?? []), entry.craft, entry.reason, entry.progress,
          // fillOrderText appends quantities, directions and prices after the name.
          ...(entry.fillOrder ?? []).flatMap(line => {
            const end = line.search(/ ×[0-9]+（/);
            return end > 0 ? [line.slice(0, end)] : [];
          }),
          entry.ticket, ...(entry.materials ?? []),
          ...(entry.gaps ?? []).filter(gap => gap.kind === "item").map(gap => gap.name),
          ...(entry.chain ?? []).map((step) => [step.title, step.route].join(" ")),
        ].join(" "));
        if ((namedRole || !matches(text)) && !tasks.some(task => matches(text, task))) return false;
        score.set(entry, 100);
      }
    }
    const order = stage && (category === "转生" || folder || terms.length)
      ? rebirthOrder.indexOf(entry.id) : 10 + scriptAvailability(entry).rank;
    const source = entry.products?.some(p => terms.some(term =>
      itemTerms.includes(term) ? itemTermID(term) === p.id : normalize(p.name).includes(term)));
    score.set(entry, (score.get(entry) || 0) + order + (group === "旧版参考" ? 200 : 0) - (source ? 120 : 0));
    return true;
  }).sort((a, b) => score.get(a) - score.get(b) ||
    (view ? Number(scriptSource(a.id) === "ASSA") - Number(scriptSource(b.id) === "ASSA") : 0));
}

// Refresh a visible left pane even while the right pane owns submit.
// Command and confirmation checks still use the focused page alone.
function leftVisible(view, id) {
  if (!view.panel || view.panel.hidden) return false;
  return view.page === id || (view.leftPage === id && !view.singleColumn?.matches);
}

// The owner-only feedGuard identifies the pet and its slot even when
// several pets have the same display name and level.
function swapCandidate(p, pets) {
  return p?.state === "standby" && !!p.feedGuard && p.hp > 0 && !p.egg && !p.guard &&
    (p.slot ?? 0) !== (pets.battle ?? 0) && (p.slot ?? 0) !== (pets.ride ?? 0);
}

const stwStatKeys = ["vital", "str", "tgh", "dex"];

export class FieldAssist {
  timedItems = { exp: {}, water: {} };
  profile = { ...initial };
  policy = { ...defaultPolicy };
  key = "";
  run = null;
  status = "待命";
  target = null;
  battleSequence = 0;
  mapSequence = 0;
  drops = null;
  dropStatus = "";
  dropSelection = new Map();
  batchDrop = false;
  pendingEquip = [];
  useChooser = null;

  constructor(stage, host) {
    this.host = host;
    // The shipped client waits for both the player sprite and the character
    // status. Embedded controllers without a login screen start in the field.
    this.entered = !host.waitForPlayer;
    this.requested = true;
    if (stage) this.mount(stage);
  }

  mount(stage) {
    stage.classList.add("sa-assist-stage");
    const narrow = document.defaultView?.matchMedia?.("(max-width: 359px), (orientation: landscape) and (max-width: 1169px) and (max-aspect-ratio: 97/50)");
    this.autoColumns = narrow ?? {matches:false};
    narrow?.addEventListener?.("change", () => this.setColumnMode(stage, narrow.matches, false));
    const login = this.loginPower = element("aside", "", stage, {class:"sa-stw-login", "aria-label":"STW 辅助"});
    login.hidden = this.entered;
    element("strong", "STW 默认开启", login);
    const off = this.loginOff = element("button", "关闭 STW", login, {type:"button"});
    off.onclick = () => {
      if (this.entered || !this.requested || login.hidden || off.hidden) return;
      if (!confirm("关闭 STW？进入游戏后只能手动操作。重新加载页面可恢复默认开启。")) return;
      this.requested = false;
      off.hidden = true;
      login.hidden = true;
    };
    const hud = this.hud = element("section", "", stage, { class: "sa-assist", "aria-label": "辅助" });
    hud.hidden = true;
    // The game listens for shortcuts on window. Keep editor keystrokes in the panel.
    hud.addEventListener("keydown", (event) => {
      // Focus on a read-only roster must still allow the game's shortcuts.
      if (this.battleLog?.contains(event.target)) return;
      if (event.key === "Escape" && this.panel.hidden) return;
      event.stopPropagation();
      if (event.key === "Escape" && !this.panel.hidden) {
        event.preventDefault();
        this.togglePanel(false);
        this.toggle.focus();
      }
    });
    hud.addEventListener("wheel", (event) => event.stopPropagation(), { passive: true });
    // The browser may hand a finger's click to a neighbour, so where the press
    // went down decides, not what was clicked. A click from a key has no detail.
    hud.addEventListener("pointerdown", (event) => {
      const { clientX: x, clientY: y } = event;
      const under = ({ place: r }) => x >= r.left && x <= r.right && y >= r.top && y <= r.bottom;
      this.lateAim = !!this.gonePlaces?.some(gone => gone.button.hidden && !(gone.inPanel && this.panel.hidden) && under(gone));
      // The report may also land while the finger is down, and the click then
      // goes to whatever is there by the time it lifts.
      this.pressedTask = this.taskButtonPlaces().find(under)?.button;
      this.pressable = [this.fillButton, this.sigButton].filter(button => button && !button.hidden);
      if (this.lateAim) event.stopImmediatePropagation();
    }, true);
    for (const type of ["mousedown", "click"]) hud.addEventListener(type, (event) => {
      if (!event.detail) return;
      const came = [this.fillButton, this.sigButton].find(button => button?.contains(event.target));
      if (!this.lateAim && !this.pressedTask?.hidden && (!came || !this.pressable || this.pressable.includes(came))) return;
      event.preventDefault();
      event.stopImmediatePropagation();
    }, true);
    const bar = element("div", "", hud, { class: "sa-assist-bar" });
    this.toggle = element("button", "辅助", bar, { type: "button", "aria-expanded": "false", "aria-controls": "sa-assist-panel" });
    this.toggle.className = "sa-assist-launch";
    this.toggle.onclick = () => this.togglePanel(this.panel.hidden);
    this.summary = element("output", "", bar, { "aria-live": "polite" });
    this.chatStopMini = element("button","停止说话",bar,{type:"button"});
    this.chatStopMini.hidden = true;
    this.chatStopMini.onclick = () => stwSpeechStop(this);
    this.pauseButton = element("button", "暂停", bar, { type: "button" });
    this.pressAsRead(this.pauseButton, () => this.toggleTaskPause());
    this.stopButton = element("button", "停止", bar, { type: "button" });
    this.stopButton.onclick = () => {
      this.finishGuard("guard-cancel");
      if (this.serverTask) this.host.controlTask({ action: "stop" });
      else this.finish("已手动停止");
    };
    const guard = this.guardBar = element("div", "", hud, { class: "sa-assist-guard", "aria-label": "守桥挑战", role: "group" });
    guard.hidden = true;
    this.guardTime = element("strong", "", guard, { role: "timer" });
    this.guardCancel = element("button", "改为手动", guard, { type: "button" });
    const cancelGuard = () => this.finishGuard("guard-cancel");
    this.guardCancel.onclick = cancelGuard;
    // Block expiry as soon as the player presses the button. Leave it
    // under the pointer until release so the click cannot reach the map.
    document.defaultView?.addEventListener("pointerdown", event => {
      if (!this.guard) return;
      if (event.target !== this.guardCancel || event.button !== 0) return cancelGuard();
      this.guard.cancelling = true;
    }, true);
    for (const event of ["pointerup", "pointercancel"]) {
      document.defaultView?.addEventListener(event, e => {
        if (this.guard?.cancelling && (event === "pointercancel" || e.target !== this.guardCancel)) cancelGuard();
      }, true);
    }
    for (const event of ["keydown", "blur", "visibilitychange", "pagehide"]) {
      document.defaultView?.addEventListener(event, cancelGuard, event === "keydown");
    }
    // #659: a script interrupted by going offline is offered again at login.
    const resume = this.resumeBox = element("div", "", hud, { class: "sa-assist-resume", role: "group", "aria-label": "脚本断点" });
    resume.hidden = true;
    this.resumeText = element("output", "", resume, { "aria-live": "polite" });
    const resumeActions = element("div", "", resume, { class: "sa-assist-checks" });
    this.resumeButton = element("button", "继续", resumeActions, { type: "button" });
    this.discardButton = element("button", "放弃", resumeActions, { type: "button" });
    this.bindCheckpointButtons();
    const panel = this.panel = element("form", "", hud, { id: "sa-assist-panel", class: "sa-assist-panel", novalidate: "" });
    panel.hidden = true;
    const heading = element("div", "", panel, { class: "sa-assist-heading" });
    const caption = element("strong", "", heading, { class:"stw-caption" });
    element("span", "STW 1.13", caption);
    const roleName = element("bdi", "", caption);
    const roleLevel = element("span", "", caption);
    this.syncCaption = player => {
      // STW 1.13 #102, 40C405. Never carry a previous character into the new title.
      const name = player?.name && this.key === `sa.assist.${player.name}` ? player.name : "";
      const level = name && Number.isInteger(player.level) ? "Lv:" + player.level : "";
      if (roleName.textContent !== name || roleLevel.textContent !== level) {
        roleName.textContent = name;
        roleLevel.textContent = level;
        caption.title = ["STW 1.13", name, level].filter(Boolean).join(" ");
      }
    };
    panel.setAttribute("aria-keyshortcuts", "F3");
    this.setColumnMode(stage, this.autoColumns.matches, false);
    document.defaultView?.addEventListener?.("keydown", e => {
      if (e.key !== "F3" || e.ctrlKey || e.altKey || e.metaKey || e.shiftKey || e.isComposing ||
          !this.powered || panel.hidden || hud.hidden || this.settings.open || this.info || this.tasks ||
          e.target?.closest?.("input,textarea,select,[contenteditable=true],dialog")) return;
      e.preventDefault();
      if (!e.repeat) this.setColumnMode(stage, !this.singleColumn.matches, true);
    }, true);
    const quickSettings = element("button", "设置", heading, { type:"button", class:"stw-open-settings", "aria-label":"战斗设置" });
    const close = element("button", "×", heading, { type: "button", "aria-label": "收起", title: "收起" });
    close.onclick = () => { this.togglePanel(false); this.toggle.focus(); };
    const tabs = element("div", "", panel, { class: "sa-stw-columns sa-stw-nav" });
    const body = element("div", "", panel, { class: "sa-stw-columns sa-stw-body" });
    const shortcuts = element("nav", "", body, { class: "sa-stw-shortcuts", "aria-label": "资料与设置" });
    // Both captions use the same button and retain its full accessible name.
    const shortcut = (title, short, attrs) => {
      const button = element("button", "", shortcuts, { type: "button", title, "aria-label": title, ...attrs });
      element("span", title, button, { class: "sa-stw-long" });
      element("span", short, button, { class: "sa-stw-short" });
      return button;
    };
    this.pages = new Map();
    // #102 lays out the six buttons in two rows of three in narrow mode.
    // Only 主控 owns the fixed right body, regardless of button position.
    const panes = new Map();
    for (const side of ["left","right"]) {
      panes.set(side, element("div", "", body, { class: "sa-assist-body", "data-side": side }));
    }
    for (const [group, label, entries] of [
      ["left", "地图与资料", [["map", "地图", 1441], ["talk", "说话", 1442], ["script", "脚本", 1443], ["player", "人物"], ["party", "队伍"]]],
      ["right", "战斗与控制", [["report", "战况", 1444], ["secondary", "副控", 1445], ["general", "主控", 1446]]],
    ]) {
      const nav = element("nav", "", tabs, { class: "sa-assist-tabs", "aria-label": label, "data-side": group });
      // Short landscape: touch adjustment can land on the navigation
      // strip's padding instead of the tab directly above/below it.
      nav.onclick = event => {
        if (event.target !== nav) return;
        for (const button of nav.children) {
          const rect = button.getBoundingClientRect();
          if (event.clientX >= rect.left && event.clientX < rect.right) return button.click();
        }
      };
      for (const [id, title, code] of entries) {
        const side = id === "general" ? "right" : "left";
        const pane = panes.get(side);
        const section = element("section", "", pane, { id: `sa-assist-${id}`, class: "sa-assist-page", "aria-label": title });
        const button = code ? element("button", title, nav, { type: "button", "aria-controls": section.id }) : null;
        if (button) {
          button.dataset.stw = "102-" + code;
          button.onclick = () => this.selectPage(id);
        }
        // The pane being edited owns the shared submit button.
        section.addEventListener("focusin", () => this.activatePage(id));
        this.pages.set(id, { section, button, side, pane });
      }
    }
    const general = this.pages.get("general").section;
    stwMainWindow(this, general, this.pages.get("secondary").section);
    shortcut("资料显示","资料",{"data-stw":"189-1033"}).onclick = () => stwInfoWindow(this,false);
    const openBattle = () => {
      this.settingsPage = "stw";
      this.openSettings();
    };
    quickSettings.onclick = openBattle;
    shortcut("战斗设置","设置",{"data-stw":"189-1035","aria-label":"辅助设置"}).onclick = openBattle;
    shortcut("情报显示","情报",{"data-stw":"189-1296"}).onclick = () => stwInfoWindow(this,true);
    shortcut("乘骑查询","乘骑",{}).onclick = () => {
      if (!this.host.rideQuery?.()) this.message.textContent = "请在空闲地图查询乘骑";
    };
    this.mapSwitch = shortcut("地图显示","地图",{"data-stw":"189-1297",title:"切换游戏小地图"});
    this.mapSwitch.onclick = () => {
      const value = this.host.getStwOptions?.()?.minimap;
      if (value == null || !this.host.setStwOption?.("minimap", !value)) this.message.textContent = "小地图暂不可用";
      this.syncStwTools();
    };
    shortcut("任务设置","任务",{}).onclick = () => this.openTasks();
    const map = this.pages.get("map").section;
    this.mapLocation = element("output", "", map, { class: "sa-stw-location" });
    this.mountBookmarks(map);
    this.mountStwTools();
    general.append(shortcuts);
    const route = this.routeFields = this.pages.get("script").section;
    this.mountScriptRunner(route);
    this.execution = element("output", "", route, { class: "sa-assist-catalog-details", role: "status" });
    this.contractResult = element("output", "", route, { class: "sa-assist-catalog-details" });
    this.contractResult.hidden = true;
    const picker = this.catalogPicker = element("fieldset", "", route, { class: "sa-assist-picker" });
    element("legend", "选择现成脚本", picker);

    const guardConfig = this.taskGuard = element("details", "", picker, {class:"stw-task-guard"});
    element("summary", "守桥设置", guardConfig);
    const consent = element("label", "守桥接管 · 等待 30 秒后自动挑战", guardConfig, { class: "sa-assist-check" });
    this.guardEnabled = element("input", "", consent, { type: "checkbox", autocomplete: "off" });
    this.guardEnabled.onchange = cancelGuard;
    element("small", "仅本次登录。到桥前开启，遇近藏或愿藏时由助手备战，胜后续走。倒计时中按键、点击或切走页面可取消本次接管。", guardConfig);
    this.gameGuide = attachGameGuide(picker, this);
    this.taskPicker = element("select", "", picker, { "aria-label": "按任务选脚本" });
    this.taskHint = element("div", "", picker, { class: "sa-assist-catalog-details" });
    this.taskPicker.onchange = () => {
      this.questProgressChanged();
      const group = this.taskOptions.find(g => g.title === this.taskPicker.value);
      this.checkingTarget = this.preparingRoute = null;
      this.catalogID = group?.target || null;
      this.catalogUse.value = this.catalogSource.value = "";
      this.catalogSearch.value = this.catalogCategory.value = "";
      this.showUnavailable.checked = true;
      this.updateFolders();
      this.renderCatalog();
    };
    const filters = element("div", "", picker, { class: "sa-assist-catalog-filters" });
    this.catalogSearch = element("input", "", filters, {
      type: "search", placeholder: "搜全库 · 名称、旧 ID、地图、道具或 #2426", "aria-label": "搜索脚本",
      autocomplete: "off", enterkeyhint: "search",
    });
    this.catalogUse = element("select", "", filters, { "aria-label": "脚本用途" });
    this.playerView = element("option", "玩家目录", this.catalogUse, { value: "" });
    for (const [value, label] of [["目标", "任务目标"], ["连做", "按进度连做"], ["准备", "准备与补给"],
      ["带路", "带路"], ["单段", "任务单段"], ["all", "全部含旧脚本"]]) {
      element("option", label, this.catalogUse, { value });
    }
    this.catalogSource = element("select", "", filters, { "aria-label": "脚本来源" });
    element("option", "全部来源", this.catalogSource, { value: "" });
    element("option", "STW（脚本2）", this.catalogSource, { value: "STW" });
    element("option", "ASSA", this.catalogSource, { value: "ASSA" });
    this.catalogUse.onchange = this.catalogSource.onchange = () => {
      this.taskPicker.value = "";
      this.renderCatalog();
    };
    this.catalogCategory = element("select", "", filters, { "aria-label": "脚本分类" });
    this.catalogFolder = element("select", "", filters, { "aria-label": "脚本子分类" });
    const browse = element("div", "", picker, { class: "sa-assist-catalog-options" });
    const filter = element("label", "显示未满足条件的脚本", browse, { class: "sa-assist-check" });
    this.showUnavailable = element("input", "", filter, { type: "checkbox" });
    this.catalogCount = element("span", "", browse, { role: "status" });
    this.catalogSelect = element("select", "", picker, { size: "4", "aria-label": "脚本搜索结果" });
    const inspect = element("div", "", picker, { class: "sa-assist-catalog-details" });
    this.inspectButton = element("button", "只检查条件", inspect, { type: "button" });
    this.inspectButton.onclick = () => this.inspectSelection();
    this.inspection = element("output", "", inspect, { role: "status" });
    this.showUnavailable.checked = true;
    this.showUnavailable.onchange = () => this.renderCatalog();
    this.catalogSearch.oninput = () => {
      this.taskPicker.value = "";
      if (this.catalogSearch.value.trim()) this.catalogID = null;
      this.cancelTargetCheck();
      this.renderCatalog();
    };
    this.catalogFolder.onchange = () => {
      this.taskPicker.value = "";
      this.catalogSearch.value = "";
      this.renderCatalog();
    };
    this.catalogCategory.onchange = () => {
      this.taskPicker.value = "";
      this.catalogSearch.value = "";
      this.catalogFolder.value = "";
      this.updateFolders();
      this.renderCatalog();
    };
    this.catalogSearch.onkeydown = (event) => {
      if (event.isComposing || !["Enter", "ArrowDown"].includes(event.key)) return;
      event.preventDefault();
      if (this.catalogSelect.options.length) this.catalogSelect.focus();
    };
    this.catalogSelect.onchange = () => this.selectCatalogScript(this.catalogSelect.value);
    this.catalogSelect.onkeydown = (event) => {
      if (event.key === "Enter") event.preventDefault();
    };
    picker.append(guardConfig);
    const chain = element("div", "", picker, { class: "sa-assist-checks" });
    this.planFirst = element("button", "手动指定前置", chain, { type: "button" });
    this.planNext = element("button", "预览连做", chain, { type: "button" });
    this.planClear = element("button", "清除连做", chain, { type: "button" });
    this.planText = element("div", "", picker, { role: "status", class: "sa-assist-catalog-details" });
    this.planFirst.onclick = () => this.setFirstPart(this.catalogID);
    this.planClear.onclick = () => this.setFirstPart("");
    this.planNext.onclick = () => this.sendPlan();
    this.manualRoute = element("button", "地图选点路线", route, { type: "button", "aria-pressed": "false" });
    this.manualRoute.hidden = this.manualRoute.disabled = true;
    const edit = this.routeEditor = element("details", "", route);
    edit.hidden = true;
    element("summary", "编辑本地路线", edit);
    element("small", "每行一步。丢弃道具按完整名称匹配，运行前会确认。", edit);
    this.routeText = element("textarea", "", edit, { rows: "5", "aria-label": "本地路线指令", spellcheck: "false" });
    this.routeText.disabled = true;
    this.catalogDetails = element("fieldset", "", route, { class: "sa-assist-catalog-details stw-task-info" });
    this.scriptProgress = element("output", "", route);
    const report = this.trainingReport = element("details", "", route);
    report.hidden = true;
    element("summary", "练级战报", report);
    this.trainingText = element("div", "", report, { class: "sa-assist-catalog-details" });
    const points = this.routePoints = element("div", "", route, { class: "sa-assist-checks" });
    this.routePointsText = element("output", "", points);
    this.clearRouteButton = element("button", "清除选点", points, { type: "button" });
    this.clearRouteButton.onclick = () => this.clearRoute();
    this.resetRouteButton = element("button", "重置路线", points, { type: "button" });
    this.resetRouteButton.onclick = () => this.clearRoute(true);
    const recruit = this.recruitWindow = element("dialog", "", hud, {class:"sa-assist-settings stw-recruit", "aria-label":"召集组队"});
    const cap = element("div", "", recruit, {class:"sa-assist-heading"});
    element("strong","召集组队",cap);
    element("button","×",cap,{type:"button","aria-label":"关闭召集窗口"}).onclick = () => recruit.close();
    recruit.onkeydown = event => event.stopPropagation();
    const partyRecruit = element("fieldset", "", element("div","",recruit,{class:"sa-assist-settings-body"}));
    element("legend", "召集居民", partyRecruit);
    const purpose = element("select", "", element("label", "目标", partyRecruit));
    element("option", "一起练级", purpose, { value: "train" });
    element("option", "陪做任务", purpose, { value: "quest" });
    const count = element("select", "", element("label", "居民人数", partyRecruit));
    for (const n of [2, 3, 4]) element("option", String(n), count, { value: n });
    this.recruitStart = element("button", "在渔村召集", partyRecruit, { type: "button" });
    this.recruitStart.onclick = () => this.host.recruitParty?.({ action: "start", count: Number(count.value), purpose: purpose.value });
    this.recruitCancel = element("button", "停止召集", partyRecruit, { type: "button" });
    this.recruitCancel.hidden = true;
    this.recruitCancel.onclick = () => this.host.recruitParty?.({ action: "cancel" });
    this.recruitAid = element("button", "资助补给", partyRecruit, { type: "button" });
    this.recruitAid.hidden = true;
    this.recruitStatus = element("output", "", partyRecruit, { role: "status" });
    element("button","召集组队",this.pages.get("party").section,{type:"button"}).onclick = () => this.openRecruit();
    this.partyDetails = element("div", "", this.pages.get("party").section);
    this.battleLog = element("section", "", stage, { class: "sa-assist-combat-log", "aria-label": "快速战况" });
    this.battleLog.hidden = true;
    this.battleLogTitle = element("strong", "", this.battleLog);
    this.battleLogDetail = element("div", "", this.battleLog);
    const rosters = this.battleRosters = element("div", "", this.battleLog, { class: "sa-assist-rosters" });
    this.battleSides = ["我方", "敌方"].map((name) => {
      const side = element("section", "", rosters, { "aria-label": name });
      element("strong", name, side);
      const list = element("ul", "", side, { tabindex: "0", "aria-label": `${name}阵容` });
      list.addEventListener("wheel", (event) => event.stopPropagation(), { passive: true });
      return list;
    });
    // Keep the same replay, including queued actions and settlement, across
    // rotation and minimization. Only the collapsed portrait dock has room.
    const portrait = document.defaultView?.matchMedia?.("(orientation: portrait)");
    this.placeBattleLog = () => {
      const parent = portrait?.matches && panel.hidden ? hud : stage;
      if (this.battleLog.parentNode !== parent) parent.append(this.battleLog);
      this.toggle.textContent = portrait?.matches ? "展开辅助" : "辅助";
      close.textContent = portrait?.matches ? "−" : "×";
    };
    if (portrait?.addEventListener) portrait.addEventListener("change", this.placeBattleLog);
    else portrait?.addListener?.(this.placeBattleLog);
    this.placeBattleLog();
    this.mountQuickReport();
    this.mountSettings(hud);
    const actions = this.panelActions = element("div", "", panel, { class: "sa-assist-actions" });
    this.message = element("output", "", actions, { role: "status" });
    const unapplied = this.policyNotice = element("div", "", actions, { class: "sa-policy-notice" });
    unapplied.hidden = true;
    this.policyNoticeText = element("output", "", unapplied, { role: "status" });
    this.policyReapply = element("button", "重新应用设置", unapplied, { type: "button" });
    this.policyReapply.onclick = () => this.reapplyPolicy();
    const controls = element("div", "", actions, { class: "sa-assist-checks" });
    this.panelStatus = element("output", "", actions, {class:"sa-panel-summary"});
    this.scriptHelp = new ScriptHelp(actions, (command) => this.host.scriptHelp?.(command));
    this.startButton = element("button", "运行脚本", controls, { type: "submit" });
    this.panelPause = element("button", "暂停", controls, { type: "button" });
    this.pressAsRead(this.panelPause, () => this.toggleTaskPause());
    this.panelPause.classList.add("sa-assist-pause");
    this.panelStop = element("button", "停止", controls, { type: "button" });
    this.panelStop.onclick = this.stopButton.onclick;
    // These two come and go with the task. After 暂停 and 停止 they cannot take
    // the place a player is already reaching for.
    this.fillButton = element("button", "先补齐再开始", controls, { type: "button" });
    this.fillButton.hidden = true;
    this.fillButton.onclick = () => {
      try {
        if (this.serverTask) this.fillPausedTask();
        else {
          const chosen = this.catalog?.find((entry) => entry.id === this.catalogID);
          if (chosen?.fillItems?.length) this.checkTarget(chosen);
        }
      } catch (error) {
        this.message.textContent = error.message;
      }
    };
    this.sigButton = element("button", "原地打旗", controls, { type: "button" });
    this.sigButton.hidden = true;
    this.pressAsRead(this.sigButton, () => this.toggleSigHunt());
    for (const b of [this.startButton,this.panelPause,this.panelStop]) b.classList.add("stw-shared-control");
    panel.oninput = () => { this.message.textContent = ""; this.readProfile(); };
    panel.onchange = () => this.readProfile();
    panel.onsubmit = (event) => {
      event.preventDefault();
      if (this.page === "script" && this.gameGuide?.panel.open) return;
      this.readProfile();
      try {
        if (this.run || this.serverTask || this.startButton.disabled || this.page !== "script") return;
        const chosen = this.catalog?.find((entry) => entry.id === this.catalogID);
        // The public panel runs catalog entries only. Never fall through to
        // a saved personal route when the catalog selection disappears.
        if (this.page === "script" && (!chosen?.id || (!chosen.native && !chosen.steps?.length))) return;
        if (this.page === "script" && this.taskOptions.some(g => g.title === this.taskPicker.value && journeys.has(g.handoff))) {
          if (chosen?.native) this.checkTarget(chosen);
          else this.askCatalog();
          return;
        }
        if (this.page === "script" && chosen?.native) {
          this.submitNative(chosen);
          return;
        }
        if (this.page === "script" && chosen?.reason) {
          if (!chosen.startAnyway) return alert(preparationText(chosen));
          if (!confirmAttempt(chosen)) return;
        }
        this.start(performance.now(), "route", chosen.steps.join("\n"), chosen.id);
      } catch (error) {
        this.message.textContent = error.message;
      }
    };
    this.setCatalog([]);
    this.selectPage("secondary");
    this.selectPage("general");
    this.syncForm();
    this.render();
  }

  // #184. Check both walkability and the path to a saved coordinate.
  mountBookmarks(map) {
    const box = element("div", "", map, { class: "sa-stw-bookmarks" });
    this.bookmarks = [];
    // Browsing a reference list must not save a training profile.
    for (const type of ["input","change"]) box.addEventListener(type,e=>e.stopPropagation());
    const search = this.placeSearch = element("input","",box,{type:"search",placeholder:"本图地点 · 搜全部","aria-label":"搜索原版地图和书签"});
    search.onkeydown = e => { if (e.key === "Enter" && !e.isComposing) e.preventDefault(); };
    search.oninput = () => {
      this.refreshBookmarks("");
      east.value = south.value = title.value = note.textContent = "";
      this.bookmarkFloor = null;
    };
    this.bookmarkList = element("select", "", box, { "aria-label": "已收藏的地点", size: "12", "data-stw":"184-1117" });
    const coords = element("div", "", box, { class: "sa-stw-grid" });
    const [east, south] = this.bookmarkCoords = ["东", "南"].map(name =>
      element("input", "", element("label", name, coords), { type: "number", min: "0", step: "1", placeholder: "当前" }));
    const title = this.bookmarkTitle = element("input", "", element("label", "名称", box), {
      placeholder: "地点名称", "aria-label": "地点名称", maxlength: "24", autocomplete: "off",
    });
    const actions = element("div", "", box, { class: "sa-stw-map-buttons" });
    this.goBookmark = element("button", "前往", actions, { type: "button", "aria-label": "步行前往", "data-stw": "184-1037" });
    this.deleteBookmark = element("button", "删除", actions, { type: "button", "aria-label": "删除书签", "data-stw": "184-1038" });
    const save = this.bookmarkSave = element("button", "新增", actions, { type: "button", title: "将坐标加入书签", "aria-label": "收藏当前位置", "data-stw": "184-1039" });
    const note = this.bookmarkNote = element("output", "", box, { role: "status" });

    const selected = () => this.bookmarks.find(mark => mark.id === this.bookmarkList.value) ??
      this.visiblePlaces?.get(this.bookmarkList.value);
    east.oninput = south.oninput = () => {
      const map = this.host.state().field?.floor;
      if (this.bookmarkFloor != null && this.bookmarkFloor !== map) {
        // Editing one axis of an old map must not relabel the second axis.
        this.bookmarkList.value = "";
        east.value = south.value = title.value = "";
        note.textContent = "已清除外图坐标，请填写当前地图的东、南。";
      }
      this.bookmarkFloor = map;
    };
    this.bookmarkList.onchange = () => {
      const p = selected();
      this.bookmarkFloor = p?.floor;
      east.value = p?.x ?? "";
      south.value = p?.y ?? "";
      title.value = p?.label ?? "";
      note.textContent = p ? "地图 " + p.floor + (this.visiblePlaces.has(this.bookmarkList.value) ? " · 原版坐标" : "") : "";
    };
    save.onclick = () => {
      const { field } = this.host.state();
      if (this.bookmarkFloor != null && this.bookmarkFloor !== field?.floor) {
        note.textContent = "只可收藏当前地图坐标。";
        return;
      }
      const point = field?.self;
      if (!this.key || !point) return;
      const x = east.value === "" ? point.x : Number(east.value);
      const y = south.value === "" ? point.y : Number(south.value);
      if ((east.value === "") !== (south.value === "") || east.validity?.badInput || south.validity?.badInput ||
          ![x, y].every(v => Number.isSafeInteger(v) && v >= 0) || !field.plainWalkable(x, y)) {
        note.textContent = "请填写当前地图上可以停留的坐标。";
        return;
      }
      const label = title.value.trim() || floorLabel(field, field.floor);
      const id = newPointID(this.bookmarks.map(p => p.id));
      search.value = "";
      this.bookmarks.push({ id, floor: field.floor, x, y, label });
      this.refreshBookmarks(id);
      title.value = east.value = south.value = "";
      this.saveBookmarks("已收藏 " + label);
    };
    this.deleteBookmark.onclick = () => {
      // Battle can start between the last UI refresh and the click.
      if (this.host.state().battle) return;
      const mark = selected();
      if (!this.bookmarks.includes(mark) || !confirm(`删除书签「${mark.label}」？已写入脚本的坐标会保留。`)) return;
      this.bookmarkFloor = null;
      this.bookmarks.splice(this.bookmarks.indexOf(mark), 1);
      title.value = east.value = south.value = "";
      this.refreshBookmarks();
      this.saveBookmarks("已删除书签，脚本未改动。");
    };
    this.goBookmark.onclick = () => {
      const { field, battle, blocked, manual } = this.host.state();
      let mark = selected();
      if (this.bookmarkFloor != null && this.bookmarkFloor !== field?.floor) {
        note.textContent = "请先到达地图 " + this.bookmarkFloor;
        return;
      }
      if (east.value !== "" || south.value !== "" || east.validity?.badInput || south.validity?.badInput) {
        if (![east, south].every(el => el.value !== "" && Number.isSafeInteger(+el.value) && +el.value >= 0)) {
          note.textContent = "请填写完整的东、南坐标。";
          return;
        }
        mark = { x: +east.value, y: +south.value, floor: field?.floor, label: east.value + ", " + south.value };
      }
      if (!mark) { note.textContent = "请选书签或输入坐标。"; return; }
      if (!field?.self || this.run || this.serverTask || battle || blocked || manual ||
          field.locked || field.follower || field.waitingWarp || field.target || field.self.moving?.(performance.now())) {
        note.textContent = "请先停止任务并在地图上站定。";
        return;
      }
      if (mark.floor !== field.floor) {
        note.textContent = `书签位于地图 ${mark.floor}，请先到达该地图。`;
        return;
      }
      const steps = this.checkMapPoint(field, [mark.x, mark.y]);
      if (typeof steps === "string") { note.textContent = steps; return; }
      if (!steps) { note.textContent = "已在书签位置。"; return; }
      this.host.takeMovement();
      field.target = [mark.x, mark.y];
      note.textContent = `已选择步行目标「${mark.label}」，可手动接管。`;
    };
    this.refreshBookmarks();
  }

  saveBookmarks(message) {
    try {
      localStorage.setItem(this.key + ".stw.map", JSON.stringify({ version: 1, marks: this.bookmarks }));
      this.bookmarkNote.textContent = message;
    } catch {
      this.bookmarkNote.textContent = "浏览器无法保存，本次更改仅在本页生效。";
    }
  }

  refreshBookmarks(id) {
    const list = this.bookmarkList;
    list.replaceChildren();
    const query = this.placeSearch.value.trim().toLowerCase();
    const own = this.bookmarks.filter(p=>(p.floor + " " + p.label).toLowerCase().includes(query));
    element("option",own.length ? "我的书签" : "请选择地点",list,{value:""});
    for (const p of own) element("option",p.label + " · " + p.floor + " (" + p.x + ", " + p.y + ")",list,{value:p.id});
    this.placeFloor = this.host.state().field?.floor;
    stwPlaceOptions(this,this.placeFloor,list);
    list.value = id ?? own[0]?.id ?? "";
    this.deleteBookmark.disabled = !own.some(p=>p.id===list.value) || !!this.host.state().battle;
    this.goBookmark.disabled = !!this.run || !!this.serverTask;
  }

  loadBookmarks() {
    this.placeSearch.value = "";
    this.bookmarkFloor = null;
    this.bookmarks = [];
    this.bookmarkTitle.value = this.bookmarkNote.textContent = "";
    for (const input of this.bookmarkCoords) input.value = "";
    if (this.key) try {
      const data = JSON.parse(localStorage.getItem(this.key + ".stw.map"));
      if (data?.version === 1 && Array.isArray(data.marks)) {
        const ids = new Set();
        for (const p of data.marks) {
          if (!p || typeof p.id !== "string" || !p.id || ids.has(p.id) || typeof p.label !== "string" ||
              ![p.floor, p.x, p.y].every(n => Number.isSafeInteger(n) && n >= 0)) continue;
          ids.add(p.id);
          this.bookmarks.push(p);
        }
      }
    } catch { /* Ignore unreadable local preferences. */ }
    this.refreshBookmarks();
  }

  mountStwTools() {
    const secondary = this.pages.get("secondary").section;
    const options = new Map();
    const group = (parent, title, rows, flags = false) => {
      const box = element("fieldset", "", parent);
      element("legend", title, box);
      const grid = element("div", "", box, { class: "sa-stw-grid" });
      for (const [key, text, code] of rows) {
        const label = element("label", "", grid, { class: "sa-assist-check" });
        const input = element("input", "", label, { type: "checkbox", autocomplete: "off" });
        if (code) input.dataset.stw = code;
        element("span", text, label);
        options.set(key, { input, flags });
        input.onchange = () => {
          const ok = this.host.setStwOption?.(key, input.checked);
          this.syncStwTools();
          if (!ok) this.message.textContent = "设置未更改，请稍后重试。";
        };
      }
      return box;
    };
    const settings = group(secondary, "画面与声音", [
      ["mute", "屏蔽声音", "188-1513"], ["hideOthers", "屏蔽人物", "131-1571"], ["showExp", "聊天栏显示经验"],
    ]);
    element("small", "与游戏系统菜单同步。", settings);
    const general = this.pages.get("general").section;
    const info = element("fieldset", "", general);
    element("legend", "状态", info);
    const status = element("output", "", info, { class: "sa-stw-location" });
    const permissions = group(general, "允许接收邀请", [
      ["party", "组队", "189-1454"], ["duel", "决斗", "189-1498"], ["trade", "交易", "189-1497"], ["card", "名片", "189-1499"],
    ], true);
    const pending = element("small", "回到地图并等待游戏确认后可更改。", permissions);
    permissions.classList.add("sa-stw-permissions");
    const storage = element("div", "", permissions, {class:"sa-stw-files"});
    stwFiles(this, storage);
    stwWorkshop(this,secondary);
    const links = element("fieldset", "", secondary);
    element("legend", "常用操作", links);
    const grid = element("div", "", links, { class: "sa-stw-grid" });
    for (const [name, action, target] of [
      ["人物与宠物", () => this.selectPage("player"), "player"], ["队伍管理", () => this.selectPage("party"), "party"],
      ["游戏地图", () => this.host.openMap()], ["任务设置", () => this.openTasks()],
      ["辅助设置", () => this.openSettings()], ["快速战况", () => this.selectPage("report")],
      ["召集组队", () => this.openRecruit()], ["战斗统计", () => stwInfoWindow(this,false,"战斗统计")],
      ["聊天", () => stwInfoWindow(this,false,"聊天")], ["名片来信", () => stwInfoWindow(this,false,"名片来信")],
      ["背包宠物", () => { this.settingsPage = "care"; this.openSettings(); }],
      ["自动加点", () => { this.settingsPage = "points"; this.openSettings(); }],
    ]) {
      const button = element("button", name, grid, { type: "button" });
      button.onclick = action;
      if (target) {
        const page = this.pages.get(target);
        page.button = button;
        button.setAttribute("aria-controls", page.section.id);
      }
    }

    const talk = this.pages.get("talk").section;
    for (const type of ["input","change"]) talk.addEventListener(type,e=>e.stopPropagation());
    const picker = element("div","",talk,{class:"stw-phrases"});
    const draft = this.chatDraft = element("input", "", talk, {type:"text", maxlength:120,
      "data-stw":"185-1197", "aria-label":"聊天草稿", placeholder:"选择短语或输入一句话", autocomplete:"off"});
    const hint = this.chatHint = element("output", "", talk, { role: "status" });
    const insert = phrase => {
      if (draft.value.length + phrase.length > 120) {
        hint.textContent = "草稿最多 120 个字符。";
        return;
      }
      stwSpeechStop(this);
      draft.value += phrase;
      this.teamSession?.speech?.view?.sync();
      hint.textContent = "";
      draft.focus();
    };
    stwPhrasePicker(this,picker,insert,talk);
    draft.oninput = () => {
      hint.textContent = "";
      stwSpeechStop(this);
      this.teamSession?.speech?.view?.sync();
    };
    const line = element("div","",talk,{class:"sa-stw-grid"});
    const fill = element("button", "填入聊天栏", line, {type:"button",title:"送到游戏输入框，核对频道后按回车发送"});
    const send = element("button","附近发送",line,{type:"button",title:"立即向附近发送普通文字"});
    send.onclick = () => {
      if (!this.powered || !this.key || !send.isConnected) return;
      stwSpeechSend(this,performance.now());
      hint.textContent = this.teamSession?.speech?.status || "";
    };
    const launch = this.chatShortcut = element("button","聊天",talk,{type:"button"});
    launch.onclick = () => stwInfoWindow(this,false,"聊天");
    const stop = this.chatStop = element("button","停止自动说话",talk,{type:"button"});
    stop.hidden = true;
    stop.onclick = () => stwSpeechStop(this);
    draft.onkeydown = event => {
      if (event.key === "Enter" && !event.isComposing) {
        event.preventDefault();
        fill.click();
      }
    };
    fill.onclick = () => {
      const text = draft.value.trim();
      if (!text || /[\r\n]/.test(text)) {
        hint.textContent = "请填写单行文字。";
        return;
      }
      const color = this.phrasePicker.color.value;
      const error = this.host.fillChatDraft?.(text,color === "" ? undefined : Number(color));
      if (error !== "") {
        hint.textContent = error || "聊天栏暂不可用。";
        return;
      }
      stwSpeechStop(this);
      draft.value = hint.textContent = "";
      this.togglePanel(false);
    };
    this.syncStwTools = () => {
      this.syncStwBattle();
      const { field, battle, cursor, gameTime, status: player } = this.host.state();
      this.syncCaption(player);
      if (this.placeFloor !== field?.floor) {
        this.bookmarkFloor = null;
        this.bookmarkNote.textContent = this.bookmarkTitle.value = "";
        for (const input of this.bookmarkCoords) input.value = "";
        this.refreshBookmarks("");
      }
      this.deleteBookmark.disabled = !!battle || !this.bookmarks.some(p=>p.id===this.bookmarkList.value);
      const details = this.host.details?.();
      const text = [
        "游戏状态　" + (battle ? "战斗中" : field?.self ? (this.lastScriptResult?.text === this.status ? "待命" : this.status) : "未登录"),
        "当前坐标　" + (field?.self ? field.self.x + ", " + field.self.y : "—"),
        "鼠标位置　" + (cursor ? cursor.x + ", " + cursor.y : "—"),
        "身上现金　" + (details?.inventory?.gold ?? "—"),
        "游戏时间　" + (gameTime || "—"),
      ].join("\n");
      if (status.textContent !== text) status.textContent = text;
      const state = this.host.getStwOptions?.();
      for (const [key, { input, flags }] of options) {
        input.checked = !!state?.[key];
        input.disabled = !this.host.setStwOption || !state || flags && !state.flagsReady;
      }
      this.mapSwitch.setAttribute("aria-pressed", String(!!state?.minimap));
      pending.hidden = !!state?.flagsReady;
      fill.disabled = !state?.chatReady || !this.host.fillChatDraft;
    };
  }

  policyToggle(parent, label, key) {
    const row = element("label", "", parent, { class: "sa-assist-check" });
    const input = element("input", "", row, { type: "checkbox" });
    element("span", label, row);
    input.onchange = () => { this.policy[key] = input.checked; this.savePolicy(); };
    return input;
  }

  // STW #102: an explicit display change starts on 主控 or 地图 + 主控.
  // Automatic resizing preserves the page in use and any pending actions.
  setColumnMode(stage, single, explicit) {
    this.singleColumn = explicit ? {matches:single} : this.autoColumns;
    stage.dataset.stwLayout = single ? "single" : "double";
    if (explicit) {
      if (!single) this.selectPage("map");
      this.selectPage("general");
    }
    if (this.pages?.size) this.syncPaneTabs();
    if (this.serverTask?.replyBy) this.render(); // turning the phone can hide the script page
    this.ensureCatalog(); // or show it for the first time since logging in
  }

  // #186 uses a SysTreeView32, not the #150 script editor. The tree
  // selects catalog IDs; the same form owns validation and all commands.
  mountScriptRunner(route) {
    const runner = element("div", "", route, {class:"stw-runner"});
    const row = (tag, id, text, parent = runner, attrs = {}) =>
      element(tag, text, parent, {"data-stw":"186-" + id, ...attrs});
    const map = row("div", 1042, "地图：");
    const pos = row("div", 1045, "坐标：");
    const tree = row("div", 1516, "", runner, {class:"stw-script-tree",role:"group","aria-label":"脚本目录"});
    const status = row("div", 1539, "");
    const command = row("div", 1203, "");
    const buttons = element("div", "", runner, {class:"stw-script-buttons"});
    const run = row("button", 1043, "运行", buttons, {type:"button"});
    const pause = row("button", 1044, "暂停", buttons, {type:"button"});
    const stop = row("button", 1047, "停止", buttons, {type:"button"});
    const choose = element("button", "任务设置", runner, {type:"button",class:"stw-open-tasks"});
    choose.onclick = () => this.openTasks();
    const available = () => this.powered && !this.tasks && !this.settings?.open && leftVisible(this,"script");
    run.onclick = () => {
      if (!available() || run.disabled || this.run || this.serverTask) return;
      this.activatePage("script");
      const choice = this.catalog?.find(e => e.id === this.catalogID);
      if (!choice || this.catalogSelect.value !== choice.id || this.startButton.disabled) return;
      // A missing prerequisite or per-task config must be visible first.
      if (choice.reason || choice.fillItems?.length || choice.id === "fishing-training-140" ||
          !playerScript(choice) || this.gameGuide?.panel.open) return this.openTasks();
      this.startButton.click();
    };
    this.pressAsRead(pause, () => { if (available() && !pause.disabled) this.pauseButton.onclick(); });
    stop.onclick = () => { if (available() && !stop.disabled) this.stopButton.onclick(); };
    this.syncScriptLocation = field => {
      const title = "地图：" + (field?.floor != null ? [field.floorName,field.floor].filter(x=>x!=null).join(" ") : "—");
      const xy = "坐标：" + (field?.self ? field.self.x + ", " + field.self.y : "—");
      if (map.textContent !== title) map.title = map.textContent = title;
      if (pos.textContent !== xy) pos.textContent = xy;
    };

    // Defer the many leaf controls until a folder is expanded. A catalog
    // update invalidates old handlers even if a different entry has the same title.
    let folders = new Map(), branches = new Map(), leaves = new Map(), active;
    this.rebuildScriptTree = entries => {
      const previous = folders;
      folders = new Map();
      leaves = new Map();
      branches = new Map();
      active = undefined;
      tree.replaceChildren();
      const names = new Map();
      for (const e of entries) if (playerScript(e)) names.set(e.title, (names.get(e.title) || 0)+1);
      for (const entry of entries) {
        if (!playerScript(entry)) continue;
        const [category, path] = scriptFolder(entry);
        let parent = tree;
        const ancestors = [];
        for (const name of [category,path].filter(Boolean)) {
          const key = JSON.stringify([category, ancestors.length, name]);
          if (!folders.has(key)) {
            const box = element("details", "", parent);
            element("summary", name, box);
            const branch = {box, entries:[], ready:false};
            folders.set(key, branch);
            box.ontoggle = () => {
              if (folders.get(key) !== branch || !box.open || branch.ready) return;
              branch.ready = true;
              for (const e of branch.entries) {
                const label = names.get(e.title) > 1 ? e.title + " · " + e.id : e.title;
                const option = element("button", label, box, {type:"button", "data-script-id":e.id,
                  title:scriptLabel(e) + " · " + e.id, "aria-pressed":String(active===e.id)});
                leaves.set(e.id, option);
                option.onclick = () => {
                  if (!available() || this.run || this.serverTask || leaves.get(e.id)!==option) return;
                  this.activatePage("script");
                  if (leaves.get(e.id) === option) this.selectCatalogScript(e.id);
                };
              }
            };
            box.open = !!previous.get(key)?.box.open;
          }
          const branch = folders.get(key);
          ancestors.push(branch);
          parent = branch.box;
        }
        ancestors.at(-1).entries.push(entry);
        branches.set(entry.id, ancestors);
      }
      if (!branches.size) element("span","暂无可选脚本",tree);
    };
    this.syncScriptRunner = (reply) => {
      const task = this.serverTask, local = this.run;
      const busy = !!(task || local);
      const id = task?.id || local?.routeID || (!busy && this.catalogID);
      const choice = id && this.catalog?.find(e => e.id === id);
      if (active !== id) {
        leaves.get(active)?.setAttribute("aria-pressed","false");
        active = id;
        for (const branch of branches.get(id) ?? []) {
          branch.box.open = true;
          branch.box.ontoggle();
        }
        leaves.get(id)?.setAttribute("aria-pressed","true");
      }
      this.syncScriptLocation(this.host.state().field);
      const result = !busy && this.lastScriptResult;
      const completed = result && (!choice || choice.id === result.id);
      const title = task?.title || choice?.title || (local && labels[local.mode]) || (completed && result.title) || "未选择脚本";
      status.textContent = status.title = title;
      const line = this.scriptProgress.textContent || (busy ? this.status : completed ? result.detail : choice ? scriptAvailability(choice).label : "—");
      command.textContent = command.title = "当前指令：" + (reply ? reply + " · " : "") + line;
      run.disabled = busy || !choice || this.catalogSelect.value !== id || !choice.native && !choice.steps?.length;
      pause.disabled = stop.disabled = !busy;
      pause.textContent = this.pauseButton.textContent;
      tree.inert = busy;
      const relevant = this.guardEnabled.checked || sceneryRoutes.get(id)?.guard || id === "capture:74" ||
        /近藏|愿藏|守桥/.test([choice?.title,choice?.purpose,choice?.reason,task?.detail].join(" "));
      this.taskGuard.hidden = !relevant;
      if (this.guardFor !== id) {
        this.guardFor = id;
        this.taskGuard.open = !!relevant;
      }
    };
  }

  // Reparent the live form controls. A second picker would have its own
  // selection and could submit a different route from the one previewed.
  openTasks() {
    if (!this.powered || this.panel.hidden || this.tasks || this.settings.open) return;
    this.info?.close();
    const previous = this.page, left = this.leftPage;
    this.selectPage("script");
    const win = element("dialog", "", this.hud, {class:"sa-assist-settings stw-tasks", "aria-label":"任务设置"});
    const title = element("div", "", win, {class:"sa-assist-heading"});
    element("strong", "任务设置", title);
    const close = element("button", "×", title, {type:"button", "aria-label":"关闭"});
    const body = element("form", "", win, {class:"sa-assist-settings-body", novalidate:""});
    body.append(this.routeFields);
    win.append(this.panelActions);
    const submit = this.startButton;
    body.id = "sa-stw-task-form";
    submit.setAttribute("form",body.id);
    body.oninput = this.panel.oninput;
    body.onchange = this.panel.onchange;
    body.onsubmit = e => {
      if (this.tasks !== win || !win.open || e.submitter !== submit) return e.preventDefault();
      this.panel.onsubmit(e);
    };
    this.tasks = win;
    close.onclick = this.closeTasks = () => {
      if (this.tasks !== win) return;
      this.tasks = this.closeTasks = null;
      this.cancelTargetCheck();
      this.clearEarlyRecovery();
      this.gameGuide.panel.open = false;
      submit.removeAttribute("form");
      this.pages.get("script").pane.append(this.routeFields);
      this.panel.append(this.panelActions);
      win.close();
      win.remove();
      if (this.page === "script" && previous !== "script") {
        if (left !== "script") this.selectPage(left);
        this.selectPage(previous);
      } else this.render();
    };
    win.onkeydown = e => {
      e.stopPropagation();
      if (e.key === "Escape" && !e.isComposing) { e.preventDefault(); close.click(); }
    };
    win.oncancel = win.onclose = close.onclick;
    win.showModal();
  }

  mountSettings(parent) {
    const dialog = this.settings = element("dialog", "", parent, { class: "sa-assist-settings", "aria-label": "辅助设置" });
    const heading = element("div", "", dialog, { class: "sa-assist-heading" });
    element("strong", "辅助设置", heading);
    const close = element("button", "×", heading, { type: "button", "aria-label":"关闭", title:"关闭" });
    close.onclick = () => dialog.close();
    const tabs = element("nav", "", dialog, { class: "sa-assist-tabs", "aria-label": "设置分类" });
    const body = element("div", "", dialog, { class: "sa-assist-settings-body" });
    const pages = new Map();
    // Use the six tabs from the supplied 1.13 UI, not the five labels at 42AFF8.
    const primary = [["stw","战斗动作"], ["recovery","平时设置"], ["hunt","捕捉宠物"],
      ["watch","异常处理"], ["parcel","邮寄宠物"], ["supply","自动送气"]];
    const extra = [["speech","说话设置"], ["team","队伍邮件"], ["care","背包宠物"],
      ["profiles","方案"], ["advice","调参"], ["petswap","自动换宠"], ["points","自动加点"]];
    for (const [id, label] of [...primary, ...extra]) {
      const button = element("button", label.slice(0, 2), tabs, { type: "button", "aria-label": label, title:label });
      element("span", label.slice(2), button, { class:"stw-tab-suffix" });
      const section = element("section", "", body, { class: "sa-assist-page", "aria-label": label });
      section.dataset.stwPage = id;
      pages.set(id, { button, section });
      button.onclick = () => this.selectSettingsPage(id);
    }
    this.settingsMore = element("select", "", tabs, {"aria-label":"更多设置"});
    element("option", "更多", this.settingsMore, {value:""});
    for (const [id,label] of extra) {
      pages.get(id).button.hidden = true;
      element("option", label, this.settingsMore, {value:id});
    }
    this.settingsMore.onchange = () => this.selectSettingsPage(this.settingsMore.value || "stw");
    this.settingsPages = pages;
    this.settingsTitle = heading.querySelector?.("strong");
    pages.get("recovery").section.classList.add("sa-assist-recovery");
    const recovery = pages.get("recovery").section;
    const field = stwGroup(recovery, "其它设定");
    const limits = stwGroup(recovery, "体力下限（%）");
    const pause = stwGroup(recovery, "遇敌与用药（%）");
    const policyFields = new Map();
    const option = (parent, key, label, type = "checkbox", max = 95) => {
      if (parent === recovery) {
        if (["spirits","medicine","stwMP","waterBreath"].includes(key)) parent = field;
        else if (["healHP","petHP","separateRideHP","rideHP","keepMP"].includes(key)) parent = limits;
        else parent = pause;
      }
      const row = element("label", label, parent, { class: type === "checkbox" ? "sa-assist-check" : "" });
      const input = element("input", "", row, type === "number" ? { type, min: "0", max } : { type });
      input.onchange = () => {
        if (stwTaskPlan(this)?.field) this.bypassStwPlan();
        this.policy[key] = type === "checkbox" ? input.checked : Math.max(0, Math.min(max, Math.trunc(Number(input.value) || 0)));
        if (type === "number") input.value = this.policy[key];
        if (key === "pauseEncounterHP" || key === "resumeEncounterHP") {
          this.policy.resumeEncounterHP = Math.max(this.policy.pauseEncounterHP + 1, this.policy.resumeEncounterHP);
          for (const [field, name] of policyFields) {
            if (name === "resumeEncounterHP") field.value = this.policy.resumeEncounterHP;
          }
        }
        this.savePolicy();
      };
      policyFields.set(input, key);
    };
    for (const [id, fields] of [
      ["recovery", [["stwMP", "平时补气低于", "number", 100],
        ["spirits", "平时贫血精灵"], ["medicine", "平时物品补血"], ["waterBreath", "水下自动吃鱼鳃草"],
        ["healHP", "人物体力", "number"], ["petHP", "战宠体力", "number"],
        ["separateRideHP", "骑宠单独设置"], ["rideHP", "骑宠体力", "number"],
        ["limitMedicineHP", "仅重伤时用补血药"],
        ["medicineHP", "人物用药低于", "number"], ["petMedicineHP", "战骑用药低于", "number"],
        ["keepMP", "施法保留气力", "number"],
        ["pauseEncounterHP", "暂停遇敌（0 关）", "number", 99],
        ["resumeEncounterHP", "恢复遇敌", "number", 100]]],
      ["petswap", [["petSwap", "等待状态智能上战"], ["petSwapHP", "战宠体力低于此百分比时换宠（0 关闭）", "number"],
        ["petSwapLoyalty", "战宠忠诚度低于此值时换宠（0 关闭）", "number", 100], ["petSwapDown", "上一场倒下的，下一场前换一只能战斗的"],
        ["petSwapRide", "允许换掉同时乘骑的出战宠物（它仍然是骑宠）"]]],
    ]) {
      for (const args of fields) option(pages.get(id).section, ...args);
    }
    // Preserve the independent hard stop and allow clearing a legacy destination.
    this.hp = stwNumber(field,"停止体力 (%)",this.profile.hp,100);
    this.hp.min = "1";
    this.hp.onchange = () => {
      if (!Number.isInteger(Number(this.hp.value)) || this.hp.value < 1 || this.hp.value > 100) this.hp.value = this.profile.hp;
      this.readProfile();
    };
    this.clearPoint = element("button","改为原地遇敌",field,{type:"button"});
    this.clearPoint.hidden = true;
    this.clearPoint.onclick = () => { this.profile.destination = null; this.readProfile(); };
    this.fieldTools = element("fieldset", "", recovery, {class:"sa-stw-field-tools"});
    this.fieldItems = element("div", "", recovery, {class:"stw-timed"});
    // Preserve saved restrictions. Opening the sheet never grants permission to use a different item.
    const links = element("div","",recovery,{class:"stw-recovery-links"});
    const fieldBag = this.fieldBag = element("div","",recovery,{class:"stw-field-bag"});
    fieldBag.hidden = true;
    for (const [label,target,section] of [
      ["叠加、卸装与用药","care","背包整理"], ["自动丢弃","care","自动丢弃"],
      ["组队与队友控制","team","队伍"], ["寄送与回信","team","名片补给"],
    ]) {
      element("button",label,links,{type:"button"}).onclick = () => {
        if (!this.settings.open || this.settingsPage!=="recovery" || !this.powered) return;
        if (target === "care") {
          const hide = !fieldBag.hidden && fieldBag.dataset.group === section;
          fieldBag.hidden = hide;
          if (hide) return;
          if (!fieldBag.firstElementChild) renderStwCare(fieldBag,this,true);
          fieldBag.dataset.group = section;
          fieldBag.querySelector('[data-stw-section="'+section+'"]')?.click();
          fieldBag.scrollIntoView({block:"nearest"});
          return;
        }
        this.selectSettingsPage(target);
        this.settingsPages.get(target).section.querySelector('[data-stw-section="'+section+'"]')?.click();
      };
    }
    const supplies = element("details", "", recovery);
    this.supplySummary = element("summary", "战外用药", supplies);
    this.mountRecoveryChoices(element("div", "", supplies));
    const help = element("details", "", recovery);
    element("summary", "恢复顺序与用药条件", help);
    this.recoveryHint = element("small", "", help);
    this.swapHint = element("small", "", pages.get("petswap").section);
    dialog.addEventListener("keydown", (event) => {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        dialog.close();
      }
    });
    dialog.addEventListener("close", () => {
      fieldBag.hidden = true;
      fieldBag.replaceChildren();
      this.syncClassic?.();
    });
    this.policyFields = policyFields;
  }

  // #199, 4101B0..410365. The manual StatUp path spends one point.
  // Never predict a debit or retry a timed-out, unacknowledged spend.
  renderStatPlan(page) {
    page.replaceChildren();
    const root = stwGroup(page, "自动加点");
    const key = this.key, status = this.host.state().status;
    const current = () => this.powered && key && this.key === key && page.contains(root) &&
      this.settings.open && !page.hidden;
    const names = ["体力", "腕力", "耐力", "速度"];
    // Goals and order are a preference. Spending is armed anew every login.
    const saved = this.policy.points, whole = (v,min,max,other) =>
      Number.isInteger(v) && v >= min && v <= max ? v : other;
    element("small", "目标为基础属性。顺序小的先加，同序按体、腕、耐、速。目标 0 跳过。", root);
    const columns = element("div","",root,{class:"sa-stw-point-row stw-point-head"});
    for (const title of ["属性","当前","目标","顺序"]) element("span",title,columns);
    const rows = stwStatKeys.map((k,i) => {
      const row = element("div", "", root, {class:"sa-stw-point-row"});
      element("span", names[i], row);
      element("output", String(status?.[k] ?? 0), row);
      const goal = stwNumber(row,"目标",this.statPlan?.goals[i] ?? whole(saved?.goals?.[i],0,999,0),999);
      const rank = stwNumber(row,"顺序",this.statPlan?.ranks[i] ?? whole(saved?.ranks?.[i],1,4,i+1),4);
      goal.setAttribute("aria-label",names[i]+"目标");
      rank.setAttribute("aria-label",names[i]+"顺序");
      rank.min = 1;
      goal.onchange = rank.onchange = () => {
        if (!current()) return;
        this.stopStatPlan("设置已改，请重新开启。");
        this.policy.points = { goals: rows.map(([x]) => whole(Number(x.value),0,999,0)),
          ranks: rows.map(([,x],n) => whole(Number(x.value),1,4,n+1)) };
        this.savePolicy();
      };
      return [goal,rank];
    });
    const enabled = this.pointsToggle = stwBox(root, "本次登录自动加点", !!this.statPlan, "199-1569");
    this.pointsNote = element("output", this.pointsResult || "", root, {role:"status"});
    element("small", "会使用现有及新获得的升级点。开始服务端任务或收到异常回执时停止。", root);
    enabled.onchange = () => {
      if (!current()) return;
      if (!enabled.checked) return this.stopStatPlan("已停止自动加点。");
      const st = this.host.state().status;
      const goals = rows.map(([x])=>Number(x.value)), ranks = rows.map(([,x])=>Number(x.value));
      if (this.serverTask || !st || !this.host.spendPoint || this.pointsWait > performance.now() ||
          !goals.every(x=>Number.isInteger(x) && x>=0 && x<=999) ||
          !ranks.every(x=>Number.isInteger(x) && x>=1 && x<=4) ||
          !goals.some((v,i)=>v>(st[stwStatKeys[i]] ?? 0)))
        return this.stopStatPlan("请在任务外设置未达目标及顺序 1 至 4，并等待上次加点结算。");
      const detail = names.map((name,i)=>name+" "+(st[stwStatKeys[i]] ?? 0)+" → "+goals[i]+"（顺序 "+ranks[i]+"）")
        .filter((_,i)=>goals[i]>(st[stwStatKeys[i]] ?? 0)).join("、");
      if (!confirm(detail+"。现有 "+(st.points ?? 0)+" 点及本次登录新获得的点数都可用于加点，无法撤回。确定开启？"))
        return this.stopStatPlan("已取消。");
      this.statPlan = {goals,ranks,level:st.level,trans:st.trans};
      this.pointsNote.textContent = this.pointsResult = "关闭设置后逐点执行。";
    };
  }

  stopStatPlan(reason) {
    this.statPlan = null;
    this.pointsResult = reason;
    if (this.pointsToggle) this.pointsToggle.checked = false;
    if (this.pointsNote) this.pointsNote.textContent = reason;
  }

  tickStatPlan(now) {
    const plan = this.statPlan;
    if (!plan || !this.powered || !this.key) return;
    if (this.serverTask) return this.stopStatPlan("任务已接管，停止自动加点。");
    const d = this.host.details?.() ?? {}, st = d.status;
    if (st && (plan.trans !== st.trans || st.level < plan.level)) return this.stopStatPlan("角色阶段变化，停止自动加点。");
    if (plan.pending) {
      const {key, before, left} = plan.pending;
      const landed = !!st && (st[key] ?? 0) === before + 1 && (st.points ?? 0) === left - 1;
      // Frames stop while a phone is locked or the tab is hidden. The first
      // gap per point may settle a receipt that landed meanwhile, or wait one
      // more second for a queued one. Past any other deadline a match is too
      // late to go on to the next point. Never send the point again.
      const gap = now - plan.pending.seen > 1000, first = gap && !plan.pending.resumed;
      if (landed && (first || !gap && now < this.pointsWait)) {
        plan.pending = null;
        this.pointsWait = 0;
        this.pointsResult = "加点已确认，剩余 " + (left-1) + " 点。";
        if (this.pointsNote) this.pointsNote.textContent = this.pointsResult;
      } else if (first) {
        plan.pending.resumed = true;
        this.pointsWait = now + 1000;
      } else if (gap || now >= this.pointsWait) {
        this.stopStatPlan("加点未确认，已停止。请核对职业上限和点数。");
      }
      if (plan.pending) plan.pending.seen = now;
      return;
    }
    const ready = !this.settings?.open && !this.guard &&
      !this.teamSession?.permit && !this.stwWatch?.blocked && !this.fieldSpell?.pending &&
      !this.careSession?.pending && stwCareIdle(this,d,true);
    if (!ready) return;
    let best = -1;
    for (const [i,key] of stwStatKeys.entries()) {
      if ((st[key] ?? 0) < plan.goals[i] && (best < 0 || plan.ranks[i] < plan.ranks[best])) best = i;
    }
    if (best < 0) return this.stopStatPlan("已达到加点目标。");
    if (!(st.points > 0)) return;
    const key = stwStatKeys[best];
    if (!this.host.spendPoint?.(best)) return this.stopStatPlan("当前无法加点，已停止。");
    plan.pending = {key,before:st[key] ?? 0,left:st.points,seen:now};
    this.pointsWait = now + 1000;
  }

  // STW #131-1570. Only the character menu's server-provided field
  // skills are eligible. The interval and authorization last one login.
  renderFieldTools() {
    const root = this.fieldTools;
    root.replaceChildren();
    element("legend", "平时魔法与清屏", root);
    const key = this.key;
    const current = () => this.powered && key && key === this.key && this.settings.open &&
      this.settingsPage === "recovery" && root.contains(clear);
    const clear = stwNumber(root, "自动清屏（场，0 关）", this.policy.clearBattles ?? 0, 999);
    clear.setAttribute("data-stw","131-1482");
    clear.onchange = () => {
      if (!current()) return;
      this.policy.clearBattles = Math.min(999, Math.max(0, Math.trunc(Number(clear.value) || 0)));
      clear.value = this.policy.clearBattles;
      this.clearCount = 0;
      this.savePolicy();
    };
    const choices = this.host.state().status?.professionFieldSkills ?? [];
    const spell = this.fieldSpell;
    const pick = stwSelect(root, "平时魔法", spell?.slot ?? "", [["","请选择职业技能"],
      ...choices.map(x=>[x.slot ?? 0, x.name + " · " + x.mp + " 气"])], "131-1570");
    const interval = stwNumber(root, "间隔（秒）", spell?.seconds ?? 180, 3600);
    interval.min = 1;
    const active = this.fieldToggle = stwBox(root, "本次登录定时施放", !!spell, "131-field-enable");
    const note = this.fieldNote = element("output", this.fieldResult || "", root, {role:"status"});
    element("small", choices.length ? "只使用人物菜单可用的平时技能，开启后首次立即尝试。耗气以游戏结算为准。" :
      "当前角色没有可用的平时职业技能。", root);
    pick.disabled = !choices.length;
    active.disabled = !spell && !choices.length;
    pick.onchange = interval.onchange = () => {
      if (current()) this.stopFieldSpell("设置已改，请重新开启。");
    };
    active.onchange = () => {
      if (!current()) return;
      if (!active.checked) return this.stopFieldSpell("已停止定时施放。");
      const skill = choices.find(x=>String(x.slot ?? 0) === pick.value);
      const seconds = Number(interval.value);
      if (!skill || !(skill.mp > 0) || !Number.isInteger(seconds) || seconds < 1 || seconds > 3600)
        return this.stopFieldSpell("请选择可用技能，间隔为 1 至 3600 秒。");
      if (!confirm("本次登录每 " + seconds + " 秒使用「" + skill.name + "」，每次消耗 " + skill.mp + " 气。现在开启？"))
        return this.stopFieldSpell("已取消。");
      this.fieldSpell = {slot:skill.slot ?? 0, name:skill.name, mp:skill.mp, seconds, next:0};
      note.textContent = this.fieldResult = "关闭设置后，在地图上施放。";
    };
  }

  stopFieldSpell(reason) {
    this.fieldSpell = null;
    this.fieldResult = reason;
    if (this.fieldToggle) this.fieldToggle.checked = false;
    if (this.fieldNote) this.fieldNote.textContent = reason;
  }

  tickFieldSpell(now) {
    const job = this.fieldSpell;
    if (!job || !this.powered || !this.key) return;
    const { field, status, battle, blocked, manual } = this.host.state();
    const skill = status?.professionFieldSkills?.find(s => (s.slot ?? 0) === job.slot);
    if (!skill || skill.name !== job.name || skill.mp !== job.mp)
      return this.stopFieldSpell("职业技能已变化，已停止。");
    if (job.pending) {
      if (battle || now >= job.pending.until) return this.stopFieldSpell("未确认耗气，已停用。请核对人物状态。");
      if (status !== job.pending.status && (status.mp ?? 0) === job.pending.before - job.mp) {
        job.pending = null;
        this.fieldResult = "已观察到对应耗气，等待下次施放。";
        if (this.fieldNote) this.fieldNote.textContent = this.fieldResult;
      }
      return;
    }
    if (now < job.next || !field?.self || manual || field.target || field.self.moving?.(now) || field.locked || field.waitingWarp || battle || blocked ||
        this.settings?.open || this.guard || this.serverTask || this.run && (this.run.mode !== "train" || this.run.paused) ||
        this.stwWatch?.blocked || this.careSession?.pending || this.teamSession?.permit || this.drops ||
        this.pendingEquip?.length || !Number.isFinite(status.mp) || status.mp < job.mp) return;
    const before = status.mp;
    if (!this.host.useFieldSkill?.(job.slot)) { job.next = now + 500; return; }
    job.pending = {status, before, until:now + 8000};
    job.next = now + job.seconds * 1000;
    this.fieldResult = "已申请「" + job.name + "」，等待耗气。";
    if (this.fieldNote) this.fieldNote.textContent = this.fieldResult;
  }

  mountRecoveryChoices(page) {
    page.classList.add("sa-assist-supplies", "sa-assist-page");
    const search = this.supplySearch = element("input", "", page, {
      type: "search", "aria-label": "搜索补给", placeholder: "搜名称、说明或装备名，如 回复药 大",
    });
    search.oninput = () => this.refreshRecoveryChoices();
    this.supplyFields = new Map();
    for (const [key, label] of recoveryKinds) {
      const row = element("label", label, page);
      const select = element("select", "", row, { "aria-label": label });
      const note = element("small", "", row);
      this.supplyFields.set(key, { select, note });
      select.onchange = () => {
        if (!this.settings.open || this.settingsPage !== "recovery" || !this.key || !select.selectedOptions[0]) return;
        this.policy[key] = select.value;
        this.policy[key + "Label"] = select.selectedOptions[0].textContent;
        this.savePolicy();
        this.refreshRecoveryChoices();
      };
    }
    this.supplyStatus = element("small", "", page);
    element("small", "只限战外恢复。选定的药品用完后不换同类药。名称#备注精确查找，空格同时匹配，| 表示任选。", page);
  }

  refreshRecoveryChoices() {
    if (!this.supplyFields) return;
    const p = this.policy;
    const items = this.host.details?.()?.inventory?.items ?? [];
    const query = this.supplySearch.value.trim();
    const signature = JSON.stringify([query, items, p.recovery, p.medicine, p.spirits,
      recoveryKinds.map(([key]) => [p[key], p[key + "Label"]])]);
    if (signature === this.supplySignature) return;
    this.supplySignature = signature;
    for (const [key, { select, note }] of this.supplyFields) {
      const current = p[key] || "";
      const choices = recoveryChoices(items, key);
      const selected = choices.find(c => c.key === current);
      select.replaceChildren();
      element("option", "自动选择", select, { value: "" });
      if (current && !selected) {
        element("option", "缺少 · " + (p[key + "Label"] || "已指定补给"), select, { value: current });
      }
      let matches = 0;
      for (const choice of choices) {
        const match = matchesSupply(choice, query);
        if (match) matches++;
        if (match || choice.key === current) element("option", choice.label, select, { value: choice.key });
      }
      select.value = current;
      note.textContent = current && !selected ? "当前缺少，保留选择" :
        query ? `找到 ${matches} 种` : current ? "" : `可选 ${choices.length} 种`;
      select.title = selected?.label || select.selectedOptions[0].textContent;
    }
    const count = recoveryKinds.filter(([key]) => p[key]).length;
    this.supplySummary.textContent = count ? "战外用药 · 已限定 " + count + " 项" : "战外用药";
    this.supplyStatus.textContent = p.recovery
      ? `战外恢复已开 · 精灵${p.spirits ? "开" : "关"} · 道具${p.medicine ? "开" : "关"}`
      : "自动恢复已关，可在「副控」开启。";
  }

  updateRecoveryHint() {
    if (!this.recoveryHint) return;
    const p = this.policy;
    for (const [input, key] of this.policyFields) {
      if (key === "medicineHP" || key === "petMedicineHP") input.disabled = !p.limitMedicineHP;
      if (key !== "rideHP") continue;
      input.disabled = !p.separateRideHP;
      if (input.disabled || input !== document.activeElement) input.value = p.separateRideHP ? p.rideHP : p.petHP;
    }
    const order = p.spirits && p.medicine ? "先用药，再尝试精灵" :
      p.spirits ? "只用精灵" : p.medicine ? "只用道具" : "未启用精灵或道具";
    const notes = [p.recovery ? "自动恢复已开" : "自动恢复已关，可在「副控」开启",
      `人物 → 战宠 → 骑宠，达到或低于血线时${order}`];
    if (p.medicine && p.limitMedicineHP) notes.push(`补血还需满足恢复线，人物低于 ${p.medicineHP}%、宠物低于 ${p.petMedicineHP}% 才能吃药。0 表示禁用，体气同补仅按补血设置使用，暂停练级也不越线`);
    if (p.separateRideHP) notes.push(`战骑同宠按较高的 ${Math.max(p.petHP, p.rideHP)}% 处理一次`);
    if (p.spirits) notes.push("精灵耗气见「人物」装备栏，保留的气力不用于施法");
    if (p.medicine) notes.push("未指定药时，补血看说明中的「耐久力」并排除阿布的水，补气用气力回复药、阿布的水或气力肉");
    if (p.medicine && p.stwMP > 0) notes.push(`优先补气，低于 ${p.stwMP} 点时用药`);
    if (p.pauseEncounterHP > 0) notes.push(`练级按遇敌暂停和恢复线停走，暂停时补血线至少为 ${p.resumeEncounterHP}%`);
    const text = notes.join("。") + "。";
    if (this.recoveryHint.textContent !== text) this.recoveryHint.textContent = text;
  }

  updateSwapHint() {
    if (!this.swapHint) return;
    const { hp: needHP, loyalty } = standbyLimits(this.policy);
    const needLoyalty = loyalty ? `、忠诚度至少 ${loyalty}` : "";
    this.swapHint.textContent = `在「人物」页点宠物前的彩色方块，切到「待」。替补需体力至少 ${needHP}%${needLoyalty}。仅战斗外换宠，间隔至少 1 分钟。`;
  }

  openSettings() {
    this.closeTasks?.();
    if (!this.powered) return;
    this.info?.close();
    this.updateSwapHint();
    this.tactics = stwActionsOnly(this.policy.stwActions, this.policy.stw);
    for (const [input, key] of this.policyFields) {
      if (input.type === "checkbox") input.checked = this.policy[key];
      else input.value = this.policy[key];
    }
    this.updateRecoveryHint();
    this.selectSettingsPage(this.settingsPage ?? "stw");
    if (!this.settings.open) this.settings.showModal();
    // While the dialog was closed, the scroll container had no layout box.
    const body = this.settings.querySelector?.(".sa-assist-settings-body");
    if (body) body.scrollTop = 0;
  }

  selectSettingsPage(id) {
    if (!this.settingsPages.has(id)) id = "stw";
    this.settingsPage = id;
    this.fieldBag.hidden = true;
    this.fieldBag.replaceChildren();
    this.showRosters = null;
    this.settings.dataset.category = id;
    if (this.settingsTitle) this.settingsTitle.textContent = "战斗设置";
    this.settingsMore.value = this.settingsPages.get(id).button.hidden ? id : "";
    const body = this.settings.querySelector?.(".sa-assist-settings-body");
    if (body) body.scrollTop = 0;
    for (const [key, { button, section }] of this.settingsPages) {
      button.setAttribute("aria-pressed", String(key === id));
      section.hidden = key !== id;
      if (section.hidden && ["stw", "hunt", "watch", "parcel", "supply"].includes(key)) section.replaceChildren();
    }
    if (id === "recovery") {
      this.refreshRecoveryChoices();
      this.renderFieldTools();
      this.fieldItems.replaceChildren();
      const key = this.key;
      stwTimedSettings(this.fieldItems, this, () => this.settings.open && this.key === key && this.settingsPage === id);
    }
    if (id === "points") this.renderStatPlan(this.settingsPages.get(id).section);
    if (id === "watch") {
      const page = this.settingsPages.get(id).section;
      const {conditions,box,panels} = renderStwWatch(page, this);
      const rosters = renderStwRosters(page, this);
      const show = stwSections(page, [["条件监测",conditions,box], ["战斗名单",rosters]]);
      rosters.open = true;
      this.showRosters = () => show(1);
      stwSections(conditions, [["库存",panels[0],panels[3]], ["装备",panels[1]], ["补给",panels[2]],
        ["队伍",panels[4]], ["人宠",panels[5]]]);
    }
    if (id === "speech") renderStwSpeech(this.settingsPages.get(id).section, this);
    if (id === "parcel" || id === "supply")
      renderStwTeam(this.settingsPages.get(id).section, this, id === "parcel" ? "邮寄宠物" : "自动送气");
    if (id === "team") renderStwTeam(this.settingsPages.get(id).section, this);
    if (id === "care") renderStwCare(this.settingsPages.get(id).section, this);
    if (id === "profiles") renderStwProfiles(this.settingsPages.get(id).section, this);
    if (id === "advice") renderStwAdvice(this.settingsPages.get(id).section, this);
    if (id === "stw") renderStwSettings(this.settingsPages.get(id).section, this);
    if (id === "hunt") {
      const page = this.settingsPages.get(id).section, key = this.key;
      page.replaceChildren();
      const marker = element("div", "", page);
      stwHuntSettings(marker, this, () => this.settings.open && !page.hidden && page.contains(marker) && this.key === key);
    }
  }

  renderTactics(pet, page) {
    page.replaceChildren();
    const choices = this.host.actionChoices(pet);
    const rules = this.policy.stw;
    const character = this.key;
    const who = pet ? "战宠" : "人物";
    const plan = stwTaskPlan(this);
    if (plan) element("small", "任务临时使用「" + plan.name + "」。此处为个人设置，修改出招后改用个人设置。", page);
    element("small", pet ? "先检查指定补血技和抓宠，未命中再检查首动、一般行动和技能槽 0。" :
      "首动未命中，继续检查补气、复活、补血、抓宠和一般行动。次轮不补做首动。", page);
    if (pet && choices.length === 1) element("small", "设定出战宠物后可选它的技能。", page);
    for (const [key, label] of [[pet ? "petFirst" : "first", "首回合"], [pet ? "petThen" : "then", "后续回合"]]) {
      const group = element("fieldset", "", page, { class: "sa-stw-tactic", "data-action": key });
      element("legend", who + " · " + label, group);
      const action = element("select", "", element("label", "行动", group), { "aria-label": who + label + "行动" });
      const destination = element("label", "目标", group);
      const target = element("select", "", destination, { "aria-label": who + label + "目标" });
      // The STW sheet edits one effective action. Old plans may store a profession
      // or wild escape alongside the ordinary action for the same turn.
      const special = key + "Profession";
      const skill = pet ? null : element("input", "", destination, {
        type:"text", maxlength:40, "aria-label":label + "职业技能", placeholder:"职业技能名"
      });
      const note = element("output", "", group, { role: "status" });
      const same = (a, b) => a.kind === b.kind && a.name === b.name;
      choices.forEach(({ label, kind }, i) => {
        const option = element("option", kind === "auto" ? "跳过此项" : label, action, { value: String(i) });
        if (kind === "auto") option.setAttribute("data-skip", "");
      });
      if (skill) {
        element("option", "职业技能", action, { value:"profession" });
        element("option", "野外撤退", action, { value:"escape" });
      }
      // A missing spell or pet skill is never
      // silently replaced by the first entry in a new list.
      const saved = this.tactics[key];
      const index = choices.findIndex(c => same(c, saved));
      if (index < 0) element("option", (saved.name || ({ attack: "普通攻击", guard: "防御" })[saved.kind] || "原行动") + "（当前不可用）", action, { value: "-1", disabled: "" });
      const refresh = (i, wanted) => {
        action.value = String(i);
        if (skill) {
          skill.hidden = i !== "profession";
          target.hidden = !skill.hidden;
          if (!skill.hidden || i === "escape") {
            target.replaceChildren();
            target.disabled = true;
            note.textContent = "";
            return;
          }
        }
        const choice = choices[i];
        const targets = choice ? this.host.actionTargets(choice, pet) : [];
        target.replaceChildren();
        for (const [id, text] of targets) element("option", text, target, { value: id });
        const valid = targets.some(([id]) => id === wanted);
        target.value = valid ? wanted : targets[0]?.[0] ?? "";
        target.disabled = targets.length < 2;
        note.textContent = !targets.length ? "当前不可用，保留原设置" :
          !valid ? "原目标不可用，请重新选择" : "";
      };
      const restore = () => {
        const kept = this.tactics[key];
        const value = !pet && rules[special];
        if (skill) skill.value = value && value !== "#escape" ? value : "";
        refresh(value ? value === "#escape" ? "escape" : "profession" :
          choices.findIndex(c => same(c, kept)), kept.target);
      };
      restore();
      const save = () => {
        if (character !== this.key || rules !== this.policy.stw || !this.settings.open ||
            this.settingsPage !== "stw" || page.hidden || page.closest?.("[hidden]") || page.isConnected === false) return;
        if (skill && (action.value === "escape" || action.value === "profession")) {
          const name = skill.value.trim();
          if (action.value === "profession" && (!name || name === "#escape")) {
            restore();
            note.textContent = "未填写职业技能，保留原动作。";
            return;
          }
          this.bypassStwPlan();
          rules[special] = action.value === "escape" ? "#escape" : name;
          this.tactics = this.policy.stwActions = stwActionsOnly(this.tactics, rules);
          this.savePolicy();
          note.textContent = "";
          return;
        }
        const choice = choices[Number(action.value)];
        const live = choice && this.host.actionChoices(pet).find(c => same(c, choice));
        if (!live || !this.host.actionTargets(live, pet).some(([id]) => id === target.value)) {
          restore();
          note.textContent = "技能或目标已变化，未保存。请重新选择。";
          return;
        }
        const { kind, name } = live;
        const current = { kind, name, target: target.value };
        this.bypassStwPlan();
        if (!pet) rules[special] = "";
        this.tactics = this.policy.stwActions = stwActionsOnly({ ...this.tactics, [key]: current }, rules);
        this.savePolicy();
        note.textContent = "";
      };
      if (skill) {
        skill.onchange = save;
        skill.onblur = () => {
          if (action.value === "profession" && !skill.value.trim()) restore();
        };
      }
      action.onchange = () => {
        if (skill && (action.value === "profession" || action.value === "escape")) {
          refresh(action.value);
          if (action.value === "profession" && !skill.value.trim()) {
            note.textContent = "填写技能名后生效。";
            skill.focus();
            return;
          }
          save();
          return;
        }
        const i = Number(action.value);
        refresh(i, choices[i]?.target);
        save();
      };
      target.onchange = save;
    }
  }

  get stwTemporary() { return !!stwTaskPlan(this); }

  bypassStwPlan() {
    this.stwScene = this.stwActivePlan = null;
    const id = this.serverTask?.id || this.run?.routeID;
    if (id) this.stwBypass = id;
  }

  savePolicy() {
    invalidateStwAdvice(this);
    this.updateRecoveryHint();
    this.updateSwapHint();
    if (this.key) try { localStorage.setItem(`${this.key}.policy`, JSON.stringify(storedRecoveryPolicy(this.policy))); } catch { /* optional persistence */ }
    this.syncPolicy();
    this.syncView();
  }

  get powered() { return this.entered && this.requested; }

  enterWorld(name) {
    if (this.entered || !name) return;
    this.entered = true;
    if (this.loginPower) {
      this.loginPower.hidden = true;
      this.loginOff.hidden = true;
    }
    this.character(name);
    // Status can arrive before the field. character() then sees the same key.
    this.commitStwMigration();
    this.syncPolicy();
    this.ensureCatalog(); // a panel left open shows the script page from the start
  }

  commitStwMigration() {
    if (!this.powered || !this.key || this.pendingStwMigration !== this.key) return;
    this.pendingStwMigration = "";
    try { localStorage.setItem(this.key + ".policy", JSON.stringify(storedRecoveryPolicy(this.policy))); }
    catch { /* storage may be unavailable; keep the projection for this session */ }
  }

  leaveWorld() {
    this.character("");
    this.visible(false, true);
    this.entered = false;
    // Returning to character selection does not grant another power choice.
    if (this.loginPower) this.loginPower.hidden = this.loginOff.hidden;
  }

  // Only gate player movement input. Route walking and encounter mode
  // remain under their respective controllers.
  protectsPoint() {
    if (this.serverTask) return this.serverTask.state === "running" &&
      !!(this.serverTask.protectPoint || this.policy.protectPoint);
    return !!(this.run && !this.run.paused && this.policy.protectPoint);
  }

  syncPolicy() {
    this.syncEarlyRecovery();
    if (!this.key) return;
    if (!this.entered) return;
    if (!this.powered) {
      if (this.sentPolicy !== "off") {
        this.sendPolicy({regularEncounters:true, hunt:"", healHP:0, petHP:0, keepMP:0,
          medicine:false, spirits:false, waterBreath:false, pauseEncounterHP:0, petSwap:false});
        this.sentPolicy = "off";
        this.lastHunt = "";
      }
      return;
    }
    const p = stwEffectiveRecovery(this), run = this.run;
    const routeHunt = run?.mode === "route" && run.steps[run.cursor]?.op === "hunt";
    const screening = run?.mode === "train" && (stwScreening(this) ||
      this.stwHunt?.stopFull && this.host.state().slots === false);
    const hunt = run && !run.readyAt && !run.paused && !this.careHold && !screening && (routeHunt || run.mode !== "route" && run.cursor >= run.steps.length)
      ? p.stationary ? "stationary" : "patrol" : "";
    // A server predating restricted supplies must not interpret a
    // restricted selection as permission to use any medicine or spirit.
    const capped = p.recovery && p.medicine && p.limitMedicineHP;
    const restrictMedicine = p.recovery && p.medicine && !capped && (p.fieldHPKey || p.fieldMPKey);
    const restrictSpirit = p.recovery && p.spirits && p.fieldSpiritKey;
    const config = { regularEncounters: !p.reduce, hunt, healHP: p.recovery ? p.healHP : 0,
      ...(p.recovery && p.separateRideHP ? { separateRideHP: true, rideHP: p.rideHP } : {}),
      ...(p.recovery ? { stwField: true, stwMP: p.stwMP } : {}),
      petHP: p.recovery ? p.petHP : 0, keepMP: p.recovery ? p.keepMP : 0,
      medicine: p.recovery && p.medicine && !restrictMedicine && !capped, spirits: p.recovery && p.spirits && !restrictSpirit,
      ...(capped ? { limitMedicineHP: true, medicineHP: p.medicineHP, petMedicineHP: p.petMedicineHP,
        limitedHPKey: p.fieldHPKey || "", limitedMPKey: p.fieldMPKey || "" } : {}),
      ...(restrictMedicine ? { fieldHPKey: p.fieldHPKey || "", fieldMPKey: p.fieldMPKey || "" } : {}),
      ...(restrictSpirit ? { fieldSpiritKey: p.fieldSpiritKey } : {}),
      waterBreath: p.recovery && p.waterBreath,
      pauseEncounterHP: p.pauseEncounterHP, resumeEncounterHP: Math.max(p.pauseEncounterHP + 1, p.resumeEncounterHP),
      petSwap: p.petSwap, petSwapHP: p.petSwapHP, petSwapLoyalty: p.petSwapLoyalty, petSwapDown: p.petSwapDown, petSwapRide: p.petSwapRide,
      petSwapOrder: preferredSlots(p.petSwapOrder) };
    const fingerprint = JSON.stringify(config);
    if (fingerprint === this.sentPolicy) return this.renewEarlyRecovery();
    const first = !this.sentPolicy && !this.policyReapplied;
    this.sentPolicy = fingerprint;
    if (hunt !== this.lastHunt) {
      if (hunt === "stationary" && run?.mode === "train") this.lastQuickRequest = performance.now();
      this.lastHunt = hunt;
    }
    this.sendPolicy(config);
    // Applying any settings voids the offers made before them. After login the
    // first catalog is on its way already, so ask again only once it is known.
    this.earlyStale = this.earlySpent = this.catalog;
    if (!first) this.renewEarlyRecovery();
  }

  sendPolicy(config) {
    const link = this.host.connection?.() ?? null;
    if (!this.policySeries || this.policyLink !== link) {
      this.policyLink = link;
      this.policySeries = policySeries();
      this.policyCount = 0;
    }
    this.policyId = this.policySeries + "." + ++this.policyCount;
    this.policyState = "pending";
    this.policyWaitUntil = performance.now() + policyConfirmMs;
    this.host.configure?.({ ...config, recoveryPolicyId: this.policyId });
  }

  cancelTargetCheck() {
    const pending = this.checkingTarget || this.preparingRoute;
    if (!pending) return;
    if (this.message?.textContent === pending.message) this.message.textContent = "";
    this.checkingTarget = this.preparingRoute = null;
  }

  togglePanel(open) {
    if (open && !this.powered) return;
    if (!open) {
      this.closeTasks?.();
      this.info?.close();
      this.cancelTargetCheck();
      this.clearEarlyRecovery();
    } else stwLoadPlaces(this);
    this.panel.hidden = !open;
    this.placeBattleLog?.();
    if (open) { this.syncView(); this.questProgressChanged(); this.ensureCatalog(); }
    this.toggle.setAttribute("aria-expanded", String(open));
  }

  syncPaneTabs() {
    const single = this.singleColumn?.matches;
    const visible = single ? this.page : this.leftPage;
    this.panel.dataset.scriptVisible = String(visible === "script");
    for (const [id, page] of this.pages) {
      const selected = id === (visible === "player" || visible === "party" ? "secondary" : visible);
      if (id === "general") page.button.disabled = !single;
      page.button?.setAttribute("aria-pressed", String(selected));
    }
  }

  // The server sends the scripts only when asked, and logging in again clears
  // them while the page stays chosen (#2822). Ask once when they come into view.
  // An empty answer counts. A request lost or overtaken by a new map or task may
  // be made again.
  ensureCatalog() {
    if (this.powered && this.key && leftVisible(this, "script") && !this.catalogComing() &&
        (this.catalog === this.catalogBlank || this.catalogAsked)) this.askCatalog();
  }

  // The server returns the checkSeq of a request with its answer. Price, launch
  // and resume checks count up from 1 and can start a script. Plain requests
  // count down from -1 and only refresh the list. Never reuse a number, so an
  // answer to an earlier request, map or login matches nothing.
  catalogSeq = 0;
  catalogAsked = 0; // the newest plain request while unanswered
  catalogAskedUntil = 0;
  // Set when the map or the task changed after the newest request was made.
  catalogOutdated = false;

  askCatalog() {
    this.catalogAsked = --this.catalogSeq;
    this.catalogAskedUntil = performance.now() + 8000;
    this.catalogOutdated = false;
    this.host.requestCatalog?.(this.catalogAsked);
  }

  catalogComing() {
    return !!this.catalogAsked && !this.catalogOutdated && performance.now() < this.catalogAskedUntil;
  }

  activatePage(id) {
    if (id === this.page) return id === "script" ? this.ensureCatalog() : undefined;
    this.cancelTargetCheck();
    this.page = id;
    this.panel.dataset.side = this.pages.get(id).side;
    this.syncPaneTabs();
    this.message.textContent = "";
    this.render();
    // Focus moving between two open columns only retries a missing list.
    if (id === "script") this.ensureCatalog();
  }

  selectPage(id) {
    const turned = id !== this.page;
    if (id === "map" || id === "talk") stwLoadPlaces(this);
    const side = this.pages.get(id).side;
    if (side === "left") this.leftPage = id;
    else this.rightPage = id;
    for (const [key, page] of this.pages) {
      if (page.side !== side) continue;
      page.section.hidden = key !== id;
    }
    this.pages.get(id).pane.scrollTop = 0;
    this.activatePage(id);
    if (id === "script" && turned && !this.catalogComing()) this.askCatalog();
    if (id === "report") this.syncQuickReport();
    if (id === "secondary") this.syncWorkshop?.();
    if (id === "party" || id === "player") this.renderDetails();
  }

  preparationSeq = 0;

  beginPreparation(id, message, route = "") {
    const pending = { id, message, checkSeq: ++this.preparationSeq, until: performance.now() + 8000, hub: route === "hub" };
    this.checkingTarget = route ? null : pending;
    this.preparingRoute = route ? pending : null;
    this.message.textContent = message;
  }

  expirePreparation(refresh = false) {
    const pending = this.checkingTarget || this.preparingRoute;
    if (!pending) return;
    const expired = performance.now() > pending.until;
    if (!expired && !(refresh && this.preparingRoute)) return;
    this.checkingTarget = this.preparingRoute = null;
    if (this.message?.textContent !== pending.message) return;
    this.message.textContent = this.page === "script" && this.catalogID === pending.id &&
      this.catalogSelect.value === pending.id && !this.run && !this.serverTask
      ? (expired ? "准备检查超时" : "目录已刷新，路线检查已取消") + "。请再点运行重试。" : "";
  }

  submitNative(chosen) {
    if (chosen.reason || chosen.fillItems?.length || confirmsMaterials(chosen) || gardenLinks.has(chosen.id)) return this.checkTarget(chosen);
    return this.startNative(chosen);
  }

  inspectSelection() {
    const chosen = this.catalog?.find(e => e.id === this.catalogID);
    if (!chosen || this.run || this.serverTask || this.page !== "script" || this.panel.hidden ||
        this.catalogSelect.value !== chosen.id || this.gameGuide?.panel.open || !this.host.requestCatalog) return;
    // Replace even a pending launch check with a fresh read-only request.
    this.cancelTargetCheck();
    this.inspection.textContent = "";
    this.beginPreparation(chosen.id, "只检查条件，未启动…");
    this.checkingTarget.inspect = true;
    this.host.requestCatalog(this.checkingTarget.checkSeq);
  }

  checkTarget(chosen) {
    if (!this.host.requestCatalog) return this.prepareTarget(chosen);
    this.beginPreparation(chosen.id, "正在核对背包和任务进度…");
    this.host.requestCatalog(this.checkingTarget.checkSeq);
  }

  prepareTarget(chosen) {
    if (chosen.gaps?.some((g) => g.kind === "return_hub") && this.host.planScripts) {
      this.beginPreparation(chosen.id, "正在核对回村方式和费用…", "hub");
      this.host.planScripts({ action: "hub", parts: [chosen.id], checkSeq: this.preparingRoute.checkSeq });
      return;
    }
    if (chosen.fillItems?.length) return this.startNative(chosen, true);
    if (!chosen.reason) {
      if (confirmsMaterials(chosen)) return this.startNative(chosen);
      if (confirm(`「${scriptLabel(chosen)}」条件已满足，现在运行？`)) return this.startNative(chosen);
      return;
    }
    if (chosen.startAnyway) return this.startNative(chosen);
    const text = preparationText(chosen);
    if (chosen.gaps?.some((g) => g.kind === "start") && this.host.planScripts) {
      this.beginPreparation(chosen.id, "正在查找能接到起点的路线…", "prepare");
      this.host.planScripts({ action: "prepare", parts: [chosen.id], checkSeq: this.preparingRoute.checkSeq });
      return;
    }
    if (chosen.id === "quest:eden-white-radish") return alert(text);
    alert(text + "\n请按提示准备好，再点运行。已保留当前目标。");
  }

  mountEarlyRecovery(chosen) {
    if (!trainingCampaign(chosen)) {
      this.earlyRecovery = null;
      return;
    }
    // syncEarlyRecovery drops the tick when a refresh brings a new offer.
    if (this.earlyRecovery?.id !== chosen.id) this.earlyRecovery = earlyRecoveryChoice(chosen.id);
    this.syncEarlyRecovery();
    this.catalogDetails.append(this.earlyRecovery.root);
    // The settings may have changed while another script was selected.
    if (this.earlyStale === this.catalog) this.syncPolicy();
  }

  // The server issues a one-use offer with each training row. Without one
  // there is no choice to make and training starts on the default terms. A
  // blocked row or a fill order cannot carry the choice either, and a running
  // or paused task already has its terms.
  earlyRecoveryRow(id) {
    const row = this.catalog?.find(e => e.id === id);
    return this.serverTask || !trainingCampaign(row) || row.reason || row.fillItems?.length ? null : row;
  }

  earlyRecoveryOffer(id) {
    // Settings still waiting for the server's answer cannot back an offer.
    if (this.policyId && this.policyState !== "applied") return "";
    const row = this.catalog === this.earlySpent ? null : this.earlyRecoveryRow(id);
    return typeof row?.earlyFieldRecoveryId === "string" ? row.earlyFieldRecoveryId : "";
  }

  syncEarlyRecovery() {
    const terms = earlyRecoveryKey(stwEffectiveRecovery(this));
    if (terms !== this.earlyTerms) {
      // The server gave or withheld the offers in this catalog under other
      // settings, and drops them when these arrive. The catalog is of no
      // further use for this choice, with or without an offer in it.
      if (this.earlyTerms !== undefined) this.earlyStale = this.earlySpent = this.catalog;
      this.earlyTerms = terms;
    }
    const early = this.earlyRecovery;
    if (!early) return;
    const token = this.earlyRecoveryOffer(early.id), key = token && terms;
    if (key !== early.key || token !== early.token) {
      early.dropped ||= early.box.checked;
      early.box.checked = false;
    }
    Object.assign(early, { key, token });
    early.note.hidden = !key || !early.dropped;
    early.root.hidden = !key;
  }

  // Runs after the settings are sent. It asks once for each stale catalog, so
  // a server that never makes offers is not asked again and again.
  renewEarlyRecovery() {
    if (!this.earlyStale || this.earlyStale !== this.catalog || !this.earlyTerms ||
      !this.earlyRecoveryRow(this.earlyRecovery?.id)) return;
    this.earlyStale = null;
    if (leftVisible(this, "script")) this.askCatalog();
  }

  // Only the server's answer to the settings sent last counts (#2709). A
  // catalog, an older answer or a rate error confirms nothing.
  reportPolicy(message) {
    if (!this.policyId || message.recoveryPolicyId !== this.policyId) return;
    if (message.applied !== true) return this.refusePolicy();
    this.policyState = "applied";
    this.earlySpent = this.catalog; // sent before these settings applied
    if (this.earlyStale) this.earlyStale = this.catalog; // not asked again yet
    this.renewEarlyRecovery();
    this.render();
  }

  // Say so and wait: neither the settings nor the task is sent again on its
  // own, and a consent given before this no longer counts.
  refusePolicy() {
    this.policyState = "refused";
    this.policyReapplied = false;
    this.clearEarlyRecovery();
    this.earlySpent = this.catalog;
    this.render();
  }

  // The player asked to send the settings again. This starts and resumes
  // nothing, and the offer in the next catalog needs a new tick.
  reapplyPolicy() {
    if (!["refused", "late"].includes(this.policyState) || !this.powered || !this.key) return;
    this.policyReapplied = true;
    this.sentPolicy = "";
    this.syncPolicy();
    this.render();
  }

  // blockedByPolicy holds a control until the server has confirmed the settings
  // sent last on this connection. Without that answer training could run under
  // settings the player has not seen take effect. The server checks the
  // settings for its training campaign only, so judge the script being started
  // or continued. A supply run made for training has another id, but the
  // server names the settings when it pauses one. Nothing is queued: once the
  // settings are confirmed the player presses again.
  blockedByPolicy({ id, pauseKind }) {
    if (!campaignScript(id) && pauseKind !== "recovery_policy" || this.policyConfirmed()) return false;
    const text = this.policyHeldText();
    this.updatePolicyHeld(text);
    this.policyHeld = text;
    if (this.message) this.message.textContent = text;
    return true;
  }

  policyConfirmed() {
    return this.policyState === "applied" && this.policyLink === (this.host.connection?.() ?? null);
  }

  policyHeldText() {
    return this.policyConfirmed() ? "恢复设置已生效，刚才的操作尚未执行，请再点一次。"
      : ["refused", "late"].includes(this.policyState) ? "尚未执行。请先点「重新应用设置」。"
      : "尚未执行，正在等待服务器确认恢复设置。确认后请再点一次。";
  }

  // Keep the reason a control was held current, wherever it is still showing.
  updatePolicyHeld(text) {
    const old = this.policyHeld;
    if (!old || old === text) return;
    if (this.message?.textContent === old) this.message.textContent = text;
    if (this.resumeError === old) this.resumeError = text;
    this.policyHeld = text;
  }

  controlWithPolicy(command) {
    this.updatePolicyHeld("");
    this.policyReapplied = false;
    this.host.controlTask(this.policyId ? { ...command, recoveryPolicyId: this.policyId } : command);
  }

  renderPolicyNotice() {
    this.updatePolicyHeld(this.policyHeldText());
    if (!this.policyNotice) return;
    const state = this.policyState, held = this.serverTask?.state === "paused";
    const unapplied = state === "refused" || state === "late";
    const next = held ? "确认生效后，再点「继续」。" : "需要提前恢复时请重新勾选，再点运行。";
    this.policyNoticeText.textContent = state === "refused"
      ? (held ? "恢复设置没有在服务器生效，任务已暂停。" : "恢复设置没有在服务器生效，请求未执行。") + "请先点「重新应用设置」。"
      : state === "late" ? "还没收到服务器确认，恢复设置可能没有生效。请点「重新应用设置」。"
      : this.policyReapplied ? (state === "applied" ? "恢复设置已生效，没有自动执行任务。" : "正在等待服务器确认恢复设置。") + next : "";
    this.policyNotice.hidden = !this.policyNoticeText.textContent;
    this.policyReapply.hidden = !unapplied;
  }

  clearEarlyRecovery() {
    const early = this.earlyRecovery;
    if (early) early.box.checked = early.dropped = false;
  }

  takeEarlyRecovery(chosen) {
    const early = this.earlyRecovery;
    if (!early) return "";
    this.syncEarlyRecovery();
    const agreed = early.id === chosen.id && !!early.key && early.box.checked === true &&
      chosen.earlyFieldRecoveryId === early.token;
    this.clearEarlyRecovery();
    return agreed ? early.token : "";
  }

  // startNative starts a server-run entry after the confirmations it needs.
  // With fill, the confirmed fill order (#636) runs first and the entry
  // starts once it has bought everything; an entry whose gaps are not fatal
  // may start anyway after the player confirms. Returns the command sent.
  startNative(chosen, fill = false) {
    if (!chosen) return null;
    const custom = chosen.id === "fishing-training-140";
    if (custom && !this.trainingForm) throw new Error("请打开自选练级并确认目标");
    const training = custom ? this.trainingForm.read(this.host.details()) : {};
    // Read once per attempt. A cancelled or repeated start needs a new choice.
    const earlyRecovery = this.takeEarlyRecovery(chosen);
    if (!training) return null;
    if (this.blockedByPolicy({ id: chosen.id })) return null;
    const gaps = scriptGapView(chosen);
    const order = fill ? gaps.fill : null;
    if (chosen.reason && !order && !gaps.startAnyway) throw new Error(chosen.reason);
    if (order && !confirm(preparationText(chosen) + "\n\n" + fillPrompt(order, `开始「${chosen.title}」`))) return null;
    if (chosen.reason && !order && !confirmAttempt(chosen)) return null;
    const confirmRebirth = chosen.rebirth && confirm(chosen.rebirth) ? chosen.rebirth : "";
    if (chosen.rebirth && !confirmRebirth) return null;
    const confirmPet = !!chosen.confirmPet;
    if (confirmPet && !confirm("这个任务会向 NPC 交付指定宠物。继续运行？")) return null;
    const heroCampaign = chosen.id === "quest:hero-island-campaign";
    const garuna = chosen.id === "quest:garuna-bon" || chosen.id === "quest:garuna-paru";
    const confirmItems = chosen.materialIDs ?? [];
    const materialNames = chosen.materials?.length ? chosen.materials.join("、") : confirmItems.map((id) => `道具 ${id}`).join("、");
    const supplyOrder = isSupplyOrder(chosen.id);
    if (confirmsMaterials(chosen)) {
      const dreamDelivery = /^quest:dream-deliver-[123]$/.test(chosen.id) && confirmItems.length === 1 && confirmItems[0] === 2603;
      const prompt = chosen.id === "quest:shell-flower"
        ? `确认向日美子交出${materialNames}，换取仙尼亚的花？进入英雄岛、在哥亚山领取和交付回信都要随身带贝壳。交出后需重新取得。`
        : chosen.id === "quest:dream-trip"
        ? `按进度向老人领光、按时段进洞并挑战卡卡金宝。确认交出${materialNames}？仙人会收走全部同类物品，持有多件时停止。本次只送一趟。先见之光登出会消失，放弃重接可能扣 1 点魅力。`
        : chosen.id === "quest:golden-antelope"
        ? `${[13067, 13047].includes(confirmItems[0]) && [13065, 13045].includes(confirmItems[1]) ? "先使用一张达那羽毛，保留五兄弟的宠物和饰品。" : ""}单人按进度借镜、在七层遇敌、交眼领衣并还原镜换摩娜西普。确认消耗以下物品？${materialNames}`
        : chosen.id === "quest:yam-trip"
        ? `确认使用一张${materialNames}？保留全队羽毛。`
        : chosen.id === "quest:meng-cave"
        ? chosen.progress
            ? `${chosen.progress}。确认消耗以下物品？${materialNames}`
            : `单人步行过桥时挑战愿藏，七层挑战悟。确认消耗以下羽毛并交还保护石？${materialNames}`
        : chosen.id === "quest:mine-certificate"
        ? `将单人入坑，按进度自动挑战落石、收集矿石。确认交出${materialNames}，换一张采石鉴定书？权利书保留。`
        : chosen.id === "quest:fooba-father"
        ? "确认把一份麻痹解药交给小孩的父亲，换取阿萨Lv3鸣子？"
        : chosen.id === "quest:cedar-bracelet"
        ? `赛尚会收走${materialNames}，给你杉的手环和 20000 石币。英雄岛涛之圣石也需要这张证。确认交证换手环？`
        : chosen.id === "quest:dragon-return"
        ? "确认消耗 1 张加加村单人羽毛，从龙洞七楼返回加加村？保留奖励，不自动购票。"
        : /^quest:dragon-(spear|mail|robe)$/.test(chosen.id)
        ? `${chosen.title}。${confirmItems.includes(13071) ? "先消耗 1 张乌鲁力单人羽毛。" : ""}单人领笛打三玉，过关后自动交出${(chosen.materials?.length ? chosen.materials : confirmItems.map(id => "道具 " + id)).filter((_, i) => confirmItems[i] !== 13071).join("、")}。三种奖励只能选一件，确认继续？`
        : chosen.id === "quest:four-gems"
        ? `单人跨岛，沿途使用所列羽毛，挑战守桥的愿藏，遇到目标怪时战斗。学者会收走全部同编号的四玉和结晶石，换月光的手镯。确认消耗：${materialNames}？`
        : chosen.id === "quest:compass-prize"
        ? `十楼石像将收走${materialNames}，随机给一件物品。取消可保留勾玉。确认兑奖？`
        : chosen.id === "quest:compass-guardians"
        ? `三楼、六楼过门时各消耗一套勾玉（${materialNames}）。每种只带一枚。十楼兑奖另行确认。继续？`
        : chosen.id === "quest:sadon"
        ? `将挑战尚未取回传家宝的盗贼。老人会收走清单中每种物品的全部副本。确认交出${materialNames}，换取秘药？`
        : chosen.id === "quest:rex-mine"
        ? `${confirmItems.includes(13067) ? "先消耗一张达那村单人羽毛飞往达那村，保留贝壳与卡鲁娜矿石。" : ""}${confirmItems.includes(2535) ? "未过关时会挑战矿工巴卡斯，请先备好战宠。" : ""}按进度使用或交出${materialNames}。领到入场证即停，不会使用或补票。确认继续？`
        : garuna
        ? `${chosen.title}。${confirmItems.includes(13065) ? "先使用一张单人羽毛飞回福尔德村。" : ""}将按当前进度使用或交出${materialNames}，合成卡鲁娜矿石，贝壳保留。确认继续？`
        : chosen.id === "quest:jan-family" && confirmItems.includes(2487)
        ? `未过七楼时会挑战山贼三人组，请先备好战宠。任务将按进度使用以下物品。${materialNames}。确认继续？`
        : dreamDelivery
        ? "开战时不扣道具。战胜守卫后会自动交付，已过守卫则直接交付。仙人会收走背包中全部先见之光，发放一份奖励。确认继续？"
        : `按原生任务条件，这条脚本${heroCampaign ? "可能" : "会"}消耗：${materialNames}。确认继续？`;
      if (!confirm(prompt)) return null;
    }
    const craftTravel = chosen.ticket ? `路线会使用：${chosen.ticket}。` : "";
    const craftBudget = chosen.goldBudget > 0 ? `采购最多 ${chosen.goldBudget} 石币。` : "";
    const confirmCraft = !!chosen.craft && confirm(`${craftTravel}${craftBudget}会消耗 ${chosen.craft} 并加工一次。继续？`);
    if (chosen.craft && !confirmCraft) return null;
    const seaPass = [
      "assa-1145098d514b", "assa-bb8ccc8a4e6c", "assa-75b26f4d29df",
      "s2-ec2677588d7b", "s2-9cefd2582c82", "s2-8c65816a0118",
      "s2-76629b01e337", "s2-d7e9a1734fec", "s2-4904dee9c8af",
      "s2-8d54501c95eb", "s2-034dceffba76", "s2-194e75b3b487",
    ].includes(chosen.id);
    const purchase = chosen.ticket && chosen.goldBudget > 0 && !heroCampaign && chosen.id !== "quest:marju-mail";
    const confirmGold = chosen.goldBudget > 0 && (confirmCraft || confirm(chosen.id === "quest:mm-kel-stock"
      ? `${chosen.purpose} 确认支付 ${chosen.goldBudget} 石币${chosen.ticket ? "并单人使用萨村集体羽毛" : ""}？取消将不启动任务。`
      : chosen.id === "quest:mm-kalu-transfer"
      ? `${chosen.purpose} 确认支付 ${chosen.goldBudget} 石币并使用羽毛？取消将不启动任务。`
      : chosen.id === "quest:mm-blue-stock" || chosen.id === "quest:mm-kel-medicine" || chosen.id === "quest:mm-ford-supply"
      ? `${chosen.purpose} 确认支付 ${chosen.goldBudget} 石币购买补给？取消将不启动任务。`
      : chosen.id === "quest:golden-antelope"
      ? `按缺口购买福村或达那单人羽毛，每根 2000，确认支付 ${chosen.goldBudget} 石币？取消将不启动任务。`
      : chosen.id === "quest:jot-a" || chosen.id === "quest:jot-b"
      ? `加加村每根单人羽毛 2000 石币，含最后备用。确认最多花 ${chosen.goldBudget} 石币补货？`
      : chosen.id === "quest:yam-trip"
      ? `送斧前按缺口购买霍特尔或卡坦单人羽毛，每张 2000 石币。确认支付 ${chosen.goldBudget} 石币？取消将不启动任务。`
      : chosen.id === "quest:meng-cave"
      ? `按缺口补买羽毛（萨村、渔村、霍特尔、卡坦单人各 2000，霍特尔全队 7500），确认支付 ${chosen.goldBudget} 石币？取消将不启动任务。`
      : chosen.id === "quest:marju-mail"
      ? `送信飞到萨村时，花 ${chosen.goldBudget} 石币买一张单人羽毛，留给后续贝壳换花？取消只跳过购买，仍会送信。`
      : chosen.id === "quest:marju-approach"
      ? `到霍特尔商店买一张单人羽毛，确认支付 ${chosen.goldBudget} 石币？到马祖身边后再选送信任务。`
      : chosen.id === "quest:mine-certificate"
      ? `在矿坑柜台购买一本超特级采石权利书，确认支付 ${chosen.goldBudget} 石币？取消将不启动任务。`
      : garuna
      ? `${chosen.goldBudget === 3000 ? "" : "补领贝壳 1200 石币。"}${chosen.goldBudget === 1200 ? "" : "购买缺少的矿石 3000 石币。"}合计 ${chosen.goldBudget} 石币，确认支付？取消将不启动任务。`
      : seaPass
      ? `单人通过南岛海底关卡需要支付 ${chosen.goldBudget} 石币。确认出发？取消将不启动脚本。`
      : purchase && chosen.id === "quest:jan-family" && [13066, 13046].includes(confirmItems[0])
      ? `去程会用掉现有羽毛。确认到奇喀喀村后花 ${chosen.goldBudget} 石币购买一张单人羽毛供返程使用？`
      : purchase
      ? `同意最多花 ${chosen.goldBudget} 石币购买并使用一件「${chosen.ticket}」？已有可用道具时直接使用。`
      : supplyOrder
        ? `${chosen.id.startsWith("quest:sot-") && chosen.progress ? chosen.progress + "\n" : ""}这个脚本会按原生商店报价购买：${(chosen.produces ?? []).join("、")}，合计最多 ${chosen.goldBudget} 石币。允许自动支付？`
      : chosen.id === "native-village-clinic" || chosen.id === "native-charm-recovery"
        ? `这个脚本会按原生报价向${chosen.id === "native-village-clinic" ? "护士支付诊费" : "美容师支付美容费"}，合计最多 ${chosen.goldBudget} 石币。允许自动支付？`
      : chosen.id === "quest:hero-water-stone"
        ? `训练迪欧可能需要向美容师支付最多 ${chosen.goldBudget} 石币提高魅力。允许自动支付？\n取消后仍可运行，遇到需要美容的步骤会暂停。`
        : chosen.id.startsWith("fishing-training-")
        ? `允许本次练级自动回渔村医院治疗？累计最多 ${chosen.goldBudget} 石币。不会主动换装或购买羽毛。${chosen.id.includes("-trio-") || chosen.id.includes("-pets-") ? "带练锁定两只原宠，落马或倒宠请手动恢复阵容。" : training.trainGoals?.slice(1).some(Boolean) ? "按选择轮换出战，宠物被替换时暂停。" : "原有换宠设置仍生效。"}取消后仍可练级，缺少回复手段时暂停。`
        : `这条路线可能需要购买通行道具或支付通行费，合计最多 ${chosen.goldBudget} 石币。允许自动支付？\n取消后仍可运行，遇到需要付费的步骤会暂停。`));
    const ticketPrompt = chosen.id.startsWith("quest:") || chosen.category === "居民任务"
      ? `任务出发或续跑时可能使用背包里的「${chosen.ticket}」。允许脚本按实际进度使用？`
      : `从这里出发会使用一件「${chosen.ticket}」。确认使用？`;
    const confirmTicket = !!chosen.ticket && (confirmCraft || (purchase ? confirmGold : confirm(ticketPrompt)));
    if ((chosen.ticket && !confirmTicket) || ((supplyOrder || seaPass || garuna || chosen.id === "quest:mm-kel-stock" || chosen.id === "quest:mm-blue-stock" || chosen.id === "quest:mm-kel-medicine" || chosen.id === "quest:mm-ford-supply" || chosen.id === "quest:golden-antelope" || chosen.id === "quest:meng-cave" || chosen.id === "quest:yam-trip" || chosen.id === "quest:mine-certificate" || chosen.id === "quest:marju-approach") && chosen.goldBudget > 0 && !confirmGold)) return null;
    this.checkpointQuote = null;
    this.host.takeMovement();
    if (this.checkpointOffer?.id !== chosen.id) this.checkpointOffer = null; // the server drops the offer for another task
    this.stwBypass = null;
    this.serverTask = { id: chosen.id, title: chosen.title, requested: true, replyBy: performance.now() + 8000, state: "running", detail: order ? "请求先补齐再开始" : "请求启动任务" };
    const command = { action: order ? "fill" : "start", id: chosen.id, confirmPet, confirmItems, confirmGold, confirmTicket, confirmCraft, confirmRebirth, goldLimit: confirmGold ? chosen.goldBudget : 0 };
    Object.assign(command, training);
    if (earlyRecovery) Object.assign(command, { earlyFieldRecovery: true, earlyFieldRecoveryId: earlyRecovery });
    // Any start may use up the offers in this catalog. Wait for the next one.
    this.earlySpent = this.catalog;
    if (order) Object.assign(command, { fillItems: order.items, fillGold: order.gold });
    else if (chosen.reason) command.startAnyway = true;
    this.controlWithPolicy(command);
    this.render();
    return command;
  }

  // fillPausedTask answers a pause on a missing item: the confirmed fill
  // order runs, then the task continues.
  fillPausedTask() {
    const task = this.serverTask;
    if (!task || this.run || task === this.fillPending || this.blockedByPolicy(task)) return null;
    const order = task.state === "paused" ? scriptGapView(task).fill : null;
    if (!order || !confirm(preparationText(task) + "\n\n" + fillPrompt(order, `继续「${task.title}」`))) return null;
    if (task !== this.serverTask || this.run || task.state !== "paused") return null;
    const command = { action: "fill", fillItems: order.items, fillGold: order.gold };
    this.fillPending = task;
    this.fillDeadline = performance.now() + 8000;
    if (this.fillButton) this.render();
    this.controlWithPolicy(command);
    return command;
  }

  setFirstPart(id) {
    const changed = (this.firstPart || "") !== (id || "");
    if (changed && this.showUnavailable) {
      // The next leg may start on a map the player hasn't reached yet.
      if (id) {
        if (!this.firstPart) this.beforeChainUnavailable = this.showUnavailable.checked;
        if (this.catalogUse) {
          this.catalogUse.value = "all";
          this.catalogSource.value = "";
        }
        this.catalogSearch.value = this.catalogCategory.value = "";
        if (this.taskPicker) this.taskPicker.value = "";
        this.updateFolders();
        this.showUnavailable.checked = true;
      } else {
        this.showUnavailable.checked = this.beforeChainUnavailable;
        if (this.catalogUse) this.catalogUse.value = "";
      }
    }
    this.firstPart = id;
    this.pendingParts = this.planPreview = null;
    this.planNote = "";
    if (changed && this.showUnavailable) return this.renderCatalog();
    this.renderPlan();
  }

  renderPlan() {
    if (!this.planText) return;
    const first = this.catalog.find((entry) => entry.id === this.firstPart);
    const second = this.catalog.find((entry) => entry.id === this.catalogSelect.value);
    this.planFirst.disabled = !second || second === first;
    this.planNext.hidden = this.planClear.hidden = !first;
    this.planNext.disabled = !second || second === first || !!this.pendingParts;
    this.planNext.textContent = this.planPreview ? "确认连做" : "预览连做";
    const part = (entry) => this.catalog.some((other) => other !== entry && other.title === entry.title)
      ? entry.title + " (" + entry.id + ")" : entry.title;
    this.planText.textContent = first ? [
      "第一段：" + part(first),
      second && second !== first ? "第二段：" + part(second) : "请选择第二段",
      !this.planNote && "暂不可单跑的脚本也可选。预览连做可检查地图衔接和缺物。",
      this.planNote,
    ].filter(Boolean).join(" · ") : this.planNote;
  }

  sendPlan() {
    const second = this.catalogSelect.value;
    if (this.run || this.serverTask || this.pendingParts || !this.firstPart ||
        !second || second !== this.catalogID || second === this.firstPart) return;
    const parts = [this.firstPart, second];
    const planId = this.planPreview;
    if (planId && [dreamEntrance, dreamDay].includes(second) && !confirm(dreamHandoff)) return;
    this.pendingParts = parts;
    this.planPreview = null;
    this.planNote = planId ? "正在确认…" : "正在预览…";
    this.renderPlan();
    this.host.planScripts({ parts, action: planId ? "confirm" : "preview", ...(planId ? { planId } : {}) });
  }

  reportPlan({ parts, gap, preview, started, checkSeq }) {
    if (!this.powered) return;
    this.expirePreparation();
    if (checkSeq && this.preparingRoute?.checkSeq !== checkSeq) return;
    const trip = this.returningFor;
    if (trip && parts?.length === 1 && parts[0] === trip.target && preview?.id === trip.route) {
      if (!started) {
        this.returningFor = null;
        this.message.textContent = gap || "回村未启动，请重新检查。";
      }
      return;
    }
    const search = this.preparingRoute;
    if (search && checkSeq === search.checkSeq && parts?.at(-1) === search.id) {
      this.preparingRoute = null;
      const target = this.catalog.find((e) => e.id === search.id);
      if (!target || this.catalogID !== search.id || this.catalogSelect.value !== search.id ||
          this.page !== "script" || this.panel?.hidden || this.run || this.serverTask) return;
      this.message.textContent = "";
      if (search.hub) {
        if (gap || parts.length !== 1 || !preview?.id?.startsWith("hub-") || !preview.steps?.length) {
          alert(gap || "请自行回渔村，再点运行。");
          return;
        }
        const text = [target.progress, target.reason, preview.title, ...preview.steps,
          `回村最多支付 ${preview.goldBudget ?? 0} 石币，不含原任务补给费用。确认回村？`].filter(Boolean).join("\n");
        if (!confirm(text)) return;
        this.returningFor = { target: search.id, route: preview.id };
        this.host.takeMovement();
        this.host.planScripts({ action: "confirm-hub", parts, planId: preview.id });
        return;
      }
      const legs = parts.slice(0, -1).map(id => this.catalog.find(e => e.id === id));
      if (gap || ![2, 3].includes(parts.length) || new Set(parts).size !== parts.length ||
          legs.some(e => !e || referenceOnly(e)) || !preview?.id || preview.goldBudget || preview.reason || preview.missing?.length) {
        alert(preparationText(target) + "\n" + (gap || "请先到达起点，再点运行。"));
        return;
      }
      const proceed = [dreamEntrance, dreamDay].includes(target.id) ? dreamHandoff : "确认连做？";
      if (!confirm([preparationText(target), ...(preview.needs ?? [])].filter(Boolean).join("\n") + `\n\n先运行${legs.map(e => "「" + scriptLabel(e) + "」").join(" → ")}到达起点，再自动运行「${scriptLabel(target)}」。\n无需支付石币。${proceed}`)) return;
      this.pendingParts = parts;
      this.host.takeMovement();
      this.host.planScripts({ action: "confirm", parts, planId: preview.id });
      return;
    }
    if (!this.pendingParts || parts?.length !== this.pendingParts.length ||
        !this.pendingParts.every((id, i) => id === parts[i])) return;
    this.pendingParts = null;
    if (started) {
      this.setFirstPart("");
      return;
    }
    if (parts.length === 3) {
      this.message.textContent = gap || "中转未启动，请重新检查起点。";
      return;
    }
    const reason = gap || preview?.reason || preview?.missing?.join("、") ||
      (preview?.goldBudget > 0 ? "暂不支持付费连做" : "");
    this.planPreview = !reason && preview?.id;
    this.planNote = [reason, ...(preview?.needs ?? []), ...(preview?.consumes ?? []),
      ...(preview?.chain ?? []).map((step) => step.route),
      this.planPreview ? "石币费用为零，确认后按顺序执行" : ""].filter(Boolean).join(" · ");
    this.renderPlan();
  }

  setCatalog(entries, handoffs = [], checkSeq) {
    if (checkSeq < 0) {
      if (checkSeq !== this.catalogAsked || this.catalogOutdated) return;
      this.catalogAsked = checkSeq = 0; // from here on an ordinary refresh
    } else if (!checkSeq && this.catalogAsked) return; // names no request
    // A normal catalog refresh cannot authorize a checkpoint restart.
    const quote = this.checkpointQuote;
    if (quote && quote.checkSeq === checkSeq) {
      this.checkpointQuote = null;
      if (quote.offer !== this.checkpointOffer || this.run || this.serverTask) return;
      const entry = entries.find(item => item.id === quote.offer.id && item.native);
      try {
        if (!entry || performance.now() >= quote.until) throw new Error("当前报价不可用，请重新点「继续」");
        this.resumeError = "";
        this.startNative(entry);
      } catch (error) {
        this.resumeError = error.message;
      }
      this.render();
      return;
    }
    if (checkSeq && this.checkingTarget?.checkSeq !== checkSeq) return;
    // An offer can disappear after buying, moving or changing inventory.
    // Keep a way back, never infer payment or arm the station on refresh.
    const station = sotOrderStation(this.catalogID);
    if (station && !entries.some(row => row.id === this.catalogID) &&
        this.catalog?.some(row => row.id === this.catalogID && row.native && !referenceOnly(row))) {
      this.sotReturnID = station;
    }
    if (!entries.some(row => row.id === this.sotReturnID && row.native && !referenceOnly(row))) this.sotReturnID = null;
    this.catalog = entries;
    this.rebuildScriptTree?.(entries);
    this.gameGuide?.refresh();
    this.sixthRescue = handoffs.find(h => h.group === "sixth-rescue");
    if (this.firstPart && !entries.some((entry) => entry.id === this.firstPart)) this.setFirstPart("");
    if (this.catalogID && !entries.some((entry) => entry.id === this.catalogID)) {
      this.catalogID = null;
    }
    const previousTask = this.taskPicker.value;
    this.foldedLegs = foldedSceneryParts(entries, [this.catalogID, this.serverTask?.id, this.firstPart]);
    this.taskOptions = taskChoices(entries.filter(e => !this.foldedLegs.has(e.id)), handoffs);
    this.catalogRoles = catalogRoles(entries, this.taskOptions);
    this.taskPicker.replaceChildren();
    element("option", "按任务选脚本", this.taskPicker, { value: "" });
    for (const group of this.taskOptions) element("option", group.label, this.taskPicker, { value: group.title });
    this.taskPicker.hidden = !this.taskOptions.length;
    if (this.taskOptions.some(g => g.title === previousTask)) this.taskPicker.value = previousTask;
    else if (previousTask) this.catalogID = null;
    const category = this.catalogCategory.value;
    const groups = catalogGroups.filter((group) => entries.some((entry) => inFolder(entry, group)));
    this.catalogCategory.replaceChildren();
    element("option", "全部分类", this.catalogCategory, { value: "" });
    for (const group of groups) element("option", group, this.catalogCategory, { value: group });
    this.catalogCategory.value = groups.includes(category) ? category : "";
    this.updateFolders();
    this.renderCatalog();
    this.expirePreparation(true);
    const checking = this.checkingTarget;
    if (!checking) return;
    const selected = this.page === "script" && !this.panel.hidden && !this.run && !this.serverTask &&
      this.catalogID === checking.id && this.catalogSelect.value === checking.id;
    // An ordinary refresh can update the options but cannot authorize preparation.
    if (!checkSeq && selected) return;
    this.checkingTarget = null;
    if (this.message.textContent === checking.message) this.message.textContent = "";
    const target = entries.find((e) => e.id === checking.id);
    if (checkSeq && selected && target && checking.inspect) {
      const bill = target.fillItems?.length ? target.fillGold : target.goldBudget;
      this.inspection.textContent = [preparationText(target), scriptAvailability(target).label,
        bill > 0 && "上限 " + bill + " 石币", "未启动"].filter(Boolean).join(" · ");
      return;
    }
    if (checkSeq && selected && target?.native) this.prepareTarget(target);
  }

  // Select by the catalog ID for both manual choice and recommendations.
  // An empty selection clears the current entry without arming a local route.
  selectCatalogScript(id) {
    if (id !== "" && !this.catalog?.some((entry) => entry.id === id)) return false;
    if (id !== this.catalogID) this.cancelTargetCheck();
    this.offerHaro = false;
    this.catalogID = id || null;
    if (id && ![...this.catalogSelect.options].some((option) => option.value === id)) {
      this.catalogSearch.value = "";
      this.catalogCategory.value = "";
      if (this.catalogUse) {
        this.catalogUse.value = "all";
        this.catalogSource.value = "";
      }
      this.taskPicker.value = "";
      this.updateFolders();
      this.showUnavailable.checked = true;
      this.renderCatalog();
    } else {
      this.catalogSelect.value = id;
      this.describeCatalog();
    }
    return true;
  }

  updateFolders() {
    if (!this.catalogFolder) return;
    const group = this.catalogCategory.value;
    const previous = this.catalogFolder.value;
    const sections = new Set();
    if (group) {
      for (const entry of filterScriptCatalog(this.catalog, "", group, true)) sections.add(scriptFolder(entry)[1]);
    }
    this.catalogFolder.replaceChildren();
    element("option", group ? "全部子类" : "先选分类", this.catalogFolder, { value: "" });
    for (const name of group === "转生" ? sections : [...sections].sort((a,b) => a.localeCompare(b, "zh-CN", { numeric: true }))) element("option", name, this.catalogFolder, { value: name });
    this.catalogFolder.value = sections.has(previous) ? previous : "";
    this.catalogFolder.disabled = sections.size < 2;
  }

  renderCatalog() {
    const group = this.taskOptions.find(g => g.title === this.taskPicker.value);
    this.taskHint.hidden = !group;
    this.taskHint.textContent = group ? group.hint || (group.target ? "查看准备条件后再运行。" : "按当前进度选择一段，完成后停止。") : "";
    const ids = group ? [...group.choices.keys()] : [];
    const searchAll = !group && (this.catalogSearch.value.trim() || this.catalogCategory.value === "旧版参考");
    if (this.playerView) this.playerView.textContent = searchAll ? "不限用途" : "玩家目录";
    const view = this.catalogUse && {
      use: this.catalogUse.value || (searchAll ? "all" : ""),
      source: this.catalogSource.value, roles: this.catalogRoles, folded: this.foldedLegs, selected: this.catalogID,
    };
    const entries = group ? this.catalog.filter(e => group.choices.has(e.id) && catalogListed(e, this.showUnavailable.checked))
      .sort((a, b) => {
        if (!group.ordered && group.choices.get(a.id) === "带路" && group.choices.get(b.id) === "带路") {
          const rank = scriptAvailability(a).rank - scriptAvailability(b).rank;
          if (rank) return rank;
        }
        return ids.indexOf(a.id) - ids.indexOf(b.id);
      })
      : filterScriptCatalog(this.catalog, this.catalogSearch.value,
      this.catalogCategory.value, this.showUnavailable.checked, this.catalogFolder.value, this.taskOptions, view);
    // Task groups ignore the search box. A map or price alone is never an item role.
    const itemIDs = new Set(group ? [] : this.catalogSearch.value.normalize("NFKC").split(/\s+/u)
      .filter(isItemTerm).map(itemTermID).filter(id => id > 0));
    const suggested = group?.suggested && entries.find(e => e.id === group.suggested);
    if (suggested) {
      const locate = element("button", "定位建议 · " + scriptLabel(suggested), this.taskHint, { type: "button" });
      locate.onclick = () => {
        if (this.taskOptions.includes(group) && this.taskPicker.value === group.title) {
          this.selectCatalogScript(suggested.id);
        }
      };
    }
    const counts = new Map();
    for (const entry of this.catalog) counts.set(entry.title, (counts.get(entry.title) ?? 0) + 1);
    const options = document.createDocumentFragment();
    for (const entry of entries) {
      const identity = counts.get(entry.title) > 1 ? [entry.category, entry.maps?.[0], entry.id] : [];
      const role = group?.choices.get(entry.id);
      const title = group?.rewards?.includes(entry.id) ? "连做 · " + scriptLabel(entry) :
        role === "连做" ? "按进度连做" : scriptLabel(entry);
      const status = scriptAvailability(entry).label;
      const usage = !group && view && (playerScript(entry) ? [...(view.roles.get(entry.id) || [])].join("/") :
        entry.category === "片段" ? "片段" : "旧版参考");
      const label = [group?.captions?.get(entry.id), ...searchedItemRoles(entry, itemIDs), role === "连做" ? "" : role, usage,
        oldTransit.has(entry.id) ? "旧服路线" : "", title, !group && scriptSource(entry.id),
        this.firstPart && entry.reason ? "单跑：" + status : status, ...identity,
        !group && rebirthSteps.has(entry.id) ? entry.reason : ""].filter(Boolean).join(" · ");
      element("option", label, options, { value: entry.id, title: label });
    }
    if (journeys.has(group?.handoff) && !["可选带路", "另选"].includes(group.choices.get(this.catalogID))) {
      this.catalogID = entries.some(e => e.id === group.target) ? group.target : null;
    }
    // A refreshed or filtered catalog never arms the first available script.
    if (this.catalogID === undefined && entries.length) this.catalogID = null;
    // Never leave a different, hidden script armed after changing filters.
    if (this.catalogID && !entries.some((entry) => entry.id === this.catalogID)) this.catalogID = null;
    const pending = this.checkingTarget || this.preparingRoute;
    if (pending && this.catalogID !== pending.id) this.cancelTargetCheck();
    this.catalogSelect.replaceChildren(options);
    this.catalogSelect.value = this.catalogID ?? "";
    const ready = entries.filter((entry) => !entry.reason).length;
    this.catalogCount.textContent = entries.length ? `${entries.length} 项 · 可直接运行 ${ready} 项` :
      this.showUnavailable.checked ? "没有匹配的脚本" : "没有匹配项，可勾选显示未满足条件的脚本";
    this.catalogSelect.hidden = !entries.length;
    this.describeCatalog();
  }

  // Keep the route back through nested ingredients. Revisiting an ancestor
  // unwinds the path instead of creating a cycle.
  visitSource(target) {
    const path = this.sourcePath?.at(-1) === this.catalogID ? this.sourcePath : [this.catalogID];
    const previous = path.indexOf(target);
    this.sourcePath = previous < 0 ? [...path, target] : path.slice(0, previous + 1);
    this.selectCatalogScript(target);
  }

  sourceOrigin() {
    if (!this.sourcePath?.length) return null;
    if (this.sourcePath.at(-1) !== this.catalogID) {
      this.sourcePath = null;
      return null;
    }
    const valid = new Map(this.catalog.filter(row => row.native && !referenceOnly(row)).map(row => [row.id, row]));
    this.sourcePath = this.sourcePath.filter(id => valid.has(id));
    if (this.sourcePath.length < 2 || this.sourcePath.at(-1) !== this.catalogID) {
      this.sourcePath = null;
      return null;
    }
    return valid.get(this.sourcePath.at(-2));
  }

  describeCatalog() {
    this.setFirstPart(this.catalogID === "" ? "" : this.firstPart);
    const chosen = this.catalog.find((entry) => entry.id === this.catalogID);
    this.manualRoute.setAttribute("aria-pressed", String(this.catalogID === ""));
    this.catalogDetails.replaceChildren();
    element("legend", "相关信息", this.catalogDetails);
    if (this.inspection) this.inspection.textContent = "";
    if (this.inspectButton) this.inspectButton.disabled = !chosen || !this.host.requestCatalog ||
      this.catalogSelect.value !== chosen.id;
    if (this.catalogID !== null) this.sotReturnID = null;
    const origin = this.sourceOrigin();
    if (chosen) {
      element("strong", scriptLabel(chosen), this.catalogDetails);
      if (chosen.id === "fishing-training-140") {
        const details = this.host.details();
        if (this.trainingForm?.key !== rosterKey(details)) this.trainingForm = trainingEditor(details);
        this.catalogDetails.append(this.trainingForm.root);
      } else {
        this.trainingForm = null;
      }
      this.mountEarlyRecovery(chosen);
      if (chosen.products?.length) {
        const products = chosen.products.map(p => p.name + "（#" + p.id + "）").join("、");
        element("div", "目标产物：" + products, this.catalogDetails);
      }
      const maps = chosen.maps?.length ? `地图：${chosen.maps.join("、")}` : "";
      const filtered = this.catalogSelect.value !== chosen.id ? "当前选择在筛选结果之外" : "";
      const lines = [scriptFolder(chosen).join(" › "), scriptAvailability(chosen).label, filtered, maps, chosen.progress, chosen.purpose, chosen.reason];
      const handoff = manualGateHint(chosen);
      if (handoff) lines.push(handoff);
      if (chosen.native && preparationHints.has(chosen.id)) lines.push(preparationHints.get(chosen.id));
      const gate = banditGates.get(chosen.id);
      if (gate) lines.push("到站后面向守卫，手动说「" + gate[1] + "」过关。");
      element("small", chosen.id, this.catalogDetails);
      const related = relatedScriptChoices(chosen.id, this.catalog, this.sixthRescue);
      if (origin) {
        // Keep any warning on a curated link, e.g. trading away a permit.
        const label = related.find(link => link.target === origin.id)?.label || scriptLabel(origin);
        const back = element("button", "返回原目标 · " + label, this.catalogDetails, { type: "button" });
        back.onclick = () => this.visitSource(origin.id);
      }
      const sources = materialSourceChoices(chosen, this.catalog, related);
      for (const { target, label } of [...related, ...sources]) {
        if (target === origin?.id) continue;
        const link = element("button", label, this.catalogDetails, { type: "button" });
        link.onclick = () => this.visitSource(target);
      }
      element("div", lines.filter(Boolean).join(" · "), this.catalogDetails);
      if (chosen.goldBudget > 0) element("div", `运行费用上限：${chosen.goldBudget} 石币`, this.catalogDetails);

    } else {
      this.earlyRecovery = null;
      // The return itself disappears from the catalog after landing.
      if (this.offerHaro && this.catalog.some(row => row.id === "quest:haro-herb" && row.native && !row.reason)) {
        const next = element("button", "查看塔姆塔姆的草药（从加加步行前往）", this.catalogDetails, { type: "button" });
        next.onclick = () => {
          if (this.offerHaro && this.catalogID === null) this.selectCatalogScript("quest:haro-herb");
        };
      }
      const step = this.catalog.find(row => row.id === this.sotReturnID);
      if (step) {
        element("div", "返程票报价已撤下，请核对背包和本站进度。", this.catalogDetails);
        const back = element("button", "返回本站 · " + scriptLabel(step), this.catalogDetails, { type: "button" });
        back.onclick = () => {
          if (this.catalogID === null && this.sotReturnID === step.id) this.selectCatalogScript(step.id);
        };
      } else {
        element("div", "请选择现成任务或带路路线。", this.catalogDetails);
      }
    }
    const contract = scriptContractView(chosen);
    const gapView = scriptGapView(chosen);
    if (gapView.gaps.length) {
      // The shared contract check with the shared remedy planner: each gap,
      // how many are needed and held, and where to get it.
      element("div", "开始前还缺：", this.catalogDetails);
      const list = element("ul", "", this.catalogDetails, { class: "sa-assist-missing sa-assist-gaps" });
      for (const gap of gapView.gaps) {
        const item = element("li", "", list, { "data-buyable": gap.buyable ? "true" : "false" });
        element("strong", gap.name, item);
        if (gap.count) element("span", gap.count, item);
        if (gap.source) element("em", gap.source, item);
        if (gap.remedy) element("small", gap.remedy, item);
      }
      if (gapView.fill) {
        element("div", `可先补齐：${gapView.fill.order.join("、")}，合计 ${gapView.fill.gold} 石币。买齐后自动开始。`, this.catalogDetails, { class: "sa-assist-fill" });
      } else if (gapView.gaps.some((gap) => !gap.buyable)) {
        element("div", "不能自动购买的缺项请按提示自行准备。", this.catalogDetails, { class: "sa-assist-fill" });
      }
      if (gapView.startAnyway) element("div", chosen.id === "native-dark-rebirth" ? "可启动脚本，补齐后才能出发。" : "这些缺项不妨碍出发，可以仍然开始；途中需要时会暂停并说明怎么补。", this.catalogDetails, { class: "sa-assist-fill" });
    } else if (chosen?.missing?.length) {
      // The shared contract check: everything still missing before the start.
      element("div", "开始前还缺：", this.catalogDetails);
      const missing = element("ul", "", this.catalogDetails, { class: "sa-assist-missing" });
      for (const item of chosen.missing) element("li", item, missing);
    }
    if (contract?.chain.length) {
      const chain = element("div", "", this.catalogDetails, { class: "sa-assist-chain" });
      element("strong", `拼接流程（${contract.ready}/${contract.chain.length} 段条件已具备）`, chain);
      const parts = element("ol", "", chain);
      for (const step of contract.chain) {
        const item = element("li", "", parts, { "data-state": step.state });
        element("span", step.title, item);
        element("small", [step.route, step.label].filter(Boolean).join(" · "), item);
        if (step.state !== "ready" && step.detail) element("small", step.detail, item);
      }
    }
    if (contract) {
      const details = element("details", "", this.catalogDetails, { class: "sa-assist-contract", "data-status": contract.status });
      element("summary", contract.statusText, details);
      for (const section of contract.sections) {
        element("strong", section.label, details);
        const list = element("ul", "", details);
        for (const item of section.items) element("li", item, list);
      }
    }
    if (chosen?.steps?.length) {
      const details = element("details", "", this.catalogDetails, {class:"stw-task-lines"});
      element("summary", chosen.native ? "查看完整任务流程" : "脚本内容 · 只读", details);
      details.open = !chosen.native && chosen.steps.length <= 10;
      const phases = element("ol", "", details);
      for (const phase of chosen.steps) element("li", phase, phases);
    }
    this.render();
  }

  sigHuntAction() {
    if (this.serverTask?.state !== "paused") return "";
    if (this.serverTask.pauseKind === "sig_flag") return "sig-flag-start";
    if (this.serverTask.pauseKind === "sig_hunting") return "sig-flag-stop";
    return "";
  }

  // A report can change the label while the button is held down. A press on
  // 暂停 must not continue the task, nor one on 继续 pause it. A click from a key
  // has no detail, like one from a screen reader, which acts on the label shown.
  pressAsRead(button, act) {
    const does = () => button.textContent.includes("暂停") ? "暂停" : button.textContent;
    let held, keyed;
    button.onpointerdown = () => { held = does(); };
    // Holding a key repeats keydown: the first one says what was meant, and a
    // held Enter, which clicks as it goes down, is still one press.
    button.onkeydown = event => {
      if (event.key === "Enter" && event.repeat) event.preventDefault();
      if (event.key !== " " && event.key !== "Enter" || event.repeat && keyed) return;
      // A repeat with no first press here is a key held since before the focus
      // left or arrived. It is not a new press, so letting it go sends nothing.
      keyed = { key: event.key, does: event.repeat ? "done" : does() };
    };
    button.onkeyup = event => {
      const press = keyed;
      if (press?.key !== event.key) return;
      if (event.key === "Enter") keyed = undefined;
      else setTimeout(() => { if (keyed === press) keyed = undefined; }); // after Space's click, if one comes
    };
    button.onblur = () => { keyed = undefined; };
    button.onclick = event => {
      const pointer = !!event?.detail, meant = pointer ? held : keyed?.does;
      if (pointer) held = undefined;
      else if (keyed?.key === " ") keyed = undefined;
      if (meant && meant !== does()) return;
      // A finger and a key may be down on this button together. The first to
      // act ends both: letting go of the other sends nothing, even once the
      // label is back to what it was.
      if (!pointer && held) held = "done";
      else if (pointer && keyed) keyed.does = "done";
      act();
    };
  }

  toggleSigHunt() {
    const action = this.sigHuntAction();
    if (action) this.host.controlTask({ action });
  }

  // Both kinds wait for other players to move while resume is set. Without it
  // the wait is over and the player decides.
  waitingForTile() {
    return this.serverTask?.state === "paused" && !!this.serverTask.resume &&
      ["occupied_tile", "path_unreachable"].includes(this.serverTask.pauseKind);
  }

  toggleTaskPause() {
    if (this.serverTask?.state === "paused" && stwWatchTick(this, performance.now(), true)) return;
    this.finishGuard("guard-cancel");
    if (this.waitingForTile()) {
      this.host.controlTask({ action: "pause" });
    } else if (this.serverTask?.state === "paused") {
      if (this.blockedByPolicy(this.serverTask)) return;
      const { ticket, routeHash } = this.serverTask;
      const command = { action: "resume" };
      if (this.serverTask.pauseKind === "confirm_mm") {
        const { id, detail } = this.serverTask;
        if (!routeHash || !id || !detail) return;
        const accept = confirm(detail + "\n取消后保持暂停，可自行操作。点「继续」重新核对，或点「停止」结束专训。");
        this.host.controlTask({ action: accept ? "mm-confirm" : "mm-decline", id, routeHash });
        return;
      }
      if (this.serverTask.pauseKind === "confirm_rebirth") {
        const prompt = this.serverTask.detail;
        if (!prompt || !confirm(prompt)) return;
        command.confirmRebirth = prompt;
      }
      if (ticket && this.serverTask.id === "capture:74") {
        if (!routeHash) return;
        if (confirm(`使用「${ticket}」飞到卡坦村？取消后可以选择步行。`)) {
          command.confirmTicket = true;
        } else if (confirm("保留羽毛，从渔村步行到愿藏桥？需要手动挑战守卫。取消则保持暂停。")) {
          command.action = "doctor-walk";
        } else return;
        command.routeHash = routeHash;
      } else if (ticket && confirm(`继续时允许使用「${ticket}」？取消后仍可按当前任务进度继续。`)) {
        command.confirmTicket = true;
        if (routeHash) command.routeHash = routeHash;
      }
      this.controlWithPolicy(command);
    } else if (this.serverTask) {
      this.host.controlTask({ action: "pause" });
    } else if (this.run?.paused) {
      this.resume(performance.now());
    } else {
      this.pause();
    }
  }

  // Only the server can offer a bridge encounter. A repeated status must
  // neither reset a countdown nor rearm one the player already dismissed.
  offerGuard(message) {
    const { id, guardToken } = message;
    const eligible = message.state === "paused" && message.pauseKind === "user" &&
      id && typeof guardToken === "string" && guardToken &&
      !message.ticket && !message.resume && !message.fillItems?.length && !message.fillGold;
    if (eligible && guardToken === this.lastGuardToken && this.serverTask?.id === id) return;
    this.finishGuard();
    if (!eligible) return;
    this.lastGuardToken = guardToken;
    if (!this.guardEnabled?.checked || this.serverTask?.state !== "running" || this.serverTask.id !== id) return;
    const connection = this.host.guardConnection();
    if (!connection) return;
    const now = performance.now();
    const name = message.detail?.match(/近藏|愿藏/)?.[0] || "守桥人";
    this.guard = { id, guardToken, name, connection, due: now + 30000, last: now };
    this.tickGuard(now);
  }

  // Run on visible game frames only. Never catch up a suspended tab or
  // transfer permission to a new connection, map, character or task.
  tickGuard(now) {
    const pending = this.guard;
    if (!pending || pending.cancelling) return;
    const { field, manual, battle, blocked } = this.host.state();
    if (this.hud.hidden || this.settings.open || document.hidden || !document.hasFocus() || !this.guardEnabled.checked ||
        !field?.self || field.target || manual || battle || blocked || now - pending.last > 2000 ||
        pending.connection !== this.host.guardConnection()) return this.finishGuard("guard-cancel");
    pending.last = now;
    const seconds = Math.ceil((pending.due - now) / 1000);
    if (seconds <= 0) return this.finishGuard("guard");
    if (pending.seconds === seconds) return;
    pending.seconds = seconds;
    this.guardTime.textContent = `${seconds} 秒后自动挑战${pending.name}`;
    this.guardBar.hidden = false;
  }

  finishGuard(action) {
    if (!this.guard) return;
    const { id, guardToken, connection } = this.guard;
    this.guard = null;
    this.guardBar.hidden = true;
    if (action && connection === this.host.guardConnection()) {
      this.host.controlTask({ action, id, guardToken });
    }
  }

  reportTask(message) {
    if (this.requested === false) return;
    // After login the server reads the saved task and may drop it as too old or
    // left behind. That can arrive after the player has asked for a new task and
    // does not answer the request. The id cannot tell: it may be the same task,
    // and a real answer may name a resupply or nothing. The fixed opening can.
    if (this.serverTask?.replyBy && message.state === "stopped" &&
        message.detail?.startsWith(`上次的脚本「${message.title || ""}」停在第 `)) {
      this.show(message.title ? `${message.title} · ${message.detail}` : message.detail);
      return;
    }
    // A task held for this reason keeps reporting it after the settings apply.
    if (message.pauseKind === "recovery_policy" && !(message.state === "paused" && this.policyState === "applied" &&
      this.serverTask?.pauseKind === "recovery_policy")) this.refusePolicy();
    if (message.id?.startsWith("fishing-training-") && message.state !== "checkpoint") {
      if (message.id !== this.trainingID || message.state === "running" && !this.serverTask) {
        this.trainingRecord = "";
      }
      this.trainingID = message.id;
      if (message.detail?.includes("战斗入账")) this.trainingRecord = message.detail;
      this.trainingSummary = [message.title, this.trainingRecord, message.detail !== this.trainingRecord && message.detail]
        .filter(Boolean).join("\n");
    }
    if (message.guardToken || this.guard) this.offerGuard(message);
    this.offerHaro = message.id === "quest:dragon-return" && message.state === "done";
    if (message.state === "checkpoint") {
      // Offered once after login; the player answers on the bar (#659).
      this.resumeError = "";
      // The same offer comes back when the server did not continue it. The task
      // shown since the click never ran; keep the title and step it was offered with.
      const held = this.resumedOffer;
      this.resumedOffer = null;
      if (held && held.id === message.id) {
        if (this.serverTask === held.task) this.serverTask = null;
        message = { ...message, title: message.title || held.title, step: message.step || held.step };
      }
      this.checkpointOffer = message;
      this.checkpointQuote = null;
      this.render();
      return;
    }
    this.fillPending = null;
    this.resumedOffer = null;
    if (message.state === "running" && replacesCheckpoint.has(message.id) && this.checkpointOffer?.id === message.id) {
      this.checkpointOffer = null;
    }
    if (message.state === "running" || message.state === "paused") {
      this.lastScriptResult = null;
      // A recoverable pause names the condition that lets it continue by itself.
      this.serverTask = message.state === "paused" && message.resume
        ? { ...message, detail: `${message.detail} · ${message.resume}` }
        : message;
    } else {
      this.stwBypass = null;
      this.serverTask = null;
      const trip = this.returningFor;
      if (trip && message.id === trip.route) {
        this.returningFor = null;
        if (message.state === "done" && this.catalogID === trip.target && this.page === "script" && !this.panel?.hidden) {
          this.beginPreparation(trip.target, "正在核对背包和任务进度…");
        }
      }
      // Server appends its contract tally to a completed route. Keep errors
      // visible, and isolate only the two success formats from the progress.
      const done = message.state === "done";
      const detail = message.detail || "";
      const tally = done && detail.match(/ · (契约相符 \d+\/\d+|契约已确认（连续 \d+ 次实测相符）)(?= · |$)/);
      const progress = tally ? detail.replace(tally[0], "") : detail;
      const text = message.title ? `${message.title} · ${progress}` : progress;
      this.lastScriptResult = done ? {id:message.id, title:message.title, detail:progress, text, tally:tally?.[1]} : null;
      this.show(text);
      const visible = this.page === "script" || leftVisible(this, "script");
      if (visible && !this.checkingTarget) this.askCatalog();
      else this.catalogOutdated = true;
      if (visible && this.checkingTarget) this.host.requestCatalog?.(this.checkingTarget.checkSeq);
    }
    if (this.policy?.stwPlans?.length) this.syncPolicy();
    this.render();
  }

  // resumeCheckpoint continues the offered checkpoint: a server task resumes
  // on the server; a panel route starts again at the saved line.
  resumeCheckpoint(now) {
    const offer = this.checkpointOffer;
    if (!offer || this.run || this.serverTask) return null;
    if (!offer.route && requoteCheckpoint.has(offer.id)) {
      const checkSeq = ++this.preparationSeq;
      this.checkpointQuote = { offer, checkSeq, until: performance.now() + 8000 };
      this.resumeError = "正在核对票款，未收到报价可重新点「继续」";
      this.render();
      this.host.requestCatalog(checkSeq);
      return null;
    }
    if (!offer.route && offer.id === "quest:yam-trip") {
      const entry = this.catalog?.find(item => item.id === offer.id);
      if (!entry) {
        this.askCatalog();
        throw new Error("正在读取当前票款，请稍后再点「继续」");
      }
      return this.startNative(entry);
    }
    if (!offer.route) {
      if (this.blockedByPolicy(offer)) {
        this.resumeError = this.policyHeld; // the bar shows with the panel closed
        this.render();
        return null;
      }
      this.host.takeMovement();
      this.checkpointOffer = null;
      this.serverTask = { id: offer.id, title: offer.title, replyBy: performance.now() + 8000, state: "running", detail: `从第 ${offer.step} 步继续` };
      this.resumedOffer = { id: offer.id, title: offer.title, step: offer.step, task: this.serverTask };
      this.controlWithPolicy({ action: "resume_checkpoint" });
      this.render();
      return offer;
    }
    const entry = offer.id ? this.catalog?.find((item) => item.id === offer.id) : null;
    if (offer.id && !entry) {
      this.askCatalog();
      throw new Error("正在读取脚本列表，请稍后再点「继续」");
    }
    const source = entry ? entry.steps?.join("\n") ?? "" : this.profile.route;
    let current = "";
    try { current = routeFingerprint(parseRoute(source)); } catch { /* an unreadable route cannot match */ }
    if (!offer.routeHash || offer.routeHash !== current) {
      // The route changed since the checkpoint: its line would now name a
      // different step, so the checkpoint is dropped instead of resumed.
      this.discardCheckpoint();
      throw new Error("脚本已改动，断点不再对应原来的步骤，请从头开始");
    }
    this.start(now, "route", source, offer.id, Math.max(0, offer.step - 1));
    this.checkpointOffer = null;
    this.controlWithPolicy({ action: "resume_checkpoint" });
    this.render();
    return offer;
  }

  discardCheckpoint() {
    if (!this.checkpointOffer) return;
    this.checkpointOffer = null;
    this.checkpointQuote = null;
    this.host.controlTask({ action: "discard_checkpoint" });
    this.render();
  }

  // reportRoute keeps the server's copy of the panel route's line, so an
  // interrupted route can be offered again after login (#659).
  reportRoute(run) {
    if (run?.mode !== "route" || run.reported === run.cursor) return;
    run.reported = run.cursor;
    this.host.controlTask?.({ action: "checkpoint", id: run.routeID ?? "", step: run.cursor + 1, routeHash: run.routeHash });
  }

  syncView() {
    if (this.settings?.open && this.settingsPage === "advice") syncStwAdvice(this);
    if (this.settings?.open && this.settingsPage === "recovery") this.refreshRecoveryChoices();
    if (!this.panel || this.panel.hidden && this.hud.hidden) return;
    this.syncStwTools?.();
    this.info?.sync?.(this.host.details?.() ?? {});
    this.syncQuickReport();
    this.reduce.checked = this.policy.reduce;
    this.recovery.checked = this.policy.recovery;
    this.autoFlee.checked = this.policy.autoFlee;
    this.pointLock.checked = this.policy.protectPoint;
    this.syncClassic?.();
    this.quickLogToggle.checked = this.policy.combatLog;
    this.syncWorkshop?.();
    const { field } = this.host.state();
    if (field?.self) {
      const location = `地图　${field.floorName || ""} ${field.floor}\n坐标　${field.self.x}, ${field.self.y}`;
      if (this.mapLocation.textContent !== location) this.mapLocation.textContent = location;
    }
    if (this.leftPage === "script") this.syncScriptLocation?.(field);
    if (this.leftPage === "party" || this.leftPage === "player") this.renderDetails();
  }

  renderDetails() {
    const { party = [], status, pets, inventory, battle } = this.host.details();
    const fmt = (actual, max) => max > 0 ? `${actual ?? 0}/${max}` : String(actual ?? 0);
    const petStats = (pet) => pet && `${pet.freeName || pet.name} Lv.${pet.level} · HP ${fmt(pet.hp, pet.maxHp)}`;
    const petAt = (slot) => pets?.pets?.find((pet) => pet.slot === slot);
    const own = status && { ...status, battlePet: petAt(pets?.battle), mount: petAt(pets?.ride) };
    const page = this.leftPage ?? this.page;
    const body = page === "party" ? this.partyDetails : this.pages.get(page).section;
    let details;
    if (page === "party") {
      const members = party.filter(Boolean);
      if (!members.length && own) members.push(own);
      details = members.map((member, i) => {
        let m = member.name === own?.name ? own : member;
        if (battle?.quick) {
          const fighter = [...battle.fighters.values()].find(({ f }) =>
            (f.slot < 10) === (battle.me < 10) && f.slot % 10 < 5 && f.name === m.name);
          if (fighter) {
            const pet = battle.fighters.get(fighter.f.slot + 5);
            m = { ...m, hp: fighter.hp, maxHp: fighter.f.maxHp, mp: fighter.mp ?? m.mp,
              battlePet: pet && !pet.gone ? { ...pet.f, hp: pet.hp } : null,
              mount: fighter.f.rideName ? { name: fighter.f.rideName, level: fighter.f.rideLevel,
                hp: fighter.rideHp, maxHp: fighter.f.rideMaxHp } : null };
          }
        }
        return [`${members.length > 1 && i === 0 ? "队长 · " : ""}${m.name} Lv.${m.level}`, [
          `HP ${fmt(m.hp, m.maxHp)} · 气 ${fmt(m.mp, m.maxMp)}`,
          m.battlePet && "战宠 · " + petStats(m.battlePet),
          m.mount && "乘骑 · " + petStats(m.mount),
        ]];
      });
    } else {
      return this.renderPlayer(body, own, pets, inventory, battle, fmt, petStats);
    }
    const fingerprint = JSON.stringify(details);
    if (body.dataset.content === fingerprint) return;
    body.dataset.content = fingerprint;
    body.replaceChildren();
    for (const [name, values] of details) {
      const group = element("section", "", body, { class: "sa-assist-details" });
      element("strong", name, group);
      for (const value of values.filter(Boolean)) element("div", value, group);
    }
  }

  // renderPlayer is the 人物 tab (#623, owner layout 2026-12-11): the
  // character, the equipment, the carried pets with a coloured status square
  // and the 等待状态智能上战 switch, then the bag. Every action sends the
  // request the native windows send (PetState, PetRide, ItemUse, ItemMove,
  // ItemDrop), so the server applies the same rules as manual play.
  renderPlayer(body, own, pets, inventory, battle, fmt, petStats) {
    const items = inventory?.items ?? [];
    const petList = pets?.pets ?? [];
    for (const [slot, snapshot] of this.dropSelection) {
      if (!items.some(item => item.slot === slot && slot >= 9 && JSON.stringify(item) === snapshot)) this.dropSelection.delete(slot);
    }
    if (this.useChooser && !items.some(item => this.useChooser.snapshot === JSON.stringify(item))) this.useChooser = null;
    this.pendingEquip = this.pendingEquip.filter(job => items.some(item => job.snapshot === JSON.stringify(item)));
    const dropping = this.dropping();
    const fingerprint = JSON.stringify(["player", own?.name, own?.level, own?.hp, own?.maxHp, own?.mp, own?.maxMp, own?.atk, own?.def, own?.agi,
      inventory?.gold, items, petList, pets?.battle, pets?.ride, !!battle, this.policy.petSwap, this.policy.petSwapHP, this.policy.petSwapLoyalty,
      this.policy.petSwapRide, this.policy.petSwapOrder, this.batchDrop, [...this.dropSelection],
      this.dropStatus, [...dropping], this.pendingEquip, this.useChooser]);
    if (body.dataset.content === fingerprint) return;
    body.dataset.content = fingerprint;
    body.replaceChildren();
    const locked = !!battle;
    const button = (parent, label, onclick, attributes = {}) => {
      const node = element("button", label, parent, { type: "button", ...attributes });
      node.onclick = (event) => { event.stopPropagation(); node.blur(); onclick(); };
      return node;
    };
    const head = element("section", "", body, { class: "sa-assist-details" });
    element("strong", `${own?.name ?? ""} Lv.${own?.level ?? 0}`, head);
    for (const line of [`HP ${fmt(own?.hp, own?.maxHp)} · 气 ${fmt(own?.mp, own?.maxMp)}`,
      `攻 ${own?.atk ?? 0} · 防 ${own?.def ?? 0} · 敏 ${own?.agi ?? 0}`, `石币 ${(inventory?.gold ?? 0).toLocaleString()}`]) element("div", line, head);
    if (locked) element("small", "战斗中：宠物状态不能改，换装备会在战斗结束后处理。", head);

    const titled = (label, title) => {
      const group = element("section", "", body, { class: "sa-assist-details", "aria-label": label });
      const bar = element("div", "", group, { class: "sa-assist-titlebar" });
      element("strong", title ?? label, bar);
      return [group, element("div", "", bar, { class: "sa-assist-titletools" })];
    };
    const pendingNote = (row, item) => {
      const job = this.pendingEquip.find((it) => it.slot === item.slot);
      if (job) element("span", `处理中（${job.label}）…`, row, { class: "sa-assist-pending" });
    };

    const [equipGroup] = titled("装备");
    const worn = items.filter((item) => item.slot < 9);
    if (!worn.length) element("div", "没有装备", equipGroup);
    for (const item of worn) {
      const row = element("div", "", equipGroup, { class: "sa-assist-item", title: itemHint(item, "双击卸下") });
      const info = element("span", itemDisplayName(item, items), row);
      if (item.magic) {
        element("br", "", info);
        element("small", `${item.magic} · 耗气 ${item.magicMp ?? 0}`, info);
      }
      row.ondblclick = () => this.itemDoubleClick(item.slot);
      pendingNote(row, item);
    }

    const [petGroup, petTools] = titled("宠物");
    const swapSettings = element("button", "自动换宠", petTools, {type:"button"});
    swapSettings.onclick = () => { this.settingsPage = "petswap"; this.openSettings(); };
    if (!petList.length) element("div", "没有携带宠物", petGroup);
    if (this.policy.petSwap && petList.length) {
      if (!this.policy.petSwapRide && petList.some(pet => petStatus(pet, pets) === "battleRide")) {
        element("small", "战骑保护中，当前战宠不会自动换下。", petGroup);
      } else if (!petList.some(pet => petStatus(pet, pets) === "standby")) {
        element("small", "没有待宠。点宠物前的方块切到「待」。", petGroup);
      }
    }
    if (this.policy.petSwap) {
      const order = preferredSlots(this.policy.petSwapOrder);
      const waiting = petList.filter(pet => petStatus(pet, pets) === "standby");
      if (order.length || waiting.length) {
        const setOrder = slots => {
          this.policy.petSwapOrder = slots;
          this.savePolicy();
        };
        const controls = element("div", "", petGroup, { class: "sa-assist-buttons" });
        const ranked = order.map(slot => `第${slot + 1}栏`).join(" → ");
        element("strong", ranked ? `替补顺序 · ${ranked}` : "替补顺序 · 自动", controls);
        if (order.length) button(controls, "恢复自动", () => setOrder([]));
        element("small", "按点击顺序优先选栏位，再点取消。换宠后顺序仍跟栏位。只选合格待宠，其余按等级、体力比例、忠诚排序。", petGroup);
        const choices = element("div", "", petGroup, { class: "sa-assist-buttons" });
        for (const slot of [...new Set([...order, ...waiting.map(pet => pet.slot)])]) {
          const pet = waiting.find(pet => pet.slot === slot);
          const selected = order.includes(slot);
          const name = pet ? pet.freeName || pet.name : "非待宠，跳过";
          button(choices, `${selected ? "✓ " : ""}${slot + 1}栏 · ${name}`, () => {
            setOrder(selected ? order.filter(id => id !== slot) : [...order, slot]);
          }, { "aria-pressed": String(selected) });
        }
      }
    }
    for (const pet of petList) {
      const row = element("div", "", petGroup, { class: "sa-assist-pet" });
      const status = petStatus(pet, pets);
      const next = status === "mail" ? "" : nextPetStatus(pet, pets);
      const square = button(row, petStatusLabels[status], () => this.cyclePet(pet.slot), {
        class: "sa-assist-pet-state", "data-state": status,
        "aria-label": `${pet.freeName || pet.name}：${petStatusNames[status]}`,
        title: status === "mail" ? "邮件中" : locked ? "战斗中不能改" : `点一下改为：${petStatusNames[next]}`,
      });
      square.disabled = locked || !next || next === status;
      const info = element("span", petStats(pet), row);
      if (status === "ride" || status === "battleRide" || pet.rideLocked) {
        const label = element("label", "锁定", row, {
          class: "sa-assist-check sa-assist-ride-lock",
          title: "本次在线，落马战后或下机后自动骑回这只宠物。手动下骑会解除锁定。",
        });
        const box = element("input", "", label, { type: "checkbox", "aria-label": "锁定骑宠 " + (pet.freeName || pet.name) });
        box.checked = !!pet.rideLocked;
        box.disabled = locked;
        box.onchange = () => {
          if (!this.host.state?.()?.battle) this.host.petState?.(pet.slot, box.checked ? "lockRide" : "unlockRide");
          // Wait for the authoritative Pets update, including a rejected request.
          box.checked = !!pet.rideLocked;
        };
        if (pet.rideLocked && pets.ride !== pet.slot) {
          element("br", "", info);
          element("small", "等待自动骑回", info);
        }
      }
      if (this.policy.petSwap && status === "standby") {
        element("br", "", info);
        element("small", standbyHint(pet, this.policy), info);
      }
    }

    const bag = items.filter((item) => item.slot >= 9);
    const [itemGroup, itemTools] = titled("道具", `道具 · ${bag.length} 格`);
    if (this.batchDrop) {
      button(itemTools, `确认（${this.dropSelection.size}）`, () => this.confirmBatchDrop(), { class: "sa-assist-link" });
      button(itemTools, "取消", () => this.cancelBatchDrop(), { class: "sa-assist-link" });
    } else {
      const start = button(itemTools, "🚮批量丢弃道具", () => { this.batchDrop = true; this.renderDetails(); }, { class: "sa-assist-link" });
      start.disabled = locked || !bag.length;
    }
    if (this.dropStatus) {
      const line = element("div", "", itemGroup, { class: "sa-assist-buttons" });
      element("output", this.dropStatus, line, { role: "status" });
      if (this.drops) button(line, "全部停止", () => this.stopDrops("已停止丢弃"));
    }
    if (!bag.length) element("div", "道具栏是空的", itemGroup);
    for (const item of bag) {
      const row = element("div", "", itemGroup, { class: "sa-assist-item", title: itemHint(item, item.id === 2884 ? "双击装备信物，打开道具栏可使用信物" : "双击使用，右键丢弃") });
      const name = itemDisplayName(item, items);
      if (this.batchDrop) {
        const box = element("input", "", row, { type: "checkbox", "aria-label": `选中${name}` });
        box.checked = this.dropSelection.has(item.slot);
        box.onchange = () => {
          if (box.checked) this.dropSelection.set(item.slot, JSON.stringify(item)); else this.dropSelection.delete(item.slot);
          this.renderDetails();
        };
      }
      const info = element("span", `${name} ×${item.pile || 1}`, row);
      if (name !== item.name && item.memo) {
        element("br", "", info);
        element("small", item.memo, info);
      }
      if (dropping.has(item.slot)) element("span", "丢弃中", row, { class: "sa-assist-dropping" });
      pendingNote(row, item);
      row.ondblclick = () => this.itemDoubleClick(item.slot);
      row.oncontextmenu = (event) => {
        event.preventDefault();
        this.itemRightClick(item.slot);
      };
      if (this.useChooser?.slot === item.slot && this.useChooser.snapshot === JSON.stringify(item)) {
        const pick = element("div", "使用对象：", itemGroup, { class: "sa-assist-buttons sa-assist-target" });
        button(pick, own?.name || "自己", () => this.useOn(item.slot, 0));
        for (const pet of petList) {
          const status = petStatus(pet, pets);
          const label = `${pet.slot + 1} · ${pet.freeName || pet.name}（${petStatusNames[status]}）`;
          button(pick, label, () => this.useOn(item.slot, pet.slot + 1));
        }
        button(pick, "取消", () => { this.useChooser = null; this.renderDetails(); });
      }
    }
  }

  redraw() {
    if (leftVisible(this, "player")) this.renderDetails();
  }

  // cyclePet moves the pet one step along the owner's status cycle
  // (nextPetStatus) with the native requests, in the order the server
  // accepts them. A pet pushed out of the battle or ride role goes to 待.
  cyclePet(slot) {
    const { pets } = this.host.details?.() ?? {};
    const pet = pets?.pets?.find((it) => it.slot === slot);
    if (!pet || this.host.state?.()?.battle) return;
    for (const [request, ...args] of petTransition(pet, pets, nextPetStatus(pet, pets))) {
      if (request === "PetState") this.host.petState?.(...args);
      else this.host.petRide?.(...args);
    }
  }

  // itemDoubleClick is the item window's double click: an equipped piece
  // comes off, a bag piece goes on (替换 when the place is taken), a usable
  // item is used, and an item for "self or pet" asks for the target. An
  // equipment change that cannot happen now (battle, an open window) waits
  // as 处理中 and is sent once it can.
  itemDoubleClick(slot) {
    const items = this.host.details?.().inventory?.items ?? [];
    const item = items.find((it) => it.slot === slot);
    if (!item) return;
    const kind = itemActionKind(item, this.host.details?.().status);
    if (kind === "use") this.host.itemUse?.(slot, 0, item.guard);
    else if (kind === "useOn") {
      this.useChooser = { slot, snapshot: JSON.stringify(item) };
      this.redraw();
    } else if (kind === "equip" || kind === "unequip") {
      const label = kind === "unequip" ? "卸下" : items.some((it) => it.slot === item.equip) ? "替换" : "装上";
      this.pendingEquip = this.pendingEquip.filter((job) => job.slot !== slot);
      this.pendingEquip.push({ slot, snapshot: JSON.stringify(item), kind, label });
      this.tickEquip();
      this.redraw();
    }
  }

  useOn(slot, target) {
    const selected = this.useChooser;
    this.useChooser = null;
    const item = this.host.details?.().inventory?.items?.find(it => it.slot === slot);
    if (!item || itemActionKind(item, this.host.details?.().status) !== "useOn" || selected?.slot !== slot || selected.snapshot !== JSON.stringify(item)) return this.redraw();
    this.host.itemUse?.(slot, target, item.guard);   // lssproto_ID_send：0 自己，1..5 第几只宠物
    this.redraw();
  }

  tickEquip() {
    if (!this.pendingEquip.length) return;
    const { battle, blocked } = this.host.state?.() ?? {};
    if (battle || blocked) return;
    const items = this.host.details?.().inventory?.items ?? [];
    for (const job of this.pendingEquip.splice(0)) {
      const current = items.find(item => job.snapshot === JSON.stringify(item));
      if (!current) continue;
      // 2884 has a separate ItemUse mission action. CheckedItemMove(-1)
      // chooses a decoration slot and checks ownership, or removes worn gear.
      if (job.kind === "unequip" || current.id === 2884) this.host.itemMove?.(job.slot, -1, current.guard);
      else this.host.itemUse?.(job.slot, 0, current.guard);                           // 双击装备品：服务端 ItemUse 装上（CHAR_moveEquipItem）
    }
    this.redraw();
  }

  // itemRightClick drops the item after one confirmation; on an item that
  // is being dropped it cancels that item instead.
  itemRightClick(slot) {
    if (this.dropping().has(slot)) return this.cancelDrop(slot);
    this.dropItems([slot]);
  }

  confirmBatchDrop() {
    const slots = [...this.dropSelection.keys()];
    const items = this.host.details?.().inventory?.items ?? [];
    if (slots.some(slot => slot < 9 || JSON.stringify(items.find(item => item.slot === slot)) !== this.dropSelection.get(slot))) {
      this.dropSelection.clear();
      this.dropStatus = "道具已变化，请重新勾选";
      return this.redraw();
    }
    this.batchDrop = false;
    this.dropSelection.clear();
    // 确认 is the one confirmation for the batch.
    if (slots.length) this.dropItems(slots, { confirm: false });
    this.redraw();
  }

  cancelBatchDrop() {
    this.batchDrop = false;
    this.dropSelection.clear();
    this.redraw();
  }

  // dropping lists the bag slots the queue still has pieces to drop from.
  dropping() {
    return new Set((this.drops?.entries ?? []).filter((entry) => entry.left > 0).map((entry) => entry.slot));
  }

  cancelDrop(slot) {
    const queue = this.drops;
    const entry = queue?.entries.find((it) => it.slot === slot);
    if (!entry) return;
    if (this.run?.dropQueue === queue) return this.stopDrops("已取消路线丢弃");
    queue.entries.splice(queue.entries.indexOf(entry), 1);
    // Requests already sent may settle after cancellation. Show the
    // remaining workload, never a misleading batch total for those slots.
    queue.partialCancel = true;
    queue.total -= entry.left ?? 0;
    if (!queue.entries.some((it) => it.left > 0)) return this.stopDrops(`已取消后续丢弃 ${entry.name}，已发出的请求仍可能生效`);
    this.tickDrops(performance.now());
    this.redraw();
  }

  // dropItems is the one drop queue (#623, #619): the panel's single and
  // batch drops, the after-battle meat drop and route scripts all go
  // through it. The panel's right-click asks once (owner layout
  // 2026-12-11: a single item asks too); the batch's 确认 button, route
  // scripts and the meat drop pass confirm: false. Each ItemDrop puts one
  // piece on a free tile around the character, so the queue sends at most
  // as many requests as there are free tiles, then waits for the ground or
  // the character's position to change and continues until done.
  dropItems(slots, { confirm: ask = true, now = performance.now() } = {}) {
    if (this.drops && this.run?.dropQueue === this.drops) return false;
    const bag = this.host.details?.().inventory;
    const inventory = bag?.items ?? [];
    const receipt = slot => bag?.dropCounts?.[slot] ?? 0;
    const picked = [...new Set(slots)].map((slot) => inventory.find((item) => item.slot === slot)).filter(Boolean);
    if (!picked.length) return false;
    const total = picked.reduce((sum, item) => sum + (item.pile || 1), 0);
    if (ask) {
      const prompt = picked.length > 1 ? `要丢掉这 ${picked.length} 样道具（共 ${total} 个）吗？\n${picked.map((item) => itemDisplayName(item, inventory)).join("、")}`
        : `要丢掉 ${itemDisplayName(picked[0], inventory)}（共 ${total} 个）吗？`;
      if (!confirm(prompt)) return false;
    }
    for (const item of picked) this.dropSelection.delete(item.slot);
    if (this.drops) {
      // Keep pending receipts intact. Re-selecting an active slot cannot
      // authorize an intervening shrink or reset the observed count.
      for (const item of picked) {
        const entry = this.drops.entries.find(it => it.slot === item.slot);
        if (entry?.left) continue;
        const fresh = { slot: item.slot, id: item.id, name: item.name, snapshot: dropIdentity(item),
          guard: item.guard, accepted: receipt(item.slot), left: item.pile || 1 };
        if (entry) Object.assign(entry, fresh, { minimum: fresh.left });
        else this.drops.entries.push(fresh);
        this.drops.total += fresh.left;
      }
      this.tickDrops(now);
      return true;
    }
    this.drops = { entries: picked.map((item) => ({ slot: item.slot, id: item.id, name: item.name, snapshot: dropIdentity(item), guard: item.guard, accepted: receipt(item.slot), left: item.pile || 1 })),
      total, done: 0, waitUntil: -Infinity, sent: 0, stalls: 0, note: "" };
    this.tickDrops(now);
    return true;
  }

  // stopDrops ends the queue; outcome is "done" when every piece left the
  // bag, "stopped" by hand or timeout, "refused" when the server kept
  // refusing. A route script's dropitem step fails unless it is "done".
  stopDrops(status, outcome = "stopped") {
    if (this.drops) this.drops.outcome = outcome;
    this.drops = null;
    this.dropStatus = status;
    this.redraw();
  }

  // freeDropTiles counts the tiles around the character where the server's
  // dropTile would put an item: walkable and without an item or gold on it.
  freeDropTiles(field) {
    const { x, y } = field.self;
    const ground = [...(field.actors?.values?.() ?? [])].filter((actor) => actor.kind === "item" || actor.kind === "gold");
    return (this.host.directions ?? []).filter(([dx, dy]) => {
      const nx = x + dx, ny = y + dy;
      return field.canEnter(nx, ny) && !ground.some((actor) => actor.x === nx && actor.y === ny);
    }).length;
  }

  tickDrops(now) {
    const queue = this.drops;
    if (!queue) return;
    if (this.run?.dropQueue === queue && (this.run.paused || now >= this.run.deadline)) return;
    const bag = this.host.details?.().inventory;
    const inventory = bag?.items ?? [];
    let left = 0;
    for (const entry of queue.entries) {
      const item = inventory.find((it) => it.slot === entry.slot && it.id === entry.id);
      // A larger stack was never confirmed. Stop even if its item type
      // is unchanged. A fresh selection can authorize the new stack.
      if (item && (dropIdentity(item) !== entry.snapshot || (item.pile || 1) > entry.left)) {
        return this.stopDrops("道具已变化，已停止丢弃");
      }
      const remaining = item ? item.pile || 1 : 0;
      const accepted = bag?.dropCounts?.[entry.slot] ?? 0;
      // Only the world loop can confirm a drop. Moving, equipping or using
      // the item changes the pile without incrementing this slot's counter.
      if (entry.left - remaining !== accepted - entry.accepted || remaining < (entry.minimum ?? entry.left)) return this.stopDrops("道具数量已变化，已停止丢弃");
      entry.accepted = accepted;
      entry.left = remaining;
      left += entry.left;
    }
    // A move to another slot can empty the original slot even after
    // requests were sent. Never advance a route with matching items left.
    if (this.run?.dropQueue === queue && inventory.some(it => it.slot >= 9 &&
        this.run.steps[this.run.cursor].names.includes(it.name) &&
        !queue.entries.some(entry => entry.slot === it.slot && entry.left))) {
      return this.stopDrops("道具已移格或新增，已停止丢弃");
    }
    const done = queue.total - left;
    if (done > queue.done) queue.stalls = 0;
    queue.done = done;
    const progress = queue.partialCancel
      ? (left ? `已部分取消，剩余待丢 ${left} 件` : "其余道具已丢完，取消前已发出的请求仍可能生效")
      : `已丢 ${done}/${queue.total}`;
    const show = (status) => {
      if (this.dropStatus === status) return;
      this.dropStatus = status;
      this.redraw();
    };
    if (!left) return this.stopDrops(progress, "done");
    const { field, battle, blocked } = this.host.state();
    if (battle || blocked || !field?.self) return show(`${progress} · 等待回到地图`);
    if (now < queue.waitUntil) return show(progress + queue.note);
    if (queue.sent && queue.done === queue.sentAt) {
      // The last chunk changed nothing although tiles looked free: the server
      // refused it (locked item, busy). Stop instead of resending forever.
      if (++queue.stalls >= 3) return this.stopDrops(`${progress} · 服务端没有接受，已停止`, "refused");
    }
    const free = this.freeDropTiles(field);
    if (!free) {
      queue.waitUntil = now + 1000;
      queue.sent = 0;
      queue.note = " · 周围地面已满，移动或等地上的东西消失后继续";
      return show(progress + queue.note);
    }
    queue.note = "";
    let budget = Math.min(free, left);
    queue.sent = budget;
    queue.sentAt = queue.done;
    for (const entry of queue.entries) {
      entry.minimum = Math.max(0, entry.left - budget);
      for (let k = 0; k < entry.left && budget > 0; k++, budget--) this.host.dropItem?.(entry.slot, entry.guard, entry.left - k);
      if (!budget) break;
    }
    queue.waitUntil = now + 1200; // let ObjAppear and Inventory arrive before counting free tiles again
    show(progress);
  }

  readProfile() {
    this.profile = {
      ...this.profile, hp: Number(this.hp.value),
      route: this.routeText.disabled ? this.profile.route : this.routeText.value,
      points: this.routeText.disabled ? this.profile.points : livePoints(this.routeText.value, this.profile.points),
    };
    this.render();
    if (this.key) try { localStorage.setItem(this.key, JSON.stringify(this.profile)); } catch { /* storage can be disabled */ }
  }

  syncForm() {
    if (!this.hud) return;
    this.hp.value = this.profile.hp;
    this.routeText.value = this.profile.route;
    this.render();
  }

  // NPC exchanges can change the next step without changing maps. Coalesce
  // quest, bag and pet updates and keep the normal confirmation flow intact.
  questProgressChanged(message) {
    if (message?.t === "Pets" && this.reportExp?.waiting) this.bindReportGains(message.pets ?? []);
    const visible = () => leftVisible(this, "script") &&
      this.taskOptions.some(g => g.title === this.taskPicker.value && (["shinzo", "sky", "seal"].includes(g.handoff) || journeys.has(g.handoff)));
    if (!visible()) { this.progressPets = this.progressItems = null; return; }
    if (message?.t === "Pets" || message?.t === "Inventory") {
      const key = message.t === "Pets" ? "progressPets" : "progressItems";
      const stamp = message.t === "Pets"
        ? (message.pets ?? []).map(p => [p.slot, p.sprite, p.level, p.state, p.guard, p.hp > 0, p.freeName].join("/")).join(",")
        : [message.gold, ...(message.items ?? []).map(i => [i.slot, i.id, i.pile].join("/"))].join(",");
      if (this[key] === stamp) return;
      this[key] = stamp;
    }
    if (this.progressTimer) return;
    this.progressTimer = setTimeout(() => {
      this.progressTimer = null;
      if (visible() && !this.checkingTarget && !this.checkpointQuote) this.askCatalog();
    }, 250);
  }

  character(name) {
    const key = name ? `sa.assist.${name}` : "";
    if (key === this.key) return;
    this.finishGuard();
    this.lastGuardToken = null;
    if (this.guardEnabled) this.guardEnabled.checked = false;
    clearTimeout(this.progressTimer);
    this.progressTimer = this.progressPets = this.progressItems = null;
    this.finish("待命", true);
    this.resumeError = "";
    this.checkpointOffer = this.resumedOffer = null;
    this.closeTasks?.();
    if (this.settings?.open) this.settings.close();
    if (this.recruitWindow?.open) this.recruitWindow.close();
    this.info?.close();
    this.infoTab = null;
    this.tactics = null;
    this.key = key;
    this.lastScriptResult = this.reportExp = this.reportPetGuards = null;
    this.syncCaption?.(this.host.state().status);
    this.pendingStwMigration = "";
    this.stopFieldSpell("");
    this.stopStatPlan("");
    if (this.lockNote) this.lockNote.textContent = "";
    this.clearCount = 0;
    this.lastCounted = null;
    stwCareReset(this);
    this.careHold = false;
    stwSpeechStop(this);
    stwTeamReset(this);
    if (this.quizEnabled) this.quizEnabled.checked = false;
    if (this.quizNote) this.quizNote.textContent = "";
    this.quizLast = null;
    this.resetWorkshop?.();
    if (key && this.phrasePicker) stwTeamSession(this);
    this.phrasePicker?.reset();
    stwWatchReset(this);
    this.stwHunt = this.stwHuntDraft = null;
    this.stwScene = this.stwActivePlan = null;
    this.endBattleSwap();
    this.swapListKey = this.swapStatus = "";
    if (this.swapSelect) this.swapSelect.value = "";
    this.timedItems = { exp: {}, water: {} };
    this.pendingTimed = null;
    this.timedStatus = null;
    this.stwBypass = null;
    clearStwAdvice(this);
    clearStwStats(this);
    if (this.bookmarkList) this.loadBookmarks();
    if (this.chatDraft) {
      this.chatDraft.value = "";
      this.chatHint.textContent = "";
    }
    this.gameGuide?.clear();
    this.trainingID = this.trainingRecord = this.trainingSummary = "";
    this.serverTask = this.fillPending = null;
    this.drops = null;
    this.dropStatus = "";
    this.dropSelection.clear();
    this.batchDrop = false;
    this.pendingEquip = [];
    this.useChooser = null;
    this.encounterRecovery = null;
    if (this.recruitStatus) this.reportPartyRecruitment({});
    this.sourcePath = null;
    this.sotReturnID = null;
    this.checkingTarget = this.preparingRoute = this.returningFor = null;
    if (this.message) this.message.textContent = "";
    this.catalogID = undefined;
    this.earlyRecovery = null;
    if (this.catalogPicker) {
      this.catalogSearch.value = "";
      if (this.catalogUse) this.catalogUse.value = this.catalogSource.value = "";
      this.beforeChainUnavailable = false;
      this.showUnavailable.checked = true;
      this.catalogAsked = 0;
      this.setCatalog([]);
      this.catalogBlank = this.catalog;
      if (this.powered && leftVisible(this, "script")) this.askCatalog();
    }
    this.selected = null;
    this.profile = { ...initial };
    this.policy = { ...defaultPolicy };
    if (this.supplySearch) this.supplySearch.value = "";
    this.reportTacticFallback([]);
    this.quickHistory = [];
    this.renderQuickHistory();
    this.combat = null;
    this.stwEncounter = null;
    this.updateBattleLog();
    this.sentPolicy = this.policyId = this.policyState = "";
    this.policyReapplied = false;
    this.lastHunt = "";
    this.lastQuickRequest = null;
    if (key) {
      try {
        const saved = JSON.parse(localStorage.getItem(key));
        if (saved && Object.hasOwn(labels, saved.mode)) Object.assign(this.profile, saved);
      } catch { /* keep the route and policy independently readable */ }
      let fresh = false, hasLegacy = false, hasThreshold = false;
      try {
        const raw = localStorage.getItem(`${key}.policy`);
        fresh = raw === null;
        const saved = restoreRecoveryPolicy(JSON.parse(raw));
        Object.assign(this.policy, saved);
        // Keep thresholds, actions and explicit resource restrictions. The
        // previous selector is no longer an alternate PvE execution path.
        if (!saved.stwVersion && stwLegacyDefault(saved.stw)) delete this.policy.stw;
        restoreStwPlans(this.policy);
      } catch { /* unavailable browser storage still uses the same engine */ }
      this.policy.stwField = true;
      const migrated = Object.hasOwn(this.policy, "stwActions");
      if (this.requested && !migrated) try {
        // loadAi() supplies 30 even when only an action was saved. Require
        // an explicit, valid source threshold before overriding STW lines.
        const source = JSON.parse(localStorage.getItem(`sa.ai.${name}`));
        const v1 = Array.isArray(source?.limit) && Array.isArray(source?.other);
        hasLegacy = source?.v === 2 || v1;
        const value = source?.v === 2 ? source.healAt : v1 ? source.limit[0] : undefined;
        const hp = v1 && source?.v !== 2 && typeof value === "string" && value.trim() ? Number(value) : value;
        hasThreshold = Number.isFinite(hp) && hp >= 0 && hp <= 100;
      } catch { /* a damaged legacy record cannot override saved STW settings */ }
      const old = hasLegacy ? this.host.loadTactics?.(name) : null;
      this.policy.stw ??= stwInitialRules(hasThreshold ? old : null, fresh && !hasLegacy);
      this.tactics = this.policy.stwActions = stwActionsOnly(migrated ? this.policy.stwActions : old, this.policy.stw);
      if (!migrated && hasLegacy) {
        this.pendingStwMigration = this.key;
        this.commitStwMigration();
      }
    }
    this.syncPolicy();
    this.syncForm();
  }

  visible(show, blocked) {
    show = show && this.powered;
    if (!this.hud) return;
    if (!show) this.closeTasks?.();
    if (!show && this.settings.open) this.settings.close();
    if (!show && this.recruitWindow?.open) this.recruitWindow.close();
    if (!show) this.info?.close();
    this.hud.hidden = !show;
    if (this.guard) this.tickGuard(performance.now());
    if (show) stwWatchTick(this, performance.now());
    if (show && !this.panel.hidden) this.syncView();
  }

  checkMapPoint(field, point) {
    if (!field?.self || !field.plainWalkable(...point)) return "请选一个可以停留的格子。";
    const [x, y] = point;
    const path = field.findPath(field.self.x, field.self.y, x, y);
    let nx = field.self.x, ny = field.self.y;
    for (const direction of path) {
      const [dx, dy] = this.host.directions[direction];
      nx += dx;
      ny += dy;
    }
    return nx === x && ny === y ? path.length : "当前已探索区域内没有到这个格子的路线。";
  }

  appendSelectedPoint() {
    if (this.routeText.disabled || !this.selected) return;
    const { x, y, floor, name } = this.selected;
    const lines = this.routeText.value.trim().split("\n").filter(Boolean);
    const id = newPointID([...(this.profile.points ?? []), ...lines.map(routePointID)]); // never an id already in the text
    const command = `walkpos ${x} ${y} # 地图 ${floor}${name ? ` ${name}` : ""} 选点:${id}`;
    const firstAction = lines.findIndex((line) =>
      !/^(?:#|(?:walkpos|走到|chmap|waitpos|waitmap|等待地图)(?:[\s,]|$))/i.test(line.trim()));
    lines.splice(firstAction < 0 ? lines.length : firstAction, 0, command);
    this.routeText.value = lines.join("\n");
    this.profile.points = [...(this.profile.points ?? []), id];
    this.readProfile();
    this.selectCatalogScript("");
    this.selectPage("script");
    this.manualRoute?.focus();
  }

  show(status) {
    if (this.status === status) return;
    this.status = status;
    this.render();
  }

  reportEncounterRecovery(state) {
    this.encounterRecovery = state.paused ? state.reason : null;
    this.render();
  }

  openRecruit() {
    if (!this.powered || !this.key || this.hud.hidden || this.settings.open || this.tasks || this.recruitWindow.open) return;
    this.recruitWindow.showModal();
  }

  reportPartyRecruitment(status) {
    if (!this.recruitStatus) return;
    const open = status.state === "searching" || status.state === "gathering";
    this.recruitStart.disabled = open;
    this.recruitCancel.hidden = !open;
    this.recruitAid.hidden = !open || !status.aidResidentId;
    this.recruitAid.onclick = () => this.host.recruitParty?.({ action: "aid", residentId: status.aidResidentId });
    this.recruitStatus.textContent = (status.detail ?? "") + (status.requested
      ? ` · 已入队 ${status.joined ?? 0}/${status.requested} · 会合中 ${status.coming ?? 0}` : "")
      + (status.tier ? ` · 第 ${status.tier} 级 Lv.${status.levelMin}–${status.levelMax}` : "")
      + (status.woken ? ` · 暂停名册上线 ${status.woken}` : "")
      + (status.sparring ? ` · 陪练 ${status.sparring}` : "");
  }

  bindCheckpointButtons() {
    // The panel moves up into the place of the one pressed, and a second tap would
    // reach what is there now: 快速遇敌, or 自动回信, which takes back what the player
    // authorised.
    const answered = (button, inPanel) => {
      const place = button.getBoundingClientRect?.();
      return () => { if (place) this.guardGonePlaces([{ button, place, inPanel }]); };
    };
    this.resumeButton.onclick = () => {
      // With the panel closed nothing moves, and 暂停 and 停止 come up close by: a
      // press on those right after this one is meant.
      const guard = this.panel && !this.panel.hidden && answered(this.resumeButton, true);
      try {
        this.resumeError = "";
        this.resumeCheckpoint(performance.now());
      } catch (error) {
        this.resumeError = error.message;
        this.renderCheckpoint();
      }
      if (guard) guard();
    };
    this.discardButton.onclick = () => {
      const guard = answered(this.discardButton);
      this.resumeError = "";
      this.discardCheckpoint();
      this.renderCheckpoint();
      guard();
    };
  }

  renderCheckpoint() {
    const offer = this.checkpointOffer;
    this.resumeBox.hidden = !offer && !this.resumeError;
    this.resumeButton.hidden = !offer;
    this.discardButton.hidden = this.resumeBox.hidden;
    this.discardButton.textContent = offer ? "放弃" : "关闭";
    this.resumeButton.disabled = !!(this.run || this.serverTask);
    this.resumeText.textContent = this.resumeError || offer?.detail ||
      (offer ? `上次的脚本停在第 ${offer.step} 步，是否继续？` : "");
  }

  // 补齐后继续 and 原地打旗 leave when the task moves on. A press already on its way
  // to one would reach what took its place: 停止, a bookmark, or each other. For a
  // second a press there does nothing.
  taskButtonPlaces() {
    return [this.fillButton, this.sigButton].filter(b => b && !b.hidden && b.textContent !== "先补齐再开始")
      .map(button => ({ button, place: button.getBoundingClientRect?.() })).filter(({ place }) => place?.width);
  }

  guardGonePlaces(shown) {
    const gone = shown.filter(({ button }) => button.hidden);
    if (!gone.length) return;
    this.gonePlaces = [...this.gonePlaces ?? [], ...gone];
    setTimeout(() => { this.gonePlaces = this.gonePlaces.filter(old => !gone.includes(old)); }, 1000);
  }

  render() {
    if (!this.hud) return;
    const shown = this.taskButtonPlaces();
    this.syncEarlyRecovery();
    this.renderPolicyNotice();
    this.renderCheckpoint();
    const mode = this.run?.mode || (this.serverTask ? "route" : "");
    // Only a start or a continue still waiting for its first report has replyBy.
    // It is for display: requested would also hold back the task's STW plan.
    // The wait comes first, as a portrait phone cuts the end of this line off.
    const asked = this.serverTask?.replyBy ? this.serverTask : null;
    if (asked && performance.now() >= asked.replyBy) asked.replyLate = true;
    const late = asked?.replyLate && "未收到回执，请重登核对", reply = asked && (late || "等待启动回执");
    this.summary.textContent = this.serverTask ? `${asked ? `${late || "等待回执"} · ` : ""}${this.serverTask.title} · ${this.serverTask.detail}`
      : mode ? `${labels[mode]} · ${this.status}` : this.status;
    if (this.encounterRecovery) {
      const detail = { recovering: "正在回复", no_recovery: "暂无可用回复", busy: "等待当前操作结束" };
      this.summary.textContent += ` · 遇敌暂停 · ${detail[this.encounterRecovery] ?? "等待体力恢复"}`;
    }
    this.pauseButton.hidden = !mode;
    this.pauseButton.textContent = this.waitingForTile() ? "保持暂停" :
      this.serverTask?.state === "paused" && this.serverTask.pauseKind === "confirm_mm" ? "核对" :
      this.run?.paused || this.serverTask?.state === "paused" ? "继续" : "暂停";
    this.pauseButton.className = this.waitingForTile() ? "sa-assist-hold" : "";
    this.stopButton.hidden = !mode;
    if (this.stwWatchText) this.summary.textContent += " · " + this.stwWatchText;
    this.panelStatus.textContent = this.summary.textContent;
    const result = this.lastScriptResult;
    const finished = result && result.text === this.status && !this.status.includes("契约不符");
    // The open panel hides the bar. The script page has the wait in its command
    // line; other pages show it here. Both at once would move the page's buttons.
    const notice = asked && this.panel.dataset.scriptVisible !== "true" ||
      this.encounterRecovery || this.stwWatchText || this.run?.paused || this.serverTask?.state === "paused";
    this.panelStatus.hidden = !notice && (!!mode || this.status === "待命" || !!finished);
    this.contractResult.hidden = !result?.tally;
    this.contractResult.textContent = result?.tally ? [result.title, result.tally].filter(Boolean).join(" · ") : "";
    this.scriptHelp?.show(this.serverTask?.helpId);
    if (this.sigButton) {
      const action = this.sigHuntAction();
      this.sigButton.hidden = !action;
      this.sigButton.textContent = action === "sig-flag-stop" ? "停止打旗" : "原地打旗";
    }
    this.panelPause.hidden = this.pauseButton.hidden;
    this.panelPause.textContent = this.pauseButton.textContent;
    this.panelStop.hidden = this.stopButton.hidden;
    const readingGuide = this.page === "script" && this.gameGuide?.panel.open;
    this.startButton.hidden = !!mode || !!readingGuide || this.page !== "script";
    const chosen = this.page === "script" ? this.catalog?.find((entry) => entry.id === this.catalogID) : null;
    const selected = !!chosen && this.catalogSelect.value === chosen.id;
    this.startButton.disabled = this.page !== "script" || !selected || !chosen.native && !chosen.steps?.length;
    this.startButton.textContent = chosen && (chosen.fillItems?.length || chosen.reason && !chosen.startAnyway) ? "运行并检查条件" : chosen?.reason && chosen.startAnyway ? "仍然开始" : "运行脚本";
    const pausedFill = this.serverTask?.state === "paused" && !!this.serverTask.fillItems?.length;
    this.fillButton.hidden = !pausedFill && (!!mode || readingGuide || !selected || !chosen.fillItems?.length);
    const filling = pausedFill && this.fillPending === this.serverTask;
    this.fillButton.disabled = !!filling;
    this.fillButton.textContent = filling ? (this.fillDeadline ? "等待补给回执" : "未收到回执，请重登核对") : pausedFill ? "补齐后继续" : "先补齐再开始";
    if (this.execution) {
      const task = this.serverTask, local = this.run;
      const state = filling ? "等待补给回执" : reply ? reply :
        task?.state === "paused" || local?.paused ? "暂停" : "执行中";
      this.execution.textContent = task ? [state, task.title, task.id, task.detail].filter(Boolean).join(" · ") :
        local ? [state, local.routeID || labels[local.mode], this.status].filter(Boolean).join(" · ") :
        selected ? "待启动 · " + scriptLabel(chosen) : "先选任务或搜索，再选一条脚本。只检查条件不会启动。";
      this.execution.hidden = !!readingGuide;
    }
    if (this.goBookmark) this.goBookmark.disabled = !!mode;
    this.clearPoint.hidden = !this.profile.destination;
    this.clearPoint.disabled = !!mode || !this.profile.destination;
    this.hp.disabled = !!mode;
    this.catalogPicker.disabled = !!mode;
    const run = this.run;
    const step = run?.steps[run.cursor];
    this.trainingReport.hidden = !this.trainingSummary;
    this.trainingText.textContent = this.trainingSummary || "";
    this.scriptProgress.textContent = this.serverTask?.detail || (run?.mode === "route" && step
      ? `步骤 ${run.cursor + 1} / ${run.steps.length} · ${step.text}` : "");
    this.syncScriptRunner?.(reply);
    this.renderRoutePoints(!!mode);
    this.guardGonePlaces(shown);
  }

  // renderRoutePoints shows where the map-page points are and offers to clear
  // them (#670).
  renderRoutePoints(busy) {
    let steps = [];
    try { steps = parseRoute(this.profile.route).filter((step) => ["walk", "exit", "position"].includes(step.op)); } catch { /* nothing to show */ }
    const marked = mapPointLines(this.profile.route, this.profile.points);
    const points = steps.filter((step) => marked.has(step.line));
    const others = steps.filter((step) => !marked.has(step.line));
    this.routePoints.hidden = !!this.routeEditor?.hidden || this.catalogID !== "" || !steps.length;
    if (this.routePoints.hidden) return;
    const { field } = this.host.state();
    const names = [...new Set(points.map((step) => floorLabel(field, step.floor, step.floorName)))];
    this.routePointsText.textContent = [
      points.length ? `已选 ${points.length} 个点 · ${names.join("、")}` : "",
      others.length ? `另有 ${others.length} 行移动指令不是地图页选点` : "",
    ].filter(Boolean).join(" · ");
    this.clearRouteButton.hidden = !points.length;
    // Other movement lines (hand-written, or old points saved without their
    // map) cannot be told apart, so they go only with the whole route.
    this.resetRouteButton.hidden = !others.length;
    this.clearRouteButton.disabled = this.resetRouteButton.disabled = busy && !this.run?.paused;
  }

  // clearRoute removes the map-page points, or with reset the whole route
  // once the player confirms.
  clearRoute(reset = false) {
    if (this.serverTask || this.run && !this.run.paused) return;
    if (reset && !confirm("这条路线里有不是地图页选点的移动指令（手写或旧选点），无法单独清除。要把整条路线重置为默认吗？")) return;
    const label = reset ? "已重置路线" : "已清除选点";
    if (this.run) this.finish(label);
    this.profile.route = reset ? initial.route : clearRoutePoints(this.profile.route, this.profile.points);
    this.profile.points = [];
    if (this.routeText) this.routeText.value = this.profile.route;
    if (this.message) this.message.textContent = `${label}，请在地图页重新选点`;
    if (this.hud) this.readProfile();
  }

  // routeRemedy names the panel action that removes a route line: 清除选点
  // for a map-page point, otherwise 重置路线 (#670).
  routeRemedy(step) {
    return mapPointLines(this.profile.route, this.profile.points).has(step.line) ? "清除选点" : "重置路线";
  }

  // checkRouteFloor refuses to start a route whose first points are on
  // another map, instead of failing at once on line 1 (#670).
  checkRouteFloor(steps, field, local, cursor = 0) {
    const problem = routeFloorProblem(steps, field, { cursor, local });
    if (!problem) return;
    if (!local) throw new Error(`第 ${problem.step.line} 行的${problem.message}，请先前往该地图`);
    throw new Error(`${problem.message}。请先前往该地图，或点「${this.routeRemedy(problem.step)}」后重新选点`);
  }

  // routeFloorPause pauses a running route whose next point is on another
  // map, e.g. after the player moved during a pause (#670).
  routeFloorPause(run, step, field) {
    if (step.floor === undefined || step.floor === field.floor) return false;
    const problem = routeFloorProblem([step], field);
    this.pause();
    this.show(`第 ${step.line} 行 · ${problem.message} · 已暂停`);
    return true;
  }

  // #189-1008/1009/1010. Random means no assistant movement. Only
  // deliberate radio changes take control, never a saved preference.
  chooseEncounter(index, now = performance.now()) {
    if (this.serverTask || this.run?.mode === "route") return this.syncClassic?.();
    if (!index) {
      if (this.run) this.finish("随机遇敌 · 自行走动");
      return this.syncClassic?.();
    }
    if (this.run && (this.run.paused || this.run.mode !== "train")) return this.syncClassic?.();
    if (index === 1 && this.policy.protectPoint) {
      this.message.textContent = "请先关闭原地锁定再切换快速遇敌";
      return this.syncClassic?.();
    }
    const delay = index === 1 ? stwQuickDelay(this, now) : 0;
    const before = this.policy.stationary;
    this.policy.stationary = index === 1;
    try {
      if (this.run) {
        this.clearTarget();
        this.run.anchor = null;
        this.run.readyAt = delay ? now + delay : 0;
      } else {
        this.start(now, "train", "", "", 0, delay);
      }
      this.savePolicy();
    } catch (e) {
      this.policy.stationary = before;
      this.message.textContent = e.message;
      this.syncClassic?.();
    }
  }

  start(now, mode = this.profile.mode, route = this.profile.route, routeID = "", cursor = 0, delay = 0) {
    const { field, battle, blocked, slots, status } = this.host.state();
    if (!field?.self || !status || battle || blocked || field.locked || field.follower) throw new Error("请在可自由移动的地图上开始");
    const { hp, name, level, captureHp, destination } = this.profile;
    if (!Object.hasOwn(labels, mode) || !Number.isInteger(hp) || hp < 1 || hp > 100) throw new Error("请输入有效的体力百分比");
    if (mode === "capture" && (!name || !Number.isInteger(level) || level < 1 || level > 999 ||
        !Number.isInteger(captureHp) || captureHp < 1 || captureHp > 100 || slots !== true)) {
      throw new Error(slots === false ? "宠物栏已满" : "请填写宠物名称、等级，并确保宠物栏有空位");
    }
    const steps = mode === "route" ? parseRoute(route) : [];
    if (mode === "route" && cursor >= steps.length) throw new Error("脚本已改动，断点超出脚本范围，请从头开始");
    if (mode !== "route" && destination) {
      const { floor, x, y } = destination;
      if (field.floor !== floor || !field.plainWalkable(x, y)) throw new Error("遇敌地点不在当前可通行区域，请在平时设置改为原地遇敌");
      steps.push({ op: "walk", args: [x, y], line: 1, text: `前往遇敌地点 (${x}, ${y})` });
    }
    const local = mode === "route" && route === this.profile.route;
    if (mode === "route") this.checkRouteFloor(steps, field, local, cursor);
    const discard = [...new Set(steps.slice(cursor).flatMap(step => step.op === "drop" ? step.names : []))];
    if (discard.length && !confirm(`这条路线会丢弃背包里名称完全匹配的整堆道具：${discard.join("、")}。确定运行？`)) {
      throw new Error("已取消运行，未丢弃道具");
    }
    this.host.takeMovement();
    this.stwBypass = null;
    this.run = {
      mode, hp, name, level, captureHp, steps, cursor, readyAt: delay ? now + delay : 0, entered: false, floor: field.floor, routeID,
      routeHash: mode === "route" ? routeFingerprint(steps) : "",
      mapSequence: this.mapSequence,
      paused: false, caught: false, captureAttempts: 0, lastBattleWait: this.battleSequence,
    };
    this.run.local = local;
    this.clearTarget();
    this.resumeError = "";
    this.checkpointOffer = null; // starting something else answers the offer
    this.reportRoute(this.run);
    this.show(cursor ? `从第 ${cursor + 1} 步继续` : "准备出发");
    stwWatchTick(this, now, true);
    this.render();
    this.tick(now);
  }

  pause() {
    if (!this.run || this.run.paused) return;
    this.clearTarget();
    this.run.paused = true;
    this.syncPolicy();
    this.show("已暂停");
  }

  resume(now) {
    if (!this.run?.paused) return;
    if (this.teamSession?.control) this.teamSession.control.paused = false;
    if (stwWatchTick(this, now, true)) return;
    this.run.paused = false;
    this.reenterRouteStep(this.run);
    this.syncPolicy();
    this.run.deadline = now + (this.run.steps[this.run.cursor]?.op === "hunt" ? 300000 : 90000);
    this.show("继续运行");
    this.tick(now);
  }

  finish(reason, keepCheckpoint = false) {
    if (this.teamSession?.control) stwEndControl(this.teamSession);
    if (this.drops && this.run?.dropQueue === this.drops) this.stopDrops("路线结束，已停止丢弃");
    this.clearTarget();
    // A finished or stopped route clears the server's copy; changing
    // character keeps it for the next login.
    if (this.run?.mode === "route" && this.run.reported !== undefined && !keepCheckpoint) {
      this.host.controlTask?.({ action: "checkpoint", step: 0 });
    }
    this.run = null;
    if (this.stwWatch?.owner && typeof this.stwWatch.owner === "object") this.stwWatch = null;
    this.syncPolicy();
    this.show(reason);
    this.render();
  }

  // STW #131 records the local attempt, not proof of consumption. Keep
  // both clocks outside saved/shareable plans and across consecutive fights.
  timedOptions(message, now = performance.now()) {
    if (!this.key || !message.wild || message.pvp || message.watch || message.event ||
        message.assistCapture || this.run?.paused || this.run?.mode === "capture" ||
        this.serverTask && this.serverTask.state !== "running") return;
    const ready = (rule, guard) => rule.enabled && !(now < rule.until) && guard || "";
    return {
      exp: ready(this.timedItems.exp, message.timedExpGuard),
      water: ready(this.timedItems.water, message.timedWaterGuard),
    };
  }

  sentTimedItem(timed, now = performance.now()) {
    this.timedItems[timed.key].until = now + 3600000;
    this.pendingTimed = timed;
    this.showTimedItem(timed, "已提交，等待回合结果");
  }

  showTimedItem(timed, text) {
    this.timedItems[timed.key].status = timed.name + " · " + text;
    if (this.timedStatus) this.timedStatus.textContent = this.timedSummary();
  }

  timedSummary() {
    return [this.timedItems.exp.status, this.timedItems.water.status].filter(Boolean).join(" / ");
  }

  finishTimedItem(events = [], slot) {
    const timed = this.pendingTimed;
    if (!timed) return;
    this.pendingTimed = null;
    const applied = events.some(e => (e.actor ?? 0) === slot && e.kind === "item" && e.skill === timed.name &&
      (e.target ?? 0) === slot && e.result === "hit");
    this.showTimedItem(timed, applied ? "已生效" : "未确认生效，本小时不重试");
  }

  pong(m) { stwCarePong(this, m); }
  serverError(m) { stwCareError(this, m); }
  marked(m) { stwCareMark(this, m); }
  teamChat(m) { stwCareChat(this, m); stwTeamChat(this, m); }
  quizReply(m) { return stwQuizReply(this,m); }
  teamChanged(m) {
    const rule = this.teamSession?.rosterRule;
    if (rule && !(m.slot ?? 0) && (!m.used || m.id !== rule.self.id)) this.teamSession.rosterRule = null;
    const link = this.teamSession?.control;
    if (link && ((m.slot ?? 0) === 0 || (m.slot ?? 0) === link.slot)) {
      const leader = (m.slot ?? 0) === 0;
      if (!m.used || m.id !== (leader ? link.self.id : link.id) || !leader && m.name !== link.name)
        stwEndControl(this.teamSession);
    }
  }
  teamMail(m) { stwTeamMail(this, m); }

  quickReady(screen, now, message) {
    return stwQuickReady(screen, now, this.battleOptions(message).stw);
  }

  battleOptions(message) {
    if (!this.powered) return {};
    const pve = !message.watch && !message.pvp && !message.event;
    const run = this.run;
    const task = this.serverTask;
    const working = task?.state === "running";
    const hunt = pve && message.wild && working && this.taskCapture?.taskID === task.id
      ? this.taskCapture : null;
    const capture = hunt && !hunt.caught ? hunt : pve && run?.mode === "capture" && !run.paused && !run.caught
      ? { name: run.name, level: run.level, hp: run.captureHp, attempts: run.captureAttempts } : null;
    // A manual route can also request battles. Only movement is transit.
    const step = run?.steps?.[run.cursor];
    const walking = run && !run.paused && (step?.op === "walk" || step?.op === "exit");
    const travel = task ? working && message.assistTravel : !run || walking;
    const roam = travel || (!task && run?.mode === "train" && !run.paused);
    const flee = !!(pve && message.wild && !message.noEscape && (
      (hunt && (hunt.caught || hunt.attempts >= 8)) ||
      (!capture && !message.assistCapture && (working && message.assistEscape || roam && this.policy.autoFlee))));
    const rock = working && (task.id === "quest:dream-trip" || task.id === "quest:mine-certificate" || task.id === "quest:meng-cave" || task.id === "quest:yam-trip") && message.event && !message.watch && !message.pvp;
    // Automate this required event only, leaving the saved
    // manual/quick preference and wild encounter policy unchanged.
    const guard = message.assistGuard === true && message.event && !message.watch && !message.pvp;
    const train = guard || stwChallenge(this, message) || working && message.assistTraining && (pve && message.wild || !!rock);
    const plan = message.pvp || message.watch ? null : stwTaskPlan(this);
    const stw = message.pvp || message.watch ? null : plan?.rules ?? this.policy.stw;
    const pets = stw && this.host.details?.()?.pets;
    const stwRide = pets?.pets?.find(x => (x.slot ?? 0) === (pets.ride ?? 0));
    // These predicates may only choose a command in an existing auto turn.
    // They must never trigger auto play or interrupt a required encounter.
    const stwRetreat = stw && this.stwEncounter && pve && message.wild && roam && !message.noEscape &&
      !message.assistTraining && !message.assistGuard && !message.assistCapture && !capture && !train ? {
        state: this.stwEncounter,
        lock: stw.lockEnabled === true ? stwRoster(stw.lockNames) : [],
        avoid: stw.fleeEnabled === true ? stwRoster(stw.fleeNames) : [],
        unmounted: stw.fleeUnmounted === true,
      } : null;
    const timed = stw && this.timedOptions(message);
    const swap = stw && this.swapRequest && {
      request: this.swapRequest, reason: this.swapReason(message, pets, this.swapRequest),
    };
    return { ...(stw ? { stw, stwRide, stwRetreat, timed, swap,
      wild: !!message.wild && !message.assistGuard && !message.assistCapture && !message.assistTraining,
      hunt: !task && (!run || run.mode === "train" && !run.paused) ? this.stwHunt : null,
      huntAttempts: this.stwHuntAttempts ?? 0 } : {}), ...(plan ? { stwActions: Object.fromEntries(stwActionKeys.map(k => [k, plan.actions[k]])) } : {}), capture, managed: !!(run || task), caught: pve && !!run?.caught, flee, train, noEscape: !!message.noEscape };
  }

  floorEntered() {
    this.finishGuard("guard-cancel");
    this.mapSequence++;
    if (this.bookmarkNote) this.bookmarkNote.textContent = "";
    for (const input of this.bookmarkCoords ?? []) input.value = "";
    this.selected = null;
    this.render();
    if (this.powered && leftVisible(this, "script")) this.askCatalog();
    else this.catalogOutdated = true;
  }


  battleStarted(message = {}, quick) {
    if (!this.powered) return;
    if (this.fieldSpell?.pending) this.stopFieldSpell("施放尚未确认，进入战斗后已停止。");
    // 406F55..406FE0: count only quick or challenge entries. The
    // history remains available when the player scrolls or opens chat.
    const every = this.policy.clearBattles;
    if (message !== this.lastCounted && !message.watch && !message.pvp &&
        (quick || stwChallenge(this, message)) && Number.isInteger(every) && every > 0) {
      this.lastCounted = message;
      this.clearCount = (this.clearCount || 0) + 1;
      if (this.clearCount >= every) {
        this.clearCount = 0;
        this.host.clearChatDisplay?.();
      }
    }
    stwCaptureStart(this, message);
    if (this.swapBattle) this.endBattleSwap();
    this.swapBattle = message;
    this.stwActivePlan = stwMatchScene(this, message);
    this.stwHuntAttempts = 0;
    this.stwBattleAt = performance.now();
    if (this.swapRequest) {
      const reason = this.swapReason(message, this.host.details?.()?.pets, this.swapRequest);
      if (reason) this.skipBattleSwap(this.swapRequest, reason);
    }
    this.finishTimedItem();
    this.flushQuickReceipt();
    // Shared by normal and quick turns, never by two battles or saved plans.
    this.stwEncounter = {};
    this.reportPetGuards = new Map((this.host.details?.()?.pets?.pets ?? []).map(p=>[p.slot ?? 0,{
      guard:p.feedGuard, name:p.freeName || p.name, level:p.level, sprite:p.sprite,
    }]));
    startStwStats(this, message, quick);
    this.reportTacticFallback(this.stwActivePlan ? ["场景方案 · " + this.stwActivePlan.name] : []);
    this.finishGuard("guard-cancel");
    this.clearTarget();
    // Some tasks hunt adults. Follow the server-approved
    // slots even when an underlevel pet of the same species appears.
    const id = this.serverTask?.id;
    const levels = id === "quest:ranch-blue" ? [25, 27] : id === "capture:74" ? [15, 16] :
      id === "capture:221" || id === "capture:224" ? [15, 17] :
      id === "capture:222" || id === "capture:223" ? [18, 22] : null;
    const level = levels ? (message.fighters ?? []).find(f => !f.captureDenied &&
      f.name === message.assistCapture && f.level >= levels[0] && f.level <= levels[1])?.level ?? -1 : 1;
    this.taskCapture = message.assistCapture && this.serverTask?.state === "running" ? {
      taskID: this.serverTask.id, name: message.assistCapture, level, hp: 10, attempts: 0, caught: false,
      targets: new Set((message.fighters ?? []).filter((fighter) => fighter.level === level &&
        fighter.name === message.assistCapture && !fighter.captureDenied).map((fighter) => fighter.slot)),
    } : null;
    this.combat = quick ? { roster: new Map((message.fighters ?? []).map((f) => [f.slot ?? 0, f])),
      mySlot: message.mySlot ?? 0, turn: 0, pending: [], next: 0 } : null;
    if (this.combat) this.combat.latest = this.combat.roster;
    this.updateBattleLog();
    if (this.run) {
      this.run.captureAttempts = 0;
      if (!this.run.paused) this.show("战斗中");
    }
  }

  battleSnapshot(fighters) {
    return new Map([...fighters].map(([slot, fighter]) => [slot, {
      slot, name: fighter.f.name, level: fighter.f.level, hp: fighter.hp, maxHp: fighter.f.maxHp,
      gone: fighter.gone, rideName: fighter.f.rideName, rideHp: fighter.rideHp, rideMaxHp: fighter.f.rideMaxHp,
    }]));
  }

  reportBattleRoster(fighters) {
    const c = this.combat;
    if (!c) return;
    const roster = this.battleSnapshot(fighters);
    c.latest = roster;
    if (c.pending.length) c.pending.push({ roster, turn: c.pending.at(-1).turn });
    else { c.roster = roster; this.updateBattleLog(); }
  }

  reportBattleAction(turn, event, fighters, actualTarget) {
    const c = this.combat;
    if (!c) return;
    const roster = this.battleSnapshot(fighters);
    const action = quickBattleAction(event, c.latest, roster, actualTarget);
    c.latest = roster;
    c.pending.push({ action, roster, turn });
  }

  // The quick combat log is still showing this fight's actions: the battle
  // presentation is not over yet, so finish (result, BattleDone) waits.
  quickReplaying() {
    return !!(this.combat && this.policy.combatLog && this.combat.pending.length);
  }

  // #187 and #189-1467. History belongs to this character session only.
  quickHistory = [];

  swapReason(message, pets, request) {
    if (!this.key) return "请先进入游戏";
    if (message && (!message.wild || message.event || message.watch || message.pvp || !message.assistSwap))
      return "本场不支持换宠或任务已锁定阵容";
    if (this.run?.paused || this.serverTask && this.serverTask.state !== "running") return "任务已暂停";
    if (this.run?.mode === "capture" || message?.assistCapture) return "抓宠中保留原战宠";
    if (!request) return "";
    const p = pets?.pets?.find(p => (p.slot ?? 0) === request.slot);
    if (!p || p.feedGuard !== request.guard) return "所选宠物已变更";
    if (!(p.hp > 0)) return "所选宠物已倒下";
    if ((pets.ride ?? 0) === request.slot) return "所选宠物正在乘骑";
    return swapCandidate(p, pets) ? "" : "所选宠物不在待命";
  }

  skipBattleSwap(request, reason) {
    if (this.swapRequest !== request) return;
    this.swapRequest = null;
    this.swapStatus = "取消换宠 · " + reason;
  }

  sentBattleSwap(request) {
    this.swapRequest = null;
    this.swapPending = request;
    this.swapStatus = "已请求换上 " + request.name + "，等待回合结果";
  }

  endBattleSwap() {
    if (this.swapRequest || this.swapPending) this.swapStatus = "战斗结束，换宠未完成";
    this.swapBattle = this.swapRequest = this.swapPending = null;
  }

  toggleBattleSwap() {
    if (this.swapRequest) this.skipBattleSwap(this.swapRequest, "已手动取消");
    else if (!this.swapPending) {
      const pets = this.host.details?.()?.pets;
      const p = pets?.pets?.find(p => p.feedGuard === this.swapSelect.value && swapCandidate(p, pets));
      if (p && !this.swapReason(this.swapBattle, pets)) {
        this.swapRequest = { guard: p.feedGuard, slot: p.slot ?? 0, name: p.freeName || p.name };
        this.swapStatus = "";
      }
    }
    this.syncBattleSwap(this.host.details?.()?.pets);
  }

  syncBattleSwap(pets) {
    const select = this.swapSelect;
    const choices = (pets?.pets ?? []).filter(p => swapCandidate(p, pets));
    const key = JSON.stringify(choices.map(p => [p.feedGuard, p.hp, p.freeName, p.level]));
    if (this.swapListKey !== key) {
      const before = select.value;
      this.swapListKey = key;
      select.replaceChildren();
      element("option", choices.length ? "选择待命宠" : "暂无可用待命宠", select, { value: "" });
      for (const p of choices) {
        const opt = element("option", p.freeName || p.name, select, {value:p.feedGuard});
        opt.title = ((p.slot ?? 0) + 1) + " · Lv." + p.level + " HP " + p.hp;
      }
      select.value = choices.some(p => p.feedGuard === before) ? before : "";
    }
    const queued = this.swapRequest, reason = this.swapReason(this.swapBattle, pets);
    select.disabled = !!(queued || this.swapPending || reason || !choices.length);
    this.classicSwap.checked = !!queued;
    this.classicSwap.disabled = !queued && (select.disabled || !select.value);
    this.classicSwap.title = reason || "仅下一次野战，换宠占用人宠双方回合";
    const status = queued ? queued.name + (this.swapBattle ? " · 等待本场行动" : " · 等待下一场") : this.swapStatus || "";
    if (this.swapNotice && this.swapNotice.textContent !== status) this.swapNotice.textContent = status;
  }

  mountQuickReport() {
    const page = this.pages.get("report").section;
    const group = title => {
      const box = element("fieldset", "", page);
      element("legend", title, box);
      return box;
    };
    this.reportStats = [["人物资料",1335], ["战宠资料",1511], ["骑宠资料",1512]].map(([title,id]) =>
      element("output", "", group(title), {class:"sa-stw-location", "data-stw":"187-" + id}));
    const locks = group("锁定");
    locks.classList.add("stw-report-locks");
    const restore = this.reportFighter = stwBox(locks, "锁战宠", false, "187-1503");
    this.fighterChoice = element("select", "", locks, {"aria-label":"锁战宠对象","data-stw":"187-1514"});
    const ride = this.reportRide = stwBox(locks, "锁骑宠", false, "187-1504");
    this.rideChoice = element("select", "", locks, {"aria-label":"锁骑宠对象","data-stw":"187-1451"});
    ride.title = "本次在线落马战后或下机后自动骑回，手动下骑解除。";
    this.fighterChoice.onchange = this.rideChoice.onchange = () => this.syncQuickReport();
    ride.onchange = () => {
      const p = this.reportMount;
      const current = this.host.details?.();
      if (p && !current?.battle && !this.host.state().battle && current?.pets?.pets?.includes(p) &&
          (p.rideLocked || (p.slot ?? 0) === (current.pets.ride ?? 0))) {
        this.host.petState?.(p.slot ?? 0, ride.checked ? "lockRide" : "unlockRide");
      }
      ride.checked = !!p?.rideLocked;
    };
    restore.onchange = () => {
      const session = stwCareState(this);
      const p = this.reportBattlePet;
      if (!restore.checked) stwCareDisable(session,"lock","已解除锁战宠。");
      else if (!this.powered || !this.key || !p || !stwArmBattleLock(this,session,this.host.details?.(),p))
        stwCareDisable(session,"lock","请先选独立战宠，并关闭自动换宠。");
      else session.note = "锁定 " + (p.freeName || p.name) + "。仅战外待命、空战位可恢复。";
      restore.checked = !!session.enabled.lock;
      this.lockNote.textContent = session.lockReason = session.note;
    };
    // Messages are exceptional. Do not consume a fifth row when idle.
    this.lockNote = element("output", "", locks, {role:"status"});
    this.swapNotice = element("output", "", locks, {role:"status"});
    this.tacticNotice = element("output", "", locks, {role:"status","aria-label":"最近一次行动调整"});
  }

  // #187 lists all five slots. Choosing a row never sends a pet command.
  // The game can only lock an existing mount. A waiting fighter is eligible
  // only if the battle position is empty.
  syncLockList(select, roster, current, available, locked, busy) {
    const key = p => p ? String(p.slot ?? 0) : "";
    const slots = Array.from({length:5},(_,i)=>roster.find(p=>(p.slot ?? 0)===i));
    const rows = slots.map((p,i)=>[key(p), p ? (i+1)+" "+(p.freeName || p.name)+" Lv:"+p.level : (i+1)+" 空", !!p && available(p)]);
    const stamp = JSON.stringify([key(current),rows,slots.map(p=>p?.feedGuard)]);
    if (select.stamp !== stamp) {
      select.stamp = stamp;
      select.replaceChildren();
      element("option","",select,{value:""});
      for (const [value,label,enabled] of rows) {
        element("option",label,select,{value:value || "empty-"+select.children.length}).disabled = !enabled;
      }
      select.value = key(current);
    }
    select.disabled = busy || locked || !rows.some(row=>row[2]);
    if (locked) select.value = key(current);
    return slots.find(p=>p && key(p)===select.value && available(p));
  }

  mountBattleStats(page) {
    const records = element("fieldset", "", page);
    element("legend", "最近 20 场", records);
    element("small", "仅记录本次登录的快速战斗，关闭回放仍保留结算。", records);
    this.reportHistory = element("ol", "", records, { class: "sa-assist-history", "aria-label": "快速战斗结算" });
    this.renderQuickHistory();
    renderStwStats(page, this);
  }

  // Normal and quick battles share the same planner. Keep the latest
  // reason local and out of the playback queue, even with replay off.
  reportTacticFallback(reasons) {
    const reason = reasons.length ? reasons.join("、") + (reasons.some(r => r.includes(" → ")) ? "" : "，已跳过指定动作") : "";
    if (this.tacticNotice) this.tacticNotice.textContent = reason;
    if (this.combat && reason) this.combat.fallback = reason;
  }

  syncQuickReport() {
    if (!this.reportStats || this.leftPage !== "report") return;
    const { status, pets, battle } = this.host.details?.() ?? {};
    const roster = pets?.pets ?? [];
    const at = slot => roster.find(p => (p.slot ?? 0) === (slot ?? 0));
    this.syncBattleSwap(pets);
    const mount = roster.find(p => p.rideLocked) ?? at(pets?.ride);
    const fighter = at(pets?.battle);
    const result = this.reportExp;
    for (const [i, unit] of [status, fighter, mount].entries()) {
      const slot = unit?.slot ?? 0;
      const earned = !i ? result?.exp : unit?.feedGuard && result?.guards?.get(slot) === unit.feedGuard
        ? result.pets?.find(p => (p.slot ?? 0) === slot)?.exp : 0;
      const stats = !unit ? "" : [
        unit.name || "", unit.freeName || "", "Lv:" + (unit.level ?? 1),
        "经验还欠:" + Math.max(0,(unit.nextExp ?? 0) - (unit.exp ?? 0)),
        "当前得到:" + (earned ?? 0),
        "HP:" + (unit.hp ?? 0) + "/" + (unit.maxHp ?? 0),
        ...(!i ? ["MP:" + (unit.mp ?? 0) + "/" + (unit.maxMp ?? 0)] : []),
        "攻:" + (unit.atk ?? 0) + "　防:" + (unit.def ?? 0),
        "敏:" + (unit.agi ?? 0) + (i ? "　忠:" + (unit.loyalty ?? 0) : "　魅:" + (unit.charm ?? 0)),
        ...(!i ? ["体力:" + (unit.vital ?? 0) + "　腕力:" + (unit.str ?? 0),
          "耐力:" + (unit.tgh ?? 0) + "　速度:" + (unit.dex ?? 0)] : []),
      ].join("\n");
      if (this.reportStats[i].textContent !== stats) this.reportStats[i].textContent = stats;
    }
    const locked = !!this.careSession?.enabled.lock;
    const busy = !!battle || !!this.host.state().battle || !this.host.petState;
    const target = locked ? roster.find(p=>p.feedGuard === this.careSession.lock) : fighter;
    this.reportBattlePet = this.syncLockList(this.fighterChoice, roster, target,
      p => !!p.feedGuard && !p.egg && !p.guard && p.hp > 0 && (p.slot ?? 0) !== (pets.ride ?? 0) &&
        (p === fighter || pets.battle === -1 && p.state === "standby"), locked, busy);
    this.reportMount = this.syncLockList(this.rideChoice, roster, mount, p=>p === mount, !!mount?.rideLocked, busy);
    if (this.reportFighter.checked !== locked)
      this.lockNote.textContent = this.careSession?.lockReason || (locked ? "与背包宠物共用锁定。" : "锁战宠已解除。");
    this.reportFighter.checked = locked;
    this.reportFighter.disabled = !this.reportFighter.checked && (!this.reportBattlePet || busy || this.policy.petSwap || !!this.swapRequest || !!this.serverTask);
    this.reportRide.checked = !!mount?.rideLocked;
    this.reportRide.disabled = !this.reportMount || busy;
  }

  renderQuickHistory() {
    if (!this.reportHistory) return;
    this.reportHistory.replaceChildren();
    for (const { summary, pets, fallback } of this.quickHistory) {
      const row = element("li", summary, this.reportHistory);
      if (pets) element("small", pets, row);
      if (fallback) element("small", fallback, row);
    }
  }

  // The host calls reportBattleEnd from finish, never directly on BattleEnd.
  // Publish outside finish so drawing history cannot delay BattleDone. Also
  // flush on a back-to-back fight that starts before the next animation frame.
  flushQuickReceipt() {
    const receipt = this.combat?.receipt;
    if (!receipt || this.quickReplaying()) return;
    this.combat.receipt = null;
    settleStwStats(this, this.combat.statsEnd);
    this.combat.statsEnd = null;
    const history = this.quickHistory;
    if (receipt.seq > 0 && history.some(row => row.seq === receipt.seq)) return;
    history.unshift(receipt);
    if (history.length > 20) history.pop();
    this.renderQuickHistory();
  }

  // A level gain rotates the slot guard. BattleEnd precedes Pets on the wire,
  // but playback can defer finish until after Pets. Bind once for display
  // only, never carry the old lock permission over to a new guard.
  bindReportGains(roster, beforeUpdate = false) {
    const result = this.reportExp;
    result.waiting = false;
    for (const gain of result.pets ?? []) {
      const slot = gain.slot ?? 0, old = result.before.get(slot);
      const pet = roster.find(p=>(p.slot ?? 0) === slot);
      if (!pet?.feedGuard || !old?.guard) continue;
      if (pet.feedGuard === old.guard) {
        result.guards.set(slot,old.guard);
        if (beforeUpdate && gain.levelUp > 0) result.waiting = true;
      } else if (gain.levelUp > 0 && old.level + gain.levelUp === gain.level && pet.level === gain.level &&
          gain.name === old.name && (pet.freeName || pet.name) === old.name && pet.sprite === old.sprite) {
        result.guards.set(slot,pet.feedGuard);
      }
    }
  }

  reportBattleEnd(result) {
    if (this.reportPetGuards) {
      this.reportExp = result && {exp:result.exp, pets:result.pets, before:this.reportPetGuards, guards:new Map()};
      this.reportPetGuards = null;
      if (result) this.bindReportGains(this.host.details?.()?.pets?.pets ?? [],true);
    }
    stwCaptureEnd(this, result);
    if (this.run?.mode === "train" && (stwScreening(this) || this.stwHunt?.stopFull)) this.syncPolicy();
    this.stwActivePlan = null;
    this.endBattleSwap();
    const c = this.combat;
    if (!c) return settleStwStats(this, result);
    if (c.settlement) return;
    if (!result) { this.combat = null; this.updateBattleLog(); return; }
    const outcome = { win: "胜利", lose: "战败", escape: "撤退" }[result.result] ?? "结束";
    c.settlement = [outcome, result.exp && `经验 +${result.exp}`, ...(result.items ?? []).slice(0, 2)].filter(Boolean).join(" · ");
    c.statsEnd = result;
    c.receipt = {
      ...(c.fallback ? { fallback: c.fallback } : {}),
      seq: result.seq, summary: `人物经验 +${result.exp ?? 0} · ${outcome}`,
      pets: (result.pets ?? []).map(p => `${p.name || "宠物"} +${p.exp ?? 0}`).join(" · "),
    };
  }

  tickBattleLog(now) {
    if (!this.powered) return;
    const c = this.combat;
    if (!c) return;
    if (!this.policy.combatLog || now >= c.next) this.flushQuickReceipt();
    if (c.expires && now >= c.expires) {
      this.combat = null;
      this.updateBattleLog();
      return;
    }
    if (c.pending.length && now >= c.next) {
      const snapshot = c.pending.shift();
      c.roster = snapshot.roster;
      c.turn = snapshot.turn || c.turn;
      if (snapshot.action) c.action = snapshot.action;
      // After the result arrives the fight is over: catch up quickly instead of replaying at battle pace.
      const pace = c.settlement ? 45 : Math.max(45, Math.min(180, 1300 / (c.pending.length + 1)));
      c.next = now + (this.policy.combatLog ? pace : 0);
      this.updateBattleLog();
    } else if (c.settlement && !c.expires && !c.pending.length && now >= c.next) {
      c.expires = now + 5000;
      this.updateBattleLog();
    } else if (this.battleLog?.hidden === this.policy.combatLog) {
      this.updateBattleLog();
    }
  }

  updateBattleLog() {
    if (!this.battleLog) return;
    const c = this.combat;
    this.battleLog.hidden = !c || !this.policy.combatLog || (c.expires ?? Infinity) <= performance.now();
    if (this.battleLog.hidden) return;
    this.battleLogTitle.textContent = c.expires ? "战斗结算" : c.turn ? `快速战斗 · 第 ${c.turn} 回合` : "快速战斗";
    this.battleLogDetail.textContent = c.expires ? c.settlement : c.action?.text || "等待本回合行动";
    this.battleRosters.hidden = !!c.expires;
    if (!c.expires) this.renderBattleRosters(c);
  }

  renderBattleRosters(c) {
    const lists = this.battleSides.map(() => document.createDocumentFragment());
    for (const [slot, fighter] of [...c.roster].sort(([a], [b]) => a - b)) {
      const side = (slot < 10) === (c.mySlot < 10) ? 0 : 1;
      const row = element("li", "", lists[side], { "data-slot": slot });
      if (slot === c.action?.actor) row.dataset.acting = "";
      if (slot === c.action?.target && slot !== c.action?.actor) row.dataset.target = "";
      if (fighter.gone || fighter.hp === 0) row.dataset.out = "";
      const line = element("div", "", row);
      const name = element("span", fighter.name, line);
      name.title = fighter.name;
      if (slot === c.mySlot) row.dataset.self = "";
      const hp = fighter.hp ?? 0, max = fighter.maxHp ?? 0;
      element("span", fighter.gone ? "离场" : `${hp}/${max}`, line, { class: "sa-assist-roster-hp" });
      const bar = element("span", "", row, { class: "sa-assist-roster-bar", "aria-hidden": "true" });
      bar.style.setProperty("--hp", `${max > 0 ? Math.min(100, hp * 100 / max) : 0}%`);
      if (fighter.rideName && !fighter.gone) {
        element("small", `${fighter.rideName} · ${fighter.rideHp ?? 0}/${fighter.rideMaxHp ?? 0}`, row);
      }
    }
    this.battleSides.forEach((list, i) => {
      const scrollTop = list.scrollTop;
      list.replaceChildren(lists[i]);
      list.scrollTop = scrollTop;
    });
  }

  battleTurn(events, slot, self) {
    if (events.some(e => (e.actor ?? 0) === slot && e.kind === "capture")) this.stwHuntAttempts++;
    if (this.swapPending) {
      const { name, slot: selected, guard } = this.swapPending;
      const pets = this.host.details?.()?.pets;
      const out = (pets?.battle ?? 0) === selected &&
        pets?.pets?.some(p => (p.slot ?? 0) === selected && p.feedGuard === guard) &&
        events.some(e => e.kind === "petout" && (e.actor ?? 0) === slot && e.target === slot + 5);
      this.swapStatus = out ? name + " 已出战" : "未能换上 " + name + "，不会重试";
      this.swapPending = null;
    }
    stwCaptureTurn(this, events, slot);
    stwStatsTurn(this, events, slot, self);
    this.finishTimedItem(events, slot);
    if (this.taskCapture) {
      for (const event of events) {
        if (event.kind !== "capture" || (event.actor ?? 0) !== slot || !this.taskCapture.targets.has(event.target)) continue;
        this.taskCapture.attempts++;
        if (event.ok) this.taskCapture.caught = true;
      }
    }
    if (this.run?.mode === "capture") {
      for (const event of events) {
        if (event.kind !== "capture" || (event.actor ?? 0) !== slot) continue;
        this.run.captureAttempts++;
        if (event.ok) {
          this.run.caught = true;
          this.show("已捕获，等待战斗结束");
        }
      }
    }
  }

  battleEnded(result) {
    if (!this.powered) return;
    this.finishTimedItem();
    this.stwEncounter = null;
    this.taskCapture = null;
    this.battleSequence++;
    if (this.run?.caught) this.finish(`已捕获 ${this.run.name}`);
    else if (this.run && result === "lose") this.finish("战斗失败");
  }

  clearTarget() {
    const field = this.target?.field;
    if (field && field.target === this.target.point) {
      field.target = null;
      field.path = [];
      field.pathGoal = "";
    }
    this.target = null;
  }

  move(field, point) {
    this.target = { field, point };
    field.target = point;
  }

  walkForEncounter(field, run, now) {
    this.syncPolicy();
    if (this.policy.stationary && this.host.configure) return this.show(run.mode === "capture"
      ? `原地寻找 ${run.name} Lv.${run.level}` : "等待原地遇敌");
    if (!run.anchor) {
      run.anchor = [field.self.x, field.self.y];
      run.neighbor = null;
    }
    const [x, y] = run.anchor;
    if (field.target || field.self.moving(now)) return;
    if (this.target?.field === field && (field.self.x !== this.target.point[0] || field.self.y !== this.target.point[1])) {
      if (run.lastBlocked && now - run.lastBlocked < 700) return;
      if ((run.blockedSteps = (run.blockedSteps ?? 0) + 1) >= 5) return this.finish("无法继续走动遇敌");
      run.lastBlocked = now;
    } else {
      run.blockedSteps = 0;
    }
    if (field.self.x !== x || field.self.y !== y) {
      this.move(field, [x, y]);
      return;
    }
    const canWalk = (nx, ny) => field.plainWalkable(nx, ny) && field.canStep(x, y, nx, ny);
    if (!run.neighbor || !canWalk(...run.neighbor)) {
      run.neighbor = this.host.directions.map(([dx, dy]) => [x + dx, y + dy]).find(([nx, ny]) => canWalk(nx, ny));
    }
    if (!run.neighbor) return this.finish("旁边没有可走的格子");
    this.move(field, [...run.neighbor]);
  }

  tick(now) {
    if (!this.powered) return;
    if (this.teamSession?.speech?.job) stwSpeechSend(this,now,true);
    if (this.statPlan) this.tickStatPlan(now);
    if (this.fieldSpell && !this.statPlan?.pending) this.tickFieldSpell(now);
    if (this.fillPending && this.fillDeadline && now >= this.fillDeadline) {
      this.fillDeadline = 0;
      this.render(); // Never infer failure or auto-resubmit a paid action.
    }
    if (this.serverTask?.replyBy && !this.serverTask.replyLate && now >= this.serverTask.replyBy) {
      this.serverTask.replyLate = true;
      this.render(); // Only the wording changes: nothing is resent, unlocked or failed.
    }
    this.expirePreparation();
    if (this.policyState === "pending" && now >= this.policyWaitUntil) {
      this.policyState = "late"; // the settings are not sent again on their own
      this.render();
    }
    if (!this.drops || this.run?.dropQueue !== this.drops) this.tickDrops(now);
    this.tickEquip();
    if (this.key && this.serverTask && this.policy.stwPlans?.length) {
      const floor = this.host.state()?.field?.floor;
      if (floor !== this.stwTaskFloor) {
        this.stwTaskFloor = floor;
        this.syncPolicy();
      }
    }
    if (this.key && (this.teamSession || this.careSession)) {
      const acting = stwCareTick(this, now, !this.statPlan?.pending && !this.fieldSpell?.pending && !this.stwWatch?.blocked && !this.teamSession?.permit && !this.guard);
      const hold = !!(this.run?.mode === "train" && (acting || this.careSession?.pending || stwScreening(this)));
      if (this.careHold !== hold) {
        this.careHold = hold;
        this.syncPolicy();
      }
      if (!acting && !this.careSession?.pending) stwTeamTick(this, now);
    }
    const run = this.run;
    if (!run) return;
    if (run.readyAt && now >= run.readyAt) run.readyAt = 0;
    this.syncPolicy();
    const { field, battle, blocked, slots, status, manual } = this.host.state();
    if (!field?.self) return this.finish("已离开地图");
    if (manual || field.target && field.target !== this.target?.point) return this.finish("已由玩家接管");
    if (!battle && stwFullStop(this, slots) && !stwScreening(this)) return this.finish("宠物栏已满，停止遇敌");
    if (run.mode === "capture" && run.caught && !battle) return this.finish(`已捕获 ${run.name}`);
    if (run.mode === "capture" && slots === false && !battle) return this.finish("宠物栏已满");
    if (run.mode !== "route" && (field.floor !== run.floor || run.mapSequence !== this.mapSequence)) {
      return this.finish("地图已变更");
    }
    if (run.paused) {
      this.clearTarget();
      return;
    }
    if (run.readyAt) return this.show("等待快速遇敌");
    if (this.careHold && !battle) return this.show("等待背包或宠物回执");
    if (battle) return this.show(run.caught ? "已捕获，等待战斗结束" : "战斗中");
    if (status?.maxHp > 0 && status.hp * 100 < status.maxHp * run.hp) return this.finish("体力低于停止阈值");
    if (blocked || field.locked || field.follower) {
      this.clearTarget();
      return this.show("等待解除移动限制");
    }
    if (run.mode === "route" || run.cursor < run.steps.length) return this.routeStep(run, field, now);
    this.show(run.mode === "capture" ? `寻找 ${run.name} Lv.${run.level}` : "正在遇敌");
    this.walkForEncounter(field, run, now);
  }

  // reenterRouteStep starts a movement line afresh after a pause, so a
  // player who moved meanwhile is checked from where they now are (#670).
  // A move already sent towards a map change stays pending: the next tick
  // confirms the new map against the following waitmap line.
  reenterRouteStep(run) {
    const step = run.steps[run.cursor];
    if (run.mode !== "route" || !["walk", "exit", "position"].includes(step?.op)) return;
    if (run.walkIssued && run.steps[run.cursor + 1]?.op === "floor") return;
    run.entered = false;
  }

  // unknownFloorPause pauses, instead of ending, a map-page route whose first
  // old point (saved without its map) cannot be reached here (#670).
  unknownFloorPause(run, step, field) {
    if (!run.local || step.floor !== undefined) return false;
    const first = run.steps.find((item) => ["walk", "exit", "position", "floor"].includes(item.op));
    if (first !== step) return false;
    this.pause();
    this.show(`第 ${step.line} 行 · 选点 (${step.args[0]}, ${step.args[1]}) 没有记录地图，在 ${floorLabel(field, field.floor)} 走不到 · 已暂停，可点「重置路线」后重新选点`);
    return true;
  }

  routeStep(run, field, now) {
    const step = run.steps[run.cursor];
    if (!step || step.op === "stop") return this.finish("路线已完成");
    if (!run.entered) {
      run.entered = true;
      run.anchor = null;
      run.deadline = now + (step.op === "hunt" ? 300000 : 90000);
      run.startBattle = this.battleSequence;
      run.floor = field.floor;
      run.mapSequence = this.mapSequence;
      run.walkIssued = false;
      run.dropIssued = false;
      run.dropQueue = null;
    }
    const next = () => {
      this.clearTarget();
      run.cursor++;
      run.entered = false;
      this.reportRoute(run);
    };
    this.show(`第 ${step.line} 行 · ${step.text}`);
    if (now >= run.deadline) {
      if (step.op === "drop" && run.dropQueue && this.drops === run.dropQueue) this.stopDrops("丢弃超时，已停止");
      return this.finish(`第 ${step.line} 行等待超时`);
    }
    const changedMap = field.floor !== run.floor || run.mapSequence !== this.mapSequence;
    if (!changedMap && this.routeFloorPause(run, step, field)) return;
    if (step.op === "floor") {
      if (field.floor === step.args[0]) next();
    } else if (step.op === "position") {
      if (field.self.x === step.args[0] && field.self.y === step.args[1]) next();
    } else if (step.op === "battle") {
      if (this.battleSequence > run.lastBattleWait) {
        run.lastBattleWait = this.battleSequence;
        next();
      }
    } else if (step.op === "hunt") {
      if (this.battleSequence - run.startBattle >= step.args[0]) next();
      else if (changedMap) this.finish(`第 ${step.line} 行遇敌时地图已变更`);
      else this.walkForEncounter(field, run, now);
    } else if (step.op === "drop") {
      if (!run.dropIssued) {
        if (this.drops) return; // do not adopt a manual or after-battle queue
        run.dropIssued = true;
        run.deadline = now + 600000; // the ground clears only as dropped items vanish
        const items = this.host.details?.().inventory?.items ?? [];
        const slots = items.filter((item) => item.slot >= 9 && step.names.includes(item.name)).map((item) => item.slot);
        if (!slots.length || !this.dropItems(slots, { confirm: false, now })) return next();
        run.dropQueue = this.drops;
      }
      if (this.drops && this.drops === run.dropQueue) this.tickDrops(now);
      if (this.drops === run.dropQueue) return;
      if (run.dropQueue?.outcome !== "done") return this.finish(`第 ${step.line} 行丢弃未完成：${this.dropStatus || "队列已停止"}`);
      next();
    } else if (step.op === "walk" || step.op === "exit") {
      const [x, y] = step.args;
      const expected = run.steps[run.cursor + 1];
      if (changedMap) {
        if (run.walkIssued && expected?.op === "floor" && expected.args[0] === field.floor) next();
        else this.finish(`第 ${step.line} 行进入了意外地图`);
      } else if (field.waitingWarp) {
        return;
      } else if (field.self.x === x && field.self.y === y && step.op === "walk") {
        next();
      } else if (!field.target && !field.self.moving(now)) {
        const walkable = field.canEnter(x, y);
        const warp = walkable && !field.plainWalkable(x, y);
        if (warp && expected?.op !== "floor") return this.finish(`第 ${step.line} 行传送后须确认目标地图`);
        if (this.target?.field === field || !walkable || step.op === "exit" && !warp) {
          if (this.unknownFloorPause(run, step, field)) return;
          return this.finish(`第 ${step.line} 行无法到达 ${x}, ${y}`);
        }
        run.walkIssued = true;
        this.move(field, [x, y]);
      }
    }
  }
}
