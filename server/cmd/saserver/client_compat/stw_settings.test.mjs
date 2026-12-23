import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const modules = process.env.STONEAGE_ASSIST_MODULES;
const { stwDefaults, renderStwSettings, renderStwRosters, stwTimedSettings, stwSetHunt, stwSetRoster, stwAttackEnabled, stwChallenge } = await import(modules
  ? pathToFileURL(join(modules, "assist.js")) : "./stw_settings.js");

function setup(t) {
  class El {
    children = [];
    constructor(tag) { this.tag = tag; }
    setAttribute(k, v) { this[k] = String(v); }
    append(child) { child.parent = this; this.children.push(child); }
    replaceChildren() { this.children = []; }
    contains(child) { return child === this || this.children.some(n => n.contains(child)); }
    remove() { this.parent.children = this.parent.children.filter(n => n !== this); }
    focus() {}
    checkValidity() {
      const steps = +this.value / Number(this.step || 1);
      return Math.abs(steps - Math.round(steps)) < 1e-9 && +this.value >= +this.min && +this.value <= +this.max;
    }
    find(test) {
      if (test(this)) return this;
      for (const el of this.children) {
        const match = el.find(test);
        if (match) return match;
      }
    }
  }
  const saved = { document: globalThis.document, element: globalThis.element };
  globalThis.document = { createElement: tag => new El(tag) };
  if (!modules) globalThis.element = (tag, text, parent, attrs = {}) => {
    const el = new El(tag);
    el.textContent = text;
    for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
    parent.append(el);
    return el;
  };
  t.after(() => {
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) delete globalThis[key];
      else globalThis[key] = value;
    }
  });
  const details = { party: [{ name: "甲" }, { name: "乙" }], inventory: { items: [
    { slot: 3, magic: "滋润", magicField: 0, magicFunc: "MAGIC_Recovery" },
    { slot: 9, magic: "未装备", magicField: 0, magicFunc: "MAGIC_Recovery" },
    { slot: 1, magic: "场外", magicField: 2, magicFunc: "MAGIC_Recovery" },
  ] } };
  const page = new El("section");
  const rules = stwDefaults();
  const assist = { key: "甲", host: { details: () => details }, policy: { stw: rules },
    settings: { open: true }, writes: 0, savePolicy() { this.writes++; } };
  renderStwSettings(page, assist);
  renderStwRosters(page, assist);
  const session = assist.key;
  stwTimedSettings(page, assist, () => assist.key === session && assist.settings.open);
  const find = id => page.find(e => e["data-stw"] === id || e["aria-label"] === id);
  const change = (id, v) => {
    const el = find(id);
    if (typeof v === "boolean") el.checked = v;
    else el.value = String(v);
    el.onchange?.();
  };
  return { page, assist, rules, find, change, details };
}

test("STW defaults isolate new profiles and seven target groups", () => {
  const a = stwDefaults();
  assert.equal(a.enabled, true);
  assert.equal(a.targets.first, null);
  assert.equal(a.targets.then, null);
  assert.equal(a.petHeal, 0);
  for (const key of ["hpItem", "hpSpirit", "reviveItem", "reviveSpirit", "petHeal"]) {
    const t = a.targets[key];
    assert.deepEqual([t.self, t.pet, t.any, t.enemy, t.slots, t.team], [true, true, false, false, [], []]);
    assert.deepEqual([t.hp, t.petHP], key === "hpItem" ? [60, 70] : [50, 50]);
    t.slots.push(7);
  }
  assert.deepEqual(stwDefaults().targets.hpItem.slots, []);
});

test("STW-13: cancel never writes, confirm changes just the originating target group", t => {
  const { assist, rules, find, change } = setup(t);
  for (const [id, key] of [[1044, "first"], [1045, "then"], [1054, "hpItem"], [1053, "hpSpirit"],
    [1055, "petHeal"], [1062, "reviveItem"], [1060, "reviveSpirit"]]) {
    const before = structuredClone(rules.targets);
    const writes = assist.writes;
    const edit = () => {
      find("130-" + id).onclick();
      change("151-1245", "slots");
      change("151-1246", true);
      change("151-1265", true);
    };
    edit();
    find("151-2").onclick();
    assert.deepEqual(rules.targets, before);
    assert.equal(assist.writes, writes);
    edit();
    find("151-1").onclick();
    const changed = rules.targets[key];
    assert.equal(assist.writes, writes + 1);
    assert.deepEqual([changed.slots, changed.self, changed.pet], [[0, 19], false, false]);
    assert.deepEqual(rules.targets, { ...before, [key]: changed });
  }
  find("130-1044").onclick();
  change("151-1245", "inherit");
  find("151-1").onclick();
  assert.equal(rules.targets.first, null);
});

test("STW invalid drafts and stale controls cannot write across a character switch or re-open", t => {
  const { page, assist, rules, find, change } = setup(t);
  find("130-1054").onclick();
  change("人物低于 (%)", 101);
  const confirm = find("151-1");
  confirm.onclick();
  assert.equal(assist.writes, 0);
  change("人物低于 (%)", 30);
  assist.key = "乙";
  confirm.onclick();
  assist.key = "甲";
  renderStwSettings(page, assist);
  confirm.onclick();
  assert.equal(rules.targets.hpItem.hp, 60);
  find("130-1054").onclick();
  change("151-1245", "slots");
  find("151-1").onclick();
  assert.equal(assist.writes, 0);
});

test("STW teammate refresh drops departed entries and never transfers consent by row", t => {
  const { rules, find, change, details } = setup(t);
  find("130-1055").onclick();
  change("151-1320", true);
  find("151-1321").onclick();
  change("151-1310", true);
  change("151-1313", true);
  details.party = [{ name: "乙" }, { name: "丙" }];
  find("151-1321").onclick();
  find("151-1").onclick();
  assert.deepEqual(rules.targets.petHeal.team, [{ name: "乙", player: false, pet: true }]);
});

test("STW action gates store actual levels and healing uses only the chosen equipped spell or pet skill", t => {
  const { rules, find, change, details } = setup(t);
  assert.equal(find("stw-enabled"), undefined);
  change("130-1087", 13);
  change("130-1099", 20);
  assert.deepEqual([rules.firstCount, rules.firstLevel, rules.thenCount], [13, 20, 0]);
  assert.deepEqual(find("130-1030").children.map(c => c.value), ["", "滋润"]);
  details.inventory.items = [];
  change("130-1030", "滋润");
  assert.equal(rules.spirit, "");
  change("130-1590", 573);
  assert.equal(rules.petHeal, 573);
  assert.equal(rules.enabled, true);
});

test("STW 189: retreat filters are opt-in, separate from attack order, and cannot write through a stale editor", t => {
  const { rules, find, change, assist } = setup(t);
  assert.deepEqual([rules.lockEnabled, rules.fleeEnabled, rules.fleeUnmounted], [false, false, false]);
  change("锁定宠物名单", "  甲\r\n乙\n\n甲 ");
  change("指定逃跑名单", "丙");
  assert.ok(stwSetRoster(assist, "lockEnabled", true));
  assert.ok(stwSetRoster(assist, "fleeEnabled", true));
  assert.equal(find("189-1463"), undefined, "unmounted escape is only toggled in #189");
  assert.deepEqual([rules.lockNames, rules.fleeNames, rules.names], [["甲", "乙"], ["丙"], []]);
  assert.deepEqual([rules.lockEnabled, rules.fleeEnabled, rules.fleeUnmounted], [true, true, false]);
  assert.equal(find("锁定宠物名单").value, "甲\n乙");
  assert.ok(stwSetRoster(assist, "lockEnabled", false));
  assert.deepEqual(rules.lockNames, ["甲", "乙"]);
  assist.key = "乙";
  change("指定逃跑名单", "丁");
  assert.deepEqual(rules.fleeNames, ["丙"]);
});

test("STW timed spending is opt-in for this character session and never stored with plans", t => {
  const { assist, change, find } = setup(t);
  assert.equal(find("131-1432").checked, false);
  assert.equal(find("131-1515").checked, false);
  change("131-1432", true);
  assert.equal(assist.timedItems.exp.enabled, true);
  assert.equal(assist.writes, 0);
  assert.equal(assist.policy.stw.timedItems, undefined);
  assist.key = "乙";
  change("131-1515", true);
  assert.equal(assist.timedItems.water.enabled, undefined);
});

test("STW #109 only arms populated lists, disabling leaves an editable copy and no active attack target", t => {
  const { assist, rules, find, change } = setup(t);
  for (const flag of ["lockEnabled", "fleeEnabled", "attackEnabled", "autoFlee"]) {
    assert.equal(stwSetRoster(assist, flag, true), false);
  }
  assert.equal(find("189-1462"), undefined);
  assert.equal(find("189-1466"), undefined);
  assert.equal(rules.lockEnabled, false);
  change("锁定宠物名单", "甲");
  assert.equal(stwSetRoster(assist, "lockEnabled", true), true);
  assert.equal(rules.lockEnabled, true);
  change("锁定宠物名单", " ");
  assert.equal(rules.lockEnabled, false);
  change("189-1018", "reverse");
  change("指定攻击名单", " 甲\n乙\n甲 ");
  assert.deepEqual(rules.names, ["甲", "乙"]);
  assert.ok(stwAttackEnabled(rules));
  assert.equal(stwSetRoster(assist, "attackEnabled", false), true);
  assert.deepEqual(rules.names, []);
  assert.equal(stwAttackEnabled(rules), false);
  assert.equal(stwSetRoster(assist, "attackEnabled", true), true);
  assert.deepEqual(rules.names, ["甲", "乙"]);
  change("指定攻击名单", "");
  assert.equal(stwSetRoster(assist, "attackEnabled", true), false);
});

test("STW #1374 only opts in for an existing NPC encounter outside tasks", () => {
  const a = { policy: {} };
  const m = { event:true };
  assert.equal(stwChallenge(a, m), false);
  a.policy.autoChallenge = true;
  assert.equal(stwChallenge(a, m), true);
  assert.equal(stwChallenge(a, {}), false);
  for (const k of ["wild","watch","pvp","assistCapture","assistTraining","assistGuard"])
    assert.equal(stwChallenge(a, {...m,[k]:true}), false);
  for (const k of ["serverTask","run"])
    assert.equal(stwChallenge({...a,[k]:{state:"paused"}}, m), false);
});

test("STW #1016 never touches legacy capture or meat, switching drops release permission", t => {
  const { assist, find, change } = setup(t);
  assist.host.loadTactics = () => assert.fail("must not read the old AI record");
  assist.host.saveTactics = () => assert.fail("must not write the old AI record");
  assert.equal(stwSetHunt(assist, true), false);
  change("抓宠名单", "甲");
  find("189-1016").onclick();
  assert.equal(assist.stwHunt.names[0], "甲");
  const active = assist.stwHunt;
  const s = assist.careSession = {enabled:{release:true, stack:true}, hunt:active, catches:new Map([[0,"serial"]])};
  assert.ok(stwSetHunt(assist, false));
  assert.equal(assist.stwHunt, null);
  assert.equal(assist.stwHuntDraft.names[0], "甲");
  assert.equal(s.catches.size, 0);
  assert.ok(stwSetHunt(assist, true));
  assert.deepEqual(assist.stwHunt, active);
  assert.notEqual(assist.stwHunt, active);
  assert.deepEqual(s.enabled, {release:false, stack:true});
  assert.equal(find("stw-enabled"), undefined);
  find("133-1121").onclick();
  assert.equal(stwSetHunt(assist, true), false);
});

test("STW #130 seconds preserve stored delay units and hunting has session-only consent", t => {
  const { assist, change, find, rules } = setup(t);
  assert.equal(find("stw-enabled"), undefined);
  change("130-1569", 30);
  change("130-1098", 1);
  change("130-1064", 1.2);
  change("130-1101", 20);
  assert.equal(find("stw-firstProfession"), undefined, "no second profession override editor");
  assert.deepEqual([rules.bloodMP, rules.firstDelay, rules.attackDelay, rules.minBattle], [30, 10, 120, 0]);
  assert.deepEqual([rules.firstProfession, rules.thenProfession], ["", ""]);
  change("抓宠名单", "甲\n  乙\n甲");
  find("189-1016").onclick();
  assert.deepEqual(assist.stwHunt.names, ["甲","乙"]);
  change("133-1104", "skip");
  find("189-1016").onclick();
  const active = assist.stwHunt;
  assert.equal(active.stopFull, true);
  assert.deepEqual(active.names, ["甲", "乙"]);
  assert.equal(active.pet, "skip");
  assert.equal(rules.hunt, undefined);
  change("抓宠名单", "");
  find("189-1016").onclick();
  assert.equal(assist.stwHunt, active);
  assist.key = "乙";
  change("抓宠名单", "丙");
  find("189-1016").onclick();
  assert.equal(assist.stwHunt, active);
});

test("STW #133 catch filters are session-only, including name opt-out, HP limit and reversible clearing", t => {
  const { assist, change, find, rules } = setup(t);
  assert.ok(find("133-1102").checked);
  assert.equal(find("stw-clearOthers").checked, false);
  change("133-1102", false);
  assert.ok(find("抓宠名单").disabled);
  change("133-1103", 80);
  change("133-1371", 2);
  change("133-1372", 45);
  change("stw-clearOthers", true);
  find("189-1016").onclick();
  const h = assist.stwHunt;
  assert.deepEqual([h.names, h.lockNames, h.minHP, h.level, h.hp, h.clearOthers], [[], false, 80, 2, 45, true]);
  change("133-1103", -1);
  find("189-1016").onclick();
  assert.equal(assist.stwHunt, h);
  change("133-1102", true);
  change("抓宠名单", "甲");
  find("133-1121").onclick();
  find("133-1121").onclick();
  assert.equal(assist.stwHunt, null);
  assert.equal(find("抓宠名单").value, "");
  assert.equal(rules.hunt, undefined);
  assert.equal(assist.writes, 0);
});

test("STW #1030 duplicate spirits keep the selected equipment slot and reject stale selection", t => {
  const {assist,details,page,rules,find,change}=setup(t);
  details.inventory.items.push({...details.inventory.items[0],slot:0,magicMp:17});
  renderStwSettings(page,assist);
  change("130-1030","@slot:0");
  assert.deepEqual([rules.spirit,rules.spiritSlot],["滋润",1]);
  const writes=assist.writes;
  change("130-1030","@slot:3");
  assert.equal(rules.spiritSlot,4);
  assert.equal(assist.writes,writes+1);
  change("130-1030","@slot:0");
  details.inventory.items[0].magic="另一精灵";
  change("130-1030","@slot:3");
  assert.equal(rules.spiritSlot,1);
  assert.equal(find("130-1030").value,"@slot:0");
  change("130-1030","滋润");
  assert.equal(rules.spiritSlot,0);
});

test("STW #133 combat sheet checks chosen slot and current pet at apply, no silent skill substitution", t => {
  const {assist,details,page,find,change}=setup(t);
  const selected={slot:0,magic:"岩石撞击",magicField:1,magicFunc:"MAGIC_AttMagic",magicTarget:1,magicMp:12};
  details.inventory.items.push(selected,{...selected,slot:1,magicTarget:10});
  const skills=[{id:60,name:"毒攻击",target:1,func:"PETSKILL_StatusChange"},
    {id:573,name:"救援",target:1,func:"PETSKILL_Sacrifice"}];
  details.pets={battle:0,pets:[{slot:0,skills}]};
  renderStwSettings(page,assist);
  const apply=()=>find("189-1016").onclick();
  change("抓宠名单","虎");
  change("stw-huntOrder","slot");
  change("stw-huntPlayer","magic:0");
  assert.ok(!find("stw-huntPlayer").children.some(x=>x.value==="magic:1"));
  assert.ok(!find("133-1104").children.some(x=>x.value==="skill:573"));
  apply();
  const h=assist.stwHunt;
  assert.deepEqual([h.player,h.spell,h.bySlot],["spirit",{name:"岩石撞击",slot:0},true]);
  selected.magic="替换";
  apply();
  assert.equal(assist.stwHunt,h);
  change("stw-huntPlayer","attack");
  change("133-1104","skill:60");
  apply();
  assert.equal(assist.stwHunt,h);
  change("stw-huntPlayer","soften");
  apply();
  const next=assist.stwHunt;
  assert.equal(next.skill,60);
  details.pets.battle=2;
  apply();
  assert.equal(assist.stwHunt,next);
});

test("STW quick clock includes time before the first available menu, even after an ambush", async () => {
  const {stwQuickReady}=await import(modules ? pathToFileURL(join(modules,"assist.js")) : "./stw_settings.js");
  const rules={enabled:true,firstDelay:2,attackDelay:15,minBattle:10};
  const screen={quick:true,quickAt:500,menuAt:1350,aiFirst:true,me:0,fighters:new Map([[19,{hp:1}]])};
  assert.equal(stwQuickReady(screen,1549,rules),false);
  assert.equal(stwQuickReady(screen,1550,rules),true);
  assert.equal(screen.stwStarted,500);
  screen.menuAt=1600;
  screen.aiFirst=false;
  assert.equal(stwQuickReady(screen,1750,rules),true);
});

test("application snapshots all four Lv.1 floors and leaves release disarmed", t => {
  const {assist,find,change} = setup(t);
  change("抓宠名单","乌力");
  const limits = {hp:39,atk:8,def:6,agi:5};
  for (const [key,n] of Object.entries(limits)) change("133-"+key,n);
  change("133-stop",false);
  find("189-1016").onclick();
  assert.deepEqual(assist.stwHunt.limits, limits);
  assert.equal(assist.stwHunt.stopFull,false);
  assert.equal(find("133-release").checked,false);
  assert.equal(find("133-release").disabled,false);
});

test("STW #130 keeps seconds on reopen and stores the original delay units", t => {
  const { page, assist, rules, find, change } = setup(t);
  Object.assign(rules, {firstDelay:10, attackDelay:125, minBattle:0});
  assist.settingsPage = "stw";
  renderStwSettings(page, assist);
  assert.equal(assist.writes, 0);
  assert.equal(find("130-1098").value, "1");
  assert.equal(find("130-1064").value, "1.25");
  change("130-1098",1.2);
  change("130-1064",0.29);
  change("130-1101",10);
  assert.deepEqual([rules.firstDelay, rules.attackDelay, rules.minBattle], [12,29,100]);
  change("130-1098",1.25);
  change("130-1064",10.01);
  assert.equal(find("130-1098").value, "1.2");
  assert.equal(find("130-1064").value, "0.29");
  renderStwSettings(page, assist);
  assert.equal(find("130-1098").value, "1.2");
  assert.equal(find("130-1064").value, "0.29");
  assert.deepEqual([rules.firstDelay, rules.attackDelay], [12,29]);
  change("130-1101",0);
  assert.equal(rules.minBattle,0);
});

test("STW #109 cancel discards order edits, confirm writes one shared roster, stale editors are inert", t => {
  const { assist, change, rules, find } = setup(t);
  change("指定攻击名单", "甲\n乙");
  const writes = assist.writes;
  find("整理指定攻击名单").onclick();
  const list = find("109-1469");
  assert.equal(find("109-1470").disabled, true);
  list.selectedIndex = 1;
  list.onchange();
  find("109-1470").onclick();
  assert.equal(list.children[0].textContent, "乙");
  find("109-2").onclick();
  assert.deepEqual(rules.names, ["甲","乙"]);
  assert.equal(find("109-1469"), undefined);
  assert.equal(assist.writes, writes);
  find("整理指定攻击名单").onclick();
  find("109-1471").onclick();
  find("109-1038").onclick();
  assert.equal(find("109-1450").value, "甲");
  for (const name of ["乙","丙","甲"]) {
    find("109-1450").value = name;
    find("109-1460").onclick();
  }
  find("109-1").onclick();
  assert.deepEqual(rules.names, ["乙","丙","甲"]);
  assert.equal(find("指定攻击名单").value, "乙\n丙\n甲");
  assert.equal(assist.writes, writes + 1);
  find("整理锁定宠物名单").onclick();
  const write = find("109-1").onclick;
  find("109-1450").value = "甲";
  find("109-1460").onclick();
  assist.key = "乙";
  write();
  assert.equal(assist.writes, writes + 1);
});

test("STW #151 absolute target cells retain all four rows when switching modes", t => {
  const { find, change, rules } = setup(t);
  find("130-1054").onclick();
  change("151-1245", "slots");
  for (const [i,name] of [[0,"人物一"],[5,"宠物一"],[10,"敌人一"],[19,"敌人十"]]) {
    const id = "151-" + (1246 + i);
    assert.equal(find(id).parent.textContent, name);
    change(id, true);
  }
  change("151-1245", "allies");
  change("151-1245", "slots");
  find("151-1").onclick();
  assert.deepEqual(rules.targets.hpItem.slots, [0,5,10,19]);
});

test("STW #133 defaults to position and 50%, preserves explicit old settings and protects drafts", t => {
  const { page, assist, change, find } = setup(t);
  change("抓宠名单","甲");
  find("133-growth").onclick(); // navigation would discard unconfirmed edits
  assert.ok(find("抓宠名单"));
  find("189-1016").onclick();
  assert.deepEqual([assist.stwHunt.bySlot, assist.stwHunt.hp], [true,50]);
  change("133-1372",45);
  change("stw-huntOrder","list");
  find("189-1016").onclick();
  renderStwSettings(page, assist);
  assert.deepEqual([find("stw-huntOrder").value, find("133-1372").value], ["list","45"]);
  const opened = [];
  assist.selectSettingsPage = key => opened.push(key);
  assist.settingsPages = new Map([["care",{section:{querySelector:sel => ({click:()=>opened.push(sel)})}}]]);
  find("133-growth").onclick();
  assert.deepEqual(opened, ["care",'[data-stw-section="筛选放宠"]']);
  assert.equal(assist.careSession?.enabled.release, undefined);
});
