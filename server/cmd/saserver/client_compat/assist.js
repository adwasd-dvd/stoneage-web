const labels = { train: "练级", capture: "抓宠", route: "路线" };
const initial = {
  mode: "train", hp: 30, name: "", level: 1, captureHp: 45,
  destination: null,
  points: [],
  route: "# walkpos X Y\n# waitmap 楼层号\nencounter 1\nwaitbattle\nend",
};
const defaultPolicy = { reduce: true, stationary: true, recovery: false, autoFlee: false, medicine: true, spirits: true, waterBreath: false,
  healHP: 65, petHP: 70, keepMP: 25, pauseEncounterHP: 0, resumeEncounterHP: 85, combatLog: true,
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
    count: gap.kind === "item" && gap.need > 0 ? `需要 ${gap.need}，现有 ${gap.have ?? 0}` : "",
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

// itemActionKind mirrors the item window's double click (items.ts click /
// useItem): an equipped item comes off, a bag equipment piece goes on, a
// usable item is used on the character or, for "self or pet" items, on a
// chosen target. Battle-only items, pet equipment (it needs a pet picked in
// the item window) and jigsaw pieces get no button.
export function itemActionKind(item) {
  if (item.slot < 9) return "unequip";
  if (item.type >= 29 && item.type <= 37) return "";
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
  return !entry.reason || !!entry.progress || !!entry.fillItems?.length || !!entry.startAnyway || !!showUnavailable;
}

export class FieldAssist {
  profile = { ...initial };
  policy = { ...defaultPolicy };
  key = "";
  run = null;
  status = "待命";
  target = null;
  battleSequence = 0;
  mapSequence = 0;
  selectingPoint = false;
  drops = null;
  dropStatus = "";
  dropSelection = new Set();
  batchDrop = false;
  pendingEquip = [];
  useChooser = null;

  constructor(stage, host) {
    this.host = host;
    if (stage) this.mount(stage);
  }

  mount(stage) {
    stage.classList.add("sa-assist-stage");
    const hud = this.hud = element("section", "", stage, { class: "sa-assist", "aria-label": "辅助" });
    hud.hidden = true;
    // The game listens for shortcuts on window. Keep editor keystrokes in the panel.
    hud.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && this.panel.hidden) return;
      event.stopPropagation();
      if (event.key === "Escape" && !this.panel.hidden) {
        event.preventDefault();
        this.togglePanel(false);
        this.toggle.focus();
      }
    });
    hud.addEventListener("wheel", (event) => event.stopPropagation(), { passive: true });
    const bar = element("div", "", hud, { class: "sa-assist-bar" });
    this.toggle = element("button", "辅助", bar, { type: "button", "aria-expanded": "false", "aria-controls": "sa-assist-panel" });
    this.toggle.className = "sa-assist-launch";
    this.toggle.onclick = () => this.togglePanel(this.panel.hidden);
    this.summary = element("output", "", bar, { "aria-live": "polite" });
    this.pauseButton = element("button", "暂停", bar, { type: "button" });
    this.pauseButton.onclick = () => this.toggleTaskPause();
    this.stopButton = element("button", "停止", bar, { type: "button" });
    this.stopButton.onclick = () => {
      if (this.serverTask) this.host.controlTask({ action: "stop" });
      else this.finish("已手动停止");
    };
    const panel = this.panel = element("form", "", hud, { id: "sa-assist-panel", class: "sa-assist-panel", novalidate: "" });
    panel.hidden = true;
    const heading = element("div", "", panel, { class: "sa-assist-heading" });
    element("strong", "冒险助手", heading);
    const close = element("button", "收起", heading, { type: "button" });
    close.onclick = () => { this.togglePanel(false); this.toggle.focus(); };
    const nav = element("nav", "", panel, { class: "sa-assist-tabs", "aria-label": "辅助功能" });
    const body = element("div", "", panel, { class: "sa-assist-body" });
    this.pages = new Map();
    for (const [id, title] of [["general", "常用"], ["map", "地图"], ["script", "脚本"], ["party", "队伍"], ["player", "人物"]]) {
      const section = element("section", "", body, { id: `sa-assist-${id}`, class: "sa-assist-page", "aria-label": title });
      const button = element("button", title, nav, { type: "button", "aria-controls": section.id });
      button.onclick = () => this.selectPage(id);
      this.pages.set(id, { section, button });
    }
    const general = this.pages.get("general").section;
    const battle = element("fieldset", "", general);
    element("legend", "战斗", battle);
    this.battleMode = element("select", "", element("label", "战斗方式", battle));
    for (const [mode, label] of Object.entries(battleModes)) element("option", label, this.battleMode, { value: mode });
    this.battleMode.onchange = () => this.host.setBattleMode(this.battleMode.value);
    element("small", "自动和快速都用智能出招。切换战斗画面从下一场生效。", battle);
    const battleSettings = element("button", "辅助设置", battle, { type: "button" });
    battleSettings.onclick = () => {
      battleSettings.blur();
      this.openSettings();
    };
    const checks = element("div", "", general, { class: "sa-assist-checks" });
    this.reduce = this.policyToggle(checks, "减少野怪", "reduce");
    this.recovery = this.policyToggle(checks, "自动恢复", "recovery");
    this.autoFlee = this.policyToggle(checks, "自动逃跑", "autoFlee");
    this.autoFlee.title = "遇到普通野怪时尝试逃跑。组队逃跑按原生退队规则处理。";
    const encounter = this.encounterFields = element("fieldset", "", general);
    element("legend", "遇敌", encounter);
    const row = element("label", "任务", encounter);
    this.mode = element("select", "", row);
    for (const value of ["train", "capture"]) element("option", labels[value], this.mode, { value });
    this.huntStyle = element("select", "", element("label", "遇敌方式", encounter));
    element("option", "原地等怪", this.huntStyle, { value: "stationary" });
    element("option", "附近走动", this.huntStyle, { value: "patrol" });
    this.huntStyle.onchange = () => {
      this.policy.stationary = this.huntStyle.value === "stationary";
      this.savePolicy();
    };
    this.huntNote = element("small", "", encounter);
    this.hp = element("input", "", element("label", "体力低于 (%) 时停止", encounter), { type: "number", min: "1", max: "100" });
    const capture = this.captureFields = element("fieldset", "", encounter);
    element("legend", "捕捉目标", capture);
    this.name = element("input", "", element("label", "宠物名称", capture), { maxlength: "40", placeholder: "输入完整名称" });
    this.level = element("input", "", element("label", "等级", capture), { type: "number", min: "1", max: "999" });
    this.captureHp = element("input", "", element("label", "有手下留情时，削弱至 (%) 再抓", capture),
      { type: "number", min: "1", max: "100" });
    this.encounterPoint = element("output", "", encounter);
    const map = this.pages.get("map").section;
    this.mapLocation = element("output", "", map);
    const nativeMap = element("button", "打开游戏地图", map, { type: "button" });
    nativeMap.onclick = () => {
      nativeMap.blur();
      this.host.openMap();
    };
    this.mapPreview = element("output", "在游戏画面选一个可通行的格子。", map);
    this.pickPoint = element("button", "在游戏画面选点", map, { type: "button" });
    this.pickPoint.onclick = () => {
      this.selectingPoint = true;
      this.hud.dataset.picking = "";
      this.mapPreview.textContent = "点击游戏画面上的目标格子。";
      this.render();
    };
    const mapActions = element("div", "", map, { class: "sa-assist-checks" });
    this.setPoint = element("button", "设为遇敌地点", mapActions, { type: "button" });
    this.setPoint.onclick = () => {
      this.profile.destination = this.selected;
      this.readProfile();
      this.selectPage("general");
    };
    this.clearPoint = element("button", "改为原地遇敌", mapActions, { type: "button" });
    this.clearPoint.onclick = () => { this.profile.destination = null; this.readProfile(); };
    this.appendPoint = element("button", "添加到脚本", mapActions, { type: "button" });
    this.appendPoint.onclick = () => this.appendSelectedPoint();
    const route = this.routeFields = this.pages.get("script").section;
    this.routeText = element("input", "", route, { type: "hidden" });
    this.catalogSelect = element("select", "", element("label", "选择现成脚本", route));
    const filter = element("label", "也显示当前不可运行的脚本", route, { class: "sa-assist-check" });
    this.showUnavailable = element("input", "", filter, { type: "checkbox" });
    this.showUnavailable.onchange = () => this.setCatalog(this.catalog);
    this.catalogDetails = element("div", "", route);
    this.catalogSelect.onchange = () => {
      this.catalogID = this.catalogSelect.value;
      this.describeCatalog();
    };
    this.scriptProgress = element("output", "", route);
    const points = this.routePoints = element("div", "", route, { class: "sa-assist-checks" });
    this.routePointsText = element("output", "", points);
    this.clearRouteButton = element("button", "清除选点", points, { type: "button" });
    this.clearRouteButton.onclick = () => this.clearRoute();
    this.resetRouteButton = element("button", "重置路线", points, { type: "button" });
    this.resetRouteButton.onclick = () => this.clearRoute(true);
    const partyRecruit = element("fieldset", "", this.pages.get("party").section);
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
    this.mountSettings(hud);
    const actions = element("div", "", panel, { class: "sa-assist-actions" });
    this.message = element("output", "", actions, { role: "status" });
    const controls = element("div", "", actions, { class: "sa-assist-checks" });
    this.panelStatus = element("output", "", actions);
    this.startButton = element("button", "开始遇敌", controls, { type: "submit" });
    this.fillButton = element("button", "先补齐再开始", controls, { type: "button" });
    this.fillButton.hidden = true;
    this.fillButton.onclick = () => {
      try {
        if (this.serverTask) this.fillPausedTask();
        else this.startNative(this.catalog?.find((entry) => entry.id === this.catalogID), true);
      } catch (error) {
        this.message.textContent = error.message;
      }
    };
    this.panelPause = element("button", "暂停", controls, { type: "button" });
    this.panelPause.onclick = this.pauseButton.onclick;
    this.panelStop = element("button", "停止", controls, { type: "button" });
    this.panelStop.onclick = this.stopButton.onclick;
    panel.oninput = () => { this.message.textContent = ""; this.readProfile(); };
    panel.onchange = () => this.readProfile();
    panel.onsubmit = (event) => {
      event.preventDefault();
      this.readProfile();
      try {
        if (this.run || this.serverTask || !["general", "script"].includes(this.page)) return;
        const chosen = this.catalog?.find((entry) => entry.id === this.catalogID);
        if (this.page === "script" && chosen?.native) {
          this.startNative(chosen);
          return;
        }
        this.start(performance.now(), this.page === "script" ? "route" : this.mode.value,
          this.page === "script" && chosen ? chosen.steps?.join("\n") : undefined);
      } catch (error) {
        this.message.textContent = error.message;
      }
    };
    this.setCatalog([]);
    this.selectPage("general");
    this.syncForm();
    this.render();
  }

  policyToggle(parent, label, key) {
    const row = element("label", label, parent, { class: "sa-assist-check" });
    const input = element("input", "", row, { type: "checkbox" });
    input.onchange = () => { this.policy[key] = input.checked; this.savePolicy(); };
    return input;
  }

  mountSettings(parent) {
    const dialog = this.settings = element("dialog", "", parent, { class: "sa-assist-settings", "aria-label": "辅助设置" });
    const heading = element("div", "", dialog, { class: "sa-assist-heading" });
    element("strong", "辅助设置", heading);
    const close = element("button", "关闭", heading, { type: "button" });
    close.onclick = () => dialog.close();
    const tabs = element("nav", "", dialog, { class: "sa-assist-tabs", "aria-label": "设置分类" });
    const body = element("div", "", dialog, { class: "sa-assist-settings-body" });
    const pages = new Map();
    for (const [id, label] of [["battle", "战斗"], ["player", "人物出招"], ["pet", "战宠出招"], ["recovery", "战外恢复"], ["petswap", "自动换宠"], ["display", "显示"]]) {
      const button = element("button", label, tabs, { type: "button" });
      const section = element("section", "", body, { class: "sa-assist-page", "aria-label": label });
      pages.set(id, { button, section });
      button.onclick = () => this.selectSettingsPage(id);
    }
    this.settingsPages = pages;
    const policyFields = new Map();
    const option = (parent, key, label, type = "checkbox", max = 95) => {
      const row = element("label", label, parent, { class: type === "checkbox" ? "sa-assist-check" : "" });
      const input = element("input", "", row, type === "number" ? { type, min: "0", max } : { type });
      input.onchange = () => {
        this.policy[key] = type === "checkbox" ? input.checked : Math.max(0, Math.min(max, Math.trunc(Number(input.value) || 0)));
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
      ["recovery", [["spirits", "使用已装备的恢复精灵"], ["medicine", "使用背包恢复道具"], ["waterBreath", "在水下自动使用鱼鳃草"],
        ["healHP", "人物体力低于 (%)", "number"], ["petHP", "战宠或骑宠体力低于 (%)", "number"], ["keepMP", "保留气力 (%)", "number"],
        ["pauseEncounterHP", "暂停遇敌体力 (%)，0 为关闭", "number", 99],
        ["resumeEncounterHP", "恢复遇敌体力 (%)", "number", 100]]],
      ["petswap", [["petSwap", "战斗外自动换宠（换上状态为“待”的宠物，同人物页的等待状态智能上战）"], ["petSwapHP", "出战宠物体力低于 (%) 就换，0 为不看", "number"],
        ["petSwapLoyalty", "出战宠物忠诚度低于就换，0 为不看", "number", 100], ["petSwapDown", "上一场倒下的，下一场前换一只能战斗的"],
        ["petSwapRide", "允许换掉同时乘骑的出战宠物（它仍然是骑宠）"]]],
      ["display", [["combatLog", "快速战斗时显示战况"]]],
    ]) {
      for (const args of fields) option(pages.get(id).section, ...args);
    }
    element("small", "在右侧「常用」开启自动恢复后使用这些规则。", pages.get("recovery").section);
    element("small", "只在战斗外换，只会把辅助面板「人物」页里勾了「自动换宠」的宠物换上场，间隔至少 1 分钟。", pages.get("petswap").section);
    dialog.addEventListener("keydown", (event) => {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        dialog.close();
      }
    });
    this.policyFields = policyFields;
  }

  openSettings() {
    this.cancelPoint();
    this.tactics = this.host.loadTactics();
    for (const [input, key] of this.policyFields) {
      if (input.type === "checkbox") input.checked = this.policy[key];
      else input.value = this.policy[key];
    }
    this.selectSettingsPage(this.settingsPage ?? "battle");
    if (!this.settings.open) this.settings.showModal();
  }

  selectSettingsPage(id) {
    this.settingsPage = id;
    for (const [key, { button, section }] of this.settingsPages) {
      button.setAttribute("aria-pressed", String(key === id));
      section.hidden = key !== id;
    }
    if (id === "battle") this.renderBattleSettings();
    if (id === "player" || id === "pet") this.renderTactics(id === "pet");
  }

  renderBattleSettings() {
    const page = this.settingsPages.get("battle").section;
    page.replaceChildren();
    const hp = element("input", "", element("label", "战斗中补血阈值 (%)", page), { type: "number", min: "0", max: "100", step: "5" });
    hp.value = this.tactics.healAt;
    hp.onchange = () => {
      this.tactics.healAt = Math.max(0, Math.min(100, Math.round((Number(hp.value) || 0) / 5) * 5));
      hp.value = this.tactics.healAt;
      this.host.saveTactics(this.tactics);
    };
    for (const [key, label] of [["escape", "打不过就撤退"], ["capture", "自动捕捉 1 级野怪"], ["meat", "战斗结束自动丢肉"]]) {
      this.tacticToggle(page, label, key);
    }
    const reset = element("button", "恢复战斗预设", page, { type: "button" });
    reset.onclick = () => {
      this.tactics = this.host.defaultTactics();
      this.host.saveTactics(this.tactics);
      this.renderBattleSettings();
      page.querySelector("button").focus();
    };
  }

  tacticToggle(page, label, key) {
    const row = element("label", label, page, { class: "sa-assist-check" });
    const input = element("input", "", row, { type: "checkbox" });
    input.checked = this.tactics[key];
    input.onchange = () => {
      this.tactics[key] = input.checked;
      this.host.saveTactics(this.tactics);
    };
  }

  renderTactics(pet) {
    const page = this.settingsPages.get(pet ? "pet" : "player").section;
    page.replaceChildren();
    const choices = this.host.actionChoices(pet);
    if (pet && choices.length === 1) element("small", "设定出战宠物后可选它的技能。", page);
    for (const [key, label] of [[pet ? "petFirst" : "first", "第一回合"], [pet ? "petThen" : "then", "后续回合"]]) {
      const group = element("fieldset", "", page);
      element("legend", label, group);
      const action = element("select", "", element("label", "行动", group));
      const target = element("select", "", element("label", "目标", group));
      const selected = this.tactics[key];
      const index = choices.findIndex(({ kind, name }) => kind === selected.kind && name === selected.name);
      choices.forEach(({ label }, i) => element("option", label, action, { value: String(i) }));
      if (index < 0) element("option", `${selected.name}（当前不可用）`, action, { value: "-1" });
      action.value = String(index);
      const refreshTarget = () => {
        const current = this.tactics[key], targets = this.host.actionTargets(current, pet);
        target.replaceChildren();
        for (const [id, label] of targets) element("option", label, target, { value: id });
        target.value = targets.some(([id]) => id === current.target) ? current.target : targets[0][0];
        target.disabled = targets.length < 2;
      };
      refreshTarget();
      action.onchange = () => {
        if (Number(action.value) < 0) return;
        const { kind, name, target } = choices[Number(action.value)];
        this.tactics[key] = { kind, name, target };
        refreshTarget();
        this.host.saveTactics(this.tactics);
      };
      target.onchange = () => {
        this.tactics[key].target = target.value;
        this.host.saveTactics(this.tactics);
      };
    }
    if (!pet) this.tacticToggle(page, "允许用精灵进攻", "magic");
  }

  savePolicy() {
    if (this.key) try { localStorage.setItem(`${this.key}.policy`, JSON.stringify(this.policy)); } catch { /* optional persistence */ }
    this.syncPolicy();
    this.syncView();
  }

  nativeHunt(enabled) {
    if (this.nativePatrol === enabled) return;
    this.nativePatrol = enabled;
    this.syncPolicy();
  }

  syncPolicy() {
    if (!this.key) return;
    const p = this.policy, run = this.run;
    const routeHunt = run?.mode === "route" && run.steps[run.cursor]?.op === "hunt";
    const hunt = run && !run.paused && (routeHunt || run.mode !== "route" && run.cursor >= run.steps.length)
      ? p.stationary ? "stationary" : "patrol" : this.nativePatrol ? "patrol" : "";
    const config = { regularEncounters: !p.reduce, hunt, healHP: p.recovery ? p.healHP : 0,
      petHP: p.recovery ? p.petHP : 0, keepMP: p.recovery ? p.keepMP : 0,
      medicine: p.recovery && p.medicine, spirits: p.recovery && p.spirits, waterBreath: p.recovery && p.waterBreath,
      pauseEncounterHP: p.pauseEncounterHP, resumeEncounterHP: Math.max(p.pauseEncounterHP + 1, p.resumeEncounterHP),
      petSwap: p.petSwap, petSwapHP: p.petSwapHP, petSwapLoyalty: p.petSwapLoyalty, petSwapDown: p.petSwapDown, petSwapRide: p.petSwapRide };
    const fingerprint = JSON.stringify(config);
    if (fingerprint === this.sentPolicy) return;
    this.sentPolicy = fingerprint;
    this.host.configure?.(config);
  }

  togglePanel(open) {
    this.cancelPoint();
    if (open) this.syncView();
    this.panel.hidden = !open;
    this.toggle.setAttribute("aria-expanded", String(open));
  }

  selectPage(id) {
    this.cancelPoint();
    this.page = id;
    for (const [key, { section, button }] of this.pages) {
      section.hidden = key !== id;
      button.setAttribute("aria-pressed", String(key === id));
    }
    this.message.textContent = "";
    this.render();
    if (id === "script") this.host.requestCatalog?.();
    if (id === "party" || id === "player") this.renderDetails();
  }

  // startNative starts a server-run entry after the confirmations it needs.
  // With fill, the confirmed fill order (#636) runs first and the entry
  // starts once it has bought everything; an entry whose gaps are not fatal
  // may start anyway after the player confirms. Returns the command sent.
  startNative(chosen, fill = false) {
    if (!chosen) return null;
    const gaps = scriptGapView(chosen);
    const order = fill ? gaps.fill : null;
    if (chosen.reason && !order && !gaps.startAnyway) throw new Error(chosen.reason);
    if (order && !confirm(fillPrompt(order, `开始「${chosen.title}」`))) return null;
    if (chosen.reason && !order && !confirm(`还缺：${gaps.gaps.map((gap) => gap.name).join("、")}。\n途中需要时会暂停并说明怎么补。仍然开始？`)) return null;
    const confirmRebirth = chosen.rebirth && confirm(chosen.rebirth) ? chosen.rebirth : "";
    if (chosen.rebirth && !confirmRebirth) return null;
    const confirmPet = !!chosen.confirmPet;
    if (confirmPet && !confirm("这个任务会向 NPC 交付指定宠物。继续运行？")) return null;
    const heroCampaign = chosen.id === "quest:hero-island-campaign";
    const confirmItems = chosen.materialIDs ?? [];
    const materialNames = chosen.materials?.length ? chosen.materials.join("、") : confirmItems.map((id) => `道具 ${id}`).join("、");
    const supplyOrder = chosen.id === "native-village-supply"; // confirmItems lock the listed purchases; the gold prompt shows them
    if (confirmItems.length && !supplyOrder && !confirm(`按原生任务条件，这条脚本${heroCampaign ? "可能" : "会"}消耗：${materialNames}。确认继续？`)) return null;
    const craftTravel = chosen.ticket ? `路线会使用：${chosen.ticket}。` : "";
    const craftBudget = chosen.goldBudget > 0 ? `采购最多 ${chosen.goldBudget} 石币。` : "";
    const confirmCraft = !!chosen.craft && confirm(`${craftTravel}${craftBudget}会消耗 ${chosen.craft} 并加工一次。继续？`);
    if (chosen.craft && !confirmCraft) return null;
    const purchase = chosen.ticket && chosen.goldBudget > 0 && !heroCampaign;
    const confirmGold = chosen.goldBudget > 0 && (confirmCraft || confirm(purchase
      ? `同意最多花 ${chosen.goldBudget} 石币购买并使用一件「${chosen.ticket}」？已有可用道具时直接使用。`
      : chosen.id === "native-village-supply"
        ? `这个脚本会按原生商店报价购买：${(chosen.produces ?? []).join("、")}，合计最多 ${chosen.goldBudget} 石币。允许自动支付？`
      : chosen.id === "native-village-clinic" || chosen.id === "native-charm-recovery"
        ? `这个脚本会按原生报价向${chosen.id === "native-village-clinic" ? "护士支付诊费" : "美容师支付美容费"}，合计最多 ${chosen.goldBudget} 石币。允许自动支付？`
      : chosen.id === "quest:hero-water-stone"
        ? `训练迪欧可能需要向美容师支付最多 ${chosen.goldBudget} 石币提高魅力。允许自动支付？\n取消后仍可运行，遇到需要美容的步骤会暂停。`
        : `这条路线可能需要购买通行道具或支付通行费，合计最多 ${chosen.goldBudget} 石币。允许自动支付？\n取消后仍可运行，遇到需要付费的步骤会暂停。`));
    const ticketPrompt = chosen.id.startsWith("quest:") || chosen.category === "居民任务"
      ? `任务出发或续跑时可能使用背包里的「${chosen.ticket}」。允许脚本按实际进度使用？`
      : `从这里出发会使用一件「${chosen.ticket}」。确认使用？`;
    const confirmTicket = !!chosen.ticket && (confirmCraft || (purchase ? confirmGold : confirm(ticketPrompt)));
    if (chosen.ticket && !confirmTicket) return null;
    this.host.takeMovement();
    this.serverTask = { id: chosen.id, title: chosen.title, state: "running", detail: order ? "请求先补齐再开始" : "请求启动任务" };
    const command = { action: order ? "fill" : "start", id: chosen.id, confirmPet, confirmItems, confirmGold, confirmTicket, confirmCraft, confirmRebirth, goldLimit: confirmGold ? chosen.goldBudget : 0 };
    if (order) Object.assign(command, { fillItems: order.items, fillGold: order.gold });
    else if (chosen.reason) command.startAnyway = true;
    this.host.controlTask(command);
    this.render();
    return command;
  }

  // fillPausedTask answers a pause on a missing item: the confirmed fill
  // order runs, then the task continues.
  fillPausedTask() {
    const task = this.serverTask;
    const order = task?.state === "paused" ? scriptGapView(task).fill : null;
    if (!order || !confirm(fillPrompt(order, `继续「${task.title}」`))) return null;
    const command = { action: "fill", fillItems: order.items, fillGold: order.gold };
    this.host.controlTask(command);
    return command;
  }

  setCatalog(entries) {
    this.catalog = entries;
    this.catalogSelect.replaceChildren();
    const local = element("option", "地图选点路线", this.catalogSelect, { value: "" });
    if (!this.catalogID) local.selected = true;
    const groups = new Map();
    if (!this.catalogID && !this.catalogSelected && entries.length) {
      this.catalogID = entries.find((entry) => !entry.reason)?.id ?? "";
      this.catalogSelected = true;
    }
    for (const entry of entries) {
      // An entry blocked only by gaps the panel can fill, or may start
      // without, stays in the list.
      if (!catalogListed(entry, this.showUnavailable.checked)) continue;
      const category = entry.category || "其他";
      if (!groups.has(category)) groups.set(category, element("optgroup", "", this.catalogSelect, { label: category }));
      const option = element("option", entry.title, groups.get(category), { value: entry.id });
      if (this.catalogID === entry.id) option.selected = true;
    }
    this.catalogID = this.catalogSelect.value;
    this.describeCatalog();
  }

  describeCatalog() {
    const chosen = this.catalog.find((entry) => entry.id === this.catalogID);
    this.catalogDetails.textContent = chosen
      ? [chosen.progress, chosen.purpose, chosen.contract, chosen.missing?.length ? "" : (chosen.reason && chosen.progress ? "现在接不上：" + chosen.reason : chosen.reason) || (chosen.native ? "从角色当前的任务进度继续" : `${chosen.steps?.length ?? 0} 个步骤`)].filter(Boolean).join(" · ")
      : "在地图页添加坐标，运行后到达选点并按当前路线遇敌。";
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
      if (gapView.startAnyway) element("div", "这些缺项不妨碍出发，可以仍然开始；途中需要时会暂停并说明怎么补。", this.catalogDetails, { class: "sa-assist-fill" });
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
        if (step.state !== "ready") element("small", step.detail, item);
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
    if (chosen?.native && chosen.steps?.length) {
      const details = element("details", "", this.catalogDetails);
      element("summary", "查看完整任务流程", details);
      const phases = element("ol", "", details);
      for (const phase of chosen.steps) element("li", phase, phases);
    }
    this.render();
  }

  toggleTaskPause() {
    if (this.serverTask?.state === "paused") {
      const { ticket } = this.serverTask;
      const command = { action: "resume" };
      if (ticket && confirm(`继续时允许使用「${ticket}」？取消后仍可按当前任务进度继续。`)) {
        command.confirmTicket = true;
      }
      this.host.controlTask(command);
    } else if (this.serverTask) {
      this.host.controlTask({ action: "pause" });
    } else if (this.run?.paused) {
      this.resume(performance.now());
    } else {
      this.pause();
    }
  }

  reportTask(message) {
    if (message.state === "running" || message.state === "paused") {
      // A recoverable pause names the condition that lets it continue by itself.
      this.serverTask = message.state === "paused" && message.resume
        ? { ...message, detail: `${message.detail} · ${message.resume}` }
        : message;
    } else {
      this.serverTask = null;
      this.show(message.title ? `${message.title} · ${message.detail}` : message.detail);
      if (this.page === "script") this.host.requestCatalog?.();
    }
    this.render();
  }

  syncView() {
    if (!this.panel || this.panel.hidden && this.hud.hidden) return;
    this.battleMode.value = this.host.getBattleMode();
    this.reduce.checked = this.policy.reduce;
    this.recovery.checked = this.policy.recovery;
    this.autoFlee.checked = this.policy.autoFlee;
    this.huntStyle.value = this.policy.stationary ? "stationary" : "patrol";
    const hint = this.policy.stationary ? "到遇敌区后站着等怪，无需道具。" : "在附近可走的格子之间移动引怪。";
    if (this.huntNote.textContent !== hint) this.huntNote.textContent = hint;
    const { field } = this.host.state();
    if (field?.self) {
      const location = `地图 ${field.floor} · 坐标 (${field.self.x}, ${field.self.y})`;
      if (this.mapLocation.textContent !== location) this.mapLocation.textContent = location;
    }
    if (this.page === "party" || this.page === "player") this.renderDetails();
  }

  renderDetails() {
    const { party = [], status, pets, inventory, battle } = this.host.details();
    const fmt = (actual, max) => max > 0 ? `${actual ?? 0}/${max}` : String(actual ?? 0);
    const petStats = (pet) => pet && `${pet.freeName || pet.name} Lv.${pet.level} · HP ${fmt(pet.hp, pet.maxHp)}`;
    const petAt = (slot) => pets?.pets?.find((pet) => pet.slot === slot);
    const own = status && { ...status, battlePet: petAt(pets?.battle), mount: petAt(pets?.ride) };
    const body = this.page === "party" ? this.partyDetails : this.pages.get(this.page).section;
    let details;
    if (this.page === "party") {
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
    for (const slot of this.dropSelection) if (!items.some((item) => item.slot === slot && item.slot >= 9)) this.dropSelection.delete(slot);
    this.pendingEquip = this.pendingEquip.filter((job) => items.some((item) => item.slot === job.slot && item.id === job.id));
    const dropping = this.dropping();
    const fingerprint = JSON.stringify(["player", own?.name, own?.level, own?.hp, own?.maxHp, own?.mp, own?.maxMp, own?.atk, own?.def, own?.agi,
      inventory?.gold, items, petList, pets?.battle, pets?.ride, !!battle, this.policy.petSwap, this.batchDrop, [...this.dropSelection],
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
      const row = element("div", item.name, equipGroup, { class: "sa-assist-item", title: "双击卸下" });
      row.ondblclick = () => this.itemDoubleClick(item.slot);
      pendingNote(row, item);
    }

    const [petGroup, petTools] = titled("宠物");
    const smart = element("label", "等待状态智能上战", petTools, { class: "sa-assist-check" });
    const smartBox = element("input", "", smart, { type: "checkbox" });
    smart.append(smartBox);
    smartBox.checked = !!this.policy.petSwap;
    smartBox.onchange = () => {
      this.policy.petSwap = smartBox.checked;
      this.savePolicy();
    };
    if (!petList.length) element("div", "没有携带宠物", petGroup);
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
      element("span", petStats(pet), row);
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
      const row = element("div", "", itemGroup, { class: "sa-assist-item", title: "双击使用，右键丢弃" });
      if (this.batchDrop) {
        const box = element("input", "", row, { type: "checkbox", "aria-label": `选中${item.name}` });
        box.checked = this.dropSelection.has(item.slot);
        box.onchange = () => {
          if (box.checked) this.dropSelection.add(item.slot); else this.dropSelection.delete(item.slot);
          this.renderDetails();
        };
      }
      element("span", `${item.name} ×${item.pile || 1}`, row);
      if (dropping.has(item.slot)) element("span", "丢弃中", row, { class: "sa-assist-dropping" });
      pendingNote(row, item);
      row.ondblclick = () => this.itemDoubleClick(item.slot);
      row.oncontextmenu = (event) => {
        event.preventDefault();
        this.itemRightClick(item.slot);
      };
      if (this.useChooser === item.slot) {
        const pick = element("div", "使用对象：", itemGroup, { class: "sa-assist-buttons sa-assist-target" });
        button(pick, own?.name || "自己", () => this.useOn(item.slot, 0));
        for (const pet of petList) button(pick, pet.freeName || pet.name, () => this.useOn(item.slot, pet.slot + 1));
        button(pick, "取消", () => { this.useChooser = null; this.renderDetails(); });
      }
    }
  }

  redraw() {
    if (this.page === "player" && this.panel && !this.panel.hidden) this.renderDetails();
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
    const kind = itemActionKind(item);
    if (kind === "use") this.host.itemUse?.(slot, 0);
    else if (kind === "useOn") {
      this.useChooser = slot;
      this.redraw();
    } else if (kind === "equip" || kind === "unequip") {
      const label = kind === "unequip" ? "卸下" : items.some((it) => it.slot === item.equip) ? "替换" : "装上";
      this.pendingEquip = this.pendingEquip.filter((job) => job.slot !== slot);
      this.pendingEquip.push({ slot, id: item.id, kind, label });
      this.tickEquip();
      this.redraw();
    }
  }

  useOn(slot, target) {
    this.useChooser = null;
    this.host.itemUse?.(slot, target);   // lssproto_ID_send：0 自己，1..5 第几只宠物
    this.redraw();
  }

  tickEquip() {
    if (!this.pendingEquip.length) return;
    const { battle, blocked } = this.host.state?.() ?? {};
    if (battle || blocked) return;
    const items = this.host.details?.().inventory?.items ?? [];
    for (const job of this.pendingEquip.splice(0)) {
      if (!items.some((it) => it.slot === job.slot && it.id === job.id)) continue;
      if (job.kind === "unequip") this.host.itemMove?.(job.slot, -1);  // 双击装备栏：卸到道具栏的空格
      else this.host.itemUse?.(job.slot, 0);                           // 双击装备品：服务端 ItemUse 装上（CHAR_moveEquipItem）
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
    const slots = [...this.dropSelection];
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
    queue.entries.splice(queue.entries.indexOf(entry), 1);
    queue.total -= entry.left ?? 0;
    if (!queue.entries.some((it) => it.left > 0)) return this.stopDrops(`已取消丢弃 ${entry.name}`);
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
    const inventory = this.host.details?.().inventory?.items ?? [];
    const picked = [...new Set(slots)].map((slot) => inventory.find((item) => item.slot === slot)).filter(Boolean);
    if (!picked.length) return false;
    const total = picked.reduce((sum, item) => sum + (item.pile || 1), 0);
    if (ask) {
      const prompt = picked.length > 1 ? `要丢掉这 ${picked.length} 样道具（共 ${total} 个）吗？\n${picked.map((item) => item.name).join("、")}`
        : `要丢掉 ${picked[0].name}（共 ${total} 个）吗？`;
      if (!confirm(prompt)) return false;
    }
    for (const item of picked) this.dropSelection.delete(item.slot);
    if (this.drops) {
      // Merge into the running queue. A slot already queued counts only the
      // pieces it does not track yet: a drained entry whose slot got new
      // pieces (same id or not) adds them all, so the progress stays right.
      for (const item of picked) {
        const pile = item.pile || 1;
        const entry = this.drops.entries.find((it) => it.slot === item.slot);
        if (!entry) {
          this.drops.entries.push({ slot: item.slot, id: item.id, name: item.name, left: pile });
          this.drops.total += pile;
          continue;
        }
        this.drops.total += Math.max(0, pile - (entry.id === item.id ? entry.left ?? 0 : 0));
        Object.assign(entry, { id: item.id, name: item.name, left: pile });
      }
      this.tickDrops(now);
      return true;
    }
    this.drops = { entries: picked.map((item) => ({ slot: item.slot, id: item.id, name: item.name })),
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
    if (this.page === "player" && this.panel && !this.panel.hidden) this.renderDetails();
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
    const inventory = this.host.details?.().inventory?.items ?? [];
    let left = 0;
    for (const entry of queue.entries) {
      const item = inventory.find((it) => it.slot === entry.slot && it.id === entry.id);
      entry.left = item ? item.pile || 1 : 0;
      left += entry.left;
    }
    const done = queue.total - left;
    if (done > queue.done) queue.stalls = 0;
    queue.done = done;
    const progress = `已丢 ${done}/${queue.total}`;
    const show = (status) => {
      if (this.dropStatus === status) return;
      this.dropStatus = status;
      if (this.page === "player" && this.panel && !this.panel.hidden) this.renderDetails();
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
      for (let k = 0; k < entry.left && budget > 0; k++, budget--) this.host.dropItem?.(entry.slot);
      if (!budget) break;
    }
    queue.waitUntil = now + 1200; // let ObjAppear and Inventory arrive before counting free tiles again
    show(progress);
  }

  readProfile() {
    this.profile = {
      mode: this.mode.value, hp: Number(this.hp.value), name: this.name.value.trim(),
      level: Number(this.level.value), captureHp: Number(this.captureHp.value),
      route: this.routeText.value,
      destination: this.profile.destination,
      points: livePoints(this.routeText.value, this.profile.points),
    };
    this.syncFields();
    this.render();
    if (this.key) try { localStorage.setItem(this.key, JSON.stringify(this.profile)); } catch { /* storage can be disabled */ }
  }

  syncFields() {
    const capture = this.mode.value === "capture";
    this.captureFields.hidden = !capture;
    this.captureFields.disabled = !capture;
  }

  syncForm() {
    if (!this.hud) return;
    const { mode, hp, name, level, captureHp, route } = this.profile;
    this.mode.value = mode === "capture" ? mode : "train";
    this.hp.value = hp;
    this.name.value = name;
    this.level.value = level;
    this.captureHp.value = captureHp;
    this.routeText.value = route;
    this.syncFields();
    this.render();
  }

  character(name) {
    const key = name ? `sa.assist.${name}` : "";
    if (key === this.key) return;
    this.finish("待命");
    this.key = key;
    this.serverTask = null;
    this.drops = null;
    this.dropStatus = "";
    this.dropSelection.clear();
    this.batchDrop = false;
    this.pendingEquip = [];
    this.useChooser = null;
    this.encounterRecovery = null;
    if (this.recruitStatus) this.reportPartyRecruitment({});
    this.catalogSelected = false;
    this.catalogID = "";
    this.selected = null;
    this.profile = { ...initial };
    this.policy = { ...defaultPolicy };
    this.nativePatrol = false;
    this.combat = null;
    this.updateBattleLog();
    this.sentPolicy = "";
    if (key) {
      try {
        const saved = JSON.parse(localStorage.getItem(key));
        if (saved && Object.hasOwn(labels, saved.mode)) Object.assign(this.profile, saved);
        Object.assign(this.policy, JSON.parse(localStorage.getItem(`${key}.policy`)));
      } catch { /* fall back to defaults */ }
    }
    this.syncPolicy();
    this.syncForm();
  }

  visible(show, blocked) {
    if (!this.hud) return;
    if (!show && this.settings.open) this.settings.close();
    this.hud.hidden = !show;
    if (!show || blocked) this.cancelPoint();
    if (show && !this.panel.hidden) this.syncView();
  }

  cancelPoint() {
    if (!this.selectingPoint) return;
    this.selectingPoint = false;
    delete this.hud.dataset.picking;
    this.render();
  }

  addPoint(point) {
    const { field } = this.host.state();
    if (!field?.plainWalkable(...point)) {
      this.mapPreview.textContent = "请选一个可以停留的格子。";
      return;
    }
    const [x, y] = point;
    const path = field.findPath(field.self.x, field.self.y, x, y);
    let nx = field.self.x, ny = field.self.y;
    for (const direction of path) {
      const [dx, dy] = this.host.directions[direction];
      nx += dx;
      ny += dy;
    }
    if (nx !== x || ny !== y) {
      this.mapPreview.textContent = "当前已探索区域内没有到这个格子的路线。";
      return;
    }
    this.selected = { floor: field.floor, name: field.floorName ?? "", x, y, steps: path.length };
    this.cancelPoint();
    this.setPoint.focus();
  }

  appendSelectedPoint() {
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
    this.catalogID = "";
    this.catalogSelect.value = "";
    this.selectPage("script");
    this.catalogSelect.focus();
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

  render() {
    if (!this.hud) return;
    const mode = this.run?.mode || (this.serverTask ? "route" : "");
    this.summary.textContent = this.selectingPoint ? "点击游戏画面选点"
      : this.serverTask ? `${this.serverTask.title} · ${this.serverTask.detail}`
        : mode ? `${labels[mode]} · ${this.status}` : this.status;
    if (this.encounterRecovery && !this.selectingPoint) {
      const detail = { recovering: "正在回复", no_recovery: "暂无可用回复", busy: "等待当前操作结束" };
      this.summary.textContent += ` · 遇敌暂停 · ${detail[this.encounterRecovery] ?? "等待体力恢复"}`;
    }
    this.pauseButton.hidden = !mode;
    this.pauseButton.textContent = this.run?.paused || this.serverTask?.state === "paused" ? "继续" : "暂停";
    this.stopButton.hidden = !mode;
    this.panelStatus.textContent = this.summary.textContent;
    this.panelPause.hidden = this.pauseButton.hidden;
    this.panelPause.textContent = this.pauseButton.textContent;
    this.panelStop.hidden = this.stopButton.hidden;
    this.startButton.hidden = !!mode || !["general", "script"].includes(this.page);
    const chosen = this.page === "script" ? this.catalog?.find((entry) => entry.id === this.catalogID) : null;
    this.startButton.disabled = !!chosen?.reason && !chosen.startAnyway;
    this.startButton.textContent = this.page !== "script" ? "开始遇敌" : chosen?.reason && chosen.startAnyway ? "仍然开始" : "运行脚本";
    const pausedFill = this.serverTask?.state === "paused" && !!this.serverTask.fillItems?.length;
    this.fillButton.hidden = !pausedFill && (!!mode || !chosen?.fillItems?.length);
    this.fillButton.textContent = pausedFill ? "补齐后继续" : "先补齐再开始";
    this.pickPoint.disabled = !!mode || this.selectingPoint;
    this.setPoint.disabled = this.appendPoint.disabled = !this.selected || !!mode;
    this.clearPoint.disabled = !this.profile.destination || !!mode;
    this.encounterFields.disabled = !!mode;
    this.catalogSelect.disabled = !!mode;
    const point = this.selected;
    if (this.selectingPoint) this.mapPreview.textContent = "点击游戏画面上的目标格子。";
    else this.mapPreview.textContent = point ? `目标 (${point.x}, ${point.y}) · 预计 ${point.steps} 步` : "在游戏画面选一个可通行的格子。";
    const destination = this.profile.destination;
    this.encounterPoint.textContent = destination
      ? `遇敌地点 · 地图 ${destination.floor} (${destination.x}, ${destination.y})` : "遇敌地点 · 原地";
    const run = this.run;
    const step = run?.steps[run.cursor];
    this.scriptProgress.textContent = this.serverTask?.detail || (run?.mode === "route" && step
      ? `步骤 ${run.cursor + 1} / ${run.steps.length} · ${step.text}` : "");
    this.renderRoutePoints(!!mode);
  }

  // renderRoutePoints shows where the map-page points are and offers to clear
  // them (#670).
  renderRoutePoints(busy) {
    let steps = [];
    try { steps = parseRoute(this.profile.route).filter((step) => ["walk", "exit", "position"].includes(step.op)); } catch { /* nothing to show */ }
    const marked = mapPointLines(this.profile.route, this.profile.points);
    const points = steps.filter((step) => marked.has(step.line));
    const others = steps.filter((step) => !marked.has(step.line));
    this.routePoints.hidden = !!this.catalogID || !steps.length;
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

  start(now, mode = this.profile.mode, route = this.profile.route) {
    const { field, battle, blocked, slots, status } = this.host.state();
    if (!field?.self || !status || battle || blocked || field.locked || field.follower) throw new Error("请在可自由移动的地图上开始");
    const { hp, name, level, captureHp, destination } = this.profile;
    if (!Object.hasOwn(labels, mode) || !Number.isInteger(hp) || hp < 1 || hp > 100) throw new Error("请输入有效的体力百分比");
    if (mode === "capture" && (!name || !Number.isInteger(level) || level < 1 || level > 999 ||
        !Number.isInteger(captureHp) || captureHp < 1 || captureHp > 100 || slots !== true)) {
      throw new Error(slots === false ? "宠物栏已满" : "请填写宠物名称、等级，并确保宠物栏有空位");
    }
    const steps = mode === "route" ? parseRoute(route) : [];
    if (mode !== "route" && destination) {
      const { floor, x, y } = destination;
      if (field.floor !== floor || !field.plainWalkable(x, y)) throw new Error("遇敌地点不在当前可通行区域，请在地图页重新选择");
      steps.push({ op: "walk", args: [x, y], line: 1, text: `前往遇敌地点 (${x}, ${y})` });
    }
    const local = mode === "route" && route === this.profile.route;
    if (mode === "route") this.checkRouteFloor(steps, field, local);
    this.host.takeMovement();
    this.run = {
      mode, hp, name, level, captureHp, steps, cursor: 0, entered: false, floor: field.floor,
      mapSequence: this.mapSequence,
      paused: false, caught: false, captureAttempts: 0, lastBattleWait: this.battleSequence,
    };
    this.run.local = local;
    this.clearTarget();
    this.show("准备出发");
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
    this.run.paused = false;
    this.reenterRouteStep(this.run);
    this.syncPolicy();
    this.run.deadline = now + (this.run.steps[this.run.cursor]?.op === "hunt" ? 300000 : 90000);
    this.show("继续运行");
    this.tick(now);
  }

  finish(reason) {
    this.clearTarget();
    this.run = null;
    this.syncPolicy();
    this.show(reason);
    this.render();
  }

  battleOptions(message) {
    const pve = !message.watch && !message.pvp && !message.event;
    const run = this.run;
    const task = this.serverTask;
    const working = task?.state === "running";
    const hunt = pve && message.wild && working && this.taskCapture?.taskID === task.id
      ? this.taskCapture : null;
    const capture = hunt && !hunt.caught ? hunt : pve && run?.mode === "capture" && !run.paused && !run.caught
      ? { name: run.name, level: run.level, hp: run.captureHp, attempts: run.captureAttempts } : null;
    const flee = pve && message.wild && (hunt && (hunt.caught || hunt.attempts >= 8) ||
      working && message.assistEscape || !run && !task && this.policy.autoFlee);
    const train = pve && message.wild && working && message.assistTraining;
    return { capture, managed: !!(run || task), caught: pve && !!run?.caught, flee, train };
  }

  floorEntered() {
    this.mapSequence++;
    this.selected = null;
    this.cancelPoint();
    this.render();
    if (this.page === "script" && !this.panel?.hidden) this.host.requestCatalog?.();
  }

  battleStarted(message = {}, quick) {
    this.clearTarget();
    this.cancelPoint();
    this.taskCapture = message.assistCapture && this.serverTask?.state === "running" ? {
      taskID: this.serverTask.id, name: message.assistCapture, level: 1, hp: 10, attempts: 0, caught: false,
      targets: new Set((message.fighters ?? []).filter((fighter) => fighter.level === 1 &&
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

  reportBattleEnd(result) {
    if (!this.combat || !this.battleLog) return;
    if (!result) { this.combat = null; this.updateBattleLog(); return; }
    const outcome = { win: "胜利", lose: "战败", escape: "撤退" }[result.result] ?? "结束";
    this.combat.settlement = [outcome, result.exp && `经验 +${result.exp}`, ...(result.items ?? []).slice(0, 2)].filter(Boolean).join(" · ");
  }

  tickBattleLog(now) {
    const c = this.combat;
    if (!c) return;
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

  battleTurn(events, slot) {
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
    if (!run.neighbor || !field.plainWalkable(...run.neighbor)) {
      run.neighbor = this.host.directions.map(([dx, dy]) => [x + dx, y + dy]).find(([nx, ny]) => field.plainWalkable(nx, ny));
    }
    if (!run.neighbor) return this.finish("旁边没有可走的格子");
    this.move(field, [...run.neighbor]);
  }

  tick(now) {
    this.tickDrops(now);
    this.tickEquip();
    const run = this.run;
    if (!run) return;
    this.syncPolicy();
    const { field, battle, blocked, slots, status, manual } = this.host.state();
    if (!field?.self) return this.finish("已离开地图");
    if (manual || field.target && field.target !== this.target?.point) return this.finish("已由玩家接管");
    if (run.mode === "capture" && run.caught && !battle) return this.finish(`已捕获 ${run.name}`);
    if (run.mode === "capture" && slots === false && !battle) return this.finish("宠物栏已满");
    if (run.mode !== "route" && (field.floor !== run.floor || run.mapSequence !== this.mapSequence)) {
      return this.finish("地图已变更");
    }
    if (run.paused) {
      this.clearTarget();
      return;
    }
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
        run.dropIssued = true;
        run.deadline = now + 600000; // the ground clears only as dropped items vanish
        const items = this.host.details?.().inventory?.items ?? [];
        const slots = items.filter((item) => item.slot >= 9 && step.names.includes(item.name)).map((item) => item.slot);
        if (!slots.length || !this.dropItems(slots, { confirm: false, now })) return next();
        run.dropQueue = this.drops;
      }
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
