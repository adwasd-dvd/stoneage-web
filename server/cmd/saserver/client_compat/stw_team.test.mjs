import { test } from "node:test";
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { join } from "node:path";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
const { renderStwTeam, stwTeamRows, stwTeamTick, stwTeamMail, stwTeamChat, stwTeamReset } =
  await import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));

test("STW supplied client host uses native party controls and shares the mail cooldown", () => {
  const main = readFileSync(join(process.env.STONEAGE_ASSIST_MODULES, "main.js"), "utf8");
  const bindings = main.match(/  teamCards: [\s\S]*?(?=\n  petState:)/)?.[0];
  assert.ok(bindings, "served team callbacks");
  const sent = [], card = { slot: 0, used: true, online: 1 }, pet = { slot: 2 }, item = { slot: 11 };
  let chosen = 2;
  const mail = { sentAt: 0, host: {
    mailPet: () => chosen, clearMailPet: () => { chosen = -1; },
    send: (...args) => sent.push(["mail", ...args]), petSend: (...args) => sent.push(["pet", ...args]),
  } };
  let at = 4999;
  const party = [], panel = { canSend: () => true, host: {
    party: v => sent.push(["join", v]), walking: () => false, front: () => ({ battle: false }),
  } };
  const h = runInNewContext("({" + bindings + "})", {
    screen: { panel, menus: { mail, windowOpen: () => false } }, assistFieldReady: () => true,
    performance: { now: () => at }, addressBook: [card], inventory: { items: [item] }, pets: { pets: [pet] },
    party, partyActive: () => party.length > 1, field: { self: { id: 10 } },
    app: { net: { send: m => sent.push(m.t === "PetMail" ? [m.t, m.index, m.pet, m.item, m.text, m.guard] : [m.t, m.slot]) } },
  });
  assert.equal(h.teamPost(card, "普通"), false);
  at = 5000;
  assert.equal(h.teamPost(card, "普通"), true);
  assert.equal(h.teamPost(card, "附件", pet, item), false);
  at = 10000;
  assert.equal(h.teamPost(card, "附件", pet, { ...item }), false);
  assert.equal(chosen, 2);
  assert.equal(h.teamPost(card, "附件", pet, item), true);
  assert.equal(chosen, -1);
  at = 15000;
  assert.equal(h.teamPost(card, "批量", pet, item, "token"), false);
  card.guard = "card";
  pet.feedGuard = "pet";
  item.instance = "stack";
  assert.equal(h.teamPost(card, "批量", pet, item, "token"), true);
  assert.equal(h.teamPost(card, "普通"), false);
  assert.equal(h.teamJoin(), true);
  party.push({ id: 10 }, { id: 11 });
  assert.equal(h.teamKick(1, 20), false);
  assert.equal(h.teamKick(1, 11), true);
  assert.deepEqual(sent, [["mail", 0, "普通"], ["pet", 0, 2, 11, "附件"],
    ["PetMail", 0, 2, 11, "批量", "token"], ["join", true], ["PartyKick", 1]]);
});

function fixture(t) {
  class E {
    children = [];
    setAttribute(k, v) { this[k] = v; }
    append(el) { el.parentElement = this; this.children.push(el); }
    remove() { if (this.parentElement) this.parentElement.children = this.parentElement.children.filter(el => el !== this); }
    get firstElementChild() { return this.children[0]; }
    replaceChildren() { this.children = []; }
    contains(el) { return this === el || this.children.some(x => x.contains(el)); }
    get(label) {
      if (this["aria-label"] === label || this.textContent === label && !this.children.length) return this;
      if (this.textContent === label && this.children[0]?.type === "checkbox") return this.children[0];
      return this.children.map(x => x.get(label)).find(Boolean);
    }
  }
  const saved = { document: globalThis.document, confirm: globalThis.confirm };
  globalThis.document = { createElement: () => new E() };
  globalThis.confirm = () => true;
  t.after(() => {
    for (const [k, v] of Object.entries(saved)) {
      if (v === undefined) delete globalThis[k];
      else globalThis[k] = v;
    }
  });
  const page = new E(), calls = [];
  const self = { id: 1, name: "甲", x: 10, y: 20, dir: 0 };
  const leader = { id: 2, name: "乙", kind: "player", x: 11, y: 20, leader: true };
  const state = { field: { self, actors: new Map([[2, leader]]) } };
  const card = { name: "乙", used: true, online: 1, slot: 0, guard:"card" }, cards = [card];
  const pet = { slot: 0, hp: 1, name: "乌力", feedGuard: "pet", state: "rest" };
  const item = { slot: 9, flags: 1, guard: "item", name: "气瓶", fieldMPKey: "mp", id:123, pile:2, instance:"stack" };
  const details = { party: [], inventory: { items: [item] }, pets: { pets: [pet], ride: -1, battle: -1 } };
  const send = (...args) => { calls.push(args); return true; };
  const a = { key: "甲", settings: { open: true }, policy: {}, savePolicy() {}, host: {
    state: () => state, directions: [[1, 0]], details: () => details, teamReady: () => true,
    teamJoin: () => send("join"), teamKick: (slot, id) => send("kick", slot, id),
    teamCards: () => cards, teamPost: send,
  } };
  renderStwTeam(page, a);
  const click = title => page.get(title).onclick();
  const set = (title, value) => {
    const e = page.get(title);
    if (typeof value === "boolean") e.checked = value;
    else e.value = value;
    e.onchange?.();
  };
  return { a, self, leader, cards, card, state, details, calls, click, set, page, pet, item };
}

test("STW team: only join a unique, correctly named facing leader once", t => {
  const { a, leader, state, calls, click, set } = fixture(t);
  set("指定队长", "乙");
  assert.equal(stwTeamTick(a, 0), false);
  click("等待面前的队长");
  state.field.actors.set(3, { ...leader, id: 3 });
  assert.equal(stwTeamTick(a, 500), false);
  state.field.actors.delete(3);
  leader.battle = 1;
  assert.equal(stwTeamTick(a, 1000), false);
  leader.battle = 0;
  leader.leader = false;
  assert.equal(stwTeamTick(a, 1500), false);
  leader.leader = true;
  assert.equal(stwTeamTick(a, 2000), true);
  assert.equal(stwTeamTick(a, 2500), false);
  assert.deepEqual(calls, [["join"]]);
  click("等待面前的队长");
  set("指定队长", "丙");
  assert.equal(a.teamSession.permit, null);
});

test("STW team: reject stale slots and preserve the leader; deny overrides allow", t => {
  const { a, self, leader, details, calls, click, set } = fixture(t);
  set("允许加入", "甲\n乙");
  set("拒绝加入", "甲\n乙");
  details.party = [leader, self];
  click("移除首位标记者");
  details.party = [self, null, leader];
  globalThis.confirm = () => { details.party[2] = { ...leader, id: 99 }; return true; };
  click("移除首位标记者");
  assert.equal(calls.length, 0);
  globalThis.confirm = () => true;
  click("移除首位标记者");
  assert.deepEqual(calls, [["kick", 2, 99]]);
  assert.equal(a.policy.team.deny, "甲\n乙");
});

test("STW reply: one ordinary exact incoming match from the approved card, never echo data", t => {
  const { a, calls, card, set, click } = fixture(t);
  set("在线收件人", "0");
  set("信件正文", "正在练级");
  click("自动回信一次");
  const mail = { text: "补给吗", index: 0, petSprite: -1 };
  for (const diff of [{ index: 1 }, { text: "补给吗?" }, { petSprite: 7 }])
    stwTeamMail(a, { ...mail, ...diff });
  assert.equal(stwTeamTick(a, 0), false);
  stwTeamMail(a, mail);
  assert.equal(stwTeamTick(a, 500), true);
  stwTeamMail(a, mail);
  assert.equal(stwTeamTick(a, 1000), false);
  assert.deepEqual(calls, [[card, "正在练级"]]);
});

test("STW resupply: no request before shortage; card change, timeout and task entry disarm", t => {
  const { a, calls, cards, card, details, set, click } = fixture(t);
  set("在线收件人", "0");
  click("缺货时求助一次");
  assert.equal(stwTeamTick(a, 0), false);
  details.inventory.items = [];
  assert.equal(stwTeamTick(a, 500), true);
  for (const [activate, reset] of [
    [() => { a.run = {}; }, () => { a.run = null; }],
    [() => { cards[0] = { ...card }; }, () => { cards[0] = card; }],
    [() => { a.teamSession.permit.until = 0; }, () => {}],
  ]) {
    click("缺货时求助一次");
    activate();
    assert.equal(stwTeamTick(a, 1000), false);
    assert.equal(a.teamSession.permit, null);
    reset();
  }
  assert.deepEqual(calls, [[card, "请支援气瓶。"]]);
});

test("STW PetMail: one confirmed stack, rest only, reject stale same-name replacement", t => {
  const { calls, card, details, pet, item, set, click } = fixture(t);
  set("在线收件人", "0");
  set("信件正文", "送气");
  set("休息中的信使", "0");
  set("随信道具", "0");
  pet.state = "standby";
  click("预览并寄送");
  pet.state = "rest";
  globalThis.confirm = () => { details.inventory.items = [{ ...item }]; return true; };
  click("预览并寄送");
  details.inventory.items = [item];
  globalThis.confirm = () => false;
  click("预览并寄送");
  assert.equal(calls.length, 0);
  globalThis.confirm = () => true;
  click("预览并寄送");
  click("预览并寄送");
  assert.deepEqual(calls, [[card, "送气", pet, item]]);
});

test("STW chat: explicit session view only, private buffer clears on logout", t => {
  const { a, self, leader, details, calls, set, page } = fixture(t);
  const msg = { fromId: 2, from: "乙", text: "演练" };
  stwTeamChat(a, msg);
  assert.deepEqual(a.teamSession.lines, []);
  details.party = [self, leader];
  set("本次登录显示最近 20 条", true);
  for (let i = 0; i < 21; i++) stwTeamChat(a, msg);
  stwTeamChat(a, { ...msg, from: "" });
  assert.equal(a.teamSession.lines.length, 20);
  set("显示来源", "队友");
  assert.equal(a.teamSession.view.log.children.length, 19);
  const stale = page.get("自动回信一次");
  stwTeamReset(a);
  stale.onclick();
  assert.equal(a.teamSession, null);
  assert.deepEqual(calls, []);
});

function prepareParcels(t) {
  const f = fixture(t);
  const { details, item, set, click } = f;
  const next = { ...item, slot: 10, instance: "stack2" };
  details.inventory.items.push(next, { ...item, slot: 24, instance: "page2" });
  click("刷新名片和背包");
  set("在线收件人", "0");
  set("休息中的信使", "0");
  set("寄送范围", "1");
  set("最多寄出格数", "2");
  globalThis.confirm = () => { throw Error("no repeated confirmation"); };
  return { ...f, next };
}

test("STW 107 parcels are explicit and sequential, using actual return receipts and send cooldown", t => {
  const { a, card, calls, click, details, pet, item, next } = prepareParcels(t);
  stwTeamMail(a, { text: "请支援气瓶。", index: 0, petSprite: -1 });
  assert.equal(stwTeamTick(a, 0), false);
  click("开始自动寄送");
  assert.equal(a.teamSession.permit.queue.length, 2);
  assert.equal(stwTeamTick(a, 500), true);
  assert.deepEqual(calls[0], [card, "补给", pet, item, "card:pet:stack:item:2/0"]);
  details.inventory.items.shift();
  details.pets.pets = [{ ...pet, state: "mail" }];
  assert.equal(stwTeamTick(a, 1000), false);
  details.pets.pets = [pet];
  assert.equal(stwTeamTick(a, 5000), false);
  assert.equal(stwTeamTick(a, 5500), false);
  assert.equal(stwTeamTick(a, 6000), true);
  assert.deepEqual(calls[1], [card, "补给", pet, next, "card:pet:stack2:item:2/0"]);
  click("停止后续寄送");
  assert.equal(stwTeamTick(a, 11000), false);
  assert.equal(calls.length, 2);
});

test("STW 107 parcels reject changed identities and preserve the threshold across pages", t => {
  const { a, calls, cards, card, click, item, state, pet, set } = prepareParcels(t);
  let now = 0;
  const reject = (obj, key, value) => {
    const old = obj[key];
    click("开始自动寄送");
    assert.ok(a.teamSession.permit);
    obj[key] = value;
    assert.equal(stwTeamTick(a, now += 500), false);
    assert.equal(a.teamSession.permit, null);
    obj[key] = old;
  };
  reject(item, "instance", "swap");
  reject(item, "pile", 3);
  reject(pet, "feedGuard", "another");
  reject(pet, "state", "standby");
  reject(cards, 0, { ...card });
  reject(state, "battle", true);
  reject(a, "stwBattleAt", 1000);
  reject(a, "mapSequence", 1);
  set("每种保留件数", "5");
  click("开始自动寄送");
  assert.equal(stwTeamTick(a, now += 500), false);
  assert.equal(calls.length, 0);
  set("每种保留件数", "4");
  a.run = { mode:"train", paused:true };
  a.stwWatch = {blocked:true};
  click("开始自动寄送");
  assert.equal(stwTeamTick(a, now += 500), true);
  a.run.paused = false;
  assert.equal(stwTeamTick(a, now += 500), false);
  assert.equal(a.teamSession.permit, null);
});

test("STW 107 parcel selection includes all 45 slots in order, never gear or overflow", t => {
  const {a, item, details, click, set} = prepareParcels(t);
  details.inventory.items = Array.from({length:47}, (_,i) =>
    ({...item,slot:54-i,instance:"id"+i}));
  click("刷新名片和背包");
  set("在线收件人", "0");
  set("休息中的信使", "0");
  set("寄送范围", "1");
  set("最多寄出格数", "45");
  click("开始自动寄送");
  assert.deepEqual(a.teamSession.permit.queue.map(i=>i.slot), Array.from({length:45},(_,i)=>i+9));
});

test("STW 107 never retries rejected sends or silently continues a returned parcel", t => {
  const { a, click, calls, details, pet } = prepareParcels(t);
  click("开始自动寄送");
  assert.equal(stwTeamTick(a, 0), true);
  assert.equal(stwTeamTick(a, 8000), false);
  assert.equal(a.teamSession.permit, null);
  click("开始自动寄送");
  assert.equal(stwTeamTick(a, 9000), true);
  details.pets.pets = [{...pet,state:"mail"}];
  stwTeamTick(a, 9500);
  details.pets.pets = [pet];
  assert.equal(stwTeamTick(a, 15000), false);
  assert.equal(a.teamSession.permit, null);
  assert.equal(calls.length, 2);
});

test("STW changing a live parcel selection cancels it; a paused trainer can request missing supplies", t => {
  const { a, click, set, calls, details, card } = prepareParcels(t);
  click("开始自动寄送");
  assert.ok(a.teamSession.permit);
  set("每种保留件数", "2");
  assert.equal(a.teamSession.permit, null);
  a.run = { mode:"train", paused:true };
  a.stwWatch = {blocked:true};
  details.inventory.items = [];
  globalThis.confirm = () => true;
  click("缺货时求助一次");
  assert.equal(stwTeamTick(a, 500), true);
  assert.deepEqual(calls, [[card, "请支援气瓶。"]]);
});

test("STW #153 default reply chooses a single local template, never an incoming command or pet mail", t => {
  const { a, calls, card, set, click, page } = fixture(t);
  a.teamSession.templates = ["稍后再聊", "正在练级"];
  renderStwTeam(page,a);
  assert.equal(page.get("回信模板（每行一条）"),undefined);
  set("在线收件人", "0");
  set("默认回信", "1");
  assert.equal(a.teamSession.defaultReply,"正在练级");
  click("下一封普通信回复一次");
  const msg = {text:"约见",index:0,petSprite:9};
  stwTeamMail(a,msg);
  assert.equal(stwTeamTick(a,0),false);
  stwTeamMail(a,{...msg,petSprite:-1});
  assert.equal(stwTeamTick(a,500),true);
  stwTeamMail(a,{...msg,petSprite:-1});
  assert.equal(stwTeamTick(a,1000),false);
  assert.deepEqual(calls,[[card,"正在练级"]]);
});

test("STW party commands bind one current member and cannot restart a manual pause", t => {
  const {a,self,leader,details,page,set,calls} = fixture(t);
  details.party = [self,leader];
  a.run = {mode:"train", paused:false};
  a.pause = () => { a.run.paused = true; };
  a.resume = () => { a.run.paused = false; };
  function arm() {
    a.settings.open = true;
    renderStwTeam(page,a);
    set("遇敌指令来源","1");
    set("启用队友战斗控制命令",true);
    assert.equal(a.teamSession.control.id,leader.id);
    a.settings.open = false;
  }
  const cmd = (text, extra={}) => stwTeamChat(a,{channel:"party",fromId:2,from:"乙",text:"[队]"+text,...extra});
  cmd("FIGHTSTOP");
  assert.equal(a.run.paused,false);
  arm();
  cmd("FIGHTSTOP",{channel:"world"});
  cmd("FIGHTSTOP",{fromId:3});
  cmd("FIGHTSTOP",{from:"丙"});
  cmd("FIGHTSTOP!");
  assert.equal(a.run.paused,false);
  cmd("FIGHTSTOP");
  assert.equal(a.run.paused,true);
  a.stwWatch = {blocked:true};
  cmd("FIGHTRUN");
  assert.equal(a.run.paused,true);
  a.stwWatch = null;
  cmd("FIGHTRUN");
  assert.equal(a.run.paused,false);
  a.pause();
  cmd("FIGHTRUN");
  assert.equal(a.run.paused,true);
  a.resume();
  a.mapSequence = 1;
  cmd("FIGHTSTOP");
  assert.equal(a.teamSession.control,null);
  arm();
  details.party[1] = {...leader,id:3};
  stwTeamTick(a,100);
  assert.equal(a.teamSession.control,null);
  assert.equal(a.run.paused,false);
  assert.deepEqual(calls,[]);
});

test("STW #142 member controls follow live leadership and reject a changed slot after confirmation", t => {
  const { a,page,self,leader,details,calls,click } = fixture(t);
  a.info = {body:page};
  a.infoTab = "队员管理";
  details.party = [self,leader];
  page.replaceChildren();
  const sync = stwTeamRows(page,a);
  page.get("队员 2 乙").checked=true; page.get("队员 2 乙").onchange();
  click("添加到允许加入名单");
  assert.equal(a.policy.team.allow,"乙");
  const member=page.get("队员 2 乙");member.checked=true;member.onchange();
  click("添加到自动踢除名单");
  assert.equal(a.policy.team.allow,"");
  assert.equal(a.policy.team.deny,"乙");
  globalThis.confirm = () => { details.party[1] = {...leader,id:8}; return true; };
  click("移出队员 乙");
  assert.deepEqual(calls,[]);
  sync();
  globalThis.confirm = () => true;
  click("移出队员 乙");
  assert.deepEqual(calls,[["kick",1,8]]);
  details.party = [leader,self];
  sync();
  assert.equal(page.get("移出队员 乙").disabled,true);
  click("移出队员 乙");
  assert.equal(calls.length,1);
});

test("STW #144 native mailbox keeps history order and unread lamp, requiring the exact letter and contact", () => {
  const main = readFileSync(join(process.env.STONEAGE_ASSIST_MODULES,"main.js"),"utf8");
  const bindings = main.match(/  teamCards: [\s\S]*?(?=\n  petState:)/)?.[0];
  assert.ok(bindings);
  const card = {slot:0,used:true,name:"乙"};
  const letter = {text:"在吗",unread:true}, older = {text:"你好",unread:false};
  const history = [older,letter], lamps = [];
  let saves = 0;
  const mail = {
    key:"sa.mail.甲",open:false,book:[card],history:new Map([[0,history]]),
    host:{lamp:v=>lamps.push(v)},save:()=>saves++,anyUnread:()=>history.some(x=>x.unread),
  };
  const {teamInbox} = runInNewContext("({" + bindings + "})",{
    screen:{menus:{mail}},selfStatus:{name:"甲"},addressBook:[card]
  });
  assert.deepEqual(teamInbox(card),[letter,older]);
  assert.deepEqual(history,[older,letter]);
  mail.key = "sa.mail.丙";
  assert.equal(teamInbox(card),undefined);
  mail.key = "sa.mail.甲";
  assert.equal(teamInbox({...card}),undefined);
  mail.open = true;
  assert.equal(teamInbox(card,letter,"read"),false);
  mail.open = false;
  assert.equal(teamInbox(card,{...letter},"delete"),false);
  assert.equal(saves,0);
  assert.equal(teamInbox(card,letter,"read"),true);
  assert.equal(letter.unread,false);
  assert.equal(teamInbox(card,letter,"read"),true);
  assert.equal(saves,1);
  assert.equal(teamInbox(card,letter,"delete"),true);
  assert.deepEqual(history,[older]);
  assert.equal(saves,2);
  assert.deepEqual(lamps,[false,false]);
});

test("STW #144 reads only by selection and prepares a plain reply without copying or sending", t => {
  const {a,cards,card,click,set,page,calls} = fixture(t);
  a.info = {body:page};
  a.infoTab = "名片来信";
  const letter = {text:"约见",unread:true};
  a.host.teamInbox = (contact,message,action) => {
    if (contact !== cards[0]) return;
    if (!action) return [letter];
    assert.equal(message,letter);
    calls.push(action);
    return true;
  };
  renderStwTeam(page,a,a.infoTab);
  set("人物名片","0");
  assert.deepEqual(calls,[]);
  set("收到的信","0");
  click("回复此信");
  assert.equal(page.get("在线收件人").textContent,"乙");
  assert.equal(page.get("信件正文").value,"");
  assert.equal(page.get("随信道具"),undefined);
  globalThis.confirm = () => { cards[0] = {...card}; return true; };
  click("删除此信");
  assert.deepEqual(calls,["read"]);
});

test("STW #108 requests only below threshold across all bag pages, never for equipped or overflow items", t => {
  const {a,item,details,page,calls,card,click,set} = fixture(t);
  a.info = {body:page};
  a.infoTab = "自动寄气";
  details.inventory.items = [8,53,54].map(slot => ({...item,slot}));
  renderStwTeam(page,a,a.infoTab);
  assert.equal(page.get("寄送范围").value,"3");
  assert.equal(page.get("随信道具"),undefined);
  set("在线收件人","0");
  set("库存少于（件）","2");
  click("缺货时求助一次");
  assert.equal(stwTeamTick(a,0),false);
  details.inventory.items[1].pile = 1;
  assert.equal(stwTeamTick(a,500),true);
  assert.equal(stwTeamTick(a,1000),false);
  assert.deepEqual(calls,[[card,"请支援气瓶。"]]);
});

test("STW #153 bounded exact replies respect cooldown, coalesce bursts and stop on identity drift", t => {
  const {a,page,card,calls,click,set} = fixture(t);
  const incoming = {text:"补给吗",index:0,petSprite:-1};
  set("在线收件人","0");
  set("信件正文","稍后再聊");
  set("匹配回复上限","2");
  page.get("匹配回复上限").oninput();
  click("按上限回复");
  stwTeamMail(a,incoming);
  assert.equal(stwTeamTick(a,0),true);
  stwTeamMail(a,incoming);
  stwTeamMail(a,incoming);
  assert.equal(stwTeamTick(a,500),false);
  assert.equal(stwTeamTick(a,5000),true);
  assert.equal(a.teamSession.permit,null);
  stwTeamMail(a,incoming);
  assert.equal(stwTeamTick(a,10000),false);
  assert.deepEqual(calls,[[card,"稍后再聊"],[card,"稍后再聊"]]);
  click("按上限回复");
  stwTeamMail(a,incoming);
  card.guard = "replacement";
  assert.equal(stwTeamTick(a,10500),false);
  assert.equal(a.teamSession.permit,null);
  assert.equal(calls.length,2);
});

test("107: pickup is manual, unambiguous and rechecked; inquiries fill only a draft", t=>{
  const {a,click,state,calls,page,details}=fixture(t);
  const near=state.field.actors;
  a.host.pickGround=o=>calls.push(o.id);
  click("询问");
  assert.equal(page.get("信件正文").value,"背包还有几个空位？");
  click("买智慧果");
  assert.deepEqual(calls,[]);
  const item={id:3,x:11,y:21,name:"草",kind:"item"};
  near.set(3,item);
  near.set(4,{...item,id:4,x:10,y:20,kind:"gold"});
  click("捡身边物品");
  near.delete(4);
  near.set(5,{...item,id:5,kind:"pet"});
  click("捡身边物品");
  assert.deepEqual(calls,[]);
  near.delete(5);
  click("捡身边物品");
  assert.deepEqual(calls,[3]);
  item.kind="pet";
  const save=globalThis.confirm;
  globalThis.confirm=()=>{near.set(3,{...item});return true;};
  click("捡身边宠物");
  globalThis.confirm=save;
  details.pets.pets=Array(5).fill({});
  click("捡身边宠物");
  assert.deepEqual(calls,[3]);
});

test("142: auto-remove requires explicit leader selection and never retries the same pending member",t=>{
  const {a,self,leader,details,calls,page,set}=fixture(t);
  a.info={body:page}; a.infoTab="队员管理";a.powered=true;
  details.party=[self,leader];a.policy.team={deny:"乙"};
  page.replaceChildren();
  stwTeamRows(page,a);
  stwTeamTick(a,1);
  assert.deepEqual(calls,[]);
  set("使用自动踢除名单",true);
  stwTeamTick(a,502);stwTeamTick(a,1004);
  assert.deepEqual(calls,[["kick",1,2]]);
  details.party=[leader,self];
  stwTeamTick(a,1506);
  assert.equal(a.teamSession.rosterRule,null);
});

test("STW #108 opt-in waits for a report from the named card and sends exactly one guarded batch", t => {
  const {a,page,card,set,click,calls,pet,item} = fixture(t);
  a.settingsPage="supply";
  renderStwTeam(page,a,"自动送气");
  set("在线收件人","0");
  set("休息中的信使","0");
  set("对方空位至少","4");
  click("等待指定名片求助一次");
  const request = {index:0,petSprite:-1,text:"请支援气瓶。可收4格。"};
  for (const diff of [{index:1},{petSprite:1},{text:"请支援气瓶。"},{text:"请支援智慧果。可收4格。"},
    {text:"请支援气瓶。可收3格。"},{text:"请支援气瓶。可收46格。"}]) {
    stwTeamMail(a,{...request,...diff});
    assert.equal(a.teamSession.permit.awaitSupply,"气瓶");
  }
  assert.equal(stwTeamTick(a,0),false);
  stwTeamMail(a,request);
  stwTeamMail(a,request);
  assert.equal(stwTeamTick(a,500),true);
  assert.equal(stwTeamTick(a,1000),false);
  assert.deepEqual(calls,[[card,"补给",pet,item,"card:pet:stack:item:2/0"]]);
  click("停止后续寄送");
  stwTeamMail(a,request);
  assert.equal(stwTeamTick(a,1500),false);
});

test("STW #108 explicitly reporting free slots checks all 45 slots and only requests once", t=>{
  const {a,page,details,card,set,click,calls,item}=fixture(t);
  a.settingsPage="supply";
  renderStwTeam(page,a,"自动送气");
  set("在线收件人","0");
  set("求助时空位至少","45");
  click("主动请求并报空位");
  details.inventory.items=[{...item,slot:53,fieldMPKey:""}];
  assert.equal(stwTeamTick(a,0),false);
  details.inventory.items=[{...item,slot:8}];
  assert.equal(stwTeamTick(a,500),true);
  assert.equal(stwTeamTick(a,1000),false);
  assert.deepEqual(calls,[[card,"请支援气瓶。可收45格。"]]);
});

test("STW #108 changed addressee, attachment or map cancels an armed batch", t=>{
  const {a,page,card,set,click,calls,item}=fixture(t);
  a.settingsPage="supply";
  renderStwTeam(page,a,"自动送气");
  set("在线收件人","0");
  set("休息中的信使","0");
  let now=0;
  for (const [obj,key] of [[card,"guard"],[item,"guard"],[a,"mapSequence"]]) {
    click("等待指定名片求助一次");
    assert.equal(a.teamSession.permit.awaitSupply,"气瓶");
    const before=obj[key];
    obj[key]="changed";
    stwTeamMail(a,{index:0,petSprite:-1,text:"请支援气瓶。可收4格。"});
    assert.equal(stwTeamTick(a,now+=500),false);
    assert.equal(a.teamSession.permit,null);
    obj[key]=before;
  }
  assert.deepEqual(calls,[]);
});
