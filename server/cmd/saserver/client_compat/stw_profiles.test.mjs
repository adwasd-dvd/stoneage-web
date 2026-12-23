import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
const { FieldAssist, stwDefaults, stwPortablePlan, renderStwProfiles } = await import(pathToFileURL(join(process.env.STONEAGE_ASSIST_MODULES, "assist.js")));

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
  storage.setItem("sa.ai.甲", JSON.stringify({v:2, ...tactics}));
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
  assert.deepEqual(Object.keys(a.tactics), ["first","then","petFirst","petThen"]);
  assert.equal(a.tactics.meat, undefined);
  assert.equal(a.tactics.capture, undefined);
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
  const opts = a.battleOptions({ wild:true });
  assert.equal(opts.stwActions, undefined);
  assert.equal(opts.stw.enabled,true);
  assert.deepEqual(opts.stw.targets.hpItem.team, []);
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

test("early Status migrates once at entry, never on opt-out or under a different name", t => {
  setup(t);
  const original = {v:2, first:{kind:"guard"}, healAt:45, meat:true};
  const writes = [];
  const save = localStorage.setItem;
  localStorage.setItem = (k,v) => { writes.push(k); save(k,v); };
  const host = {waitForPlayer:true, loadTactics: name => JSON.parse(localStorage.getItem("sa.ai." + name))};
  for (const name of ["待选","手动","已登"]) save("sa.ai." + name, JSON.stringify(original));
  const a = new FieldAssist(null,host);
  a.character("待选");
  a.character("已登");
  assert.deepEqual(writes,[]);
  a.enterWorld("已登");
  a.enterWorld("已登");
  assert.deepEqual(writes,["sa.assist.已登.policy"]);
  const first = JSON.parse(localStorage.getItem(writes[0]));
  assert.equal(first.stwActions.first.kind,"guard");
  assert.equal(first.stw.targets.hpItem.hp,45);
  assert.equal(first.stwActions.meat,undefined);
  save("sa.ai.已登", JSON.stringify({v:2, first:{kind:"attack"}, healAt:80}));
  const b = new FieldAssist(null,host);
  b.character("已登");
  b.enterWorld("已登");
  assert.equal(b.policy.stwActions.first.kind,"guard");
  assert.equal(b.policy.stw.targets.hpItem.hp,45);
  const c = new FieldAssist(null,host);
  c.character("手动");
  c.requested = false;
  c.enterWorld("手动");
  assert.deepEqual(c.battleOptions({wild:true}),{});
  assert.deepEqual(writes,["sa.assist.已登.policy"]);
});

test("a restored binding cannot recover hidden duplicate actions or item authorizations", t => {
  const {a} = setup(t);
  const plan = structuredClone(a.policy.stwPlans[0]);
  plan.rules.firstProfession = "#escape";
  plan.actions.first = {kind:"magic",name:"old",target:"enemy"};
  plan.actions.petFirst = {kind:"skill",name:"",target:"owner"};
  plan.actions.meat = true;
  plan.actions.capture = true;
  localStorage.setItem("sa.assist.绑定.policy",JSON.stringify({stwPlans:[plan]}));
  a.character("绑定");
  a.serverTask = {id:"quest:a",state:"running"};
  const active = a.battleOptions({wild:true});
  assert.equal(active.stw.firstProfession,"#escape");
  assert.equal(active.stwActions.first.kind,"auto");
  assert.equal(active.stwActions.petFirst.kind,"auto");
  assert.deepEqual(Object.keys(a.policy.stwPlans[0].actions),["first","then","petFirst","petThen"]);
});

test("only four actions migrate and an edited old record cannot regain control", t => {
  const {a} = setup(t);
  const old = {v:2, capture:true, escape:true, meat:true, healAt:35,
    first:{kind:"guard",name:"",target:"auto"}, petFirst:{kind:"attack",name:"",target:"auto"}};
  localStorage.setItem("sa.ai.丙", JSON.stringify(old));
  let reads = 0;
  a.host.loadTactics = name => {
    reads++;
    assert.equal(name,"丙");
    return structuredClone(old);
  };
  a.character("丙");
  const record = JSON.parse(localStorage.getItem("sa.assist.丙.policy"));
  assert.deepEqual(Object.keys(record.stwActions), ["first","then","petFirst","petThen"]);
  assert.equal(record.stwActions.first.kind,"guard");
  assert.equal(record.stwActions.petFirst.kind,"attack");
  assert.equal(record.stw.targets.hpItem.hp,35);
  assert.equal(a.policy.autoFlee,false);
  assert.equal(a.stwHunt,null);
  assert.deepEqual(JSON.parse(localStorage.getItem("sa.ai.丙")),old);
  a.character("丁");
  old.first.kind = "attack";
  old.healAt = 90;
  localStorage.setItem("sa.ai.丙",JSON.stringify(old));
  a.character("丙");
  assert.equal(reads,1);
  assert.equal(a.policy.stwActions.first.kind,"guard");
  assert.equal(a.policy.stw.targets.hpItem.hp,35);
});

test("new STW profiles keep separate medicine and spirit lines despite the legacy fallback", t => {
  const { a } = setup(t);
  a.host.loadTactics = () => ({healAt:30});
  const lines = () => {
    const {hpItem, hpSpirit, petHeal} = a.policy.stw.targets;
    return [hpItem.hp, hpItem.petHP, hpSpirit.hp, hpSpirit.petHP, petHeal.hp, petHeal.petHP];
  };
  a.character("新");
  assert.deepEqual(lines(),[60,70,50,50,50,50]);
  const r = a.battleOptions({wild:true}).stw;
  assert.deepEqual([r.firstDelay,r.attackDelay,r.minBattle,r.mp,r.bloodMP],[10,0,0,20,30]);
  assert.equal(a.policy.recovery,false);
  assert.equal(localStorage.getItem("sa.assist.新.policy"),null);
  r.firstDelay = r.bloodMP = 0;
  a.savePolicy();
  for (const [i,legacy] of ['{"v":2,"capture":true}', '{"v":2,"healAt":101}', '{"v":2,"healAt":null}', '{'].entries()) {
    localStorage.setItem("sa.ai.残缺"+i,legacy);
    a.character("残缺"+i);
    assert.deepEqual(lines(),[60,70,50,50,50,50]);
    a.character("新");
  }
  localStorage.setItem("sa.ai.旧",JSON.stringify({v:2,healAt:30}));
  a.character("旧");
  assert.deepEqual(lines(),[30,30,30,30,50,50]);
  assert.equal(a.policy.stw.bloodMP,0);
  a.character("新");
  assert.deepEqual(lines(),[60,70,50,50,50,50]);
  assert.equal(a.policy.stw.firstDelay,0);
  assert.equal(a.policy.stw.bloodMP,0);
  localStorage.setItem("sa.ai.关",JSON.stringify({limit:[0],other:[]}));
  a.host.loadTactics = () => ({healAt:0});
  a.character("关");
  assert.equal(a.policy.stw.hpItem,false);
  assert.equal(a.policy.stw.hpSpirit,false);
  localStorage.setItem("sa.assist.仅旧策略.policy","{}");
  a.character("仅旧策略");
  assert.equal(a.policy.stw.bloodMP,0);
});

test("legacy human roles retain the old HP choice without an engine switch", t => {
  const { a } = setup(t);
  localStorage.setItem("sa.ai.丙",JSON.stringify({v:2,healAt:35}));
  a.host.loadTactics = () => ({ healAt:35 });
  a.character("丙");
  const rules = a.battleOptions({wild:true}).stw;
  assert.equal(rules.enabled, true);
  assert.equal(rules.targets.hpItem.hp, 35);
  assert.equal(a.policy.stwField, true);
  assert.equal(a.policy.recovery, false);
  assert.equal(a.battleOptions({pvp:true}).stw, undefined);
  a.policy.stw.enabled = false;
  a.policy.stwField = false;
  a.savePolicy();
  a.character("丁");
  a.character("丙");
  assert.equal(a.battleOptions({wild:true}).stw.targets.hpItem.hp,35);
  assert.equal(a.policy.stwField, true);
});

test("route map overrides are scoped to the running task, honor recovery limits and roll back on pause", t => {
  const { a, page } = setup(t);
  const field = { floor:22 };
  a.host.state = () => ({field});
  const sends = [];
  a.host.configure = m => sends.push(m);
  Object.assign(a.policy, { recovery:true, stwField:true, healHP:42, fieldHPKey:"kept" });
  const plan = a.policy.stwPlans[0];
  plan.field = { healHP:77, petHP:79, rideHP:81, stwMP:30, keepMP:15 };
  page.get("任务中套用当前战外补血和气力数值").children[0].checked = false;
  page.get("地图编号").children[0].value = "22";
  page.get("绑定任务地图").onclick();
  assert.deepEqual(plan.maps, [{id:"quest:a",floor:22}]);
  plan.tasks = [];
  a.serverTask = {id:"quest:a",state:"running"};
  a.syncPolicy();
  assert.equal(sends.at(-1).healHP,77);
  assert.equal(sends.at(-1).fieldHPKey,"kept");
  assert.equal(a.policy.healHP,42);
  assert.ok(a.battleOptions({wild:true}).stwActions);
  a.serverTask.state = "paused";
  a.syncPolicy();
  assert.equal(sends.at(-1).healHP,42);
  a.serverTask.state = "running";
  field.floor = 23;
  a.syncPolicy();
  assert.equal(sends.at(-1).healHP,42);
  assert.equal(a.battleOptions({wild:true}).stwActions,undefined);
  field.floor = 22;
  a.bypassStwPlan();
  a.syncPolicy();
  assert.equal(sends.at(-1).healHP,42);
});

test("sharing carries a strict set of combat controls, no names, task bindings or disposal permissions", async t => {
  const {a} = setup(t);
  const p = a.policy.stwPlans[0];
  p.rules.targets.hpItem.team = [{name:"队友甲",player:true,pet:false}];
  p.rules.release = p.autoMail = p.actions.meat = true;
  const copy = stwPortablePlan(p);
  assert.deepEqual(copy.tasks,[]);
  assert.deepEqual(copy.rules.targets.hpItem.team,[]);
  assert.equal(copy.autoMail,undefined);
  assert.equal(copy.rules.release,undefined);
  assert.equal(copy.actions.meat,undefined);
  assert.deepEqual(stwPortablePlan(JSON.parse(JSON.stringify(copy))),copy);
  p.rules.targets.hpItem.slots = [20];
  assert.throws(()=>stwPortablePlan(p));
  p.rules.targets.hpItem.slots = [];
  p.actions.first.kind = "drop";
  assert.throws(()=>stwPortablePlan(p));
});

test("legacy engine flags cannot bypass STW, customized thresholds survive", t => {
  const {a} = setup(t);
  const old = {...stwDefaults(),enabled:false};
  localStorage.setItem("sa.assist.旧默认.policy", JSON.stringify({stw:old}));
  localStorage.setItem("sa.assist.已定制.policy", JSON.stringify({stw:{...old,mp:41}}));
  a.character("旧默认");
  assert.equal(a.policy.stw.enabled,true);
  a.policy.stw.enabled = false;
  a.savePolicy();
  a.character("已定制");
  assert.equal(a.policy.stw.enabled,true);
  assert.equal(a.policy.stw.mp,41);
  a.character("旧默认");
  assert.equal(a.policy.stw.enabled,true);
});

test("5bd25f951 always gets STW field ordering without granting recovery", t => {
  const { a } = setup(t);
  const target = (hp = 50, petHP = 50) =>
    ({ hp, petHP, self:true, pet:true, any:false, enemy:false, slots:[], team:[] });
  const old = {
    targets:{ first:null, then:null, hpItem:target(60,70), hpSpirit:target(), petHeal:target(),
      reviveItem:target(), reviveSpirit:target() },
    enabled:false, mp:20, mpItem:true, reviveItem:true, reviveSpirit:true,
    hpItem:true, hpSpirit:true, spirit:"", petHeal:0, order:"default", names:[],
    nearLevel:2000, nearBattle:false, nearRide:false, firstCount:0, firstLevel:0, thenCount:0, thenLevel:0,
    petFirstCount:0, petThenCount:0,
  };
  const set = (key, saved) => {
    localStorage.setItem("sa.assist." + key + ".policy", JSON.stringify(saved));
    a.character(key);
  };
  set("旧试玩", {stw:old, stwField:false, recovery:false});
  assert.equal(a.policy.stw.enabled,true);
  assert.equal(a.policy.stwField,true);
  assert.equal(a.policy.recovery,false);
  set("已在恢复", {stw:old, stwField:false, recovery:true});
  assert.equal(a.policy.stw.enabled,true);
  assert.equal(a.policy.stwField,true);
  assert.equal(a.policy.recovery,true);
  set("更早版本", {recovery:true});
  assert.equal(a.policy.stwField,true);
  set("旧名单", {stw:{...old,lockEnabled:false,lockNames:[],fleeEnabled:false,fleeNames:[],fleeUnmounted:false}});
  assert.equal(a.policy.stw.enabled,true);
  set("未知字段", {stw:{...old, extra:true}});
  assert.equal(a.policy.stw.enabled,true);
  set("旧目标", {stw:{...old,targets:{...old.targets,hpItem:target(35,70)}}});
  assert.equal(a.policy.stw.enabled,true);
  assert.equal(a.policy.stw.targets.hpItem.hp,35);
  set("缺字段", {stw:{...old,mp:undefined}});
  assert.equal(a.policy.stw.enabled,true);
});

test("legacy task and shared plans use the same rules and never restore spending permissions", t => {
  const {a} = setup(t);
  const rules = {...stwDefaults(),enabled:false,mp:43};
  const actions = Object.fromEntries(["first","then","petFirst","petThen"].map(k=>
    [k,{kind:"auto",name:"",target:"auto"}]));
  const plan = {name:"旧方案",rules,actions,tasks:["t"]};
  localStorage.setItem("sa.assist.旧版.policy",JSON.stringify({stw:rules,stwPlans:[plan],stwField:false}));
  a.character("旧版");
  a.serverTask = {id:"t", state:"running"};
  assert.equal(a.battleOptions({wild:true}).stw.enabled,true);
  assert.equal(a.battleOptions({wild:true}).stw.mp,43);
  assert.equal(stwPortablePlan(plan).rules.enabled,true);
  assert.equal(a.policy.recovery,false);
  assert.ok(!a.careSession?.enabled?.discard && !a.careSession?.enabled?.release);
  assert.equal(a.battleOptions({watch:true}).stw,undefined);
  localStorage.setItem("sa.assist.坏数据.policy","{bad");
  a.character("坏数据");
  assert.equal(a.battleOptions({wild:true}).stw.enabled,true);
});
