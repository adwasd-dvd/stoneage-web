// STW 1.13 #184 / #185. Only the public place and phrase tables are shared.
// A character's bookmarks and draft stay on this device.
async function stwPublicData(path) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 8000);
  try {
    const res = await fetch(path, { mode:"same-origin", credentials:"omit", redirect:"error", signal:controller.signal });
    if (!res.ok) throw new Error("STW data unavailable");
    return await res.json();
  } finally { clearTimeout(timer); }
}

// #154 and #185 are tree controls. The nodes contain only inert labels.
// Use native disclosure buttons so touch and keyboard follow the same path.
function stwTree(root, records, select, expand = false, preferred = null) {
  root.replaceChildren();
  const groups = new Map();
  const parents = new Set(records.flatMap(r=>r.path.slice(1).map((_,i)=>JSON.stringify(r.path.slice(0,i+1)))));
  let first, active;
  for (const row of records) {
    let parent = root;
    const chain = [];
    const folder = parents.has(JSON.stringify(row.path));
    for (const part of folder ? row.path : row.path.slice(0,-1)) {
      chain.push(part);
      const id = JSON.stringify(chain);
      if (!groups.has(id)) {
        const branch = element("details","",parent);
        element("summary",part,branch);
        branch.open = expand || !first;
        groups.set(id, branch);
      }
      parent = groups.get(id);
    }
    const leaf = element("button",folder ? "本页说明" : row.path.at(-1),parent,{type:"button",title:row.title,"aria-pressed":"false"});
    leaf.onclick = () => {
      active?.setAttribute("aria-pressed","false");
      active = leaf;
      leaf.setAttribute("aria-pressed","true");
      select(row);
    };
    if (preferred && row.path === preferred) {
      first = leaf;
      for (let n = parent; n && n !== root; n = n.parentNode) n.open = true;
    }
    first ??= leaf;
  }
  root.scrollTop = 0;
  return first;
}

function stwPhrasePicker(assist, parent, insert, talk) {
  const search = element("input","",parent,{type:"search",placeholder:"查找短语", "aria-label":"搜索短语"});
  const tree = element("div","",parent,{class:"stw-tree","aria-label":"任务短语","data-stw":"185-1526"});
  const color = element("select","",element("label","说话颜色",talk),{
    "data-stw":"185-1194", title:"填入游戏聊天栏时同步游戏的说话颜色",
  });
  element("option","沿用游戏",color,{value:""});
  stwColors.forEach((name,i) => element("option",name,color,{value:i}));
  const refresh = () => {
    const query = search.value.trim().toLowerCase();
    const original = assist.stwPlaces?.phrases ?? [];
    const common = ["你好！","组队吗？","稍等一下","准备好了","出发吧！","谢谢！"].map(t=>[t,t]);
    const source = [...original,...(assist.teamSession?.phrases ?? [])];
    const records = source.concat(common).map(([name,text],i) => {
      const group = i >= source.length ? "常用短语" : i >= original.length ? "我的短语" :
        name.match(/^(jot[ab]|sot[cd])/i)?.[1].toUpperCase() || "任务口令";
      return {path:[group,name === text ? text : name+" · "+text],title:text,text};
    }).filter(row=>row.path.join(" ").toLowerCase().includes(query));
    stwTree(tree,records,row=>insert(row.text),!!query);
    if (!records.length) element("small","没有匹配的短语",tree);
  };
  search.oninput = refresh;
  search.onkeydown = event => {
    if (event.key === "Enter" && !event.isComposing) event.preventDefault();
  };
  color.onchange = () => assist.teamSession?.speech?.view?.sync();
  assist.phrasePicker = { color, refresh, reset() { search.value = color.value = ""; refresh(); } };
  refresh();
}

function stwLoadPlaces(a) {
  if (a.stwPlaces || a.stwLoading || !document.defaultView?.fetch) return;
  a.stwLoading = true;
  stwPublicData("/dist/stw_places.json").then(data => {
    a.stwPlaces = data;
    a.refreshBookmarks(a.bookmarkList.value);
    a.phrasePicker.refresh();
  }).catch(() => {
    a.bookmarkNote.textContent = a.chatHint.textContent = "原版资料暂不可用，重开页签可重试。";
  }).finally(() => { a.stwLoading = false; });
}

function stwPlaceOptions(a, floor, list) {
  const query = a.placeSearch.value.trim().toLowerCase();
  const groups = new Map();
  a.visiblePlaces = new Map();
  for (const [i,[map,x,y,label]] of (a.stwPlaces?.places ?? []).entries()) {
    if (query ? !(map + " " + label).toLowerCase().includes(query) : map !== floor) continue;
    if (!groups.has(map)) groups.set(map,element("optgroup","",list,{label:"原版地图 " + map}));
    const id = "stw:" + i;
    a.visiblePlaces.set(id,{floor:map,x,y,label});
    element("option",label + " (" + x + "," + y + ")",groups.get(map),{value:id});
  }
}

// #141 shows the client's current command, separate from the replay queue.
// The slot numbers are the server's absolute 0..19, including empty slots.
export function stwBattleBoard(battle) {
  const rows = Array.from({length:20},(_,slot) => {
    const unit = battle?.fighters?.get(slot);
    const f = unit?.f;
    if (!f || unit.gone || unit.hidden) return "—";
    const hp = (value,max) => (value ?? 0) + "/" + (max ?? "？");
    const ride = f.rideName && (unit.rideHp ?? f.rideHp) > 0 ?
      " [骑]" + f.rideName + (f.rideLevel ? " Lv." + f.rideLevel : "") + " " + hp(unit.rideHp ?? f.rideHp,f.rideMaxHp) : "";
    return f.name + " Lv." + f.level + "  " + hp(unit.hp ?? f.hp,f.maxHp) + ride;
  });
  // onTurn increments turns before presenting the results. Keep the
  // choice for that round during playback, then clear it at the next menu.
  const showingResult = battle?.menuAt === 0 && battle.turns > 0 && battle.sent;
  const turn = battle ? (battle.turns ?? 0) + (showingResult ? 0 : 1) : 0;
  const hint = !battle ? "等待进入战斗" : battle.watch ? "观战中" :
    battle.stwChoice?.turn === turn ? battle.stwChoice.text :
    showingResult ? "回合结算中" : battle.sent ? "本机已选行动" : "等待本回合行动";
  return { rows, turn, hint };
}

function stwBoardView(body) {
  const header = element("div","",body,{class:"stw-board-head"});
  const round = element("strong","",header,{"data-stw":"141-1404"});
  const sides = element("div","",body,{class:"stw-board"});
  const rows = [], marks = [];
  // Original row order by control Y in dialog #141. Pet slots sit
  // immediately before/after their respective owners on opposite sides.
  for (const slots of [[14,19,12,17,10,15,11,16,13,18],[9,4,7,2,5,0,6,1,8,3]]) {
    const side = stwGroup(sides,slots[0]>=10 ? "上方队员" : "下方队员");
    for (const slot of slots) {
      const row = element("div","",side);
      marks[slot] = element("b","",row,{"data-stw":"141-"+(1384+slot)});
      rows[slot] = element("span","",row,{"data-stw":"141-"+(1173+slot)});
    }
  }
  const hint = element("output","",body,{"data-stw":"141-1405",role:"status"});
  const set = (el,v) => { if (el.textContent !== v) el.textContent = v; };
  return ({battle}) => {
    const board = stwBattleBoard(battle);
    set(round,board.turn ? "第" + board.turn + "回合" : "");
    set(hint,"战斗提示：" + (battle ? board.hint : ""));
    board.rows.forEach((text,i) => {
      // The web protocol has no BA endBit. Do not infer ally readiness.
      set(marks[i],!battle?.watch && battle?.me === i && text !== "—" ? "我" : "");
      set(rows[i],text === "—" ? "" : "[" + i + "] " + text);
      rows[i].title = rows[i].textContent;
    });
  };
}

// #153 stores text only. Editing a template never sends or arms a reply.
// Explicitly saved templates only. Never persist sent text, received mail,
// chat history, permits or an active automatic speech job.
function stwLoadSpeech(a) {
  const s = a.teamSession;
  if (!a.key || s?.key !== a.key) return;
  try {
    const data = JSON.parse(localStorage.getItem(a.key + ".stw.words"));
    if (Array.isArray(data?.phrases)) s.phrases = data.phrases.filter(p=>Array.isArray(p) && p.length===2 &&
      p.every((v,i)=>typeof v==="string" && v.length>0 && v.length<=(i?120:16) && !/[\r\n]/.test(v))).slice(0,40);
    if (Array.isArray(data?.templates)) s.templates = data.templates.filter(t=>stwTeamText(t) && t!=="约见").slice(0,10);
    if (s.templates?.includes(data?.defaultReply)) s.defaultReply=data.defaultReply;
  } catch {}
}

function stwSaveSpeech(a) {
  const s = a.teamSession;
  if (!a.key || s?.key!==a.key) return false;
  try {
    localStorage.setItem(a.key + ".stw.words", JSON.stringify({
      phrases:s.phrases, templates:s.templates, defaultReply:s.defaultReply
    }));
    return true;
  } catch { return false; }
}

function renderStwSpeech(page, a) {
  page.replaceChildren();
  const session = stwTeamSession(a);
  const active = () => a.teamSession === session && session.key === a.key &&
    a.settings.open && !page.hidden;
  for (const reply of [false,true]) {
    const group = stwGroup(page, reply ? "自动回信设定" : "说话设定");
    const list = element("select","",group,{size:7,"aria-label":reply ? "回信列表" : "自定短语"});
    const entries = reply ? (session.templates ??= []) : (session.phrases ??= []);
    const inputs = element("div","",group,{class:"stw-speech-edit"});
    const title = !reply && element("input","",inputs,{placeholder:"标题",maxlength:16,"aria-label":"短语标题"});
    const text = element("input","",inputs,{placeholder:"正文",maxlength:reply?70:120,"aria-label":reply?"回信正文":"短语正文"});
    const buttons = element("div","",group,{class:"sa-assist-checks"});
    const note = element("output","",group,{role:"status"});
    list.onchange = () => {
      const row = entries[list.selectedIndex];
      if (title) title.value = row?.[0] ?? "";
      text.value = (reply ? row : row?.[1]) ?? "";
    };
    const refresh = index => {
      list.replaceChildren();
      entries.forEach((v,i) => element("option",reply ? v : v.join("　"),list,{value:i}));
      list.selectedIndex = Math.min(index, entries.length-1);
      list.onchange();
      note.textContent = reply ? "预设回信值　" + (session.defaultReply || "未设置") : "本机保存，可在「说话」选用";
    };
    for (const command of ["新增","修改","删除",...(reply?["设为默认"]:[])]) {
      element("button",command,buttons,{type:"button"}).onclick = () => {
        if (!active() || !page.contains(group)) return;
        const i = list.selectedIndex, old = entries[i], value = text.value.trim();
        if (command !== "新增" && !old) { note.textContent = "请先选择一条"; return; }
        if (command === "设为默认") session.defaultReply = old;
        else if (command === "删除") {
          if (reply && session.defaultReply === old) session.defaultReply = "";
          entries.splice(i,1);
        } else {
          if (!value || (reply && (!stwTeamText(value) || value === "约见")) || (title && !title.value.trim())) {
            note.textContent = "请填写有效的文字"; return;
          }
          const add = command === "新增";
          if (add && entries.length >= (reply ? 10 : 40)) { note.textContent = "列表已满"; return; }
          if (!add && reply && session.defaultReply === old) session.defaultReply = value;
          entries[add ? entries.length : i] = reply ? value : [title.value.trim(),value];
        }
        refresh(command === "新增" ? entries.length-1 : i);
        if (!stwSaveSpeech(a)) note.textContent="本机无法保存，仅本次有效";
        if (!reply) a.phrasePicker.refresh();
      };
    }
    refresh(0);
    if (reply) element("button","选择收件人及授权",group,{type:"button"}).onclick = () => {
      if (active()) { a.selectSettingsPage("team"); a.teamSession?.view?.showMail?.(); }
    };
  }
}

// #139/#140 and menus 194/195. A menu binds to the snapshot the player
// inspected. Re-read the live host before acting, including after confirm().
function stwCardTools(a, body, tab) {
  const owner = a.info, key = a.key, connection = a.host.guardConnection?.();
  const bar = element("div", "", body, {class:"stw-card-tools"});
  const note = element("output", "", bar, {role:"status"});
  const actions = element("div", "", bar, {class:"stw-card-actions"});
  const tell = text => { note.textContent = text; };
  const current = () => a.info === owner && a.key === key && key && a.powered &&
    a.infoTab === tab && body.contains(bar);
  const read = () => a.host.details?.() ?? {};
  let notice;
  const clear = (msg = "") => {
    clearTimeout(notice);
    actions.replaceChildren();
    tell(msg);
    if (msg && bar.ownerDocument) notice = setTimeout(() => {
      if (current() && !actions.children.length) tell("");
    }, 2600);
  };
  clear();
  const ready = () => {
    return current() && (!a.host.guardConnection || connection && connection === a.host.guardConnection()) &&
      stwCareIdle(a,read()) && !a.guard && !a.stwWatch?.blocked &&
      !a.fieldSpell?.pending && !a.careSession?.pending && !a.teamSession?.permit &&
      !a.host.workshopBusy?.() && !(a.stwCardWait > performance.now());
  };
  const button = (parent, label, fn, props) => {
    const b = element("button", label, parent, {type:"button",...props});
    b.onclick = () => { if (current() && body.contains(b)) fn(); };
    return b;
  };
  function send(valid, action, question) {
    if (!ready()) return clear("请在游戏空闲时操作。");
    if (!valid()) return clear("资料已变化，请重新选择。");
    if (question && !confirm(question)) return;
    if (!ready() || !valid()) return clear("资料已变化，请重新选择。");
    a.stwCardWait = performance.now() + 800;
    clear("已请求，结果以游戏为准。");
    if (action() === false) tell("操作未提交，请核对当前状态。");
  }
  const dismiss = () => button(actions,"收起",() => clear());
  const member = (pets, slot) => {
    const p = pets?.pets?.find(x => (x.slot ?? 0) === slot);
    return p && {...p,slot};
  };
  // A long press opens the menu while the finger is still down. Its release
  // also arrives as a click, which must not become a double-click's first.
  let touching = false, held = false;
  function press(b, show, contextOnly = false) {
    const open = () => {
      held = touching;
      if (b.getBoundingClientRect) {
        const r = b.getBoundingClientRect(), w = body.getBoundingClientRect();
        bar.dataset.edge = r.top + r.bottom > w.top + w.bottom ? "top" : "bottom";
      }
      show();
    };
    // STW #140 leaves ordinary clicks alone, including both clicks
    // before a double-click. Keyboard activation still offers the menu.
    b.onclick = e => {
      if (contextOnly && (e?.detail !== 0 || e.pointerType)) return;
      if (current() && body.contains(b)) open();
    };
    b.oncontextmenu = e => { e.preventDefault(); if (current() && body.contains(b)) open(); };
    let timer;
    b.onpointerdown = e => {
      held = false;
      touching = e.pointerType === "touch";
      if (!touching) return;
      clearTimeout(timer);
      timer = setTimeout(() => { if (current() && body.contains(b)) open(); }, 500);
    };
    b.onpointerup = b.onpointerleave = () => { clearTimeout(timer); touching = false; };
    b.onpointercancel = () => { clearTimeout(timer); touching = false; untap(); };
  }
  // Browsers pair clicks by time and distance, so two quick taps on
  // neighbouring 10px rows arrive as a dblclick on the second one. Only
  // consecutive clicks on one unchanged item count as its double-click.
  let taps, doc;
  function untap() {
    for (const type of ["pointerdown","pointercancel"]) doc?.removeEventListener(type,watch,true);
    taps = doc = null;
  }
  // Disabled controls send no click but still advance the browser's count.
  function watch(e) {
    if (e.type === "pointercancel" ||
        e.target.closest?.("[data-stw-slot]")?.dataset.stwSlot !== String(taps.slot)) untap();
  }
  function tapped(b, e, slot, snapshot) {
    if (e?.detail === 0 && !e.pointerType) return;
    if (held) { held = false; return untap(); }
    const count = taps?.slot === slot && taps.snapshot === snapshot ? taps.count+1 : 1;
    untap();
    taps = {slot,snapshot,count};
    doc = b.ownerDocument;
    for (const type of ["pointerdown","pointercancel"]) doc?.addEventListener(type,watch,true);
  }
  owner.untap = untap;
  // An item that left and came back is no longer the one first clicked.
  function recheck(bySlot) {
    if (taps && JSON.stringify(bySlot.get(taps.slot)) !== taps.snapshot) untap();
  }
  function item(parent, it, status) {
    const slot = it.slot ?? 0, kind = itemActionKind({...it,slot},status);
    const snapshot = JSON.stringify(it);
    function valid() {
      const d = read(), live = d.inventory?.items?.find(x => (x.slot ?? 0) === slot);
      return !!it.guard && snapshot === JSON.stringify(live) && itemActionKind({...live,slot},d.status) === kind;
    }
    const perform = () => {
      if (kind === "unequip" && stwCareBag(read().inventory?.items ?? []).length >= 45)
        return clear("道具栏已满，卸下装备需要一个空格。");
      if (kind === "useOn") return send(valid, () => a.host.itemUse(slot,0,it.guard));
      send(valid, () => {
        if (it.slot == null) return a.host.itemMove(0, -1, it.guard);
        a.itemDoubleClick(slot);
      });
    };
    const open = () => {
      untap();
      clear(itemHint(it, it.name));
      if (kind === "useOn" && !it.necklaceId) {
        button(actions, "自己使用", () => send(valid, () => a.host.itemUse(slot,0,it.guard)));
      } else if (kind && !it.necklaceId) {
        button(actions, {unequip:"卸下",equip:"装备",use:"自己使用"}[kind], perform);
      }
      if (kind === "useOn") for (const p of read().pets?.pets ?? []) {
        const token = p.feedGuard, index = p.slot ?? 0;
        if (!token || p.state === "mail" || !Number.isInteger(index) || index<0 || index>=5) continue;
        button(actions, "给" + (index+1) + "·" + (p.freeName || p.name), () =>
          send(() => {
            const now = member(read().pets,index);
            return valid() && now?.feedGuard === token && now.state !== "mail";
          }, () => a.host.itemUse(slot,index+1,it.guard)));
      }
      // v0.2.3 items.js: party targets follow the five pets. Only
      // ITEM_useRecovery can target another player in the field.
      const self = a.host.state?.()?.field?.self?.id;
      if (kind === "useOn" && (it.fieldHPKey || it.fieldMPKey) && !it.necklaceId && self > 0) {
        for (const [index,m] of (read().party ?? []).entries()) {
          if (index >= 5 || !(m?.id > 0) || m.id === self || (m.slot ?? index) !== index || m.used === false) continue;
          const id = m.id, name = m.name;
          button(actions, "队友" + (index+1) + "·" + name, () =>
            send(() => {
              const now = read().party?.[index];
              return valid() && a.host.state()?.field?.self?.id === self &&
                now?.id === id && now.name === name && now.used !== false && (now.slot ?? index) === index;
            }, () => a.host.itemUse(slot,6+index,it.guard)));
        }
      }
      if (slot >= 9) button(actions, "丢弃", () => send(valid,
        () => a.dropItems([slot],{confirm:false}), "丢弃第 " + (slot-8) + " 格「" + it.name + "」整格共 " + (it.pile || 1) + " 个？"));
      dismiss();
    };
    const b = button(parent,"[" + (slot < 9 ? slot+1 : slot-8) + "] " + (it.name || it.magic || "未知道具") +
      (it.pile>1 ? " ×"+it.pile : ""),open,{title:itemHint(it,it.necklaceId ? "请选择宠物" : slot<9 ? "双击卸下" : "双击自己使用，右键或长按查看操作"),"data-stw-slot":slot});
    press(b,open,true);
    const click = b.onclick;
    b.onclick = e => { tapped(b,e,slot,snapshot); click(e); };
    b.ondblclick = () => {
      const paired = taps?.count > 1 && taps.slot === slot && taps.snapshot === snapshot;
      untap();
      // #140 double-click targets self. Necklaces require a specific pet.
      if (paired && kind && !it.necklaceId && body.contains(b)) perform();
    };
  }

  function pet(parent, p, pets) {
    const slot = p.slot ?? 0, token = p.feedGuard;
    p = {...p,slot};
    const status = petStatus(p,pets), name = p.freeName || p.name;
    const same = () => {
      const d = read(), now = member(d.pets,slot);
      return !!token && now?.feedGuard === token && petStatus(now,d.pets) === status &&
        !a.swapRequest && !a.careSession?.enabled?.release;
    };
    const allowed = (target, x, all) => x && !x.guard && !x.egg && x.state !== "mail" &&
      target !== status && petCycle(x,all).includes(target) &&
      (target !== "battle" || status === "standby" && !a.policy.petSwap && all.battle === -1) && (target !== "ride" || x.hp > 0);
    const open = () => {
      clear(name + " · " + petStatusNames[status]);
      for (const target of ["rest","standby","battle","ride"]) {
        const btn = button(actions,petStatusNames[target], () => {
          const valid = () => {
            const roster = read().pets;
            return same() && allowed(target,member(roster,slot),roster);
          };
          send(valid,() => {
            const roster = read().pets;
            for (const [request,...args] of petTransition(member(roster,slot),roster,target)) {
              if (request === "PetState" && target === "battle") a.host.petState(slot,"battle:" + token);
              else if (request === "PetState") a.host.petState(...args);
              else a.host.petRide(...args);
            }
          });
        });
        btn.disabled = !token || !allowed(target,p,pets);
      }
      button(actions,"技能列表",() => {
        const now = member(read().pets,slot);
        if (!now || !token || now.feedGuard !== token) return clear("宠物已变化，请重选。");
        tell((now.skills ?? []).map(x => ((x.slot ?? 0) + 1) + "·" + x.name).join("　") || "没有已知技能");
      });
      const guard = p.releaseGuard;
      function releasable() {
        const x = member(read().pets,slot);
        return same() && !!guard && x.releaseGuard === guard && status === "rest" &&
          !x.guard && !x.marefia && !x.fused && !x.egg && !x.items?.length && !x.freeName && !x.rideLocked &&
          !a.run && !a.careSession?.screen && !a.careSession?.catches?.has(slot);
      }
      if (releasable()) button(actions,"放生",() => send(releasable,
        () => a.host.petDrop(slot,guard), "放生第 " + (slot+1) + " 栏「" + name + "」？放到地上 30 秒后会消失。"));
      dismiss();
    };
    const state = {ride:"骑宠",battleRide:"战骑",standby:"等待",mail:"邮件"}[status] || petStatusNames[status];
    const b = button(parent,"〖"+state+"〗",open,{"aria-label":name+" · 宠物操作",title:name+" · "+petStatusNames[status],"data-stw":"139-"+(1568+slot)});
    press(b,open);
  }

  function stats(parent) {
    const points = element("div","",parent,{class:"stw-manual-stats"});
    button(points,"设",()=>{a.settingsPage="points";a.openSettings();},{"aria-label":"自动加点",title:"自动加点","data-stw":"139-1605"});
    let displayed;
    const buttons = ["体","腕","耐","速"].map((label,i) => {
      const stat = stwStatKeys[i];
      const b = button(points,label,() => {
        const left = displayed?.points, value = displayed?.[stat] ?? 0;
        const valid = () => {
          const st = read().status;
          return left > 0 && st?.points === left && (st[stat] ?? 0) === value &&
            !a.statPlan && !(a.pointsWait > performance.now());
        };
        send(valid,() => {
          if (!a.host.spendPoint?.(i)) return false;
          a.pointsWait = performance.now()+1000;
        },label + " +1，消耗 1 点，无法撤回。确定加点？");
      },{"aria-label":label+" 加一点","data-stw":"139-"+(1601+i)});
      return b;
    });
    return s => {
      displayed = {...s};
      buttons.forEach((b,i) => {
        b.title = b.textContent + " " + (s?.[stwStatKeys[i]] ?? 0) + "，加一点";
        b.disabled = !a.host.spendPoint || !(s?.points > 0) || !!a.statPlan || a.pointsWait > performance.now();
      });
    };
  }
  return {item,pet,stats,clear,recheck};
}

// #169. Server PetExt.{init,real,grow} use attack, defence, agility, HP,
// with only the two growth vectors in hundredths (internal/world/petext.go).
// The worksheet is a local what-if calculation, never a release predicate.
function stwGrowthSheet(body,a) {
  const root = stwGroup(body,"成长率计算");
  root.classList.add("stw-growth");
  const owner = a.info, key = a.key, store = key + ".stw.growth";
  const active = () => a.key === key && a.info === owner && body.contains(root);
  const bar = element("div","",root,{class:"stw-growth-bar"});
  const pets = element("select","",bar,{"aria-label":"选择当前宠物","data-stw":"169-1165"});
  const saved = element("select","",bar,{"aria-label":"已存成长记录","data-stw":"169-1164"});
  const grid = element("div","",root,{class:"stw-growth-table"});
  const names = ["等级","耐力","攻击","防御","敏捷"];
  for (const name of ["",...names]) element("span",name,grid);
  const rows = ["初始状态","当前状态","成长率","预测状态"].map((label,i) => {
    element("span",label,grid);
    return names.map((name,j) => {
      const attr = {"aria-label":label+name, "data-stw":"169-"+(1144+i+4*j)};
      return i<2 || i===3 && !j ?
        element("input","",grid,{...attr,type:"number",min:j?0:1,max:j?999999:999,step:1,autocomplete:"off"}) :
        element("output","",grid,attr);
    });
  });
  const tools = element("div","",root,{class:"stw-growth-tools"});
  const note = element("output","",root,{role:"status"});
  const values = row => row.map(x => x.value === "" ? null : Number(x.value));
  const acceptable = v => Array.isArray(v) && v.length===5 &&
    v.every((n,i) => Number.isSafeInteger(n) && n >= (i ? 0 : 1) && n <= (i ? 999999 : 999));
  let history = [], roster = [], rates = [], label = "", basis;
  try {
    const data = JSON.parse(localStorage.getItem(store));
    if (Array.isArray(data)) history = data.filter(r => typeof r?.name==="string" && r.name.length<=64 &&
      acceptable(r.begin) && acceptable(r.end)).slice(0,50);
  } catch { /* Local records are optional. */ }
  function options() {
    saved.replaceChildren();
    element("option","成长记录",saved,{value:""});
    history.forEach((r,i) => element("option",r.name+" Lv."+r.begin[0]+"–"+r.end[0],saved,{value:i}));
    saved.value = "";
  }
  options();
  const setRow = (i,v) => rows[i].forEach((x,j) => {
    if (i === 2 || i === 3 && j) x.textContent = String(v[j] ?? "—");
    else x.value = String(v[j] ?? "");
  });
  function resetRates() {
    rates = [];
    basis = null;
    setRow(2,[]);
    setRow(3,[rows[3][0].value]);
    note.textContent = "";
  }
  function forecast() {
    const end = values(rows[1]), level = Number(rows[3][0].value);
    setRow(3,[rows[3][0].value]);
    if (!rates.length || !acceptable(end)) { note.textContent = "请先选宠或计算成长率。"; return; }
    if (!(Number.isInteger(level) && level >= end[0] && level <= 999)) {
      note.textContent = "预测等级不能低于当前等级。";
      return;
    }
    setRow(3,[level,...rates.map((v,i) => Math.round(end[i+1]+v*(level-end[0])))]);
    const sum = rates[1]+rates[2]+rates[3];
    note.textContent = "三项成长 " + sum.toFixed(2) + "　含耐力÷4 " + (sum+rates[0]/4).toFixed(2) + "　线性预测供参考";
  }
  function calculate(base,source) {
    resetRates();
    const begin = values(rows[0]), end = values(rows[1]);
    if (!acceptable(end)) { note.textContent = "请核对当前等级和四维。"; return; }
    if (base?.length === 4 && base.every(Number.isFinite)) {
      basis = {base:[...base],source};
      rates = [base[3],...base.slice(0,3)].map(n=>n/100);
    } else {
      if (!acceptable(begin) || end[0]<=begin[0]) { note.textContent = "请输入两组四维，当前等级须大于初始等级。"; return; }
      rates = end.slice(1).map((n,i) => (n-begin[i+1])/(end[0]-begin[0]));
    }
    setRow(2,[source,...rates.map(v=>v.toFixed(2))]);
    forecast();
  }
  function fill(begin,end) {
    setRow(0,begin);
    setRow(1,end);
    setRow(3,[end[0] ? Math.max(end[0],140) : ""]);
    resetRates();
  }
  function loadPet() {
    saved.value = "";
    const p = roster.find(x => String(x.slot ?? 0)===pets.value);
    if (!p) { label = ""; fill([],[]); return; }
    label = p.freeName || p.name;
    const ext = p.ext ?? {}, init = ext.init;
    fill(init?.length===4 ? [1,init[3],...init.slice(0,3)] : [], [p.level,p.maxHp,p.atk,p.def,p.agi]);
    calculate(ext.real?.length===4 ? ext.real : ext.grow,ext.real?.length===4 ? "实测" : ext.grow?.length===4 ? "预计" : "计算");
  }
  pets.onchange = loadPet;
  saved.onchange = () => {
    if (saved.value==="") return;
    const r = history[Number(saved.value)];
    if (!r) return;
    label = r.name;
    pets.value = "";
    fill(r.begin,r.end);
    const recorded = Array.isArray(r.base) && ["实测","预计"].includes(r.source);
    calculate(recorded ? r.base : null, recorded ? r.source : "计算");
  };
  for (const input of [...rows[0],...rows[1]]) input.oninput = resetRates;
  rows[3][0].oninput = () => { setRow(3,[rows[3][0].value]); note.textContent=""; };
  const btn = (title,id,fn) => {
    element("button",title,tools,{type:"button","data-stw":"169-"+id}).onclick = () => { if (active()) fn(); };
  };
  btn("计算",1205,()=>calculate(null,"计算"));
  btn("预测",1207,forecast);
  btn("清空",1168,()=>{ pets.value = saved.value = label = ""; fill([],[]); });
  // #169. Field.MOVE is screen-relative (0 down, 2 left). Use normal
  // client walking only. Do not detour, cross a warp or override a run.
  const walk = element("details","",root,{class:"stw-two-steps"});
  element("summary","二步移与喂蛋",walk);
  const pad = element("div","",walk,{class:"stw-step-pad"});
  const route = ["下","左下","左","左上","上","右上","右","右下"];
  for (const dir of [3,4,5,2,-1,6,1,0,7]) {
    if (dir<0) { element("span","二步",pad);continue; }
    const b=element("button",route[dir],pad,{type:"button","aria-label":"向"+route[dir]+"走两步"});
    b.onclick=()=>{
      if (!active() || !a.powered || !pad.contains(b)) return;
      const field=a.host.state()?.field, delta=a.host.directions?.[dir];
      if (!delta || !stwCareIdle(a,a.host.details()) || field.follower || field.path?.length ||
          a.guard || a.teamSession?.permit || a.careSession?.pending || a.host.workshopBusy?.()) {
        note.textContent="请回到空闲地图。";
        return;
      }
      const {x,y}=field.self, [dx,dy]=delta;
      const dest=[x+2*dx,y+2*dy];
      if (!field.plainWalkable(x+dx,y+dy) || !field.plainWalkable(...dest) ||
          field.findPath(x,y,...dest).join(",")!==[dir,dir].join(",")) {
        note.textContent="该方向不能直走两步。";
        return;
      }
      a.host.takeMovement();
      field.target=dest;
      note.textContent="已选择步行目标 "+dest.join(", ");
    };
  }
  element("button","喂蛋设置",walk,{type:"button"}).onclick=()=>{
    if (!active()) return;
    a.settingsPage="care";
    a.openSettings();
    a.settingsPages.get("care").section.querySelector('[data-stw-section="战宠孵蛋"]')?.click();
  };
  function persist(next) {
    try { localStorage.setItem(store,JSON.stringify(next)); }
    catch { note.textContent = "当前浏览器不可保存。"; return; }
    history = next;
    options();
    note.textContent = "本机记录已更新 · " + history.length + " / 50";
  }
  btn("保存",1076,()=>{
    const begin = values(rows[0]), end = values(rows[1]);
    if (!acceptable(begin) || !acceptable(end) || end[0]<begin[0]) { note.textContent = "请填好初始和当前数据。"; return; }
    if (history.length>=50) { note.textContent = "本机记录已满，请删除旧记录。"; return; }
    persist([{name:label || "手填",begin,end,...basis},...history]);
  });
  btn("删除",1035,()=>{
    const index = Number(saved.value);
    if (saved.value!=="" && history[index] && confirm("删除所选的本机成长记录？") && active())
      persist(history.filter((r,i)=>i!==index));
  });
  let fingerprint;
  return list => {
    roster = list;
    const stamp = JSON.stringify(list.map(p=>[p.slot,p.name,p.freeName,p.feedGuard,p.level]));
    if (stamp===fingerprint) return;
    const first = fingerprint===undefined;
    fingerprint = stamp;
    pets.replaceChildren();
    element("option","选择当前宠物",pets,{value:""});
    for (const p of list) element("option",((p.slot ?? 0)+1)+" · "+(p.freeName || p.name),pets,{value:p.slot ?? 0});
    pets.value = first && list.length ? String(list[0].slot ?? 0) : "";
    if (first) loadPet();
    else { label = ""; note.textContent = "阵容变化，请重新选宠。已填写数值保留为手填。"; }
  };
}

function stwProfile(body,tab,a) {
  const tools = ["人物与宠物","装备道具"].includes(tab) ? stwCardTools(a,body,tab) : null;
  const growth = tab==="成长率" ? stwGrowthSheet(body,a) : null;
  const list = element("div","",body,{class:"stw-profiles-grid"});
  const lines = [];
  let bagStamp, renderStats;
  function card(i,title,detail) {
    if (!lines[i]) {
      const group = stwGroup(list,"");
      const titleNode = element("span",title,group.firstElementChild);
      lines[i] = [titleNode,element("output","",group),group];
    }
    const [head,out,group] = lines[i];
    if (head.textContent !== title) head.textContent = title;
    if (out.textContent !== detail) out.textContent = detail;
    return group;
  }
  const describe = u => !u ? "空位" : [
    u.freeName || u.name, "Lv." + u.level,
    "体力 " + (u.hp ?? 0) + "/" + (u.maxHp ?? "—"),
    u.maxMp && "气力 " + (u.mp ?? 0) + "/" + u.maxMp,
    ...[["攻","atk"],["防","def"],["敏","agi"],["忠","loyalty"],["经验","exp"]].map(([name,k])=>u[k]!=null && name+" "+u[k]),
  ].filter(Boolean).join("\n");
  return ({status,pets,party,inventory}) => {
    if (tab === "装备道具") {
      const items = inventory?.items ?? [];
      const stamp = JSON.stringify([items,status?.level,status?.trans]);
      if (stamp===bagStamp) return;
      bagStamp = stamp;
      tools.clear();
      list.replaceChildren();
      const bySlot = new Map(items.map(it=>[it.slot ?? 0,it]));
      tools.recheck(bySlot);
      for (const [first,last,label] of [[0,8,"装备〔双击卸下，需留空格〕"],[9,10,"道具栏 1–2"],[11,23,"道具栏 3–15"],[24,38,"道具栏 16–30"],[39,53,"道具栏 31–45"]]) {
        const box = stwGroup(list,label);
        for (let slot=first;slot<=last;slot++) {
          const it = bySlot.get(slot);
          if (it) tools.item(box,it,status);
          else element("div","",box,{"aria-hidden":"true"});
        }
      }
      return;
    }
    if (growth) {
      growth(pets?.pets ?? []);
      for (let i=0;i<5;i++) {
        const pet = pets?.pets?.find(p=>(p.slot??0)===i);
        const g = pet && stwCareGrowth(pet);
        card(i,"宠物" + "一二三四五"[i], pet ? [(pet.freeName || pet.name) + " Lv." + pet.level, "预计成长 " + (g.estimate?.toFixed(2) ?? "—"),
          "实际成长 " + (g.real?.toFixed(2) ?? "—")].join("\n") : "空位");
      }
      return;
    }
    const attrs = ["体","腕","耐","速"].map((label,i)=>label+(status?.[stwStatKeys[i]] ?? 0));
    const person = card(0,"人物",status ? [describe(status),attrs.slice(0,2).join("　"),attrs.slice(2).join("　"),"剩余点数 "+(status.points ?? 0)].join("\n") : "");
    renderStats ??= tools.stats(person.firstElementChild);
    renderStats(status);
    for (let i=0;i<5;i++) {
      const pet = pets?.pets?.find(p=>(p.slot??0)===i);
      const group = card(i+1,"宠物"+"一二三四五"[i],pet ? describe(pet) : "");
      const stamp = JSON.stringify([pet,pets?.battle,pets?.ride,a.policy.petSwap,pets?.pets?.map(p=>[p.slot,p.state])]);
      const entry = lines[i+1];
      if (entry.stamp === stamp) continue;
      entry.stamp = stamp;
      entry.menu ??= element("span","",group.firstElementChild,{class:"stw-pet-link"});
      entry.menu.replaceChildren();
      if (pet) tools.pet(entry.menu,pet,pets);
      else element("button","〖空位〗",entry.menu,{type:"button",disabled:""});
    }
  };
}

// Modeless so the player can still operate the game. Never submit a task
// or change either of the selected main panes simply by opening a reference.
function stwInfoWindow(a,library,initial) {
  if (!a.powered || !a.key || a.tasks || a.settings?.open) return;
  a.info?.close();
  const name = library ? "情报显示" : "资料显示";
  const win = element("dialog","",a.hud,{class:"sa-assist-settings stw-info","aria-label":name});
  const heading = element("div","",win,{class:"sa-assist-heading"});
  element("strong",name,heading);
  const close = element("button","×",heading,{type:"button","aria-label":"关闭"});
  const tabs = element("nav","",win,{class:"sa-assist-tabs stw-info-tabs"});
  const body = element("div","",win,{class:"sa-assist-settings-body"});
  const detach = () => {
    info.untap?.();
    if (win.dataset.tab === "战斗统计") {
      a.reportHistory = null;
      a.stwStatsView = null;
    }
    if (a.teamSession?.speech) a.teamSession.speech.view = null;
    if (a.teamSession?.view?.page === body) a.teamSession.view = null;
  };
  const info = a.info = { body, close() {
    if (a.info !== info) return;
    detach();
    info.stop?.();
    a.info = null;
    win.close();
    win.remove();
  }};
  close.onclick = info.close;
  win.onclose = info.close;
  win.onkeydown = e => {
    e.stopPropagation();
    if (e.key === "Escape" && !e.isComposing) info.close();
  };
  const details = () => a.host.details?.() ?? {};
  const pages = library ? ["游戏知识库","STW 原版"] : ["人物与宠物","装备道具","战斗提示","队员管理","名片来信",
    "聊天","自动回信","成长率","软件说明"];
  const extra = ["战斗统计"];
  let more;
  const select = tab => {
    if (a.info !== info || (!library && tab === win.dataset.tab)) return;
    detach();
    win.dataset.tab = tab;
    if (more) more.value = extra.includes(tab) ? tab : "";
    info.sync = null;
    body.replaceChildren();
    body.scrollTop = 0;
    for (const button of tabs.children) if (button !== more) button.setAttribute("aria-pressed",String(button.textContent===tab));
    if (library) {
      stwLibrary(body,tab,a);
    } else {
      a.infoTab = tab;
      if (tab === "战斗统计") {
        a.mountBattleStats(body);
        info.sync = () => syncStwStats(a);
        return;
      }
      if (tab === "聊天") return stwChatWindow(body,a);
      if (["名片来信","自动回信"].includes(tab)) {
        renderStwTeam(body,a,tab);
        return;
      }
      if (tab === "软件说明") {
        for (const [name,text] of [
          ["显示模式","按 F3 切换单栏与双栏。双栏右侧固定主控，左侧五选一。脚本页看进度，任务设置看契约次数。"],
          ["战斗提示","战斗提示显示本机本回合选择。命中、伤害和治疗请看战况，最近 20 场结算在战斗统计。"],
          ["任务设置","选择现成任务或带路，检查前置条件和费用后再启动。"],
          ["地图与说话","前往使用正常步行。点击短语加入草稿，回车填入游戏聊天栏，附近发送直接发送。自动说话在聊天页开启。"],
          ["道具与宠物","双击卸装或自己使用，右键或长按可选其他操作。背包 45 格，成长率页可对比四维。"],
          ["邮件","名片来信与游戏共用收件箱。邮寄宠物和自动送气在战斗设置，授权仅本次登录有效。"],
          ["合成与料理","副控选择有相应技能的宠物和至少两格材料，背包留一空格。失败也会消耗材料。"],
          ["情报显示","原版资料按原目录阅读，数值以本服为准。取消只读可新增本机笔记，不会修改原文。"],
        ]) element("div",text,stwGroup(body,name));
        return;
      }
      info.sync = tab === "战斗提示" ? stwBoardView(body) :
        tab === "队员管理" ? stwTeamRows(body,a) : stwProfile(body,tab,a);
      if (tab === "成长率") element("button","背包宠物",body,{type:"button"}).onclick = () => {
        if (a.info === info) { a.settingsPage = "care"; a.openSettings(); }
      };
      info.sync(details());
    }
  };
  for (const tab of pages) element("button",tab,tabs,{type:"button"}).onclick = () => select(tab);
  if (!library) {
    more = element("select","",tabs,{"aria-label":"更多资料"});
    for (const tab of ["",...extra]) element("option",tab || "更多",more,{value:tab});
    more.onchange = () => { if (more.value) select(more.value); else select(pages[0]); };
  }
  win.show();
  select(initial ?? (library ? pages[0] : details().battle ? pages[2] : (a.infoTab ?? pages[0])));

}

// #154: independent sources. The historical dossier is inert text only.
// Keep the search when crossing between current and legacy names.
// Mission.txt: cell boundaries survive conversion. Only trusted structure
// selects a renderer; all player notes and all cell values remain text.
function stwReadLore(detail, row) {
  const text = row?.text ?? "";
  detail.replaceChildren();
  if (row?.personal || !text.includes("┃") && !/^【[^】]+】$/m.test(text)) {
    detail.textContent = text;
    return;
  }
  detail.textContent = "";
  if (row.title === "融合图表") {
    // The cross-table has labels inside horizontal rules.
    element("pre",text,detail,{class:"stw-lore-diagram"});
    return;
  }
  let table;
  for (const line of text.split("\n")) {
    if (!line.startsWith("┃") || !line.endsWith("┃")) {
      table = null;
      if (/^【[^】]+】$/.test(line)) element("div",line,detail,{class:"stw-chapter"});
      else element("div",line || " ",detail);
      continue;
    }
    const cells = line.slice(1,-1).split("│");
    if (!table) {
      const scroller = element("div","",detail,{class:"stw-lore-scroll",tabindex:0});
      table = element("table","",scroller,{"aria-label":row.title});
      if (row.path[0] === "宠物资料大全") table.classList.add("stw-pet-sheet");
    }
    const pet = cells[1]?.includes("成长率") && cells.length === 6;
    const heading = cells[0] === "宠物名称" || cells[0] === "等级" || cells[0]?.replace(/\s/g,"") === "精灵名称";
    const tr = element("tr","",table,{class:pet ? "stw-species" : ""});
    for (const [i, value] of cells.entries()) {
      const cell = element(heading ? "th" : "td",value.normalize("NFKC"),tr);
      // Short lines in the six-column pet sheets use merged cells.
      if (row.path[0] === "宠物资料大全" && cells.length < 6) {
        if (cells.length === 3 && cells[1].includes("总成长")) cell.colSpan = [1,2,3][i];
        else if (i === Math.min(2,cells.length-1)) cell.colSpan = 7-cells.length;
      }
    }
  }
}

// Keep private notes separate from the immutable data shipped with the game.
function stwLoreNotes(a,body,open,refresh) {
  const key = a.key + ".stw.notes";
  let notes = [];
  try {
    const raw = JSON.parse(localStorage.getItem(key));
    if (Array.isArray(raw)) notes = raw.filter(x=>Array.isArray(x.path) && x.path[0]==="个人笔记" &&
      x.path.length >= 2 && x.path.length <= 8 && x.path.every(v=>typeof v==="string" && v.length<=48) &&
      typeof x.text==="string" && x.text.length<=8000).slice(0,100);
  } catch {}
  const tools = element("div","",body,{class:"stw-lore-tools"});
  const note = element("output","",tools,{role:"status"});
  const active = () => !!a.key && a.key + ".stw.notes" === key && a.info?.body === body && tools.isConnected;
  const commit = (next, path) => {
    if (!active()) return;
    try { localStorage.setItem(key,JSON.stringify(next)); }
    catch { note.textContent="未能保存到本机"; return; }
    notes = next;
    refresh(path);
    return true;
  };
  const action = (label,id,run) => {
    const b = element("button",label,tools,{type:"button","data-stw":"154-"+id});
    b.onclick = () => { if (active() && !locked.checked) run(); };
    return b;
  };
  const editor = (opener,parent,current) => {
    if (!current && (!parent || parent.length>=8 || notes.length>=100)) {
      note.textContent="笔记数量或层数已满";
      return;
    }
    const dialog=stwSubwindow(body,a,opener,154,current?"修改笔记":"增加笔记",body.parentElement);
    const title=element("input","",dialog.body,{type:"text",maxlength:48,"aria-label":"笔记标题",placeholder:"标题"});
    const text=element("textarea","",dialog.body,{rows:9,maxlength:8000,"aria-label":"笔记正文",placeholder:"本机笔记"});
    title.value=current?.title ?? "";
    text.value=current?.text ?? "";
    const error=element("output","",dialog.body,{role:"status"});
    const buttons=element("div","",dialog.body,{class:"stw-subactions"});
    element("button","保存",buttons,{type:"button"}).onclick=()=>{
      if (!active() || locked.checked || !dialog.body.isConnected) return;
      const name=title.value.trim();
      if (!name || name.length>48 || text.value.length>8000) { error.textContent="请填写标题并检查长度。";return; }
      const path=[...parent,name];
      if (notes.some(n=>n.path!==current?.path && JSON.stringify(n.path)===JSON.stringify(path))) {
        error.textContent="同级标题已存在。";
        return;
      }
      // Renaming a branch must also move every child under the new title.
      const next=current ? notes.map(n=>{
        if (n.path===current.path) return {path,text:text.value};
        return current.path.every((p,i)=>n.path[i]===p) ? {...n,path:[...path,...n.path.slice(current.path.length)]} : n;
      }) : [...notes,{path,text:text.value}];
      if (commit(next,path)) dialog.close();
      else error.textContent="本机无法保存，内容仍保留在此窗口。";
    };
    element("button","取消",buttons,{type:"button"}).onclick=dialog.close;
    dialog.show();
    title.focus();
  };
  const root = action("增加根项目",1298,()=>editor(root,["个人笔记"]));
  const child = action("增加子项目",1299,()=>{ if (open()?.personal) editor(child,open().path); });
  const edit = action("修改","edit",()=>{
    const current = open();
    if (current?.personal) editor(edit,current.path.slice(0,-1),current);
  });
  const del = action("删除项目",1300,()=>{
    const current=open();
    if (!current?.personal) return;
    if (notes.some(n=>n.path.length>current.path.length && current.path.every((p,i)=>n.path[i]===p))) {
      note.textContent="请先处理子项目";return;
    }
    if (confirm("删除本机笔记「"+current.title+"」？")) commit(notes.filter(n=>n.path!==current.path));
  });
  const locked = stwBox(tools,"设为只读",true,"154-1295");
  const sync = () => {
    root.disabled = locked.checked || !a.key;
    child.disabled = edit.disabled = del.disabled = root.disabled || !open()?.personal;
    note.textContent = locked.checked ? "" : "仅编辑本机笔记";
  };
  locked.onchange = sync;
  sync();
  return {sync, rows:()=>notes.map(({path,text})=>({path,text,personal:true,title:path.at(-1),
    index:(path.join(" ")+" "+text).normalize("NFKC").toLowerCase()}))};
}

let stwArchive;
function stwLibrary(body,tab,a) {
  const classic = tab === "STW 原版";
  const owner = a.info;
  const bar = element("div","",body,{class:"stw-find"});
  const input = element("input","",bar,{type:"search",placeholder:"名称、编号或关键词","aria-label":"搜索情报"});
  input.value = owner.query ?? "";
  const category = element("select","",bar,{"aria-label":"原版分类"});
  category.hidden = !classic;
  const status = element("output","正在读取资料…",bar,{role:"status"});
  const cols = element("div","",body,{class:"stw-library"});
  const list = classic
    ? element("div","",cols,{class:"stw-tree","aria-label":"情报目录","data-stw":"154-1293"})
    : element("select","",cols,{size:"12","aria-label":"情报目录"});
  const article = element("article","",cols,{tabindex:0,"data-stw":"154-1297"});
  const narrow = document.defaultView.matchMedia("(orientation: portrait)");
  const size = () => { if (classic) return; const n = narrow.matches ? 1 : 12; if (list.size !== n) list.size = n; };
  size();
  // Recalculate on rotation without keeping a listener on a discarded window.
  owner.stop?.();
  narrow.addEventListener?.("change",size);
  owner.stop = () => narrow.removeEventListener?.("change",size);
  const path = element("strong","",article);
  const detail = element("div","",article);
  const locate = element("button","查看对应脚本",article,{type:"button"});
  locate.hidden = true;
  let rows, matches = [], selected;
  const notes = classic && stwLoreNotes(a,body,()=>selected,path=>{
    category.value = input.value = "";
    render(path);
  });
  const back = element("button","目录",bar,{type:"button",class:"stw-lore-back"});
  back.hidden = !classic;
  back.onclick = () => {
    cols.classList.remove("reading");
    list.querySelector?.('[aria-pressed="true"]')?.focus();
  };
  const read = row => {
    path.textContent = row?.title ?? "";
    path.title = row?.path?.join(" › ") ?? "";
    selected = row;
    if (classic) { stwReadLore(detail,row); notes.sync(); }
    else detail.textContent = row?.text ?? "";
    article.scrollTop = 0;
    locate.hidden = !row?.script || !a.catalog?.some(c=>c.id===row.script && !referenceOnly(c));
    locate.onclick = () => {
      if (owner !== a.info || !bar.isConnected || !row?.script || !a.catalog?.some(c=>c.id===row.script && !referenceOnly(c))) return;
      owner.close();
      a.openTasks();
      if (a.tasks && a.selectCatalogScript(row.script)) a.catalogSelect.focus();
    };
  };
  const render = preferred => {
    owner.query = input.value;
    if (!rows) return;
    const query = input.value.normalize("NFKC").trim().toLowerCase();
    const terms = query.split(/\s+/);
    matches = classic ? rows.concat(notes.rows()).filter(r => (!category.value || r.path[0]===category.value) &&
      terms.every(t=>r.index.includes(t))) : filterGameGuide(rows,query);
    status.textContent = matches.length ? matches.length + (classic ? " 条旧版摘录，数值以本服为准" : " 条本服资料") : "未找到，试试另一页或更短的名称";
    if (classic) {
      cols.classList.remove("reading");
      const first = stwTree(list,matches,r=>{
        read(r);
        if (narrow.matches) cols.classList.add("reading");
      },!!query && matches.length < 60,preferred);
      if (first) first.onclick();
      else read(null);
      if (!preferred) cols.classList.remove("reading");
      return;
    }
    const fragment = document.createDocumentFragment();
    for (const [i,r] of matches.entries()) element("option",r.title,fragment,{value:i});
    list.replaceChildren(fragment);
    list.selectedIndex = matches.length ? 0 : -1;
    read(matches[0]);
  };
  list.onchange = () => read(matches[list.selectedIndex]);
  input.oninput = category.onchange = () => render();
  const load = async () => {
    try {
      if (classic) {
        stwArchive ??= stwPublicData("/dist/stw_lore.json").then(records=>records.map(([path,text])=>({
          path, title:path.at(-1), text, index:(path.join(" ")+" "+text).normalize("NFKC").toLowerCase(),
        }))).catch(error=>{stwArchive = null; throw error;});
        rows = await stwArchive;
      } else rows = await a.gameGuide.read();
      if (owner !== a.info || !bar.isConnected) return;
      if (classic) {
        element("option","全部分类",category,{value:""});
        for (const name of new Set([...rows.map(r=>r.path[0]),"个人笔记"])) element("option",name,category,{value:name});
      }
      render();
    } catch {
      if (owner === a.info && bar.isConnected) status.textContent = "资料暂不可用，点页签重试";
    }
  };
  load();
}
