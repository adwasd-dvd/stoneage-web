// STW 1.13 #102 / #189. The main window edits the same live state as
// the detailed pages. No independent combat or movement loop.
// #1607 (1..99). STW 1.13 4335E9 -> 40D1BA -> 414AE0: the
// first request is immediate. Our server owns the actual encounter
// cycle, so throttle only repeat starts. Never synthesize walk packets.
function stwDelayTicks(value) {
  return Math.min(99, Math.max(1, Math.trunc(Number(value) || 20)));
}

function stwQuickDelay(a, now) {
  if (a.lastQuickRequest == null) return 0;
  const party = a.host.details?.()?.party?.some(Boolean);
  const interval = stwDelayTicks(a.policy.encounterDelay) * 50 + (party ? 0 : 1000);
  return Math.max(0, a.lastQuickRequest + interval - now);
}

function stwMainWindow(a, general, secondary) {
  const box = (title, id, read, change, parent = checks) => {
    const input = stwBox(parent, title, false, "189-" + id);
    input.onchange = () => {
      change(input.checked);
      a.syncClassic();
    };
    controls.push([input, read]);
    return input;
  };
  const controls = [];
  const open = (id, label) => {
    a.settingsPage = id;
    a.openSettings();
    if (!label) return;
    if (id === "watch") a.showRosters?.();
    if (id === "team" && label === "默认回信") a.teamSession?.view?.showMail?.();
    const field = a.settingsPages.get(id).section.querySelector?.('[aria-label="' + label + '"]');
    const list = field?.closest?.("details");
    if (list) list.open = true;
    field?.focus();
  };
  const rules = () => a.policy.stw;
  const flag = (key, on) => {
    a.policy[key] = on;
    a.savePolicy();
  };
  const encounter = stwGroup(general, "一般设定");
  const modes = element("div", "", encounter, {class:"sa-stw-grid sa-stw-modes"});
  a.huntStyle = ["随机遇敌", "快速遇敌", "自走遇敌"].map((text, i) => {
    const row = element("label", "", modes, {class:"sa-assist-check"});
    const input = element("input", "", row, {type:"radio", name:"sa-stw-hunt", "data-stw":"189-" + (1008+i)});
    element("span", text, row);
    input.onchange = () => { if (input.checked) a.chooseEncounter(i); };
    return input;
  });
  const reply = box("自动回信", 1011, () => a.teamSession?.permit?.type === "reply", on => {
    if (on) open("team", "默认回信");
    else if (a.teamSession?.permit?.type === "reply") stwTeamCancel(a.teamSession, "已取消自动回信");
  }, modes);
  reply.title = "先在队伍邮件核对名片和回信正文，取消勾选即停止";
  const delay = element("label", "延迟", modes, {title:"快速遇敌重复请求间隔，每格 50 毫秒，单人另加 1 秒。实际遇敌由游戏决定。"});
  const wait = element("input", "", delay, {type:"number",min:"1",max:"99","aria-label":"快速遇敌延迟（每格 50 毫秒）","data-stw":"189-1607"});
  wait.onchange = () => { wait.value = String(stwDelayTicks(wait.value)); flag("encounterDelay", Number(wait.value)); };
  box("来信显示", 1012, () => a.policy.mailDisplay !== false, on => flag("mailDisplay",on), modes);
  const battle = stwGroup(general, "战斗设定");
  const checks = element("div", "", battle, { class:"sa-stw-grid sa-stw-fight" });
  a.syncStwBattle = mountStwBattle(checks, a.host);
  box("自动挑战",1374,()=>a.policy.autoChallenge,on=>flag("autoChallenge",on)).title =
    "已进入 NPC 战时自动应战。不会主动找人挑战。";
  box("详细资料",1019,()=>a.policy.moreInfo,on=>flag("moreInfo",on));
  box("自动捉宠",1016,()=>a.stwHunt,on=>{
    if (!stwSetHunt(a,on)) open("hunt","抓宠名单");
  });
  box("落马逃跑",1463,()=>rules()?.fleeUnmounted,on=>{
    if (!rules()) return;
    a.bypassStwPlan();
    rules().fleeUnmounted = on;
    a.savePolicy();
  }).title = "普通野战未骑乘时尝试撤退，包括开战时就未骑乘";
  a.autoFlee = box("自动逃跑",1453,()=>a.policy.autoFlee,on=>{
    if (on) a.host.setBattleMode?.("quick");
    flag("autoFlee",on);
  });
  a.autoFlee.title = "同时开启快速战斗。仅可撤退的野战，任务保护优先。";
  for (const [name,id,key] of [["锁定宠物",1462,"lockEnabled"],["指定攻击",1018,"attackEnabled"],["指定逃跑",1466,"fleeEnabled"]]) {
    box(name,id,()=>rules() && (key==="attackEnabled" ? stwAttackEnabled(rules()) : rules()[key]),on=>{
      if (!stwSetRoster(a,key,on)) open("watch", name+"名单");
    });
  }
  const swap = element("div", "", checks, {class:"sa-stw-switch"});
  a.classicSwap = box("换战宠",1017,()=>a.swapRequest,()=>a.toggleBattleSwap(),swap);
  a.swapSelect = element("select","",swap,{"aria-label":"换战宠目标"});
  a.swapSelect.onchange = () => a.syncBattleSwap(a.host.details?.()?.pets);
  a.pointLock = a.policyToggle(checks,"原地锁定","protectPoint");
  a.pointLock.dataset.stw = "189-1373";
  a.pointLock.title = "辅助运行时阻止手动移动，暂停或停止后解锁";
  const exp = box("显示经验",1467,()=>a.host.getStwOptions?.()?.showExp,on=>{
    if (!a.host.setStwOption?.("showExp",on)) a.message.textContent = "暂时无法更新显示设置";
  });
  exp.title = "聊天栏显示经验。最近 20 场在资料显示的战斗统计页";
  const conflict = element("output","野战先逃跑，捉宠请关逃跑",battle,{class:"sa-stw-location"});
  const extra = element("output","",battle,{class:"sa-stw-location"});
  const toggles = element("div","",secondary,{class:"sa-stw-grid"});
  a.reduce = a.policyToggle(toggles,"减少野怪","reduce");
  a.recovery = a.policyToggle(toggles,"自动恢复","recovery");
  a.quickLogToggle = a.policyToggle(toggles,"回放战报","combatLog");
  a.syncClassic = () => {
    if (!a.panel || a.panel.hidden) return;
    const local = a.run && a.run.mode !== "route";
    const index = local ? (a.policy.stationary ? 1 : 2) : 0;
    a.huntStyle.forEach((node,i)=>{
      node.checked = i === index;
      node.disabled = !!(a.serverTask || a.run?.mode === "route" ||
        local && i && (a.run.paused || a.run.mode === "capture"));
    });
    const value = String(stwDelayTicks(a.policy.encounterDelay));
    if (document.activeElement !== wait && wait.value !== value) wait.value = value;
    for (const [node,read] of controls) node.checked = !!read();
    if (a.rightPage !== "general") return;
    const d = a.host.details?.();
    a.syncBattleSwap(d?.pets);
    conflict.hidden = !(a.policy.autoFlee && a.stwHunt);
    extra.hidden = !a.policy.moreInfo || !!a.host.state().battle || !d?.status;
    if (!extra.hidden) {
      const ride = d.pets?.pets?.find(p=>(p.slot??0)===(d.pets?.ride??0));
      const line = x => (x.freeName || x.name) + " " + x.hp + "/" + x.maxHp;
      const text = [d.status,ride].filter(Boolean).map(line).join("\n");
      if (text !== extra.textContent) extra.textContent = text;
    }
  };
}

// #189-1076/1088. Only transfer a validated, portable set of battle
// controls. File selection never grants permission to run anything.
function stwFiles(a, parent) {
  const button = (title, code, description, action) => {
    const b = element("button",title,parent,{type:"button",title:description,"data-stw":"189-"+code});
    b.onclick = action;
  };
  button("存",1076,"保存本服出招方案 JSON（不含自动处置授权）",()=>{
    try {
      const plan = stwPortablePlan({...stwPlan(a),name:"战斗方案"});
      const file = new Blob([JSON.stringify({stw:1,plan})], {type:"application/json"});
      const link = document.createElement("a");
      link.download = "STW.json";
      link.href = URL.createObjectURL(file);
      link.click();
      setTimeout(()=>URL.revokeObjectURL(link.href),10000);
    } catch { a.message.textContent = "保存失败，请检查出招设置。"; }
  });
  const file = element("input","",parent,{type:"file",accept:".json,application/json","aria-label":"读取出招文件"});
  file.hidden = true;
  button("取",1088,"读取网页出招文件，核对后另存为方案",()=>{
    const key = a.key;
    file.value = "";
    file.onchange = async () => {
      const pick = file.files?.[0];
      if (!pick) return;
      try {
        if (pick.size > 65536) throw new Error();
        const raw = JSON.parse(await pick.text());
        if (key !== a.key || a.panel.hidden) return;
        if (raw.stw !== 1) throw new Error();
        const plan = stwPortablePlan(raw.plan);
        const names = new Set((a.policy.stwPlans ?? []).map(p=>p.name));
        const base = plan.name.slice(0,18);
        for (let i=2; names.has(plan.name); i++) plan.name = base + " " + i;
        a.settingsPage = "profiles";
        a.openSettings();
        const data = a.settingsPages.get("profiles").section.querySelector('[aria-label="出招方案文本"]');
        data.value = JSON.stringify({stw:1,plan});
        data.focus();
      } catch { if (key===a.key) a.message.textContent = "请选用本网页保存的 STW 方案文件"; }
    };
    file.click();
  });
  button("声",1087,"查看最近同步的声望与 DP",()=>{
    const status = a.host.stwStatus?.();
    a.message.textContent = status ? "最近同步 · "+status : "人物资料尚未同步";
  });
}

// #188 uses the same material flags and animation as ItemWindow. Keep the
// exact selection until the client sends the skill, including inventory page 3.
function stwWorkshop(a, parent) {
  const root = element("div","",parent,{class:"stw-workshop"});
  const group = stwGroup(root,"合成|料理");
  const pets = stwSelect(group,"宠物","",[],"188-1378");
  const skills = stwSelect(group,"技能","",[],"188-1379");
  // The game needs at least two materials. Use a single compact dropdown
  // with checkboxes so mouse and touch can select several inventory slots.
  const row = element("div","道具",group,{class:"stw-items-row"});
  const menu = element("details","",row,{"data-stw":"188-1527"});
  const summary = element("summary","",menu,{"aria-label":"选择合成或料理道具"});
  const list = element("div","",menu,{class:"stw-materials",role:"group","aria-label":"道具"});
  const start = element("button","开始合成",group,{type:"button","data-stw":"188-1086"});
  start.disabled=true;
  const other = element("fieldset","",root);
  stwQuizControls(a,other);
  const cash = element("div","",other,{class:"stw-place-gold"});
  const place = element("button","放置石头",cash,{type:"button","data-stw":"188-1204",title:"将石币放到地上"});
  const gold = element("input","",cash,{type:"number",min:1,step:1,"aria-label":"放置石币数量","data-stw":"188-1198"});
  const status = element("output","",root,{role:"status"});
  const tell = s => {status.textContent=s;};
  const eligible = p => !p.egg && !p.guard && p.state !== "mail" && p.hp>0 && p.feedGuard &&
    p.skills?.some(sk=>[200,201].includes(sk.id));
  let roster=[], options=[], picks=[], key, floor;
  const current = () => leftVisible(a,"secondary") && a.key && a.key===key && a.powered && a.host.state()?.field?.floor===floor;
  const ready = () => current() && !a.teamSession?.permit && stwTeamIdle(a,"workshop") &&
    !a.settings?.open && !a.tasks && !a.info && !a.host.workshopBusy?.();
  const materials = () => {
    const sk = options[skills.value];
    const food = sk?.id===201;
    menu.open=false;
    summary.textContent=summary.title="";
    list.replaceChildren();
    start.disabled=true;
    start.textContent=food?"开始料理":"开始合成";
    picks=[];
    if (!sk) { element("small","没有可用的加工或料理技能",list); return tell(""); }
    const items = stwCareBag(a.host.details()?.inventory?.items ?? []);
    for (const it of items) {
      if (!it.guard || !it.instance || (food ? !(it.flags&4) : !(it.flags&2) || (it.flags&60))) continue;
      const box = stwBox(list,(it.slot-8)+" "+it.name,false,"188-slot-"+it.slot);
      picks.push({it:{...it},box});
      box.onchange=()=>{
        const selected=picks.filter(x=>x.box.checked);
        start.disabled=selected.length<2 || items.length===45;
        summary.textContent=selected.map(x=>x.it.name).join("、");
        summary.title=summary.textContent;
      };
    }
    element("small",items.length===45?"请先空出一格。":picks.length<2?"可用材料不足两格。":"选择至少两格，成败均消耗材料。",list);
    tell("");
  };
  const choose = () => {
    skills.replaceChildren();
    options=(roster[pets.value]?.skills ?? []).filter(s=>[200,201].includes(s.id));
    options.forEach((s,i)=>element("option",s.name,skills,{value:i}));
    skills.value="0";
    materials();
  };
  // Inventory and Pets are replaced on server replies. Avoid serializing
  // all 45 slots every animation frame while the default pane is visible.
  let last, lastPets, lastBag;
  a.syncWorkshop=()=>{
    if (!leftVisible(a,"secondary") || !a.key) return;
    const d=a.host.details?.(), map=a.host.state?.()?.field?.floor;
    const samePlace=key===a.key && floor===map;
    if (samePlace && last && lastPets===d?.pets && lastBag===d?.inventory) return;
    lastPets=d?.pets;
    lastBag=d?.inventory;
    const next=JSON.stringify([(d?.pets?.pets ?? []).filter(eligible).map(p=>[p.slot,p.feedGuard,p.name,p.freeName,p.skills]),
      (d?.inventory?.items ?? []).map(i=>[i.slot,i.instance,i.guard,i.pile,i.flags,i.name])]);
    if (samePlace && next===last) return;
    last=next;
    key=a.key;
    floor=map;
    gold.value="";
    pets.replaceChildren();
    roster=(d?.pets?.pets ?? []).filter(eligible).map(p=>({...p,skills:p.skills.map(s=>({...s}))}));
    roster.forEach((p,i)=>element("option",p.freeName || p.name,pets,{value:i}));
    pets.value="0";
    choose();
  };
  pets.onchange=choose;
  skills.onchange=materials;
  start.onclick=()=>{
    if (!ready()) return tell("请回到空闲地图再操作。");
    const pet=roster[pets.value], sk=options[skills.value], chosen=picks.filter(x=>x.box.checked).map(x=>x.it);
    if (!pet || !sk || chosen.length<2) return;
    const signedKey=key, signedFloor=floor, connection=a.host.guardConnection?.();
    const valid=()=>{
      if (!a.powered || a.key!==signedKey || a.teamSession?.permit || a.careSession?.pending || a.guard || a.drops || a.batchDrop || a.pendingEquip?.length || a.host.guardConnection?.()!==connection ||
          a.host.state()?.field?.floor!==signedFloor || a.host.state()?.battle || a.host.state()?.blocked || a.host.state()?.field?.waitingWarp || a.run || a.serverTask) return false;
      const d=a.host.details();
      const live=d.pets?.pets?.find(p=>(p.slot??0)===(pet.slot??0) && p.feedGuard===pet.feedGuard && eligible(p));
      const bag=stwCareBag(d.inventory?.items ?? []);
      return !!live?.skills.some(s=>(s.slot??0)===(sk.slot??0) && s.id===sk.id) &&
        bag.length<45 && chosen.every(x=>bag.some(y=>y.slot===x.slot && y.instance===x.instance &&
          y.guard===x.guard && y.pile===x.pile && y.flags===x.flags));
    };
    if (!valid()) return tell("请留一空格，并重选宠物和材料。");
    if (!confirm((pet.freeName||pet.name)+" · "+sk.name+"\n"+chosen.map(i=>(i.slot-8)+" "+i.name).join("、")+"\n失败也会消耗材料，继续？")) return;
    if (!ready() || !valid() || !a.host.startMix?.(pet,sk,chosen,valid)) return tell("状态已变化，请重选。");
    start.disabled=true;
    picks.forEach(x=>{x.box.checked=false;});
    summary.textContent=summary.title="";menu.open=false;
    tell("已交给游戏合成，结果以游戏提示为准。");
  };
  place.onclick=()=>{
    if (!ready()) return tell("请回到空闲地图再操作。");
    const n=Number(gold.value), have=a.host.details()?.inventory?.gold, connection=a.host.guardConnection?.();
    if (!Number.isSafeInteger(n) || n<1 || !(n<have)) return tell("请填写正整数，至少留 1 石币。");
    if (!confirm("放到地上 "+n+" 石币？其他玩家也能捡取。")) return;
    if (!ready() || a.host.guardConnection?.()!==connection || a.host.details()?.inventory?.gold!==have || !a.host.placeGold?.(n)) return tell("余额或状态已变，请重新选择。");
    gold.value="";
    tell("已提交放置 "+n+" 石币。");
  };
  a.resetWorkshop=()=>{last=lastPets=lastBag=null;menu.open=false;summary.textContent=summary.title="";start.disabled=true;roster=[];options=[];picks=[];list.replaceChildren();pets.replaceChildren();skills.replaceChildren();gold.value="";tell("");};
}
