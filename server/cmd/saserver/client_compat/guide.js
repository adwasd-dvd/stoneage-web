// Served in the same stamped module as FieldAssist. Only the fixed public
// snapshot crosses HTTP. Searches and matches against this character stay local.
export function gameGuideRows(doc) {
  if (doc?.schema !== "stoneage.guide.v1" ||
      !["travel", "storage", "materials", "brothers", "jot", "sot"].every(k => Array.isArray(doc[k]) && doc[k].length > 0)) {
    throw new Error("unsupported guide");
  }
  const rows = [];
  const add = (title, text, script, items = []) => {
    if ((title + text).includes("undefined")) throw new Error("incomplete guide");
    rows.push({ title, text, script, items });
  };
  for (const r of doc.training ?? []) {
    add(r.title, r.text, r.id);
    rows.at(-1).training = r;
  }
  for (const r of doc.trioTraining ?? []) {
    add(r.title, r.text, r.id);
    rows.at(-1).trioTraining = r;
  }
  for (const r of doc.petTraining ?? []) {
    add(r.title, r.text, r.id);
    rows.at(-1).petTraining = r;
  }
  for (const r of doc.travel) {
    const place = r.destination === 5000 ? ({ 2000: "渔村", 5001: "福尔德村内" }[r.shopFloor] ?? "") : "";
    add(r.village + (r.group ? "集体" : "单人") + "羽毛 #" + r.itemId,
      `${place}地图 ${r.shopFloor}（${r.shopX},${r.shopY}）找${r.seller}，参考价 ${r.unitGold} 石币。落点 ${r.destination}（${r.landingX},${r.landingY}）。`, null, [r.itemId]);
    rows[rows.length - 1].travel = r;
  }
  for (const r of doc.storage) {
    const slots = r.slotsPerTrans ? `初始 ${r.baseSlots} 格，每转加 ${r.slotsPerTrans} 格，最多` : "共";
    add(r.name, `${slots} ${r.maxSlots} 格。${r.restrictions}`);
  }
  for (const r of doc.materials) {
    add(r.name + " #" + r.itemId,
      `地图 ${r.shopFloor}（${r.shopX},${r.shopY}），参考价 ${r.unitGold} 石币。可尝试加工${r.example.name}，会消耗材料。路线仅带路。`,
      r.route === "katan-well-merchant" ? r.route : null, [r.itemId]);
  }
  for (const r of doc.drops ?? []) {
    add(r.name + " · 素材来源 #" + r.itemID,
      `${r.map} 地图 ${r.floor}（${r.x},${r.y}）通常可遇到${r.enemy}，有机会掉落${r.name}。任务状态可能改变遇敌，先查寄存和背包空位。`,
      r.route || null, [r.itemID]);
    rows[rows.length - 1].dropName = r.name;
  }
  for (const r of doc.darkCave ?? []) {
    const upper = r.layer === 20;
    if ((!upper && r.layer !== 10) || r.floor !== 32000 + r.layer ||
        !Array.isArray(r.enemies) || !r.enemies.length ||
        !r.enemies.every(e => Number.isInteger(e.level) && e.level > 0)) throw new Error("invalid cave encounter");
    const highest = Math.max(...r.enemies.map(e => e.level));
    add("漆黑洞窟 · 第" + r.layer + "层 · " + r.npc,
      `地图 ${r.floor}（${r.x},${r.y}）附近，共 ${r.enemies.length} 名敌人，最高 ${highest} 级。${r.preparation}` +
      `胜利后到地图 ${r.landingFloor}（${r.landingX},${r.landingY}）。` +
      (upper ? "战后仍显示地下 20 楼，请核对地图编号。" : "") + "人物转生和 MM 转宠共用此战。",
      upper ? "quest:dark-cave-upper" : "quest:dark-cave-maze");
  }
  for (const r of doc.katan ?? []) {
    add("卡坦捉鱼 · 第" + r.stage + "批 · " + r.pet,
      `地图 ${r.floor}（${r.x},${r.y}）野生 ${r.minLevel}–${r.maxLevel} 级。卡坦只收恰好 ${r.deliverLevel} 级的普通宠。先交第一批换凭证 #2607，再交第二批和凭证。改名也会被选中，保留的宠物先寄放。`, null, [2607]);
  }
  for (const r of doc.brothers) {
    add("五兄弟 · " + r.pet, `地图 ${r.floor} 找${r.npc}（${r.x},${r.y}），智慧晶石 #${r.requiredItem} 五选一。留一个宠位和一个道具位。奖励道具 #${r.rewardItem}。`,
      "quest:five-brothers", [r.requiredItem, r.rewardItem]);
  }
  for (const [south, stops] of [[true, doc.jot], [false, doc.sot]]) {
    for (const r of stops) {
      if (south && r.flowerDone !== (r.line === "B")) throw new Error("invalid branch");
      if (r.step && !Number.isInteger(r.requiredStone)) throw new Error("invalid stone");
      if (!(south ? ["A", "B"] : ["C", "D"]).includes(r.line) || !Number.isInteger(r.step) || r.step < 0 || r.step > 13) throw new Error("invalid stop");
      const stage = r.step === 0 ? "报名" : r.step === 13 ? "领奖" : "第" + r.step + "站";
      const line = south ? (r.flowerDone ? "已送花" : "未完成送花") : (r.line === "C" ? "已完成三龙" : "未完成三龙");
      const stone = r.step ? "，带任务石 #" + r.requiredStone : "";
      add((south ? "南岛环岛 " : "萨岛环岛 ") + r.line + "线 · " + stage,
        `${line}${stone}。${r.area || ""}地图 ${r.floor}（${r.x},${r.y}）。`,
        south ? "quest:jot-" + r.line.toLowerCase() : "quest:sot-" + r.line + "-" + r.step, r.step ? [r.requiredStone] : []);
    }
  }
  for (const r of doc.stones ?? []) {
    if (![r.item, r.floor, r.x, r.y, r.pure, r.gate?.floor, r.gate?.x, r.gate?.y, r.gate?.minLevel].every(v => Number.isSafeInteger(v) && v > 0) ||
        !r.gate?.village || !r.stat || !r.name || !r.carrier || !doc.socketAdvice) throw new Error("invalid stone");
    add(r.name + " · " + r.stat + "成长 · #" + r.item,
      `从${r.gate.village}出发，人物满 ${r.gate.minLevel} 级且完成成人礼，单人经守人 ${r.gate.floor}（${r.gate.x},${r.gate.y}），到 ${r.floor}（${r.x},${r.y}）附近打${r.carrier}。纯项链 #${r.pure} 加${r.stat} 2 点。四项各 50 才算满石，74 级起仍消耗但不再增加。${doc.socketAdvice}`,
      r.script ?? null, [r.item, r.pure, 19624]);
    rows[rows.length - 1].stone = r;
  }
  for (const r of doc.marefia ?? []) {
    if (![1, 2].includes(r.generation) || !Number.isInteger(r.level) || r.level < 10 || r.level > 75 ||
        r.level % 5 || r.nextLimit !== Math.min(79, r.level + 5) || !Number.isSafeInteger(r.floor) ||
        r.floor <= 0 || r.freeBag !== (r.level === 65 ? 3 : 0) || typeof r.action !== "string" || !r.action.trim()) {
      throw new Error("invalid marefia");
    }
    const generation = r.generation === 1 ? "一代" : "二代";
    add(`${generation} MM · ${r.level} 级看风景 · 地图 ${r.floor}`,
      `玛蕾菲雅等级和上限均为 ${r.level} 时，${r.action}`, null);
    rows[rows.length - 1].marefia = r;
  }
  const aliases = new Map((doc.growthAliases ?? []).map(a => [a.pet, a]));
  for (const r of doc.growth ?? []) {
    const values = [r.referenceHpGrowth, r.referenceAttackGrowth, r.referenceDefenseGrowth, r.referenceSpeedGrowth];
    if (!r.pet || !values.every(v => Number.isFinite(v) && v > 0)) throw new Error("invalid growth");
    const alias = aliases.get(r.pet);
    const album = alias ? `图鉴第 ${alias.albumNumber} 号「${alias.albumName}」。` : "";
    add("宠物成长 · " + r.pet,
      `${album}参考体力 ${values[0]}，攻击 ${values[1]}，防御 ${values[2]}，敏捷 ${values[3]}。按宠名查表，个体成长可能不同。`, null);
    if (alias) rows[rows.length - 1].albumName = alias.albumName;
  }
  for (const r of doc.journeys ?? []) {
    if (typeof r.title !== "string" || typeof r.text !== "string") throw new Error("incomplete journey");
    add(r.title + " · 按进度继续", r.text + " 在辅助脚本里按任务选「" + r.title + " · 按进度继续」。", null);
  }
  return rows;
}

export function filterGameGuide(rows, query) {
  const normalized = query.normalize("NFKC").trim().toLowerCase();
  const compact = normalized.replace(/\s+/gu, "").replace(/[?!。]+$/u, "");
  if (/^(?:练级|自动练级|自选练级|人物练级|练人|自动加点|单宠|多宠|单宠练级|多宠练级|练宠|自动练宠|人宠同练|自动人宠同练)$/u.test(compact)) {
    const entry = rows.find(r => r.script === "fishing-training-140");
    if (entry) return [entry];
  }
  if (/^(?:人宠同练|三者同练|自动人宠同练)$/u.test(compact)) return rows.filter(r => r.trioTraining);
  const trio = /^(\d{1,3})级(?:人宠同练|去哪人宠同练|三者同练)$/u.exec(compact);
  if (trio) {
    const level = Number(trio[1]);
    return rows.filter(({ trioTraining: r }) => r && r.level <= level && level < r.until);
  }
  if (/^(?:自动练宠|练宠|双宠练级)$/u.test(compact)) return rows.filter(r => r.petTraining);
  const pets = /^(\d{1,3})级(?:去哪练宠|在哪里练宠|练宠)$/u.exec(compact);
  if (pets) {
    const level = Number(pets[1]);
    return rows.filter(({ petTraining: r }) => r && r.level <= level && level < r.until);
  }
  const training = /^(\d{1,3})级(?:去哪练级|在哪里练级|去哪练|练级)$/u.exec(compact);
  if (training) {
    const level = Number(training[1]);
    return rows.filter(({ training: r }) => r && r.level <= level && level < r.until);
  }
  const material = compact.replace(/^(?:在哪里打|哪里打|在哪打|在哪里刷|哪里刷|怎么获得|素材)/u, "")
    .replace(/(?:在哪里打|哪里打|在哪打|在哪里刷|哪里刷|在哪刷|怎么获得|怎么获取|哪里掉落|在哪掉落)$/u, "");
  if (rows.some(r => r.stone)) {
    if (/^(一代|二代)?(mm|玛[蕾雷]菲[雅亚])?(满石|吃石|怎么吃石|怎么满石|几级前吃石|成长项链|满石条件|灵石|打灵石)$/u.test(material)) {
      return rows.filter(r => r.stone);
    }
    const stones = rows.filter(r => r.stone && (r.stone.name === material || "#" + r.stone.item === material || "#" + r.stone.pure === material));
    if (stones.length) return stones;
  }
  const drops = rows.filter(r => r.dropName === material);
  if (drops.length && material !== compact) return drops;
  // Mentioning a goal in a supply note does not make it a route to the king.
  // Preserve the dedicated MM overview even with legacy scenery data.
  const mmGoal = compact.replace(/玛[蕾雷]菲[雅亚]/gu, "mm");
  if (/^mm(?:转宠|宠物转生)?$/u.test(mmGoal)) {
    return rows.filter(r => (mmGoal === "mm" && r.marefia) ||
      r.script === "quest:dark-cave-maze" || r.script === "quest:dark-cave-upper");
  }
  // Match the current cap separately from the new cap and map numbers.
  const mm = mmGoal
    .match(/^(一代|二代)?mm(一代|二代)?(\d{1,2})?级?(?:看风景|解限)?$/u);
  if (mm && compact !== "mm" && rows.some(row => row.marefia)) {
    const gen = mm[1] || mm[2];
    if (mm[1] && mm[2] && mm[1] !== mm[2]) return [];
    return rows.filter(({ marefia: r }) => r && (!gen || r.generation === (gen === "一代" ? 1 : 2)) &&
      (!mm[3] || r.level === Number(mm[3])));
  }
  if (compact.endsWith("成长") && !normalized.includes("#")) {
    const names = compact.slice(0, -2).split("和");
    if (names.length > 2) return [];
    const pair = names.map(name => rows.find(r => r.title === "宠物成长 · " + name || r.albumName === name));
    if (pair.every(Boolean)) return [...new Set(pair)];
    if (names.length === 2) return [];
  }
  // Match the destination even when the question omits the ticket type.
  const ticket = compact.match(/^(.+?)(单体|单人|集体|全体)?羽毛(?:在哪买|哪里买|多少钱)?$/u);
  if (ticket) {
    const village = ticket[1].replace(/^福(?:尔德)?村$/u, "福尔德");
    const kind = ticket[2]?.replace("单体", "单人").replace("全体", "集体");
    const matches = rows.filter(r => r.travel?.village === village && (!kind || r.travel.group === (kind === "集体")));
    if (matches.length) return matches;
  }
  const terms = normalized.split(/\s+/u);
  return rows.filter(r => terms.every(term => term.startsWith("#")
    ? r.items.some(id => "#" + id === term)
    : (r.title + " " + r.text).toLowerCase().includes(term)));
}

export function attachGameGuide(picker, assist) {
  const panel = element("details", "", picker, { class: "sa-game-guide" });
  element("summary", "游戏知识库", panel);
  const input = element("input", "", panel, { type: "search", placeholder: "试搜乌力乌力和乌力斯坦成长、#2561", "aria-label": "搜索游戏知识库", autocomplete: "off" });
  input.onkeydown = event => {
    if (event.key === "Enter" && !event.isComposing) event.preventDefault();
  };
  const status = element("div", "", panel, { role: "status" });
  const list = element("div", "", panel);
  const more = element("button", "显示更多", panel, { type: "button" });
  more.hidden = true;
  let rows, loading = false, limit = 5;
  const available = id => id && assist.catalog?.some(e => e.id === id && !referenceOnly(e));
  function render() {
    if (!rows || !panel.open) return;
    const hits = filterGameGuide(rows, input.value);
    status.textContent = hits.length ? `${hits.length} 条公开资料，价格和进度以当前角色为准。` : "未收录匹配资料，试试其他名称或编号。";
    list.replaceChildren();
    for (const r of hits.slice(0, limit)) {
      const result = element("div", "", list);
      element("strong", r.title, result);
      element("div", r.text, result);
      if (!available(r.script)) continue;
      const locate = element("button", "查看对应脚本", result, { type: "button" });
      locate.onclick = () => {
        if (!available(r.script) || !assist.selectCatalogScript(r.script)) return render();
        panel.open = false;
        assist.catalogSelect.focus();
      };
    }
    more.hidden = hits.length <= limit;
  }
  more.onclick = () => { limit += 5; render(); };
  // Do not let the surrounding form persist a profile while searching.
  input.oninput = event => { event.stopPropagation(); limit = 5; render(); };
  input.onchange = event => event.stopPropagation();
  panel.ontoggle = async () => {
    assist.render?.();
    if (!panel.open || loading) return;
    if (rows) return render();
    loading = true;
    status.textContent = "正在读取公开资料…";
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 8000);
    try {
      const response = await fetch("/guide/v1/catalog.json", { credentials: "omit", mode: "same-origin", redirect: "error", signal: controller.signal });
      if (!response.ok) throw new Error("guide unavailable");
      rows = gameGuideRows(await response.json());
      render();
    } catch {
      status.textContent = "资料暂不可用，收起后重新打开可重试。仍可使用下方脚本。";
    } finally {
      clearTimeout(timer);
      loading = false;
    }
  };
  return {
    panel, refresh: render,
    clear() {
      panel.open = false;
      input.value = "";
      limit = 5;
      list.replaceChildren();
    },
  };
}
