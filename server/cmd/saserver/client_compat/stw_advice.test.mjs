import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const modules = process.env.STONEAGE_ASSIST_MODULES;
const ui = await import(modules ? pathToFileURL(join(modules, "assist.js")) : "./stw_advice.js");
const stats = modules ? ui : await import("./stw_stats.js");
const { stwDefaults } = modules ? ui : await import("./stw_settings.js");

function fixture(t, mode = "A") {
  class El {
    children = [];
    append(el) { this.children.push(el); }
    replaceChildren() { this.children = []; }
    contains(el) { return this === el || this.children.some(c => c.contains(el)); }
    setAttribute(k, v) { this[k] = String(v); }
  }
  const saved = { element: globalThis.element, document: globalThis.document, confirm: globalThis.confirm };
  globalThis.document = { createElement: () => new El() };
  globalThis.confirm = () => true;
  if (!modules) globalThis.element = (tag, text, parent, attrs) => {
    const el = Object.assign(new El(), attrs, { textContent: text });
    parent.append(el);
    return el;
  };
  t.after(() => {
    for (const [k, value] of Object.entries(saved)) {
      if (value === undefined) delete globalThis[k];
      else globalThis[k] = value;
    }
  });
  const page = new El();
  const rules = stwDefaults();
  rules.enabled = true;
  const a = { key: "甲", policy: { stw: rules }, settings: { open: true }, writes: 0,
    savePolicy() { this.writes++; ui.invalidateStwAdvice(this); } };
  if (mode !== "A") a.policy.stwAdviceMode = mode;
  ui.renderStwAdvice(page, a);
  const begin = (message = {}) => {
    stats.startStwStats(a, message, false);
    if (!modules) ui.startStwAdvice(a);
  };
  const end = (seq, result = "lose") => {
    const receipt = { seq, result };
    stats.settleStwStats(a, receipt);
    if (!modules) ui.settleStwAdvice(a, receipt);
    ui.syncStwAdvice(a);
  };
  const fight = (seq, result) => { begin(); end(seq, result); };
  return { a, page, rules, target: rules.targets.hpItem, v: a.stwAdviceView, begin, end, fight };
}

test("STW advice defaults to read-only and needs two consecutive verified losses", t => {
  const { a, v, fight, target, begin, end } = fixture(t);
  fight(1);
  end(1);
  assert.equal(a.stwAdvice.offer, null);
  fight(2, "escape");
  fight(3);
  begin({ watch: true });
  end(4);
  fight(5);
  assert.equal(a.stwAdvice.offer, null);
  fight(6);
  assert.match(v.summary.textContent, /60% 提至 65%/);
  assert.equal(v.apply.hidden, true);
  v.apply.onclick();
  assert.equal(target.hp, 60);
  assert.equal(a.writes, 0);
  fight(7, "win");
  assert.equal(a.stwAdvice.offer, null);
});

test("STW advice B applies on confirmation only and records a reversible change", t => {
  const { a, rules, v, fight } = fixture(t, "B");
  const original = structuredClone(rules);
  fight(1);
  fight(2);
  assert.equal(a.writes, 0);
  v.apply.onclick();
  v.apply.onclick();
  assert.equal(a.writes, 1);
  assert.equal(rules.targets.hpItem.hp, 65);
  assert.match(v.history.textContent, /60% → 65%/);
  v.undo.onclick();
  assert.deepEqual(rules, original);
  assert.match(v.history.textContent, /撤回.*65% → 60%/);
  assert.equal(a.writes, 2);
});

test("STW advice C never inherits permission or uses pre-grant fights, then applies once", async t => {
  const { a, v, target, fight, begin, end } = fixture(t, "C");
  fight(1);
  fight(2);
  await Promise.resolve();
  assert.equal(target.hp, 60);
  globalThis.confirm = () => false;
  v.grant.onclick();
  assert.equal(a.stwAdvice.armed, false);
  globalThis.confirm = () => true;
  begin();
  v.grant.onclick();
  end(3);
  fight(4);
  await Promise.resolve();
  assert.equal(target.hp, 60);
  fight(5);
  assert.equal(a.writes, 0, "no synchronous saves in finish");
  await Promise.resolve();
  assert.equal(target.hp, 65);
  assert.equal(a.stwAdvice.armed, false);
  fight(6);
  fight(7);
  await Promise.resolve();
  assert.equal(a.writes, 1);
  ui.syncStwAdvice(a);
  v.undo.onclick();
  assert.equal(target.hp, 60);
});

test("STW advice ignores old offers and never overwrites manual edits on undo", t => {
  const { a, v, target, fight, begin, end } = fixture(t, "B");
  fight(1);
  fight(2);
  begin();
  v.apply.onclick();
  assert.equal(a.writes, 0);
  end(3);
  v.apply.onclick();
  assert.equal(target.hp, 65);
  target.hp = 51;
  ui.invalidateStwAdvice(a);
  target.hp = 65;
  v.undo.onclick();
  assert.equal(target.hp, 65);
  assert.equal(a.writes, 1);
  fight(4);
  fight(5);
  target.hp = 44;
  v.apply.onclick();
  assert.equal(target.hp, 44);
});

test("STW advice refuses disabled, zero, capped, shared and temporary policies", async t => {
  const { a, rules, target, v, fight } = fixture(t, "C");
  let seq = 0;
  for (const [object, key, value] of [[rules, "enabled", false], [rules, "hpItem", false],
    [target, "hp", 0], [target, "hp", 76], [target, "self", false], [target, "slots", [2]],
    [target, "any", true], [a, "stwTemporary", true]]) {
    const old = object[key];
    object[key] = value;
    v.grant.onclick();
    fight(++seq);
    fight(++seq);
    await Promise.resolve();
    assert.equal(a.writes, 0);
    assert.equal(a.stwAdvice.offer, null);
    object[key] = old;
  }
});

test("STW advice queued changes cannot cross character, profile or battle boundaries", async t => {
  for (const change of [
    a => { a.key = "乙"; ui.clearStwAdvice(a); },
    a => { a.policy.stw = structuredClone(a.policy.stw); },
    a => { a.stwTemporary = true; },
    a => { a.policy.stw.targets.hpItem.hp = 32; },
    a => { stats.resetStwStats(a); },
    a => { stats.startStwStats(a, {}, false); },
  ]) {
    const { a, v, fight } = fixture(t, "C");
    v.grant.onclick();
    fight(1);
    fight(2);
    change(a);
    await Promise.resolve();
    assert.equal(a.writes, 0);
  }
});

test("STW advice errors leave the battle receipt intact and never throw from finish", async t => {
  const { a, v, fight, target } = fixture(t, "C");
  target.hp = 75;
  v.grant.onclick();
  a.savePolicy = () => { throw Error("unavailable"); };
  fight(1);
  fight(2);
  await Promise.resolve();
  assert.equal(target.hp, 75);
  assert.equal(a.stwStats.current.lose, 2);
  assert.equal(a.stwAdvice.armed, false);
  a.policy.stw.bad = a.policy.stw;
  assert.doesNotThrow(() => fight(3));
  assert.equal(a.stwStats.current.lose, 3);
});

test("C only saves after the host leaves the battle and never writes during finish", async t => {
  const { a, v, target, fight } = fixture(t, "C");
  let battle = null;
  a.host = { state: () => ({ battle }) };
  v.grant.onclick();
  fight(1);
  battle = {};
  fight(2);
  assert.equal(a.writes, 0);
  battle = null;
  await Promise.resolve();
  assert.equal(target.hp, 65);
  assert.equal(a.writes, 1);
});
