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

function stwPhrasePicker(assist, parent, insert) {
  const search = element("input","",parent,{type:"search",placeholder:"任务名或短语", "aria-label":"搜索短语"});
  const select = element("select","",parent,{size:"10","aria-label":"任务短语","data-stw":"185-1526"});
  const preview = element("output","",parent,{class:"stw-phrase-preview"});
  const add = element("button","填入草稿",parent,{type:"button"});
  const color = element("select","",element("label","说话颜色",parent),{
    "data-stw":"185-1194", title:"填入游戏聊天栏时同步游戏的说话颜色",
  });
  element("option","沿用游戏",color,{value:""});
  ["白","水蓝","紫","蓝","黄","绿","红","灰","深蓝","深绿"].forEach((name,i) => element("option",name,color,{value:i}));
  const current = () => select.value ? assist.stwPlaces?.phrases[Number(select.value)] : null;
  select.onchange = () => {
    preview.textContent = current()?.[1] || "";
    add.disabled = !preview.textContent;
  };
  add.onclick = () => { if (current()) insert(current()[1]); };
  const refresh = () => {
    select.replaceChildren();
    const query = search.value.trim().toLowerCase();
    const groups = new Map();
    for (const [i,[name, text]] of (assist.stwPlaces?.phrases ?? []).entries()) {
      const category = name.match(/^(jot[ab]|sot[cd])/i)?.[1].toUpperCase() || "任务口令";
      if (!(name + " " + text + " " + category).toLowerCase().includes(query)) continue;
      if (!groups.has(category)) groups.set(category,element("optgroup","",select,{label:category}));
      element("option",name + " · " + text,groups.get(category),{value:i});
    }
    select.selectedIndex = groups.size ? 0 : -1;
    select.onchange();
  };
  search.oninput = refresh;
  search.onkeydown = event => {
    if (event.key === "Enter" && !event.isComposing) event.preventDefault();
  };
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
    set(round,board.turn ? "第" + board.turn + "回合" : "战斗队伍");
    set(hint,"战斗提示　" + board.hint);
    board.rows.forEach((text,i) => {
      // The web protocol has no BA endBit. Do not infer ally readiness.
      set(marks[i],!battle?.watch && battle?.me === i && text !== "—" ? "我" : "");
      set(rows[i],"[" + i + "] " + text);
    });
  };
}

function stwProfile(body,tab) {
  const list = element("div","",body,{class:"stw-profiles-grid"});
  const lines = [];
  function card(i,title,detail) {
    if (!lines[i]) {
      const group = stwGroup(list,title);
      lines[i] = [group.firstElementChild,element("output","",group)];
    }
    const [head,out] = lines[i];
    if (head.textContent !== title) head.textContent = title;
    if (out.textContent !== detail) out.textContent = detail;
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
      const groups = [[],[],[],[]];
      for (const it of items) {
        const slot = it.slot ?? 0;
        const bag = slot < 9 ? 0 : 1 + Math.floor((slot-9)/15);
        groups[bag]?.push("["+(slot < 9 ? slot+1 : slot-8)+"] "+it.name+(it.pile>1?" ×"+it.pile:""));
      }
      groups.forEach((g,i)=>card(i,i ? "道具栏 "+i : "装备",g.join("\n") || "空"));
      return;
    }
    if (tab === "组队队员") {
      const members = party?.filter(Boolean) ?? [];
      if (!members.length && status) members.push(status);
      for (let i=0;i<5;i++) card(i,"队员 "+(i+1),[describe(members[i]),members[i]?.battlePet?.name,members[i]?.mount?.name].filter(Boolean).join("\n"));
      return;
    }
    card(0,"人物",describe(status));
    for (let i=0;i<5;i++) {
      const pet = pets?.pets?.find(p=>(p.slot??0)===i);
      const flags = pet ? [pets.battle===i && "战",pets.ride===i && "骑"].filter(Boolean).join("") : "";
      card(i+1,"宠物 "+(i+1)+" "+flags,describe(pet));
    }
  };
}

// Modeless so the player can still operate the game. Never submit a task
// or change either of the selected main panes simply by opening a reference.
function stwInfoWindow(a,library,initial) {
  if (!a.powered || !a.key) return;
  a.info?.close();
  const name = library ? "情报显示" : "资料显示";
  const win = element("dialog","",a.hud,{class:"sa-assist-settings stw-info","aria-label":name});
  const heading = element("div","",win,{class:"sa-assist-heading"});
  element("strong",name,heading);
  const close = element("button","×",heading,{type:"button","aria-label":"关闭"});
  const tabs = element("nav","",win,{class:"stw-info-tabs"});
  const body = element("div","",win,{class:"sa-assist-settings-body"});
  const info = a.info = { close() {
    if (a.info !== info) return;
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
  const pages = library ? ["游戏知识库","STW 原版"] : ["人物与宠物","装备道具","战斗提示","组队队员"];
  const select = tab => {
    body.replaceChildren();
    body.scrollTop = 0;
    for (const button of tabs.children) button.setAttribute("aria-pressed",String(button.textContent===tab));
    if (library) {
      info.sync = null;
      stwLibrary(body,tab,a);
    } else {
      a.infoTab = tab;
      info.sync = tab === "战斗提示" ? stwBoardView(body) : stwProfile(body,tab);
      info.sync(details());
    }
  };
  for (const tab of pages) element("button",tab,tabs,{type:"button"}).onclick = () => select(tab);
  win.show();
  select(initial ?? (library ? pages[0] : details().battle ? pages[2] : (a.infoTab ?? pages[0])));

}

// #154: independent sources. The historical dossier is inert text only.
// Keep the search when crossing between current and legacy names.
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
  const list = element("select","",cols,{size:"12","aria-label":"情报目录","data-stw":"154-1293"});
  const article = element("article","",cols,{tabindex:0,"data-stw":"154-1297"});
  const narrow = document.defaultView.matchMedia("(orientation: portrait)");
  const size = () => { const n = narrow.matches ? 1 : 12; if (list.size !== n) list.size = n; };
  size();
  // Recalculate on rotation without keeping a listener on a discarded window.
  owner.stop?.();
  narrow.addEventListener?.("change",size);
  owner.stop = () => narrow.removeEventListener?.("change",size);
  const path = element("strong","",article);
  const detail = element("div","",article);
  const locate = element("button","查看对应脚本",article,{type:"button"});
  locate.hidden = true;
  let rows, matches = [];
  const read = () => {
    const row = matches[list.selectedIndex];
    path.textContent = row?.path?.join(" › ") ?? row?.title ?? "";
    detail.textContent = row?.text ?? "";
    article.scrollTop = 0;
    locate.hidden = !row?.script || !a.catalog?.some(c=>c.id===row.script && !referenceOnly(c));
    locate.onclick = () => {
      if (owner !== a.info || !bar.isConnected || !row?.script || !a.catalog?.some(c=>c.id===row.script && !referenceOnly(c))) return;
      owner.close();
      a.selectPage("script");
      if (a.selectCatalogScript(row.script)) a.catalogSelect.focus();
    };
  };
  const render = () => {
    owner.query = input.value;
    if (!rows) return;
    const query = input.value.normalize("NFKC").trim().toLowerCase();
    const terms = query.split(/\s+/);
    matches = classic ? rows.filter(r => (!category.value || r.path[0]===category.value) &&
      terms.every(t=>r.index.includes(t))) : filterGameGuide(rows,query);
    status.textContent = matches.length ? matches.length + (classic ? " 条旧版摘录，数值以本服为准" : " 条本服资料") : "未找到，试试另一页或更短的名称";
    const fragment = document.createDocumentFragment();
    for (const [i,r] of matches.entries()) element("option",r.title,fragment,{value:i});
    list.replaceChildren(fragment);
    list.selectedIndex = matches.length ? 0 : -1;
    read();
  };
  list.onchange = read;
  input.oninput = render;
  category.onchange = render;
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
        for (const name of new Set(rows.map(r=>r.path[0]))) element("option",name,category,{value:name});
      }
      render();
    } catch {
      if (owner === a.info && bar.isConnected) status.textContent = "资料暂不可用，点页签重试";
    }
  };
  load();
}
