// STW #142, #146, #153, #107 and #108. Only preferences persist. A mail
// permit names one card object from this login, never a reusable slot.
function stwTeamSession(a) {
  if (!a.teamSession || a.teamSession.key !== a.key)
    a.teamSession = { key: a.key, lines: [], note: "", nextCheck: 0 };
  return a.teamSession;
}

export function stwTeamReset(a) {
  a.teamSession?.view?.root.replaceChildren();
  a.teamSession = null;
}

function stwTeamIdle(a) {
  const s = a.host.state?.(), f = s?.field, me = f?.self;
  return !!a.key && me?.id > 0 && !f.locked && !f.waitingWarp && !f.target && !me.moving?.(performance.now()) &&
    !s.battle && !s.blocked && !s.manual && !a.run && !a.serverTask && !a.nativePatrol &&
    !a.drops && !a.batchDrop && !a.pendingEquip?.length && !a.useChooser && !a.careSession?.pending &&
    !a.guard && !a.selectingPoint && !a.stwWatch?.blocked && a.host.teamReady?.();
}

function stwTeamNames(s) {
  return typeof s === "string" ? [...new Set(s.split("\n").map(v => v.trim()).filter(Boolean))].slice(0, 40) : [];
}

function stwTeamCard(a, card) {
  return !!card?.used && !!card.online && !!card.name && card.name !== a.host.state?.().field?.self?.name &&
    a.host.teamCards?.()?.[card.slot] === card;
}

function stwTeamText(s) {
  return typeof s === "string" && s.trim() && s.length <= 70 && !/[\u0000-\u001f\u007f]/.test(s);
}

function stwTeamNote(s, message) {
  s.note = message;
  if (s.view) s.view.note.textContent = message;
}

function stwTeamCancel(s, message) {
  s.permit = null;
  stwTeamNote(s, message);
}

function stwTeamParty(a) {
  const members = a.host.details?.()?.party || [];
  const self = a.host.state?.()?.field?.self;
  const allow = stwTeamNames(a.policy.team?.allow), deny = stwTeamNames(a.policy.team?.deny);
  const flagged = [];
  if (self?.id > 0 && members[0]?.id === self.id) {
    members.forEach((m, slot) => {
      if (slot > 0 && m?.id > 0 && m.id !== self.id && m.name &&
          (deny.includes(m.name) || (allow.length && !allow.includes(m.name))))
        flagged.push({ slot, id: m.id, name: m.name, reason: deny.includes(m.name) ? "拒绝名单" : "不在允许名单" });
    });
  }
  return { flagged, members };
}

// The game resolves the Party button against the facing tile. Do not send
// if several players share it, a bus is present, or movement is in flight.
function stwTeamFront(a) {
  const f = a.host.state?.()?.field, me = f?.self;
  const move = a.host.directions?.[me?.dir];
  if (!move || !f.actors || f.target || f.waitingWarp || f.path?.length || stwTeamParty(a).members.some(Boolean)) return;
  const actors = [...f.actors.values()];
  if (actors.some(v => v.kind !== "player" && v.x === me.x && v.y === me.y)) return;
  const front = actors.filter(v => v.x === me.x + move[0] && v.y === me.y + move[1]);
  const p = front[0], leader = a.policy.team?.leader;
  if (front.length === 1 && p.kind === "player" && !p.battle && !p.trade && !p.vendor &&
      !p.moving?.(performance.now()) && p.id > 0 && p.name && p.name === leader &&
      !stwTeamNames(a.policy.team?.deny).includes(leader)) return p;
}

function stwTeamPet(p, bag) {
  return p.state === "rest" && p.feedGuard && p.slot !== bag.ride && p.slot !== bag.battle &&
    !p.guard && !p.egg && !p.rideLocked && p.hp > 0 && !p.name.startsWith("*");
}

function stwTeamItem(i) {
  return i.slot >= 9 && i.slot <= 23 && i.guard && (i.flags & 1) && !i.name.startsWith("*");
}

function stwTeamLines(s) {
  if (!s.view) return;
  const { filter, log } = s.view;
  log.replaceChildren();
  for (const line of s.lines)
    if (!filter.value || filter.value === line.source) element("div", line.text, log);
}

export function stwTeamChat(a, m) {
  const s = a.teamSession;
  if (!a.key || s?.key !== a.key || !s.record || !m.text) return;
  const self = a.host.state?.()?.field?.self;
  if (!self) return;
  const source = !m.from ? "系统" : m.fromId === self.id ? "自己" :
    a.host.details?.()?.party?.some(x => x?.id === m.fromId && m.fromId > 0) ? "队友" : "其他";
  s.lines.unshift({ source, text: "【" + source + "】" + (m.from ? m.from + " · " : "") + m.text });
  s.lines.length = Math.min(20, s.lines.length);
  stwTeamLines(s);
}

// Exact text only. Never interpret incoming text as commands, reflect it,
// or disclose a character's location, stats or inventory.
export function stwTeamMail(a, m) {
  const s = a.teamSession, p = s?.permit;
  if (!p || s.key !== a.key || p.type !== "reply" || p.card.slot !== m.index ||
      m.petSprite !== -1 || m.text !== p.trigger || !stwTeamCard(a, p.card) || !stwTeamIdle(a)) return;
  p.received = true;
}

const stwTeamSupply = [
  ["mp", "气瓶", i => i.fieldMPKey || i.battleRecovery === "mp"],
  ["hp", "补血药", i => i.fieldHPKey || i.battleRecovery === "hp"],
  ["fruit", "智慧果", i => /^(智慧之果|聪明的豆子)/.test(i.name)],
];

export function stwTeamTick(a, now) {
  const s = a.teamSession;
  if (!s || s.key !== a.key) return false;
  const p = s.permit;
  if (p && (now >= p.until || a.run || a.serverTask || a.nativePatrol || a.stwWatch?.blocked ||
      p.self !== a.host.state()?.field?.self || p.card && !stwTeamCard(a, p.card))) {
    stwTeamCancel(s, "授权已到期、任务已开始或名片状态变化，请重新确认。");
    return false;
  }
  if (now < s.nextCheck) return false;
  s.nextCheck = now + 500;
  if (s.view && a.settings?.open && !s.view.page.hidden) {
    const { flagged, members } = stwTeamParty(a);
    const summary = flagged.length ? flagged.map(m => m.name + " · " + m.reason).join("、") :
      members.some(Boolean) ? "当前队长 · " + (members[0]?.name || "—") + "，暂无可移除的名单成员" : "当前未组队";
    if (s.view.roster.textContent !== summary) s.view.roster.textContent = summary;
  }
  if (!p || !stwTeamIdle(a)) return false;
  if (p.type === "join") {
    if (a.policy.team?.leader !== p.name || stwTeamParty(a).members.some(Boolean)) {
      stwTeamCancel(s, "组队条件已变，取消等待。");
      return false;
    }
    const actor = stwTeamFront(a);
    if (!actor?.leader || actor.name !== p.name) return false;
    s.permit = null;
    const sent = a.host.teamJoin();
    stwTeamNote(s, sent ? "已请求加入 " + p.name + " 的队伍，请核实队长。" : "未能请求组队，请稍后重试。");
    return sent;
  }
  if (p.type === "request") {
    const inv = a.host.details()?.inventory?.items;
    if (!inv || inv.some(i => i.slot >= 9 && p.has(i))) return false;
  } else if (!p.received) return false;
  s.permit = null;
  const sent = a.host.teamPost(p.card, p.text);
  stwTeamNote(s, sent ? "已提交给 " + p.card.name + "，以游戏回执为准。" : "发送冷却中或资料已变化，已取消。");
  return sent;
}

export function renderStwTeam(page, a) {
  page.replaceChildren();
  const s = stwTeamSession(a), root = element("div", "", page, { class: "sa-assist-page" });
  const self = a.host.state?.()?.field?.self;
  const current = () => a.teamSession === s && s.key === a.key && !!a.key &&
    self === a.host.state?.()?.field?.self && a.settings?.open && !page.hidden && page.contains(root);
  const note = element("output", s.note || "自动操作默认关闭，每次只授权一项。", root, { role: "status" });
  const tell = text => stwTeamNote(s, text);
  const button = (parent, title, fn) => {
    const btn = element("button", title, parent, { type: "button" });
    btn.onclick = () => { if (current()) fn(); };
  };
  const row = parent => element("div", "", parent, { class: "sa-assist-checks" });
  const input = (parent, label, value = "", multi = false) => {
    const el = element(multi ? "textarea" : "input", "", element("label", label, parent),
      { "aria-label": label, autocomplete: "off", maxlength: multi ? "800" : "70", ...(multi ? { rows: "2" } : {}) });
    el.value = value;
    return el;
  };
  const ask = text => {
    if (!stwTeamIdle(a)) { tell("请在空闲地图操作，先结束任务、巡逻和交易。"); return false; }
    return confirm(text) && current() && stwTeamIdle(a);
  };
  function arm(p, message, seconds) {
    if (s.permit) return tell("另有一次授权，请先取消。");
    if (!ask(message + "\n有效期 " + seconds + " 秒，只执行一次。")) return;
    if (p.card && !stwTeamCard(a, p.card)) return tell("请重新选择在线名片。");
    s.permit = { ...p, self, until: performance.now() + seconds * 1000 };
    tell("等待中 · " + message);
  }
  button(root, "取消本次授权", () => stwTeamCancel(s, "已取消"));
  const team = stwGroup(root, "队伍名单");
  const preferences = a.policy.team;
  for (const [key, title] of [["allow", "允许加入"], ["deny", "拒绝加入"], ["leader", "指定队长"]]) {
    const el = input(team, title, typeof preferences?.[key] === "string" ? preferences[key] : "", key !== "leader");
    el.onchange = () => {
      if (!current()) return;
      a.policy.team = { ...a.policy.team, [key]: key === "leader" ? el.value.trim() : stwTeamNames(el.value).join("\n") };
      el.value = a.policy.team[key];
      if (s.permit?.type === "join") stwTeamCancel(s, "名单已变更，取消等待。");
      a.savePolicy();
    };
  }
  element("small", "名单每行一个全名，最多 40 人。拒绝优先，允许名单为空时不限制。只标出本队成员，由队长逐人确认移除。", team);
  const roster = element("output", "", team);
  const actions = row(team);
  button(actions, "移除首位标记者", () => {
    const member = stwTeamParty(a).flagged[0];
    if (!member) return tell("当前没有可移除成员。");
    if (!ask(member.reason + " · 确认将 " + member.name + " 移出队伍？")) return;
    const live = stwTeamParty(a).flagged[0];
    if (!live || live.id !== member.id || live.slot !== member.slot || live.name !== member.name) return tell("队伍已变化，请重选。");
    tell(a.host.teamKick(member.slot, member.id) ? "已提交移除请求，请核实队伍。" : "未能移除，请重新核实队伍。");
  });
  button(actions, "等待面前的队长", () => {
    const name = a.policy.team?.leader;
    if (!name || stwTeamNames(a.policy.team?.deny).includes(name) || stwTeamParty(a).members.some(Boolean))
      return tell("请先填写未拒绝的队长名字，并确保自己未组队。");
    arm({ type: "join", name }, "面前仅有队长 " + name + " 时按一次组队键", 30);
  });

  const mail = stwGroup(root, "名片与补给");
  const cards = stwSelect(mail, "在线收件人", "", [], "team-recipient");
  const body = input(mail, "信件正文");
  const courier = stwSelect(mail, "休息中的信使", "", [], "team-courier");
  const attachment = stwSelect(mail, "随信道具", "", [], "team-item");
  let cardList, petList, items;
  function choices(el, hint, data, label) {
    el.replaceChildren();
    element("option", hint, el, { value: "" });
    data.forEach((x, i) => element("option", label(x), el, { value: String(i) }));
    el.value = "";
  }
  function refresh() {
    const d = a.host.details?.() ?? {};
    cardList = (a.host.teamCards?.() || []).filter(x => stwTeamCard(a, x));
    petList = (d.pets?.pets || []).filter(pet => stwTeamPet(pet, d.pets));
    items = (d.inventory?.items || []).filter(stwTeamItem);
    choices(cards, "请选择在线名片", cardList, c => c.name + " Lv." + c.level);
    choices(courier, "普通信件", petList, p => (p.slot + 1) + " · " + (p.freeName || p.name));
    choices(attachment, "无附件", items, i => (i.slot - 8) + " · " + i.name + " ×" + (i.pile || 1));
  }
  refresh();
  element("small", "寄送物资须选择休息宠和一格可寄物品，整格寄出。每次重新确认。", mail);
  const send = row(mail);
  button(send, "刷新名片和背包", refresh);
  button(send, "预览并寄送", () => {
    const card = cardList[cards.value], pet = petList[courier.value], item = items[attachment.value];
    const text = body.value.trim();
    if (!stwTeamText(text)) return tell("请填写 1 至 70 字的单行正文。");
    if (!!pet !== !!item) return tell("寄送物资需要同时选择信使和附件。");
    const signature = () => [card?.name, card?.slot, pet?.feedGuard, pet?.slot, item?.guard, item?.slot, item?.pile];
    const selected = signature();
    const valid = () => {
      const d = a.host.details();
      return signature().every((v, i) => v === selected[i]) && stwTeamCard(a, card) &&
        (!pet || d.pets?.pets?.includes(pet) && stwTeamPet(pet, d.pets) &&
        d.inventory?.items?.includes(item) && stwTeamItem(item));
    };
    if (!valid()) return tell("收件人、宠物或物品已变化，请刷新重选。");
    const extra = pet ? "\n由 " + (pet.freeName || pet.name) + " 寄出背包第 " + (item.slot - 8) + " 格 " +
      item.name + " ×" + (item.pile || 1) + "，寄出后无法撤销。" : "";
    if (!ask("寄给 " + card.name + "\n" + text + extra)) return;
    if (!valid()) return tell("资料已变化，未寄出。");
    if (!a.host.teamPost(card, text, pet, item)) return tell("寄送冷却中或资料已变化，未发送。");
    body.value = "";
    refresh();
    tell("已向 " + card.name + " 提交寄送，请查看游戏回执。");
  });
  const supply = stwSelect(mail, "缺少时求助", "mp", stwTeamSupply.map(([k, title]) => [k, title]), "team-supply");
  const trigger = input(mail, "来信完全匹配", "补给吗");
  const auto = row(mail);
  button(auto, "缺货时求助一次", () => {
    const card = cardList[cards.value];
    if (!stwTeamCard(a, card)) return tell("请重新选择在线名片。");
    const [, label, has] = stwTeamSupply.find(([k]) => k === supply.value);
    const text = "请支援" + label + "。";
    arm({ type: "request", card, has, text }, "背包无" + label + "时寄给 " + card.name + "「" + text + "」", 300);
  });
  button(auto, "自动回信一次", () => {
    const card = cardList[cards.value], text = body.value.trim(), match = trigger.value.trim();
    if (!stwTeamCard(a, card)) return tell("请重新选择在线名片。");
    if (!stwTeamText(match) || !stwTeamText(text) || match === text || text === "约见" || courier.value || attachment.value)
      return tell("填入不同的来信和回复正文。自动回复不带附件，不触发约见。");
    arm({ type: "reply", card, text, trigger: match }, "收到 " + card.name + " 的普通来信「" + match + "」时回复「" + text + "」", 300);
  });
  element("small", "授权只在当前登录的空闲地图有效。切换任务或名片状态变化会取消。战斗中收到的信件不触发回复。自动邮件只发送预览的文字，不寄送财物。", mail);

  const chat = stwGroup(root, "对话分类");
  const record = stwBox(chat, "本次登录显示最近 20 条", s.record, "team-chat");
  const filter = stwSelect(chat, "显示来源", "", [["", "全部"], ...["系统", "自己", "队友", "其他"].map(v => [v, v])], "team-filter");
  const log = element("div", "", chat, { class: "sa-assist-page" });
  s.view = { page, root, note, roster, log, filter };
  record.onchange = () => {
    if (!current()) return;
    s.record = record.checked;
    if (!s.record) s.lines = [];
    stwTeamLines(s);
  };
  filter.onchange = () => { if (current()) stwTeamLines(s); };
  button(chat, "清除面板记录", () => { s.lines = []; stwTeamLines(s); });
  stwTeamLines(s);
}
