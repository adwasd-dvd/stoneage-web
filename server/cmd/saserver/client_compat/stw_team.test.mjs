import { test } from "node:test";
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { join } from "node:path";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
const { renderStwTeam, stwTeamTick, stwTeamMail, stwTeamChat, stwTeamReset } =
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
    app: { net: { send: m => sent.push([m.t, m.slot]) } },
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
  assert.equal(h.teamJoin(), true);
  party.push({ id: 10 }, { id: 11 });
  assert.equal(h.teamKick(1, 20), false);
  assert.equal(h.teamKick(1, 11), true);
  assert.deepEqual(sent, [["mail", 0, "普通"], ["pet", 0, 2, 11, "附件"], ["join", true], ["PartyKick", 1]]);
});

function fixture(t) {
  class E {
    children = [];
    setAttribute(k, v) { this[k] = v; }
    append(el) { this.children.push(el); }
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
  const card = { name: "乙", used: true, online: 1, slot: 0 }, cards = [card];
  const pet = { slot: 0, hp: 1, name: "乌力", feedGuard: "pet", state: "rest" };
  const item = { slot: 9, flags: 1, guard: "item", name: "气瓶", fieldMPKey: "mp" };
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
