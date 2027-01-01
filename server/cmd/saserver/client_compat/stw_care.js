// #131 1528 / 1529 list every bag cell, 15 to a page. Slot 9 is cell 1.
const stwDiscardCells = 45;
const stwWordsLimit = 240;
let stwPing = 0; // counts down, the connection's own heartbeat counts up from 1
function stwCells(text) {
  return new Set(String(text ?? "").split(/[,，]/).map(v => v.trim())
    .filter(v => /^[1-9]\d?$/.test(v) && Number(v) <= stwDiscardCells).map(Number));
}
// Cells typed by hand, such as 1-15,25-35. Any mistake refuses the whole text
// and says why. stwCells above only reads back what an older plan saved.
// Only full-width digits, commas and hyphens are folded. NFKC would also turn
// 1-1⑤ or 1-1⁵ into 1-15 and drop cells nobody asked for.
function stwCellRange(text) {
  const cells = new Set();
  const source = String(text ?? "").replace(/[０-９]/g, c => String.fromCharCode(c.charCodeAt(0) - 0xfee0))
    .replace(/[，、]/g, ",").replace(/－/g, "-").replace(/[\t\r\n\u00a0\u3000]/g, " ").replace(/ *- */g, "-").trim();
  if (!source) return { cells };
  for (const part of source.split(/ *, *| +/)) {
    if (!part) return { error: "多了一个逗号" };
    const m = /^(\d+)(?:-(\d+))?$/.exec(part);
    const shown = part.length > 20 ? part.slice(0, 20) + "…" : part;
    if (!m) return { error: "「" + shown + "」不是格号" };
    const from = Number(m[1]), to = Number(m[2] ?? m[1]);
    if (![from, to].every(n => n >= 1 && n <= stwDiscardCells)) return { error: "「" + shown + "」超出 1 至 " + stwDiscardCells };
    if (from > to) return { error: "「" + shown + "」前大后小" };
    for (let n = from; n <= to; n++) cells.add(n);
  }
  return { cells };
}
function stwCellText(cells) {
  const runs = [];
  for (const n of [...cells].sort((a,b) => a - b)) {
    if (runs.at(-1)?.[1] === n - 1) runs.at(-1)[1] = n;
    else runs.push([n, n]);
  }
  return runs.map(([a,b]) => a === b ? String(a) : a + "-" + b).join(",");
}
// Tick the names now in the bag instead of typing them. Ticking changes the
// text and nothing else. A name holding the separator would turn into several
// wide words, so it stays out.
function stwNamePicker(parent, title, code, input, separator, bag, changed, limit = 0, refused) {
  const box = element("details", "", parent, { class: "stw-cells", "data-stw": code });
  const head = element("summary", title, box);
  const grid = element("div", "", box, { class: "sa-stw-grid" });
  const parts = () => input.value.split(separator);
  let picks = [];
  const sync = () => {
    const has = new Set(parts().map(v => v.trim()));
    for (const [pick, name] of picks) pick.checked = !pick.disabled && has.has(name);
  };
  const fill = () => {
    grid.replaceChildren();
    const names = [...new Set(stwCareBag(bag()).map(i => i.name?.trim()).filter(Boolean))];
    if (!names.length) element("small", "背包里没有道具", grid);
    picks = names.map((name, n) => {
      const row = element("label", "", grid, { class: "sa-assist-check" });
      const pick = element("input", "", row, { type: "checkbox", autocomplete: "off", "data-stw": code + "-" + (n + 1) });
      const split = name.includes(separator);
      element("span", split ? name + "（名称含 " + separator + "，请手写其中一段）" : name, row);
      pick.disabled = split;
      pick.onchange = () => {
        const next = pick.checked ? (input.value.trim() ? input.value + separator : "") + name
          : parts().filter(v => v.trim() !== name).join(separator);
        // Never cut a word short. Half a name matches more than the whole one.
        // Taking one out of an older, longer text always counts.
        if (limit > 0 && pick.checked && next.length > limit) {
          pick.checked = false;
          refused();
          return alert("关键词最多 " + limit + " 字，放不下「" + name + "」。");
        }
        input.value = next;
        changed();
      };
      return [pick, name];
    });
    sync();
  };
  fill();
  // The bag may have changed since. Refill before it opens. The toggle event
  // comes later and would replace a name already under the finger.
  head.onclick = () => { if (!box.open) fill(); };
  return sync;
}
// The same rules that decide a drop, read against the bag as it is now.
function stwMatchText(items) {
  if (!items.length) return "现在没有匹配";
  const names = new Map();
  for (const i of items) names.set(i.name, [...names.get(i.name) ?? [], i.slot - 8]);
  return items.length + " 格 · " + [...names].map(([name, cells]) => stwCellText(cells) + " " + name).join("、");
}
function stwDiscardPreview(s, items) {
  const bag = stwCareBag(items);
  for (const [output, text] of s.previews ?? []) {
    const value = text(bag);
    if (output.textContent !== value) output.textContent = value;
  }
}
// Name the item now in each listed cell. Selection never follows the item.
function stwCellNames(s, items) {
  for (const { slot, name } of s.cells ?? []) {
    const item = items.find(i => i.slot === slot);
    const text = (slot - 8) + (item ? " " + item.name : "");
    if (name.textContent !== text) name.textContent = text;
  }
}
// #2540. Only thresholds and the exact-name list survive logout. Each
// automatic action must be armed anew, against the player's current roster.
function stwCareState(a) {
  return a.careSession ??= { enabled: {}, next: 0, note: "", history: [], drafts: {}, eggs: new WeakMap() };
}
export function stwCareReset(a) {
  a.careSession = null;
}
function stwCareGrowth(p) {
  // client/src/pets.ts extPanel: attacks, defence, agility, HP in hundredths.
  const value = v => v?.length === 4 && v.every(Number.isFinite)
    ? (v[0] + v[1] + v[2] + v[3] / 4) / 100 : null;
  return { estimate: value(p.ext?.grow), real: value(p.ext?.real) };
}
export function stwCareAssess(p, cfg) {
  const { estimate, real } = stwCareGrowth(p);
  const low = [["攻", p.atk, cfg.atk], ["防", p.def, cfg.def], ["敏", p.agi, cfg.agi],
    ["预计成长", estimate, cfg.growth]].filter(([, n, limit]) => limit > 0 && (n == null || n < limit));
  const result = low.map(([k,n]) => k + (n == null ? "未知" : "不足")).join("、");
  return [p.freeName || p.name, "Lv." + (p.level ?? "—"), "攻" + (p.atk ?? "—"), "防" + (p.def ?? "—"), "敏" + (p.agi ?? "—"),
    "预计" + (estimate?.toFixed(2) ?? "—"), "实际" + (real?.toFixed(2) ?? "—"),
    result || ([cfg.atk, cfg.def, cfg.agi, cfg.growth].some(n => n > 0) ? "达标" : ""),
    p.freeName ? "改名保护" : ""].filter(Boolean).join(" ");
}
// walking only lifts the player's own steps. Every other gate stays.
function stwCareIdle(a, d, betweenFights = false, walking = false) {
  const s = a.host.state?.();
  return !!(a.key && s?.field?.self && d.inventory && d.pets && d.status?.hp > 0 &&
    !d.battle && !s.battle && !s.blocked && !s.field.locked && !s.field.waitingWarp &&
    (walking || !s.manual && !s.field.target && !s.field.self.moving?.(performance.now())) &&
    a.host.teamReady?.() !== false && !a.host.workshopBusy?.() &&
    (!a.run || betweenFights && a.run.mode === "train" && !a.run.paused) && !a.serverTask && !a.drops && !a.batchDrop && !a.pendingEquip?.length && !a.useChooser);
}
function stwCareLeft(s, egg, now) {
  if (!s.eggs.has(egg)) s.eggs.set(egg, now);
  return Math.max(0, (egg.wait ?? 0) - Math.floor((now - s.eggs.get(egg)) / 1000));
}
// #131-1453 checks the nine selected equipment positions, strictly below the line.
function stwWorn(i, cfg) {
  const slot = i.slot ?? 0; // InvItem omits slot zero on the wire.
  return Number.isInteger(slot) && slot >= 0 && slot < 9 &&
    !!((cfg.wearMask ?? 511) & (1 << slot)) &&
    /^\d+%$/.test(i.damage) && parseInt(i.damage, 10) < cfg.wear;
}
function stwCareBag(items) {
  return items.filter(i => i.slot >= 9 && i.slot <= 53).sort((a,b) => a.slot - b.slot);
}
// Names alone never authorize use. Require a field recovery effect and an
// exact selected variant, then check the current slot again at execution.
function stwCareUsable(i, status) {
  // The wire may omit target zero (self).
  return i.guard && i.instance && itemActionKind(i.target === undefined ? {...i, target:0} : i, status).startsWith("use");
}
// #131-1532. fieldMPKey only says that the item restores MP. For a row whose
// battle effect is not HP the server derives 512 from the same live-instance
// check as its mp: guard. With an HP effect 512 answers another question.
function stwCareBottle(i, status) {
  return !!(i.flags & 512) && i.battleRecovery !== "hp" && i.fieldMPKey && i.pile === 1 && (i.name === "气力回复药" || i.name === "阿布的水" ||
    i.name?.includes("气力肉")) && stwCareUsable(i, status);
}
function stwBottlePick(d, guard) {
  return stwCareBag(d.inventory?.items ?? []).find(i => i.guard === guard && stwCareBottle(i, d.status));
}
// #131-1375. 1024 is the server's mark for meat this player may name to heal.
// Neither 256 (automatic disposal) nor 512 (automatic recovery) stands in for
// it, and no name, picture or memo does. A mixed dish carries 1024 alone.
function stwCareMeat(i, status) {
  return !!(i.flags & 1024) && !!i.fieldHPKey && i.pile > 0 && !!stwCareUsable(i, status);
}
function stwSameMeat(i, pick, status) {
  return !!i && i.instance === pick.instance && i.guard === pick.guard &&
    i.fieldHPKey === pick.fieldHPKey && i.pile === pick.pile && stwCareMeat(i, status);
}
// Inventory and Status arrive separately. A slot becoming empty alone may
// mean a move. Require both the expected stack delta and a recovery signal.
function stwSupplyReceipt(item, stat, before) {
  const {slot, instance, guard, pile} = item;
  return (_, find, d) => {
    if (!(d.status?.[stat] > before)) return false;
    const left = find(slot);
    if (pile === 1) return !left && !d.inventory.items.some(i => i.instance === instance);
    return left?.instance === instance && left.guard === guard && left.pile === pile - 1;
  };
}
function stwSupplyPending(s) {
  return s.pending?.name === "mp" || s.pending?.name === "eatMeat";
}
function stwCareReport(a, s, d, now) {
  const report = s.report;
  if (!report || !a.settings?.open || s.page.hidden) return;
  const cfg = a.policy.care, items = d.inventory?.items ?? [];
  const lines = ["空位 " + (45 - items.filter(i => i.slot >= 9).length) + " / 45",
    ...items.filter(i => stwWorn(i, cfg))
      .map(i => i.name + " 耐久 " + i.damage)];
  for (const p of d.pets?.pets ?? []) {
    const prefix = (p.slot + 1) + " · ";
    if (p.egg) {
      const left = stwCareLeft(s, p.egg, now);
      lines.push(prefix + p.name + " 还需 " + p.egg.feeds + " 次 · " + (left ? Math.ceil(left/60) + " 分钟后可喂" : "可喂食"));
    } else {
      lines.push(prefix + stwCareAssess(p, cfg));
    }
  }
  for (const [role,name] of [["mp","气瓶"],["eatMeat","补血肉"]]) {
    if (s.enabled[role] && s.doses?.[role]) lines.push(name+"本次还可使用 "+s.doses[role]+" 次");
  }
  const summary = lines.concat(s.note, s.history).filter(Boolean).join("\n");
  if (report.textContent !== summary) report.textContent = summary;
}

// Touch browsers move a near miss onto the closest control, and the click then
// carries the moved point. For these rows a finger counts only when it goes
// down and comes up, alone, on the same row. Keys and the mouse stay native.
function stwExactTap(box, codes) {
  let tap = null;
  const rowOf = node => {
    const row = node?.closest("label");
    return row && codes.some(c => row.querySelector('[data-stw="' + c + '"]')) ? row : null;
  };
  const rowAt = p => rowOf(document.elementFromPoint(p.clientX, p.clientY));
  box.addEventListener("touchstart", e => {
    tap = { row: e.touches.length === 1 ? rowAt(e.touches[0]) : null, at: e.timeStamp };
  }, { passive: true });
  box.addEventListener("touchend", e => {
    if (!tap) return;
    if (e.touches.length || rowAt(e.changedTouches[0]) !== tap.row) tap.row = null;
    tap.at = e.timeStamp;
  }, { passive: true });
  box.addEventListener("touchcancel", () => { tap = null; }, { passive: true });
  box.addEventListener("click", e => {
    const row = rowOf(e.target);
    if (!row || !e.detail || e.pointerType === "mouse") return;
    const recent = tap && e.timeStamp - tap.at < 1000;
    // Without a touch just now, only a click that claims one is refused. A desktop
    // pen sends no touch events and is never moved. Older Safari gives no type.
    if (recent ? tap.row !== row : e.pointerType === "touch") e.preventDefault();
  });
}

export function renderStwCare(page, a, fieldOnly = false) {
  page.replaceChildren();
  const s = stwCareState(a), key = a.key;
  const root = element("div", "", page, { class: "sa-assist-page" });
  const cfg = a.policy.care = { wear: 10, free: 1, ...a.policy.care };
  s.box = {};
  s.cells = [];
  s.previews = [];
  const current = () => key && key === a.key && a.careSession === s &&
    a.settings?.open && !page.hidden && page.contains(root) && cfg === a.policy.care;
  const details = () => a.host.details?.() ?? {};
  function number(box, title, name, max, step = 1) {
    const n = element("input", "", element("label", title, box),
      { type: "number", min: 0, max, step, "aria-label": title });
    n.value = String(cfg[name] ?? 0);
    n.onchange = () => {
      if (!current()) return;
      if (n.value && n.checkValidity()) {
        if (s.enabled.release) stwCareDisable(s, "release", "条件已修改，重新开启放宠");
        if (name === "wear" && s.enabled.wear) stwCareDisable(s, "wear", "耐久下限已修改，请重新开启卸装");
        if (name === "free" && s.enabled.mp) stwCareDisable(s, "mp", "空位下限已修改，请重新选择气瓶");
        cfg[name] = Number(n.value);
        a.savePolicy();
      }
      n.value = String(cfg[name] ?? 0);
    };
  }
  function toggle(box, name, title, code, arm) {
    const input = s.box[name] = stwBox(box, title, !!s.enabled[name], code);
    input.onchange = () => {
      if (!current()) return;
      s.enabled[name] = input.checked && (!arm || arm(details())) && current();
      input.checked = !!s.enabled[name];
      s.note = title + (input.checked ? "已开启" : "已关闭");
      if (name === "lock") s.lockReason = s.note;
    };
  }
  const info = stwGroup(root, "宠物评估与背包");
  s.page = page;
  s.report = element("output", "", info, { class: "sa-stw-location" });
  element("small", "仅在本次登录的空闲地图执行，战斗和任务中暂停。自动丢弃在正常走路时也会丢，其他各项停下后才做。操作超时会关闭对应开关，请核对结果。", info);
  const bag = stwGroup(root, "背包整理");
  toggle(bag, "stack", "自动叠加相同道具", "131-stack");
  number(bag, "耐久低于（%）", "wear", 100);
  const parts = element("details", "", bag);
  element("summary", "预警与卸装部位", parts);
  const grid = element("div", "", parts, { class: "sa-stw-grid" });
  ["头", "身体", "武器", "饰品一", "饰品二", "腰带", "盾", "鞋", "手套"].forEach((title, slot) => {
    const bit = 1 << slot;
    const input = stwBox(grid, title, !!((cfg.wearMask ?? 511) & bit), "131-1453-" + slot);
    input.onchange = () => {
      if (!current()) return;
      if (s.enabled.wear) stwCareDisable(s, "wear", "部位已修改，请重新开启卸装");
      const mask = cfg.wearMask ?? 511;
      cfg.wearMask = input.checked ? mask | bit : mask & ~bit;
      a.savePolicy();
    };
  });
  toggle(bag, "wear", "低耐久时有空位就卸下", "131-wear", () => {
    if (!((cfg.wearMask ?? 511) & 511) || !cfg.wear) {
      alert("请先选中卸装部位并设置耐久下限。");
      return false;
    }
    return confirm("所选部位耐久低于预警线时自动卸装，可能失去装备附带的能力和精灵。确定开启？");
  });
  number(bag, "空位少于", "free", 45);
  // Nutrient and MP choices capture an exact guarded variant. For meat
  // also bind the slot, stack and instance visible at confirmation.
  const items = details().inventory?.items ?? [];
  function choice(box, title, name, options, code, ask, field) {
    const list = stwSelect(box, title, s[field] ?? "", [["", "请选择"], ...options], code + "-list");
    const count = field !== "egg" && stwSelect(box, title+"上限", s.enabled[field] ? s.limits?.[field] ?? 1 : 1,
      [1,2,3,5,10].map(n=>[n,n+" 次"]),code+"-limit");
    if (count) count.onchange = () => {
      if (current()) stwCareDisable(s, field, "次数已更改，请重新开启。");
    };
    const input = s.box[field] = stwBox(box, name, !!s.enabled[field], code);
    input.onchange = () => {
      if (!current()) return;
      if (field !== "egg" && input.checked && stwSupplyPending(s)) {
        input.checked = !!s.enabled[field];
        s.note = "请先等待本次用药结果。";
        return;
      }
      if (field === "eatMeat" && input.checked && s.enabled.discard && (s.rules.except || s.rules.include)) {
        input.checked = false;
        alert("关键词丢弃也可能命中补血肉，请先关闭自动丢弃。");
        return;
      }
      const selected = options.find(([id]) => id === list.value);
      const limit = count ? Number(count.value) : 1;
      if (input.checked && (!selected || ![1,2,3,5,10].includes(limit) ||
          !confirm(ask + selected[1] + (count ? "，最多 "+limit+" 次" : "") + "？"))) input.checked = false;
      if (!current()) return;
      if (field === "mp" && input.checked) {
        s.bottles = stwCareBag(details().inventory?.items ?? []).filter(i=>i.guard===list.value &&
          stwCareBottle(i,details().status)).slice(0,limit).map(i=>({slot:i.slot,instance:i.instance}));
        if (!cfg.free || !s.bottles.length) {
          s.enabled.mp = input.checked = false;
          s.note = "请核对空位下限和气瓶库存后重新开启。";
          return;
        }
      }
      if (field === "eatMeat" && input.checked) {
        const shown = selected[2];
        const live = details().inventory?.items?.find(i => i.slot === shown.slot);
        if (!stwSameMeat(live, shown, details().status)) {
          s.enabled.eatMeat = input.checked = false;
          s.note = "补血肉已变化，请重新打开设置核对";
          return;
        }
        s.meatPick = shown;
      }
      if (count && input.checked) {
        (s.limits ??= {})[field] = limit;
        (s.doses ??= {})[field] = Math.min(limit, field==="mp" ? s.bottles.length : s.meatPick.pile);
      }
      s.enabled[field] = input.checked;
      s[field] = list.value;
      s.note = name + (input.checked ? "已开启" : "已关闭");
    };
    list.onchange = () => {
      if (!current()) return;
      s[field] = list.value;
      s.enabled[field] = input.checked = false;
    };
  }
  const choices = accept => [...new Map(stwCareBag(items).filter(i => i.guard && accept(i))
    .map(i => [i.guard, i.name + " · " + (i.params || i.memo || "同种道具")])).entries()];
  choice(bag, "指定气瓶", "空位不足且缺气时用气瓶",
    choices(i => stwCareBottle(i, details().status)),
    "131-1532", "仅缺气且空位不足时按格号使用现有气瓶 ", "mp");
  const meats = stwCareBag(items).filter(i => i.guard && stwCareMeat(i, details().status))
    .map(i => [i.instance, "第" + (i.slot - 8) + "格 · " + i.name + " × " + i.pile, { ...i }]);
  choice(bag, "指定补血肉", "人物缺血时吃肉", meats,
    "131-1375", "仅在人物缺血时使用该格 ", "eatMeat");
  element("small", "气瓶按格号从小到大找已选种类，补血肉只用所选格。默认一次。连续使用须逐次收到消耗和恢复回执，新补入的物品不会使用。丢弃无补血功能的肉需另行开启。", bag);
  const list = element("textarea", "", bag, { rows: 3, "aria-label": "丢弃名单", placeholder: "丢弃名单，每行一个完整名称" });
  list.value = cfg.names ?? "";
  list.onchange = () => {
    if (!current()) return;
    cfg.names = list.value;
    a.savePolicy();
  };
  const bagNow = () => details().inventory?.items ?? [];
  const syncNames = stwNamePicker(bag, "从背包选名 · 丢弃名单", "131-manual-name", list, "\n", bagNow, () => {
    list.onchange();
    refresh();
  });
  const meat = stwBox(bag, "另选没有使用效果的肉", false, "131-meat");
  const whole = live => {
    const names = list.value.split("\n").map(n => n.trim()).filter(Boolean);
    return live.filter(i => i.slot >= 9 && i.guard && (names.includes(i.name) || meat.checked && stwPlainMeat(i)));
  };
  const refresh = () => stwDiscardPreview(s, bagNow());
  list.oninput = () => { syncNames(); refresh(); };
  meat.onchange = refresh;
  element("small", "这里只认完整名称，全背包同名的都会选中，点下面按钮再确认一次后整堆丢弃，不按自动丢弃选的格。", bag);
  s.previews.push([element("small", "", bag, { "data-stw": "131-manual-preview" }), live => {
    const hit = whole(live);
    return "整堆丢弃范围：" + stwMatchText(hit) + (hit.length ? "，共 " + hit.reduce((n, i) => n + (i.pile || 1), 0) + " 个" : "");
  }]);
  element("button", "核对并丢弃", bag, { type: "button", "data-stw": "131-manual" }).onclick = () => {
    const live = details();
    if (!current() || !stwCareIdle(a, live) || s.pending) return;
    const slots = whole(live.inventory.items).map(i => i.slot);
    if (!slots.length) s.note = "没有符合名单的道具";
    else a.dropItems(slots);
  };
  const auto = stwGroup(root, "自动丢弃 · 本次登录");
  element("small", "勾选后立即执行，无需逐件确认。正常走路时也会丢，战斗中暂停，战后继续。先选格，再填关键词，多个关键词用 | 分隔，名称或说明含任一个就算包含。先看不含，再看包含，不含一行留下的物品仍可能被包含一行丢弃。两行都可能丢弃能补血的肉。", auto);
  const edited = (reason = "条件已修改，重新开启自动丢弃") => {
    if (current() && s.enabled.discard) stwCareDisable(s, "discard", reason);
  };
  // The word may be one to keep. The old words must not go on dropping it.
  const refused = () => edited("关键词没有收下，自动丢弃已关闭，核对后重新开启");
  for (const [mode, label, code, list] of [["except", "丢弃道具栏 · 不含", "131-1366", "131-1528"],
    ["include", "丢弃道具栏 · 包含", "131-1368", "131-1529"]]) {
    // Only the text outlives a login. Each group is ticked again by hand.
    const saved = cfg.discard?.[mode];
    // Read back whole. Cut at the limit, the last word could match more items.
    const text = v => typeof v === "string" ? v : "";
    s[mode] ??= { on: false, slots: text(saved?.slots), words: text(saved?.words) };
    const start = { cells: stwCells(s[mode].slots), words: s[mode].words, on: s[mode].on };
    const enabled = stwBox(auto, label, !!s[mode]?.on, code);
    // No maxlength on either box. A long paste would be cut without a word, and
    // the end of ",45" cut to ",4" or half a keyword picks other items.
    const range = element("input", "", element("label", "格段", auto), { "data-stw": list + "-range", type: "text",
      autocomplete: "off", placeholder: "如 1-15,25-35，也可在下面点选" });
    const picker = element("details", "", auto, { class: "stw-cells", "data-stw": list });
    const head = element("summary", "", picker);
    const grid = element("div", "", picker, { class: "sa-stw-grid" });
    let picked = stwCells(s[mode].slots), span = null;
    const spans = [], pages = [];
    const boxes = Array.from({ length: stwDiscardCells }, (_, i) => {
      if (i % 15 === 0) element("strong", "第 " + (i / 15 + 1) + " 页 · " + (i + 1) + " 至 " + (i + 15), grid);
      const row = element("label", "", grid, { class: "sa-assist-check" });
      const box = element("input", "", row, { type: "checkbox", autocomplete: "off", "data-stw": list + "-" + (i + 1) }), n = i + 1;
      s.cells.push({ slot: i + 9, name: element("span", "", row) });
      box.onchange = () => {
        if (!current()) return;
        const cells = new Set(picked);
        if (span === null) box.checked ? cells.add(n) : cells.delete(n);
        else for (let c = Math.min(span || n, n); c <= Math.max(span, n); c++) cells.add(c);
        setSpan(span === 0 ? n : null);
        choose(cells);
      };
      if (n % 15 === 0) {
        const all = Array.from({ length: 15 }, (_, c) => n - c), id = n / 15;
        const page = stwBox(grid, "整页", false, list + "-page-" + id);
        page.onchange = () => {
          setSpan(null);
          choose([...picked].filter(c => !all.includes(c)).concat(page.checked ? all : []));
        };
        pages.push([page, all]);
        const line = element("label", "", grid, { class: "sa-assist-check" });
        const run = element("input", "", line, { type: "checkbox", autocomplete: "off", "data-stw": list + "-span-" + id });
        run.onchange = () => setSpan(run.checked ? 0 : null);
        spans.push([run, element("span", "", line)]);
      }
      return box;
    });
    // 连选: the first cell stays ticked, the second one fills the run between.
    function setSpan(value) {
      span = value;
      for (const [run, name] of spans) {
        run.checked = span !== null;
        name.textContent = span === null ? "连选" : span ? "从 " + span + " 起，点终点" : "点起点";
      }
    }
    setSpan(null);
    const rangeNote = element("small", "", auto, { role: "status", "data-stw": list + "-range-note" });
    const words = element("input", "", element("label", mode === "except" ? "不含关键词" : "包含关键词", auto), {
      "data-stw": code + "-words", type: "text", autocomplete: "off",
    });
    words.value = s[mode].words;
    // Beside its own words, not next to the tick that starts the following row.
    const undo = element("button", "撤回这行的改动", auto, { type: "button", "data-stw": code + "-undo" });
    const save = () => {
      if (!current()) return;
      edited();
      const row = { slots: [...picked].sort((a,b) => a - b).join(","), words: words.value };
      s[mode] = { on: enabled.checked, ...row };
      cfg.discard = { ...cfg.discard, [mode]: row };
      a.savePolicy();
      show();
    };
    const syncWords = stwNamePicker(auto, "从背包选名 · 加进关键词", code + "-name", words, "|", bagNow, save, stwWordsLimit, refused);
    const preview = element("small", "", auto, { "data-stw": code + "-preview" });
    function show() {
      const draft = s.drafts[mode], text = stwCellText(picked);
      boxes.forEach((box, n) => { box.checked = picked.has(n + 1); });
      for (const [page, all] of pages) page.checked = all.every(c => picked.has(c));
      head.textContent = "点选格子：" + (text ? text + "（" + picked.size + " 格）" : "未选");
      rangeNote.textContent = draft ? "格段没有生效：" + stwCellRange(draft.text).error + "。改好前不能开启自动丢弃。" : "";
      range.setAttribute("aria-invalid", String(!!draft));
      syncWords();
      undo.disabled = !draft && (start.on || !enabled.checked) && start.words === words.value && stwCellText(start.cells) === text;
      refresh();
    }
    function choose(cells) {
      if (!current()) return;
      picked = new Set(cells);
      typing = null;
      delete s.drafts[mode];
      range.value = stwCellText(picked);
      save();
    }
    // Typing takes effect only as a whole. While the text is wrong the row keeps
    // the cells it had before the typing began, never the part that did parse.
    let typing = s.drafts[mode] ? picked : null;
    range.oninput = () => {
      if (!current()) return;
      const { cells, error } = stwCellRange(range.value);
      typing ??= picked;
      setSpan(null);
      picked = cells ?? typing;
      if (error) s.drafts[mode] = { text: range.value };
      else delete s.drafts[mode];
      save();
    };
    range.onchange = () => {
      if (s.drafts[mode]) return;
      typing = null;
      range.value = stwCellText(picked);
    };
    enabled.onchange = save;
    words.oninput = () => {
      // An older plan may hold more. It can still be shortened step by step.
      if (words.value.length > Math.max(stwWordsLimit, s[mode].words.length)) {
        words.value = s[mode].words;
        refused();
        return alert("关键词最多 " + stwWordsLimit + " 字，这次的改动没有收下。");
      }
      save();
    };
    undo.onclick = () => {
      if (!current()) return;
      words.value = start.words;
      // A tick added since then goes too. Undo never adds one back.
      if (!start.on) enabled.checked = false;
      setSpan(null);
      choose(start.cells);
    };
    range.value = s.drafts[mode]?.text ?? stwCellText(picked);
    s.previews.push([preview, live => {
      const rules = s.drafts[mode] ? null : stwDiscardRules({ [mode]: { ...s[mode], on: true } });
      const why = s.drafts[mode] ? "格段写错，这行先不算" : rules ? stwMatchText(live.filter(i => stwDiscardMatch(i, rules)))
        : "还没" + (picked.size ? "填关键词" : "选格");
      return "这行匹配：" + why + (enabled.checked || !rules ? "" : "（这行未勾选，不会丢）");
    }]);
    show();
  }
  stwCellNames(s, items);
  const plain = stwBox(auto, "丢弃无补血功能的肉 · 全背包", !!s.plain, "131-1065");
  element("small", "会丢宠物忠诚肉片和六种只回气力的气力肉，整叠也会一件件丢完，气瓶选中的气力肉也不例外。能补血的肉都保留，解状态、全体回复等其他有用途的肉也保留。每次登录要重新勾选。要丢别的道具，请填写关键词。", auto);
  plain.onchange = () => { if (current()) { edited(); s.plain = plain.checked; refresh(); } };
  toggle(auto, "discard", "自动丢弃以上匹配物品（含当前背包）", "131-auto", () => {
    const wrong = stwDraftRow(s);
    if (wrong) {
      alert("「丢弃道具栏 · " + wrong + "」的格段写错了，请先改好或撤回。");
      return false;
    }
    const rules = stwDiscardRules(s);
    if (!rules || !a.host.dropItem || a.teamSession?.permit) {
      alert("请先结束寄送授权，并至少把一行勾选、选好格、填好关键词，或选择无补血功能的肉。");
      return false;
    }
    if ((s.enabled.eatMeat || s.pending?.name === "eatMeat") && (rules.except || rules.include)) {
      alert("关键词丢弃也可能命中补血肉，请先关闭自动吃肉。");
      return false;
    }
    s.rules = rules;
    s.discardFrom = 0;
    return true;
  });
  stwExactTap(auto, ["131-1065", "131-auto"]);
  const total = element("small", "", auto, { "data-stw": "131-preview" });
  s.previews.push([total, live => {
    if (stwDraftRow(s)) return "已勾选各项合计：先改好格段";
    const rules = stwDiscardRules(s);
    return "已勾选各项合计：" + (rules ? stwMatchText(live.filter(i => stwDiscardMatch(i, rules))) : "还没有可用的条件");
  }]);
  stwDiscardPreview(s, items);
  s.discardNote = element("output", stwDiscardWait(a, s), auto, { role: "status", "data-stw": "131-auto-note" });
  element("small", "仅普通可丢材料和肉。装备、任务保护物、改名与加工品跳过。取消不会撤回已发请求。仅执行这里选定的规则。", auto);
  if (fieldOnly) {
    info.hidden = true;
    stwSections(root,[["背包整理",bag],["自动丢弃",auto]]);
    return;
  }
  const pets = stwGroup(root, "战宠与孵蛋");
  toggle(pets, "lock", "锁定当前战宠", "187-lock", d => {
    if (stwArmBattleLock(a,s,d)) return true;
    alert("请先关闭自动换宠，选定一只独立出战的宠物。");
    return false;
  });
  element("small", "出战位空缺且原宠仍待命才会补位。体力为零时等恢复。休息、骑乘、更换战宠或身份变化会解除。", pets);
  const nutrients = choices(i => (i.flags & 128) && itemActionKind(i, details().status) === "useOn");
  const feeds = (details().pets?.pets ?? []).filter(p => p.egg && p.feedGuard && p.state !== "mail")
    .flatMap(p => nutrients.map(([id, label]) => [p.feedGuard + ":" + id, (p.slot + 1) + " · " + p.name + " ← " + label]));
  choice(pets, "蛋与营养剂", "到时自动喂蛋", feeds, "169-feed", "按服务器允许的时间持续喂食，直到该种营养剂不足或孵化。选择 ", "egg");
  const scores = stwGroup(root, "筛选标准 · 0 关闭");
  for (const [label, field] of [["攻", "atk"], ["防", "def"], ["敏", "agi"]]) number(scores, label + "至少", field, 9999);
  number(scores, "预计成长至少", "growth", 100, 0.01);
  element("small", "预计成长仅作显示，含四分之一血量。自动放宠按攻、防、敏任一低于下限，或实际三项成长之和低于下限。一级与缺样本时不判成长。", scores);
  number(scores, "实测三项成长至少", "actual", 100, 0.01);
  if (s.screen && s.enabled.release) {
    element("small", "野外抓宠正在按一级四维筛宠，请在抓宠页停用后再切换。", scores);
  } else toggle(scores, "release", "自动放掉不达标的新抓宠物", "133-1106", () => {
    if (s.pending || !a.stwHunt || !a.host.petDrop || a.teamSession?.permit ||
        !["atk","def","agi","actual"].some(k => Number.isFinite(cfg[k]) && cfg[k] > 0)) {
      alert("请先应用野外抓宠名单并设置三围或实测成长下限，结束寄送授权。");
      return false;
    }
    s.hunt = a.stwHunt;
    s.catches = new Map();
    s.fight = null;
    return true;
  });
  element("small", "仅本次启用后亲自捉到的休息宠。战后直接放到地面，30 秒后消失。不丢改名、携物、守护、骑乘、出战及原有宠。", scores);
  stwSections(root,[["概况",info],["背包整理",bag],["自动丢弃",auto],["战宠孵蛋",pets],["筛选放宠",scores]]);
  stwCareReport(a, s, details(), performance.now());
}

// Both #187 and the care page arm this same per-login job. The server
// rechecks the guard, empty battle slot and standby state on receipt.
function stwArmBattleLock(a, s, d, displayed) {
  const pets = d?.pets;
  const p = pets?.battle === -1 && displayed?.state === "standby" && pets.pets?.includes(displayed)
    ? displayed : pets?.pets?.find(x => (x.slot ?? 0) === (pets.battle ?? 0));
  if (!p?.feedGuard || displayed && p !== displayed || p.egg || p.guard || !(p.hp > 0) ||
      (p.slot ?? 0) === (pets.ride ?? 0) || a.policy.petSwap || a.swapRequest || a.serverTask ||
      d.battle || a.host.state().battle || s.pending?.name === "lock") return false;
  s.lock = p.feedGuard;
  s.enabled.lock = true;
  if (s.box?.lock) s.box.lock.checked = true;
  return true;
}

function stwCareDisable(s, name, reason) {
  if (name === "release") {
    s.catches?.clear();
    s.hunt = s.fight = s.screen = null;
    if (s.filterBox) s.filterBox.checked = false;
  }
  if (name === "lock") s.lockReason = reason;
  s.enabled[name] = false;
  if (s.box?.[name]) s.box[name].checked = false;
  s.note = reason;
}
export function stwScreening(a) {
  const s = a.careSession;
  return !!(s?.pending?.name === "release" || s?.enabled.release && s.screen && s.catches?.size);
}
export function stwFullStop(a, slots) {
  return !!(a.run?.mode === "train" && a.stwHunt?.stopFull && slots === false);
}
export function stwCareTick(a, now, allow = true) {
  const s = a.careSession;
  if (!s || !a.key) return false;
  if (s.enabled.lock && (a.serverTask || a.policy.petSwap || a.swapRequest))
    stwCareDisable(s, "lock", "任务或换宠已接管，锁定解除");
  if (stwSupplyPending(s) && now - s.pending.at >= 8000) {
    stwCareDisable(s, s.pending.name, s.pending.label + "未确认，请核对库存与人物状态。");
    s.pending = null;
    s.next = 0;
  }
  if (s.next > now) return !!s.pending;
  s.next = now + 500;
  const d = a.host.details?.() ?? {};
  if (!d.pets?.pets || !d.inventory?.items) return false;
  const pets = d.pets, items = d.inventory.items;
  const cfg = a.policy.care ?? {};
  const at = slot => items.find(i => (i.slot ?? 0) === slot);
  if (s.pending) {
    const job = s.pending;
    stwDiscardSeen(a, job);
    if (job.name === "discard" ? job.landed : job.observed(pets, at, d)) {
      if (job.name === "eatMeat" && s.enabled.eatMeat)
        s.meatPick = {...s.meatPick,pile:s.meatPick.pile-1};
      if (job.name === "discard") s.discardFrom = job.slot + 1;
      s.history.unshift("已更新 · " + job.label);
      s.history.length = Math.min(s.history.length, 4);
      s.pending = null;
      s.note = "";
    } else if (job.closed && job.lost) {
      s.pending = null;
      stwCareDisable(s, job.name, job.label + "发送过快，服务器没有收下，已停用");
    } else if (job.fought) {
      // The server drops nothing in a fight. This one started before the second
      // pong, the request did reach the world and no receipt came in between,
      // so it was turned away. The cell still fitted the request until then, or
      // the world may have turned it away for that, without a word.
      // So does a trade or a stall it may have met first.
      // A receipt that does not fit the item proves nothing.
      s.pending = null;
      if (job.held) stwCareDisable(s, job.name, job.label + "撞上交易或摆摊，没有等到结果，已停用，请核对背包");
      else if (!job.stale && job.untouched(at, d)) s.note = job.label + "遇上战斗，没有丢出，战后继续检查";
      else stwCareDisable(s, job.name, job.label + "的回执与道具对不上，已停用，请核对背包");
    } else if (job.refused && !job.stale && job.untouched(at, d)) {
      s.note = job.label + "被拒，地面已满";
      // Only the spot it was sent from is full, and only if nothing changed there.
      if (!job.moved) s.refusedAt = job.ground;
      s.pending = null;
    } else if (now - job.at >= 8000) {
      stwCareDisable(s, job.name, job.label + "未确认，已停用");
      s.pending = null;
    }
  }
  // Revoke stale choices even while full HP/MP would suppress use.
  const bottle = s.enabled.mp && !stwSupplyPending(s) && stwBottlePick(d, s.mp);
  if (s.enabled.mp && !stwSupplyPending(s) && (!bottle || (s.bottles && (s.bottles[0]?.instance !== bottle.instance ||
      s.bottles[0]?.slot !== bottle.slot))))
    stwCareDisable(s, "mp", "选定的气瓶已用完或变化，请重新选择。");
  if (s.enabled.eatMeat && !stwSupplyPending(s) && (!s.meatPick || !stwSameMeat(at(s.meatPick.slot), s.meatPick, d.status)))
    stwCareDisable(s, "eatMeat", "选定的补血肉已变化，请重新选择。");
  stwCareReport(a, s, d, now);
  const field = a.host.state?.()?.field;
  const tiles = s.enabled.discard && field?.self ? a.freeDropTiles?.(field) : undefined;
  // After a refusal wait for another spot or other ground, not for time.
  const ground = field?.self && [field.floor, field.self.x, field.self.y, tiles].join();
  if (s.refusedAt && s.refusedAt !== ground) s.refusedAt = null;
  if (s.pending && s.pending.ground !== ground) s.pending.moved = true;
  s.groundFull = tiles === 0 || !!(s.enabled.discard && s.refusedAt);
  const waiting = stwDiscardWait(a, s);
  if (s.discardNote && s.discardNote.textContent !== waiting) s.discardNote.textContent = waiting;
  if (s.cells && a.settings?.open) {
    stwCellNames(s, items);
    stwDiscardPreview(s, items);
  }
  if (s.pending) return true;
  function send(name, label, observed, act, extra) {
    s.pending = { name, label, observed, at: now, ...extra };
    s.note = "等待回执 · " + label;
    act();
    return true;
  }
  const bag = stwCareBag(items), free = 45 - bag.length;
  function discard() {
    if (!s.enabled.discard || s.groundFull) return false;
    // 412DA5 goes on to the next cell after a drop and starts over at the end.
    // Only a receipt moves the turn, so a refusal never tries cell after cell.
    const matched = bag.filter(i => stwDiscardMatch(i, s.rules));
    const candidate = matched.find(i => i.slot >= s.discardFrom) ?? matched[0];
    if (!candidate) {
      s.discardFrom = 0;
      return false;
    }
    const item = { ...candidate }; // keep the pre-drop quantity even for in-place receipts
    const count = d.inventory.dropCounts?.[item.slot] ?? 0;
    const before = --stwPing, after = --stwPing;
    return send("discard", "丢弃 " + item.name, (_, find, live) => {
      const left = find(item.slot);
      return live.inventory.dropCounts?.[item.slot] === s.pending.opened + 1 &&
        (!left || left.instance === item.instance) && stwCareConsumed(item, left);
    }, () => {
      a.host.ping?.(before);
      a.host.dropItem(item.slot, item.guard + ":stw:" + item.instance, item.pile);
      a.host.ping?.(after);
    }, { slot: item.slot, ground, before, after,
      // All that the world compares with the request before it looks for a fight.
      fits: live => live.inventory.items.some(i => i.slot === item.slot && i.instance === item.instance &&
        i.guard === item.guard && i.pile === item.pile && stwDisposable(i)),
      // No counted drop from this cell, and no other item put into it.
      untouched: (find, live) => (live.inventory.dropCounts?.[item.slot] ?? 0) === count &&
        (!find(item.slot) || find(item.slot).instance === item.instance) });
  }
  const ready = allow && !a.teamSession?.permit;
  if (!ready || !stwCareIdle(a, d, true)) {
    if (s.screen && s.catches?.size && now - s.screenAt >= 8000) {
      stwCareDisable(s, "release", "未能安全筛宠，已保留并停止放宠");
      if (a.run?.mode === "train") a.finish(s.note);
    }
    // 4141C0 rescans on a timer whether or not the character is walking.
    return ready && stwCareIdle(a, d, true, true) && discard();
  }
  if (s.enabled.release) {
    if (s.hunt !== a.stwHunt) stwCareDisable(s, "release", "抓宠设置已变，自动放宠结束");
    else for (const [slot, id] of s.catches) {
      const p = pets.pets.find(v => (v.slot ?? 0) === slot);
      if (!p || p.releaseGuard?.split(":")[0] !== id || p.freeName || p.rideLocked || p.guard ||
          p.state !== "rest" || p.egg || p.marefia || p.fused || p.items?.length || slot === (pets.ride ?? 0) ||
          slot === (pets.battle ?? 0) || slot === a.swapRequest?.slot || (s.enabled.lock && p.feedGuard === s.lock)) {
        s.catches.delete(slot);
        continue;
      }
      const reason = s.screen ? stwLevelOneReason(p, s.hunt, s.screen) : stwReleaseReason(p, cfg);
      // Never re-evaluate a kept Lv.1 pet on later ticks or after levelling.
      if (s.screen || reason) s.catches.delete(slot);
      if (!reason) continue;
      return send("release", "放宠 " + p.name + " · " + reason,
        roster => !roster.pets.some(v => (v.slot ?? 0) === slot), () => a.host.petDrop(slot, p.releaseGuard));
    }
  }
  if (discard()) return true;
  if (s.enabled.lock) {
    const p = pets.pets.find(x => x.feedGuard === s.lock);
    const slot = p?.slot ?? 0, current = pets.battle ?? 0;
    if (!p || p.egg || p.guard || slot === (pets.ride ?? 0) || a.policy.petSwap || a.swapRequest ||
        (current !== slot && (current >= 0 || p.state !== "standby"))) {
      stwCareDisable(s, "lock", "阵容或宠物已变化，锁定解除");
    } else if (current === -1 && p.hp > 0 && now >= (s.lockNext ?? 0)) {
      // 414629..4146B3: five seconds between recovery requests.
      s.lockNext = now + 5000;
      return send("lock", "恢复 " + p.name + " 出战", roster =>
        (roster.battle ?? 0) === slot && roster.pets.some(x => (x.slot ?? 0) === slot && x.feedGuard === p.feedGuard),
        () => a.host.petState(slot, "battle:" + p.feedGuard));
    }
  }
  if (a.run) return false;
  if (s.enabled.wear && free > 0) {
    for (let slot = 0; slot < 9; slot++) {
      const item = at(slot);
      if (item?.guard && stwWorn(item, cfg)) return send("wear", "卸下 " + item.name,
        (_, find) => !find(slot), () => a.host.itemMove(slot, -1, item.guard));
    }
  }
  if (s.enabled.stack) {
    const seen = new Map();
    for (const i of bag) {
      if (!i.guard || !(i.flags & 64)) continue;
      const other = seen.get(i.guard);
      if (!other) { seen.set(i.guard, i); continue; }
      return send("stack", "叠加 " + i.name, (_, find) => {
        const from = find(i.slot), to = find(other.slot);
        return to?.guard === other.guard && to.pile > other.pile &&
          (!from || from.guard === i.guard) && (from?.pile ?? 0) + to.pile === other.pile + i.pile;
      }, () => a.host.itemMove(i.slot, other.slot, i.guard + ":stack:" + i.pile + ":" + other.pile));
    }
  }
  if (s.enabled.egg) {
    const [token, nutrient] = s.egg.split(":");
    const p = pets.pets.find(x => x.feedGuard === token);
    const item = bag.find(i => i.guard === nutrient && i.flags & 128 && itemActionKind(i, d.status) === "useOn");
    if (!p?.egg || p.state === "mail" || !item) {
      stwCareDisable(s, "egg", "蛋或营养剂已变化，自动喂蛋结束");
    } else if (stwCareLeft(s, p.egg, now) === 0) {
      const guard = item.guard + ":egg:" + item.pile + ":" + p.egg.feeds + ":" + token;
      return send("egg", "喂蛋 " + item.name, (roster, find) => {
        const current = roster.pets.find(x => x.slot === p.slot);
        const fed = current?.feedGuard === token && current.egg?.feeds === p.egg.feeds - 1;
        const hatched = p.egg.feeds === 1 && current?.fused && !current.egg;
        return (fed || hatched) && stwCareConsumed(item, find(item.slot));
      }, () => a.host.itemUse(item.slot, p.slot + 1, guard));
    }
  }
  if (s.enabled.mp && bottle && free < cfg.free && (d.status.mp ?? 0) < d.status.maxMp) {
    s.bottles?.shift();
    if (!s.bottles?.length || !s.doses || --s.doses.mp < 1) stwCareDisable(s, "mp", "");
    return send("mp", "使用 " + bottle.name, stwSupplyReceipt(bottle, "mp", d.status.mp ?? 0),
      () => a.host.itemUse(bottle.slot, 0, bottle.guard + ":mp:" + cfg.free + ":" + bottle.instance));
  }
  if (s.enabled.eatMeat && d.status.hp < d.status.maxHp) {
    const item = s.meatPick;
    if (item.pile===1 || !s.doses || --s.doses.eatMeat < 1) stwCareDisable(s, "eatMeat", "");
    const guard = item.guard + ":meat:" + item.instance + ":" + item.pile;
    return send("eatMeat", "使用 " + item.name, stwSupplyReceipt(item, "hp", d.status.hp),
      () => a.host.itemUse(item.slot, 0, guard));
  }
  return false;
}
function stwCareConsumed(item, remaining) {
  return item.pile === 1 ? !remaining : remaining?.guard === item.guard && remaining.pile === item.pile - 1;
}

// #133. A free slot alone is not evidence of capture. Require a matching
// successful action by this player AND a fresh server-issued wild catch ID.
export function stwCaptureStart(a, m) {
  const s = a.careSession;
  if (s?.pending?.name === "discard") {
    stwDiscardSeen(a, s.pending);
    stwDiscardFits(a, s.pending);
    s.pending.battled = true; // the reason only if the second pong is still to come
  }
  if (!s?.enabled?.release) return;
  s.fight = null;
  if (s.hunt !== a.stwHunt || !m.wild || m.watch || m.pvp ||
      m.event || m.noEscape || m.assistGuard || m.assistTraining || m.assistCapture || a.serverTask ||
      a.run && (a.run.mode !== "train" || a.run.paused)) return;
  const pets = a.host.details()?.pets?.pets;
  if (pets) s.fight = { before: new Set(pets.map(p => p.slot ?? 0)), targets: m.fighters ?? [], captured: new Map() };
}
export function stwCaptureTurn(a, events, slot) {
  const f = a.careSession?.fight;
  if (!f) return;
  const sent = f.sent;
  f.sent = null;
  for (const e of events) {
    if (e.kind !== "capture" || !e.ok || (e.actor ?? 0) !== slot) continue;
    // World.addPet fills the first free slot, including manual catches.
    const next = [0,1,2,3,4].find(i => !f.before.has(i));
    if (next == null) return;
    f.before.add(next);
    if (!Number.isInteger(sent) || sent !== e.target) continue;
    const foe = f.targets.find(x => (x.slot ?? 0) === e.target), h = a.stwHunt;
    if (!foe?.name || !h || h !== a.careSession.hunt || h.level && foe.level !== h.level ||
        h.minHP && !(foe.maxHp > h.minHP) || h.lockNames !== false && !h.names.includes(foe.name)) continue;
    f.captured.set(next, foe.name);
  }
}
export function stwCaptureEnd(a, result) {
  const s = a.careSession, f = s?.fight;
  if (!f) return;
  s.fight = null;
  if (!result || !s.enabled.release || s.hunt !== a.stwHunt || !f.captured.size) return;
  for (const p of a.host.details()?.pets?.pets ?? []) {
    const slot = p.slot ?? 0;
    if (!f.captured.has(slot) || f.captured.get(slot) !== p.name || !p.releaseGuard || p.state !== "rest") continue;
    if (s.screen && !s.catches.size) s.screenAt = performance.now();
    s.catches.set(slot, p.releaseGuard.split(":")[0]);
  }
}
// Four visible base values, never remaining HP or projected growth. The
// older growth filter below is intentionally independent of Lv.1 screening.
export function stwLevelOneReason(p, h, limits) {
  if (p.level !== 1 || h.level !== 1 || !h.lockNames || !h.names.includes(p.name) ||
      ![p.maxHp, p.atk, p.def, p.agi].every(n => Number.isSafeInteger(n) && n > 0)) return "";
  if (p.maxHp < limits.hp) return "耐力不足";
  return stwReleaseReason(p, limits);
}

export function stwReleaseReason(p, cfg) {
  for (const [field, title] of [["atk", "攻"], ["def", "防"], ["agi", "敏"]]) {
    if (Number.isFinite(p[field]) && cfg[field] > 0 && p[field] < cfg[field]) return title + "不足";
  }
  // #133-1569 uses the sum of three actual stat gains, never HP or an estimate.
  const r = p.ext?.real;
  if (cfg.actual > 0 && p.level > 1 && r?.length === 4 && r.every(Number.isFinite) &&
      (r[0] + r[1] + r[2]) / 100 < cfg.actual) return "实测成长不足";
  return "";
}

// Nothing in an Inventory, a chat line or a BattleStart names the request it
// answers. A session handles one message at a time and answers in order, so
// only what arrives between the two pongs around our own request is ours. Before
// the first it belongs to a drop by hand still in flight. After the second it
// belongs to something later. The rate limit can swallow any of the three
// messages, so nothing counts until both pongs are in, in order. A missing one
// leaves the request unknown: no turn, no repeat, and the rule stops.
// The limit can also take the drop alone. It says so in the same order, so its
// error between the two pongs is about our request, which then met no fight.
function stwDiscardSeen(a, job) {
  if (job?.name !== "discard" || job.opened == null) return;
  const d = a.host.details?.();
  // Kept at once: a round may use up a piece of the same stack before the second pong.
  if (d?.inventory?.items) job.seen ||= job.observed(d.pets, slot => d.inventory.items.find(i => (i.slot ?? 0) === slot), d);
}
// Checked at the first pong and as a fight starts. A cell that no longer fits by
// then gives the request a second possible reason, and nothing tells them apart.
// What a round uses up after that changes nothing.
function stwDiscardFits(a, job) {
  const d = a.host.details?.();
  if (!d?.inventory?.items || !job.fits(d)) job.stale = true;
}
export function stwCareChat(a, m) {
  const job = a.careSession?.pending;
  if (m.from || m.text !== "周围的地面已经满了。" || job?.name !== "discard") return;
  stwDiscardSeen(a, job);
  if (job.opened != null) job.words++;
}
export function stwCareError(a, m) {
  const job = a.careSession?.pending;
  // Only these two come from the session itself, before the world sees anything.
  if (job?.name === "discard" && job.opened != null && !job.closed && (m.code === "rate" || m.code === "bad_message")) job.lost = true;
}
// The world also turns a drop away in silence during a trade, at a stall of our
// own and while we look at someone else's. A fight that starts next ends the
// trade first, so nothing of it is left to see by then. Every change sends our
// own mark, in the same order as the pongs, so it is kept as it comes in.
export function stwCareMark(a, m) {
  const job = a.careSession?.pending;
  if (job?.name === "discard" && job.opened != null && !job.closed && (m.trade || m.vendor) &&
      m.id === a.host.state?.()?.field?.self?.id) job.held = true;
}
export function stwCarePong(a, m) {
  const job = a.careSession?.pending;
  // The second pong settles it once. Whatever is noted later changes nothing.
  if (job?.name !== "discard" || job.closed || m.seq !== job.before && m.seq !== job.after) return;
  if (m.seq === job.before) {
    // The count as the server was about to read our request.
    const bag = a.host.details?.()?.inventory;
    if (bag?.items) job.opened = bag.dropCounts?.[job.slot] ?? 0;
    job.words = 0;
    const self = a.host.state?.()?.field?.self;
    if (self?.trade || self?.vendor) job.held = true; // since before our request
    stwDiscardFits(a, job);
    return;
  }
  stwDiscardSeen(a, job); // before a later drop by hand changes the same cell
  job.closed = true;
  if (job.opened == null || job.lost) return;
  job.landed = job.seen;
  if (job.landed) return;
  job.fought = job.battled;
  // One request gets one answer. More lines than that name nobody.
  if (job.words === 1) {
    job.refused = true;
    a.careSession.note = "地面已满 · " + job.label;
  }
}

// Say why an armed rule is idle. The server also refuses an automatic drop
// during a task, so nothing is queued for later.
function stwDiscardWait(a, s) {
  if (!s.enabled.discard) return "";
  if (a.serverTask) return "任务进行中，自动丢弃暂停。任务结束后继续。";
  if (a.teamSession?.permit) return "寄送授权未结束，自动丢弃暂停。";
  if (a.run && a.run.mode !== "train") return "路线脚本运行中，自动丢弃暂停。";
  return s.groundFull ? "周围地面已满，移动或等地上的东西消失后继续。" : "";
}
// A ticked row whose typed cells are wrong keeps the whole rule from starting.
function stwDraftRow(s) {
  return s.except?.on && s.drafts.except ? "不含" : s.include?.on && s.drafts.include ? "包含" : "";
}
function stwDiscardRules(s) {
  const rules = { plain: s.plain };
  for (const key of ["except", "include"]) {
    const row = s[key];
    if (!row?.on) continue;
    const cells = stwCells(row.slots);
    const words = row.words.split("|").map(v => v.trim()).filter(Boolean);
    if (!words.length || !cells.size) continue; // an unfinished row drops nothing, the other still counts
    rules[key] = { words, slots: new Set([...cells].map(v => v + 8)) };
  }
  return rules.except || rules.include || rules.plain ? rules : null;
}
// Flag 256 is the server's own disposal check. The meat images alone also
// cover cures and party meals such as 超级补的肉.
function stwDisposable(i) {
  return !!(i.guard && i.instance && i.pile && i.flags & 256 && i.slot >= 9 && i.slot <= 53);
}
// Any use effect keeps the meat. The button that drops whole stacks by hand
// uses only this rule.
function stwPlainMeat(i) {
  return stwDisposable(i) && !i.usable && i.name.includes("肉") && !i.memo?.includes("耐久力") && !i.fieldHPKey && !i.battleRecovery;
}
// #2708, the owner's choice for 1065 alone: the loyalty meat and the six meats
// that restore only MP. Listed by ID, because the memos of 12888, 12896 and
// 12897 say 耐 instead of 耐久力 although they do restore HP.
const stwNoHealMeats = new Set([1811, 1240, 1241, 1242, 1243, 1244, 1245]);
function stwNoHealMeat(i) {
  return stwNoHealMeats.has(i.id) && !i.fieldHPKey && i.battleRecovery !== "hp";
}
function stwDiscardMatch(i, rules) {
  if (!stwDisposable(i)) return false;
  const matches = row => row.words.some(word => i.name.includes(word) || i.memo?.includes(word));
  if (rules.except?.slots.has(i.slot) && !matches(rules.except)) return true;
  if (rules.include?.slots.has(i.slot) && matches(rules.include)) return true;
  return rules.plain && (stwPlainMeat(i) || stwNoHealMeat(i));
}
