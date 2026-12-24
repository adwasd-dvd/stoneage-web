// STW #142, #146, #153, #107 and #108. Only preferences persist. A mail
// permit names one card object from this login, never a reusable slot.
function stwTeamSession(a) {
  if (!a.teamSession || a.teamSession.key !== a.key) {
    a.teamSession = { key: a.key, lines: [], note: "", nextCheck: 0 };
    stwLoadSpeech(a);
  }
  return a.teamSession;
}

export function stwTeamReset(a) {
  a.teamSession?.view?.root.replaceChildren();
  a.teamSession = null;
}

function stwSupplyPause(a, type) {
  return (type === "parcel" || type === "request") && a.run?.mode === "train" && a.run.paused;
}

function stwTeamIdle(a, type) {
  const paused = stwSupplyPause(a, type);
  const s = a.host.state?.(), f = s?.field, me = f?.self;
  return !!a.key && !a.host.workshopBusy?.() && me?.id > 0 && !f.locked && !f.waitingWarp && !f.target && !me.moving?.(performance.now()) &&
    !s.battle && !s.blocked && !s.manual && (!a.run || paused) && !a.serverTask &&
    !a.drops && !a.batchDrop && !a.pendingEquip?.length && !a.useChooser && !a.careSession?.pending &&
    !a.guard && (paused || !a.stwWatch?.blocked) && a.host.teamReady?.();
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
  return stwBagSlot(i.slot) && i.guard && (i.flags & 1) && !i.name.startsWith("*");
}

function stwTeamLines(s) {
  stwSpeechLog(s);
  if (!s.view?.log) return;
  const { filter, log } = s.view;
  log.replaceChildren();
  for (const line of s.lines)
    if (!filter.value || filter.value === line.source) element("div", line.text, log);
}

// #131-1016, 408096..40823B. Translate only the two complete party
// commands. This can pause or resume the already running local hunt only.
function stwEndControl(s) {
  s.control = null;
  if (s.view?.control) s.view.control.checked = false;
  stwTeamNote(s, "队友遇敌指令已关闭。");
}

function stwControlReady(a, s) {
  const p = s.control;
  if (!p) return false;
  const state = a.host.state(), {members, flagged} = stwTeamParty(a);
  const peer = members[p.slot];
  if (a.powered === false || a.key !== s.key || !a.key || a.run !== p.run || a.run?.mode !== "train" ||
      a.serverTask || p.map !== a.mapSequence || state.field?.self !== p.self ||
      members[0]?.id !== p.self.id || peer?.id !== p.id || peer.name !== p.name ||
      flagged.some(x=>x.id === p.id)) {
    stwEndControl(s);
    return false;
  }
  return true;
}

function stwControlMessage(a, s, m) {
  const p = s.control;
  if (!p || m.channel !== "party" || m.fromId !== p.id || m.from !== p.name || !stwControlReady(a,s)) return;
  if (m.text === "[队]FIGHTSTOP" && !a.run.paused) {
    a.pause();
    p.paused = true;
    stwTeamNote(s, p.name + " 请求暂停遇敌");
  } else if (m.text === "[队]FIGHTRUN" && p.paused && a.run.paused) {
    const state = a.host.state();
    if (s.permit || a.settings?.open || a.stwWatch?.blocked || a.careSession?.pending || a.guard ||
        state.battle || state.manual || state.blocked || state.field.locked || state.field.waitingWarp ||
        state.field.follower || state.field.target || !a.host.teamReady?.()) return;
    p.paused = false;
    a.resume(performance.now());
    if (s.control === p) stwTeamNote(s, a.run?.paused ? "仍处于暂停保护。" : p.name + " 请求继续遇敌");
  }
}

export function stwTeamChat(a, m) {
  if (a.teamSession?.control) stwControlMessage(a, a.teamSession, m);
  const s = a.teamSession;
  if (!a.key || s?.key !== a.key || !s.record || !m.text) return;
  const self = a.host.state?.()?.field?.self;
  if (!self) return;
  const source = !m.from ? "系统" : m.fromId === self.id ? "自己" :
    a.host.details?.()?.party?.some(x => x?.id === m.fromId && m.fromId > 0) ? "队友" : "其他";
  s.lines.unshift({ source, color:m.color, text: "【" + source + "】" + (m.from ? m.from + " · " : "") + m.text });
  s.lines.length = Math.min(20, s.lines.length);
  stwTeamLines(s);
}

// Exact text only. Never interpret incoming text as commands, reflect it,
// or disclose a character's location, stats or inventory.
export function stwTeamMail(a, m) {
  const s = a.teamSession, p = s?.permit;
  // #108: the receiver may only release an already selected, finite batch.
  // A request cannot select a different item, quantity, courier or recipient.
  if (p?.type === "parcel" && p.awaitSupply) {
    if (s.key !== a.key || p.card.slot !== m.index || m.petSprite !== -1 ||
        !stwTeamCard(a,p.card) || p.card.guard !== p.cardGuard || p.card.name !== p.name ||
        !stwTeamIdle(a,p.type) || performance.now() >= p.until) return;
    const match = /^请支援(气瓶|智慧果)。可收([1-9][0-9]?)格。$/.exec(m.text);
    if (!match || match[1] !== p.awaitSupply || +match[2] > stwBagSize || +match[2] < p.minFree) return;
    p.awaitSupply = null;
    p.until = performance.now() + p.queue.length * 80000;
    stwTeamNote(s,"已收到指定名片求助，待寄 " + p.queue.length + " 格。");
    return;
  }
  if (!p || s.key !== a.key || p.type !== "reply" || p.card.slot !== m.index ||
      p.name !== p.card.name || p.cardGuard !== p.card.guard ||
      m.petSprite !== -1 || (p.trigger != null && m.text !== p.trigger) || !stwTeamCard(a, p.card) || !stwTeamIdle(a)) return;
  p.received = true;
}

const stwTeamSupply = [
  ["mp", "气瓶", i => i.fieldMPKey || i.battleRecovery === "mp"],
  ["hp", "补血药", i => i.fieldHPKey || i.battleRecovery === "hp"],
  ["fruit", "智慧果", i => /^(智慧之果|聪明的豆子)/.test(i.name)],
];

// STW #107 modes 0/1/2 all dispatch a single attachment by the normal
// PetMail command. A parcel batch snapshots exact slots, never future loot.
function stwParcelItem(i) {
  return stwTeamItem(i) && i.instance && i.id > 0 && i.pile > 0;
}

function stwParcelTick(a, s, p, now) {
  const stop = reason => { stwTeamCancel(s, reason); return false; };
  if (!stwTeamIdle(a, p.type) || p.card.guard !== p.cardGuard || p.card.name !== p.name)
    return stop("场景或收件人变化，已停止后续寄送。");
  const { inventory, pets } = a.host.details();
  if (!inventory?.items || !pets?.pets) return stop("缺少背包或宠物资料，已停止。");
  const pet = pets.pets.find(x => x.slot === p.pet && x.feedGuard === p.token);
  if (!pet || pet.marefia) return stop("信使变化，已停止。");
  const cur = p.queue[0];
  if (p.awaitSupply) return false;
  if (p.pending) {
    if (now - p.pending.at > 75000) return stop("未确认回返，已停止，不会重寄。");
    if (pet.state === "mail") {
      p.pending.away = true;
      return false;
    }
    if (!stwTeamPet(pet, pets)) return stop("信使状态变化，已停止。");
    // A very fast courier may already be back between frames. Require
    // fresh pet and inventory receipts, even when no flight was visible.
    if (inventory.items.some(i => i.instance === cur.instance)) {
      if (p.pending.away || now - p.pending.at >= 8000) return stop("附件仍在背包，已停止，不会重寄。");
      return false;
    }
    if (!p.pending.away && (pet === p.pending.pet || inventory === p.pending.inventory)) return false;
    if (now - p.pending.at < 5000) return false;
    p.pending = null;
    p.queue.shift();
    if (!p.queue.length) return stop("信使已回返，请核实收件结果。");
    stwTeamNote(s, "信使已回返，剩余 " + p.queue.length + " 格。");
    return false;
  }
  const item = inventory.items.find(i => i.slot === cur.slot);
  if (!stwTeamPet(pet, pets) || !item || !stwParcelItem(item) || item.instance !== cur.instance ||
      item.guard !== cur.guard || item.pile !== cur.pile || item.id !== cur.id)
    return stop("信使、附件或数量变化，已停止。");
  const left = inventory.items.reduce((n,i) => n + (stwBagSlot(i.slot) && i.slot !== cur.slot &&
    i.id === cur.id ? i.pile : 0), 0);
  if (!(left >= p.reserve)) return stop("不足保留数量，已停止。");
  const guard = [p.cardGuard, p.token, cur.instance, cur.guard, cur.pile].join(":") + "/" + p.reserve;
  if (!a.host.teamPost(p.card, p.text, pet, item, guard)) return stop("寄送冷却中或资料变化，已停止。");
  p.pending = { at: now, pet, inventory };
  stwTeamNote(s, "已提交 " + item.name + " ×" + item.pile + " 给 " + p.name + "，等待信使回返。");
  return true;
}

export function stwTeamTick(a, now) {
  const s = a.teamSession;
  if (!s || s.key !== a.key) return false;
  if (s.control) stwControlReady(a,s);
  const p = s.permit;
  if (p && (a.powered === false || now >= p.until || a.serverTask ||
      (a.run || a.stwWatch?.blocked) && !stwSupplyPause(a, p.type) || p.run !== a.run ||
      p.type === "parcel" && (a.host.state()?.battle || p.battleAt !== a.stwBattleAt || p.map !== a.mapSequence) ||
      p.self !== a.host.state()?.field?.self || p.card && (!stwTeamCard(a, p.card) || p.name !== p.card.name || p.cardGuard !== p.card.guard))) {
    stwTeamCancel(s, "授权已到期、任务已开始或名片状态变化，请重新确认。");
    return false;
  }
  if (now < s.nextCheck) return false;
  s.nextCheck = now + 500;
  s.view?.inbox?.();
  if (stwRosterTick(a,s)) return true;
  if (s.view?.roster && a.settings?.open && !s.view.page.hidden) {
    const { flagged, members } = stwTeamParty(a);
    const summary = flagged.length ? flagged.map(m => m.name + " · " + m.reason).join("、") :
      members.some(Boolean) ? "当前队长 · " + (members[0]?.name || "—") + "，暂无可移除的名单成员" : "当前未组队";
    if (s.view.roster.textContent !== summary) s.view.roster.textContent = summary;
  }
  if (p?.type === "parcel") return stwParcelTick(a, s, p, now);
  if (!p || !stwTeamIdle(a, p.type)) return false;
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
    if (!inv) return false;
    const stock = inv.reduce((n,i) => n + (stwBagSlot(i.slot) && p.has(i) ? (i.pile || 1) : 0),0);
    if (stock >= p.below) return false;
    if (p.freeSlots) {
      const free = stwBagSize - new Set(inv.filter(i=>stwBagSlot(i.slot)).map(i=>i.slot)).size;
      if (free < p.freeSlots) return false;
      p.text += "可收" + free + "格。";
    }
  } else if (!p.received) return false;
  if (p.after && now < p.after) return false;
  s.permit = null;
  const sent = a.host.teamPost(p.card, p.text);
  if (sent && p.type === "reply" && p.trigger && p.remaining > 1) {
    // Only count subsequent arrivals. Never retry a rejected send or queue a burst.
    s.permit = {...p, remaining:p.remaining-1, received:false, after:now+5000};
    stwTeamNote(s, "已向 " + p.name + " 回复，匹配回复还剩 " + s.permit.remaining + " 次。");
    return true;
  }
  stwTeamNote(s, sent ? "已提交给 " + p.card.name + "，以游戏回执为准。" : "发送冷却中或资料已变化，已取消。");
  return sent;
}

// #142. The party can change while a modeless information window is open.
// #142. Saved names are inert until the current leader explicitly arms a rule.
// Stop on identity or policy changes and never retry an unacknowledged kick.
function stwRosterLists(a) {
  const allow = stwTeamNames(a.policy.team?.allow), deny = stwTeamNames(a.policy.team?.deny);
  const mail = a.policy.team?.includeCards ? (a.host.teamCards?.() ?? []).filter(c=>c?.used && c.name).map(c=>c.name) : [];
  return {allow:[...new Set([...allow,...mail])], deny};
}

function stwRosterTick(a,s) {
  const rule = s.rosterRule;
  if (!rule) return false;
  const members = a.host.details?.()?.party ?? [], self = a.host.state?.()?.field?.self;
  const lists = stwRosterLists(a);
  if (rule.self !== self || members[0]?.id !== self?.id || !a.powered || rule.names !== JSON.stringify(lists) ||
      rule.connection !== a.host.guardConnection?.() || a.serverTask || s.control || s.permit) {
    s.rosterRule = null;
    return false;
  }
  if (rule.pending && members.some(m=>m?.id === rule.pending)) return false;
  rule.pending = null;
  if (!stwTeamIdle(a)) return false;
  for (let slot=1;slot<=4;slot++) {
    const m = members[slot];
    if (!m?.name || m.used === false || !(m.id>0) || m.id === self.id || (m.slot ?? slot)!==slot) continue;
    if (!(rule.deny && lists.deny.includes(m.name)) && !(rule.allow && !lists.allow.includes(m.name))) continue;
    if (!a.host.teamKick(slot,m.id)) { s.rosterRule = null; return false; }
    rule.pending = m.id;
    return true;
  }
  return false;
}

export function stwTeamRows(page,a) {
  const root = element("div","",page,{class:"stw-team-rows"});
  const key=a.key, info=a.info, self=a.host.state?.()?.field?.self, s=stwTeamSession(a);
  const active=()=>!!key && a.key===key && a.info===info && a.infoTab==="队员管理" &&
    page.contains(root) && self===a.host.state?.()?.field?.self;
  const left=stwGroup(root,"允许加入名单"), mid=element("div","",root,{class:"stw-roster-mid"});
  const right=stwGroup(root,"自动踢除名单");
  const include=stwBox(left,"包含邮件名单",!!a.policy.team?.includeCards,"142-1571");
  const lists={}, switches={}, picked=new Map();
  const group=stwGroup(mid,"队员状况");
  const summon=element("button","召集组队",group.firstElementChild,{type:"button"});
  summon.onclick=()=>{ if (a.info===info && a.infoTab==="队员管理" && a.key===key) a.openRecruit(); };
  const rows=element("div","",group,{class:"stw-team-actions"});
  const tools=element("div","",mid,{class:"stw-roster-tools"});
  const before=element("div","",tools), rules=stwGroup(tools,"加入与剔除"), after=element("div","",tools);
  const note=element("output","",rules,{role:"status"});
  let snapshot;
  const save=change=>{
    a.policy.team={...a.policy.team,...change};
    s.rosterRule=null;
    a.savePolicy();
    picked.clear();
    update();
    note.textContent="名单已更新，自动移除已关闭。";
  };
  include.onchange=()=>{ if (active()) save({includeCards:include.checked}); };
  for (const [id,box,buttons,caption,addLabel,delLabel] of [
    ["allow",left,before,"允许加入名单","←添加↓","→删除"],
    ["deny",right,after,"自动踢除名单","↓添加→","删除←"],
  ]) {
    const list=lists[id]=element("select","",box,{size:11,multiple:"","aria-label":caption,"data-stw":id==="allow"?"142-1576":"142-1577"});
    const add=element("button",addLabel,buttons,{type:"button","aria-label":"添加到"+caption});
    const del=element("button",delLabel,buttons,{type:"button","aria-label":"从"+caption+"删除"});
    const on=switches[id]=stwBox(rules,"使用"+caption,false,id==="allow"?"142-1569":"142-1570");
    on.title=id==="allow"?"自动移除不在名单上的队员":"自动移除在名单上的队员";
    add.onclick=()=>{
      if (!active()) return;
      const members=stwTeamParty(a).members, names=[];
      for (const [slot,{name,uid}] of picked) {
        if (members[slot]?.id!==uid || members[slot]?.name!==name || stwTeamNames(name)[0]!==name) {
          note.textContent="队员已变化，请重选。";return update();
        }
        names.push(name);
      }
      if (!names.length) {note.textContent="请先勾选队员。";return;}
      const other=id==="allow"?"deny":"allow";
      const next=[...new Set([...stwTeamNames(a.policy.team?.[id]),...names])];
      if (next.length>40) {note.textContent="每份名单最多 40 人。";return;}
      save({[id]:next.join("\n"),[other]:stwTeamNames(a.policy.team?.[other]).filter(n=>!names.includes(n)).join("\n")});
    };
    del.onclick=()=>{
      if (!active()) return;
      const remove=new Set(Array.from(list.options ?? list.children).filter(o=>o.selected && !o.disabled).map(o=>o.value));
      if (remove.size) save({[id]:stwTeamNames(a.policy.team?.[id]).filter(n=>!remove.has(n)).join("\n")});
    };
    on.onchange=()=>{
      if (!active()) return;
      const lists=stwRosterLists(a), names=JSON.stringify(lists), connection=a.host.guardConnection?.();
      const valid=()=>active() && a.powered && !s.permit && !s.control && stwTeamIdle(a) && self?.id>0 &&
        stwTeamParty(a).members[0]?.id===self.id && connection===a.host.guardConnection?.() &&
        names===JSON.stringify(stwRosterLists(a));
      if (on.checked && (!lists[id].length || !valid())) {
        note.textContent="请由空闲队长设置非空名单。";
      } else if (!on.checked || confirm(on.title+"？本次组队生效，名单变更后关闭。") && valid()) {
        const rule={...s.rosterRule,[id]:on.checked,names,self,connection};
        s.rosterRule=rule.allow || rule.deny ? rule : null;
        note.textContent=s.rosterRule?"自动移除生效中":"自动移除已关闭";
      }
      update();
    };
  }
  const update=()=>{
    if (!active()) return;
    const {members}=stwTeamParty(a), roster=stwRosterLists(a);
    for (const id of ["allow","deny"]) switches[id].checked=!!s.rosterRule?.[id];
    if (!s.rosterRule && note.textContent==="自动移除生效中") note.textContent="自动移除已关闭";
    const stamp=JSON.stringify([members.map(m=>m && [m.id,m.name,m.level,m.hp,m.maxHp,m.mp,m.maxMp]),roster,a.policy.team]);
    if (snapshot===stamp) return;
    snapshot=stamp;
    for (const id of ["allow","deny"]) {
      const list=lists[id], saved=stwTeamNames(a.policy.team?.[id]);
      list.replaceChildren();
      for (const name of roster[id]) element("option",name,list,{value:name}).disabled=!saved.includes(name);
    }
    rows.replaceChildren();
    for (let slot=0;slot<5;slot++) {
      const m=members[slot], uid=m?.id, name=m?.name;
      const row=element("div","",rows);
      const kick=element("button","踢",row,{type:"button","aria-label":"移出队员 "+name});
      const text=m ? [name,m.level && "Lv."+m.level,m.maxHp && "HP "+(m.hp||0)+"/"+m.maxHp,m.maxMp && "MP "+(m.mp||0)+"/"+m.maxMp].filter(Boolean).join("  ") : "----";
      const box=stwBox(row,text,false,"142-"+(1578+slot));
      box.setAttribute("aria-label","队员 "+(slot+1)+" "+(name || "空位"));
      box.disabled=!name || !(uid>0) || uid===self?.id;
      if (picked.get(slot)?.uid!==uid || picked.get(slot)?.name!==name) picked.delete(slot);
      box.checked=picked.has(slot);
      box.onchange=()=>{
        if (!active() || !rows.contains(row) || box.disabled) return;
        if (box.checked) picked.set(slot,{uid,name}); else picked.delete(slot);
      };
      kick.hidden=kick.disabled=box.disabled || !slot || self?.id!==members[0]?.id;
      const ready=()=>{
        const live=stwTeamParty(a).members;
        return active() && rows.contains(row) && stwTeamIdle(a) && live[0]?.id===self?.id &&
          live[slot]?.id===uid && live[slot]?.name===name;
      };
      kick.onclick=()=>{
        if (kick.disabled || !ready() || !confirm("将「"+name+"」移出队伍？") || !ready()) return;
        kick.disabled=!!a.host.teamKick(slot,uid);
        note.textContent=kick.disabled?"已请求移出 "+name:"请重新选择。";
      };
    }
  };
  update();
  return update;
}

// #144. MailWindow owns the history, unread lamp and local persistence.
// Never infer a recipient from a name or automatically send on selection.
function stwInbox(root, a, current, tell) {
  const address = stwGroup(root,"人物名片");
  element("div","名字　　　　　等级　转生　DP",address);
  const contacts = element("select","",address,{size:12,"aria-label":"选择人物名片","data-stw":"144-1013"});
  const right = element("div","",root,{class:"stw-inbox-right"});
  const box = stwGroup(right,"来信显示");
  const erase = element("button","删除此信",box.firstElementChild,{type:"button","data-stw":"144-1167"});
  const content = element("div","",box,{class:"stw-letter",tabindex:"0","data-stw":"144-1208"});
  const actions = element("div","",right,{class:"stw-letters"});
  const target = element("output","",actions,{"aria-label":"在线收件人"});
  const answer = element("button","回复此信",actions,{type:"button","data-stw":"144-1166"});
  const count = element("span","0/0",actions);
  const history = element("select","",actions,{"aria-label":"收到的信"});
  const editor = stwGroup(right,"回信编辑");
  const text = element("input","",editor,{"aria-label":"信件正文",maxlength:70,autocomplete:"off",list:"stw-replies"});
  text.value = "";
  const presets = element("datalist","",editor,{id:"stw-replies"});
  for (const line of a.teamSession.templates ?? []) element("option","",presets,{value:line});
  const send = element("button","寄出",editor,{type:"button","data-stw":"144-1209"});
  let cards = [], card, messages = [], letter;
  const existing = () => current() && card && letter && a.host.teamInbox?.(card)?.includes(letter);
  const refresh = () => {
    if (!current()) return;
    const entries = (a.host.teamCards?.() ?? []).filter(c => c?.used && c.name);
    if (!contacts.children.length || cards.length !== entries.length || cards.some((c,i) => c !== entries[i])) {
      cards = entries;
      if (!cards.includes(card)) card = null;
      contacts.replaceChildren();
      element("option","请选择名片",contacts,{value:""});
      cards.forEach((c,i) => element("option",c.name + " · Lv." + (c.level ?? 0) + " · " +
        (c.trans ?? 0) + "转 · DP " + (c.dp ?? 0) + (c.online ? "" : " · 离线"),contacts,{value:String(i)}));
      contacts.value = card ? String(cards.indexOf(card)) : "";
    }
    const next = card && a.host.teamInbox?.(card) || [];
    if (messages.length !== next.length || messages.some((m,i) => m !== next[i]) || !history.children.length) {
      messages = next;
      history.replaceChildren();
      element("option",messages.length ? "选择来信 · 最新在前" : "暂无来信",history,{value:""});
      messages.forEach((m,i) => element("option",(m.unread ? "● " : "") + (m.date || "") + " " +
        String(m.text || "").slice(0,16),history,{value:String(i)}));
    }
    if (!messages.includes(letter)) letter = null;
    const online = stwTeamCard(a,card);
    target.textContent = online ? card.name : card ? "对方离线" : "没有选择对象";
    count.textContent = (letter ? messages.indexOf(letter)+1 : 0) + "/" + messages.length;
    send.disabled = !online;
    history.disabled = !messages.length;
    const selected = letter ? String(messages.indexOf(letter)) : "";
    if (history.value !== selected) history.value = selected;
    const display = letter ? (letter.pet ? "宠物邮件 · " + letter.pet.name + "\n" : "") + letter.text :
      card ? (messages.length ? "请选一封来信" : "暂无来信") : "请选择名片";
    if (content.textContent !== display) content.textContent = display;
    erase.disabled = !letter;
    answer.disabled = !letter || !stwTeamCard(a,card);
  };
  contacts.onchange = () => {
    if (!current()) return;
    const next=cards[contacts.value];
    if (next !== card && text.value.trim() && !confirm("切换名片并清空草稿？")) {
      contacts.value=card ? String(cards.indexOf(card)) : ""; return;
    }
    if (next !== card) text.value="";
    card=next; letter=null; refresh();
  };
  send.onclick=()=>{
    const to=card, message=text.value.trim(), guard=to?.guard, name=to?.name;
    const ready=()=>current() && card===to && to?.guard===guard && to?.name===name && stwTeamCard(a,to) &&
      !a.teamSession.permit && stwTeamIdle(a) && message===text.value.trim();
    if (!stwTeamText(message)) return tell("请填写 1 至 70 字的单行正文。");
    if (!ready()) return tell("请在空闲地图重新选择在线名片。");
    if (!confirm("寄给 "+name+"\n"+message)) return;
    if (!ready() || !a.host.teamPost(to,message)) return tell("名片已变化或正在冷却，未寄出。");
    text.value="";
    tell("已提交，请查看游戏回执。");
  };
  history.onchange = () => {
    if (!current()) return;
    const selected = messages[history.value];
    letter = null;
    if (selected && a.host.teamInbox?.(card,selected,"read")) {
      letter = selected;
      messages = [];
    } else if (selected) tell("名片或来信已变更，或游戏信箱正在使用。");
    refresh();
  };
  answer.onclick = () => {
    if (!existing() || !stwTeamCard(a,card)) return refresh();
    text.focus?.();
  };
  erase.onclick = () => {
    if (!existing() || !confirm("从本机删除「" + card.name + "」的这封来信？") || !existing()) return;
    if (!a.host.teamInbox(card,letter,"delete")) return tell("未删除，请关闭游戏信箱并重新选择。");
    letter = null;
    refresh();
    tell("已删除本机的该封来信。");
  };
  refresh();
  return refresh;
}

export function renderStwTeam(page, a, tab = "") {
  page.replaceChildren();
  const s = stwTeamSession(a), root = element("div", "", page, { class: "sa-assist-page stw-mail" });
  const self = a.host.state?.()?.field?.self;
  const category = tab === "邮寄宠物" ? "parcel" : tab === "自动送气" ? "supply" : "";
  const current = () => a.teamSession === s && s.key === a.key && !!a.key &&
    self === a.host.state?.()?.field?.self && !page.hidden && page.contains(root) &&
    (category ? a.settings?.open && a.settingsPage === category : tab ? a.info?.body === page && a.infoTab === tab : a.settings?.open);
  const note = element("output", tab === "名片来信" ? "" : s.note || "自动操作默认关闭，每次只授权一项。", root, { role: "status" });
  const tell = text => stwTeamNote(s, text);
  if (tab === "名片来信") {
    s.view = {page,root,note,inbox:stwInbox(root,a,current,tell)};
    return;
  }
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
  const ask = (text, type) => {
    if (!stwTeamIdle(a, type)) { tell("请在空闲地图操作，先结束任务、巡逻和交易。"); return false; }
    return confirm(text) && current() && stwTeamIdle(a, type);
  };
  function arm(p, message, seconds) {
    if (s.permit || s.control) return tell("另有一次授权，请先取消。");
    const limit = p.remaining > 1 ? "，最多 " + p.remaining + " 次。" : "，只执行一次。";
    const name = p.card?.name, cardGuard = p.card?.guard;
    if (!ask(message + "\n有效期 " + seconds + " 秒" + limit, p.type)) return;
    if (p.card && (!stwTeamCard(a, p.card) || name !== p.card.name || cardGuard !== p.card.guard)) return tell("请重新选择在线名片。");
    s.permit = { ...p, name: p.card ? name : p.name, cardGuard, self, run: a.run, until: performance.now() + seconds * 1000 };
    tell("等待中 · " + message);
  }
  button(root, "取消本次授权", () => {
    if (s.control) stwEndControl(s);
    stwTeamCancel(s, "已取消");
  });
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
  element("small", "名单每行一个全名，最多 40 人。拒绝优先，允许名单为空时不限制。队员管理可为本次组队单独开启自动移除。", team);
  const roster = element("output", "", team);
  const peers = stwTeamParty(a).members.flatMap((m,slot) =>
    slot && m?.id > 0 && m.id !== self?.id ? [{slot,id:m.id,name:m.name}] : []);
  const source = stwSelect(team, "遇敌指令来源", s.control?.slot ?? "",
    [["","选择本队成员"], ...peers.map(m=>[m.slot,m.name])], "team-source");
  const control = stwBox(team, "启用队友战斗控制命令", !!s.control, "131-1016");
  element("small", "仅队长本次练级。指定成员在队伍频道发送 FIGHTSTOP 暂停，FIGHTRUN 继续。不能启动任务或解除手动暂停。", team);
  source.onchange = () => { if (current() && s.control) stwEndControl(s); };
  control.onchange = () => {
    if (!current()) return;
    if (!control.checked) return stwEndControl(s);
    const peer = peers.find(x=>String(x.slot)===source.value);
    const {members,flagged} = stwTeamParty(a);
    if (!peer || !(self?.id > 0) || members[0]?.id !== self.id || members[peer.slot]?.id !== peer.id ||
        members[peer.slot]?.name !== peer.name || flagged.some(x=>x.id===peer.id) || s.permit ||
        a.run?.mode !== "train" || a.run.paused || a.serverTask) {
      control.checked = false;
      return tell("请在队长练级期间选择当前队内允许的成员。");
    }
    if (!confirm("允许「" + peer.name + "」暂停并恢复本次练级遇敌？离队、换图或结束练级后失效。")) {
      control.checked = false;
      return;
    }
    s.control = {...peer,self,run:a.run,map:a.mapSequence,paused:false};
    tell("本次练级听取「" + peer.name + "」的遇敌指令。");
  };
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

  const address = stwGroup(root,tab === "自动回信" ? "自动回信" : tab ? "名片与补给" : "收件人和信使");
  const mail = tab ? address : stwGroup(root, "名片与补给");
  const cards = stwSelect(address, "在线收件人", "", [], "team-recipient");
  if (category === "supply") {
    // Select one exact online card. Keep the list visible above the request and delivery rules.
    cards.setAttribute("size","4");
    cards.parentElement.setAttribute("class","stw-address-list");
    root.insertBefore?.(cards.parentElement,address);
  }
  const body = input(address, "信件正文");
  const courier = stwSelect(address, "休息中的信使", "", [], "team-courier");
  const attachment = stwSelect(mail, "随信道具", "", [], "team-item");
  // #107. PickUp takes a direction, not an object ID. World.PickUp also
  // tries the tile underfoot, so never send with an ambiguous fallback.
  if (!tab || category === "parcel") {
    const shortcuts = element("details","",mail);
    if (category === "parcel") {
      shortcuts.open = true;
      courier.setAttribute("size","6");
      courier.parentElement.setAttribute("class","stw-couriers");
      mail.insertBefore?.(courier.parentElement,cards.parentElement);
    }
    element("summary","身边拾取与询问",shortcuts);
    const nearby = row(shortcuts);
    function findGround(kind) {
      const f = a.host.state()?.field, me=f?.self, d=a.host.details?.();
      if (!me || !f.actors || !d?.pets?.pets || !d.inventory?.items) return;
      const ground=[...f.actors.values()].filter(o=>["item","gold","pet"].includes(o.kind) &&
        Math.abs(me.x-o.x)<=1 && Math.abs(me.y-o.y)<=1);
      const target=ground.filter(o=>o.kind===kind);
      if (target.length!==1) return;
      const o=target[0];
      if (ground.some(v=>v!==o && (v.x===o.x && v.y===o.y || v.x===me.x && v.y===me.y))) return;
      if (kind==="pet" ? d.pets.pets.length>=5 : stwCareBag(d.inventory.items).length>=45) return;
      return o;
    }
    for (const [kind,label] of [["item","捡身边物品"],["pet","捡身边宠物"]]) {
      button(nearby,label,()=>{
        if (s.permit || a.host.workshopBusy?.()) return tell("请先结束寄送或合成。");
        const target=findGround(kind);
        if (!target) return tell("请留空位，确认身边只有一个明确目标，脚下没有其他掉落。");
        const {x,y,name}=target;
        if (!ask(label+"「"+name+"」("+x+","+y+")？")) return;
        if (findGround(kind)!==target || target.x!==x || target.y!==y || target.name!==name ||
            !a.host.pickGround?.(target)) return tell("目标或状态已变化，未拾取。");
        tell("已请求拾取，请核对背包与宠物。");
      });
    }
    const questions=row(shortcuts);
    for (const [topic,text] of [["询问","背包还有几个空位？"],["买水","请帮我买水。"],
        ["买气","请帮我买气瓶。"],["买智慧果","请帮我买智慧果。"]]) {
      button(questions,topic,()=>{
        if (body.value && body.value!==text && !confirm("替换当前信件草稿？")) return;
        if (!current()) return;
        body.value=text;
        tell("仅填入信件草稿，请核对收件人和附件。");
      });
    }
    element("small","询问与代购只填写草稿。拾取只操作脚下或相邻一格。",shortcuts);
  }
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
    choices(cards, "请选择在线名片", cardList, c => c.name + " Lv." + (c.level ?? 0) + (category === "supply" ? "　转生 " + (c.trans ?? 0) : ""));
    choices(courier, category === "supply" ? "请选择休息宠" : "普通信件", petList, p => (p.slot + 1) + " · " + (p.freeName || p.name));
    choices(attachment, "无附件", items, i => (i.slot - 8) + " · " + i.name + " ×" + (i.pile || 1));
  }
  refresh();
  if (!category && tab !== "自动回信") element("small",
    "寄送物资须选择休息宠和一格可寄物品，整格寄出。单封寄送需要确认。批量寄送在战斗设置的队伍邮件页。", mail);
  const send = row(address);
  button(send, "刷新名片和背包", () => { edit(); refresh(); updateSlots(); });
  if (category !== "supply" && tab !== "自动回信") button(mail, "预览并寄送", () => {
    if (s.permit) return tell("已有授权，请先取消。");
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
    updateSlots();
    tell("已向 " + card.name + " 提交寄送，请查看游戏回执。");
  });
  const parcel = stwGroup(root, "批量寄送 · 本次登录");
  const gas = category === "supply";
  const mode = stwSelect(parcel, "寄送范围", gas ? "3" : "0", [
    ...(gas ? [] : [["0","送选定道具"], ["1","送水送气"]]), ["2","送智慧果"], ["3","只送气瓶"],
  ], "107-1433");
  const reserve = stwNumber(parcel, "每种保留件数", 0, 9999);
  const cap = stwNumber(parcel, "最多寄出格数", 1, stwBagSize);
  const slots = element("div", "", parcel, { class: "sa-assist-checks stw-batch-items" });
  const summary = element("output","",parcel);
  let marked = [];
  function describeBatch() {
    const chosen = marked.filter(([,el]) => el.checked).slice(0,Math.max(0,Number(cap.value)));
    const count = chosen.reduce((n,[i]) => n+i.pile,0);
    summary.textContent = "本批 " + chosen.length + " 格，共 " + count + " 件";
  }
  function updateSlots() {
    slots.replaceChildren();
    const matches = i => mode.value === "1" && (stwTeamSupply[0][2](i) || stwTeamSupply[1][2](i)) ||
      mode.value === "2" && stwTeamSupply[2][2](i) || mode.value === "3" && stwTeamSupply[0][2](i);
    marked = items.filter(i => stwParcelItem(i) && (mode.value === "0" || matches(i))).sort((a,b) => a.slot - b.slot).map(i => {
      const checked = matches(i);
      return [i, stwBox(slots, (i.slot - 8) + " · " + i.name + " ×" + i.pile, !!checked, "107-" + (1444 + i.slot))];
    });
    describeBatch();
  }
  // Authorization covers one immutable selection, not edits made later.
  const edit = () => {
    if (current() && (s.permit?.type === "parcel" || s.permit?.type === "request")) stwTeamCancel(s, "选择已变化，已停止后续寄送。");
  };
  for (const el of [cards, courier, body, reserve, cap, slots]) el.onchange = () => { edit(); describeBatch(); };
  mode.onchange = () => { edit(); updateSlots(); };
  updateSlots();
  element("small", "选择在线名片和休息宠。按格号整格寄出，开始后不再确认。收件时满包可能掉落。", parcel);
  const minFree = category === "supply" ? stwNumber(parcel,"对方空位至少",1,stwBagSize) : null;
  if (minFree) minFree.onchange = edit;
  const startParcel = wait => {
    if (s.permit || s.control) return tell("已有授权，请先取消或等信使回返。");
    const card = cardList[cards.value], pet = petList[courier.value], d = a.host.details();
    const keep = Number(reserve.value), max = Number(cap.value);
    const text = body.value.trim() || "补给";
    if (!stwTeamIdle(a, "parcel") || !stwTeamCard(a, card) || !card.guard || !pet || pet.marefia ||
        !d.pets?.pets?.includes(pet) || !stwTeamPet(pet, d.pets))
      return tell("请在空闲地图或暂停练级后选择在线名片和休息信使。");
    if (!stwTeamText(text) || !reserve.value || !Number.isInteger(keep) || keep < 0 || keep > 9999 ||
        !Number.isInteger(max) || max < 1 || max > stwBagSize) return tell("请核对正文、保留件数和寄送上限。");
    const queue = marked.filter(([,el]) => el.checked).slice(0,max).map(([it]) => it);
    if (!queue.length || queue.some(i => !d.inventory?.items?.includes(i) || !stwParcelItem(i)))
      return tell("请刷新并勾选当前可寄的附件。");
    const awaitSupply = wait && (mode.value === "3" ? "气瓶" : mode.value === "2" ? "智慧果" : "");
    const required = Math.max(queue.length,Number(minFree?.value ?? 1));
    if (wait) {
      const kind = stwTeamSupply.find(([,label]) => label === awaitSupply);
      if (!kind || !minFree.value || !Number.isInteger(+minFree.value) || +minFree.value < 1 ||
          required > stwBagSize || queue.some(i=>!kind[2](i))) return tell("请核对寄送种类、件数和空位。");
    }
    s.permit = { type:"parcel", card, self, awaitSupply, minFree:required, run:a.run, cardGuard:card.guard, name:card.name,
      battleAt:a.stwBattleAt, map:a.mapSequence,
      text, token:pet.feedGuard, pet:pet.slot, reserve:keep, queue:queue.map(i => ({...i})),
      until:performance.now() + (wait ? 300000 : queue.length * 80000) };
    if (wait) return tell("5 分钟内仅响应 " + card.name + " 的一次" + awaitSupply + "求助，需报至少 " + required + " 格空位。");
    tell("待寄 " + queue.length + " 格给 " + card.name + "，关闭设置后仍会寄送。");
  };
  if (minFree) button(parcel,"等待指定名片求助一次",()=>startParcel(true));
  const parcelActions = row(parcel);
  button(parcelActions,"开始自动寄送",()=>startParcel(false));
  button(parcelActions, "停止后续寄送", () => {
    if (s.permit?.type === "parcel") stwTeamCancel(s, "已停止后续寄送，已发出的邮件无法撤销。");
  });
  const supply = stwSelect(mail, "缺少时求助", "mp", stwTeamSupply.map(([k, title]) => [k, title]), "team-supply");
  const threshold = stwNumber(mail, "库存少于（件）", 1, 9999);
  const capacity = category === "supply" ? stwNumber(mail,"求助时空位至少",1,stwBagSize) : null;
  const demand = row(mail);
  button(demand, "缺货时求助一次", () => {
    const card = cardList[cards.value], below = Number(threshold.value);
    if (!stwTeamCard(a, card)) return tell("请重新选择在线名片。");
    if (!Number.isInteger(below) || below < 1 || below > 9999) return tell("库存下限应为 1 至 9999 件。");
    const entry = stwTeamSupply.find(([k]) => k === supply.value);
    if (!entry) return;
    const [, label, has] = entry;
    const text = "请支援" + label + "。";
    arm({ type:"request", card, has, below, text }, "背包" + label + "少于 " + below + " 件时寄给 " + card.name + "「" + text + "」", 300);
  });
  if (capacity) {
    const cancelRequest = () => {
      if (current() && s.permit?.type === "request") stwTeamCancel(s,"条件有变化，已取消求助。");
    };
    threshold.onchange = capacity.onchange = supply.onchange = cancelRequest;
    button(demand,"主动请求并报空位",()=>{
      const card=cardList[cards.value], below=Number(threshold.value), freeSlots=Number(capacity.value);
      const entry=stwTeamSupply.find(([k])=>k === supply.value && k !== "hp");
      if (!entry || !stwTeamCard(a,card) || !card.guard || !Number.isInteger(below) || below<1 || below>9999 ||
          !Number.isInteger(freeSlots) || freeSlots<1 || freeSlots>stwBagSize)
        return tell("请选在线名片、气瓶或智慧果，核对库存和空位。");
      const [,label,has]=entry;
      arm({type:"request",card,has,below,freeSlots,text:"请支援"+label+"。"},
        label+"少于 "+below+" 件且至少 "+freeSlots+" 空位时，向 "+card.name+" 求助并告知背包空位数",300);
    });
    element("small","双方各授权一次。按来信所报空位判断，收件前请保留空位。普通求助不报空位。",address);
  }
  // #153: choose a default reply without treating incoming text as a
  // command. Reuse the same card identity, expiry and one-shot permit.
  const replies = stwGroup(mail, "来信自动回复");
  const pick = stwSelect(replies, "默认回信", "", [], "153-reply");
  const rows = (s.templates ?? []).slice();
  choices(pick,"选择回复",rows,x => x);
  if (rows.includes(s.defaultReply)) pick.value = String(rows.indexOf(s.defaultReply));
  else if (rows.length) pick.value = "0";
  pick.onchange = () => {
    if (!current()) return;
    s.defaultReply = rows[pick.value] ?? "";
    stwSaveSpeech(a);
  };
  button(replies,"编辑回信模板",() => {
    a.settingsPage = "speech";
    if (tab) a.openSettings();
    else a.selectSettingsPage("speech");
  });
  button(replies, "下一封普通信回复一次", () => {
    const card = cardList[cards.value], text = rows[pick.value];
    if (!stwTeamCard(a, card)) return tell("先选择在线收件人。");
    if (!stwTeamText(text) || text === "约见" || courier.value || attachment.value)
      return tell("请选择 1 至 70 字的普通文字回复，不能附带物品或约见。");
    arm({type:"reply",card,text}, "收到 " + card.name + " 的下一封普通信时回复「" + text + "」", 300);
  });
  const trigger = input(mail, "来信完全匹配", "补给吗");
  const repeat = stwNumber(mail,"匹配回复上限",1,10);
  const auto = row(mail);
  const matchReply = remaining => {
    if (!Number.isInteger(remaining) || remaining < 1 || remaining > 10) return tell("请填写 1 至 10 次。");
    const card = cardList[cards.value], text = body.value.trim(), match = trigger.value.trim();
    if (!stwTeamCard(a, card)) return tell("请重新选择在线名片。");
    if (!stwTeamText(match) || !stwTeamText(text) || match === text || text === "约见" || courier.value || attachment.value)
      return tell("填入不同的来信和回复正文。自动回复不带附件，不触发约见。");
    arm({ type: "reply", card, text, trigger: match, remaining }, "收到 " + card.name + " 的普通来信「" + match + "」时回复「" + text + "」", 300);
  };
  const replyAction = element("button", "自动回信一次", auto, {type:"button"});
  repeat.oninput = () => { replyAction.textContent = Number(repeat.value) > 1 ? "按上限回复" : "自动回信一次"; };
  replyAction.onclick = () => { if (current()) matchReply(Number(repeat.value)); };
  if (!category) element("small", "授权仅限本次登录。暂停本地练级时也能求助和寄物，恢复练级或名片变化会取消。战斗中收到的信件不触发回复。自动回信和求助只发文字，来信不会触发寄物。", mail);

  const chat = stwGroup(root, "对话分类");
  const record = stwBox(chat, "本次登录显示最近 20 条", s.record, "team-chat");
  const filter = stwSelect(chat, "显示来源", "", [["", "全部"], ...["系统", "自己", "队友", "其他"].map(v => [v, v])], "team-filter");
  const log = element("div", "", chat, { class: "sa-assist-page" });
  // #136 and #129 share the same card checks, one-shot permit and receipts.
  if (tab) {
    team.remove();
    chat.remove();
    if (tab === "自动回信") {
      supply.parentElement.remove();
      threshold.parentElement.remove();
      demand.remove();
      send.remove();
      courier.parentElement.remove();
      attachment.parentElement.remove();
      parcel.remove();
    } else {
      replies.remove();
      auto.remove();
      trigger.parentElement.remove();
      repeat.parentElement.remove();
      if (category === "parcel") {
        address.firstElementChild.textContent = "选择邮寄对象和信使";
        parcel.firstElementChild.textContent = "道具栏 · 全部 45 格";
        supply.parentElement.remove();
        threshold.parentElement.remove();
        demand.remove();
      }
      if (gas) {
        parcel.firstElementChild.textContent = "自动送气 · 本次登录";
        attachment.parentElement.remove();
      }
    }
  }
  const show = !tab && stwSections(root,[["队伍",team],["名片补给",address,mail],["批量寄送",address,parcel],["对话",chat]]);
  s.view = { page, root, note, roster, log, filter, control, showMail:show ? () => show(1) : null };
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
