import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
const { FieldAssist, stwDefaults, renderStwProfiles } = await import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));

function setup(t) {
  class El {
    children = [];
    constructor(tag) { this.tag = tag; }
    setAttribute(k, v) { this[k] = v; }
    append(child) { this.children.push(child); }
    replaceChildren() { this.children = []; }
    contains(n) { return n === this || this.children.some(x => x.contains(n)); }
    get(text) { return this.children.flatMap(n => n.textContent === text || n.tag === text ? [n] : []).at(0) ??
      this.children.map(n => n.get(text)).find(Boolean); }
  }
  const storage = new Map(), page = new El("section");
  const saved = { document: globalThis.document, confirm: globalThis.confirm, localStorage: globalThis.localStorage };
  globalThis.document = { createElement: tag => new El(tag) };
  globalThis.confirm = () => true;
  Object.defineProperty(globalThis, "localStorage", { value: storage, configurable: true });
  storage.getItem = k => storage.get(k) ?? null;
  storage.setItem = (k,v) => storage.set(k,v);
  t.after(() => {
    for (const [k, v] of Object.entries(saved)) {
      if (v === undefined) delete globalThis[k];
      else Object.defineProperty(globalThis, k, { value: v, writable: true, configurable: true });
    }
  });
  const guard = { kind: "guard", target: "auto", name: "" };
  let tactics = { first: guard, then: guard, petFirst: guard, petThen: guard, meat: true, capture: true };
  const a = new FieldAssist(null, { loadTactics: () => structuredClone(tactics), saveTactics: v => { tactics = v; } });
  a.character("甲");
  a.settings = { open: true, close() { this.open = false; } };
  a.catalogID = "quest:a";
  a.catalog = [{ id: a.catalogID, native: true, title: "任务" }];
  a.policy.stw = { ...stwDefaults(), enabled: true };
  a.policy.stwAdviceMode = "C";
  renderStwProfiles(page, a);
  page.get("input").value = "练级";
  page.get("保存当前出招和 STW 规则").onclick();
  page.get("绑定到所选任务").onclick();
  return { page, a, tactics };
}

test("bound plans are overlays only for the confirmed task and stop on pause, error or manual override", t => {
  const { a } = setup(t);
  const options = () => a.battleOptions({ wild: true });
  a.policy.stw.mp = 3;
  assert.equal(options().stw.mp, 3);
  a.serverTask = { id: "quest:a", state: "running", requested: true };
  assert.equal(options().stw.mp, 3);
  for (const state of ["running", "paused", "running", "error", "done"]) {
    a.reportTask({ id: "quest:a", state });
    assert.equal(options().stw.mp, state === "running" ? 20 : 3);
    assert.equal(a.policy.stw.mp, 3);
  }
  a.run = { routeID: "quest:a", paused: false };
  assert.equal(options().stw.mp, 20);
  assert.deepEqual(Object.keys(options().stwActions), ["first", "then", "petFirst", "petThen"]);
  a.run.paused = true;
  assert.equal(options().stw.mp, 3);
  a.bypassStwPlan();
  a.run.paused = false;
  assert.equal(options().stw.mp, 3);
});

test("load does not restore spend preferences, grants or stale controls, overwrite revokes binding", t => {
  const { a, page, tactics } = setup(t);
  const old = page.get("载入");
  const [plan] = a.policy.stwPlans;
  assert.equal(plan.stwAdviceMode, undefined);
  assert.equal(plan.actions.meat, undefined);
  a.policy.stw.mp = 3;
  a.policy.stwAdviceMode = "A";
  tactics.meat = tactics.capture = false;
  old.onclick();
  assert.equal(a.policy.stw.mp, 20);
  assert.equal(a.policy.stwAdviceMode, "A");
  assert.equal(a.tactics.meat, false);
  assert.equal(a.tactics.capture, false);
  page.get("保存当前出招和 STW 规则").onclick();
  assert.deepEqual(a.policy.stwPlans[0].tasks, []);
  a.character("乙");
  old.onclick();
  assert.equal(a.policy.stwPlans, undefined);
  a.character("甲");
  assert.equal(a.policy.stwPlans[0].name, "练级");
});

test("a corrupt local record cannot take over a battle, and neither spectator nor PvP uses the bound plan", t => {
  const { a } = setup(t);
  a.serverTask = { id: "quest:a", state: "running" };
  assert.ok(a.battleOptions({ wild: true }).stwActions);
  for (const message of [{ pvp: true }, { watch: true }]) {
    assert.equal(a.battleOptions(message).stwActions, undefined);
    assert.equal(a.battleOptions(message).stw, undefined);
  }
  const policy = a.policy;
  policy.stwPlans[0].tasks = null;
  policy.stw.targets.hpItem.team = [null];
  localStorage.setItem(a.key + ".policy", JSON.stringify(policy));
  a.character("乙");
  a.character("甲");
  a.serverTask = { id: "quest:a", state: "running" };
  assert.equal(a.battleOptions({ wild: true }).stw, undefined);
});

test("retreat plans preview the opt-ins, restore separate lists and never save a battle match", t => {
  const { a, page } = setup(t);
  Object.assign(a.policy.stw, { lockEnabled: true, lockNames: ["甲"], fleeEnabled: true, fleeNames: ["乙"], fleeUnmounted: true });
  a.stwEncounter = { found: true };
  page.get("保存当前出招和 STW 规则").onclick();
  assert.match(page.get("output").textContent, /锁定目标.*甲.*遇敌撤退.*乙.*未乘骑/);
  assert.equal(JSON.stringify(a.policy.stwPlans).includes("found"), false);
  a.policy.stw.lockNames.push("丙");
  a.policy.stw.fleeUnmounted = false;
  page.get("载入").onclick();
  assert.deepEqual(a.policy.stw.lockNames, ["甲"]);
  assert.equal(a.policy.stw.fleeUnmounted, true);
});

test("scene overlays check the opening opponent, map and battle pet, never enter tasks or saved policy", t => {
  const { a, page } = setup(t);
  const field = {floor: 200}, pet = {slot:0, feedGuard:"one", hp:25, name:"乌力"};
  a.host.state = () => ({ field });
  a.host.details = () => ({ pets: {battle:0,pets:[pet]} });
  a.policy.stw.mp = 3;
  page.get("在场敌人").children[0].value = "红虎";
  page.get("只限当前战宠").children[0].checked = true;
  page.get("绑定当前地图").onclick();
  assert.ok(a.stwScene);
  const m = {wild:true, fighters:[{name:"红虎",hp:25,slot:10}]};
  function check(want, extra={}) {
    const start = {...m,...extra};
    a.battleStarted(start,false);
    assert.equal(a.battleOptions(start).stw?.mp, want);
    a.reportBattleEnd(null);
    assert.equal(a.battleOptions(m).stw.mp,3);
  }
  check(20);
  check(3,{fighters:[{name:"红虎",hp:12,slot:2}]});
  check(3,{event:true});
  check(3,{assistTraining:true});
  field.floor=201;
  check(3);
  field.floor=200;
  pet.feedGuard="new";
  check(3);
  a.bypassStwPlan();
  assert.equal(a.stwScene,null);
});
