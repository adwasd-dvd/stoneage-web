import assert from "node:assert/strict";
import { join } from "node:path";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { pathToFileURL } from "node:url";

const modules = process.env.STONEAGE_ASSIST_MODULES;
const { trainingEditor, manualGateHint, rebirthChoices, relatedScriptChoices, materialSourceChoices, FieldAssist, storedRecoveryPolicy, restoreRecoveryPolicy, recoveryChoices, matchesSupply, taskChoices, catalogListed, filterScriptCatalog, fillPrompt, itemDisplayName, itemActionKind, nextPetStatus, petCycle, standbyHint, petStatus, petTransition, parseRoute, quickBattleAction, routeFingerprint, scriptContractView, scriptGapView } = await import(pathToFileURL(join(modules, "assist.js")));
const { smartChoose } = await import(pathToFileURL(join(modules, "aismart.js")));

test("custom training binds goals by slot and asks separately for saved points", () => {
  const before = { document: globalThis.document, confirm: globalThis.confirm };
  const nodes = [];
  globalThis.document = { createElement(tag) {
    const n = { tag, style: {}, setAttribute(k, v) { this[k] = String(v); }, append() {} };
    nodes.push(n);
    return n;
  } };
  try {
    const details = { status: { level: 48, points: 7 }, pets: { pets: [
      { slot: 3, name: "甲", level: 9 }, { slot: 1, name: "乙", level: 7 },
    ] } };
    const editor = trainingEditor(details);
    const [human, a, b, saved] = nodes.filter(n => n.type === "checkbox");
    const [level, pa, pb, vit, str, tgh, dex] = nodes.filter(n => n.type === "number");
    const mode = nodes.find(n => n.tag === "select");
    const toggle = (n, checked) => { n.checked = checked; n.onchange?.(); };
    level.value = "55";
    assert.deepEqual(editor.read(details), { trainGoals: [55, 0, 0, 0, 0, 0] });
    toggle(human, false);
    assert.throws(() => editor.read(details), /勾选/);
    toggle(a, true);
    pa.value = "20";
    assert.deepEqual(editor.read(details).trainGoals, [0, 0, 0, 0, 20, 0]);
    toggle(b, true);
    pb.value = "15";
    assert.deepEqual(editor.read(details).trainGoals, [0, 0, 15, 0, 20, 0]);
    toggle(human, true);
    mode.value = "custom";
    mode.onchange();
    [vit.value, str.value, tgh.value, dex.value] = ["2", "3", "0", "1"];
    assert.deepEqual(editor.read(details), { trainGoals: [55, 0, 15, 0, 20, 0], trainStats: [2, 3, 0, 1] });
    saved.checked = true;
    globalThis.confirm = () => false;
    assert.equal(editor.read(details), null);
    globalThis.confirm = () => true;
    assert.equal(editor.read(details).trainSaved, 7);
    pa.value = "9";
    assert.throws(() => editor.read(details), /目标等级/);
    details.pets.pets[0].name = "丙";
    assert.throws(() => editor.read(details), /已变化/);
  } finally {
    Object.assign(globalThis, before);
  }
});

// Answer a plain request as the server does, with the number it came with. With
// none on its way the list names no request.
const listed = (assist, rows, handoffs) => assist.setCatalog(rows, handoffs, assist.catalogAsked || undefined);

const earlyZone = { id: "fishing-training-zone-478", title: "渔村练级", native: true, goldBudget: 2000, earlyFieldRecoveryId: "offer-1" };

function earlyRecoveryHarness(t, row = earlyZone, answer = () => true) {
  const { assist } = harness();
  catalogChecks(t, assist, row);
  globalThis.document = { createElement: tag => ({ tag, style: {}, children: [], setAttribute(k, v) { this[k] = String(v); }, append(n) { this.children.push(n); } }) };
  const sent = [], nodes = [];
  Object.assign(assist, { show() {}, render() {}, setFirstPart() {}, manualRoute: { setAttribute() {} },
    catalogDetails: { replaceChildren() { nodes.length = 0; }, append(n) { nodes.push(n); } } });
  assist.host.controlTask = cmd => sent.push(cmd);
  assist.host.details = () => ({ status: { name: "甲", level: 10 }, pets: { pets: [] } });
  Object.assign(assist.policy, { recovery: true, medicine: true, spirits: true, pauseEncounterHP: 0 });
  assist.policyState = "applied"; // in the world, with the login settings confirmed on this link
  assist.policyLink = null;
  assist.renderCatalog = () => assist.describeCatalog();
  assist.describeCatalog();
  // refresh stands for the server's next AssistCatalog, with or without a new offer.
  // It answers the settings sent before that catalog first, on one ordered link.
  const applied = (ok = true, recoveryPolicyId = assist.policyId) => assist.reportPolicy({ recoveryPolicyId, applied: ok });
  const refresh = (...rows) => { if (assist.policyState === "pending") applied(); listed(assist, rows); };
  let offer = 1;
  return { assist, sent, refresh, applied, prompts: withConfirm(t, answer), noted: () => !assist.earlyRecovery.note.hidden,
    ended() { assist.serverTask = null; row = { ...row, earlyFieldRecoveryId: "offer-" + ++offer }; refresh(row); return row; },
    shown: () => nodes.some(n => n.className === "sa-early-recovery" && !n.hidden),
    box: () => assist.earlyRecovery?.box, text: () => assist.earlyRecovery.root.children.map(n => n.textContent).join("") };
}

test("early field recovery is off by default and declining it still starts training", t => {
  const h = earlyRecoveryHarness(t);
  assert.ok(h.shown());
  assert.ok(!h.box().checked);
  assert.match(h.text(), /默认不勾.*85%.*指定气瓶.*更早用掉/s);
  assert.match(h.text(), /不勾也能开练.*只对这次开练有效，不包含诊费授权/s);
  h.assist.startNative(earlyZone);
  assert.equal(h.sent.length, 1);
  assert.equal(h.sent[0].action, "start");
  assert.ok(!Object.hasOwn(h.sent[0], "earlyFieldRecovery"));
});

test("early field recovery and clinic payment are separate choices", t => {
  let clinic = true;
  const h = earlyRecoveryHarness(t, earlyZone, () => clinic);
  h.assist.startNative(earlyZone);
  assert.deepEqual([h.sent[0].confirmGold, h.sent[0].earlyFieldRecovery], [true, undefined]);
  const next = h.ended();
  clinic = false;
  h.box().checked = true;
  h.assist.startNative(next);
  assert.deepEqual([h.sent[1].confirmGold, h.sent[1].goldLimit, h.sent[1].earlyFieldRecovery], [false, 0, true]);
  assert.equal(h.prompts.length, 2);
  assert.ok(h.prompts.every(text => /医院治疗/.test(text) && !/提前/.test(text)));
});

test("one early recovery choice covers one start, not a restart, resume or repeat", t => {
  const h = earlyRecoveryHarness(t);
  h.box().checked = true;
  h.assist.startNative(earlyZone);
  assert.deepEqual([h.sent[0].earlyFieldRecovery, h.sent[0].earlyFieldRecoveryId], [true, "offer-1"]);
  assert.equal(h.box().checked, false);
  h.assist.startNative(earlyZone);
  assert.ok(!/early/i.test(Object.keys(h.sent[1])));
  for (const state of ["running", "paused"]) {
    h.assist.serverTask = { id: earlyZone.id, state };
    h.refresh({ ...earlyZone }); // a refresh while a task runs offers nothing
    assert.ok(!h.shown(), state);
    h.box().checked = true; // a tick cannot change or outlive the running task
    assert.equal(h.assist.takeEarlyRecovery(earlyZone), "");
  }
  h.ended();
  h.assist.syncEarlyRecovery();
  assert.ok(h.shown());
  assert.ok(!h.box().checked);
  h.box().checked = true;
  h.assist.reportTask({ id: earlyZone.id, title: earlyZone.title, state: "checkpoint", step: 2 });
  h.assist.resumeCheckpoint(0);
  assert.deepEqual(h.sent.at(-1), { action: "resume_checkpoint" });
});

test("cancelling a start drops the early recovery choice while a bad goal keeps it", t => {
  const row = { ...earlyZone, id: "fishing-training-140" };
  const h = earlyRecoveryHarness(t, row);
  let result = null;
  h.assist.trainingForm.read = () => { if (result instanceof Error) throw result; return result; };
  h.box().checked = true;
  assert.equal(h.assist.startNative(row), null);
  assert.equal(h.sent.length, 0);
  assert.equal(h.box().checked, false);
  h.box().checked = true;
  result = new Error("目标等级");
  assert.throws(() => h.assist.startNative(row), /目标等级/);
  assert.equal(h.box().checked, true);
  result = { trainGoals: [20, 0, 0, 0, 0, 0] };
  h.assist.startNative(row);
  assert.equal(h.sent[0].earlyFieldRecovery, true);
  assert.deepEqual(h.sent[0].trainGoals, [20, 0, 0, 0, 0, 0]);
});

test("early recovery survives a redraw but not another script, a closed panel or changed settings", t => {
  const h = earlyRecoveryHarness(t);
  h.box().checked = true;
  h.assist.describeCatalog();
  assert.equal(h.box().checked, true);
  Object.assign(h.assist, { toggle: { setAttribute() {} } });
  h.assist.togglePanel(false);
  assert.equal(h.box().checked, false);
  for (const change of [{ fieldMPKey: "x" }, { keepMP: 5 }, { medicine: false }]) {
    h.box().checked = true;
    Object.assign(h.assist.policy, change);
    assert.equal(h.assist.takeEarlyRecovery(earlyZone), "", JSON.stringify(change));
  }
  h.box().checked = true;
  const other = { ...earlyZone, id: "fishing-training-zone-880" };
  h.assist.catalog = [earlyZone, other];
  h.assist.catalogID = h.assist.catalogSelect.value = other.id;
  h.assist.describeCatalog();
  assert.ok(!h.box().checked);
  h.box().checked = true;
  assert.equal(h.assist.takeEarlyRecovery(earlyZone), "");
});

test("closing and reopening the task window needs a new early recovery choice", t => {
  const h = earlyRecoveryHarness(t);
  const node = () => ({ setAttribute() {}, removeAttribute() {}, append() {}, showModal() { this.open = true; }, close() {}, remove() {} });
  globalThis.document = { createElement: node };
  Object.assign(h.assist, { entered: true, requested: true, settings: { open: false }, hud: node(), routeFields: node(), panelActions: node(),
    startButton: node(), selectPage() {}, gameGuide: { panel: {} }, pages: new Map([["script", { pane: node() }]]) });
  Object.assign(h.assist.panel, node());
  h.assist.openTasks();
  h.box().checked = true;
  h.assist.closeTasks();
  assert.equal(h.box().checked, false);
  h.assist.openTasks();
  h.assist.startNative(earlyZone);
  assert.ok(!Object.hasOwn(h.sent[0], "earlyFieldRecovery"));
});

test("an early recovery choice never follows a character switch", t => {
  const h = earlyRecoveryHarness(t);
  h.box().checked = true;
  h.assist.dropSelection ??= new Set();
  h.assist.key = "sa-assist:甲";
  h.assist.character("乙");
  assert.equal(h.assist.earlyRecovery, null);
  assert.equal(h.assist.takeEarlyRecovery(earlyZone), "");
});

test("reconnecting with the same character needs a new offer and a new choice", t => {
  const h = earlyRecoveryHarness(t);
  h.box().checked = true;
  h.assist.dropSelection ??= new Set();
  h.assist.key = "sa.assist.甲";
  h.assist.character(""); // leaveWorld clears the character first
  h.assist.character("甲");
  assert.equal(h.assist.earlyRecovery, null);
  h.assist.startNative(earlyZone);
  assert.equal(h.sent.length, 0); // the settings confirmed before do not count here
  Object.assign(h.assist, { entered: true, requested: true });
  h.assist.syncPolicy();
  h.assist.startNative(earlyZone);
  assert.equal(h.sent.length, 0);
  h.applied();
  h.assist.startNative(earlyZone);
  assert.equal(h.sent.length, 1);
  assert.ok(!/early/i.test(Object.keys(h.sent.at(-1))));
});

test("early recovery is not offered with recovery off, a pause line, no means or another script", t => {
  for (const change of [{ recovery: false }, { pauseEncounterHP: 65 }, { medicine: false, spirits: false }]) {
    const h = earlyRecoveryHarness(t);
    h.box().checked = true;
    Object.assign(h.assist.policy, change);
    h.assist.describeCatalog();
    assert.ok(!h.shown(), JSON.stringify(change));
    h.box().checked = true; // a stale or scripted tick has no effect
    h.assist.startNative(earlyZone);
    assert.ok(!Object.hasOwn(h.sent[0], "earlyFieldRecovery"));
  }
  const h = earlyRecoveryHarness(t, { id: "quest:haro-herb", title: "草药", native: true });
  assert.ok(!h.shown());
  assert.equal(h.box(), undefined);
});

test("a new catalog offer never inherits the tick given to the old one", t => {
  const h = earlyRecoveryHarness(t);
  const next = { ...earlyZone, earlyFieldRecoveryId: "offer-2" };
  h.box().checked = true;
  h.refresh(next);
  assert.ok(h.shown());
  assert.ok(!h.box().checked);
  assert.ok(h.noted());
  assert.equal(h.sent.length, 0);
  // The player agrees again. Only the current offer goes out, once.
  h.box().checked = true;
  h.box().onchange();
  assert.ok(!h.noted());
  assert.equal(h.assist.takeEarlyRecovery(earlyZone), ""); // a held old row
  h.box().checked = true;
  h.assist.startNative(next);
  assert.deepEqual(h.sent.map(c => c.earlyFieldRecoveryId), ["offer-2"]);
  // An unticked refresh has nothing to report.
  h.refresh({ ...earlyZone, earlyFieldRecoveryId: "offer-3" });
  assert.ok(!h.noted());
});

test("a refused start neither resends its offer nor reuses it before the next catalog", t => {
  const h = earlyRecoveryHarness(t);
  h.assist.show = () => {};
  h.box().checked = true;
  h.assist.startNative(earlyZone);
  h.assist.reportTask({ id: earlyZone.id, title: earlyZone.title, state: "failed", detail: "请刷新后重新选择" });
  assert.equal(h.assist.serverTask, null);
  assert.equal(h.sent.length, 1);
  h.assist.describeCatalog();
  assert.ok(!h.shown()); // same catalog, offer already used
  h.box().checked = true;
  h.assist.startNative(earlyZone);
  assert.ok(!/early/i.test(Object.keys(h.sent[1])));
  h.assist.serverTask = null;
  h.refresh({ ...earlyZone, earlyFieldRecoveryId: "offer-2" });
  assert.ok(h.shown());
  assert.ok(!h.box().checked);
});

test("changing recovery settings fetches a new offer after the settings are sent", t => {
  const h = earlyRecoveryHarness(t);
  const calls = [];
  Object.assign(h.assist, { entered: true, requested: true, key: "sa.assist.甲", panel: { hidden: false, dataset: { scriptVisible: "true" } } });
  h.assist.host.configure = c => calls.push(["config", c.keepMP]);
  h.assist.host.requestCatalog = seq => calls.push(["catalog", seq]);
  h.assist.syncPolicy();
  assert.equal(calls.filter(c => c[0] === "catalog").length, 0);
  calls.length = 0;
  h.box().checked = true;
  h.assist.policy.keepMP = 5;
  h.assist.syncPolicy();
  assert.deepEqual(calls, [["config", 5], ["catalog", -1]]);
  assert.ok(!h.shown()); // the old offer is void
  h.assist.syncPolicy();
  assert.equal(calls.length, 2);
  h.refresh({ ...earlyZone, earlyFieldRecoveryId: "offer-2" });
  assert.ok(h.shown() && h.noted());
  assert.ok(!h.box().checked);
  assert.equal(h.sent.length, 0);
});

// The server applied one round of settings, then the player turned medicine
// off. calls records every message, so a silent resend or start would show.
function policyChange(t) {
  const h = earlyRecoveryHarness(t), calls = [], ids = [];
  const node = () => ({ hidden: true, textContent: "" });
  Object.assign(h.assist, { entered: true, requested: true, key: "sa.assist.甲", panel: { hidden: false, dataset: { scriptVisible: "true" } },
    policyNotice: node(), policyNoticeText: node(), policyReapply: node(), message: node() });
  h.assist.render = () => { h.assist.syncEarlyRecovery(); h.assist.renderPolicyNotice(); };
  h.assist.host.configure = c => { calls.push(["config", c.medicine]); ids.push(c.recoveryPolicyId); };
  h.assist.host.requestCatalog = () => calls.push(["catalog"]);
  h.assist.syncPolicy();
  h.refresh(h.assist.catalog[0]);
  assert.ok(h.shown());
  h.box().checked = true;
  h.assist.policy.medicine = false;
  h.assist.syncPolicy();
  calls.length = 0;
  return { ...h, calls, ids, row: () => h.assist.catalog[0], notice: () => h.assist.policyNotice.hidden ? "" : h.assist.policyNoticeText.textContent,
    button: () => !h.assist.policyNotice.hidden && !h.assist.policyReapply.hidden,
    idle() { for (let i = 0; i < 5; i++) { h.assist.syncPolicy(); h.assist.render(); h.assist.tick(performance.now()); } } };
}
const heldByPolicy = { id: earlyZone.id, title: earlyZone.title, pauseKind: "recovery_policy", detail: "恢复设置未应用" };

test("each round of settings has its own number, and a new connection starts a new series", t => {
  const h = policyChange(t);
  assert.match(h.ids[0], /^[0-9a-f]{32}\.1$/);
  assert.equal(h.ids[1], h.ids[0].replace(/1$/, "2"));
  h.assist.host.connection = () => h; // another link
  h.assist.policy.healHP = 77;
  h.assist.syncPolicy();
  assert.match(h.ids[2], /^[0-9a-f]{32}\.1$/);
  assert.notEqual(h.ids[2], h.ids[0]);
  h.assist.character("");
  assert.deepEqual([h.assist.policyId, h.assist.policyState], ["", ""]);
});

test("the login catalog precedes the first settings, so the offer is fetched once they apply", t => {
  const h = earlyRecoveryHarness(t), calls = [];
  Object.assign(h.assist, { entered: true, requested: true, key: "sa.assist.甲", panel: { hidden: false, dataset: { scriptVisible: "true" } } });
  h.assist.host.requestCatalog = () => calls.push("catalog");
  h.assist.syncPolicy();
  listed(h.assist, [{ ...earlyZone, earlyFieldRecoveryId: undefined }]);
  assert.deepEqual(calls, []);
  h.applied();
  assert.deepEqual(calls, ["catalog"]);
  listed(h.assist, [{ ...earlyZone, earlyFieldRecoveryId: "offer-2" }]);
  for (let i = 0; i < 3; i++) h.assist.syncPolicy();
  assert.ok(h.shown());
  assert.equal(calls.length, 1);
});

test("only the answer to the latest settings confirms them", t => {
  const h = policyChange(t);
  h.applied(true, h.ids[0]); // late
  h.assist.reportPolicy({ applied: true });
  assert.equal(h.assist.policyState, "pending");
  listed(h.assist, [{ ...earlyZone, earlyFieldRecoveryId: "offer-2" }]); // a catalog confirms nothing
  assert.ok(!h.shown());
  h.applied();
  assert.ok(!h.shown()); // that offer came before these settings applied
  listed(h.assist, [{ ...earlyZone, earlyFieldRecoveryId: "offer-3" }]);
  assert.ok(h.shown() && !h.box().checked);
  assert.equal(h.notice(), "");
});

// The panel holds training until the settings are confirmed. forced drops that
// check on one panel only, to see what the command itself still carries and
// how a refusal from the server is shown.
const forced = h => { h.assist.blockedByPolicy = () => false; return h; };

test("forced past the panel, a start before any answer names the settings it relies on and carries no early consent", t => {
  const h = forced(policyChange(t));
  listed(h.assist, [{ ...earlyZone, earlyFieldRecoveryId: "offer-2" }]);
  h.box().checked = true;
  h.assist.startNative(h.row());
  assert.deepEqual([h.sent.length, h.sent[0].recoveryPolicyId, h.sent[0].earlyFieldRecovery], [1, h.ids[1], undefined]);
  h.assist.reportTask({ ...heldByPolicy, state: "stopped" });
  assert.equal(h.assist.serverTask, null);
  assert.match(h.notice(), /没有在服务器生效，请求未执行.*重新应用设置/);
});

test("settings the server did not apply are named, not resent, and block both kinds of start", t => {
  const h = policyChange(t);
  h.applied(false);
  assert.match(h.notice(), /没有在服务器生效/);
  assert.ok(h.button() && !h.shown() && !h.box().checked);
  h.idle();
  for (const checked of [true, false]) {
    h.box().checked = checked;
    assert.equal(h.assist.startNative(h.row()), null);
    assert.match(h.assist.message.textContent, /尚未执行.*重新应用设置/);
  }
  assert.deepEqual([h.calls, h.sent, h.prompts], [[], [], []]);
});

test("settings without any answer are named after a wait, not resent", t => {
  const h = policyChange(t);
  h.assist.tick(performance.now());
  assert.equal(h.notice(), "");
  h.assist.tick(performance.now() + 4000);
  assert.match(h.notice(), /还没收到服务器确认/);
  assert.ok(h.button());
  h.idle();
  assert.deepEqual([h.calls, h.sent], [[], []]);
  h.applied(); // slow, but still the answer to these settings
  assert.equal(h.notice(), "");
});

test("reapplying settings sends them once, starts nothing and needs a new tick", t => {
  const h = policyChange(t);
  h.applied(false);
  h.assist.reapplyPolicy();
  h.assist.reapplyPolicy(); // a double tap
  h.idle();
  assert.deepEqual(h.calls, [["config", false], ["catalog"]]);
  assert.equal(h.ids.length, 3);
  assert.equal(new Set(h.ids).size, 3); // the same settings still get a new number
  assert.match(h.notice(), /正在等待服务器确认/);
  h.applied();
  assert.match(h.notice(), /已生效，没有自动执行任务.*重新勾选/);
  assert.ok(!h.button() && !h.shown());
  h.refresh({ ...earlyZone, earlyFieldRecoveryId: "offer-3" });
  assert.ok(h.shown() && !h.box().checked);
  assert.equal(h.sent.length, 0);
  h.box().checked = true;
  h.assist.startNative(h.row());
  assert.deepEqual([h.sent.length, h.sent[0].earlyFieldRecoveryId, h.sent[0].recoveryPolicyId], [1, "offer-3", h.ids[2]]);
  assert.equal(h.notice(), "");
});

test("a reapplied setting can be refused again without a loop", t => {
  const h = policyChange(t);
  h.applied(false);
  h.assist.reapplyPolicy();
  h.applied(false);
  h.idle();
  assert.equal(h.ids.length, 3);
  assert.equal(h.assist.startNative(h.row()), null);
  h.assist.reapplyPolicy();
  assert.equal(h.ids.length, 4);
  assert.equal(h.sent.length, 0);
});

test("a task held over unapplied settings continues only after reapplying and pressing continue", t => {
  const h = policyChange(t);
  h.applied();
  h.assist.startNative(h.row());
  h.assist.reportTask({ id: earlyZone.id, title: earlyZone.title, state: "running", detail: "" });
  h.sent.length = 0;
  h.assist.policy.spirits = false;
  h.assist.syncPolicy(); // lost on the way
  h.assist.reportTask({ ...heldByPolicy, state: "paused" });
  assert.match(h.notice(), /任务已暂停/);
  h.assist.toggleTaskPause();
  assert.equal(h.sent.length, 0);
  h.assist.reapplyPolicy();
  h.applied();
  h.assist.reportTask({ ...heldByPolicy, state: "paused" }); // the same hold, reported again
  assert.match(h.notice(), /已生效.*再点「继续」/);
  h.idle();
  assert.equal(h.sent.length, 0);
  h.assist.toggleTaskPause();
  assert.deepEqual(h.sent, [{ action: "resume", recoveryPolicyId: h.ids.at(-1) }]);
});

test("a checkpoint the server did not continue is offered again, with no task left showing", t => {
  for (const confirmed of [true, false])
  for (const refusal of [{ pauseKind: "recovery_policy", detail: "设置未生效" }, { title: earlyZone.title, step: 2, detail: "请先恢复原骑宠" }]) {
    const h = policyChange(t);
    if (confirmed) h.applied(); else forced(h);
    h.assist.reportTask({ id: earlyZone.id, title: earlyZone.title, state: "checkpoint", step: 2 });
    assert.ok(h.assist.resumeCheckpoint(0));
    assert.equal(h.assist.serverTask.state, "running");
    h.assist.reportTask({ id: earlyZone.id, state: "checkpoint", ...refusal });
    assert.equal(h.assist.serverTask, null);
    assert.deepEqual([h.assist.checkpointOffer.title, h.assist.checkpointOffer.step, h.assist.checkpointOffer.detail], [earlyZone.title, 2, refusal.detail]);
  }
});

test("a checkpoint notice leaves a task that is really running alone", t => {
  const h = policyChange(t);
  h.applied();
  h.assist.reportTask({ id: earlyZone.id, title: earlyZone.title, state: "checkpoint", step: 2 });
  assert.ok(h.assist.resumeCheckpoint(0));
  h.assist.reportTask({ id: earlyZone.id, title: earlyZone.title, state: "running", detail: "练级中" });
  h.assist.reportTask({ id: earlyZone.id, title: earlyZone.title, state: "checkpoint", step: 2 });
  assert.equal(h.assist.serverTask.detail, "练级中");
});

test("a fill and a checkpoint name the settings too, and wait while those are refused", t => {
  const h = policyChange(t), offer = { id: earlyZone.id, title: earlyZone.title, state: "checkpoint", step: 2 };
  const gap = { ...heldByPolicy, pauseKind: "", state: "paused", detail: "缺药", gaps: [{ kind: "item", text: "药", buyable: true }], fillItems: [1], fillGold: 10, fillOrder: ["药"] };
  h.assist.reportTask({ ...offer, pauseKind: "recovery_policy" });
  assert.equal(h.assist.checkpointOffer.id, earlyZone.id);
  assert.equal(h.assist.resumeCheckpoint(0), null);
  h.assist.reportTask(gap);
  assert.equal(h.assist.fillPausedTask(), null);
  assert.deepEqual([h.sent, h.prompts], [[], []]);
  h.assist.reapplyPolicy();
  h.applied();
  assert.ok(h.assist.fillPausedTask());
  h.assist.serverTask = null;
  assert.ok(h.assist.resumeCheckpoint(0));
  assert.deepEqual(h.sent.map(c => [c.action, c.recoveryPolicyId]), [["fill", h.ids.at(-1)], ["resume_checkpoint", h.ids.at(-1)]]);
});

// The server checks the settings number for its training campaign only. These
// pairs send the same four controls for a quest and for training, and never
// look at the tick box or at the row selected in the catalog.
const herbTask = { id: "quest:haro-herb", title: "塔姆塔姆的草药" };
const herbGap = { gaps: [{ kind: "item", text: "药", buyable: true }], fillItems: [1], fillGold: 10, fillOrder: ["药"] };
const plainZone = { ...earlyZone, earlyFieldRecoveryId: undefined }; // training without an offer
const policyControls = {
  start: (a, task) => a.startNative({ ...task, native: true }),
  "start with a fill": (a, task) => a.startNative({ ...task, native: true, ...herbGap }, true),
  "fill a pause": (a, task) => { a.reportTask({ ...task, ...herbGap, state: "paused", detail: "缺药" }); return a.fillPausedTask(); },
  resume: (a, task) => { a.reportTask({ ...task, state: "paused", pauseKind: "user", detail: "已暂停" }); a.toggleTaskPause(); },
  "resume a checkpoint": (a, task) => { a.reportTask({ ...task, state: "checkpoint", step: 7 }); return a.resumeCheckpoint(0); },
};

for (const [name, control] of Object.entries(policyControls)) {
  test(`refused settings hold training but not a quest: ${name}`, t => {
    // The other kind of script stays selected in the catalog each time.
    for (const [task, selected, sent] of [[herbTask, plainZone, 1], [plainZone, { ...herbTask, native: true }, 0], [earlyZone, earlyZone, 0]]) {
      const h = policyChange(t);
      h.applied(false);
      h.refresh(selected);
      h.calls.length = 0;
      control(h.assist, task);
      assert.equal(h.sent.length, sent, task.id);
      h.idle();
      assert.equal(h.sent.length, sent, "nothing is sent later on its own");
      assert.ok(!h.calls.some(([kind]) => kind === "config"));
      if (sent) assert.ok(!Object.hasOwn(h.sent[0], "earlyFieldRecovery") && h.sent[0].recoveryPolicyId === h.ids.at(-1));
      else assert.match(h.assist.message.textContent, /尚未执行.*重新应用设置/);
      if (sent) assert.equal(h.assist.policyState, "refused"); // a quest does not vouch for the settings
    }
    for (const task of [herbTask, plainZone]) { // the same controls once the settings apply
      const h = policyChange(t);
      h.applied();
      control(h.assist, task);
      assert.equal(h.sent.length, 1, task.id);
    }
  });
}

// Every way the latest settings can be short of confirmed on this connection.
const unconfirmed = {
  "no answer yet": () => {},
  "no answer for a while": h => h.assist.tick(performance.now() + 4000),
  "an answer to older settings": h => h.applied(true, h.ids[0]),
  "an answer with no number": h => h.assist.reportPolicy({ applied: true }),
  "an answer from another series": h => h.applied(true, "f".repeat(32) + ".2"),
  "a newer catalog": h => listed(h.assist, [{ ...earlyZone, earlyFieldRecoveryId: "offer-9" }]),
  "a refusal": h => h.applied(false),
  "a confirmation on another connection": h => { h.applied(); h.assist.host.connection = () => h; },
  "nothing sent yet": h => { h.assist.policyId = h.assist.policyState = ""; },
};
const supplyRun = { id: "native-supply", title: "补给" }; // bought for training, held by the server
// What a held control must leave as it was.
const untouched = a => [a.checkpointOffer, a.serverTask, a.fillPending, a.resumedOffer, a.earlySpent];

for (const [state, reach] of Object.entries(unconfirmed)) {
  for (const [name, control] of Object.entries(policyControls)) {
    test(`training waits for its settings, a quest does not: ${state}, ${name}`, t => {
      for (const [task, sent] of [[plainZone, 0], [earlyZone, 0], [herbTask, 1]]) {
        const h = policyChange(t);
        let moves = 0, before;
        h.assist.host.takeMovement = () => moves++;
        reach(h);
        h.calls.length = 0;
        const report = h.assist.reportTask;
        h.assist.reportTask = m => { report.call(h.assist, m); before = untouched(h.assist); };
        before = untouched(h.assist);
        control(h.assist, task);
        assert.equal(h.sent.length, sent, task.id);
        if (sent) continue;
        untouched(h.assist).forEach((v, i) => assert.equal(v, before[i]));
        assert.deepEqual([moves, h.prompts.length], [0, 0]);
        assert.notEqual(h.assist.serverTask?.state, "running");
        assert.match(h.assist.message.textContent, /^尚未执行/);
        h.idle();
        assert.ok(!h.calls.some(([kind]) => kind === "config"));
        assert.equal(h.sent.length, 0);
      }
    });
  }
}

for (const [name, control] of Object.entries(policyControls)) {
  test(`a held control is not sent by the confirmation, only by pressing again: ${name}`, t => {
    for (const refused of [false, true]) {
      const h = policyChange(t);
      if (refused) h.applied(false);
      control(h.assist, plainZone);
      if (refused) h.assist.reapplyPolicy();
      h.idle();
      control(h.assist, plainZone);
      assert.match(h.assist.message.textContent, /正在等待服务器确认/);
      h.applied();
      h.idle();
      assert.equal(h.sent.length, 0);
      assert.match(h.assist.message.textContent, /已生效.*尚未执行.*再点一次/);
      control(h.assist, plainZone);
      assert.equal(h.sent.length, 1);
      assert.equal(h.sent[0].recoveryPolicyId, h.ids.at(-1));
      assert.ok(!Object.hasOwn(h.sent[0], "earlyFieldRecovery"));
      assert.equal(h.assist.message.textContent, "");
      assert.equal(h.assist.resumeError || "", "");
    }
  });
}

test("a supply run the server held for its settings waits for the confirmation too", t => {
  const held = { ...supplyRun, ...herbGap, pauseKind: "recovery_policy", detail: "设置未生效" };
  const controls = {
    resume: h => { h.assist.reportTask({ ...held, state: "paused" }); return () => h.assist.toggleTaskPause(); },
    fill: h => { h.assist.reportTask({ ...held, state: "paused" }); return () => h.assist.fillPausedTask(); },
    resume_checkpoint: h => { h.assist.reportTask({ ...held, state: "checkpoint", step: 3 }); return () => h.assist.resumeCheckpoint(0); },
  };
  for (const [action, hold] of Object.entries(controls)) {
    for (const wait of [0, 4000]) {
      const h = policyChange(t), press = hold(h), offer = h.assist.checkpointOffer;
      press(); // refused
      h.assist.reapplyPolicy();
      h.assist.tick(performance.now() + wait);
      press(); // no answer yet, or none for a while
      h.applied(true, h.ids[0]);
      press();
      assert.deepEqual([h.sent, h.assist.checkpointOffer], [[], offer], action);
      h.applied();
      h.idle();
      assert.equal(h.sent.length, 0, action);
      press();
      assert.deepEqual(h.sent.map(c => c.action), [action]);
    }
  }
});

test("pausing, stopping and dropping a checkpoint never wait for the settings", t => {
  for (const reach of Object.values(unconfirmed)) {
    const h = policyChange(t);
    reach(h);
    h.assist.reportTask({ ...plainZone, state: "checkpoint", step: 7 });
    h.assist.discardCheckpoint();
    h.assist.reportTask({ ...plainZone, state: "running", detail: "练级中" });
    h.assist.toggleTaskPause();
    assert.deepEqual(h.sent.map(c => c.action), ["discard_checkpoint", "pause"]);
  }
});

test("the checkpoint bar says why continuing was held, and follows the answer", t => {
  const h = policyChange(t);
  h.assist.reportTask({ ...plainZone, state: "checkpoint", step: 7 });
  assert.equal(h.assist.resumeCheckpoint(0), null);
  assert.match(h.assist.resumeError, /正在等待服务器确认/);
  h.assist.tick(performance.now() + 4000);
  assert.match(h.assist.resumeError, /重新应用设置/);
  h.applied();
  assert.match(h.assist.resumeError, /已生效.*再点一次/);
  assert.equal(h.sent.length, 0);
});

test("every training campaign is held, whichever name it runs under", t => {
  for (const id of ["fishing-training-140", "fishing-training-pets-140", "fishing-training-trio-140",
    "fishing-training-zone-478", "fishing-training-pets-zone-478", "fishing-training-trio-zone-478"]) {
    for (const name of ["fill a pause", "resume", "resume a checkpoint"]) {
      const h = policyChange(t);
      h.applied(false);
      policyControls[name](h.assist, { id, title: "练级" });
      assert.equal(h.sent.length, 0, id + name);
    }
  }
  // A supply run bought for training has its own id. The server's pause says it is held.
  const h = policyChange(t), supply = { id: "native-supply", title: "补给", state: "paused", ...herbGap };
  h.assist.reportTask({ ...supply, pauseKind: "recovery_policy", detail: "设置未生效" });
  h.assist.toggleTaskPause();
  assert.equal(h.assist.fillPausedTask(), null);
  assert.equal(h.sent.length, 0);
  h.assist.reapplyPolicy();
  h.applied();
  h.idle();
  assert.equal(h.sent.length, 0);
  h.assist.toggleTaskPause();
  assert.deepEqual(h.sent.map(c => c.action), ["resume"]);
});

test("a quest keeps its own confirmations while the settings are refused", t => {
  const herb = { ...herbTask, native: true, ticket: "塔姆塔姆村单人羽毛", goldBudget: 2000, materialIDs: [2425], materials: ["草药"] };
  const h = policyChange(t);
  h.applied(false);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  assert.equal(h.assist.startNative(herb), null);
  assert.equal(h.assist.startNative({ ...herb, ...herbGap }, true), null);
  h.assist.reportTask({ ...herbTask, ...herbGap, state: "paused", detail: "缺药" });
  assert.equal(h.assist.fillPausedTask(), null);
  assert.equal(prompts.length, 3);
  assert.equal(h.sent.length, 0);
  assert.throws(() => h.assist.startNative({ ...herb, reason: "等级不够" }), /等级不够/);
  h.assist.serverTask = null;
  accept = true;
  h.assist.startNative(herb);
  assert.ok(prompts.length > 4);
  assert.deepEqual([h.sent.length, h.sent[0].confirmTicket, h.sent[0].confirmItems, h.sent[0].goldLimit], [1, true, [2425], 2000]);
  // Continuing asks about the ticket again. Declining it does not use one.
  h.assist.reportTask({ ...herbTask, state: "paused", pauseKind: "user", detail: "已暂停", ticket: "单人羽毛", routeHash: "r" });
  accept = false;
  h.assist.toggleTaskPause();
  assert.deepEqual(h.sent[1], { action: "resume", recoveryPolicyId: h.ids.at(-1) });
});

// The panel is open on a training row that came without an offer, because the
// settings did not allow one when the catalog was sent.
function earlyRecoveryWithoutOffer(t, blocked, row = { ...earlyZone, earlyFieldRecoveryId: undefined }) {
  const h = earlyRecoveryHarness(t, row), calls = [];
  Object.assign(h.assist, { entered: true, requested: true, key: "sa.assist.甲", panel: { hidden: false, dataset: { scriptVisible: "true" } } });
  h.assist.host.configure = c => calls.push(["config", c]);
  h.assist.host.requestCatalog = seq => calls.push(["catalog", seq]);
  Object.assign(h.assist.policy, blocked);
  h.assist.syncPolicy();
  h.refresh({ ...row });
  h.assist.syncPolicy();
  assert.ok(!h.shown());
  calls.length = 0;
  return { ...h, calls, kinds: () => calls.map(c => c[0]) };
}

const earlyRecoveryEnabled = [
  ["field recovery turned on", { recovery: false }, { recovery: true }],
  ["pause line cleared", { pauseEncounterHP: 65 }, { pauseEncounterHP: 0 }],
  ["medicine allowed", { medicine: false, spirits: false }, { medicine: true }],
  ["spirits allowed", { medicine: false, spirits: false }, { spirits: true }],
  ["recovery line raised", { healHP: 0, petHP: 0 }, { healHP: 60 }],
];
for (const [name, before, after] of earlyRecoveryEnabled) {
  test(`an open training row without an offer asks for one once: ${name}`, t => {
    const h = earlyRecoveryWithoutOffer(t, before);
    Object.assign(h.assist.policy, after);
    h.assist.syncPolicy();
    assert.deepEqual(h.kinds(), ["config", "catalog"]);
    assert.ok(h.calls[1][1] < 0); // a plain request
    assert.ok(!h.shown());
    h.assist.syncPolicy();
    h.assist.describeCatalog();
    assert.equal(h.calls.length, 2);
    h.refresh({ ...earlyZone, earlyFieldRecoveryId: "offer-2" });
    h.assist.syncPolicy();
    assert.ok(h.shown());
    assert.ok(!h.box().checked && !h.noted());
    assert.equal(h.calls.length, 2);
    assert.equal(h.sent.length, 0);
    h.box().checked = true;
    h.assist.startNative(h.assist.catalog[0]);
    assert.deepEqual(h.sent.map(c => [c.action, c.earlyFieldRecovery, c.earlyFieldRecoveryId]), [["start", true, "offer-2"]]);
  });
}

test("a server that makes no offers is asked once and training still starts on the default terms", t => {
  for (const [name, before, after] of earlyRecoveryEnabled) {
    const h = earlyRecoveryWithoutOffer(t, before);
    Object.assign(h.assist.policy, after);
    h.assist.syncPolicy();
    for (let i = 0; i < 3; i++) {
      h.refresh({ ...earlyZone, earlyFieldRecoveryId: undefined });
      h.assist.syncPolicy();
      h.assist.describeCatalog();
    }
    assert.deepEqual(h.kinds(), ["config", "catalog"], name);
    assert.ok(!h.shown());
    assert.equal(h.sent.length, 0);
    h.assist.startNative(h.assist.catalog[0]);
    assert.equal(h.sent[0].action, "start");
    assert.ok(!/early/i.test(Object.keys(h.sent[0])));
  }
});

test("settings changed on another script still fetch an offer once training is selected", t => {
  const quest = { id: "quest:haro-herb", title: "草药", native: true };
  for (const offered of [undefined, "offer-1"]) {
    const h = earlyRecoveryWithoutOffer(t, { recovery: false });
    const training = { ...earlyZone, earlyFieldRecoveryId: offered };
    h.refresh(quest, training);
    const select = id => { h.assist.catalogID = h.assist.catalogSelect.value = id; h.assist.describeCatalog(); };
    select(quest.id);
    h.assist.policy.recovery = true;
    h.assist.syncPolicy();
    assert.deepEqual(h.kinds(), ["config"]); // nothing to offer on this row
    select(training.id);
    assert.deepEqual(h.kinds(), ["config", "catalog"]);
    assert.ok(!h.shown());
    select(quest.id);
    select(training.id);
    assert.equal(h.calls.length, 2);
    h.refresh(quest, { ...earlyZone, earlyFieldRecoveryId: "offer-2" });
    assert.ok(h.shown() && !h.box().checked);
    assert.equal(h.calls.length, 2);
    assert.equal(h.sent.length, 0);
  }
});

test("early recovery asks for nothing when it cannot be offered", t => {
  const on = { recovery: true }, off = { recovery: false };
  const change = (h, policy) => { Object.assign(h.assist.policy, policy); h.assist.syncPolicy(); return h.kinds(); };
  const blocked = { ...earlyZone, earlyFieldRecoveryId: undefined, reason: "请先单人" };
  assert.deepEqual(change(earlyRecoveryWithoutOffer(t, off, blocked), on), ["config"]);
  const hidden = earlyRecoveryWithoutOffer(t, off);
  hidden.assist.panel.hidden = true; // opening the panel fetches the catalog
  assert.deepEqual(change(hidden, on), ["config"]);
  const running = earlyRecoveryWithoutOffer(t, off);
  running.assist.serverTask = { id: earlyZone.id, state: "running" };
  assert.deepEqual(change(running, on), ["config"]);
  running.applied(); // the answer arrives while the task still runs
  // The catalog sent when the task ends already follows the new settings.
  running.assist.serverTask = null;
  running.refresh({ ...earlyZone, earlyFieldRecoveryId: "offer-2" });
  assert.ok(running.shown());
  assert.deepEqual(change(running, {}), ["config"]);
  assert.deepEqual(change(earlyRecoveryWithoutOffer(t, off), { petSwap: true }), ["config"]);
  // A second change makes the catalog already on its way out of date too.
  const twice = earlyRecoveryWithoutOffer(t, off);
  change(twice, on);
  assert.deepEqual(change(twice, { keepMP: 5 }), ["config", "catalog", "config", "catalog"]);
});

test("starting one training script uses up the offers beside it", t => {
  const h = earlyRecoveryHarness(t);
  const other = { ...earlyZone, id: "fishing-training-zone-880", earlyFieldRecoveryId: "offer-b" };
  h.refresh(earlyZone, other);
  h.assist.startNative(earlyZone);
  h.assist.serverTask = null;
  h.assist.catalogID = h.assist.catalogSelect.value = other.id;
  h.assist.describeCatalog();
  assert.ok(!h.shown());
});

test("training without a usable offer still starts on the default terms", t => {
  for (const change of [{ earlyFieldRecoveryId: undefined }, { earlyFieldRecoveryId: "" }, { earlyFieldRecoveryId: 7 }]) {
    const row = { ...earlyZone, ...change };
    const h = earlyRecoveryHarness(t, row);
    assert.ok(!h.shown(), JSON.stringify(change));
    h.box().checked = true;
    h.assist.startNative(row);
    assert.equal(h.sent[0].action, "start");
    assert.ok(!/early/i.test(Object.keys(h.sent[0])));
  }
  // A blocked row or a fill order cannot carry the choice.
  const blocked = earlyRecoveryHarness(t, { ...earlyZone, reason: "请先单人" });
  assert.ok(!blocked.shown());
  const row = { ...earlyZone, fillItems: [{ id: 1, count: 1 }], fillGold: 10 };
  const fill = earlyRecoveryHarness(t, row);
  assert.ok(!fill.shown());
  fill.box().checked = true;
  fill.assist.startNative(row, true);
  assert.equal(fill.sent[0].action, "fill");
  assert.ok(!/early/i.test(Object.keys(fill.sent[0])));
});

test("quick battle uses the resolved target and HP, including a guard and a heal", () => {
  const actor = { slot: 0, name: "队长", hp: 45 };
  const enemy = { slot: 10, name: "野怪", hp: 65 };
  const covering = { slot: 11, name: "护卫", hp: 30, rideName: "骑宠", rideHp: 20 };
  const initial = new Map([[0, actor], [10, enemy], [11, covering]]);
  const hit = new Map(initial);
  hit.set(11, { ...covering, hp: 0, rideHp: 10 });
  const attack = quickBattleAction({ kind: "attack", actor: 0, target: 10, combo: true }, initial, hit, 11);
  assert.equal(attack.target, 11);
  assert.match(attack.text, /队长 · 合击 → 护卫 · 护卫 −30 HP · 倒下 · 骑宠 −10 HP/);
  const healed = new Map(hit);
  healed.set(11, { ...hit.get(11), hp: 18 });
  assert.match(quickBattleAction({ kind: "heal", actor: 0, target: 11 }, hit, healed).text, /护卫 \+18 HP/);
  assert.equal(quickBattleAction({ kind: "guard", actor: 0, target: 0 }, healed, healed).text, "队长 · 防御");
  const fly = quickBattleAction({ kind: "attack", actor: 0, target: 10, fly: 2 }, initial, hit, 11);
  assert.equal(fly.target, 11);
  assert.match(fly.text, /护卫 被击飞/);
  const reflected = quickBattleAction({ kind: "attack", actor: 0, target: 10, result: "reflect", fly: 2 }, initial, hit);
  assert.equal(reflected.target, 0);
  assert.match(reflected.text, /队长 被击飞/);
});

test("quick battle shows poison HP and MP against the afflicted fighter", () => {
  const before = new Map([[0, { slot: 0, name: "玩家", hp: 80 }]]);
  const after = new Map([[0, { slot: 0, name: "玩家", hp: 72 }]]);
  const tick = quickBattleAction({ actor: 0, target: -1, kind: "poison", skill: "毒煞", mpDamage: 4 }, before, after);
  assert.equal(tick.target, 0);
  assert.match(tick.text, /玩家 · 毒煞 · 玩家 −8 HP · 玩家 −4 气力/);
});

function harness() {
  const field = {
    floor: 1, self: { x: 4, y: 5, moving: () => false }, target: null,
    plainWalkable: () => true, canStep: () => true, canEnter: () => true,
  };
  const state = { field, battle: null, blocked: false, status: { hp: 100, maxHp: 100 }, slots: true };
  return {
    field, state,
    assist: new FieldAssist(null, { state: () => state, takeMovement() {}, directions: [[1, 0]] }),
  };
}

test("training summary keeps battle totals while travelling and clears on a new session", () => {
  const { assist } = harness();
  const id = "fishing-training-trio-140";
  const title = "人物与双宠同练";
  assist.reportTask({ id, title, state: "running", detail: "10胜 · 战斗入账900 诊费20" });
  assist.reportTask({ id, title, state: "running", detail: "回渔村医院补给" });
  assert.match(assist.trainingSummary, /战斗入账900 诊费20\n回渔村/);
  assist.reportTask({ id, title, state: "done", detail: "三者均已达标 · 战斗入账950 诊费20" });
  assert.match(assist.trainingSummary, /三者均已达标/);
  assist.reportTask({ id, title, state: "running", detail: "前往练级传送员" });
  assert.doesNotMatch(assist.trainingSummary, /战斗入账/);
});

test("training pause, resume, manual movement, and low HP stop", () => {
  const { assist, field, state } = harness();
  assist.start(0);
  assert.deepEqual(field.target, [5, 5]);
  assist.pause();
  assert.equal(field.target, null);
  assist.resume(100);
  assert.deepEqual(field.target, [5, 5]);
  field.target = [2, 5];
  assist.tick(150);
  assert.equal(assist.run, null);
  assert.deepEqual(field.target, [2, 5]);
  field.target = null;
  assist.start(200);
  state.status.hp = 15;
  assist.tick(300);
  assert.equal(assist.status, "体力低于停止阈值");
  assert.equal(field.target, null);
});

test("ticket approval echoes only the displayed capture prompt", (t) => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = command => sent.push(command);
  const before = globalThis.confirm;
  t.after(() => { if (before === undefined) delete globalThis.confirm; else globalThis.confirm = before; });
  for (const routeHash of ["single", "team"]) {
    assist.reportTask({ id: "capture:812", state: "paused", title: "抓宠", ticket: "机票", routeHash });
    globalThis.confirm = () => false;
    assist.toggleTaskPause();
    assert.deepEqual(sent.pop(), { action: "resume" });
    globalThis.confirm = () => true;
    assist.toggleTaskPause();
    assert.deepEqual(sent.pop(), { action: "resume", confirmTicket: true, routeHash });
  }
});

test("a paused native task requests its feather before continuing", (t) => {
  const { assist } = harness();
  const commands = [];
  const prompts = [];
  assist.host.controlTask = (command) => commands.push(command);
  const confirmBefore = globalThis.confirm;
  t.after(() => {
    if (confirmBefore === undefined) delete globalThis.confirm;
    else globalThis.confirm = confirmBefore;
  });
  let approve = false;
  globalThis.confirm = (prompt) => { prompts.push(prompt); return approve; };

  assist.reportTask({ state: "paused", title: "涛之圣石", detail: "等待", ticket: "飞往福尔德的羽毛" });
  assist.toggleTaskPause();
  assert.deepEqual(commands.splice(0), [{ action: "resume" }]);
  assert.match(prompts.pop(), /福尔德/);

  approve = true;
  assist.toggleTaskPause();
  assert.deepEqual(commands, [{ action: "resume", confirmTicket: true }]);
  assert.match(prompts.pop(), /福尔德/);

  assist.reportTask({ state: "running", title: "涛之圣石", detail: "前往下一站" });
  assert.equal(assist.serverTask.title, "涛之圣石");
  assert.equal(assist.serverTask.state, "running");
  assert.equal(commands.length, 1);
  commands.length = 0;

  assist.reportTask({ state: "paused", detail: "已暂停" });
  assist.toggleTaskPause();
  assert.deepEqual(commands.splice(0), [{ action: "resume" }]);
  assert.equal(prompts.length, 0);
});

test("a recoverable pause shows the condition that resumes it by itself", () => {
  const { assist } = harness();
  assist.reportTask({ state: "paused", detail: "人物体力不足，回复后继续", pauseKind: "player_hp", resume: "满足条件后自动继续：人物体力 ≥ 70%" });
  assert.equal(assist.serverTask.detail, "人物体力不足，回复后继续 · 满足条件后自动继续：人物体力 ≥ 70%");
  assist.reportTask({ state: "paused", detail: "已暂停", pauseKind: "user" });
  assert.equal(assist.serverTask.detail, "已暂停");
});

test("a saved encounter point uses the route walker before starting the encounter loop", () => {
  const { assist, field } = harness();
  assist.profile.destination = { floor: 2, x: 7, y: 5 };
  assert.throws(() => assist.start(0), /遇敌地点不在当前/);
  field.floor = 2;
  assist.start(10);
  assert.deepEqual(field.target, [7, 5]);
  assert.match(assist.status, /前往遇敌地点/);
  field.self.x = 7;
  field.target = null;
  assist.tick(20);
  assist.tick(30);
  assert.deepEqual(field.target, [8, 5]);
  assert.equal(assist.status, "正在遇敌");
});

// #670: map-page points keep their map.
const { clearRoutePoints, floorLabel, routeFloorProblem } = await import(pathToFileURL(join(modules, "assist.js")));

test("map-page points keep their map and a route on another map does not end on line 1 (#670)", () => {
  const steps = parseRoute("walkpos 109 51 # 地图 2000 玛丽娜丝渔村\nencounter 1\nend");
  assert.deepEqual([steps[0].floor, steps[0].floorName, steps[0].text], [2000, "玛丽娜丝渔村", "walkpos 109 51"]);
  assert.equal(parseRoute("encounter 1 # 地图 3").at(0).floor, undefined);
  const { assist, field } = harness();
  field.floorName = "凯菈村";
  field.meta = new Map([[2000, { name: "玛丽娜丝渔村" }]]);
  assert.equal(floorLabel(field, 2000), "玛丽娜丝渔村");
  assert.equal(floorLabel(field, 1), "凯菈村");
  assert.equal(floorLabel(field, 7, "旧名"), "旧名");
  assert.equal(floorLabel(field, 8), "地图 8");
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 109 51 # 地图 2000 玛丽娜丝渔村\nencounter 1\nend";
  assert.throws(() => assist.start(0), /选点在 玛丽娜丝渔村（当前在 凯菈村）/);
  assert.equal(assist.run, null);
  assert.notEqual(assist.status, "第 1 行无法到达 109, 51");
  // A point after a map change is checked on that map, not at the start.
  assert.equal(routeFloorProblem(parseRoute("chmap 3 3\nwaitmap 2000\nwalkpos 109 51 # 地图 2000\nend"), field), null);
  field.floor = 2000;
  assist.start(0);
  assert.deepEqual(field.target, [109, 51]);
});

test("a paused route resumed on another map pauses again with the map names (#670)", () => {
  const { assist, field } = harness();
  field.floorName = "玛丽娜丝渔村";
  field.floor = 2000;
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 6 5 # 地图 2000 玛丽娜丝渔村\nwalkpos 7 5 # 地图 2000 玛丽娜丝渔村\nend";
  assist.start(0);
  assist.pause();
  field.floor = 1000;
  field.floorName = "凯菈村";
  assist.floorEntered();
  assist.resume(10);
  assert.ok(assist.run, "the route is kept, not ended");
  assert.equal(assist.run.paused, true);
  assert.match(assist.status, /第 1 行 · 选点在 玛丽娜丝渔村（当前在 凯菈村） · 已暂停/);
  assert.equal(field.target, null);
});

test("old points without a map are unknown: checked here, never ended at once on line 1 (#670)", () => {
  const { assist, field } = harness();
  field.floorName = "凯菈村";
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 109 51\nencounter 1\nend";
  field.plainWalkable = (x) => x !== 109;
  assert.throws(() => assist.start(0), /选点 \(109, 51\) 没有记录地图，在当前地图 凯菈村 走不到.*重置路线/);
  // Walkable but out of reach: the route pauses with the same hint.
  field.plainWalkable = () => true;
  field.canEnter = (x) => x !== 109;
  assist.start(0);
  assert.ok(assist.run?.paused);
  assert.match(assist.status, /第 1 行 · 选点 \(109, 51\) 没有记录地图/);
  // A catalog script keeps its own result.
  assist.finish("待命");
  assist.start(0, "route", "walkpos 109 51\nend");
  assert.equal(assist.status, "第 1 行无法到达 109, 51");
});

// panel gives the route-point controls plain objects so the panel state can
// be read without a page.
function panel(assist) {
  Object.assign(assist, { catalogID: "", routePoints: {}, routePointsText: {}, clearRouteButton: {}, resetRouteButton: {} });
  return () => {
    assist.renderRoutePoints(false);
    return { hidden: assist.routePoints.hidden, text: assist.routePointsText.textContent,
      clear: !assist.clearRouteButton.hidden, reset: !assist.resetRouteButton.hidden };
  };
}

test("clear removes only the map-page points (#670)", (t) => {
  // A map-page point is known by the id the map page issued, never by its
  // text: hand-written lines with the same words, other walks and comments
  // all stay, in their order.
  const point = "walkpos 1 2 # 地图 3 凯菈村 选点:a1";
  const mixed = `walkpos 1 2 # 地图 3 凯菈村\nencounter 1\n${point}\nwalkpos 1 2 # 地图 3 凯菈村\nwalkpos 7 8\n走到 4 5\nmovement.walk_to 6 6\nwalkpos 3 3 # 手写\nwaitbattle\nend`;
  assert.equal(clearRoutePoints(mixed, ["a1"]),
    "walkpos 1 2 # 地图 3 凯菈村\nencounter 1\nwalkpos 1 2 # 地图 3 凯菈村\nwalkpos 7 8\n走到 4 5\nmovement.walk_to 6 6\nwalkpos 3 3 # 手写\nwaitbattle\nend");
  assert.equal(clearRoutePoints(mixed), mixed, "an id the map page did not issue is not a map-page point");
  assert.equal(parseRoute(point)[0].floorName, "凯菈村");
  const old = "walkpos 109 51\nencounter 1\nwaitbattle\nend";
  assert.equal(clearRoutePoints(old, []), old, "old points without a map are not taken for map-page points");
  // Only comments left: the text stays, not the default encounter script.
  assert.equal(clearRoutePoints(`# 我的笔记\n${point}`, ["a1"]), "# 我的笔记");
  assert.equal(clearRoutePoints(point, ["a1"]), "# walkpos X Y\n# waitmap 楼层号\nencounter 1\nwaitbattle\nend");
  const { assist, field } = harness();
  const view = panel(assist);
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 9 9 # 地图 2000 选点:b2\nencounter 1\nend";
  assist.profile.points = ["b2"];
  assert.deepEqual(view(), { hidden: false, text: "已选 1 个点 · 地图 2000", clear: true, reset: false });
  assert.throws(() => assist.start(0), /点「清除选点」后/);
  assist.clearRoute();
  assert.equal(assist.profile.route, "encounter 1\nend");
  assert.deepEqual(assist.profile.points, []);
  assist.start(0);
  assert.ok(assist.run);
  // While a route is paused on the wrong map, clearing ends it.
  assist.finish("待命");
  assist.profile.route = "walkpos 6 5 # 地图 1 选点:c3\nend";
  assist.profile.points = ["c3"];
  assist.start(0);
  assist.pause();
  field.floor = 2000;
  assist.floorEntered();
  assist.resume(10);
  assert.ok(assist.run.paused);
  assist.clearRoute();
  assert.equal(assist.run, null);
  assert.equal(assist.status, "已清除选点");
  // Old points go only with the whole route, after the player confirms.
  const confirmBefore = globalThis.confirm;
  t.after(() => {
    if (confirmBefore === undefined) delete globalThis.confirm;
    else globalThis.confirm = confirmBefore;
  });
  const answers = [false, true];
  globalThis.confirm = () => answers.shift();
  assist.profile.route = old;
  assert.deepEqual(view(), { hidden: false, text: "另有 1 行移动指令不是地图页选点", clear: false, reset: true });
  assist.clearRoute(true);
  assert.equal(assist.profile.route, old);
  assist.clearRoute(true);
  assert.equal(assist.profile.route, "# walkpos X Y\n# waitmap 楼层号\nencounter 1\nwaitbattle\nend");
});

test("each map mismatch names a recovery the panel shows and that works (#670)", (t) => {
  const confirmBefore = globalThis.confirm;
  t.after(() => {
    if (confirmBefore === undefined) delete globalThis.confirm;
    else globalThis.confirm = confirmBefore;
  });
  globalThis.confirm = () => true;
  for (const line of ["chmap 5 5 # 地图 2000", "waitpos 5 5 # 地图 2000", "走到 5 5 # 地图 2000", "movement.walk_to 5 5 # 地图 2000", "walkpos 5 5 # 地图 2000"]) {
    const { assist } = harness();
    const view = panel(assist);
    assist.profile.mode = "route";
    assist.profile.route = `${line}\nwaitmap 2000\nend`;
    assert.throws(() => assist.start(0), /点「重置路线」后/, line);
    assert.equal(view().reset, true, line);
    assert.equal(view().clear, false, line);
    assist.clearRoute(true);
    assert.doesNotThrow(() => assist.start(0), line);
  }
  // A map-page point beside a hand-written line: each gets its own action.
  const { assist } = harness();
  const view = panel(assist);
  const point = "walkpos 9 9 # 地图 2000 选点:d4";
  assist.profile.mode = "route";
  assist.profile.route = `${point}\nwaitpos 4 5 # 地图 1\nend`;
  assist.profile.points = ["d4"];
  assert.throws(() => assist.start(0), /点「清除选点」后/);
  assert.deepEqual([view().clear, view().reset], [true, true]);
  assist.clearRoute();
  assert.equal(assist.profile.route, "waitpos 4 5 # 地图 1\nend", "the hand-written line stays");
  assert.doesNotThrow(() => assist.start(0));
});

// editor gives the profile fields plain objects so readProfile and the map
// page's 添加到脚本 run without a page; edit saves the route text like the
// panel does.
function editor(assist) {
  const value = (v) => ({ value: String(v) });
  Object.assign(assist, {
    mode: value("train"), hp: value(30), name: value(""), level: value(1), captureHp: value(45),
    routeText: value(assist.profile.route), captureFields: {}, catalogSelect: value(""),
  });
  assist.selectPage = assist.describeCatalog = () => {};
  return (route) => {
    assist.routeText.value = route;
    assist.readProfile();
  };
}

test("a deleted map-page point is forgotten, so a hand-written copy stays (#670)", () => {
  const { assist, field } = harness();
  field.floorName = "玛丽娜丝渔村";
  const edit = editor(assist);
  edit("encounter 1\nend");
  assist.selected = { floor: 1, name: "玛丽娜丝渔村", x: 9, y: 9 };
  assist.appendSelectedPoint();
  const [id] = assist.profile.points;
  const added = assist.profile.route.split("\n")[0];
  assert.equal(added, `walkpos 9 9 # 地图 1 玛丽娜丝渔村 选点:${id}`);
  // The player deletes the line and saves; the record goes with it.
  edit("encounter 1\nend");
  assert.deepEqual(assist.profile.points, []);
  // Then writes the same line by hand, even with the old id, and saves.
  edit(`${added}\nwalkpos 9 9 # 地图 1 玛丽娜丝渔村\nencounter 1\nend`);
  assist.clearRoute();
  assert.equal(assist.profile.route, `${added}\nwalkpos 9 9 # 地图 1 玛丽娜丝渔村\nencounter 1\nend`);
  // A new map-page point after a hand-written copy: only it goes, the order stays.
  edit("walkpos 9 9 # 地图 1 玛丽娜丝渔村\nencounter 1\nend");
  assist.selected = { floor: 1, name: "玛丽娜丝渔村", x: 9, y: 9 };
  assist.appendSelectedPoint();
  assert.equal(assist.profile.points.length, 1);
  assist.clearRoute();
  assert.equal(assist.profile.route, "walkpos 9 9 # 地图 1 玛丽娜丝渔村\nencounter 1\nend");
});

test("lines after end do not block the start (#670)", () => {
  const { assist, field } = harness();
  assist.profile.mode = "route";
  assist.profile.route = "walkpos 6 5 # 地图 1\nend\nwalkpos 9 9 # 地图 2000";
  assist.start(0);
  assert.deepEqual(field.target, [6, 5]);
  assert.equal(routeFloorProblem(parseRoute("end\nwalkpos 9 9 # 地图 2000"), field), null);
});

test("a pause after a sent map change confirms the new map on resume (#670)", () => {
  for (const route of ["chmap 5 5 # 地图 1\nwaitmap 2\nencounter 1\nend", "chmap 5 5\nwaitmap 2\nencounter 1\nend"]) {
    const { assist, field } = harness();
    let moves = 0;
    assist.move = (f, point) => { moves++; f.target = point; assist.target = { field: f, point }; };
    field.plainWalkable = (x) => x !== 5;
    assist.profile.mode = "route";
    assist.profile.route = route;
    assist.start(0);
    assert.equal(moves, 1, route);
    // Paused before the route tick sees the new map.
    assist.pause();
    field.floor = 2;
    assist.floorEntered();
    assist.resume(10);
    assert.equal(assist.run.paused, false, route);
    assert.ok(assist.run.cursor >= 1, route);
    assist.tick(20);
    assert.equal(assist.run.cursor, 2, route);
    assert.equal(moves, 1, `${route}: no second move`);
  }
});

test("route confirms floor then counts a real battle result", () => {
  assert.throws(() => parseRoute("encounter 0"), /第 1 行/);
  assert.throws(() => parseRoute("eval 1"), /未知指令/);
  assert.deepEqual(parseRoute("movement.walk_to 5 5\ncombat.wait_end").map(({ op }) => op), ["walk", "battle"]);
  const { assist, field, state } = harness();
  field.plainWalkable = (x) => x !== 5;
  assist.profile.mode = "route";
  assist.profile.route = "chmap 5 5\n等待地图 2\nencounter 1\nwaitbattle\nend";
  assist.start(0);
  assert.deepEqual(field.target, [5, 5]);
  field.target = null;
  field.floor = 2;
  assist.tick(10);
  assist.tick(20);
  field.plainWalkable = () => true;
  assist.tick(30);
  state.battle = {};
  assist.battleStarted();
  assist.tick(40);
  assert.equal(assist.run.cursor, 2);
  state.battle = null;
  assist.battleEnded("win");
  assist.tick(50);
  assist.tick(60);
  assist.tick(70);
  assert.equal(assist.status, "路线已完成");
  assert.equal(assist.run, null);
});

test("capture stops after the player's confirmed result and refuses full slots", () => {
  const { assist, state } = harness();
  assist.profile.mode = "capture";
  assist.profile.name = "目标宠";
  state.slots = false;
  assert.throws(() => assist.start(0), /宠物栏已满/);
  state.slots = true;
  assist.start(0);
  assist.battleStarted();
  assist.battleTurn([{ kind: "capture", actor: 1, ok: true }], 0);
  assert.equal(assist.run.caught, false);
  assist.battleTurn([{ kind: "capture", ok: true }], 0);
  assist.battleEnded("escape");
  assert.equal(assist.status, "已捕获 目标宠");
});

test("route can confirm a native teleport within the same numbered map", () => {
  const { assist, field } = harness();
  field.plainWalkable = () => false;
  assist.profile.mode = "route";
  assist.profile.route = "chmap 5 5\nwaitmap 1\nend";
  assist.start(0);
  assert.deepEqual(field.target, [5, 5]);
  field.target = null;
  assist.floorEntered();
  assist.tick(10);
  assist.tick(20);
  assist.tick(30);
  assert.equal(assist.status, "路线已完成");
});

// #659: an interrupted script is offered again after login.
test("a checkpoint offer resumes a server task or a panel route at its saved step", () => {
  const { assist, field } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  assist.reportTask({ state: "checkpoint", id: "quest:hero-water-stone", title: "涛之圣石", step: 7,
    detail: "上次的脚本「涛之圣石」停在第 7 步（让迪欧随队练到 8 级），是否继续？" });
  assert.equal(assist.serverTask, undefined);
  assert.equal(assist.checkpointOffer.step, 7);
  assist.resumeCheckpoint(0);
  assert.deepEqual(commands.pop(), { action: "resume_checkpoint" });
  assert.equal(assist.checkpointOffer, null);
  assert.equal(assist.serverTask.detail, "从第 7 步继续");

  // A panel route starts at the saved line and keeps reporting its line.
  assist.serverTask = null;
  field.plainWalkable = () => true;
  assist.profile.route = "walkpos 5 5\nwalkpos 6 5\nwalkpos 7 5\nend";
  const routeHash = routeFingerprint(parseRoute(assist.profile.route));
  assist.reportTask({ state: "checkpoint", id: "", title: "地图选点路线", step: 2, route: true, routeHash, detail: "停在第 2 步" });
  assist.resumeCheckpoint(0);
  assert.equal(assist.run.cursor, 1);
  assert.deepEqual(field.target, [6, 5]);
  assert.deepEqual(commands.slice(-2), [{ action: "checkpoint", id: "", step: 2, routeHash }, { action: "resume_checkpoint" }]);
  field.self.x = 6;
  field.target = null;
  assist.tick(10);
  assert.deepEqual(commands.at(-1), { action: "checkpoint", id: "", step: 3, routeHash });
  // Stopping by hand clears the server's copy; changing character keeps it.
  assist.finish("已手动停止");
  assert.deepEqual(commands.at(-1), { action: "checkpoint", step: 0 });
  assist.start(20, "route", "walkpos 5 5\nend", "");
  const before = commands.length;
  assist.character("另一个角色");
  assert.equal(commands.length, before);
});

test("a declined or stale checkpoint offer is cleared", () => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  assist.catalog = [];
  assist.host.requestCatalog = () => commands.push({ catalog: true });
  assist.reportTask({ state: "checkpoint", id: "imported-route", title: "导入路线", step: 3, route: true });
  assert.throws(() => assist.resumeCheckpoint(0), /正在读取脚本列表/);
  assert.deepEqual(commands.pop(), { catalog: true });
  assist.catalog = [{ id: "imported-route", title: "导入路线", steps: ["walkpos 5 5", "end"] }];
  assert.throws(() => assist.resumeCheckpoint(0), /脚本已改动/);
  assert.equal(assist.run, null);
  assert.deepEqual(commands.pop(), { action: "discard_checkpoint" });
  assert.equal(assist.checkpointOffer, null);
  assist.reportTask({ state: "checkpoint", id: "imported-route", title: "导入路线", step: 3, route: true });
  assist.discardCheckpoint();
  assert.deepEqual(commands.pop(), { action: "discard_checkpoint" });
  assert.equal(assist.checkpointOffer, null);
});

// #659 review: a route rewritten under the same ID and with the same number
// of steps is not resumed at the old line; the unchanged route still is.
test("a checkpoint on a rewritten route with the same ID and length is not resumed", () => {
  const { assist, field } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  field.plainWalkable = () => true;
  const original = ["walkpos 5 5 # 地图 2000", "waitmap 1", "walkpos 7 5 # 地图 1", "end"];
  const rewritten = ["walkpos 5 5 # 地图 2000", "walkpos 9 9", "walkpos 6 5", "end"];
  const routeHash = routeFingerprint(parseRoute(original.join("\n")));
  assert.notEqual(routeFingerprint(parseRoute(rewritten.join("\n"))), routeHash);
  assert.equal(parseRoute(rewritten.join("\n")).length, parseRoute(original.join("\n")).length);

  assist.catalog = [{ id: "imported-route", title: "导入路线", steps: rewritten }];
  assist.reportTask({ state: "checkpoint", id: "imported-route", title: "导入路线", step: 3, route: true, routeHash });
  assist.resumeBox = {}; assist.resumeText = {}; assist.resumeButton = {}; assist.discardButton = {};
  assist.bindCheckpointButtons();
  assist.resumeButton.onclick();
  assert.match(assist.resumeText.textContent, /脚本已改动/);
  assert.equal(assist.resumeBox.hidden, false);
  assert.equal(assist.resumeButton.hidden, true);
  assert.equal(assist.discardButton.textContent, "关闭");
  assist.discardButton.onclick();
  assert.equal(assist.resumeBox.hidden, true);
  assert.equal(assist.run, null);
  assert.equal(field.target, null);
  assert.deepEqual(commands.pop(), { action: "discard_checkpoint" });
  assert.equal(assist.checkpointOffer, null);

  // The same route unchanged continues at the saved line.
  assist.catalog = [{ id: "imported-route", title: "导入路线", steps: original }];
  assist.reportTask({ state: "checkpoint", id: "imported-route", title: "导入路线", step: 3, route: true, routeHash });
  assist.resumeCheckpoint(0);
  assert.equal(assist.run.cursor, 2);
  assert.deepEqual(field.target, [7, 5]);
  assert.deepEqual(commands.slice(-2), [{ action: "checkpoint", id: "imported-route", step: 3, routeHash },
    { action: "resume_checkpoint" }]);
});

const fighter = (slot, name, hp = 100, props = {}) => ({
  slot, name, hp, maxHp: 100, mp: 50, level: 1, status: 0, ...props,
});
const settings = {
  healAt: 30, escape: false, magic: true, capture: false,
  first: { kind: "auto" }, then: { kind: "auto" },
  petFirst: { kind: "auto" }, petThen: { kind: "auto" },
};
const attack = { id: 1, slot: 0, field: 0, func: "PETSKILL_NormalAttack", target: 1 };
const mercy = { id: 3, slot: 2, field: 0, func: "PETSKILL_ShowMercy", target: 1 };
const water = { id: 712, slot: 4, field: 1, func: "PETSKILL_SetMagicPet", target: 2, option: "3|600|HP", name: "T水灵滋润" };

function round(assist, skill, overrides = {}, settingsOverrides = {}) {
  return smartChoose({ ...settings, ...settingsOverrides }, {
    me: 0, first: true, inv: [], myAtk: 50, noEscape: false, capturePlace: true,
    captureSpace: true, assist,
    fighters: new Map([fighter(0, "人物"), fighter(5, "战宠"), fighter(15, "目标宠", 70), fighter(16, "路过怪", 90)]
      .map((f) => [f.slot, f])),
    pet: { name: "战宠", atk: 50, skills: [attack, skill] },
    mem: { get: (_k, v) => v, threat: (_k, v) => v },
    ...overrides,
  });
}

test("automatic escape applies only to ordinary wild battles or a scripted approach", () => {
  const { assist } = harness();
  const wild = { wild: true };
  assist.policy.autoFlee = true;
  assert.equal(round(assist.battleOptions(wild), attack).kind, "escape");
  for (const flag of ["event", "watch", "pvp"]) {
    assert.notEqual(round(assist.battleOptions({ ...wild, [flag]: true }), attack).kind, "escape");
  }
  assist.serverTask = { state: "running" };
  assert.equal(round(assist.battleOptions({ ...wild, assistEscape: true }), attack).kind, "escape");
  const training = assist.battleOptions({ ...wild, assistTraining: true });
  assert.equal(training.train, true);
  assert.notEqual(round(training, attack).kind, "escape");
  assert.notEqual(round({ flee: true }, attack, { noEscape: true }).kind, "escape");
});

test("people and pets follow the same enemy order by default, even when one hit could kill", () => {
  const result = round(null, attack, { myAtk: 500 });
  assert.equal(result.kind, "attack");
  assert.equal(result.target, 15);
  assert.deepEqual(result.pet, [0, 15]);
});

test("different party members choose the same focus with different damage estimates", () => {
  const combatants = [
    fighter(0, "队长"), fighter(1, "队员"), fighter(5, "队长宠物"), fighter(6, "队员宠物"),
    fighter(10, "残血后排", 1), fighter(15, "前排一", 95), fighter(16, "前排二", 85),
  ];
  const group = new Map(combatants.map((f) => [f.slot, f]));
  for (const [me, myAtk] of [[0, 5], [1, 1000]]) {
    const result = round(null, attack, { me, myAtk, fighters: group });
    assert.equal(result.target, 16);
    assert.deepEqual(result.pet, [0, 16]);
  }
});

test("collective targeting respects explicit guard choices and ignores expired targets", () => {
  const guard = { kind: "guard", target: "auto" };
  const petGuard = { id: 2, slot: 3, field: 0, func: "PETSKILL_NormalGuard", target: 0 };
  const result = round(null, petGuard, {}, { first: guard, petFirst: guard });
  assert.equal(result.kind, "guard");
  assert.deepEqual(result.pet, [3, 5]);
  const fighters = new Map([fighter(0, "人物"), fighter(5, "宠物"), fighter(15, "前排", 0), fighter(10, "后排")]
    .map((f) => [f.slot, f]));
  const fallback = round(null, attack, { fighters });
  assert.equal(fallback.kind, "attack");
  assert.equal(fallback.target, 10);
});

test("legacy level-one catch distinguishes a wild no-escape map from NPC battles", () => {
  const choose = event => round(null, attack, {event, noEscape:true}, {capture:true});
  assert.equal(choose(false).kind,"capture");
  assert.notEqual(choose(true).kind,"capture");
});

test("targeted capture softens safely and avoids impossible or unrelated catches", () => {
  const capture = { name: "目标宠", level: 1, hp: 45, attempts: 0 };
  let result = round({ capture }, mercy);
  assert.equal(result.kind, "guard");
  assert.deepEqual(result.pet, [2, 15]);
  result = round({ capture: { ...capture, hp: 100 } }, mercy);
  assert.equal(result.kind, "capture");
  assert.equal(result.target, 15);
  assert.equal(round({ capture: { ...capture, attempts: 8 } }, mercy).kind, "escape");
  assert.equal(round({ capture: { ...capture, name: "别的宠物" } }, mercy).kind, "escape");
  assert.equal(round({ caught: true }, mercy).kind, "escape");
  const fighters = new Map([fighter(0, "人物"), fighter(5, "战宠"), fighter(15, "目标宠", 70, { captureDenied: true })]
    .map((f) => [f.slot, f]));
  assert.equal(round({ capture }, mercy, { fighters }).kind, "escape");
});

test("the catalog capture protects its target and leaves after the native catch", () => {
  const { assist } = harness();
  const wild = { wild: true, assistCapture: "目标宠", fighters: [
    fighter(15, "目标宠", 70), fighter(16, "路过怪", 90),
  ] };
  assist.serverTask = { id: "capture:191", state: "running" };
  assist.policy.autoFlee = true;
  assist.battleStarted(wild, false);
  const pet = { name: "战宠", loyalty: 100, atk: 50, skills: [attack, mercy] };
  const mixed = round(assist.battleOptions(wild), mercy, { pet });
  assert.equal(mixed.target, 16);
  assert.deepEqual(mixed.pet, [0, 16]);
  const onlyBaby = new Map([fighter(0, "人物"), fighter(5, "战宠"), fighter(15, "目标宠", 70)]
    .map(f => [f.slot, f]));
  const preparing = round(assist.battleOptions(wild), mercy, { pet, fighters: onlyBaby });
  assert.equal(preparing.kind, "guard");
  assert.deepEqual(preparing.pet, [2, 15]);
  assist.battleTurn([{ kind: "capture", target: 16, ok: true }], 0);
  assert.equal(assist.battleOptions(wild).capture.attempts, 0);
  assist.battleTurn([{ kind: "capture", target: 15, ok: false }], 0);
  assert.equal(assist.battleOptions(wild).capture.attempts, 1);
  assist.battleTurn([{ kind: "capture", target: 15, ok: true }], 0);
  assert.equal(round(assist.battleOptions(wild), mercy).kind, "escape");
  assist.battleEnded("escape");
  assist.battleStarted({ wild: true }, false);
  assert.equal(assist.battleOptions({ wild: true }).capture, null);
});

test("legacy capture respects pet slots and overrides a fixed damaging pet action", () => {
  const petFirst = { kind: "attack", target: "enemy" };
  assert.notEqual(round(null, mercy, { captureSpace: false }, { capture: true }).kind, "capture");
  const result = round(null, mercy, {}, { capture: true, petFirst });
  assert.equal(result.kind, "capture");
  assert.deepEqual(result.pet, [2, 15]);
});

test("water healing preempts fixed pet attacks, capture and combo without wasting player medicine", () => {
  const fighters = new Map([fighter(0, "人物", 25), fighter(5, "战宠"), fighter(15, "目标宠", 90)]
    .map((f) => [f.slot, f]));
  const pet = { name: "战宠", loyalty: 100, atk: 50, skills: [attack, mercy, water] };
  const medicine = { slot: 9, field: 0, target: 1, battleRecovery: "hp", battleRecoveryAmount: 100, name: "回复药" };
  const context = { fighters, pet, inv: [medicine] };
  const fixedPet = { petFirst: { kind: "attack", target: "enemy" } };
  const capture = { name: "目标宠", level: 1, hp: 100, attempts: 0 };
  const capturing = round({ capture }, mercy, context, fixedPet);
  assert.equal(capturing.kind, "capture");
  assert.deepEqual(capturing.pet, [4, 5]);
  assert.equal(capturing.petLabel, water.name);
  const first = round(null, mercy, context, fixedPet);
  assert.equal(first.kind, "guard");
  assert.equal(first.heldForPetHeal, true);
  assert.deepEqual(first.pet, [4, 5]);
  const later = round(null, mercy, { ...context, heldForPetHeal: true }, fixedPet);
  assert.equal(later.kind, "attack");
  assert.deepEqual(later.pet, [4, 5]);
  fighters.get(5).status = 10;
  const silenced = round(null, mercy, context);
  assert.equal(silenced.kind, "item");
  assert.equal(silenced.item, medicine.slot);
  assert.notEqual(silenced.pet[0], 4);
});

test("revival checks the battle effect and fallen target, not a medicine's description", () => {
  const fighters = new Map([fighter(0, "人物"), fighter(1, "队友", 0), fighter(15, "敌人")].map(f => [f.slot, f]));
  const base = { name: "同名药", memo: "气绝回复", field: 1, target: 101, battleRecovery: "revive" };
  const invalid = [
    { ...base, slot: 9, battleRecovery: "mp", battleRecoveryAmount: 100 },
    { ...base, slot: 10, field: 2 },
    { ...base, slot: 11, target: 1 },
    { ...base, slot: 12, battleRecovery: "" },
  ];
  const choose = inv => round(null, attack, { fighters, inv });
  assert.notEqual(choose(invalid).kind, "item");
  const valid = { ...base, slot: 35, memo: "" };
  const result = choose([...invalid, valid]);
  assert.deepEqual([result.kind, result.item, result.target], ["item", 35, 1]);
  const spirit = { slot: 2, magic: "复活", magicFunc: "MAGIC_Ressurect", magicMp: 10, magicField: 0 };
  assert.equal(choose([valid, spirit]).kind, "magic");
  fighters.get(1).hp = 100;
  fighters.get(0).mp = 0;
  const heal = { ...spirit, magicFunc: "MAGIC_Recovery" };
  const restore = choose([heal, valid, invalid[0]]);
  assert.deepEqual([restore.kind, restore.item, restore.target], ["item", 9, 0]);
});

test("healing uses affordable spirits and actual battle item effects with legal targets", () => {
  const fighters = new Map([fighter(0, "人物", 25, { mp: 8 }), fighter(5, "战宠", 25), fighter(15, "敌人")]
    .map((f) => [f.slot, f]));
  const spirit = { slot: 2, magic: "滋润的精灵", magicFunc: "MAGIC_OtherRecovery",
    magicTarget: 2, magicField: 0, magicOption: "100", magicMp: 10 };
  const mapItem = { slot: 9, field: 2, target: 1, battleRecovery: "hp", battleRecoveryAmount: 75, name: "地图用药" };
  const valid = { slot: 10, field: 0, target: 2, battleRecovery: "hp", battleRecoveryAmount: 90, name: "无回复字样" };
  const mana = { slot: 11, field: 0, target: 0, battleRecovery: "mp", battleRecoveryAmount: 1, name: "补气道具" };
  const falseMedicine = { slot: 12, field: 0, target: 1, memo: "回复耐久力 300", name: "误导说明" };
  let result = round(null, attack, { fighters, inv: [spirit, mapItem, valid, falseMedicine] });
  assert.deepEqual([result.kind, result.item, result.target], ["item", 10, 20]);
  fighters.get(0).mp = 10;
  result = round(null, attack, { fighters, inv: [spirit] });
  assert.deepEqual([result.kind, result.item, result.target], ["magic", 2, 20]);
  fighters.get(0).mp = 8;
  result = round(null, attack, { fighters, inv: [spirit, mana] });
  assert.deepEqual([result.kind, result.item, result.target], ["item", 11, 0]);
});

test("water breathing item use requires the recovery switch and its own option", () => {
  const { assist } = harness();
  const configs = [];
  assist.host.configure = config => configs.push(config);
  assist.key = "water-assist-fixture";
  assist.policy.waterBreath = true;
  assist.syncPolicy();
  assert.equal(configs.at(-1).waterBreath, false);
  assist.policy.recovery = true;
  assist.syncPolicy();
  assert.equal(configs.at(-1).waterBreath, true);
  assist.policy.waterBreath = false;
  assist.syncPolicy();
  assert.equal(configs.at(-1).waterBreath, false);
});

test("pet auto swap settings go out with the assist config and survive a reload", () => {
  const { assist } = harness();
  const configs = [];
  assist.host.configure = config => configs.push(config);
  assist.key = "pet-swap-fixture";
  assist.syncPolicy();
  assert.deepEqual([configs.at(-1).petSwap, configs.at(-1).petSwapHP, configs.at(-1).petSwapLoyalty, configs.at(-1).petSwapDown, configs.at(-1).petSwapRide],
    [false, 30, 60, true, false]);
  Object.assign(assist.policy, { petSwap: true, petSwapHP: 40, petSwapLoyalty: 0, petSwapRide: true });
  assist.syncPolicy();
  assert.deepEqual([configs.at(-1).petSwap, configs.at(-1).petSwapHP, configs.at(-1).petSwapLoyalty, configs.at(-1).petSwapRide], [true, 40, 0, true]);
  assert.equal(configs.at(-1).regularEncounters, !assist.policy.reduce);
});

test("field recovery hold preserves the selected encounter mode", () => {
  const { assist } = harness();
  const configs = [];
  assist.host.configure = config => configs.push(config);
  assist.key = "encounter-recovery-fixture";
  assist.run = { mode: "train", steps: [], cursor: 0, paused: false };
  assist.policy.pauseEncounterHP = 40;
  assist.policy.resumeEncounterHP = 80;
  assist.syncPolicy();
  assist.reportEncounterRecovery({ paused: true, reason: "no_recovery" });
  assert.equal(assist.run.paused, false);
  assert.equal(assist.encounterRecovery, "no_recovery");
  assert.deepEqual([configs[0].hunt, configs[0].pauseEncounterHP, configs[0].resumeEncounterHP], ["stationary", 40, 80]);
  assist.reportEncounterRecovery({});
  assert.equal(assist.encounterRecovery, null);
  assert.equal(assist.run.mode, "train");
});

test("the script contract view lists needs, highlights what is missing and shows the stitched chain", () => {
  assert.equal(scriptContractView({ id: "quest:x", title: "原生任务" }), null);
  const view = scriptContractView({
    id: "stitch-danna-qinuyi-pet55", contract: "契约待确认",
    needs: ["起点：达那", "人物等级 ≥ 30"], consumes: ["约 4 分钟"], produces: ["到达：奇努伊"],
    missing: ["人物等级 20，需要 30"],
    chain: [
      { id: "a", title: "达那到福村", route: "达那 → 福村", state: "ready", detail: "条件已满足" },
      { id: "b", title: "55级（福村--奇努伊）", route: "福村 → 奇努伊", state: "supplied", detail: "由前面的片段提供：起点由上一段到达" },
      { id: "c", title: "高级区", route: "奇努伊 → 洞窟", state: "missing", detail: "还缺：人物等级 20，需要 30" },
    ],
  });
  assert.equal(view.status, "pending");
  assert.match(view.statusText, /待确认/);
  assert.deepEqual(view.sections.map((s) => s.label), ["需要", "消耗", "产出"]);
  assert.deepEqual(view.missing, ["人物等级 20，需要 30"]);
  assert.deepEqual(view.chain.map((s) => [s.index, s.label]), [[1, "已满足"], [2, "由前段提供"], [3, "还缺条件"]]);
  assert.equal(view.ready, 2);
  const confirmed = scriptContractView({ contract: "契约已确认", needs: [], produces: ["到达：火城"] });
  assert.equal(confirmed.status, "confirmed");
  assert.deepEqual(confirmed.sections.map((s) => s.label), ["产出"]);
  assert.deepEqual(confirmed.chain, []);
});

test("quick battle log catches up once the fight has ended", () => {
  const { assist } = harness();
  const entry = () => ({ roster: new Map(), turn: 1, action: { text: "行动" } });
  assist.combat = { roster: new Map(), latest: new Map(), mySlot: 0, turn: 0, pending: [entry(), entry()], next: 0 };
  assist.tickBattleLog(1000);
  assert.equal(assist.combat.next - 1000, 180, "a running fight replays at battle pace");
  assist.combat.settlement = "胜利";
  assist.tickBattleLog(1180);
  assert.equal(assist.combat.next - 1180, 45, "an ended fight drains its backlog quickly");
  assert.equal(assist.combat.pending.length, 0);
});

test("a quick battle is still on screen while its combat log replays", () => {
  const { assist } = harness();
  assert.equal(assist.quickReplaying(), false, "no quick battle");
  const entry = () => ({ roster: new Map(), turn: 1, action: { text: "行动" } });
  assist.combat = { roster: new Map(), latest: new Map(), mySlot: 0, turn: 0, pending: [entry()], next: 0 };
  assert.equal(assist.quickReplaying(), true, "an action is still waiting to be shown");
  assist.policy.combatLog = false;
  assert.equal(assist.quickReplaying(), false, "nothing to wait for with the combat log off");
  assist.policy.combatLog = true;
  assist.tickBattleLog(1000);
  assert.equal(assist.quickReplaying(), false, "the last action is on screen");
});

function withConfirm(t, answer) {
  const prompts = [];
  const before = globalThis.confirm;
  t.after(() => {
    if (before === undefined) delete globalThis.confirm;
    else globalThis.confirm = before;
  });
  globalThis.confirm = (prompt) => { prompts.push(prompt); return answer(prompt); };
  return prompts;
}

const gapEntry = {
  id: "s2-gap", title: "缺项测试", native: true, reason: "缺少条件：缺少「精灵羽毛」（有 0，需要 1）",
  gaps: [
    { kind: "item", name: "前往渔村的精灵羽毛", need: 1, remedy: "到渔村的「羽毛商人」购买，单价 100 石币，共 100 石币", buyable: true },
    { kind: "item", name: "通行证", need: 2, have: 1, remedy: "没有商店出售，只能从任务、捕捉或打怪掉落获得" },
    { kind: "level_low", name: "人物等级 10，需要 20", need: 20, have: 10, remedy: "人物等级不够，需要先练级", fatal: true },
  ],
  fillItems: [13062], fillGold: 100, fillOrder: ["前往渔村的精灵羽毛 ×1（渔村的「羽毛商人」，100 石币）"],
};

test("the gap view lists each missing thing with counts, source and the fill order", () => {
  const view = scriptGapView(gapEntry);
  assert.deepEqual(view.gaps.map((gap) => [gap.name, gap.count, gap.source]), [
    ["前往渔村的精灵羽毛", "需要 1，现有 0", "可自动补齐"],
    ["通行证", "需要 2，现有 1", "需自行获取"],
    ["人物等级 10，需要 20", "", ""],
  ]);
  assert.deepEqual(view.fill, { items: [13062], gold: 100, order: gapEntry.fillOrder });
  assert.equal(view.startAnyway, false);
  assert.equal(scriptGapView({ id: "x" }).fill, null);
  assert.match(fillPrompt(view.fill, "开始「缺项测试」"), /羽毛商人.*合计最多 100 石币[\s\S]*买齐后开始「缺项测试」/);
});

test("fill first sends the confirmed order and the start's own confirmations", (t) => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  let answer = false;
  const prompts = withConfirm(t, () => answer);
  assert.equal(assist.startNative(gapEntry, true), null, "a declined fill sends nothing");
  assert.equal(commands.length, 0);
  assert.match(prompts.pop(), /合计最多 100 石币/);
  answer = true;
  const command = assist.startNative(gapEntry, true);
  assert.deepEqual(commands.pop(), command);
  assert.equal(command.action, "fill");
  assert.deepEqual([command.id, command.fillItems, command.fillGold, command.startAnyway], ["s2-gap", [13062], 100, undefined]);
  assert.equal(assist.serverTask.detail, "请求先补齐再开始");
});

test("a blocked entry starts anyway only when its gaps allow it and the player agrees", (t) => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  let answer = true;
  const prompts = withConfirm(t, () => answer);
  assert.throws(() => assist.startNative({ ...gapEntry, fillItems: undefined }), /缺少条件/);
  const soft = { ...gapEntry, gaps: gapEntry.gaps.slice(0, 2), startAnyway: true };
  answer = false;
  assert.equal(assist.startNative(soft), null);
  assert.match(prompts.pop(), /还缺：前往渔村的精灵羽毛、通行证[\s\S]*仍然开始/);
  answer = true;
  assist.serverTask = null;
  const command = assist.startNative(soft);
  assert.equal(command.action, "start");
  assert.equal(command.startAnyway, true);
  assert.equal(command.fillItems, undefined);
});

test("a pause on a missing item offers to fill it and continue", (t) => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = (command) => commands.push(command);
  let answer = false;
  const prompts = withConfirm(t, () => answer);
  assist.reportTask({ id: "quest:x", title: "洞窟", state: "paused", detail: "缺少羽毛。到渔村购买", pauseKind: "missing_item",
    gaps: gapEntry.gaps.slice(0, 1), fillItems: [13062], fillGold: 100, fillOrder: gapEntry.fillOrder });
  assert.equal(assist.fillPausedTask(), null);
  const prompt = prompts.pop();
  assert.match(prompt, /买齐后继续「洞窟」/);
  assert.match(prompt, /需要 1，现有 0/);
  assert.ok(prompt.includes(gapEntry.gaps[0].remedy));
  assert.equal(commands.length, 0);
  answer = true;
  assert.deepEqual(assist.fillPausedTask(), { action: "fill", fillItems: [13062], fillGold: 100 });
  assert.deepEqual(commands.pop(), { action: "fill", fillItems: [13062], fillGold: 100 });
  assert.equal(assist.fillPausedTask(), null);
  assert.equal(commands.length, 0);
  assist.reportTask({ id: "quest:x", title: "洞窟", state: "paused", detail: "已暂停", pauseKind: "user" });
  assert.equal(assist.fillPausedTask(), null, "a pause without a fill order offers none");
});

const AROUND = [[-1, 1], [-1, 0], [-1, -1], [0, -1], [1, -1], [1, 0], [1, 1], [0, 1]];

// dropHarness: a character at (10, 10) with eight walkable tiles around it,
// the inventory the server reports, and the ItemDrop requests sent.
function dropHarness(items, t) {
  const actors = new Map();
  const field = { floor: 1, self: { x: 10, y: 10, moving: () => false }, target: null, actors,
    plainWalkable: () => true, canStep: () => true, canEnter: () => true };
  const state = { field, battle: null, blocked: false, status: { hp: 100, maxHp: 100 }, slots: true };
  const inventory = { gold: 0, items, dropCounts: [] };
  const sent = [];
  const prompts = [];
  let approve = true;
  const confirmBefore = globalThis.confirm;
  t.after(() => {
    if (confirmBefore === undefined) delete globalThis.confirm;
    else globalThis.confirm = confirmBefore;
  });
  globalThis.confirm = (prompt) => { prompts.push(prompt); return approve; };
  const assist = new FieldAssist(null, { state: () => state, takeMovement() {}, directions: AROUND,
    details: () => ({ inventory }), dropItem: (slot) => sent.push(slot) });
  let ground = 0;
  const putGround = (x, y) => actors.set(++ground, { kind: "item", x, y });
  // serve applies the requests like the server: one piece per request on a free tile.
  const serve = () => {
    for (const slot of sent.splice(0)) {
      const tile = AROUND.map(([dx, dy]) => [field.self.x + dx, field.self.y + dy])
        .find(([x, y]) => ![...actors.values()].some((a) => a.x === x && a.y === y));
      if (!tile) continue;
      const item = inventory.items.find((it) => it.slot === slot);
      if (!item) continue;
      if ((item.pile || 1) > 1) item.pile--; else inventory.items.splice(inventory.items.indexOf(item), 1);
      inventory.dropCounts[slot] = (inventory.dropCounts[slot] ?? 0) + 1;
      putGround(...tile);
    }
  };
  return { assist, field, state, sent, prompts, serve, putGround, deny: () => { approve = false; } };
}

test("dropping one item asks once from the panel and never from automation", (t) => {
  const { assist, sent, prompts } = dropHarness([{ slot: 12, id: 7, name: "肉", pile: 1 }], t);
  assert.equal(assist.dropItems([12], { now: 0 }), true);
  assert.deepEqual(sent, [12]);
  assert.deepEqual(prompts, ["要丢掉 肉（共 1 个）吗？"]);
  const auto = dropHarness([{ slot: 12, id: 7, name: "肉", pile: 1 }], t);
  assert.equal(auto.assist.dropItems([12], { confirm: false, now: 0 }), true);
  assert.deepEqual(auto.sent, [12]);
  assert.equal(auto.prompts.length, 0);
});

test("dropping several items asks once for the whole batch", (t) => {
  const items = [{ slot: 10, id: 1, name: "肉", pile: 1 }, { slot: 11, id: 2, name: "花", pile: 2 }, { slot: 12, id: 3, name: "石", pile: 1 }];
  const denied = dropHarness(items.map((it) => ({ ...it })), t);
  denied.deny();
  assert.equal(denied.assist.dropItems([10, 11, 12], { now: 0 }), false);
  assert.equal(denied.prompts.length, 1);
  assert.deepEqual(denied.sent, []);

  const { assist, sent, prompts } = dropHarness(items.map((it) => ({ ...it })), t);
  assert.equal(assist.dropItems([10, 11, 12], { now: 0 }), true);
  assert.equal(prompts.length, 1);
  assert.match(prompts[0], /3 样道具（共 4 个）/);
  assert.deepEqual(sent, [10, 11, 11, 12]);
  // Automation drops the same way without asking.
  const auto = dropHarness(items.map((it) => ({ ...it })), t);
  auto.assist.dropItems([10, 11, 12], { confirm: false, now: 0 });
  assert.equal(auto.prompts.length, 0);
  assert.equal(auto.sent.length, 4);
});

test("a batch drops only as many pieces as free tiles and resumes as the ground clears or the character moves", (t) => {
  const items = [1, 2, 3, 4].map((n) => ({ slot: 9 + n, id: n, name: `道具${n}`, pile: 3 }));
  const h = dropHarness(items, t);
  for (const [dx, dy] of AROUND.slice(0, 5)) h.putGround(10 + dx, 10 + dy);
  h.assist.dropItems([10, 11, 12, 13], { confirm: false, now: 0 });
  assert.equal(h.sent.length, 3, "three free tiles, three requests");
  h.serve();
  h.assist.tickDrops(500);
  assert.equal(h.sent.length, 0, "waits for the ground to update");
  h.assist.tickDrops(1300);
  assert.equal(h.sent.length, 0, "the ground is full");
  assert.match(h.assist.dropStatus, /已丢 3\/12 · 周围地面已满/);
  h.assist.tickDrops(1800);
  assert.match(h.assist.dropStatus, /已丢 3\/12 · 周围地面已满/, "the note stays while waiting");
  h.field.self.x = 20;
  h.assist.tickDrops(2400);
  assert.equal(h.sent.length, 8, "a new spot has eight free tiles");
  h.serve();
  h.assist.tickDrops(3700);
  assert.equal(h.assist.dropStatus, "已丢 11/12 · 周围地面已满，移动或等地上的东西消失后继续");
  for (const [id, a] of h.field.actors) if (a.x >= 19) h.field.actors.delete(id); // the dropped items vanish
  h.assist.tickDrops(4800);
  assert.deepEqual(h.sent, [13]);
  h.serve();
  h.assist.tickDrops(6100);
  assert.equal(h.assist.drops, null);
  assert.equal(h.assist.dropStatus, "已丢 12/12");
});

test("a drop the server keeps refusing stops instead of resending forever", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "锁住的", pile: 1 }, { slot: 11, id: 2, name: "锁住的", pile: 1 }], t);
  h.assist.dropItems([10, 11], { confirm: false, now: 0 });
  for (let k = 1; k <= 4; k++) { h.sent.length = 0; h.assist.tickDrops(k * 1300); }
  assert.equal(h.assist.drops, null);
  assert.match(h.assist.dropStatus, /服务端没有接受/);
});

test("route scripts drop matching items through the same queue", (t) => {
  assert.deepEqual(parseRoute("丢弃道具 肉|花\nend").map((step) => [step.op, step.names]), [["drop", ["肉", "花"]], ["stop", undefined]]);
  assert.throws(() => parseRoute("dropitem\nend"), /参数有误/);
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 2 }, { slot: 11, id: 2, name: "石斧", pile: 1 }, { slot: 3, id: 3, name: "肉干护符", pile: 1 }], t);
  h.assist.start(0, "route", "dropitem 肉\nend");
  h.assist.tick(10);
  assert.deepEqual(h.sent, [10, 10], "only the bag item named 肉");
  assert.equal(h.prompts.length, 1);
  h.serve();
  h.assist.tick(1300);
  h.assist.tick(1310);
  assert.equal(h.assist.run, null);
  assert.equal(h.assist.status, "路线已完成");
});

test("the single drop button asks once for a stack of more than one piece", (t) => {
  const denied = dropHarness([{ slot: 12, id: 7, name: "肉", pile: 20 }], t);
  denied.deny();
  assert.equal(denied.assist.dropItems([12], { now: 0 }), false);
  assert.deepEqual(denied.prompts, ["要丢掉 肉（共 20 个）吗？"]);
  assert.deepEqual(denied.sent, []);
  const h = dropHarness([{ slot: 12, id: 7, name: "肉", pile: 20 }], t);
  assert.equal(h.assist.dropItems([12], { now: 0 }), true);
  assert.equal(h.prompts.length, 1);
  assert.equal(h.sent.length, 8, "the whole stack goes through the queue");
  assert.equal(h.assist.drops.total, 20);
});

test("route dropitem matches whole item names only", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "石", pile: 1 }, { slot: 11, id: 2, name: "石斧", pile: 1 },
    { slot: 12, id: 3, name: "宝石", pile: 1 }], t);
  h.assist.start(0, "route", "丢弃道具 石\nend");
  h.assist.tick(10);
  assert.deepEqual(h.sent, [10]);
  const none = dropHarness([{ slot: 11, id: 2, name: "石斧", pile: 1 }], t);
  none.assist.start(0, "route", "dropitem 石\nend");
  none.assist.tick(10);
  assert.deepEqual(none.sent, [], "a partial name drops nothing");
});

test("a route dropitem fails when its queue is stopped, refused or times out", (t) => {
  const stopped = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 9 }], t);
  stopped.assist.start(0, "route", "dropitem 肉\nend");
  stopped.assist.tick(10);
  stopped.assist.stopDrops("已停止丢弃");
  stopped.assist.tick(20);
  assert.equal(stopped.assist.run, null);
  assert.match(stopped.assist.status, /第 1 行丢弃未完成/);

  const refused = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 1 }], t);
  refused.assist.start(0, "route", "dropitem 肉\nend");
  refused.assist.tick(10);
  for (let k = 1; k <= 4; k++) { refused.sent.length = 0; refused.assist.tick(k * 1300); }
  assert.equal(refused.assist.run, null);
  assert.match(refused.assist.status, /第 1 行丢弃未完成.*服务端没有接受/);

  const slow = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 9 }], t);
  slow.assist.start(0, "route", "dropitem 肉\nend");
  slow.assist.tick(10);
  slow.state.battle = {};
  slow.assist.tick(600020);
  slow.state.battle = null;
  slow.assist.tick(600030);
  assert.equal(slow.assist.run, null);
  assert.match(slow.assist.status, /第 1 行等待超时/);
  assert.equal(slow.assist.drops, null, "the timeout stops the drop queue too");
  assert.equal(slow.assist.dropStatus, "丢弃超时，已停止");
});

test("new items merge into a running drop queue and count once", (t) => {
  const items = [{ slot: 10, id: 1, name: "肉", pile: 1 }, { slot: 11, id: 2, name: "花", pile: 9 }];
  const h = dropHarness(items, t);
  h.assist.dropItems([10, 11], { confirm: false, now: 0 });
  assert.equal(h.assist.drops.total, 10);
  h.serve();
  h.assist.tickDrops(1300);
  assert.equal(h.assist.dropStatus, "已丢 8/10 · 周围地面已满，移动或等地上的东西消失后继续");
  // After battle new meat lands in slot 10 (same id) while the queue still runs.
  h.state.field.actors.clear();
  items.push({ slot: 10, id: 1, name: "肉", pile: 2 });
  h.assist.dropItems([10, 11], { confirm: false, now: 1400 });
  assert.equal(h.assist.drops.total, 12, "the drained slot adds its new pieces, the running one adds nothing");
  assert.equal(h.prompts.length, 0);
  h.assist.tickDrops(2400);
  assert.deepEqual(h.sent, [10, 10, 11, 11]);
  h.serve();
  h.assist.tickDrops(3700);
  assert.equal(h.assist.drops, null);
  assert.equal(h.assist.dropStatus, "已丢 12/12");
});

test("the drop queue waits during battle and resumes after it", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 3 }], t);
  h.state.battle = {};
  h.assist.dropItems([10], { confirm: false, now: 0 });
  assert.deepEqual(h.sent, []);
  assert.equal(h.assist.dropStatus, "已丢 0/3 · 等待回到地图");
  h.assist.tickDrops(5000);
  assert.deepEqual(h.sent, [], "nothing is sent in battle");
  h.state.battle = null;
  h.assist.tickDrops(6000);
  assert.deepEqual(h.sent, [10, 10, 10]);
});

test("angel token equip uses the guarded move, never the mission action", () => {
  const calls = [];
  const token = { slot: 12, id: 2884, guard: "bound", type: 10, equip: 3, usable: false, level: 0 };
  const state = { battle: {} };
  const assist = new FieldAssist(null, {
    state: () => state, details: () => ({ inventory: { items: [token] } }),
    itemUse: () => assert.fail("sent mission action"), itemMove: (...args) => calls.push(args),
  });
  assist.itemDoubleClick(12);
  assert.equal(assist.pendingEquip[0].label, "装上");
  token.guard = "other";
  state.battle = null;
  assist.tickEquip();
  assert.deepEqual(calls, [], "changed mission binding cancels pending equip");
  state.battle = {};
  assist.itemDoubleClick(12);
  assert.deepEqual(calls, []);
  state.battle = null;
  assist.tickEquip();
  token.slot = 4;
  assist.itemDoubleClick(4);
  assert.deepEqual(calls, [[12, -1, "other"], [4, -1, "other"]]);
});

test("item double-click uses, equips and unequips like the item window", () => {
  const calls = [];
  const record = (name) => (...args) => calls.push([name, ...args.filter(arg => arg !== undefined)]);
  const state = { field: null, battle: null, blocked: false };
  const inventory = { items: [
    { slot: 3, id: 30, name: "布衣" },
    { slot: 12, id: 1, name: "斧", type: 0, equip: 0 },
    { slot: 13, id: 2, name: "衣", type: 8, equip: 3 },
    { slot: 14, id: 3, name: "肉", type: 16, equip: -1, usable: true, field: 0, target: 0, image: 1 },
    { slot: 15, id: 4, name: "药", guard: "abc", type: 16, equip: -1, usable: true, field: 0, target: 1, image: 1 },
  ] };
  const assist = new FieldAssist(null, { state: () => state, details: () => ({ inventory }),
    itemUse: record("ItemUse"), itemMove: record("ItemMove") });
  assist.itemDoubleClick(14);
  assist.itemDoubleClick(15);
  assert.equal(assist.useChooser.slot, 15, "a self-or-pet item asks for the target first");
  assist.useOn(15, 2);
  assist.itemDoubleClick(3);
  assist.itemDoubleClick(12);
  assert.deepEqual(calls, [["ItemUse", 14, 0], ["ItemUse", 15, 2, "abc"], ["ItemMove", 3, -1], ["ItemUse", 12, 0]]);
  assert.deepEqual(assist.pendingEquip, []);
  // In battle the change waits as 处理中 and goes out once the battle is over.
  calls.length = 0;
  state.battle = {};
  assist.itemDoubleClick(13);
  assist.itemDoubleClick(3);
  assert.deepEqual(assist.pendingEquip.map((job) => job.label), ["替换", "卸下"]);
  assist.tickEquip();
  assert.deepEqual(calls, []);
  state.battle = null;
  assist.tickEquip();
  assert.deepEqual(calls, [["ItemUse", 13, 0], ["ItemMove", 3, -1]]);
  assert.deepEqual(assist.pendingEquip, []);
  assert.equal(itemActionKind({ slot: 2 }), "unequip");
  assert.equal(itemActionKind({ slot: 12, type: 0, equip: 2 }), "equip");
  assert.equal(itemActionKind({ slot: 12, type: 30, equip: -1 }), "", "pet equipment needs the item window");
  assert.equal(itemActionKind({ slot: 12, type: 16, equip: -1, usable: true, field: 0, target: 0, image: 1 }), "use");
  assert.equal(itemActionKind({ slot: 12, type: 16, equip: -1, usable: true, field: 0, target: 101, image: 1 }), "useOn");
  assert.equal(itemActionKind({ slot: 12, type: 16, equip: -1, usable: true, field: 1, target: 0, image: 1 }), "", "battle only");
});

test("right-click drops after one confirmation and a second right-click cancels", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 12 }, { slot: 11, id: 2, name: "花", pile: 1 }], t);
  h.assist.itemRightClick(10);
  assert.deepEqual(h.prompts, ["要丢掉 肉（共 12 个）吗？"]);
  assert.equal(h.sent.length, 8);
  assert.deepEqual([...h.assist.dropping()], [10], "丢弃中 shows on the item");
  h.serve();
  h.assist.itemRightClick(10);
  assert.equal(h.prompts.length, 1, "cancelling does not ask");
  assert.equal(h.assist.drops, null);
  assert.equal(h.assist.dropStatus, "已取消后续丢弃 肉，已发出的请求仍可能生效");
  assert.equal(h.assist.drops?.outcome, undefined);
});

test("batch drop: 确认 is the one confirmation for the ticked items", (t) => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 1 }, { slot: 11, id: 2, name: "花", pile: 2 }, { slot: 12, id: 3, name: "石", pile: 1 }], t);
  h.assist.batchDrop = true;
  h.assist.dropSelection.set(10, JSON.stringify(h.assist.host.details().inventory.items.find(item => item.slot === 10)));
  h.assist.dropSelection.set(11, JSON.stringify(h.assist.host.details().inventory.items.find(item => item.slot === 11)));
  h.assist.confirmBatchDrop();
  assert.equal(h.prompts.length, 0);
  assert.deepEqual(h.sent, [10, 11, 11]);
  assert.equal(h.assist.batchDrop, false);
  assert.equal(h.assist.dropSelection.size, 0);
  h.assist.batchDrop = true;
  h.assist.dropSelection.set(12, JSON.stringify(h.assist.host.details().inventory.items.find(item => item.slot === 12)));
  h.assist.cancelBatchDrop();
  assert.equal(h.assist.batchDrop, false);
  assert.equal(h.assist.dropSelection.size, 0);
});

const S = { rest: "rest", standby: "standby" };
const tiger = (slot, extra = {}) => ({ slot, name: `虎${slot}`, state: S.rest, hp: 10, rideInfo: "ok", ...extra });

test("pet status squares cycle as the owner set out", () => {
  const free = { battle: -1, ride: -1, pets: [tiger(0), tiger(1, { rideInfo: "no" })] };
  assert.deepEqual(petCycle(free.pets[0], free), ["rest", "standby", "battle", "ride", "battleRide"]);
  assert.deepEqual(petCycle(free.pets[1], free), ["rest", "standby", "battle"]);
  const fighting = { battle: 0, ride: -1, pets: [tiger(0), tiger(1), tiger(2, { rideInfo: "need:" })] };
  assert.deepEqual(petCycle(fighting.pets[1], fighting), ["rest", "standby", "ride"]);
  assert.deepEqual(petCycle(fighting.pets[2], fighting), ["rest", "standby"]);
  assert.equal(petStatus(fighting.pets[0], fighting), "battle");
  assert.equal(nextPetStatus(fighting.pets[0], fighting), "ride", "the battle pet itself still has the full cycle");
  const riding = { battle: -1, ride: 0, pets: [tiger(0), tiger(1)] };
  assert.deepEqual(petCycle(riding.pets[1], riding), ["rest", "standby", "battle"]);
  const both = { battle: 0, ride: 1, pets: [tiger(0), tiger(1), tiger(2)] };
  assert.deepEqual(petCycle(both.pets[2], both), ["rest", "standby"]);
  assert.equal(nextPetStatus(both.pets[2], both), "standby");
  both.pets[2].state = S.standby;
  assert.equal(nextPetStatus(both.pets[2], both), "rest");
  const fused = { battle: 0, ride: 0, pets: [tiger(0)] };
  assert.equal(petStatus(fused.pets[0], fused), "battleRide");
  assert.equal(nextPetStatus(fused.pets[0], fused), "rest");
  // Statuses the pet cannot take are skipped.
  assert.deepEqual(petCycle(tiger(3, { egg: {} }), free), ["rest"]);
  assert.deepEqual(petCycle(tiger(3, { hp: 0, rideInfo: "no" }), free), ["rest", "standby"]);
  const crowded = { battle: -1, ride: -1, pets: [0, 1, 2, 3, 4].map((slot) => tiger(slot, { state: slot < 4 ? S.standby : S.rest, rideInfo: "no" })) };
  assert.deepEqual(petCycle(crowded.pets[4], crowded), ["rest", "battle"], "at most four pets wait");
  assert.equal(petStatus({ slot: 0, state: "mail" }, free), "mail");
});

test("a status change sends the native requests in an order the server accepts", () => {
  const free = { battle: -1, ride: -1, pets: [tiger(0)] };
  assert.deepEqual(petTransition(free.pets[0], free, "standby"), [["PetState", 0, "standby"]]);
  assert.deepEqual(petTransition(tiger(0, { state: S.standby }), free, "battle"), [["PetState", 0, "battle"]]);
  const fights = { battle: 0, ride: -1, pets: [tiger(0)] };
  assert.deepEqual(petTransition(fights.pets[0], fights, "ride"), [["PetState", 0, "rest"], ["PetRide", 0]]);
  const rides = { battle: -1, ride: 0, pets: [tiger(0)] };
  assert.deepEqual(petTransition(rides.pets[0], rides, "battleRide"), [["PetRide", -1], ["PetState", 0, "battle"], ["PetRide", 0]],
    "the ride pet cannot be picked to fight, so fight first and mount after");
  const both = { battle: 0, ride: 0, pets: [tiger(0)] };
  assert.deepEqual(petTransition(both.pets[0], both, "rest"), [["PetRide", -1], ["PetState", 0, "rest"]]);
  const other = { battle: 1, ride: -1, pets: [tiger(0, { state: S.standby }), tiger(1)] };
  assert.deepEqual(petTransition(other.pets[0], other, "ride"), [["PetState", 0, "rest"], ["PetRide", 0]]);
  // A pet pushed out of its role goes to 待.
  assert.deepEqual(petTransition(other.pets[0], other, "battle"), [["PetState", 0, "battle"], ["PetState", 1, "standby"]]);
  const mounted = { battle: -1, ride: 1, pets: [tiger(0), tiger(1)] };
  assert.deepEqual(petTransition(mounted.pets[0], mounted, "ride"), [["PetRide", -1], ["PetRide", 0], ["PetState", 1, "standby"]]);

  const calls = [];
  const record = (name) => (...args) => calls.push([name, ...args.filter(arg => arg !== undefined)]);
  const state = { battle: null };
  const assist = new FieldAssist(null, { state: () => state, details: () => ({ pets: rides }), petState: record("PetState"), petRide: record("PetRide") });
  assist.cyclePet(0);
  assert.deepEqual(calls, [["PetRide", -1], ["PetState", 0, "battle"], ["PetRide", 0]]);
  calls.length = 0;
  state.battle = {};
  assist.cyclePet(0);
  assert.deepEqual(calls, [], "nothing changes in battle");
});

test("a blocked script with progress stays listed (#660)", () => {
  assert.equal(catalogListed({ id: "a" }, false), true);
  assert.equal(catalogListed({ id: "b", reason: "需要飞往地图 1000 的羽毛" }, false), false);
  assert.equal(catalogListed({ id: "b", reason: "需要飞往地图 1000 的羽毛" }, true), true);
  assert.equal(catalogListed({ id: "c", reason: "需要飞往地图 1000 的羽毛", progress: "已完成英雄岛前传，四圣石已有 1 颗" }, false), true);
  assert.equal(catalogListed({ id: "d", reason: "还缺羽毛", fillItems: [1] }, false), true);
});

test("script catalog searches map and output across categories, with runnable matches first", () => {
  const entries = [
    { id: "blocked", title: "补给", category: "交通", maps: ["渔村"], produces: ["精灵羽毛"], reason: "缺少条件" },
    { id: "route", title: "补给", category: "交通", produces: ["精灵羽毛"], chain: [{ route: "渔村 → 达那" }] },
    { id: "buy", title: "补给", category: "商店", steps: ["去渔村"], produces: ["精灵羽毛"], reason: "缺物", fillItems: [1] },
  ];
  const ids = (query, category, show = false) =>
    filterScriptCatalog(entries, query, category, show).map((entry) => entry.id);
  assert.deepEqual(ids(" 渔村　羽毛 ", "", true), ["route", "buy", "blocked"]);
  assert.deepEqual(ids("渔村 羽毛", "交通"), ["route"]);
  assert.deepEqual(ids("ＢＵＹ", ""), ["buy"]);
  assert.deepEqual(ids("", "交通"), ["route"]);
  assert.deepEqual(ids("", "交通", true), ["route", "blocked"]);
  assert.deepEqual(ids("不存在", ""), []);
});

test("two selected catalog IDs preview separately from confirmation, even with equal names", () => {
  const { assist } = harness();
  const main = readFileSync(join(modules, "main.js"), "utf8");
  assert.match(main, /send\(\{ t: "AssistPlanReq", \.\.\.command \}\)/);
  assert.match(main, /c\.on\("AssistPlanResult", \(m\) => assist\.reportPlan\(m\)\)/);
  const requests = [];
  assist.host.planScripts = (command) => requests.push(command);
  Object.assign(assist, {
    catalog: [{ id: "a", title: "交通" }, { id: "b", title: "交通" }],
    planFirst: {}, planNext: {}, planClear: {}, planText: {}, catalogSelect: { value: "a" }, catalogID: "a",
  });
  assist.setFirstPart("a");
  assist.sendPlan();
  assert.equal(requests.length, 0);
  assist.catalogSelect.value = assist.catalogID = "b";
  assist.sendPlan();
  assist.sendPlan();
  const parts = ["a", "b"];
  assert.deepEqual(requests, [{ action: "preview", parts }]);
  assert.match(assist.planText.textContent, /交通 \(a\).*交通 \(b\)/);
  assist.reportPlan({ parts: ["b", "a"], preview: { id: "bad" } });
  assert.equal(assist.planNext.disabled, true);
  assist.reportPlan({ parts, preview: { id: "ok", chain: [{ route: "甲到乙" }, { route: "乙到丙" }] } });
  assert.match(assist.planText.textContent, /甲到乙.*乙到丙/);
  assert.equal(assist.planNext.textContent, "确认连做");
  assist.sendPlan();
  assist.sendPlan();
  assert.deepEqual(requests.slice(1), [{ action: "confirm", parts, planId: "ok" }]);
  assist.reportPlan({ parts, gap: "请重新预览" });
  assert.equal(assist.planNext.textContent, "预览连做");
  assist.sendPlan();
  assist.setFirstPart("");
  assist.reportPlan({ parts, preview: { id: "old" } });
  assert.equal(assist.planNext.hidden, true);
  assert.equal(assist.planPreview, null);
  assist.setFirstPart("a");
  assist.sendPlan();
  assist.reportPlan({ parts, preview: { id: "paid", goldBudget: 200 } });
  assert.equal(assist.planNext.textContent, "预览连做");
  assert.match(assist.planText.textContent, /暂不支持付费连做/);
  assist.sendPlan();
  assert.equal(requests.at(-1).action, "preview");
  assist.reportPlan({ parts, preview: { id: "free" } });
  assist.sendPlan();
  assist.reportPlan({ parts, started: true });
  assert.equal(assist.planNext.hidden, true);
  assert.equal(assist.firstPart, "");
});

test("chain selection reveals later legs without overriding solo restrictions", () => {
  for (const initial of [false, true]) {
    const { assist } = harness();
    const entries = [{ id: "a", title: "达那到福村" },
      { id: "b", title: "交通", reason: "需到福村" },
      { id: "c", title: "交通", reason: "缺少羽毛" }];
    let visible;
    Object.assign(assist, {
      catalog: entries, showUnavailable: { checked: initial },
      catalogCategory: { value: "交通" }, catalogSearch: { value: "达那" },
      catalogSelect: { value: "a" }, planText: {}, planNext: {}, planClear: {}, planFirst: {},
      renderCatalog() {
        visible = filterScriptCatalog(entries, this.catalogSearch.value,
          this.catalogCategory.value, this.showUnavailable.checked).map(e => e.id);
        this.renderPlan();
      },
    });
    assist.setFirstPart("a");
    assert.deepEqual(visible, ["a", "b", "c"]);
    assert.match(assist.planText.textContent, /地图衔接和缺物/);
    assert.equal(catalogListed(entries[2], false), false);
    assist.catalogSearch.value = "交通";
    assist.setFirstPart("a");
    assert.equal(assist.catalogSearch.value, "交通");
    assist.setFirstPart("b");
    assist.setFirstPart("");
    assert.deepEqual(visible, initial ? ["a", "b", "c"] : ["a"]);
    assert.equal(assist.planNext.hidden, true);
  }
});

test("rebirth directory exposes each native stage in order and keeps original IDs and gates", () => {
  const quests = ["adult-rite", "elemental-caves", "genou-cave", "ruri-cave", "shinku-cave",
    "hekisei-cave", "dark-cave-entry", "dark-cave-maze", "dark-cave-upper"];
  const ids = [...quests.map((id) => "quest:" + id), "native-character-rebirth"];
  const entries = ids.map((id, i) => Object.freeze({ id, title: id, reason: "需要等级", category: i === 9 ? "转生" : "任务" })).reverse();
  entries.push({ id: "other", title: "四圣石", category: "任务", purpose: "需成人仪式" },
    { id: "pet", title: "宠物转生", category: "宠物转生" },
    { id: "old", title: "漆黑洞穴", category: "任务", reason: "此脚本包含尚未开放给真人的任务或交互指令" });
  const find = (group, folder = "", query = "", all = true) =>
    filterScriptCatalog(entries, query, group, all, folder).map((entry) => entry.id);
  assert.deepEqual(find("转生"), ids);
  assert.deepEqual(find("转生", "转生四洞"), ids.slice(1, 6));
  assert.deepEqual(find("任务", "转生四洞"), ids.slice(1, 6));
  assert.deepEqual(find("转生", "漆黑洞穴"), ids.slice(6, 9));
  assert.deepEqual(find("转生", "", "", false), []);
  assert.deepEqual(find("旧版参考"), ["old"]);
  for (const [query, index] of [["成人仪式", 0], ["四大洞", 1], ["风洞", 2], ["地洞", 3],
    ["红洞", 4], ["蓝洞", 5], ["漆黑洞穴", 6], ["精灵王", 9]]) {
    assert.equal(find("", "", query)[0], ids[index]);
  }
  assert.equal(find("").length, entries.length);
});

test("a level warning requires consent even without an item gap", (t) => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = (cmd) => sent.push(cmd);
  const entry = { id: "quest:adult-rite", title: "成人仪式", reason: "建议达到 30 级，当前 12 级", startAnyway: true };
  let answer = false;
  const prompts = withConfirm(t, () => answer);
  assert.equal(assist.startNative(entry), null);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /成人仪式.*\n等级提醒.*30 级.*12 级/);
  answer = true;
  assert.equal(assist.startNative(entry).startAnyway, true);
  assert.equal(sent.length, 1);
});

test("point protection is independent of encounter mode and releases on pause or stop", () => {
  const { assist } = harness();
  assist.policy.protectPoint = true;
  assert.equal(assist.protectsPoint(), false);
  assist.start(0);
  assert.equal(assist.protectsPoint(), true);
  assist.policy.stationary = false;
  assert.equal(assist.protectsPoint(), true);
  assist.pause();
  assert.equal(assist.protectsPoint(), false);
  assist.resume(20);
  assert.equal(assist.protectsPoint(), true);
  assist.finish("停止");
  assert.equal(assist.protectsPoint(), false);
  assist.policy.protectPoint = false;
  assist.reportTask({ state: "running", protectPoint: true });
  assert.equal(assist.protectsPoint(), true);
  assist.reportTask({ state: "paused", protectPoint: true });
  assert.equal(assist.protectsPoint(), false);
  assist.reportTask({ state: "running" });
  assert.equal(assist.protectsPoint(), false);
});

test("shipped field ignores click, hold and direction keys without dropping a script target", () => {
  const main = readFileSync(join(modules, "main.js"), "utf8");
  const start = main.indexOf("const protectPoint = assist.protectsPoint()");
  const end = main.indexOf("assist.tick(now);", start);
  assert.ok(start > 0 && end > start);
  const frame = new Function("assist", "f", "mouse", "keyDir", "ui", "modal", "battle", "now", main.slice(start, end));
  const { assist, field } = harness();
  field.actorAt = () => null;
  field.screenToGrid = () => [12, 15];
  const screen = { moveTick: 0 };
  const click = (mouse) => frame.call(screen, assist, field, { x: 11, y: 11, ...mouse }, () => 2,
    { overUi: () => false }, null, null, 3000);
  assist.reportTask({ state: "running", protectPoint: true });
  field.target = [4, 9];
  click({ clicked: true });
  click({ down: true, downAt: 0 });
  assert.deepEqual(field.target, [4, 9]);
  assert.equal(field.wantDir, -1);
  assert.equal(screen.moveMode, false);
  assist.reportTask({ state: "paused" });
  click({ clicked: true });
  assert.deepEqual(field.target, [12, 15]);
  assert.equal(field.wantDir, 2);
});

test("source folders distinguish departures and keep native rebirth in front", () => {
  const route = { id: "s2-a", title: "去地城", category: "交通", folder: "伊甸大陆交通 › 火城出发" };
  const task = { id: "s2-b", title: "找里奥", category: "任务", folder: "尼斯大陆任务 › 北岛任务 › 找里奥系列" };
  const sixth = { id: "s2-c", title: "去龙蜥洞", category: "任务", folder: "六转任务相关" };
  const rite = { id: "quest:adult-rite", title: "成人礼", category: "任务" };
  const entries = [route, sixth, task, rite];
  assert.deepEqual(filterScriptCatalog(entries, "火城出发", "交通", true), [route]);
  assert.deepEqual(filterScriptCatalog(entries, "里奥", "任务", true, task.folder), [task]);
  assert.deepEqual(filterScriptCatalog(entries, "", "转生", true), [rite, sixth]);
});

test("running the target offers a priced order and still asks about the flight", (t) => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = (c) => sent.push(c);
  const entry = { ...gapEntry, id: "quest:elemental-caves", title: "四大精灵洞窟连做",
    progress: "当前目标：碧青洞窟", ticket: "福尔德村羽毛" };
  let acceptTicket = false;
  const prompts = withConfirm(t, (s) => !s.includes("允许脚本按实际进度使用") || acceptTicket);
  assist.prepareTarget(entry);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /碧青洞窟[\s\S]*需要 1，现有 0[\s\S]*100 石币/);
  acceptTicket = true;
  assist.prepareTarget(entry);
  assert.equal(sent.length, 1);
  assert.deepEqual([sent[0].action, sent[0].id, sent[0].fillGold, sent[0].confirmTicket], ["fill", entry.id, 100, true]);
});

test("a goal requests its own connector and never starts a stale or declined suggestion", (t) => {
  const { assist } = harness();
  const calls = [];
  assist.host.planScripts = (req) => calls.push(req);
  const target = { id: "goal", title: "去洞口", reason: "起点不符", gaps: [{kind:"start", name:"去福村"}] };
  Object.assign(assist, { catalog: [{id:"first", title:"去福村"}, target], catalogID:target.id,
    catalogSelect:{value:target.id}, page:"script", message:{} });
  const reply = {parts:["first","goal"],preview:{id:"approved"}};
  let yes = false;
  withConfirm(t, () => yes);
  assist.prepareTarget(target);
  assist.reportPlan({ ...reply, checkSeq: calls.at(-1).checkSeq });
  assert.deepEqual(calls, [{action:"prepare", parts:["goal"], checkSeq:1}]);
  yes = true;
  assist.prepareTarget(target);
  assist.catalogID = "first";
  assist.reportPlan({ ...reply, checkSeq: calls.at(-1).checkSeq });
  assert.equal(calls.length, 2);
  assist.catalogID = "goal";
  assist.prepareTarget(target);
  assist.reportPlan({ ...reply, checkSeq: calls.at(-1).checkSeq });
  assert.deepEqual(calls.at(-1), {action:"confirm", parts:reply.parts, planId:"approved"});
});

test("returning to the hub needs a separate confirmation and rechecks only the same goal", (t) => {
  const {assist} = harness();
  const target = {id:"goal", reason:"先回村", gaps:[{kind:"return_hub"}]};
  Object.assign(assist,{catalog:[target],catalogID:"goal",catalogSelect:{value:"goal"},page:"script",message:{}});
  const calls = [];
  assist.host.planScripts = c => calls.push(c);
  const reply = {parts:["goal"],preview:{id:"hub-1",steps:["购买一张渔村羽毛"],goldBudget:7500}};
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  assist.prepareTarget(target);
  assist.reportPlan({ ...reply, checkSeq: calls.at(-1).checkSeq });
  assert.match(prompts[0], /渔村羽毛[\s\S]*7500/);
  assert.deepEqual(calls,[{action:"hub",parts:["goal"], checkSeq:1}]);
  accept = true;
  assist.prepareTarget(target);
  assist.reportPlan({ ...reply, checkSeq: calls.at(-1).checkSeq });
  assert.deepEqual(calls.at(-1),{action:"confirm-hub",parts:["goal"],planId:"hub-1"});
  assist.reportPlan({...reply,started:true});
  assist.reportTask({id:"hub-1",state:"done",detail:"到站"});
  assert.equal(assist.checkingTarget.id,"goal");
  assert.equal(calls.length,3);
});

test("auto flee follows the travel phase, not the lifetime of the script", () => {
  const { assist } = harness();
  const choose = (m = {}) => round(assist.battleOptions({ wild: true, ...m }), attack);
  assist.policy.autoFlee = true;
  assist.run = { mode: "route", cursor: 0, steps: parseRoute("走到 3 4\n遇敌 2\n等待战斗") };
  assert.equal(choose().kind, "escape");
  assert.deepEqual(choose().pet, [-1, -1]);
  for (const flag of ["event", "watch", "pvp", "noEscape"]) {
    assert.notEqual(choose({ [flag]: true }).kind, "escape");
  }
  for (const cursor of [1, 2]) {
    assist.run.cursor = cursor;
    assert.notEqual(choose().kind, "escape");
  }
  assist.run = null;
  assist.serverTask = { id: "training", state: "running" };
  const approach = { assistTravel: true, assistTraining: true };
  assert.equal(choose(approach).kind, "escape");
  assert.notEqual(choose({ assistTraining: true }).kind, "escape");
  assert.notEqual(choose({ ...approach, event: true }).kind, "escape");
  assert.notEqual(choose({ ...approach, noEscape: true, assistEscape: true }).kind, "escape");
  assist.serverTask.state = "paused";
  assert.notEqual(choose(approach).kind, "escape");
  assist.serverTask.state = "running";
  assist.policy.autoFlee = false;
  assert.notEqual(choose(approach).kind, "escape");
  assert.equal(choose({ assistEscape: true }).kind, "escape");
  assert.match(readFileSync(join(modules, "battle.js"), "utf8"), /noEscape: this.pvp \|\| this.event \|\| !!assist\?\.noEscape/);
});

test("dark cave chain is listed before fragments and needs final consent", (t) => {
  const id = "native-dark-rebirth";
  const entries = ["quest:dark-cave-entry", id].map(id => ({ id, title: id, category: "转生" }));
  assert.deepEqual(filterScriptCatalog(entries, "", "转生", true, "漆黑洞穴").map(e => e.id), [id, "quest:dark-cave-entry"]);
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = command => commands.push(command);
  const before = globalThis.confirm;
  t.after(() => {
    if (before === undefined) delete globalThis.confirm;
    else globalThis.confirm = before;
  });
  const detail = "交出地守护兽，回到 1 级？";
  assist.reportTask({ id, state: "paused", pauseKind: "confirm_rebirth", detail });
  globalThis.confirm = () => false;
  assist.toggleTaskPause();
  assert.deepEqual(commands, []);
  globalThis.confirm = text => text === detail;
  assist.toggleTaskPause();
  assert.deepEqual(commands, [{ action: "resume", confirmRebirth: detail }]);
});

test("task picker keeps the campaign ahead of ready segments and never invents an available target", () => {
  const main = Object.freeze({ id: "quest:elemental-caves", reason: "缺羽毛", progress: "只剩碧青" });
  const segment = { id: "quest:hekisei-cave" };
  const [group] = taskChoices([segment, main, { id: "old", title: "四大精灵洞窟连做" }]);
  assert.equal(group.target, main.id);
  assert.deepEqual([...group.choices], [[main.id, "连做"], [segment.id, "单段"]]);
  const [partial] = taskChoices([segment]);
  assert.equal(partial.target, "");
  assert.match(partial.label, /分段/);
  assert.equal(taskChoices([]).length, 0);
});

test("task picker separates preparation, handoffs and walking routes from old menus", () => {
  const choices = taskChoices(["quest:hero-island-campaign", "quest:hero-kamei-pole",
    "quest:hero-water-stone", "assa-06da460b2694", "assa-7d3e5e02c968",
    "s2-58204c3c9200", "assa-e52e9359865f", "assa-f19bc9d56fef"].map(id => ({ id })));
  const hero = choices.find(g => g.target === "quest:hero-island-campaign");
  assert.equal(hero.choices.get("quest:hero-kamei-pole"), "准备");
  assert.equal(hero.choices.get("quest:hero-water-stone"), "单段");
  assert.ok(choices.some(g => g.target === "assa-7d3e5e02c968"));
  assert.ok(choices.some(g => g.choices.get("s2-58204c3c9200") === "带路"));
  assert.equal(choices.find(g => g.title === "水城水怪").target, "");
  assert.ok(!choices.some(g => g.choices.has("assa-e52e9359865f") || g.choices.has("assa-f19bc9d56fef")));
  assert.deepEqual(taskChoices([{ id: "quest:five-brothers", reason: "尚未开放给真人" }]), []);
  const brothers = { id: "quest:five-brothers", title: "五兄弟之谜", category: "任务" };
  assert.deepEqual(filterScriptCatalog([brothers], "黄人龙", "", true), [brothers]);
  const [trial] = taskChoices([brothers]);
  assert.equal(trial.target, brothers.id);
  assert.match(trial.hint, /十楼.*达那羽毛.*兑奖另选.*达那村东门.*无需福尔德羽毛.*智慧晶石/);
});

test("airline and red rex keep manual handoffs visible without arming a route", () => {
  const rescue = { id: "quest:hero-island-rescue", title: "寻找失踪的孙女", category: "任务" };
  const gate = { id: "s2-a56fc31e6126", title: "福村到门的洞", category: "交通",
    folder: "任务带路 › 金飞航空", reason: "需要完成成人仪式" };
  const catalog = [{ id: "s2-989cc32a8c74" }, gate, rescue, { id: "s2-dff4ea3ecc0e" }];
  const choices = taskChoices(catalog);
  const airline = choices.find(g => g.title === "金飞航空");
  assert.equal(airline.target, "");
  assert.match(airline.label, /仅带路/);
  assert.deepEqual([...airline.choices.keys()], [gate.id, "s2-989cc32a8c74"]);
  const rex = choices.find(g => g.title === "红暴任务");
  assert.equal(rex.target, "");
  assert.deepEqual([...rex.choices.values()], ["单段", "带路"]);
  assert.deepEqual(filterScriptCatalog([gate], "金飞航空", "任务", true), [gate]);
  assert.deepEqual(filterScriptCatalog([rescue], "红暴", "任务", true), [rescue]);
  assert.ok(choices.find(g => g.title.startsWith("英雄岛")).choices.has(rescue.id));
});

test("handoffs only locate available entries within the selected task", () => {
  const flight = "s2-07e5407727dd";
  const fire = "quest:hero-fire-stone";
  const catalog = [flight, fire, "s2-a56fc31e6126"].map(id => ({ id }));
  const advice = [{ group: "airline", script: flight, hint: "去乘机点" }, { group: "red-rex", script: fire }];
  const find = (rows, hints, key) => taskChoices(rows, hints).find(g => g.handoff === key);
  const air = find(catalog, advice, "airline");
  assert.equal(air.suggested, flight);
  assert.equal(air.target, "");
  assert.equal(air.hint, "去乘机点");
  const rex = find(catalog, advice, "red-rex");
  assert.equal(rex.suggested, fire);
  assert.equal(rex.choices.get(flight), "带路");
  assert.equal(find(catalog.slice(1), advice, "airline").suggested, "");
  assert.equal(find(catalog, [{ group: "airline", script: fire }], "airline").suggested, "");
  assert.equal(find(catalog, [], "airline").suggested, "");
});

test("source folder shortcuts group routes without arming a target or hiding unmet requirements", () => {
  const rows = ["版本任务 › 3.0 › 动物园", "石器时代1.82→7.5任务 › 3.0任务",
    "带MM看风景脚本", "玛蕾菲雅 › 拿2转MM系列脚本", "8.0无毛交通 › 福村", "捉宠 › 海底", "捕捉脚本 › 海底", "捉骑宠"]
    .map((folder, i) => ({ id: "s2-" + i, native: true, title: "路线", folder,
      category: ["任务", "任务", "宠物培养", "宠物培养", "交通", "抓宠", "抓宠", "抓宠"][i], reason: "需要羽毛" }));
  const groups = taskChoices([...rows, { ...rows[0], native: false, id: "draft" },
    { ...rows[0], id: "old", reason: "尚未开放给真人" }]);
  assert.equal(groups.length, 5);
  assert.ok(groups.every(g => g.target === ""));
  assert.deepEqual([...groups.find(g => g.title === "3.0 任务").choices.keys()], ["s2-0", "s2-1"]);
  assert.equal(groups.find(g => g.title === "抓宠带路").choices.size, 3);
  for (const query of ["mm", "玛雷菲雅", "玛蕾菲雅"]) {
    assert.deepEqual(filterScriptCatalog(rows, query, "MM", true), rows.slice(2,4));
  }
  assert.deepEqual(filterScriptCatalog(rows, "3.0", "任务", true, "3.0 任务 › 动物园"), [rows[0]]);
  assert.deepEqual(filterScriptCatalog(rows, "无毛", "交通", true), [rows[4]]);
});

test("version handoffs work with a partial library and never select a route for the player", () => {
  const pairs = [
    ["精灵王后传 · 天空岛", "s2-96fa283747f4-walk828"],
    ["封印之间", "s2-bb076ffd7c36-walk828"],
    ["水城水怪", "s2-28d8865ed810-walk828"],
    ["动物园", "s2-e1fb0e978102-walk828"],
    ["金飞航空", "s2-a8e86cb82e2b-walk828"],
  ];
  for (const [name, id] of pairs) {
    const entry = { id, native: true, title: name, category: "任务", folder: "版本任务 › 2.5" };
    const groups = taskChoices([entry]);
    const group = groups.find(g => g.title === name);
    assert.equal(group.target, "");
    assert.deepEqual([...group.choices], [[id, "带路"]]);
    assert.ok(groups.some(g => g.title === "2.5 任务" && g.choices.has(id)));
  }
});

test("airline fishing routes are alternatives, independent of the dragon handoff", () => {
  const ids = ["s2-9e9e6aa16234", "s2-a8e86cb82e2b-walk828", "airline-fish-kuo"];
  const fish = ids.map(id => ({ id, category: "任务", title: id, native: true })).reverse();
  const gate = { id: "s2-a56fc31e6126" };
  const advice = [{ group: "airline", script: gate.id, hint: "去福村抓飞龙" }];
  const group = rows => taskChoices(rows, advice).find(g => g.handoff === "airline");
  assert.deepEqual([...group(fish).choices.keys()], ids);
  assert.match(group(fish).hint, /奇喀喀、萨村、柯奥.*选一条.*宠位.*手动遇敌/);
  assert.doesNotMatch(group(fish.slice(0, 1)).hint, /萨村|飞龙|奇喀喀/);
  assert.equal(group(fish).suggested, "");
  assert.equal(group(fish).target, "");
  const prep = { id: "airline-fish-prepared", native: true, category: "任务", fillItems: [13066], fillGold: 2000 };
  const both = group([...fish, prep]);
  assert.equal(both.choices.get(prep.id), "准备");
  assert.equal(both.choices.get(ids[0]), "带路");
  assert.match(both.hint, /奇喀喀、萨村、柯奥.*2000.*克邦凯斯.*加格.*25 级/);
  assert.doesNotMatch(both.hint, /飞龙|航空委托/);
  assert.doesNotMatch(group([prep]).hint, /洞内|飞龙/);
  assert.equal(group([prep, gate]).suggested, gate.id);
  const partial = [fish[0], { id: "s2-989cc32a8c74" }];
  assert.equal(group(partial).suggested, "");
  assert.doesNotMatch(group(partial).hint, /福村|飞龙/);
  assert.match(group(partial).hint, /柯奥.*缺少建议路线/);
  const manual = taskChoices(partial, [{ group: "airline", script: "", hint: "先手动过阵" }]);
  assert.match(manual.find(g => g.handoff === "airline").hint, /柯奥.*先手动过阵/);
  assert.equal(group([...fish, gate]).suggested, gate.id);
  assert.match(group([...fish, gate]).hint, /捉鱼.*去福村抓飞龙/);
  assert.equal(filterScriptCatalog(fish, "金飞捉鱼", "任务", true).length, 3);
});

test("a fish-only library does not direct the player to a missing dragon route", () => {
  const [group] = taskChoices([{ id: "s2-a8e86cb82e2b-walk828", native: true }],
    [{ group: "airline", script: "s2-a56fc31e6126", hint: "请去福村抓飞龙" }]);
  assert.match(group.hint, /萨村.*捉鱼/);
  assert.equal(group.suggested, "");
});

test("sea pass cancellation keeps movement and sends no order", (t) => {
  const old = globalThis.confirm;
  t.after(() => { if (old === undefined) delete globalThis.confirm; else globalThis.confirm = old; });
  const commands = [];
  const assist = Object.create(FieldAssist.prototype);
  assist.host = { takeMovement() { commands.push("move"); }, controlTask(cmd) { commands.push(cmd); } };
  assist.render = () => {};
  for (const id of [
    "assa-1145098d514b", "assa-bb8ccc8a4e6c", "assa-75b26f4d29df",
    "s2-ec2677588d7b", "s2-9cefd2582c82", "s2-8c65816a0118",
    "s2-76629b01e337", "s2-d7e9a1734fec", "s2-4904dee9c8af",
    "s2-8d54501c95eb", "s2-034dceffba76", "s2-194e75b3b487",
  ]) {
    commands.length = 0;
    const route = { id, title: "南岛海底关卡通行", goldBudget: 300 };
    globalThis.confirm = text => { assert.match(text, /单人.*300 石币.*取消将不启动/); return false; };
    assert.equal(assist.startNative(route), null);
    assert.deepEqual(commands, []);
    globalThis.confirm = () => true;
    assist.startNative(route);
    assert.equal(commands.length, 2);
    assert.equal(commands[1].goldLimit, 300);
    assert.equal(commands[1].confirmGold, true);
  }
});

test("pausing or stopping a route holds its remaining drops", t => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 17 }], t);
  h.assist.start(0, "route", "dropitem 肉\nend");
  h.assist.tick(10);
  h.serve();
  h.assist.pause();
  h.field.actors.clear();
  h.assist.tick(1400);
  assert.deepEqual(h.sent, []);
  h.assist.resume(1500);
  assert.equal(h.sent.length, 8);
  h.serve();
  h.assist.finish("已手动停止");
  h.field.actors.clear();
  h.assist.tick(3200);
  assert.deepEqual(h.sent, []);
  assert.equal(h.assist.drops, null);
});

test("changed slot and growing pile invalidate drop permission", t => {
  const item = { slot: 10, id: 1, name: "肉", pile: 9 };
  const h = dropHarness([item], t);
  h.assist.dropSelection.set(10, JSON.stringify(item));
  item.id++;
  h.assist.confirmBatchDrop();
  assert.deepEqual(h.sent, []);
  h.assist.dropItems([10], { confirm: false, now: 0 });
  h.serve();
  h.assist.tickDrops(1300);
  item.pile++;
  h.field.actors.clear();
  h.assist.tickDrops(2600);
  assert.deepEqual(h.sent, []);
  assert.equal(h.assist.drops, null);
});


test("declining the route drop list leaves movement and inventory alone", t => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 2 }], t);
  h.deny();
  h.assist.host.takeMovement = () => assert.fail("took movement");
  assert.throws(() => h.assist.start(0, "route", "丢弃道具 肉|石\nend"), /已取消/);
  assert.match(h.prompts[0], /肉、石/);
  assert.deepEqual(h.sent, []);
});

test("a route checks manual takeover and low HP before sending another drop", t => {
  for (const reason of ["manual", "hp"]) {
    const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 12 }], t);
    h.assist.start(0, "route", "dropitem 肉\nend");
    h.serve();
    h.field.actors.clear();
    if (reason === "manual") h.state.manual = true;
    else h.state.status.hp = 1;
    h.assist.tick(1400);
    assert.equal(h.assist.run, null);
    assert.deepEqual(h.sent, []);
  }
});

test("same template replacement and stale use target cannot act on a different item", t => {
  const item = { slot: 10, id: 1, name: "衣", params: "防御 +1", pile: 1 };
  const h = dropHarness([item], t);
  for (const [dx, dy] of AROUND) h.putGround(h.field.self.x + dx, h.field.self.y + dy);
  h.assist.dropItems([10], { confirm: false, now: 0 });
  item.params = "防御 +10";
  h.field.actors.clear();
  h.assist.tickDrops(1200);
  assert.equal(h.assist.drops, null);
  assert.deepEqual(h.sent, []);
  Object.assign(item, { name: "药", type: 16, equip: -1, usable: true, field: 0, target: 1, image: 1 });
  h.assist.host.itemUse = () => assert.fail("used a different item");
  h.assist.itemDoubleClick(10);
  assert.equal(h.assist.useChooser.slot, 10);
  item.id++;
  h.assist.useOn(10, 1);
  assert.equal(h.assist.useChooser, null);
});

test("a moved stack cannot finish a route drop", t => {
  const route = "dropitem 肉\nend";
  assert.notEqual(routeFingerprint(parseRoute(route)), routeFingerprint(parseRoute("dropitem 花\nend")));
  for (const [full, destination] of [[true, 11], [false, 11], [false, 3]]) {
    const item = { slot: 10, id: 1, name: "肉", pile: 2 };
    const h = dropHarness([item], t);
    h.field.canEnter = () => !full;
    h.assist.start(0, "route", route);
    h.assist.tick(10);
    const queue = h.assist.drops;
    assert.equal(h.sent.length, full ? 0 : 2);
    h.assist.host.details().inventory.items[0].slot = destination;
    h.assist.tick(1400);
    assert.equal(queue.outcome, "stopped");
    assert.equal(h.assist.run, null);
  }
});

test("reselecting a pending slot cannot acknowledge a moved unit", t => {
  const item = { slot: 10, id: 1, name: "肉", pile: 2 };
  const h = dropHarness([item], t);
  h.field.canEnter = () => false;
  h.assist.dropItems([10], { confirm: false, now: 0 });
  const queue = h.assist.drops;
  item.pile = 1;
  h.assist.dropSelection.set(10, JSON.stringify(item));
  h.assist.confirmBatchDrop();
  assert.equal(queue.outcome, "stopped");
  assert.equal(queue.done, 0);
  assert.deepEqual(h.sent, []);
});

test("partial cancellation never reports a false batch total", t => {
  const h = dropHarness([{ slot: 10, id: 1, name: "肉", pile: 2 }, { slot: 11, id: 2, name: "花", pile: 1 }], t);
  h.assist.dropItems([10, 11], { confirm: false, now: 0 });
  h.sent.splice(1);
  h.serve();
  h.assist.cancelDrop(10);
  h.assist.tickDrops(1500);
  h.serve();
  h.assist.tickDrops(3000);
  assert.equal(h.assist.drops, null);
  assert.match(h.assist.dropStatus, /其余道具已丢完/);
  assert.deepEqual(h.assist.host.details().inventory.dropCounts.slice(10), [1, 1]);
});

test("compass groups only available legs in travel order without selecting a spend", () => {
  const rows = ["s2-163beb2c0536-walk874", "quest:compass-guardians", "quest:compass-summit"]
    .map((id, i) => ({ id, native: true, category: "任务", title: "方位之祀",
      folder: i ? "" : "版本任务 › 1.82", reason: "还没到达" }));
  const groups = taskChoices([...rows].reverse());
  const card = groups.find(g => g.title === "方位之祀");
  assert.equal(card.target, "");
  assert.deepEqual([...card.choices], rows.map((e, i) => [e.id, i ? "单段" : "带路"]));
  assert.match(card.hint, /十楼.*兑奖/);
  const version = groups.find(g => g.title === "1.82 任务");
  assert.equal(version.choices.get(rows[2].id), "单段");
  assert.doesNotMatch(version.label, /带路/);
  assert.equal(filterScriptCatalog(rows, "方位", "任务", true, "1.82 任务").length, 3);
  const first = taskChoices(rows.slice(0,1)).find(g => g.title === card.title);
  assert.equal(first.choices.size, 1);
  assert.equal(first.target, "");
  assert.match(first.label, /仅带路/);
  assert.doesNotMatch(first.hint, /九楼|兑奖/);
});

test("mail and medicine keep manual handoffs separate from wild capture", () => {
  for (const [title, alias, ids] of [
    ["水田家送信", "卡伊特", ["s2-6cee9cb58348", "s2-4166679c078f-p1388", "s2-6a843af81948", "s2-4166679c078f"]],
    ["逃走的呼拔拔", "麻痹解药", ["s2-7e8d53dcfeb5", "s2-72bc7913ac23", "s2-72bc7913ac23-p174", "s2-2e21a5bb76c3", "s2-72bc7913ac23-p345"]]
  ]) {
    const rows = [...ids, "s2-fc6dacb1af8e-walk"].reverse().map(id => ({ id, title: id, native: true, category: "任务" }));
    const group = taskChoices(rows).find(g => g.title === title);
    assert.deepEqual([...group.choices.keys()], ids);
    assert.equal(group.target, "");
    assert.match(group.label, /仅带路/);
    assert.match(group.hint, /手动/);
    assert.equal(filterScriptCatalog(rows, alias, "任务", true).length, ids.length);
  }
});

test("blue ranch captures only a permitted adult and keeps the separate walks", () => {
  const ids = ["quest:ranch-blue", "s2-b4f2b0f77452", "s2-b4f2b0f77452-p94", "s2-b4f2b0f77452-p154"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务" }));
  const group = taskChoices(rows).find(g => g.title === "卡鲁它那牧场");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /亲自确认.*450/);
  const { assist } = harness();
  const name = "克克洛斯";
  const wild = { wild: true, assistCapture: name, fighters: [
    fighter(15, name, 1, { level: 25, captureDenied: true }),
    fighter(16, name, 1, { level: 30 }),
    fighter(17, name, 1, { level: 27 }),
  ] };
  assist.serverTask = { id: ids[0], state: "running" };
  assist.battleStarted(wild, false);
  const options = assist.battleOptions(wild);
  assert.deepEqual([...options.capture.targets], [17]);
  const fighters = new Map([fighter(0, "人物"), fighter(5, "战宠"), wild.fighters[2]].map(f => [f.slot, f]));
  fighters.set(16, fighter(16, "伴怪", 1));
  const mixed = round(options, mercy, { fighters });
  assert.equal(mixed.target, 16);
  assert.deepEqual(mixed.pet, [-1, -1]);
  const guard = { id: 2, slot: 1, field: 0 };
  const pet = { name: "战宠", loyalty: 100, atk: 50, skills: [attack, guard, mercy] };
  assert.deepEqual(round(options, mercy, { fighters, pet }).pet, [1, 5]);
  fighters.set(15, fighter(15, "伴怪乙", 1));
  assert.deepEqual(round(options, mercy, { fighters, pet }).pet, [1, 5]);
  fighters.delete(15);
  fighters.delete(16);
  const result = round(options, mercy, { fighters });
  assert.equal(result.kind, "capture");
  assert.equal(result.target, 17);
  assist.battleTurn([{ kind: "capture", target: 17, ok: true }], 0);
  assert.equal(assist.battleOptions(wild).flee, true);
  assist.serverTask = { id: "capture:191", state: "running" };
  assist.battleStarted(wild, false);
  assert.equal(assist.battleOptions(wild).capture.level, 1);
});

test("ranch walks stay ordered without promising automatic capture or delivery", () => {
  const ids = ["", "-p94", "-p154"].map(s => "s2-b4f2b0f77452" + s);
  const rows = ids.map((id, i) => ({ id, title: "卡鲁它那牧场 " + i, native: true, category: "任务",
    folder: "版本任务 › 1.82", reason: i === 1 ? "请先到路线入口（地图 20901）" : "" })).reverse();
  const group = taskChoices(rows).find(g => g.title === "卡鲁它那牧场");
  assert.equal(group.ordered, true);
  assert.deepEqual([...group.choices.keys()], ids);
  assert.equal(group.target, "");
  assert.match(group.label, /仅带路/);
  assert.match(group.hint, /手动.*寄存/);
  assert.equal(filterScriptCatalog(rows, "卡鲁他那牧场 带路", "任务", true).length, 3);
});

test("dream cave separates optional feather shop, direct travel and night entrance", () => {
  const ids = ["-walk874", "", "-p19", "-night874"].map(s => "s2-a92af8604141" + s);
  const rows = ids.map(id => ({ id, native: true, title: "梦幻洞窟", category: "任务", folder: "版本任务 › 1.82" }));
  const card = taskChoices([...rows].reverse()).find(g => g.title === "梦幻洞窟");
  assert.equal(card.target, "");
  assert.deepEqual([...card.choices.keys()], ids);
  const pickup = { id: "quest:dream-light", native: true, title: "梦幻洞窟 · 向老人领取先见之光", category: "任务" };
  const group = taskChoices([pickup, ...rows]).find(g => g.title === "梦幻洞窟");
  assert.deepEqual([...group.choices.keys()], [...ids.slice(0,3), pickup.id, ids[3]]);
  assert.equal(group.choices.get(pickup.id), "单段");
  assert.match(group.hint, /成人礼.*前三次.*留一格/);
  assert.deepEqual(filterScriptCatalog([pickup], "梦幻 先见之光", "任务", true), [pickup]);
  const old = taskChoices(rows.slice(1,3)).find(g => g.title === "梦幻洞窟");
  assert.deepEqual([...old.choices.keys()], ids.slice(1,3));
  assert.deepEqual(filterScriptCatalog(rows, "福村 直达", "任务", true), [rows[0]]);
  assert.deepEqual(filterScriptCatalog(rows, "巫女处", "任务", true), [rows[2]]);
  assert.deepEqual(filterScriptCatalog(rows, "夜间洞口", "任务", true), [rows[3]]);
  const maze = { ...rows[0], id: "s2-a92af8604141-maze874" };
  const day = { ...rows[0], id: "s2-dde9cbd97260-day874" };
  assert.deepEqual(filterScriptCatalog([day, maze], "日间 守卫", "任务", true), [day]);
  const complete = taskChoices([day, maze, pickup, ...rows]).find(g => g.title === "梦幻洞窟");
  assert.deepEqual([...complete.choices.keys()], [...group.choices.keys(), maze.id, day.id]);
  assert.match(complete.hint, /停在守卫前/);
  assert.match(complete.hint, /日夜均可按送信次数选挑战/);
  const deliveries = [1, 2, 3].map(i => ({ ...pickup, id: "quest:dream-deliver-" + i, title: "挑战守卫并向仙人交付（第" + i + "次）" }));
  const all = taskChoices([...deliveries].reverse().concat(day, maze, pickup, rows)).find(g => g.title === "梦幻洞窟");
  assert.deepEqual([...all.choices.keys()], [...complete.choices.keys(), ...deliveries.map(d => d.id)]);
  assert.equal(all.choices.get(deliveries[0].id), "单段");
  assert.match(all.hint, /开战时不扣道具.*胜后.*全部先见之光/);
  assert.deepEqual(filterScriptCatalog(deliveries, "梦幻洞窟 第2次", "任务", true), [deliveries[1]]);
  assert.deepEqual(filterScriptCatalog([...rows, maze], "夜间 守卫", "任务", true), [maze]);
});

test("compass shrine alias finds travel and both native legs", () => {
  const rows = ["s2-163beb2c0536-walk874", "quest:compass-guardians", "quest:compass-summit"]
    .map(id => ({ id, native: true, category: "任务", title: "方位之祀" }));
  assert.equal(filterScriptCatalog(rows, "方位之祠", "任务", true).length, 3);
});

test("dream cave requires an explicit elder handoff decision in both chain paths", (t) => {
  let accepted = false;
  const prompts = withConfirm(t, () => accepted);
  for (const id of ["s2-a92af8604141-night874", "s2-dde9cbd97260-day874"]) for (const auto of [true, false]) {
    const { assist } = harness();
    const first = { id: "s2-a92af8604141-walk874", title: "福村到老人" };
    const goal = { id, title: "洞窟带路", reason: "起点不符", gaps: [{ kind: "start" }] };
    const calls = [];
    assist.host.planScripts = c => calls.push(c);
    Object.assign(assist, { catalog: [first, goal], catalogID: goal.id, catalogSelect: { value: goal.id },
      page: "script", message: {}, planText: {}, planFirst: {}, planNext: {}, planClear: {} });
    const parts = [first.id, goal.id];
    const reply = { parts, preview: { id: "trip", chain: [{ route: "去老人处" }, { route: "去洞口" }] } };
    accepted = false;
    if (auto) assist.prepareTarget(goal);
    else { assist.setFirstPart(first.id); assist.sendPlan(); }
    assist.reportPlan({ ...reply, checkSeq: calls.at(-1).checkSeq });
    if (!auto) assist.sendPlan();
    assert.match(prompts.at(-1), /不停下接任务.*先见之光/);
    assert.equal(calls.length, 1);
    accepted = true;
    if (auto) { assist.prepareTarget(goal); assist.reportPlan({ ...reply, checkSeq: calls.at(-1).checkSeq }); }
    else assist.sendPlan();
    assert.deepEqual(calls.at(-1), { action: "confirm", parts, planId: "trip" });
  }
});

test("dream light stays visible with no free slot and asks before starting", (t) => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  const pickup = { id: "quest:dream-light", title: "梦幻洞窟 · 向老人领取先见之光", native: true,
    reason: "需要 1 格道具栏空位，当前 0 格", startAnyway: true };
  assert.equal(catalogListed(pickup, false), true);
  let answer = false;
  const prompts = withConfirm(t, () => answer);
  assist.prepareTarget(pickup);
  assert.match(prompts[0], /1 格道具栏空位/);
  assert.equal(sent.length, 0);
  answer = true;
  assist.prepareTarget(pickup);
  assert.equal(sent.length, 1);
  assert.equal(sent[0].id, pickup.id);
  assert.equal(sent[0].startAnyway, true);
});

test("dream deliveries warn about all copies before sending consent", (t) => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  for (const round of [1, 2, 3]) {
    const entry = { id: "quest:dream-deliver-" + round, native: true, materialIDs: [2603] };
    accept = false;
    assert.equal(assist.startNative(entry), null);
    assert.match(prompts.at(-1), /开战时不扣道具.*已过守卫.*全部先见之光.*一份奖励/);
    assert.equal(sent.length, round - 1);
    accept = true;
    assist.startNative(entry);
    assert.equal(sent.length, round);
    assert.equal(sent.at(-1).id, entry.id);
    assert.deepEqual(sent.at(-1).confirmItems, [2603]);
  }
});

test("standby instructions show attainable replacement thresholds", () => {
  const view = { policy: { petSwapHP: 30, petSwapLoyalty: 60 }, swapHint: {} };
  const hint = () => {
    FieldAssist.prototype.updateSwapHint.call(view);
    return view.swapHint.textContent;
  };
  assert.match(hint(), /人物.*彩色方块.*待.*50%.*70/);
  Object.assign(view.policy, { petSwapHP: 95, petSwapLoyalty: 91 });
  assert.match(hint(), /100%.*忠诚度至少 100/);
  Object.assign(view.policy, { petSwapHP: 0, petSwapLoyalty: 0 });
  assert.match(hint(), /50%/);
  assert.doesNotMatch(hint(), /忠诚度/);
});

test("standby gaps match server integer HP and loyalty limits", () => {
  const p = { hp: 50, maxHp: 101, loyalty: 99 };
  const policy = { petSwapHP: 30, petSwapLoyalty: 91 };
  assert.equal(standbyHint(p, policy), "体力差 1 · 忠诚差 1");
  assert.equal(standbyHint({ ...p, hp: 51, loyalty: 100 }, policy), "体力、忠诚达标");
  assert.equal(standbyHint({ ...p, hp: 51 }, { petSwapHP: 0, petSwapLoyalty: 0 }), "体力达标");
  assert.equal(standbyHint({ maxHp: 101 }, { petSwapHP: 99, petSwapLoyalty: 60 }), "体力差 101 · 忠诚差 70");
  assert.equal(standbyHint({}, policy), "等待体力数据");
});

test("duplicate names show human slots without changing item identity", () => {
  const items = [0, 9, 40].map(slot => ({ slot, name: "羽毛" }));
  assert.deepEqual(items.map(item => itemDisplayName(item, items)), ["羽毛（装备 1）", "羽毛（背包 1）", "羽毛（背包 32）"]);
  assert.equal(itemDisplayName(items[1], [items[1]]), "羽毛");
  assert.deepEqual(items.map(item => item.name), ["羽毛", "羽毛", "羽毛"]);
});

test("mount recovery follows battle pet until explicitly split and can be zero", () => {
  const { assist } = harness();
  const sent = [];
  assist.host.configure = config => sent.push(config);
  assist.key = "ride-recovery";
  Object.assign(assist.policy, { recovery: true, petHP: 68 });
  assist.syncPolicy();
  assert.equal(sent.at(-1).petHP, 68);
  assert.equal(sent.at(-1).separateRideHP, undefined);
  Object.assign(assist.policy, { separateRideHP: true, rideHP: 0 });
  assist.syncPolicy();
  assert.equal(sent.at(-1).separateRideHP, true);
  assert.equal(sent.at(-1).rideHP, 0);
  assist.policy.recovery = false;
  assist.syncPolicy();
  assert.equal(sent.at(-1).petHP, 0);
  assert.equal(sent.at(-1).separateRideHP, undefined);
  assert.equal(sent.at(-1).rideHP, undefined);
});

test("field recovery distinguishes variants and older servers never get unrestricted permission", () => {
  const items = [
    { name: "回复药", id: 1500, memo: "大", fieldHPKey: "a" },
    { name: "回复药", id: 1501, memo: "小", fieldHPKey: "b" },
  ];
  assert.deepEqual(recoveryChoices([...items, items[0]], "fieldHPKey").map(c => c.label),
    ["回复药 · 大 (#1500)", "回复药 · 小 (#1501)"]);
  const { assist } = harness();
  assist.key = "supplies";
  const sent = [];
  assist.host.configure = config => sent.push(config);
  Object.assign(assist.policy, { recovery: true, medicine: true, spirits: true, fieldHPKey: "b", fieldSpiritKey: "c" });
  assist.syncPolicy();
  assert.deepEqual([sent.at(-1).medicine, sent.at(-1).spirits, sent.at(-1).fieldHPKey,
    sent.at(-1).fieldMPKey, sent.at(-1).fieldSpiritKey], [false, false, "b", "", "c"]);
  assist.policy.recovery = false;
  assist.syncPolicy();
  assert.equal(sent.at(-1).fieldHPKey, undefined);
  assert.equal(sent.at(-1).fieldSpiritKey, undefined);
});

test("rollback never converts a restricted recovery policy to unlimited use", () => {
  const p = { recovery: true, medicine: true, spirits: true, fieldMPKey: "mp", fieldSpiritKey: "magic" };
  const saved = storedRecoveryPolicy(p);
  assert.equal(saved.medicine, false);
  assert.equal(saved.spirits, false);
  assert.deepEqual(restoreRecoveryPolicy(saved), p);
  const off = { ...p, medicine: false, spirits: false };
  assert.deepEqual(restoreRecoveryPolicy(storedRecoveryPolicy(off)), off);
});

test("supply filtering combines text and exact resident selectors without broadening them", () => {
  const items = [
    { id: 1500, name: "回复药", memo: "大", fieldHPKey: "a" },
    { id: 1501, name: "回复药", memo: "小", fieldHPKey: "b" },
    { id: 1500, name: "回复药", memo: "大瓶", fieldHPKey: "c" },
  ];
  const choices = recoveryChoices(items, "fieldHPKey");
  const keys = q => choices.filter(c => matchesSupply(c, q)).map(c => c.key);
  assert.deepEqual(keys("大 回复药"), ["a", "c"]);
  assert.deepEqual(keys("回复药#大"), ["a"]);
  assert.deepEqual(keys("1501@回复药 | 回复药#大"), ["a", "b"]);
  assert.deepEqual(keys("1500@回复药#小|"), []);
  assert.deepEqual(keys("#1501"), ["b"]);
  assert.deepEqual(keys("?复#大"), ["a", "c"]);
  assert.deepEqual(keys("1501@?药#大"), []);
  assert.deepEqual(keys("?#瓶 | 1501@?复"), ["b", "c"]);
  assert.deepEqual(keys("?大"), []);
  assert.deepEqual(keys("?|?#"), []);
  assert.deepEqual(keys("  "), ["a", "b", "c"]);
  const [spirit] = recoveryChoices([{ id: 7, name: "项链", magic: "治愈", magicMemo: "恢复 HP", magicMp: 3, fieldSpiritKey: "s" }], "fieldSpiritKey");
  assert(matchesSupply(spirit, "hp 项链"));
  assert(matchesSupply(spirit, "7@治愈#恢复 HP"));
  assert(!matchesSupply(spirit, "7@项链"));
  assert(matchesSupply(spirit, "7@?愈#HP"));
  assert(!matchesSupply(spirit, "?项链#HP"));
  assert(!matchesSupply(spirit, "?#耗气"));
});

test("medicine limits do not enable unrestricted medicine on rollback", () => {
  const { assist } = harness();
  const sent = [];
  assist.host.configure = config => sent.push(config);
  assist.key = "capped-recovery";
  const p = { recovery: true, medicine: true, limitMedicineHP: true, medicineHP: 40, petMedicineHP: 0, fieldHPKey: "hp", fieldMPKey: "mp" };
  const saved = storedRecoveryPolicy(p);
  assert.equal(saved.medicine, false);
  assert.equal(saved.limitedMedicine, false);
  assert.deepEqual(restoreRecoveryPolicy(saved), p);
  Object.assign(assist.policy, p);
  assist.syncPolicy();
  const cfg = sent.at(-1);
  assert.equal(cfg.medicine, false);
  assert.equal(cfg.fieldHPKey, undefined);
  assert.equal(cfg.fieldMPKey, undefined);
  assert.equal(cfg.limitMedicineHP, true);
  assert.equal(cfg.petMedicineHP, 0);
  assert.equal(cfg.medicineHP, 40);
  assert.equal(cfg.limitedHPKey, "hp");
  assert.equal(cfg.limitedMPKey, "mp");
  assist.policy.medicine = false;
  assist.syncPolicy();
  assert.equal(sent.at(-1).limitMedicineHP, undefined);
  assert.equal(sent.at(-1).limitedHPKey, undefined);
});

test("standby slots keep player priority, ignore invalid data and reset to automatic", () => {
  const { assist } = harness();
  const configs = [];
  assist.host.configure = config => configs.push(config);
  assist.key = "standby-order";
  const saved = storedRecoveryPolicy({ petSwap: true, petSwapOrder: [3, 1, 3, -1, 5, "2", null, 1.5, 0] });
  Object.assign(assist.policy, restoreRecoveryPolicy(JSON.parse(JSON.stringify(saved))));
  assist.syncPolicy();
  assert.deepEqual(configs.at(-1).petSwapOrder, [3, 1, 0]);
  assist.policy.petSwapOrder = [1, 3];
  assist.syncPolicy();
  assert.deepEqual(configs.at(-1).petSwapOrder, [1, 3]);
  assist.policy.petSwapOrder = [];
  assist.syncPolicy();
  assert.deepEqual(configs.at(-1).petSwapOrder, []);
  assert.equal(configs.at(-1).petSwap, true);
  assist.policy.petSwapOrder = "broken";
  assist.syncPolicy();
  assert.equal(configs.length, 3);
});

test("task names find all picker roles without arming routes or promoting legacy references", () => {
  const rows = [
    ["quest:genou-cave", "玄黄洞窟"],
    ["quest:elemental-caves", "四洞连做"],
    ["quest:hero-kamei-pole", "制作仙人钓竿"],
    ["quest:hero-island-campaign", "英雄岛连做"],
    ["s2-07e5407727dd", "福村到乘机点"],
    ["s2-ecae96cced88", "伊甸园到地城"],
    ["s2-96fa283747f4-walk828", "前往守护者"],
    ["assa-94b0d99e1d35", "达那出发"],
  ].map(([id, title]) => ({ id, title, category: "任务", native: true }));
  rows[4].maps = ["米兰达机场"];
  rows[6].reason = "需要完成前置";
  rows[7].reason = "尚未开放给真人";
  const search = (query, show = true) => filterScriptCatalog(rows, query, "", show).map(r => r.id);
  for (const group of taskChoices(rows)) {
    const ids = search(group.title);
    for (const id of group.choices.keys()) assert.ok(ids.includes(id), group.title + " " + id);
  }
  assert.deepEqual(search("四大洞"), ["quest:elemental-caves", "quest:genou-cave"]);
  assert.deepEqual(search("英雄岛 准备"), ["quest:hero-kamei-pole"]);
  assert.deepEqual(search("红暴 米兰达"), ["s2-07e5407727dd"]);
  assert.deepEqual(search("金飞航空 带路"), ["s2-07e5407727dd"]);
  assert.deepEqual(search("伊甸五城步行 地城"), ["s2-ecae96cced88"]);
  assert.deepEqual(search("天空岛", false), []);
  assert.deepEqual(search("五兄弟"), []);
  assert.deepEqual(filterScriptCatalog(rows, "天空岛", "交通", true), []);
  assert.deepEqual(filterScriptCatalog(rows, "天空岛", "任务", true, "英雄岛"), []);
});

test("roles stay with one task, including generated version and MM folders", () => {
  const pole = { id: "quest:hero-kamei-pole", title: "制作仙人钓竿", category: "任务", maps: ["水池"] };
  const v = { id: "version", title: "到达出口", category: "任务", native: true, folder: "版本任务 › 2.5" };
  const mm = { id: "mm", title: "到景点", category: "任务", native: true, folder: "玛蕾菲雅 › 看风景" };
  const search = query => filterScriptCatalog([pole, v, mm], query, "", true);
  assert.deepEqual(search("金格萨贝鲁 目标"), []);
  assert.deepEqual(search("英雄岛 目标"), []);
  assert.deepEqual(search("英雄岛 制作 目标"), []);
  assert.deepEqual(search("制作 英雄岛 准备"), [pole]);
  assert.deepEqual(search("金格萨贝鲁 准备 水池"), [pole]);
  assert.deepEqual(search("仙人钓杆 目标"), [pole]);
  assert.deepEqual(search("2.5 任务 带路"), [v]);
  assert.deepEqual(search("MM · 看风景 带路"), [mm]);
});

test("role words in ordinary full text still find scripts outside picker tasks", () => {
  const script = { id: "local", title: "村内散步", purpose: "准备鱼饵" };
  assert.deepEqual(filterScriptCatalog([script], "散步 准备", "", true), [script]);
});

test("standby priority stays with its character across logout and reset", (t) => {
  const storage = new Map();
  const previous = Object.getOwnPropertyDescriptor(globalThis, "localStorage");
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: {
    getItem: key => storage.get(key) ?? null,
    setItem: (key, value) => storage.set(key, String(value)),
  } });
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, "localStorage", previous);
    else delete globalThis.localStorage;
  });

  const { assist } = harness();
  const sent = [];
  assist.host.configure = ({ petSwap, petSwapOrder }) => sent.push([petSwap, petSwapOrder]);
  assist.character("甲");
  assist.policy.petSwap = true;
  assist.policy.petSwapOrder = [3, 1];
  assist.savePolicy();
  assist.character("乙");
  assist.policy.petSwap = true;
  assist.policy.petSwapOrder = [0];
  assist.savePolicy();
  assist.character("");
  assist.character("甲");
  assist.policy.petSwapOrder = [];
  assist.savePolicy();
  assist.character("乙");
  assist.character("甲");
  assert.deepEqual(sent, [
    [false, []], [true, [3, 1]],
    [false, []], [true, [0]],
    [true, [3, 1]], [true, []],
    [true, [0]], [true, []],
  ]);
});

test("rebirth links offer available prerequisites, next steps and alternatives only", () => {
  const ids = ["quest:adult-rite", "quest:elemental-caves", "native-dark-rebirth", "native-character-rebirth"];
  const catalog = ids.map(id => ({id, reason:"条件待补"}));
  const links = i => rebirthChoices(ids[i], catalog);
  assert.deepEqual(links(1).map(x => x.target), [ids[0], ids[2]]);
  assert.match(links(1)[0].label, /前置.*01 成人礼/);
  assert.match(links(0)[0].label, /02 四大/);
  assert.match(links(1)[1].label, /03 漆黑/);
  assert.match(links(2)[1].label, /也可选.*精灵王/);
  assert.equal(links(3)[0].target, ids[2]);
  assert.deepEqual(rebirthChoices(ids[0], []), []);
  assert.deepEqual(rebirthChoices("other", catalog), []);
});

test("dark chain explains a pause before departure even when a level is missing", t => {
  const { assist } = harness();
  const prompts = withConfirm(t, () => false);
  const entry = { id: "native-dark-rebirth", title: "漆黑洞穴连做", reason: "人物转生需要达到 80 级", startAnyway: true };
  assert.equal(assist.startNative(entry), null);
  assert.match(prompts[0], /80 级.*\n启动后会先暂停/);
  assert.doesNotMatch(prompts[0], /可以先出发/);
});

test("goal checks time out without losing the selection or authorizing a late route", (t) => {
  const prompts = withConfirm(t, () => true);
  for (const kind of ["catalog", "start", "return_hub"]) {
    const { assist } = harness();
    const target = { id: "goal", title: "去洞口", reason: "起点不符", gaps: [{ kind }] };
    const calls = [];
    Object.assign(assist, { catalog: [{ id:"first" }, target], catalogID: target.id,
      catalogSelect: { value: target.id }, page: "script", message: {} });
    assist.host.requestCatalog = () => calls.push("catalog");
    assist.host.planScripts = req => calls.push(req.action);
    const request = () => kind === "catalog" ? assist.checkTarget(target) : assist.prepareTarget(target);
    const pending = () => assist.checkingTarget || assist.preparingRoute;
    const late = (checkSeq) => assist.reportPlan({ checkSeq, ...(kind === "return_hub"
      ? { parts:["goal"], preview:{ id:"hub-1", steps:["回村"], goldBudget:7500 } }
      : { parts:["first","goal"], preview:{ id:"approved" } }) });
    request();
    pending().until = -1;
    assist.tick(100);
    assert.match(assist.message.textContent, /超时.*运行/);
    assert.ok(!pending());
    assert.equal(assist.catalogID, target.id);
    if (kind !== "catalog") late(1);
    request();
    if (kind === "catalog") assist.setCatalog([], [], 1);
    else late(1);
    assert.equal(pending().checkSeq, 2);
    assert.equal(assist.catalog[1], target);
    assert.deepEqual(calls, Array(2).fill(({catalog:"catalog", start:"prepare", return_hub:"hub"})[kind]));
    pending().until = -1;
    if (kind !== "catalog") late(2);
    else assist.tick(101);
    assert.match(assist.message.textContent, /超时.*运行/);
    request();
    assist.message.textContent = "别的提示";
    pending().until = -1;
    assist.tick(102);
    assert.equal(assist.message.textContent, "别的提示");
    if (kind !== "catalog") {
      request();
      assist.expirePreparation(true);
      assert.match(assist.message.textContent, /目录已刷新.*运行/);
      late(4);
      assert.ok(!pending());
    }
  }
  assert.equal(prompts.length, 0);
});

// #2822: logging in again clears the scripts while the page stays chosen, and the
// server sends them only when asked. Opening the panel has to ask, once.
test("the script page asks for its scripts once after logging in again", t => {
  let now = 1000;
  t.mock.method(performance, "now", () => now);
  const { assist } = harness();
  let asked = 0;
  assist.host.requestCatalog = () => asked++;
  const button = { setAttribute() {} };
  Object.assign(assist, { entered: true, requested: true, toggle: button, panel: { hidden: true, dataset: {} },
    pages: new Map(), page: "script", leftPage: "script", message: {}, taskOptions: [], syncView() {}, render() {}, closeTasks() {} });
  // character() does this on every login.
  const login = key => { assist.key = key; assist.catalogBlank = assist.catalog = []; assist.catalogAsked = 0; asked = 0; };
  const answer = rows => { assist.catalog = rows; assist.catalogAsked = 0; };
  const reopen = () => { assist.togglePanel(false); assist.togglePanel(true); };

  login("sa.assist.t");
  assert.equal(asked, 0); // not while the panel is closed
  reopen(); reopen(); reopen();
  assist.activatePage("script");
  assert.equal(asked, 1); // on its way
  answer([{ id: "a" }]);
  now += 60000;
  reopen();
  assert.equal(asked, 1);

  login("sa.assist.t");
  reopen();
  answer([]); // no scripts is an answer too
  now += 60000;
  reopen();
  assert.equal(asked, 1);

  login("sa.assist.t");
  reopen();
  now += 7999;
  reopen();
  assert.equal(asked, 1);
  now += 1; // the request was lost
  assist.activatePage("script");
  assert.equal(asked, 2);

  for (const away of [{ key: "" }, { entered: false }, { page: "general", singleColumn: { matches: true } }]) {
    login("sa.assist.t");
    assist.panel.hidden = false;
    const before = Object.fromEntries(Object.keys(away).map(k => [k, assist[k]]));
    Object.assign(assist, away);
    assist.ensureCatalog();
    assert.equal(asked, 0);
    Object.assign(assist, before);
    assist.ensureCatalog(); // back in view
    assert.equal(asked, 1);
  }

  // The panel was left open: nothing else opens the page once in the world.
  login("");
  Object.assign(assist, { entered: false, character: login, commitStwMigration() {}, syncPolicy() {} });
  assist.enterWorld("sa.assist.t");
  assist.enterWorld("sa.assist.t");
  assert.equal(asked, 1);
});

// The same wait holds across pages. Only a new map, a finished task, an answer
// already received or a lost request makes coming back ask again.
for (const single of [true, false]) {
  test(`coming back to the script page joins the request on its way, ${single ? "one column" : "two columns"}`, t => {
    let now = 1000;
    t.mock.method(performance, "now", () => now);
    const { assist: a, requests, commands } = journeyPanel(t);
    a.singleColumn = { matches: single };
    a.character("甲");
    a.entered = a.requested = true;
    a.selectPage("script"); // stays chosen while the panel is closed
    const rows = [{ id: "quest:check", title: "现成任务", native: true, category: "任务" }];
    const login = () => { a.togglePanel(false); a.character(""); a.character("甲"); requests.length = 0; a.togglePanel(true); };
    const away = () => { a.selectPage("map"); a.selectPage("script"); };
    const asks = (n, why) => {
      assert.equal(requests.length, n, why);
      assert.ok(requests.every(seq => seq < 0) && new Set(requests).size === n, "each with its own number below zero");
    };

    login(); asks(1);
    away(); now += 7999; away(); asks(1, "on its way");
    now += 1; away(); asks(2, "the first was lost");
    listed(a, rows);
    away(); asks(3, "a later visit refreshes");

    login();
    listed(a, []); // no scripts is an answer too
    now += 60000;
    a.togglePanel(false); a.togglePanel(true); a.activatePage("script"); asks(1);

    login();
    a.floorEntered(); asks(2, "a new map while in view");
    a.setCatalog(rows, [], requests[0]); // the old map's answer
    assert.deepEqual(a.catalog, []);
    away(); asks(2, "the new map's answer is still on its way");
    listed(a, rows);
    away(); asks(3);

    login();
    a.selectPage("map");
    a.floorEntered(); asks(1, "a new map while out of view");
    a.selectPage("script"); asks(2, "the answer on its way is for the old map");
    a.setCatalog(rows, [], requests[0]); away(); asks(2);

    login();
    a.selectPage("map");
    a.reportTask({ id: "quest:check", state: "done", detail: "完成" }); asks(1);
    a.selectPage("script"); asks(2, "a task ended out of view");

    // A price check is its own request, and its answer does not stand in for a plain one.
    login();
    a.checkTarget(rows[0]);
    const seq = a.checkingTarget.checkSeq;
    const plain = requests[0];
    assert.deepEqual(requests, [plain, seq]);
    away();
    a.checkTarget(rows[0]);
    assert.deepEqual(requests, [plain, seq, seq + 1]);
    a.cancelTargetCheck();
    a.setCatalog(rows, [], seq + 1);
    away();
    assert.deepEqual(requests, [plain, seq, seq + 1]);
    listed(a, rows);
    a.checkTarget(rows[0]);
    away();
    assert.deepEqual(requests, [plain, seq, seq + 1, seq + 2, plain - 1], "a check on its way does not hold back a plain request");
    assert.deepEqual(commands, []);
  });
}

// A answers late, or A was lost and B has answered: the same list arrives after
// the same time. Only the returned number tells them apart.
for (const single of [true, false]) for (const open of [true, false]) for (const turn of ["lost", "map", "task"]) {
  test(`only the newest plain request can be answered: ${single ? "one column" : "two columns"}, ${open ? "left open" : "opened again"}, ${turn}`, t => {
    let now = 1000;
    t.mock.method(performance, "now", () => now);
    const { assist: a, requests: sent, commands } = journeyPanel(t);
    const rows = [{ id: "quest:check", title: "现成任务", native: true, category: "任务" }];
    a.singleColumn = { matches: single };
    a.character("甲");
    a.entered = a.requested = true;
    a.togglePanel(true);
    a.selectPage("script");
    const away = () => { a.selectPage("map"); a.selectPage("script"); };
    const asks = (n, why) => assert.equal(sent.length, n, why);
    const shows = (list, why) => assert.equal(a.catalog, list, why);
    const second = () => { // A, then B made over it
      if (!open) a.togglePanel(false);
      a.character("");
      sent.length = 0;
      a.character("甲");
      if (!open) a.togglePanel(true);
      asks(1);
      if (turn === "lost") { now += 8000; away(); }
      else {
        a.selectPage("map");
        if (turn === "map") a.floorEntered();
        else a.reportTask({ id: "quest:check", state: "done", detail: "完成" });
        a.setCatalog([...rows], [], sent[0]);
        assert.deepEqual(a.catalog, [], "asked before the change");
        a.selectPage("script");
      }
      asks(2);
      now += 1;
      return [...sent];
    };

    for (const empty of [false, true]) {
      const late = empty ? [] : [...rows], list = empty ? [] : [...rows];
      let [A, B] = second();
      const blank = a.catalog;
      for (const seq of [A, undefined, 0, B - 1, 7]) {
        a.setCatalog(late, [], seq);
        shows(blank, "answers something else");
      }
      now += 1; away(); asks(2, "B is still on its way");
      a.setCatalog(list, [], B);
      shows(list);
      for (const seq of [A, B]) a.setCatalog(late, [], seq);
      shows(list, "each answer counts once");
      away(); asks(3, "a later visit refreshes");

      [A, B] = second(); // A was lost
      a.setCatalog(list, [], B);
      shows(list);
      now += 1; away(); asks(3, "a later visit refreshes");
    }

    // B was lost too: it keeps its own 8 seconds, and then showing the page asks once.
    const [A] = second();
    a.setCatalog(rows, [], A);
    now += 7998; a.togglePanel(false); a.togglePanel(true); asks(2);
    now += 1; a.togglePanel(false); a.togglePanel(true); asks(3);
    a.setCatalog(rows, [], sent[2]);
    shows(rows);

    // Nor does an answer from before logging in again count.
    away();
    const old = sent.at(-1);
    second();
    a.setCatalog(rows, [], old);
    assert.deepEqual(a.catalog, []);
    assert.deepEqual(commands, []);
  });
}

test("a refresh overtaken by a new map while the panel is closed is made again", t => {
  const { assist: a, requests: sent } = journeyPanel(t);
  a.character("甲");
  a.entered = a.requested = true;
  a.togglePanel(true);
  a.selectPage("script");
  const rows = [{ id: "quest:check", title: "现成任务", native: true, category: "任务" }];
  listed(a, rows);
  a.selectPage("map"); a.selectPage("script"); // refresh
  a.togglePanel(false);
  a.floorEntered();
  a.setCatalog([], [], sent.at(-1)); // the old map's
  assert.equal(a.catalog, rows);
  a.togglePanel(true);
  assert.equal(sent.length, 3);
  listed(a, [...rows]);
  a.togglePanel(false); a.togglePanel(true);
  assert.equal(sent.length, 3);
});

test("a task that ends during a check voids the plain request made before it", t => {
  const { assist: a, requests: sent, commands } = journeyPanel(t);
  a.character("甲");
  a.entered = a.requested = true;
  a.togglePanel(true);
  a.selectPage("script");
  const row = { id: "quest:check", title: "现成任务", native: true, category: "任务" };
  const rows = [row];
  listed(a, rows);
  a.selectCatalogScript(row.id);
  a.selectPage("map"); a.selectPage("script");
  const plain = sent.at(-1);
  a.checkTarget(row);
  a.checkingTarget.inspect = true; // read only
  const check = sent.at(-1);
  a.reportTask({ id: "quest:other", state: "done", detail: "完成" });
  assert.deepEqual(sent.slice(1), [plain, check, check]);
  a.setCatalog([], [], plain);
  assert.equal(a.catalog, rows);
  const fresh = [{ ...row }];
  a.setCatalog(fresh, [], check);
  assert.equal(a.catalog, fresh);
  a.selectPage("map"); a.selectPage("script");
  assert.equal(sent.at(-1), plain - 1);
  assert.deepEqual(commands, []);
});

test("a list that names no request still shows with none on its way", t => {
  const { assist: a, requests: sent } = journeyPanel(t);
  a.character("甲");
  a.entered = a.requested = true;
  a.togglePanel(true);
  a.selectPage("script");
  listed(a, []);
  for (const seq of [undefined, 0]) {
    const rows = [{ id: "quest:check", title: "现成任务", native: true, category: "任务" }];
    a.setCatalog(rows, [], seq);
    assert.equal(a.catalog, rows);
  }
  assert.equal(sent.length, 1);
});

// Numbers of the two kinds never stand in for each other.
test("plain answers neither start a checked script nor continue a checkpoint", t => {
  const { assist: a, requests: sent, commands } = journeyPanel(t);
  a.character("甲");
  a.entered = a.requested = true;
  a.togglePanel(true);
  a.selectPage("script");
  const row = { id: "quest:yam-trip", title: "送货", native: true, category: "任务", goldBudget: 20 };
  const started = [];
  a.startNative = a.prepareTarget = entry => started.push(entry.id);
  listed(a, [row]);
  a.selectCatalogScript(row.id);
  a.selectPage("map"); a.selectPage("script");
  const plain = sent.at(-1);
  a.checkTarget(row);
  const check = sent.at(-1);
  assert.ok(plain < 0 && check > 0);
  for (const seq of [-check, plain - 1, undefined, 0]) a.setCatalog([{ ...row }], [], seq);
  a.setCatalog([{ ...row }], [], plain);
  assert.equal(a.checkingTarget?.checkSeq, check);
  assert.deepEqual(started, []);
  a.setCatalog([{ ...row }], [], check);
  a.setCatalog([{ ...row }], [], check);
  assert.deepEqual(started, [row.id]);

  a.selectPage("map"); a.selectPage("script");
  const next = sent.at(-1);
  const offer = a.checkpointOffer = { id: row.id };
  a.checkpointQuote = { offer, checkSeq: ++a.preparationSeq, until: performance.now() + 8000 };
  const quote = a.preparationSeq;
  for (const seq of [-quote, undefined, next]) a.setCatalog([{ ...row }], [], seq);
  assert.equal(a.checkpointQuote?.checkSeq, quote);
  assert.deepEqual(started, [row.id]);
  a.setCatalog([{ ...row }], [], quote);
  assert.deepEqual(started, [row.id, row.id]);
  assert.deepEqual(commands, []);
});

test("focus moving between two open columns does not ask for the scripts again", t => {
  let now = 1000;
  t.mock.method(performance, "now", () => now);
  const { assist: a, requests } = journeyPanel(t);
  a.singleColumn = { matches: false };
  a.character("甲");
  a.entered = a.requested = true;
  a.togglePanel(true);
  a.selectPage("script");
  listed(a, [{ id: "quest:check", title: "现成任务", native: true, category: "任务" }]);
  const focus = id => a.activatePage(id); // what focusin runs
  for (let i = 0; i < 3; i++) { now += 60000; focus("general"); focus("script"); }
  assert.equal(a.page, "script");
  assert.equal(requests.length, 1);
  focus("general");
  a.selectPage("script"); // pressing the tab is asking for the page
  assert.equal(requests.length, 2);

  a.togglePanel(false);
  a.character(""); a.character("甲");
  requests.length = 0;
  a.togglePanel(true);
  focus("general"); focus("script");
  assert.equal(requests.length, 1);
  now += 8000; // lost
  focus("general"); focus("script");
  assert.equal(requests.length, 2);
});

test("changing characters retires preparation without reusing its sequence", () => {
  const { assist } = harness();
  assist.message = {};
  assist.host.requestCatalog = () => {};
  const goal = { id: "same" };
  assist.character("甲");
  assist.checkTarget(goal);
  const old = assist.checkingTarget.checkSeq;
  assist.returningFor = { target: goal.id, route: "hub-1" };
  assist.character("");
  assert.equal(assist.checkingTarget, null);
  assert.equal(assist.returningFor, null);
  assert.equal(assist.message.textContent, "");
  assist.character("乙");
  assist.checkTarget(goal);
  assert.notEqual(assist.checkingTarget.checkSeq, old);
  assist.setCatalog([], [], old);
  assert.ok(assist.checkingTarget);
  assist.beginPreparation(goal.id, "回村", "hub");
  assist.character("甲");
  assert.equal(assist.preparingRoute, null);
});

test("catalog finds ticket, hand-in and missing item names without indexing shop directions", () => {
  const cave = { id: "quest:elemental-caves", title: "四大精灵洞窟连做", ticket: "前往福尔德村的精灵羽毛（按任务进度使用）" };
  const quest = { id: "quest:offering", title: "献礼", materials: ["青石", "灵石"] };
  const direct = { id: "stone", title: "灵石" };
  const entries = [cave, quest, gapEntry, direct];
  const find = query => filterScriptCatalog(entries, query, "", true).map(e => e.id);
  assert.deepEqual(find("四大 福尔德"), [cave.id]);
  assert.deepEqual(find("献礼 青石"), [quest.id]);
  assert.deepEqual(find("灵石"), [direct.id, quest.id]);
  assert.deepEqual(find("通行证"), [gapEntry.id]);
  assert.deepEqual(find("羽毛商人"), []);
  assert.deepEqual(find("人物等级"), []);
  const blocked = { ...gapEntry, fillItems: [] };
  assert.deepEqual(filterScriptCatalog([blocked], "通行证", "", false), []);
});

test("seal maze directions stay separate from the pool and story gate", () => {
  const ids = ["seal-ford-pool", "s2-4692bcf73b25", "s2-bb076ffd7c36-walk828", "s2-2854421f3e55", "seal-water", "seal-fire", "seal-wind", "s2-e40d2567176b"];
  const seal = list => taskChoices(list.map(id => ({ id, native: true }))).find(g => g.title === "封印之间");
  const group = seal([...ids].reverse());
  assert.deepEqual([...group.choices.keys()], ids);
  assert.equal(group.target, "");
  assert.match(group.hint, /水池.*地为界水为凭火为引风为信.*地精灵.*十年前.*天空之岛.*打材料.*返回大厅/);
  assert.match(seal([ids[0]]).hint, /福村.*水池.*地为界/);
  const back = seal(ids.slice(-1));
  assert.match(back.hint, /返回大厅/);
  assert.doesNotMatch(back.hint, /水池|打材料|地精灵/);
});

test("zoo radish is an optional task, never an automatic follow-up to a walk", () => {
  const id = "quest:eden-white-radish";
  const row = { id, native: true, title: "动物园 · 借铲子挖一次白萝卜", category: "任务", folder: "版本任务 › 3.0 › 动物园任务" };
  const groups = taskChoices([row]);
  const zoo = groups.find(g => g.title === "动物园");
  assert.equal(zoo.target, "");
  assert.equal(zoo.choices.get(id), "单段");
  const version = groups.find(g => g.title === "3.0 任务");
  assert.equal(version.choices.get(id), "单段");
  assert.doesNotMatch(version.label + version.hint, /带路/);
});

test("gardener links are navigation only and dig rechecks space on submission", t => {
  const dig = { id: "quest:eden-white-radish", native: true, title: "借铲子挖一次白萝卜" };
  const trade = { id: "quest:eden-radish-trade", native: true, title: "园丁兑换" };
  const rows = [dig, trade];
  assert.deepEqual(relatedScriptChoices(dig.id, rows).map(x => x.target), [trade.id]);
  assert.deepEqual(relatedScriptChoices(trade.id, rows).map(x => x.target), [dig.id]);
  assert.deepEqual(relatedScriptChoices(trade.id, [trade]), []);
  assert.deepEqual(relatedScriptChoices(dig.id, [dig, { ...trade, native: false }]), []);
  const { assist } = harness();
  const checks = catalogChecks(t, assist, dig);
  const sent = [], warnings = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  const old = globalThis.alert;
  globalThis.alert = text => warnings.push(text);
  t.after(() => { globalThis.alert = old; });
  const blocked = { ...dig, reason: "需要两个背包空位", progress: "挖白萝卜 · 准备条件" };
  assert.ok(catalogListed(blocked, false));
  assist.submitNative(dig);
  assert.equal(checks.length, 1);
  assist.setCatalog([blocked, trade], [], checks[0]);
  assert.match(warnings[0], /两个背包空位/);
  assist.prepareTarget({ ...blocked, progress: "已挖取 · 返程断点", reason: "请在断点栏点「继续」" });
  assert.match(warnings[1], /断点栏点「继续」/);
  assert.doesNotMatch(warnings[1], /再点运行/);
  assert.equal(sent.length, 0);
  const prompts = withConfirm(t, () => true);
  assist.submitNative(blocked);
  assist.setCatalog(rows, [], checks[1]);
  assert.equal(prompts.length, 1);
  assert.deepEqual(sent.map(cmd => cmd.id), [dig.id]);
});

test("a rejected radish start keeps the return offer until a run actually starts", () => {
  const id = "quest:eden-white-radish";
  const panel = { render() {}, show() {} };
  const report = message => FieldAssist.prototype.reportTask.call(panel, message);
  report({ id, state: "checkpoint" });
  report({ id, state: "stopped" });
  assert.equal(panel.checkpointOffer.id, id);
  report({ id, state: "running" });
  assert.equal(panel.checkpointOffer, null);
});

test("mouse quest groups the six old walks under a single resumable goal", () => {
  const id = "quest:jiajia-mouse";
  const routes = ["s2-6c710877dbd0", "s2-6c710877dbd0-p13", "s2-6c710877dbd0-p25",
    "s2-851a3c3f5211", "s2-851a3c3f5211-p14", "s2-851a3c3f5211-p20"];
  const groups = taskChoices([id, ...routes].map(id => ({ id, native: true, title: id, category: "任务", folder: "版本任务 › 6.0" })));
  const group = groups.find(g => g.title === "偷吃粮食的老鼠");
  assert.equal(group.target, id);
  for (const route of routes) assert.equal(group.choices.get(route), "带路");
  const folder = groups.find(g => g.title === "6.0 任务");
  assert.equal(folder.choices.get(id), "目标");
  assert.doesNotMatch(folder.label, /带路/);
  assert.match(folder.hint, /按任务进度继续/);
});

test("version picker keeps the offered South Island branch and separates errands from walks", () => {
  for (const branch of ["A", "B"]) {
    for (const folder of ["版本任务 / 1.82", "版本任务 › 1.82"]) {
      const task = { id: "quest:jot-" + branch.toLowerCase(), title: "南岛环岛 · " + branch,
        category: "任务", native: true, folder, reason: "请先整理重复的环岛任务石" };
      const walk = { id: "s2-163beb2c0536-walk874", title: "方位之祀", category: "任务", native: true, folder: "版本任务 › 1.82" };
      const part = { id: "quest:compass-guardians", title: "方位之祀", category: "任务", native: true };
      const rows = [walk, task, part];
      const version = taskChoices(rows).find(g => g.title === "1.82 任务");
      assert.deepEqual([...version.choices], [[walk.id, "带路"], [task.id, "目标"], [part.id, "单段"]]);
      assert.equal(version.target, "");
      assert.match(version.hint, /目标.*单段.*带路/);
      assert.deepEqual(filterScriptCatalog(rows, "环岛 目标", "任务", true, "1.82 任务"), [task]);
      assert.deepEqual(filterScriptCatalog(rows, "环岛 带路", "任务", true, "1.82 任务"), []);
    }
  }
});

test("manor picker retains departures without chaining the opposite directions", () => {
  const out = { id: "s2-67903033fafd", native: true, title: "风城 → 火庄（步行）",
    category: "交通", folder: "庄园交通 › 风城、风庄出发" };
  const back = { ...out, id: "s2-cb6ade742de4", title: "火庄 → 风城（步行）", folder: "庄园交通 › 火城、火庄出发" };
  const rows = [out, back, { ...out, id: "old", native: false }, { ...out, id: "assa-e52e9359865f" }];
  const group = taskChoices(rows).find(g => g.title === "庄园交通");
  assert.deepEqual([...group.choices], [[out.id, "带路"], [back.id, "带路"]]);
  assert.equal(group.target, "");
  assert.deepEqual(filterScriptCatalog([out, back], "火庄", "交通", true, out.folder), [out]);
});

test("occupied tile wait can be held manually or resumed after timeout", () => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = command => commands.push(command);
  const wait = { title: "地庄到地城", state: "paused", pauseKind: "occupied_tile", detail: "目标格有人" };
  assist.reportTask({ ...wait, resume: "30 秒内腾空后继续" });
  assert.equal(assist.waitingForTile(), true);
  assist.toggleTaskPause();
  assist.reportTask({ ...wait, pauseKind: "user" });
  assist.toggleTaskPause();
  assist.reportTask(wait);
  assert.equal(assist.waitingForTile(), false);
  assist.toggleTaskPause();
  assert.deepEqual(commands, [{ action: "pause" }, { action: "resume" }, { action: "resume" }]);
});

test("a press that a report overtakes neither continues nor pauses the task", t => {
  const resume = "满足条件后自动继续：30 秒内目标格 (13,0) 腾空";
  const running = { state: "running" }, user = { state: "paused", pauseKind: "user" };
  for (const pauseKind of ["path_unreachable", "occupied_tile"]) {
    const waiting = { state: "paused", pauseKind, resume }, over = { state: "paused", pauseKind };
    for (const [name, from, to, during, after] of [
      ["the wait runs out", waiting, over, [], "resume"],
      ["the hold is confirmed", waiting, user, [], "resume"],
      ["the way clears", waiting, running, ["pause"], "pause"],
      ["the wait begins", running, waiting, ["pause"], "pause"],
      ["the task pauses", running, user, [], "resume"],
      ["the task goes on", user, running, [], "pause"],
      ["blocked again", over, waiting, [], "pause"],
      ["nothing changes", over, over, ["resume"], "resume"],
    ]) {
      const { assist } = journeyPanel(t);
      assist.togglePanel(true);
      assist.selectPage("script");
      let sent = [];
      assist.host.controlTask = command => sent.push(command.action);
      const report = state => assist.reportTask({ title: "路测", detail: name, ...state });
      const buttons = { script: stwFindNode(assist.routeFields, "暂停"), panel: assist.panelPause, bar: assist.pauseButton };
      const presses = {
        finger: [b => b.onpointerdown(), b => b.onclick({ detail: 1 })],
        Space: [b => b.onkeydown({ key: " ", repeat: false }), b => { b.onkeyup({ key: " " }); b.onclick({ detail: 0 }); }],
      };
      for (const [where, button] of Object.entries(buttons)) for (const [how, [down, up]] of Object.entries(presses)) {
        const id = `${pauseKind} ${name}, ${where} ${how}`;
        sent = [];
        report(from);
        down(button);
        report(to);
        up(button);
        assert.deepEqual(sent, during, id);
        // A press on the label now shown is the player's own choice, sent once.
        sent = [];
        down(button);
        up(button);
        assert.deepEqual(sent, [after], `${id}, pressed again`);
      }
    }
  }
});

test("waits for other players offer one hold, every other pause still continues", () => {
  const resume = "满足条件后自动继续：30 秒内通往 (13,0) 的路让开";
  for (const [name, pauseKind, extra, label, action] of [
    ["目标格有人", "occupied_tile", { resume }, "保持暂停", "pause"],
    ["普通堵路", "path_unreachable", { resume, helpId: "301" }, "保持暂停", "pause"],
    ["学习路线堵路", "path_unreachable", { resume: "满足条件后自动继续：30 秒内目标格 (2,0) 腾空", helpId: "302" }, "保持暂停", "pause"],
    ["堵路超时", "path_unreachable", { helpId: "303" }, "继续", "resume"],
    ["普通不可达", "path_unreachable", {}, "继续", "resume"],
    ["目标格超时", "occupied_tile", {}, "继续", "resume"],
    ["手动暂停", "user", {}, "继续", "resume"],
    ["等回血", "player_hp", { resume: "满足条件后自动继续：人物体力 ≥ 70%" }, "继续", "resume"],
  ]) {
    const { assist } = harness();
    for (const key of "hud resumeBox resumeButton discardButton resumeText summary pauseButton stopButton panelStatus contractResult panelPause panelStop startButton fillButton clearPoint hp catalogPicker trainingReport trainingText scriptProgress".split(" ")) assist[key] = {};
    assist.renderRoutePoints = () => {};
    const sent = [];
    const helped = [];
    assist.host.controlTask = command => sent.push(command);
    assist.scriptHelp = { show: id => helped.push(id) };
    assist.reportTask({ title: "路测", state: "paused", pauseKind, detail: name, ...extra });
    assert.equal(assist.pauseButton.textContent, label, name);
    assert.equal(assist.panelPause.textContent, label, name);
    assert.equal(helped.at(-1), extra.helpId, name);
    assist.toggleTaskPause();
    assert.deepEqual(sent, [{ action }], name);
    if (action !== "pause") continue;
    // The server's receipt turns the wait into an ordinary manual pause.
    assist.reportTask({ title: "路测", state: "paused", pauseKind: "user", detail: "已暂停" });
    assert.equal(assist.pauseButton.textContent, "继续", name);
    assert.equal(helped.at(-1), undefined, name);
    assist.toggleTaskPause();
    assert.deepEqual(sent, [{ action }, { action: "resume" }], name);
  }
});

test("travel and material folders offer independent routes and preserve the original subfolder", () => {
  for (const [category, folder, title, hint] of [
    ["交通", "尼斯大陆交通 › 吉鲁岛交通", "福村到达那", /太阳神/],
    ["交通", "伊甸大陆交通 › 风城出发", "风城到火城（站点步行）", /站点/],
    ["交通", "村庄交通 › 海底关卡", "塔姆塔姆到福村", /通行费/],
    ["素材", "打素材系列脚本 › 打矿石", "风城打铁", /原地遇敌/],
    ["素材", "打喂蛋药材料", "1级攻材料（萨村）", /背包/],
  ]) {
    const root = folder.split(" › ")[0];
    const route = { id: "route", category, folder, title, native: true, steps: ["到站后停止"], reason: "请先抵达起点" };
    const rows = [route, { ...route, id: "reference", reason: "尚未开放给真人" },
      { ...route, id: "preview", native: false }, { ...route, id: "other", category: "任务" },
      { ...route, id: "prefix", folder: root + "旧版" }];
    const group = taskChoices(rows).find(g => g.title === root);
    assert.deepEqual([...group.choices], [[route.id, "带路"]]);
    assert.equal(group.target, "");
    assert.match(group.hint, hint);
    assert.deepEqual(filterScriptCatalog(rows, root + " 带路", category, true, folder), [route]);
  }
});

test("material training stays distinct from a manual handoff in the same folder", () => {
  const fight = { id: "s2-310ce238e11e", title: "『交通』风城-打铜-打铁", category: "素材",
    folder: "打素材系列脚本 › 打矿石", native: true, steps: ["抵达指定遇敌区，完成 10 场野怪胜利"] };
  const stop = { ...fight, id: "iron", steps: ["到站后停止"] };
  const rows = [fight, stop, { ...fight, id: "unknown", steps: [] }];
  const group = taskChoices(rows).find(g => g.title === "打素材系列脚本");
  assert.deepEqual([...group.choices.values()], ["单段", "带路", "单段"]);
  assert.match(group.hint, /自动战斗/);
  assert.deepEqual(filterScriptCatalog(rows, "打矿石 带路", "素材", true), [stop]);
  assert.deepEqual(filterScriptCatalog(rows, "单段 自动战斗", "素材", true), [fight]);
});

test("prepare shows both transfer legs and never reuses a failed confirmation", (t) => {
  const { assist } = harness();
  const calls = [], warnings = [];
  let accepted = false;
  const prompts = withConfirm(t, () => accepted);
  const old = globalThis.alert;
  globalThis.alert = text => warnings.push(text);
  t.after(() => { globalThis.alert = old; });
  const target = { id: "goal", title: "地城到风城", reason: "请先到地城", gaps: [{ kind: "start" }] };
  const catalog = [{id:"a", title:"伊甸园到火城"}, {id:"b", title:"火城到地城"}, target];
  Object.assign(assist, { catalog, catalogID: target.id, catalogSelect: { value: target.id }, page: "script", message: {} });
  let taken = 0;
  assist.host.takeMovement = () => { taken++; };
  assist.host.planScripts = c => calls.push(c);
  const parts = ["a", "b", "goal"];
  const receive = (order, budget = 0) => {
    assist.prepareTarget(target);
    assist.reportPlan({ checkSeq: calls.at(-1).checkSeq, parts: order, preview: { id: "via", goldBudget: budget } });
  };
  receive(parts);
  assert.match(prompts[0], /伊甸园到火城.*火城到地城.*地城到风城/);
  accepted = true;
  receive(parts, 1);
  receive(["a", "absent", "goal"]);
  receive(["a", "a", "goal"]);
  assert.equal(warnings.length, 3);
  assert.ok(calls.every(c => c.action === "prepare"));
  assert.equal(taken, 0);
  receive(parts);
  assert.equal(taken, 1);
  assert.deepEqual(calls.at(-1), { action: "confirm", parts, planId: "via" });
  assist.reportPlan({ parts: parts.slice(0, 2), started: true });
  assert.deepEqual(assist.pendingParts, parts);
  assist.reportPlan({ parts, gap: "中转方案已变化" });
  assert.equal(assist.pendingParts, null);
  assert.equal(assist.message.textContent, "中转方案已变化");
});

test("Haro herb delivery is a 1.82 goal separate from the summit walk", () => {
  const id = "quest:haro-herb", walk = "s2-f3bc5f1b10cd";
  const groups = taskChoices([id, walk].map(id => ({ id, title: id, native: true, category: "任务", folder: "版本任务 › 1.82" })));
  const herb = groups.find(g => g.title === "塔姆塔姆的草药");
  assert.equal(herb.target, id);
  assert.match(herb.hint, /龙洞.*加加.*步行/);
  assert.deepEqual(relatedScriptChoices("quest:dragon-return", []), []);
  const [link] = relatedScriptChoices("quest:dragon-return", [{ id, native: true }]);
  assert.equal(link.target, id);
  assert.match(link.label, /塔姆塔姆.*步行/);
  assert.match(herb.hint, /单人羽毛.*集体羽毛.*2000 石币/);
  assert.equal(herb.choices.get(walk), "带路");
  assert.equal(groups.find(g => g.title === "1.82 任务").choices.get(id), "目标");
  const panel = { render() {}, show() {} };
  const report = state => FieldAssist.prototype.reportTask.call(panel, { id, state });
  report("checkpoint");
  report("stopped");
  assert.equal(panel.checkpointOffer.id, id);
  report("running");
  assert.equal(panel.checkpointOffer, null);
});

test("Haro offers a separate Goaya choice with independent flight consent", t => {
  const pet = { id: "quest:goaya", title: "哥亚山领宠", category: "任务", native: true,
    materialIDs: [2414], materials: ["不可思议的贝壳"], ticket: "卡鲁它那羽毛" };
  assert.deepEqual(relatedScriptChoices("quest:haro-herb", []), []);
  const [link] = relatedScriptChoices("quest:haro-herb", [pet]);
  assert.equal(link.target, pet.id);
  assert.match(link.label, /小姑娘家.*保留护身符/);
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let allowFlight = false;
  const prompts = withConfirm(t, text => allowFlight || !text.includes(pet.ticket));
  assert.equal(assist.startNative(pet), null);
  assert.match(prompts[0], /贝壳/);
  assert.match(prompts[1], /卡鲁它那羽毛/);
  assert.equal(sent.length, 0);
  allowFlight = true;
  assist.startNative(pet);
  assert.equal(sent[0].confirmTicket, true);
  assert.deepEqual(sent[0].confirmItems, [2414]);
});

test("Goaya separates the pet quest from mail and shares only the access walks", () => {
  const ids = ["quest:goaya", "s2-72f727eb1cba", "s2-084756929727", "s2-084756929727-p354"];
  const rows = ids.map(id => ({ id, title: "哥亚山", category: "任务", native: true }));
  const group = name => taskChoices(rows).find(g => g.title === name);
  assert.equal(group("哥亚山领宠").target, ids[0]);
  assert.deepEqual([...group("哥亚山领宠").choices.keys()], ids.slice(0, 2));
  assert.equal(group("哥亚山送信").target, "");
  assert.match(group("哥亚山送信").hint, /再对话一次取回信/);
  assert.deepEqual([...group("哥亚山送信").choices.keys()], ids.slice(1));
  assert.deepEqual(filterScriptCatalog(rows, "哥亚山送花 带路", "任务", true), rows.slice(1));
  assert.deepEqual(filterScriptCatalog(rows, "送信 六楼", "任务", true), [rows[3]]);
});

test("bandit gate search distinguishes both first gate starts and missing stages", () => {
  const ids = ["s2-9b69bcbb7767", "s2-47d27aa1b764", "s2-9b69bcbb7767-p242"];
  const rows = ids.map(id => ({ id, title: "山贼守卫", category: "任务", native: true }));
  const group = taskChoices([...rows].reverse()).find(g => g.title === "强恩一族");
  assert.match(group.hint, /单人面对守卫.*下一段起点/);
  assert.match(group.hint, /给沙拉送发饰.*向强恩转告.*再找沙拉拿信.*交给吉德/);
  assert.equal(group.target, "");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.deepEqual(filterScriptCatalog(rows, "红色月亮", "任务", true), rows.slice(0, 2));
  assert.deepEqual(filterScriptCatalog(rows, "强恩 第一关 四楼", "任务", true), [rows[1]]);
  assert.deepEqual(filterScriptCatalog(rows, "蓝色山脉", "任务", true), []);
  assert.deepEqual(filterScriptCatalog(rows, "强恩 白色之风", "任务", true), [rows[2]]);
});

test("SOT separates the current stone from optional walks and thief detours", () => {
  for (const [line, walk, other] of [["C", "s2-3bb8e4bc7e27", "D"], ["D", "s2-43788513dec5", "C"]]) {
    for (let step = -1; step <= 13; step++) {
      const id = "quest:sot-" + line + "-" + step;
      const rows = [walk, "s2-a9c9f7b8e829-p1910", "s2-d920df65e05f", id].map(x => ({
        id: x, title: x, category: "任务", native: true, folder: "版本任务 › 1.82", reason: "请先到指定地图"
      }));
      const groups = taskChoices(rows);
      const group = groups.find(g => g.title === "萨岛环岛 SOT-" + line);
      assert.equal(group.target, "");
      assert.deepEqual([...group.choices], [[id, "单段"], [walk, "带路"]]);
      assert.equal(groups.find(g => g.title === "1.82 任务").choices.get(id), "单段");
      assert.equal(groups.some(g => g.title.endsWith("SOT-" + other) && g.choices.has(id)), false);
      assert.deepEqual(filterScriptCatalog(rows, "检查石 单段", "任务", true).map(e => e.id), [id]);
    }
  }
});

test("Marju delivery is the goal only when the server offers the native task", () => {
  const ids = ["quest:marju-mail", "s2-6cee9cb58348", "s2-4166679c078f-p1388", "s2-6a843af81948", "s2-4166679c078f"];
  const rows = ids.map(id => ({ id, category: "任务", title: id, native: true }));
  const group = taskChoices(rows).find(g => g.title === "水田家送信");
  assert.equal(group.target, ids[0]);
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /单人.*切绳石.*随机武器/);
  assert.ok(filterScriptCatalog(rows, "卡伊特", "任务", true).some(r => r.id === ids[0]));
});

test("Katan well groups the merchant walk with both original legs", () => {
  const ids = ["katan-well-merchant", "s2-a9a418f43ec5", "s2-a9a418f43ec5-p27"];
  const rows = ids.map(id => ({ id, title: id, category: "任务", native: true, folder: "版本任务 › 1.82" }));
  const group = taskChoices([...rows].reverse()).find(g => g.title === "迷幻洞窟");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.equal(group.target, ids[0]);
  assert.match(group.hint, /买卖由你决定/);
  assert.deepEqual(filterScriptCatalog(rows, "骗子商人 目标", "任务", true).map(e => e.id), [ids[0]]);
  const legacy = taskChoices(rows.slice(1)).find(g => g.title === group.title);
  assert.equal(legacy.target, "");
  assert.match(legacy.label, /仅带路/);
  assert.doesNotMatch(legacy.hint, /直达商人|东南出口/);
  const back = { ...rows[0], id: "katan-well-return" };
  const roundTrip = taskChoices([back, ...rows]).find(g => g.title === group.title);
  assert.equal(roundTrip.target, ids[0]);
  assert.equal(roundTrip.choices.get(back.id), "带路");
  assert.match(roundTrip.hint, /买卖由你决定.*东南出口.*无需羽毛/);
  const exit = taskChoices([back]).find(g => g.title === group.title);
  assert.equal(exit.target, "");
  assert.doesNotMatch(exit.hint, /选目标/);
});

test("Garuna groups both titles and keeps the two chief directions distinct", () => {
  const ids = ["s2-48dfa15251f0", "s2-48dfa15251f0-p751", "s2-48dfa15251f0-p263", "s2-010c8eb04de3", "s2-010c8eb04de3-p340", "s2-010c8eb04de3-p441"];
  const rows = ids.map(id => ({ id, title: id, category: "任务", native: true, reason: "请先到起点" })).reverse();
  const group = taskChoices(rows).find(g => g.title.includes("小猪爱情故事"));
  assert.deepEqual([...group.choices.keys()], ids);
  assert.equal(group.target, "");
  assert.match(group.label, /仅带路/);
  assert.match(group.hint, /手动.*3000/);
  for (const query of ["卡鲁娜矿石", "加鲁娜矿石", "小猪爱情故事"]) {
    assert.equal(filterScriptCatalog(rows, query, "任务", true).length, 6);
  }
});

test("Fooba antidote offers the full quest without turning the capture walk into a hand-in", () => {
  const ids = ["quest:fooba-antidote", "s2-72bc7913ac23-p174", "s2-72bc7913ac23-p345"];
  const rows = [...ids, "s2-fc6dacb1af8e-walk"].map(id => ({ id, category: "任务", title: id, native: true }));
  const group = taskChoices(rows).find(g => g.title === "逃走的呼拔拔");
  assert.equal(group.target, ids[0]);
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /背包.*全部同种骨头.*麻痹解药/);
  assert.ok(filterScriptCatalog(rows, "果实鸡尾酒", "任务", true).some(r => r.id === ids[0]));
});

test("Rex mine asks for the remaining hand-ins and keeps admission separate", t => {
  const id = "quest:rex-mine";
  const rows = [id, "rex-mine-ore"].map(id => ({ id, title: id, native: true, category: "任务" }));
  const group = taskChoices(rows).find(g => g.title.includes("采矿权之争"));
  assert.equal(group.target, id);
  assert.equal(group.choices.get(rows[1].id), "带路");
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  const entry = { id, native: true, materialIDs: [2536, 2534, 2535, 2533], materials: ["采矿证", "矿石", "参加证", "权利书"] };
  assert.equal(assist.startNative(entry), null);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /挑战矿工巴卡斯.*采矿证.*矿石.*参加证.*权利书.*入场证即停/);
  const flight = { ...entry, materialIDs: [13067, ...entry.materialIDs], materials: ["达那村单人羽毛 1 张", ...entry.materials] };
  assert.equal(assist.startNative(flight), null);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /先消耗一张达那村单人羽毛.*保留贝壳.*挑战矿工巴卡斯/);
  accept = true;
  assist.startNative(flight);
  assert.deepEqual(sent.at(-1).confirmItems, flight.materialIDs);
  assist.startNative(entry);
  assert.doesNotMatch(prompts.at(-1), /羽毛/);
  assert.deepEqual(sent.at(-1).confirmItems, entry.materialIDs);
  assist.startNative({ id, native: true, materialIDs: [2533], materials: ["权利书"] });
  assert.doesNotMatch(prompts.at(-1), /挑战|参加证|采矿证/);
  assert.deepEqual(sent.at(-1).confirmItems, [2533]);
  const panel = { render() {}, show() {} };
  for (const state of ["checkpoint", "running"]) FieldAssist.prototype.reportTask.call(panel, { id, state });
  assert.equal(panel.checkpointOffer, null);
});

test("Rex mine separates outbound, gathering, return and ticket handoff", () => {
  const ids = ["s2-2634425c03e1", "rex-dana-mine", "s2-b4b6788d6e37", "s2-b4b6788d6e37-p346",
    "rex-mine-ore", "rex-mine-return", "s2-2634425c03e1-p314"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务", reason: "请先到路线入口" })).reverse();
  const group = taskChoices(rows).find(g => g.title.includes("暴龙之路"));
  assert.equal(group.target, "");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.label, /仅带路/);
  for (const term of ["采矿权之争", "阿斯玛鲁原石", "阿斯马尔原石", "巴卡斯"]) {
    assert.equal(filterScriptCatalog(rows, term, "任务", true).length, ids.length);
  }
});

test("SOT C1 offers a separate walk from the village without auto-answering C2", () => {
  const ids = ["quest:sot-C-2", "sot-c1-to-c2", "s2-3bb8e4bc7e27"];
  const group = (entries, arrived = false) => taskChoices(entries.map(id => ({ id, reason: !arrived && id === ids[0] ? "在萨村可选「第一站出村到第二站」，无需羽毛" : "", title: id, category: "任务", native: true, folder: "版本任务 › 1.82" }))).find(g => g.title === "萨岛环岛 SOT-C");
  const g = group(ids);
  assert.equal(g.target, "");
  assert.deepEqual([...g.choices], [[ids[0], "单段"], [ids[1], "带路"], [ids[2], "带路"]]);
  assert.match(g.hint, /无需羽毛/);
  assert.doesNotMatch(group(ids, true).hint, /无需羽毛/);
  assert.doesNotMatch(group([ids[0], ids[2]]).hint, /无需羽毛/);
  assert.doesNotMatch(group(["quest:sot-C-3", ids[1]]).hint, /无需羽毛/);
});

test("SOT C recommends only the walk for this stone until arrival", () => {
  const roads = ["sot-c1-to-c2", "s2-3bb8e4bc7e27-p230", "sot-c3-to-c4", "sot-c4-to-c5", "sot-c5-to-c6", "sot-c6-to-c7", "sot-c7-to-c8", "sot-c8-to-c9", "sot-c9-to-c10", "sot-c10-to-c11", "sot-c11-to-c12"];
  for (const [i, id] of roads.entries()) {
    const step = "quest:sot-C-" + (i + 2);
    const rows = [step, ...roads].map(id => ({id, title: id, native: true, category: "任务", folder: "版本任务 › 1.82"}));
    const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-C");
    rows[0].reason = "请先到下一站。可选「" + id + "」，无需羽毛";
    assert.equal(group().target, "");
    assert.equal(group().suggested, id);
    assert.equal(group().choices.get(id), "带路");
    assert.equal(group().hint, rows[0].reason);
    if (step === "quest:sot-C-6") {
      rows[0].reason = "请手动挑战查罕三兄弟";
      assert.equal(group().suggested, "");
      assert.equal(group().hint, rows[0].reason);
    }
    rows[0].reason = "";
    assert.equal(group().suggested, "");
    assert.doesNotMatch(group().hint, /无需羽毛/);
  }
});

test("Marlon keeps the imported village leg and a manual catch before the walk home", () => {
  const flight = { id: "quest:marlon-flight", category: "任务", title: "乌鲁力飞奇喀喀", native: true };
  assert.equal(relatedScriptChoices("quest:fooba-father", [flight])[0].target, flight.id);
  const [prep] = taskChoices([flight]);
  assert.equal(prep.choices.get(flight.id), "准备");
  assert.match(prep.hint, /确认消耗一张奇喀喀羽毛/);
  const ids = ["marlon-jan", "marlon-house", "marlon-exit", "s2-e047ddc2b05b", "marlon-field", "marlon-return"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务", reason: "请先到路线入口" })).reverse();
  const group = taskChoices(rows).find(g => g.title === "马伦的红虎");
  assert.equal(group.target, "");
  assert.equal(group.suggested, "");
  assert.deepEqual([...group.choices.keys()], ids);
  const [exit] = relatedScriptChoices("quest:jan-family", rows);
  assert.equal(exit.target, "marlon-jan");
  assert.match(exit.label, /吉德家步行.*无需羽毛/);
  assert.match(group.hint, /吉德家步行.*无需羽毛.*至少 10 级.*驯兽戒指.*寄存.*领食物.*关闭逃跑.*15 级卡特利奴.*步行返回.*加特力奴.*核对宠物栏位/);
  assert.equal(filterScriptCatalog(rows, "加特力奴", "任务", true).length, ids.length);
});

test("Meng cave separates the two villagers, keeps the old route as reference and does not send the password", () => {
  const ids = ["meng-marina", "s2-465b06ba6ae5-p968", "meng-bridge", "meng-hotter", "meng-katan", "s2-465b06ba6ae5", "meng-desert", "s2-465b06ba6ae5-p435", "meng-base", "meng-chief", "meng-hotter-local"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务", reason: "请先到路线入口" })).reverse();
  const legacy = { id: "assa-7354434cde9a", title: "卡坦", category: "任务", reason: "请先到路线入口" };
  rows.push(legacy);
  const group = taskChoices(rows).find(g => g.title === "梦德洞窟");
  assert.equal(group.target, "");
  assert.equal(group.suggested, "");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.deepEqual(filterScriptCatalog(rows, "", "旧版参考", true), [legacy]);
  legacy.reason = "尚未开放给真人";
  assert.deepEqual([...taskChoices(rows).find(g => g.title === "梦德洞窟").choices.keys()], ids);
  assert.match(group.hint, /30 级.*成人仪式.*柯尔克村姑.*霍特尔村姑.*年轻人.*在卡坦有梦德.*挑战悟.*回柯尔克/);
  assert.equal(filterScriptCatalog(rows, "黄色大首饰", "任务", true).length, ids.length);
  assert.equal(filterScriptCatalog(rows, "柯尔克村姑", "任务", true).length, 1);
  const main = { id: "quest:meng-cave", title: "梦德洞窟", native: true, category: "任务",
    folder: "版本任务 › 1.82", reason: "请从渔村出发",
    products: [{ id: 1052, name: "芙雷雅Lv1铠6" }, { id: 2421, name: "勾玉" }, { id: 1357, name: "黄色大首饰" }] };
  const full = [...rows, main];
  const combined = taskChoices(full).find(g => g.title === "梦德洞窟");
  assert.deepEqual([...combined.choices.keys()], [main.id, ...ids]);
  assert.equal(combined.target, main.id);
  assert.match(combined.hint, /渔村或萨村.*五格.*11500.*6000.*自动挑战/);
  const resume = extra => taskChoices([...rows, { ...main, reason: "", progress: "归还霍特尔保护石", ...extra }]).find(g => g.target === main.id);
  assert.match(resume({}).hint, /归还霍特尔保护石.*无需补购羽毛/);
  assert.match(resume({ goldBudget: 2000 }).hint, /需补票 2000/);
  assert.doesNotMatch(resume({ reason: "请核对保护石" }).hint, /无需补购|继续/);
  const search = query => filterScriptCatalog(full, query, "任务", true);
  assert.deepEqual(search("#1052 #2421 #1357"), [main]);
  assert.equal(search("黄色大首饰")[0], main);
  main.products = main.products.slice(1);
  assert.deepEqual(search("#1052"), []);
  assert.deepEqual(search("#2421"), [main]);
});

test("Four gems keeps the scholar location alongside the two level requirements", () => {
  const ids = ["gems-scholar", "gems-karuta", "gems-fish", "gems-dana", "gems-dana-walk", "gems-wind", "gems-gate", "gems-fire", "gems-water", "gems-marina", "s2-a65c5fcf6a58", "gems-earth", "s2-ff933a40e9ef-p970", "s2-a65c5fcf6a58-p1265", "s2-a65c5fcf6a58-p1142", "s2-ff933a40e9ef", "s2-ff933a40e9ef-p1282"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务", reason: "请先到路线入口" })).reverse();
  const advice = [{ group: "four-gems", script: "gems-fish", hint: "学者在渔村。" }];
  const group = taskChoices(rows, advice).find(g => g.title === "四宝玉");
  assert.equal(group.target, "");
  assert.equal(group.suggested, "gems-fish");
  const guide = taskChoices([...rows, { id:"quest:four-gems", native:true, category:"任务", title:"四宝玉" }], advice).find(g => g.title === "四宝玉");
  assert.match(guide.hint, /单人.*同村集体羽毛/);
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /学者在渔村.*60 级.*5 格.*65 级.*成人仪式.*愿藏桥.*四玉和结晶石/);
  assert.equal(taskChoices(rows.filter(r => r.id !== "gems-fish"), advice).find(g => g.title === "四宝玉").suggested, "");
  assert.equal(filterScriptCatalog(rows, "月光的手镯", "任务", true).length, ids.length);
});

test("Sadon confirms all hand-ins and omits the lost footprint after all three wins", t => {
  const id = "quest:sadon";
  const rows = [id, "sadon-first"].map(id => ({ id, title: id, native: true, category: "任务" }));
  const group = taskChoices(rows).find(g => g.title === "萨顿家秘药");
  assert.equal(group.target, id);
  assert.equal(group.choices.get("sadon-first"), "带路");
  assert.match(group.hint, /40 级.*目标会依次挑战/);
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  const entry = { id, native: true, materialIDs: [2428, 2429, 2430, 2431], materials: ["衣服", "斧头", "头盔", "足迹"] };
  assert.equal(assist.startNative(entry), null);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /全部副本.*衣服.*斧头.*头盔.*足迹/);
  accept = true;
  assist.startNative(entry);
  assert.deepEqual(sent.at(-1).confirmItems, entry.materialIDs);
  assist.startNative({ ...entry, materialIDs: [2428, 2429, 2430], materials: ["衣服", "斧头", "头盔"] });
  assert.doesNotMatch(prompts.at(-1), /足迹/);
  assert.deepEqual(sent.at(-1).confirmItems, [2428, 2429, 2430]);
  const panel = { render() {}, show() {} };
  for (const state of ["checkpoint", "running"]) FieldAssist.prototype.reportTask.call(panel, { id, state });
  assert.equal(panel.checkpointOffer, null);
});

test("Sadon offers two village starts and a separate rejoin with footprints", () => {
  const ids = ["sadon-elder", "sadon-sam", "sadon-first", "sadon-marina", "sadon-third", "s2-b8d9ced18240", "sadon-fifth", "s2-b8d9ced18240-p590", "sadon-return"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务", reason: "请先到路线入口" })).reverse();
  const group = taskChoices(rows).find(g => g.title === "萨顿家秘药");
  assert.equal(group.target, "");
  assert.equal(group.suggested, "");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /16 级.*4 格.*柯奥或萨村.*足迹.*渔村.*手动挑战.*三宝和足迹/);
  for (const term of ["萨顿家的秘药", "盗贼们的足迹", "小阵", "铁壁的小守", "咪雅"]) {
    assert.equal(filterScriptCatalog(rows, term, "任务", true).length, ids.length);
  }
});

test("Dragon cave keeps all three reward choices manual", () => {
  const ids = ["dragon-flute", "dragon-speed", "dragon-power", "dragon-armor", "dragon-gate", "dragon-elder", "dragon-robe", "s2-92a7e1c2a66c", "dragon-mail"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务", reason: "请先到路线入口" })).reverse();
  const group = taskChoices(rows).find(g => g.title === "龙洞任务");
  assert.equal(group.target, "");
  assert.equal(group.suggested, "");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /4 格.*领龙的魅力之笛.*原地遇敌.*单人过关.*任选一件.*三玉和笛子/);
  for (const term of ["智能解龙洞", "龙的巢穴", "龙之盔甲", "刚气的龙的玉"]) {
    assert.equal(filterScriptCatalog(rows, term, "任务", true).length, ids.length);
  }
});

test("Ore certificate is an independent walk with two manual mining stops", () => {
  const ids = ["ore-shop", "ore-lower", "s2-cba73505bdcd", "ore-second", "ore-exchange"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务", reason: "请先到路线入口" })).reverse();
  const group = taskChoices(rows).find(g => g.title === "超特级矿证书");
  assert.equal(group.target, "");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /自行购买.*单人入坑.*关闭逃跑.*第二处.*5 块.*确认数量/);
  for (const term of ["金虎打矿", "柯尔克矿坑", "超特级采石权利书", "采石鉴定书"]) {
    assert.equal(filterScriptCatalog(rows, term, "任务", true).length, ids.length);
  }
});

test("Golden antelope groups walks by task order, separate from supply and automatic quests", () => {
  const ids = ["antelope-dana-manager", "antelope-manager-gate", "antelope-first-stone", "antelope-ford-kui", "antelope-mirror-eye", "antelope-return-stone", "antelope-hahn", "antelope-truth", "antelope-tree", "s2-73628024b7ee-p1236", "s2-73628024b7ee-p1590", "s2-73628024b7ee"];
  const rows = ids.map(id => ({ id, title: id, native: true, category: "任务", reason: "请先到路线入口" })).reverse();
  const group = taskChoices(rows).find(g => g.title === "黄金羚羊");
  assert.equal(group.target, "");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.label, /仅带路/);
  assert.match(group.hint, /成人礼.*钥匙.*看门者/);
  assert.match(group.hint, /⑤ 完成借镜并拿到真实之眼/);
  assert.match(group.hint, /保留原镜.*不能换宠/);
  assert.match(group.hint, /哈恩的使者.*8,9.*消耗真实之眼.*领衣服/);
  for (const term of ["金羊", "吉鲁采石场", "采石场的钥匙", "真实之眼", "心性之镜", "库伊老爷爷", "摩娜西普", "真知之间", "守护精灵的衣服"]) {
    assert.equal(filterScriptCatalog(rows, term, "任务", true).length, ids.length);
  }
});

test("SOT C prize shows the current cost or blocker without suggesting another walk", () => {
  const row = {id: "quest:sot-C-13", title: "领奖", native: true, category: "任务", folder: "版本任务 › 1.82", purpose: "消耗一张萨姆吉尔单人羽毛"};
  const group = () => taskChoices([row]).find(g => g.title === "萨岛环岛 SOT-C");
  assert.equal(group().hint, row.purpose);
  assert.equal(group().suggested, "");
  row.reason = "领奖前请留一个宠物空位";
  assert.equal(group().hint, row.reason);
});

test("Yam axe offers a walking round trip alongside the two-feather goal", () => {
  const ids = ["quest:yam-axe", "s2-1f6dc5a293e1-p147", "yam-out", "yam-back", "yam-local", "s2-1f6dc5a293e1", "s2-1f6dc5a293e1-p109"];
  const rows = ids.map(id => ({ id, category: "任务", title: id, native: true, reason: "缺羽毛" })).reverse();
  const group = taskChoices(rows).find(g => g.title === "亚姆亚姆的斧头");
  assert.equal(group.target, ids[0]);
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /霍特尔、卡坦羽毛各一张.*步行.*再和马提对话拿感谢信/);
  assert.equal(filterScriptCatalog(rows, "改良斧头", "任务", true).length, ids.length);
  const afterMail = extra => taskChoices([...rows, { id: "quest:yam-trip", title: "去卡坦送斧", category: "任务", native: true, progress: "在霍特尔备票，步行去卡坦", ...extra }]).find(g => g.title === group.title);
  assert.equal(afterMail({}).choices.get("quest:yam-trip"), "准备");
  assert.match(afterMail({goldBudget: 4000}).hint, /霍特尔备票.*4000.*卡坦.*交信/);
  assert.match(afterMail({goldBudget: 0}).hint, /两村票已备齐/);
  assert.match(afterMail({reason: "单人票费用不足"}).hint, /费用不足.*分段带路.*无需羽毛/);
  assert.doesNotMatch(afterMail({reason: "单人票费用不足"}).hint, /已备齐|确认后/);
  const manual = taskChoices(rows.slice(0, -1)).find(g => g.title === group.title);
  assert.equal(manual.target, "");
  assert.match(manual.hint, /手动对话，无需羽毛/);
  const onlyGoal = taskChoices([rows.at(-1)]).find(g => g.title === group.title);
  assert.match(onlyGoal.hint, /羽毛各一张/);
  assert.doesNotMatch(onlyGoal.hint, /步行|①/);
  for (const missing of ids.slice(1, 4)) {
    for (const list of [rows, rows.slice(0, -1)]) {
      const partial = taskChoices(list.filter(r => r.id !== missing)).find(g => g.title === group.title);
      assert.match(partial.hint, /步行段不全/);
      assert.doesNotMatch(partial.hint, /①|②|③|无需羽毛/);
    }
  }
});

test("manual gate and post-gate walks are distinct and never answer the NPC", () => {
  for (const [id, name, npc, groupName] of [
    ["s2-864e072cc5ae", "暗之界", "柯黑穆肯", "精灵王后传 · 天空岛"],
    ["s2-e1fb0e978102", "伊甸地下通道", "少年", "动物园"],
  ]) {
    const rows = [id, id + "-walk828"].map(id => ({ id, category: "任务", title: name, native: true }));
    const group = taskChoices(rows).find(g => g.title === groupName);
    assert.equal(group.target, "");
    assert.equal(group.suggested, "");
    assert.deepEqual(filterScriptCatalog(rows, name + " 已过门", "任务", true), [rows[1]]);
    assert.deepEqual(filterScriptCatalog(rows, name + " 找" + npc, "任务", true), [rows[0]]);
    const { assist } = harness();
    const commands = [];
    assist.host.controlTask = c => commands.push(c);
    assist.reportTask({ id, state: "paused", title: name, detail: "请与" + npc + "对话" });
    assert.deepEqual(commands, []);
    assist.toggleTaskPause();
    assert.deepEqual(commands, [{ action: "resume" }]);
  }
});

test("SOT D recommends the matching crossing, then shows the confirmed flight cost", () => {
  const rows = ["sot-d0-to-d1", "sot-d1-to-d2", "quest:sot-D-1"].map(id => ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[2].reason = "可选「报名到第一站」";
  assert.equal(group().suggested, rows[0].id);
  rows[2].id = "quest:sot-D-2";
  rows[2].reason = "可选「第一站到第二站」";
  assert.equal(group().suggested, rows[1].id);
  rows[2].reason = "";
  rows[2].purpose = "消耗一张霍特尔单人羽毛。可选「第一站到第二站」";
  assert.equal(group().suggested, "");
  assert.equal(group().hint, rows[2].purpose);
  rows[2].id = "quest:sot-C-2";
  assert.equal(group().suggested, "");
  assert.doesNotMatch(group().hint, /霍特尔/);
});

test("SOT D stops before the password and only suggests the walk from D2", () => {
  const rows = ["sot-d2-to-d3", "quest:sot-D-3"].map(id => ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[1].reason = "可选「第二站到盗贼入口」";
  assert.equal(group().suggested, rows[0].id);
  rows[1].reason = "";
  assert.equal(group().suggested, "");
});

test("Shinzo orders both starts before the amulet gate and separates the helper shortcut", () => {
  const ids = ["shinzo-grandfather", "shinzo-ford-kui", "s2-14c74183f88b", "s2-14c74183f88b-p105",
    "s2-af26f6ab71d3", "s2-af26f6ab71d3-p260", "shinzo-jade-return", "shinzo-walk-ford", "shinzo-grandmother", "s2-af26f6ab71d3-p383", "s2-14c74183f88b-p131"];
  const rows = ids.map(id => ({id, title: id, native: true, category: "任务", reason: "请先到路线入口"})).reverse();
  const group = list => taskChoices(list).find(g => g.title.includes("黑蛙王"));
  const legacy = {id: "assa-ebde14f98a36", title: "到黑蛙面前", category: "任务", native: false, reason: "请先到脚本的起始地图"};
  assert.equal(group([legacy]), undefined);
  assert.deepEqual([...group([legacy, ...rows]).choices.keys()], ids);
  assert.deepEqual([...group(rows).choices.keys()], ids);
  assert.match(group(rows).hint, /库伊.*护身符.*金珠.*帮打/);
  assert.match(group(rows).hint, /单人过门.*重新组队.*交玉后再/);
  assert.doesNotMatch(group([rows[0]]).hint, /二选一/);
  for (const term of ["新藏", "黑蛙王", "护身符", "卡卡金宝", "金珠", "玛蕾菲雅"]) {
    assert.equal(filterScriptCatalog(rows, term, "任务", true).length, ids.length);
  }
});

test("SOT D suggests the Sa bridge only after arrival, not for a confirmed Katan flight", () => {
  const rows = ["sot-d3-via-sa", "quest:sot-D-4"].map(id => ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[1].purpose = "消耗一张卡坦单人羽毛飞到卡坦村";
  assert.equal(group().suggested, "");
  assert.equal(group().hint, rows[1].purpose);
  rows[1].reason = "可选「萨村到卡坦」";
  assert.equal(group().suggested, rows[0].id);
});

test("Sa flight holds the D4 stone and confirms only the feather as spent", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  const prompts = withConfirm(t, () => true);
  assist.startNative({id:"quest:sot-D-4", native:true, materialIDs:[2578,13061], materials:["萨姆吉尔单人羽毛"]});
  assert.match(prompts.at(-1), /萨姆吉尔单人羽毛/);
  assert.doesNotMatch(prompts.at(-1), /检查石|2578/);
  assert.deepEqual(sent.at(-1).confirmItems, [2578,13061]);
});

test("SOT D5 recommends the matching leg and keeps the flight optional", () => {
  const rows = ["sot-d4-to-katan", "s2-d920df65e05f-p771", "quest:sot-D-5"].map(id => ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[2].purpose = "只消耗一张卡坦单人羽毛。也可另选「出井到卡坦」步行";
  assert.equal(group().suggested, "");
  assert.equal(group().hint, rows[2].purpose);
  rows[2].reason = "可选「出井到卡坦」";
  assert.equal(group().suggested, rows[0].id);
  rows[2].reason = "可选「卡坦村到第五站」";
  assert.equal(group().suggested, rows[1].id);
  rows[2].reason = "可选「未知」";
  assert.equal(group().suggested, "");
});

test("SOT D6 recommends the matching leg and keeps the flight optional", () => {
  const rows = ["sot-d5-to-mine", "s2-43788513dec5", "quest:sot-D-6"].map(id => ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[2].purpose = "只消耗一张萨姆吉尔单人羽毛，保留检查石";
  assert.equal(group().suggested, "");
  assert.equal(group().hint, rows[2].purpose);
  rows[2].reason = "可选「萨村到坑道」";
  assert.equal(group().suggested, rows[0].id);
  rows[2].reason = "可选「坑道到第六站」";
  assert.equal(group().suggested, rows[1].id);
  rows[2].reason = "可选「未知」";
  assert.equal(group().suggested, "");
});

test("SOT D6 offers one optional purchase before the mine, D7 selects the south road", () => {
  const rows = ["quest:sot-D-6-buy", "sot-d5-to-mine", "sot-d6-via-sa", "quest:sot-D-6"].map(id => ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[3].reason = "可选「补购返程羽毛」。可选「萨村到坑道」";
  assert.equal(group().suggested, rows[0].id);
  rows[3].reason = "可选「萨村到坑道」";
  assert.equal(group().suggested, rows[1].id);
  rows[3].id = "quest:sot-D-7";
  assert.equal(group().suggested, "");
  rows[3].reason = "可选「萨村到第七站」";
  assert.equal(group().suggested, rows[2].id);
});

test("SOT D6 purchase requires consent and does not authorize a flight", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let allow = false;
  const prompts = withConfirm(t, () => allow);
  const row = {id:"quest:sot-D-6-buy", native:true, goldBudget:2000, produces:["萨姆吉尔单人羽毛 × 1"]};
  assist.startNative(row);
  assert.equal(sent.length, 0);
  row.progress = "已有萨姆吉尔集体羽毛，可直接用于返程，无需另买单人羽毛。";
  assist.startNative(row);
  assert.match(prompts.at(-1), /已有萨姆吉尔集体羽毛.*无需另买/);
  assert.equal(sent.length, 0);
  allow = true;
  assist.startNative(row);
  assert.match(prompts.at(-1), /单人羽毛.*2000/);
  assert.equal(sent.length, 1);
  assert.equal(sent[0].goldLimit, 2000);
  assert.equal(sent[0].confirmTicket, false);
});

test("SOT D village purchases require the matching stage", () => {
  for (const n of [1, 4, 6, 7]) {
    const id = "quest:sot-D-" + n;
    const rows = [id, id + "-buy", "quest:sot-D-2-buy"].map(id => ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
    rows[0].reason = "可选「补购返程羽毛」，花 2000 石币买一张单人羽毛。";
    const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
    assert.equal(group().suggested, id + "-buy");
    rows.splice(1, 1);
    assert.equal(group().suggested, "");
  }
});

test("SOT D picks the stone-specific cave walk only at the matching checker", () => {
  const rows = ["quest:sot-D-8","sot-d7-to-d8","sot-d8-to-d9","s2-d920df65e05f-p1048","s2-43788513dec5-p1015"].map(id => ({id,title:id,native:true,category:"任务",folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[0].reason = "可选「第七站到第八站」";
  assert.equal(group().suggested, rows[1].id);
  rows[0].id = "quest:sot-D-9";
  assert.equal(group().suggested, "");
  rows[0].reason = "可选「第八站到第九站」";
  assert.equal(group().suggested, rows[2].id);
  rows[0].reason = "";
  assert.equal(group().suggested, "");
});

test("SOT D10 distinguishes mine walk, confirmed flight, village restock and Abu walk", t => {
  const rows = ["quest:sot-D-10","sot-d9-to-d10","sot-d10-via-marina","quest:sot-D-10-buy"].map(id => ({id,title:id,native:true,category:"任务",folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[0].purpose = "消耗一张玛丽娜丝单人羽毛。可选「第九站步行到第十站」";
  assert.equal(group().suggested, "");
  assert.equal(group().hint, rows[0].purpose);
  rows[0].reason = "可选「第九站步行到第十站」";
  assert.equal(group().suggested, rows[1].id);
  rows[0].reason = "可选「补购返程羽毛」。可选「渔村到第十站」";
  assert.equal(group().suggested, rows[3].id);
  rows[0].reason = "可选「渔村到第十站」";
  assert.equal(group().suggested, rows[2].id);
  const {assist} = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let allow = false;
  const prompts = withConfirm(t, () => allow);
  const buy = {...rows[3],goldBudget:2000,produces:["玛丽娜丝单人羽毛 × 1"]};
  assist.startNative(buy);
  assert.equal(sent.length,0);
  allow = true;
  assist.startNative(buy);
  assert.match(prompts.at(-1), /玛丽娜丝.*2000/);
  assert.equal(sent[0].confirmTicket,false);
  assert.equal(sent[0].goldLimit,2000);
});

test("SOT D11 suggests separate walks and leaves the guard battle to the player", () => {
  const rows = ["quest:sot-D-11", "sot-d10-to-guard", "sot-guard-to-d11", "sot-d11-return-to-guard"].map(id =>
    ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
  const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
  rows[0].reason = "可选「渔村重返查罕关前」，无需羽毛。";
  assert.equal(group().suggested, rows[3].id);
  const resume = taskChoices(rows, [{group:"north-34", script:rows[3].id, hint:"保留检查石"}]).find(g => g.handoff === "north-34");
  assert.equal(resume.target, rows[3].id);
  rows[0].reason = "可选「第十站到查罕关前」，无需羽毛。";
  assert.equal(group().suggested, rows[1].id);
  rows[0].reason = "请在阿布七层（29,40）向北手动挑战查罕三兄弟。";
  assert.equal(group().suggested, "");
  assert.match(group().hint, /手动挑战/);
  rows[0].reason = "可选「查罕关后到第十一站」，无需羽毛。";
  assert.equal(group().suggested, rows[2].id);
  rows[0].reason = "";
  assert.equal(group().suggested, "");
});

test("SOT D12 and prize separate flights, village orders and walking", t => {
  const {assist} = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let allow = false;
  const prompts = withConfirm(t, () => allow);
  for (const [step, route, title, buy, village] of [
    [12, "sot-d11-to-d12", "第十一站步行到第十二站"],
    [12, "sot-marina-to-d12", "渔村到第十二站", "quest:sot-D-12-buy", "玛丽娜丝"],
    [12, "sot-sa-to-d12", "萨村到第十二站", "quest:sot-D-12-buy-sa", "萨姆吉尔"],
    [13, "sot-d12-to-marina", "第十二站步行回渔村"],
    [13, "sot-marina-to-prize", "渔村到领奖处", "quest:sot-D-13-buy", "玛丽娜丝"]
  ]) {
    const rows = ["quest:sot-D-" + step, route, buy].filter(Boolean).map(id =>
      ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
    const group = () => taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-D");
    rows[0].purpose = "消耗一张羽毛。也可选「" + title + "」保留羽毛。";
    assert.equal(group().suggested, "");
    rows[0].reason = "可选「" + title + "」，无需羽毛。";
    assert.equal(group().suggested, route);
    if (!buy) continue;
    rows[0].reason = "可选「补购返程羽毛」。" + rows[0].reason;
    assert.equal(group().suggested, buy);
    const order = {...rows[2], goldBudget:2000, produces:[village+"单人羽毛 × 1"]};
    allow = false;
    assist.startNative(order);
    assert.equal(sent.length,0);
    allow = true;
    assist.startNative(order);
    assert.ok(prompts.at(-1).includes(village));
    assert.equal(sent.length,1);
    const cmd = sent.pop();
    assert.equal(cmd.id,buy);
    assert.equal(cmd.confirmTicket,false);
    assert.equal(cmd.goldLimit,2000);
    assert.deepEqual(cmd.confirmItems,[]);
  }
});

test("sky guardian walks alternate with each ring-room exit without choosing a battle", () => {
  const ids = ["s2-67642837bffc", "sky-after-1", "s2-439915c9a12b-walk828", "sky-after-2",
    "s2-47740723ff42-walk828", "sky-after-3", "s2-96fa283747f4-walk828", "sky-after-4"];
  const rows = ids.map(id => ({ id, native: true, title: id, category: "任务" })).reverse();
  const g = taskChoices(rows).find(g => g.title === "精灵王后传 · 天空岛");
  assert.deepEqual([...g.choices.keys()], ids);
  assert.equal(g.target, "");
  assert.match(g.hint, /地精灵.*交谈两次.*羽毛.*手动挑战.*戒指.*宠物空位/);
});

test("the Sig flag stop permits stationary hunting without abandoning the server route", () => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = c => commands.push(c);
  const task = { id: "s2-e1fb0e978102", state: "paused", title: "席格" };
  assist.reportTask({ ...task, pauseKind: "user" });
  assist.toggleSigHunt();
  assist.reportTask({ ...task, pauseKind: "sig_flag" });
  assist.toggleSigHunt();
  assist.reportTask({ ...task, pauseKind: "sig_hunting" });
  assist.policy.autoFlee = true;
  assert.equal(assist.battleOptions({ wild: true, assistTravel: true }).flee, false);
  assist.toggleSigHunt();
  assist.toggleTaskPause();
  assert.deepEqual(commands, [{action: "sig-flag-start"}, {action: "sig-flag-stop"}, {action: "resume"}]);
});

test("Sig progress supersedes the original gate hint only after the gate walk", () => {
  const id = "s2-e1fb0e978102";
  assert.match(manualGateHint({id}), /60041/);
  assert.match(manualGateHint({id, progress:"在路上", steps:["过门"]}), /60041/);
  assert.equal(manualGateHint({id, progress:"已过席格关卡或持有后续物品"}), "");
  assert.equal(manualGateHint({id: id + "-walk828", progress:"已过席格关卡或持有后续物品"}), "");
  assert.match(manualGateHint({id:"s2-864e072cc5ae", progress:"其他任务"}), /柯黑穆肯/);
});

test("C9 offers the actual arrival village route and keeps orders optional", t => {
  const {assist} = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let allow = false;
  const prompts = withConfirm(t, () => allow);
  for (const [key, village] of [["katan","卡坦"], ["sa","萨村"], ["hotel","霍特尔"]]) {
    const buy = "quest:sot-C-9-buy-" + key;
    const rows = ["quest:sot-C-9", "quest:sot-C-9-hotel", buy, "sot-c8-to-c9", "sot-c9-via-sa", "sot-c9-via-katan"]
      .map(id => ({id, title:id, native:true, category:"任务", folder:"版本任务 › 1.82"}));
    if (key !== "hotel") rows[0].reason = "可选「萨岛环岛 SOT-C · " + village + "到第九站」。可先单独补购一张单人羽毛。";
    const group = taskChoices(rows).find(g => g.title === "萨岛环岛 SOT-C");
    assert.equal(group.suggested, key === "hotel" ? "" : "sot-c9-via-" + key);
    assert.equal(group.choices.get(buy), "单段");
    assert.equal(group.choices.get(rows[1].id), "单段");
    const order = {...rows[2], goldBudget:2000, produces:[village+"单人羽毛 × 1"]};
    allow = false;
    assist.startNative(order);
    assert.equal(sent.length,0);
    allow = true;
    assist.startNative(order);
    assert.ok(prompts.at(-1).includes(village));
    const cmd = sent.pop();
    assert.equal(cmd.id,buy);
    assert.equal(cmd.goldLimit,2000);
    assert.equal(cmd.confirmGold,true);
    assert.deepEqual(cmd.confirmItems,[]);
  }
});

test("doctor II keeps capture and travel separate and leaves the hand-in to the player", () => {
  const walk = {id:"s2-97af12c2955a", title:"带路到恐龙博士哈鲁", native:true, category:"任务"};
  const capture = {id:"capture:191", title:"捕捉 Lv.1 贝鲁卡", native:true, category:"抓宠"};
  const legacy = {id:"assa-5a1fc72d006d", title:"恐龙博士", reason:"未开放", native:false};
  const rows = [legacy, capture, walk];
  const group = taskChoices(rows).find(g => g.title === "恐龙博士②");
  assert.deepEqual([...group.choices], [[walk.id,"带路"], [capture.id,"单段"]]);
  assert.equal(group.target, "");
  assert.equal(group.suggested, "");
  assert.match(group.hint, /手动接.*乌鲁力.*捕获.*停止.*30 级.*核对栏位.*取消/);
  assert.deepEqual(filterScriptCatalog(rows,"哈鲁 单段","",true),[capture]);
  assert.deepEqual(filterScriptCatalog(rows,"布克布克 带路","",true),[walk]);
  assert.ok(!taskChoices([legacy]).some(g => g.title === group.title));
});

test("Goaya mail confirms only remaining deliveries and leaves the pet goal independent", t => {
  const id = "quest:goaya-mail";
  const rows = [id, "quest:goaya", "s2-084756929727"].map(id => ({ id, title: id, native: true, category: "任务", folder: "版本任务 › 1.82" }));
  const groups = taskChoices(rows);
  const mail = groups.find(g => g.title === "哥亚山送信");
  assert.equal(mail.target, id);
  assert.match(mail.hint, /贝壳保留/);
  assert.match(mail.hint, /卡鲁它那村.*留两格.*补一枚，留三格.*领两枚，留四格/);
  assert.equal(mail.choices.get(rows[2].id), "带路");
  assert.equal(groups.find(g => g.title === "哥亚山领宠").target, "quest:goaya");
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  for (const materialIDs of [[2425, 2424, 2426], [2426]]) {
    const materials = materialIDs.length === 1 ? ["乌力美的信"] : ["乌力斯凯的信、月光花", "乌力美的信"];
    const entry = { id, native: true, materialIDs, materials };
    accept = false;
    const count = sent.length;
    assert.equal(assist.startNative(entry), null);
    assert.equal(sent.length, count);
    assert.equal(prompts.at(-1).includes("月光花"), materialIDs.length === 3);
    accept = true;
    assist.startNative(entry);
    assert.deepEqual(sent.at(-1).confirmItems, materialIDs);
  }
  const panel = { render() {}, show() {} };
  for (const state of ["checkpoint", "running"]) FieldAssist.prototype.reportTask.call(panel, { id, state });
  assert.equal(panel.checkpointOffer, null);
});

function catalogChecks(t, assist, row) {
  const id = row.id;
  const oldDocument = globalThis.document;
  globalThis.document = { createElement: () => ({ setAttribute() {} }) };
  t.after(() => { if (oldDocument === undefined) delete globalThis.document; else globalThis.document = oldDocument; });
  const picker = () => ({ value: "", replaceChildren() {}, append() {} });
  Object.assign(assist, { catalog: [row], catalogID: id, catalogSelect: { value: id }, panel: { hidden: false },
    page: "script", message: {}, taskPicker: picker(), catalogCategory: picker(), updateFolders() {}, renderCatalog() {} });
  const checks = [];
  assist.host.requestCatalog = seq => checks.push(seq);
  return checks;
}

test("refresh hand-ins on submit and authorize only the selected stage once", t => {
  const { assist } = harness();
  const row = { id: "quest:goaya-mail", title: "哥亚山送信", native: true,
    materialIDs: [2425, 2424, 2426], materials: ["乌力斯凯的信、月光花", "乌力美的信"] };
  const reply = { ...row, materialIDs: [2426], materials: ["乌力美的信"] };
  const checks = catalogChecks(t, assist, row);
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  assist.submitNative(row);
  assist.submitNative(row);
  assert.equal(checks.length, 2);
  assist.setCatalog([row], [], checks[0]);
  listed(assist, [row]);
  assert.equal(prompts.length, 0);
  assist.setCatalog([reply], [], checks[1]);
  assert.equal(prompts.length, 1);
  assert.match(prompts[0], /乌力美的信/);
  assert.doesNotMatch(prompts[0], /月光花/);
  assert.equal(sent.length, 0);

  accept = true;
  assist.submitNative(reply);
  assist.catalogSelect.options = [{ value: row.id }];
  assist.describeCatalog = () => {};
  assist.selectCatalogScript("");
  assist.selectCatalogScript(row.id);
  assist.setCatalog([row], [], checks[2]);
  assert.equal(prompts.length, 1);
  assert.equal(sent.length, 0);
  assist.submitNative(reply);
  assist.setCatalog([row], [], checks[3]);
  assist.setCatalog([row], [], checks[3]);
  assert.equal(prompts.length, 2);
  assert.match(prompts[1], /月光花/);
  assert.equal(sent.length, 1);
  assert.deepEqual(sent[0].confirmItems, [2425, 2424, 2426]);
});

test("a refreshed reply-only hand-in sends only the remaining letter", t => {
  const { assist } = harness();
  const row = { id: "quest:goaya-mail", native: true, materialIDs: [2425, 2424, 2426] };
  const checks = catalogChecks(t, assist, row);
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  const prompts = withConfirm(t, () => true);
  assist.submitNative(row);
  assist.setCatalog([{ ...row, materialIDs: [2426] }], [], checks[0]);
  assert.equal(prompts.length, 1);
  assert.deepEqual(sent.map(c => c.confirmItems), [[2426]]);
});

test("supply orders still use their own spending prompt", t => {
  const { assist } = harness();
  assist.host.requestCatalog = () => assert.fail("unexpected hand-in check");
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  const prompts = withConfirm(t, () => false);
  assist.submitNative({ id: "native-village-supply", native: true, materialIDs: [12093], materials: ["红萝卜"], goldBudget: 25 });
  assert.equal(prompts.length, 1);
  assert.match(prompts[0], /25/);
  assert.equal(sent.length, 0);
});

test("the zoo gardener exchange is optional and requires both ingredients", t => {
  const id = "quest:eden-radish-trade";
  const row = { id, native: true, title: "动物园 · 找园丁换上等白萝卜", category: "任务", folder: "版本任务 › 3.0 › 动物园任务",
    materialIDs: [19703, 12093], materials: ["白萝卜（19703）一根", "柯奥产的红萝卜（12093）一根"] };
  const groups = taskChoices([row]);
  for (const name of ["动物园", "3.0 任务"]) {
    const group = groups.find(g => g.title === name);
    assert.equal(group.choices.get(id), "单段");
    assert.equal(group.target, "");
  }
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = false;
  const prompts = withConfirm(t, () => yes);
  const blocked = { ...row, reason: "缺柯奥产的红萝卜（12093）", progress: "园丁兑换 · 准备条件" };
  assert.ok(catalogListed(blocked, false));
  const old = globalThis.alert;
  const warnings = [];
  globalThis.alert = text => warnings.push(text);
  t.after(() => { globalThis.alert = old; });
  const checks = catalogChecks(t, assist, row);
  assist.submitNative(row);
  assert.equal(checks.length, 1);
  listed(assist, [row]);
  assert.equal(prompts.length, 0);
  assist.setCatalog([blocked], [], checks[0]);
  assert.equal(warnings.length, 1);
  assert.match(warnings.at(-1), /12093/);
  assert.equal(prompts.length, 0);
  assert.equal(sent.length, 0);
  assist.submitNative(blocked);
  assist.setCatalog([row], [], checks[1]);
  assert.equal(prompts.length, 1);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /19703.*12093/);
  yes = true;
  assist.submitNative(row);
  assist.setCatalog([row], [], checks[2]);
  assert.equal(prompts.length, 2);
  assert.deepEqual(sent.at(-1).confirmItems, [19703, 12093]);
  const panel = { render() {}, show() {} };
  for (const state of ["checkpoint", "running"]) FieldAssist.prototype.reportTask.call(panel, { id, state });
  assert.equal(panel.checkpointOffer, null);
});

test("Goaya reply offers independent destinations and counts both Jan flights", t => {
  const trip = { id: "quest:jan-family", native: true, materialIDs: [13066, 2486, 2487, 13066, 2488],
    materials: ["去程单人羽毛", "花", "母亲的发饰", "返程单人羽毛", "信"] };
  const ranch = { id: "quest:ranch-blue", native: true };
  const mail = { id: "quest:goaya-mail", native: true };
  assert.deepEqual(relatedScriptChoices(ranch.id, [ranch]), []);
  assert.match(relatedScriptChoices(ranch.id, [mail])[0].label, /交回信.*卡鲁它那村可直接步行/);
  assert.match(relatedScriptChoices(ranch.id, [trip])[0].label, /领薪后.*无待兑证明.*介绍信.*奇喀喀羽毛/);
  const links = relatedScriptChoices(mail.id, [trip, ranch]);
  assert.deepEqual(links.map(link => link.target), [trip.id, ranch.id]);
  assert.match(links[1].label, /交回信后.*羽毛.*步行/);
  const permit = { id: "quest:forestry-permit", native: true };
  assert.match(relatedScriptChoices(trip.id, [mail])[0].label, /卡鲁它那牧场.*交回信.*奇喀喀村可直接开始/);
  assert.match(relatedScriptChoices(trip.id, [permit])[0].label, /乌鲁力村.*加加羽毛/);
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = 1;
  const prompts = withConfirm(t, () => yes-- > 0);
  const paid = { ...trip, ticket: "奇喀喀村单人羽毛", goldBudget: 2000 };
  assert.equal(assist.startNative(paid), null);
  assert.match(prompts[0], /去程.*返程/);
  assert.match(prompts[1], /去程.*2000.*返程/);
  assert.equal(sent.length, 0);
  yes = 2;
  assist.startNative(paid);
  assert.equal(sent[0].goldLimit, 2000);
  yes = 1;
  assist.startNative(trip);
  assert.equal(sent[1].goldLimit, 0);
  for (const cmd of sent) assert.deepEqual(cmd.confirmItems, trip.materialIDs);
});

test("Jan family separates battle, hand-ins and optional return fare from the password walks", t => {
  const id = "quest:jan-family";
  const rows = [id, "s2-9b69bcbb7767"].map(id => ({ id, title: id, native: true, category: "任务", folder: "版本任务 › 1.82" }));
  const group = taskChoices(rows).find(g => g.title === "强恩一族");
  assert.equal(group.target, id);
  assert.match(group.hint, /挑战山贼三人组.*奇喀喀村集体羽毛/);
  assert.equal(group.choices.get(rows[1].id), "带路");
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accepted = 0;
  const prompts = withConfirm(t, () => accepted-- > 0);
  const entry = { id, native: true, materialIDs: [2486, 2487, 13066, 2488],
    materials: ["花", "母亲的发饰", "单人羽毛", "给双亲的信"], ticket: "奇喀喀村单人羽毛", goldBudget: 2000 };
  assert.equal(assist.startNative(entry), null);
  assert.match(prompts.at(-1), /挑战山贼三人组.*发饰.*羽毛.*双亲/);
  accepted = 1;
  assert.equal(assist.startNative(entry), null);
  assert.match(prompts.at(-1), /2000.*单人羽毛/);
  assert.equal(sent.length, 0);
  accepted = 2;
  assist.startNative(entry);
  assert.equal(sent.at(-1).goldLimit, 2000);
  assert.ok(sent.at(-1).confirmTicket);
  assert.deepEqual(sent.at(-1).confirmItems, entry.materialIDs);
  accepted = 1;
  assist.startNative({ id, native: true, materialIDs: [13046, 2488], materials: ["奇喀喀村集体羽毛", "给双亲的信"] });
  assert.match(prompts.at(-1), /集体羽毛/);
  assert.deepEqual(sent.at(-1).confirmItems, [13046, 2488]);
  assert.ok(!sent.at(-1).confirmTicket && !sent.at(-1).goldLimit);
  accepted = 1;
  assist.startNative({ id, native: true, materialIDs: [2488], materials: ["给双亲的信"] });
  assert.doesNotMatch(prompts.at(-1), /山贼|羽毛|发饰/);
  assert.deepEqual(sent.at(-1).confirmItems, [2488]);
  const panel = { render() {}, show() {} };
  for (const state of ["checkpoint", "running"]) FieldAssist.prototype.reportTask.call(panel, { id, state });
  assert.equal(panel.checkpointOffer, null);
});

test("Jan family refresh drops obsolete fare and challenge before final delivery", t => {
  const { assist } = harness();
  const row = { id: "quest:jan-family", title: "强恩一族", native: true, ticket: "奇喀喀村单人羽毛",
    goldBudget: 2000, materialIDs: [2486, 2487, 13066, 2488], materials: ["花", "发饰", "羽毛", "给双亲的信"] };
  const checks = catalogChecks(t, assist, row);
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  const prompts = withConfirm(t, () => true);
  assist.submitNative(row);
  assert.equal(prompts.length, 0);
  assist.setCatalog([{ id: row.id, title: row.title, native: true, materialIDs: [2488], materials: ["给双亲的信"] }], [], checks[0]);
  assert.equal(prompts.length, 1);
  assert.match(prompts[0], /给双亲的信/);
  assert.doesNotMatch(prompts[0], /山贼|羽毛|2000|发饰/);
  assert.equal(sent.length, 1);
  assert.deepEqual(sent[0].confirmItems, [2488]);
  assert.equal(sent[0].goldLimit, 0);
  assert.ok(!sent[0].confirmTicket);
});

test("catalog finds displayed stage names and preparation details; #IDs match only listed items", () => {
  const mail = { id: "quest:goaya-mail", title: "哥亚山送信", category: "任务", native: true,
    materialIDs: [2425, 2424, 2426], missing: ["不可思议的贝壳"], reason: "请留两格背包" };
  const supply = { id: "supply", category: "任务", title: "采购", fillItems: [13062],
    fillOrder: ["渔村羽毛 ×1（渔村的「巫女」，100 石币）"], consumes: ["红珊瑚"], craft: "木柄", reason: "补购需要 2000 石币" };
  const sig = { id: "s2-e1fb0e978102", category: "任务", title: "地下通道", progress: "已过席格" };
  const noise = { id: "map-2426", title: "交通", category: "交通", maps: ["2426"], purpose: "报价 #2426", materialIDs: [12426] };
  const rows = [noise, mail, supply, sig];
  const find = (term, category = "") => filterScriptCatalog(rows, term, category, true);
  for (const term of ["哥亚山 2426", "哥亚山送花 目标 #2426", "＃２４２６", "#2425 #2424", "不可思议的贝壳", "两格背包"]) {
    assert.deepEqual(find(term), [mail], term);
  }
  assert.deepEqual(find("#2426", "交通"), []);
  assert.deepEqual(find("哥亚山送花 带路 #2426"), []);
  assert.deepEqual(find("#12426", "交通"), [noise]);
  assert.deepEqual(find("#242"), []);
  assert.deepEqual(find("#2000"), []);
  assert.deepEqual(find("#2426 #13062"), []);
  assert.deepEqual(find("2426"), [mail, noise]);
  for (const term of ["#13062", "渔村羽毛", "红珊瑚", "木柄"]) assert.deepEqual(find(term), [supply]);
  for (const term of ["席格后续进度", "已过席格"]) assert.deepEqual(find(term), [sig]);
  assert.deepEqual(find("巫女"), []);
  mail.materialIDs = [2426];
  assert.deepEqual(find("#2424"), []);
  assert.deepEqual(find("#2426"), [mail]);
});

test("Garuna confirms the single Ford feather from Kui in either direction", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = false;
  const prompts = withConfirm(t, s => !s.includes("单人羽毛") || yes);
  for (const [branch, letter, reply] of [["bon", 2500, 2501], ["paru", 2499, 2502]]) {
    const row = { id: "quest:garuna-" + branch, title: "加鲁娜矿石", native: true, category: "任务",
      goldBudget: 3000, materialIDs: [13065, letter, reply, 2503, 2504], materials: ["福尔德村单人羽毛", "信件", "两种矿石"] };
    const before = sent.length;
    yes = false;
    assert.equal(assist.startNative(row), null);
    assert.equal(sent.length, before);
    assert.match(prompts.at(-1), /先使用一张单人羽毛飞回福尔德村/);
    yes = true;
    assist.startNative(row);
    assert.deepEqual(sent.at(-1).confirmItems, row.materialIDs);
    assert.equal(sent.at(-1).goldLimit, 3000);
    assist.serverTask = null;
  }
});

test("Garuna refreshes branch, ore and replacement shell fees before starting", t => {
  const { assist } = harness();
  const row = { id: "quest:garuna-bon", title: "加鲁娜矿石 · 邦恩达鲁发信", native: true, category: "任务",
    goldBudget: 3000, materialIDs: [2500, 2501, 2503, 2504], materials: ["邦恩达鲁的信", "帕鲁的回信", "两种矿石"] };
  const other = { ...row, id: "quest:garuna-paru", title: "帕鲁发信" };
  const group = taskChoices([{ ...row, reason: "方向不符" }, other]).find(g => g.title.includes("小猪爱情故事"));
  assert.equal(group.target, other.id);
  assert.equal(group.choices.get(row.id), "目标");
  assert.equal(group.choices.get(other.id), "目标");
  const checks = catalogChecks(t, assist, row);
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = false;
  const prompts = withConfirm(t, s => !s.includes("确认支付") || yes);
  for (const goldBudget of [3000, 1200, 4200]) {
    const offer = { ...row, goldBudget };
    yes = false;
    const count = sent.length;
    assert.equal(assist.startNative(offer), null);
    assert.equal(sent.length, count);
    assert.match(prompts.at(-2), /邦恩达鲁发信.*帕鲁的回信.*贝壳保留/);
    assert.equal(prompts.at(-1).includes("补领贝壳"), goldBudget !== 3000);
    assert.equal(prompts.at(-1).includes("购买缺少的矿石"), goldBudget !== 1200);
    yes = true;
    assist.startNative(offer);
    assert.equal(sent.at(-1).goldLimit, goldBudget);
    assist.serverTask = null;
  }
  assist.submitNative(row);
  assist.setCatalog([{ ...row, goldBudget: 0, materialIDs: [2503, 2504], materials: ["两种矿石"] }], [], checks[0]);
  assert.equal(sent.at(-1).goldLimit, 0);
  assert.deepEqual(sent.at(-1).confirmItems, [2503, 2504]);
});

test("sixth rebirth links only to an available native rescue when requested", () => {
  const hero = { id: "quest:hero-island-rescue", native: true };
  const handoff = { script: hero.id, hint: "六转前置 · 查看寻找失踪的孙女" };
  for (const id of ["native-dark-rebirth", "native-character-rebirth"]) {
    assert.deepEqual(relatedScriptChoices(id, [hero], handoff), [{ target: hero.id, label: handoff.hint }]);
    assert.deepEqual(relatedScriptChoices(id, [hero]), []);
    assert.deepEqual(relatedScriptChoices(id, [], handoff), []);
    assert.deepEqual(relatedScriptChoices(id, [{ ...hero, native: false }], handoff), []);
    assert.deepEqual(relatedScriptChoices(id, [hero], { script: "other" }), []);
  }
  assert.deepEqual(relatedScriptChoices("quest:adult-rite", [hero], handoff), []);
});

test("compass prize requires separate consent and can be declined", t => {
  const entry = { id: "quest:compass-prize", native: true, category: "任务", title: "十楼石像兑奖",
    materialIDs: [2528, 2529, 2530, 2531], materials: ["地", "水", "火", "风"] };
  const group = taskChoices([entry]).find(g => g.title === "方位之祀");
  assert.equal(group.target, "");
  assert.equal(group.choices.get(entry.id), "单段");
  assert.match(group.hint, /十楼.*随机/);
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = true;
  const prompts = withConfirm(t, () => accept);
  assist.startNative({ ...entry, id: "quest:compass-guardians" });
  assert.match(prompts.at(-1), /三楼、六楼.*另行确认/);
  accept = false;
  assert.equal(assist.startNative(entry), null);
  assert.equal(sent.length, 1);
  assert.match(prompts.at(-1), /地.*水.*火.*风.*随机.*取消/);
  accept = true;
  assist.startNative(entry);
  assert.equal(sent.at(-1).id, entry.id);
  assert.deepEqual(sent.at(-1).confirmItems, entry.materialIDs);
});

test("Four gems preserves both return feathers and requires fresh consent", t => {
  const entry = { id: "quest:four-gems", title: "四宝玉", category: "任务", native: true,
    materialIDs: [13065,13064,13062,13065,2760,2761,2762,2763,2764],
    materials: ["福村羽毛", "卡鲁它那羽毛", "渔村羽毛", "福村羽毛", "地", "水", "火", "风", "结晶石"] };
  const group = taskChoices([entry], [{ group: "four-gems", hint: "学者在奇努伊。" }]).find(g => g.title === entry.title);
  assert.equal(group.target, entry.id);
  assert.match(group.hint, /奇努伊.*65 级.*成人仪式.*愿藏/);
  const { assist } = harness();
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  assert.equal(assist.startNative(entry), null);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /全部.*福村羽毛.*渔村羽毛.*福村羽毛/);
  accept = true;
  assist.startNative(entry);
  assert.deepEqual(sent[0].confirmItems, entry.materialIDs);
  const mixed = { ...entry, materialIDs: entry.materialIDs.with(3, 13045), materials: entry.materials.with(3, "福村集体羽毛") };
  assist.startNative(mixed);
  assert.match(prompts.at(-1), /福村羽毛.*渔村羽毛.*福村集体羽毛/);
  assert.deepEqual(sent[1].confirmItems, mixed.materialIDs);
});

test("Dragon cave requires a specific reward and fresh material confirmation", t => {
  const rows = [["spear","龙之枪"], ["mail","龙之铠"], ["robe","龙之衣"]].map(([key,name]) => ({
    id: "quest:dragon-" + key, title: "龙洞任务 · 换" + name, category: "任务", native: true,
    materialIDs: [2457,2458,2459,2505], materials: ["疾速玉","刚气玉","钢格玉","龙之魅笛"]
  }));
  const group = taskChoices(rows).find(g => g.title === "龙洞任务");
  assert.equal(group.target, "");
  assert.equal(group.suggested, "");
  assert.match(group.label, /三选一/);
  assert.match(group.hint, /七楼守卫后自动兑换/);
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  for (const [i,entry] of rows.entries()) {
    assert.equal(group.choices.get(entry.id), "连做");
    accept = false;
    assert.equal(assist.startNative(entry), null);
    assert.equal(sent.length, i);
    assert.ok(prompts.at(-1).includes(entry.title));
    assert.match(prompts.at(-1), /疾速玉.*刚气玉.*钢格玉.*龙之魅笛.*只能选一件/);
    accept = true;
    assist.startNative(entry);
    assert.equal(sent[i].id, entry.id);
    assert.deepEqual(sent[i].confirmItems, entry.materialIDs);
  }
});

test("North Island menu keeps six independent choices in source order without preselecting a task", t => {
  const ids = ["s2-97af12c2955a", "quest:sadon", "quest:yam-axe", "quest:meng-cave", "quest:marju-mail", "capture:74"];
  const catalog = [...ids, "quest:shell-flower", "capture:191"].reverse().map(id => ({
    id, title: id, category: id.startsWith("capture:") ? "抓宠" : "任务", native: true,
    folder: "版本任务 › 1.82", reason: id === "quest:sadon" ? "请先到柯奥或萨村" : ""
  }));
  const title = "北岛小任务整合";
  const groups = taskChoices(catalog);
  const group = groups.find(g => g.title === title);
  assert.equal(group.target, "");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /手动接任务或交宠.*15–16 级鲁尼帖斯/);
  const version = groups.find(g => g.title === "1.82 任务");
  assert.equal(version.choices.get("quest:shell-flower"), "目标");
  for (const [id, role] of group.choices) assert.equal(version.choices.get(id), role);
  for (const [word, index] of [["带路", 0], ["老人的请求", 1], ["亚姆", 2], ["梦得", 3], ["梦德", 3], ["信差", 4], ["单段", 5]]) {
    assert.deepEqual(filterScriptCatalog(catalog, title + " " + word, "", true).map(e => e.id), [ids[index]]);
  }
  const old = globalThis.document;
  const options = [];
  globalThis.document = {
    createElement: () => ({ setAttribute(key, value) { this[key] = value; } }),
    createDocumentFragment: () => ({ append(node) { options.push(node); } })
  };
  t.after(() => { if (old === undefined) delete globalThis.document; else globalThis.document = old; });
  const { assist } = harness();
  assist.host.controlTask = () => assert.fail("unexpected task command");
  Object.assign(assist, { catalog, taskOptions: groups, taskPicker: { value: title },
    taskHint: {}, showUnavailable: { checked: true }, catalogSelect: { replaceChildren() {} },
    catalogCount: {}, describeCatalog() {} });
  assist.renderCatalog();
  assert.equal(assist.catalogSelect.value, "");
  assert.deepEqual(options.map(o => o.value), ids);
  assert.deepEqual(options.map(o => o.textContent.split(" · ").slice(0, 2).join(" ")), [
    "① 恐龙博士 带路", "② 老人的请求 目标", "③ 亚姆的斧头 目标", "④ 梦德洞窟 目标", "⑤ 信差马祖 目标", "⑥ 抓宠 单段"
  ]);
  assert.match(assist.catalogCount.textContent, /6 项.*5 项/);
  const prompts = withConfirm(t, () => false);
  assert.equal(assist.startNative({ ...catalog.find(e => e.id === ids[3]), goldBudget: 11500 }), null);
  assert.match(prompts[0], /11500/);
  const partial = taskChoices([{ ...catalog.at(-1), native: false }, { ...catalog.at(-2), reason: "尚未开放给真人" }, catalog.at(-3)])
    .find(g => g.title === title);
  assert.deepEqual([...partial.choices.keys()], [ids[2]]);
  assert.match(partial.hint, /缺少 ① 恐龙博士、② 老人的请求/);
  assert.equal(partial.target, "");
});

test("Dragon cave renders distinct rewards in the actual catalog picker", t => {
  const catalog = [["spear","龙之枪"], ["mail","龙之铠"], ["robe","龙之衣"]].map(([key,name]) => ({
    id: "quest:dragon-" + key, title: "龙洞任务 · 换" + name, category: "任务", native: true
  }));
  const old = globalThis.document;
  const options = [];
  globalThis.document = {
    createElement: () => ({ setAttribute(key, value) { this[key] = value; } }),
    createDocumentFragment: () => ({ append(node) { options.push(node); } })
  };
  t.after(() => { if (old === undefined) delete globalThis.document; else globalThis.document = old; });
  const { assist } = harness();
  Object.assign(assist, { catalog, taskOptions: taskChoices(catalog), taskPicker: { value: "龙洞任务" },
    taskHint: {}, showUnavailable: { checked: false }, catalogSelect: { replaceChildren() {} },
    catalogCount: {}, describeCatalog() {} });
  assist.renderCatalog();
  assert.equal(assist.catalogSelect.value, "");
  assert.equal(options.length, 3);
  for (const row of catalog) {
    const option = options.find(o => o.value === row.id);
    assert.ok(option.textContent.includes(row.title), option.textContent);
    assert.equal(option.title, option.textContent);
  }
});

test("Golden antelope after Five Brothers confirms both Danna flights and any replacement", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = false;
  const prompts = withConfirm(t, () => yes);
  const row = { id: "quest:golden-antelope", title: "黄金羚羊", category: "任务", native: true,
    materials: ["达那集体羽毛", "福村单人羽毛", "达那单人羽毛", "真实之眼", "福村单人羽毛", "心性之镜"],
    materialIDs: [13047, 13065, 13067, 2548, 13065, 2547], goldBudget: 2000 };
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /保留五兄弟的宠物和饰品.*达那集体羽毛.*达那单人羽毛/);
  yes = true;
  assist.startNative(row);
  assert.match(prompts.at(-1), /2000/);
  assert.deepEqual(sent[0].confirmItems, row.materialIDs);
  assert.equal(sent[0].goldLimit, 2000);
});

test("Golden antelope confirms flights, eye and mirror plus a separate purchase, retaining manual walks", t => {
  const row = { id: "quest:golden-antelope", title: "黄金羚羊", category: "任务", native: true,
    materials: ["福村单人羽毛", "达那单人羽毛", "真实之眼", "福村单人羽毛", "心性之镜"], materialIDs: [13065, 13067, 2548, 13065, 2547], goldBudget: 6000 };
  const walks = ["antelope-dana-manager", "antelope-tree"];
  const group = taskChoices([row, ...walks.map(id => ({ id, title: id, category: "任务", native: true }))]).find(g => g.title === row.title);
  assert.equal(group.target, row.id);
  assert.ok(walks.every(id => group.choices.has(id)));
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let remaining = 1;
  const prompts = withConfirm(t, () => remaining-- > 0);
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /真实之眼.*心性之镜/);
  assert.match(prompts[1], /单人羽毛.*6000/);
  remaining = 3;
  assist.startNative(row);
  assist.startNative({ ...row, goldBudget: 0 });
  assert.deepEqual(sent.map(c => [c.confirmItems, c.goldLimit]), [[[13065, 13067, 2548, 13065, 2547], 6000], [[13065, 13067, 2548, 13065, 2547], 0]]);
  assert.equal(prompts.length, 5);
});

test("Meng cave confirms feathers and stones plus a separate purchase, retaining manual walks", t => {
  const row = { id: "quest:meng-cave", title: "梦德洞窟", category: "任务", native: true,
    materials: ["霍特尔全队羽毛", "霍特尔保护石"], materialIDs: [13052, 2419], goldBudget: 7500 };
  const walks = ["meng-marina", "meng-chief"];
  const group = taskChoices([row, ...walks.map(id => ({ id, title: id, category: "任务", native: true }))]).find(g => g.title === row.title);
  assert.equal(group.target, row.id);
  assert.ok(walks.every(id => group.choices.has(id)));
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let remaining = 1;
  const prompts = withConfirm(t, () => remaining-- > 0);
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /全队羽毛.*保护石/);
  assert.match(prompts[1], /霍特尔全队.*7500/);
  remaining = 3;
  assist.startNative(row);
  assist.startNative({ ...row, goldBudget: 0 });
  assert.deepEqual(sent.map(c => [c.confirmItems, c.goldLimit]), [[[13052, 2419], 7500], [[13052, 2419], 0]]);
  assert.equal(prompts.length, 5);
  remaining = 1;
  assist.startNative({ ...row, progress: "归还霍特尔保护石 · 步行过愿藏桥返村", materialIDs: [2419], materials: ["霍特尔保护石"], goldBudget: 0 });
  assert.match(prompts[5], /步行过愿藏桥返村.*确认.*霍特尔保护石/);
  assert.doesNotMatch(prompts[5], /羽毛|挑战悟/);
  assert.deepEqual(sent.at(-1).confirmItems, [2419]);
});

test("dream trip keeps handoffs and asks before one delivery", t => {
  const row = { id: "quest:dream-trip", title: "梦幻洞窟", native: true, category: "任务", materialIDs: [2603], materials: ["第1次送信的先见之光"] };
  const ids = ["quest:dream-light", "quest:dream-deliver-1", "s2-dde9cbd97260-day874", "s2-a92af8604141-maze874"];
  const group = taskChoices([row,...ids.map(id => ({ ...row, id }))]).find(g => g.title === row.title);
  assert.equal(group.target, row.id);
  assert.ok(ids.every(id => group.choices.has(id)));
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = c => sent.push(c);
  let accepted = false;
  const prompts = withConfirm(t, () => accepted);
  assist.startNative(row);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /卡卡金宝.*先见之光.*多件.*一趟.*登出.*魅力/);
  accepted = true;
  assist.startNative(row);
  assert.deepEqual(sent.map(c => [c.id,c.confirmItems]), [[row.id,[2603]]]);
});

test("Dream guard auto attacks require the server signal and a running cave task", () => {
  const { assist } = harness();
  const event = { event: true, assistTraining: true };
  assist.serverTask = { id: "quest:dream-trip", state: "running" };
  assert.equal(assist.battleOptions(event).train, true);
  for (const change of [{ watch: true }, { pvp: true }, { assistTraining: false }]) {
    assert.ok(!assist.battleOptions({ ...event, ...change }).train);
  }
  assist.serverTask.state = "paused";
  assert.ok(!assist.battleOptions(event).train);
  assist.serverTask = { id: "quest:cedar-bracelet", state: "running" };
  assert.ok(!assist.battleOptions(event).train);
});

test("Meng guard auto attacks require the server signal and a running cave task", () => {
  const { assist } = harness();
  const event = { event: true, assistTraining: true };
  assist.serverTask = { id: "quest:meng-cave", state: "running" };
  assert.equal(assist.battleOptions(event).train, true);
  for (const change of [{ watch: true }, { pvp: true }, { assistTraining: false }]) {
    assert.ok(!assist.battleOptions({ ...event, ...change }).train);
  }
  assist.serverTask.state = "paused";
  assert.ok(!assist.battleOptions(event).train);
  assist.serverTask = { id: "quest:cedar-bracelet", state: "running" };
  assert.ok(!assist.battleOptions(event).train);
});

test("Mine certificate confirms five ore and a separate purchase, retaining manual walks", t => {
  const row = { id: "quest:mine-certificate", title: "超特级矿证书", category: "任务", native: true,
    materials: ["超特级矿石 5 块"], materialIDs: [2471], goldBudget: 1000 };
  const walks = ["ore-shop", "ore-lower", "s2-cba73505bdcd", "ore-second", "ore-exchange"];
  const group = taskChoices([row, ...walks.map(id => ({ id, title: id, category: "任务", native: true }))]).find(g => g.title === row.title);
  assert.equal(group.target, row.id);
  assert.ok(walks.every(id => group.choices.has(id)));
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let remaining = 1;
  const prompts = withConfirm(t, () => remaining-- > 0);
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /5 块.*鉴定书/);
  assert.match(prompts[1], /采石权利书.*1000/);
  remaining = 3;
  assist.startNative(row);
  assist.startNative({ ...row, goldBudget: 0 });
  assert.deepEqual(sent.map(c => [c.confirmItems, c.goldLimit]), [[[2471], 1000], [[2471], 0]]);
  assert.equal(prompts.length, 5);
});

test("Mine rock auto attacks require the server signal and a running certificate task", () => {
  const { assist } = harness();
  const event = { event: true, assistTraining: true };
  assist.serverTask = { id: "quest:mine-certificate", state: "running" };
  assert.equal(assist.battleOptions(event).train, true);
  for (const change of [{ watch: true }, { pvp: true }, { assistTraining: false }]) {
    assert.ok(!assist.battleOptions({ ...event, ...change }).train);
  }
  assist.serverTask.state = "paused";
  assert.ok(!assist.battleOptions(event).train);
  assist.serverTask = { id: "quest:cedar-bracelet", state: "running" };
  assert.ok(!assist.battleOptions(event).train);
});

test("Cedar bracelet spends a permit only with separate consent", t => {
  const permit = { id: "quest:forestry-permit", title: "采伐许可证", category: "任务", native: true };
  const row = { id: "quest:cedar-bracelet", title: "加加伐木 · 换杉的手环", category: "任务", native: true,
    materialIDs: [2478,2468], materials: ["采伐许可证 1 张","良质的木材 14 份"] };
  const groups = taskChoices([permit,row]);
  const first = groups.find(g => g.title === "采伐许可证");
  assert.equal(first.target, permit.id);
  assert.equal(first.choices.has(row.id), false);
  const logging = groups.find(g => g.title === "加加伐木");
  assert.equal(logging.target, row.id);
  assert.equal(logging.choices.get(permit.id), "准备");
  const blocked = { ...row, reason: "未领证请先办理" };
  const unavailable = { ...permit, reason: "请先到乌鲁力村" };
  const rows = [blocked, unavailable];
  assert.ok(rows.every(e => catalogListed(e, false)));
  assert.deepEqual(relatedScriptChoices(row.id, rows).map(x => x.target), [permit.id]);
  const [next] = relatedScriptChoices(permit.id, rows);
  assert.equal(next.target, row.id);
  assert.match(next.label, /用掉许可证/);
  assert.deepEqual(relatedScriptChoices(row.id, [row]), []);
  assert.deepEqual(relatedScriptChoices(permit.id, [permit, { ...row, native: false }]), []);
  const { assist } = harness();
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /许可证 1 张.*木材 14 份.*手环.*20000.*英雄岛/);
  accept = true;
  assist.startNative(row);
  assert.equal(sent[0].id, row.id);
  assert.deepEqual(sent[0].confirmItems, [2478,2468]);
});

test("1.82 folder distinguishes the permit hand-in and native goals from walks", () => {
  const ids = ["quest:dream-trip", "quest:golden-antelope", "quest:meng-cave", "quest:mine-certificate", "quest:cedar-bracelet", "quest:dragon-spear", "quest:four-gems", "quest:rex-mine",
    "quest:garuna-bon", "quest:ranch-blue", "quest:sadon", "quest:jan-family", "quest:goaya-mail"];
  const rows = [...ids, "dragon-flute", "quest:compass-prize"].map(id =>
    ({ id, title: id, category: "任务", native: true, folder: "版本任务 › 1.82" }));
  for (const sample of [rows.slice(0,1), rows]) {
    const folder = taskChoices(sample).find(g => g.title === "1.82 任务");
    assert.doesNotMatch(folder.hint, /抵达后停下/);
    assert.equal(folder.target, "");
    for (const row of sample) {
      const expected = ids.includes(row.id) ? "目标" : row.id === "dragon-flute" ? "带路" : "单段";
      assert.equal(folder.choices.get(row.id), expected, row.id);
    }
  }
});

test("Only a successful fresh start retires the same cedar, gems or dragon checkpoint", () => {
  for (const id of ["quest:marju-approach", "quest:marju-mail", "quest:meng-cave", "quest:mine-certificate", "quest:cedar-bracelet", "quest:four-gems", "quest:dragon-spear", "quest:dragon-mail", "quest:dragon-robe"]) {
    const { assist } = harness();
    assist.reportTask({ id, state: "checkpoint", step: 1 });
    assist.reportTask({ id, state: "stopped", detail: "材料不足" });
    assert.equal(assist.checkpointOffer?.id, id);
    assist.reportTask({ id, state: "running" });
    assert.equal(assist.checkpointOffer, null);
  }
});

test("Hero Island keeps the permit and fishing pole tied to their respective stone", () => {
  const ids = ["hero-island-campaign", "hero-water-stone", "hero-wind-stone",
    "forestry-permit", "hero-kamei-pole", "cedar-bracelet"].map(key => "quest:" + key);
  const [campaign, water, wind, permit, pole, bracelet] = ids;
  const rows = ids.map(id => ({ id, native: true, reason: "缺少材料" }));
  const targets = (id, catalog = rows) => relatedScriptChoices(id, catalog).map(link => link.target);
  assert.ok(rows.every(row => catalogListed(row, false)));
  assert.deepEqual(targets(campaign), [permit, pole]);
  assert.deepEqual(targets(water), [permit, campaign]);
  assert.deepEqual(targets(wind), [pole, campaign]);
  assert.deepEqual(targets(permit), [water, bracelet, campaign]);
  assert.deepEqual(targets(pole), [wind, campaign]);
  assert.deepEqual(targets(bracelet), [permit]);
  assert.deepEqual(targets(permit, [rows[5], { id: water, native: false }]), [bracelet]);
  assert.match(relatedScriptChoices(permit, rows)[0].label, /留证.*涛之圣石/);
});

test("item searches rank declared sources before spending and buying without guessing IDs from prose", () => {
  const permit = { id: "quest:forestry-permit", native: true, category: "任务", title: "办证", reason: "尚未到村",
    products: [{ id: 2478, name: "采伐许可证" }] };
  const spend = { id: "quest:cedar-bracelet", native: true, category: "任务", title: "伐木", materialIDs: [2478, 2468],
    materials: ["采伐许可证"], products: [{ id: 2481, name: "杉的手环" }] };
  const buy = { id: "buy", title: "购买", fillItems: [2478] };
  const other = { id: "old", title: "地点", maps: ["2478"], produces: ["任务进度 #2478"], purpose: "报价 2478 石币" };
  const search = q => filterScriptCatalog([other, buy, spend, permit], q, "", true);
  assert.deepEqual(search("＃２４７８"), [permit, buy, spend]);
  assert.deepEqual(search("采伐许可证")[0], permit);
  assert.deepEqual(search("#2481 #2478"), [spend]);
  assert.deepEqual(search("#247"), []);
  // Name searches also include the task’s preparation step. An exact item ID does not.
  assert.deepEqual(search("杉的手环"), [spend, permit]);
  assert.deepEqual(search("#2481"), [spend]);
  assert.deepEqual(search("英雄岛 准备 #2478"), [permit]);
  assert.deepEqual(search("英雄岛 目标 #2478"), []);
  assert.deepEqual(spend.materialIDs, [2478, 2468]);
});

test("material links use exact output IDs without implying missing inventory or replacing curated links", () => {
  const water = { id: "quest:hero-water-stone", native: true, materialIDs: [2471, 2474], title: "涛之圣石" };
  const product = { id: 2474, name: "采石鉴定书" };
  const mine = { id: "quest:mine-certificate", native: true, title: "换证", products: [product], reason: "请先到萨村" };
  const rows = [water, { ...mine, id: "other", products: [{ ...product, id: 2473 }] },
    { ...mine, id: "old", reason: "尚未开放给真人" }, { ...mine, id: "manual", native: false },
    { ...mine, id: "legacy", products: undefined }, mine, mine, { ...mine, id: water.id }];
  const links = materialSourceChoices(water, rows);
  assert.deepEqual(links.map(x => x.target), [mine.id]);
  assert.match(links[0].label, /采石鉴定书.*#2474.*换证/);
  assert.doesNotMatch(links[0].label, /缺少|自动/);
  assert.deepEqual(materialSourceChoices(water, rows, links), []);
  assert.deepEqual(materialSourceChoices({ ...water, materialIDs: [2471] }, rows), []);
  assert.deepEqual(materialSourceChoices({ ...water, native: false }, rows), []);
  assert.deepEqual(water.materialIDs, [2471, 2474]);
});

test("visiting a material source and returning invalidates both kinds of pending route", () => {
  for (const kind of ["hub", "prepare"]) {
    const { assist } = harness();
    const goal = "quest:hero-water-stone", source = "quest:mine-certificate";
    assist.catalog = [goal, source].map(id => ({ id, native: true }));
    assist.catalogID = goal;
    assist.catalogSelect = { value: goal, options: assist.catalog.map(row => ({ value: row.id })) };
    assist.message = {};
    assist.describeCatalog = () => {};
    assist.page = "script";
    assist.beginPreparation(goal, "检查中", kind);
    const { checkSeq } = assist.preparingRoute;
    assist.selectCatalogScript(source);
    assist.selectCatalogScript(goal);
    assert.equal(assist.preparingRoute, null);
    assert.equal(assist.message.textContent, "");
    assist.reportPlan({ checkSeq, parts: [source, goal], preview: { id: "stale" } });
    assert.equal(assist.message.textContent, "");
  }
});

test("nested ingredient navigation returns through each goal and removes stale rows", () => {
  const { assist } = harness();
  const [a, b, c] = ["goal", "material", "ingredient"].map(id => ({ id, native: true }));
  assist.catalog = [a, b, c];
  assist.catalogID = a.id;
  assist.catalogSelect = { value: a.id, options: assist.catalog.map(row => ({ value: row.id })) };
  assist.describeCatalog = () => {};
  assist.visitSource(b.id);
  assist.visitSource(c.id);
  assert.equal(assist.sourceOrigin(), b);
  assist.visitSource(b.id);
  assert.equal(assist.sourceOrigin(), a);
  assist.visitSource(c.id);
  assist.catalog = [a, c];
  assert.equal(assist.sourceOrigin(), a);
  assist.visitSource(a.id);
  assert.equal(assist.sourceOrigin(), null);
  assist.visitSource(c.id);
  assist.selectCatalogScript("");
  assert.equal(assist.sourceOrigin(), null);
});

test("curated material buttons retain the return path and the permit spending warning", t => {
  const old = globalThis.document;
  globalThis.document = { createElement: tag => ({ tag, setAttribute() {} }) };
  t.after(() => { if (old === undefined) delete globalThis.document; else globalThis.document = old; });
  const catalog = [
    { id: "quest:cedar-bracelet", native: true, title: "杉的手环", materialIDs: [2478] },
    { id: "quest:forestry-permit", native: true, title: "办证", products: [{ id: 2478, name: "许可证" }] },
    { id: "quest:hero-island-campaign", native: true, title: "英雄岛连做" },
  ];
  const buttons = [];
  const assist = Object.assign(Object.create(FieldAssist.prototype), {
    catalog, catalogSelect: { options: catalog.map(row => ({ value: row.id })) },
    catalogDetails: { replaceChildren() { buttons.length = 0; }, append(node) { if (node.tag === "button") buttons.push(node); } },
    manualRoute: { setAttribute() {} }, setFirstPart() {}, render() {},
  });
  const click = pattern => {
    const matches = buttons.filter(button => pattern.test(button.textContent));
    assert.equal(matches.length, 1, String(pattern));
    matches[0].onclick();
  };
  assist.selectCatalogScript(catalog[0].id);
  click(/许可证/);
  click(/英雄岛连做/);
  click(/返回原目标.*许可证/);
  click(/返回原目标.*用掉许可证/);
  assert.equal(assist.catalogID, catalog[0].id);
  assert.equal(assist.sourcePath, null);
});

test("Goaya preparation links distinguish keeping a shell from paying one", () => {
  const mail = { id: "quest:goaya-mail", native: true, reason: "缺贝壳" };
  const pet = { id: "quest:goaya", native: true, materialIDs: [2414] };
  const rows = [mail, pet];
  assert.match(relatedScriptChoices(mail.id, rows)[0].label, /领宠会交出/);
  assert.match(relatedScriptChoices(pet.id, rows)[0].label, /不消耗/);
  assert.deepEqual(relatedScriptChoices(mail.id, [mail]), []);
  assert.deepEqual(filterScriptCatalog([{ ...mail, native: false }], "#2414", "", true), []);
});

test("catalog picker explains each searched item role without changing the order or selection", t => {
  const catalog = [
    { id: "quest:goaya-mail", native: true, title: "送信", category: "任务", materialIDs: [2425] },
    { id: "quest:goaya", native: true, title: "领宠", category: "任务", materialIDs: [2414] },
    { id: "quest:cedar-bracelet", native: true, title: "伐木", category: "任务", materialIDs: [2478, 2478], products: [{ id: 2481, name: "杉的手环" }] },
    { id: "quest:forestry-permit", native: true, title: "办证", category: "任务", reason: "请先到村", products: [{ id: 2478, name: "采伐许可证" }] },
    { id: "shop", native: true, title: "买材料", materialIDs: [2478], fillItems: [2478] },
    { id: "native-village-supply", native: true, title: "村内补给", materialIDs: [12093], materials: ["红萝卜"], goldBudget: 25 },
    { id: "quest:sot-C-9-buy-hotel", native: true, title: "萨岛环岛 SOT-C · 补购返程羽毛", goldBudget: 2000, products: [{ id: 13072, name: "霍特尔单人羽毛" }] },
    { id: "old", native: true, title: "地图2478", purpose: "2478 石币" },
  ];
  const old = globalThis.document;
  const options = [];
  globalThis.document = {
    createElement: () => ({ setAttribute(key, value) { this[key] = value; } }),
    createDocumentFragment: () => ({ append(node) { options.push(node); } })
  };
  t.after(() => { if (old === undefined) delete globalThis.document; else globalThis.document = old; });
  const { assist } = harness();
  Object.assign(assist, { catalog, taskOptions: [], taskPicker: { value: "" }, taskHint: {},
    showUnavailable: { checked: true }, catalogSelect: { replaceChildren() {} }, catalogCount: {},
    catalogCategory: { value: "" }, catalogFolder: { value: "" }, catalogSearch: {}, describeCatalog() {} });
  const render = query => {
    options.length = 0;
    assist.catalogSearch.value = query;
    assist.renderCatalog();
    assert.deepEqual(options.map(o => o.value), filterScriptCatalog(catalog, query, "", true).map(row => row.id));
    assert.equal(assist.catalogSelect.value, "");
    return Object.fromEntries(options.map(o => [o.value, o.textContent]));
  };
  const shells = render("#2414");
  assert.match(shells["quest:goaya-mail"], /^随身保留 #2414 · /);
  assert.match(shells["quest:goaya"], /^用料 #2414 · /);
  const labels = render("＃２４７８ #2478");
  assert.match(labels["quest:forestry-permit"], /^获得 #2478 · /);
  assert.match(labels["quest:cedar-bracelet"], /^用料 #2478 · /);
  assert.match(labels.shop, /^用料、补购 #2478 · /);
  assert.equal(labels.old, undefined);
  const purchases = render("#12093");
  assert.match(purchases["native-village-supply"], /^补购 #12093 · /);
  assert.match(render("#13072")["quest:sot-C-9-buy-hotel"], /^补购 #13072 · /);
  assert.match(render("#2481 #2478")["quest:cedar-bracelet"], /^获得 #2481 · 用料 #2478 · /);
  assert.doesNotMatch(render("2478").old, /#2478/);
  assert.doesNotMatch(render("")["quest:forestry-permit"], /#2478/);
  assist.catalogSearch.value = "#2478";
  assist.taskOptions = [{ title: "办证", choices: new Map([[catalog[1].id, "准备"]]) }];
  assist.taskPicker.value = "办证";
  options.length = 0;
  assist.renderCatalog();
  assert.equal(options.length, 1);
  assert.doesNotMatch(options[0].textContent, /#2478/);
});

test("SOT links are limited to native offers for the exact line and station", () => {
  const row = id => ({ id, native: true, title: id, category: "任务" });
  for (const suffix of ["C-9-buy-hotel", "C-9-buy-sa", "C-9-buy-katan", "D-1-buy", "D-4-buy",
    "D-6-buy", "D-7-buy", "D-10-buy", "D-12-buy", "D-12-buy-sa", "D-13-buy"]) {
    const order = row("quest:sot-" + suffix);
    const step = row(order.id.split("-buy")[0]);
    const rows = [step, order, row("quest:sot-C-9-hotel"), row(step.id + "-buy-old"),
      row(step.id === "quest:sot-D-1" ? "quest:sot-D-10-buy" : "quest:sot-D-1-buy")];
    assert.deepEqual(relatedScriptChoices(step.id, rows).map(link => link.target), [order.id]);
    assert.deepEqual(relatedScriptChoices(order.id, rows).map(link => link.target), [step.id]);
    assert.deepEqual(relatedScriptChoices(step.id, [step, { ...order, native: false }]), []);
    assert.deepEqual(relatedScriptChoices(order.id, [order, { ...step, reason: "尚未开放给真人" }]), []);
  }
});

test("withdrawn ticket offer leaves only a navigation button until its station disappears", t => {
  const old = globalThis.document;
  const picker = () => ({ value: "", replaceChildren() {}, append() {}, setAttribute() {} });
  globalThis.document = { createElement: tag => ({ ...picker(), tag }), createDocumentFragment: picker };
  t.after(() => { if (old === undefined) delete globalThis.document; else globalThis.document = old; });
  const { assist } = harness();
  const buttons = [], sent = [];
  const step = { id: "quest:sot-C-9", native: true, title: "第九站", category: "任务" };
  const buy = { ...step, id: step.id + "-buy-hotel", title: "补购", produces: ["霍特尔单人羽毛 × 1"], goldBudget: 2000 };
  const other = { ...step, id: "quest:sot-D-9" };
  Object.assign(assist, { catalogID: step.id, page: "script", panel: { hidden: false }, message: {},
    catalogSelect: { ...picker(), options: [step, buy, other].map(row => ({ value: row.id })) },
    taskPicker: picker(), taskHint: {}, catalogSearch: picker(), catalogCategory: picker(), catalogFolder: picker(),
    catalogCount: {}, showUnavailable: { checked: true }, manualRoute: picker(), render() {}, setFirstPart() {},
    catalogDetails: { replaceChildren() { buttons.length = 0; }, append(node) { if (node.tag === "button") buttons.push(node); } } });
  assist.host.controlTask = cmd => sent.push(cmd);
  listed(assist, [step, buy]);
  assert.match(buttons[0].textContent, /可选补购.*霍特尔/);
  buttons[0].onclick();
  assert.equal(assist.catalogID, buy.id);
  assert.equal(buttons.length, 1);
  assist.beginPreparation(buy.id, "检查中");
  const seq = assist.checkingTarget.checkSeq;
  listed(assist, [step]);
  assert.equal(assist.catalogID, null);
  assert.equal(assist.checkingTarget, null);
  assert.equal(buttons.length, 1);
  assert.match(buttons[0].textContent, /返回本站.*第九站/);
  const stale = buttons[0];
  assist.setCatalog([step, buy], [], seq);
  assert.equal(assist.catalogID, null);
  buttons[0].onclick();
  assert.equal(assist.catalogID, step.id);
  listed(assist, [step, buy]);
  assist.selectCatalogScript(buy.id);
  listed(assist, [step]);
  assert.equal(buttons.length, 1);
  listed(assist, [other]);
  assert.equal(buttons.length, 0);
  stale.onclick();
  assert.equal(assist.catalogID, null);
  assert.deepEqual(sent, []);
});

test("JOT uses the quoted ticket sequence and only asks for the shortfall", t => {
 const { assist } = harness();
 const sent = [];
 assist.host.controlTask = cmd => sent.push(cmd);
 const prompts = withConfirm(t, () => true);
 const row = {id:"quest:jot-a", title:"南岛环岛", native:true, materialIDs:[2552,13063,13043,13063,13063], materials:["任务石","单人羽毛","集体羽毛","单人羽毛","单人羽毛"], goldBudget:6000};
 assist.startNative(row);
 assert.match(prompts.at(-1), /最后备用.*6000/);
 assert.deepEqual(sent[0].confirmItems,row.materialIDs);
 assert.equal(sent[0].goldLimit,6000);
 assist.startNative({...row, goldBudget:0});
 assert.match(prompts.at(-1), /集体羽毛/);
 assert.equal(sent.at(-1).goldLimit,0);
});

test("Golden antelope confirms both Ford tickets and the Dana group ticket without a purchase", t => {
 const { assist } = harness();
 const sent = [];
 assist.host.controlTask = cmd => sent.push(cmd);
 const prompts = withConfirm(t, () => true);
 const row = {id:"quest:golden-antelope", title:"黄金羚羊", category:"任务", native:true, materialIDs:[13065,13047,2548,13045,2547], materials:["福村单人羽毛","达那集体羽毛","真实之眼","福村集体羽毛","心性之镜（原镜）"]};
 assert.match(taskChoices([row]).find(g=>g.title===row.title).hint,/同村集体羽毛/);
 assist.startNative(row);
 assert.match(prompts.at(-1), /福村单人羽毛.*达那集体羽毛.*福村集体羽毛/);
 assert.deepEqual(sent[0].confirmItems,row.materialIDs);
 assert.equal(sent[0].goldLimit,0);
});

test("shell exchange warns about repeat island trips before consent", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = false;
  const prompts = withConfirm(t, () => yes);
  const row = { id: "quest:shell-flower", native: true, materialIDs: [2414], materials: ["不可思议的贝壳"] };
  assert.equal(assist.startNative(row), null);
  assert.match(prompts.at(-1), /日美子.*不可思议的贝壳.*仙尼亚的花.*英雄岛.*哥亚山.*领取和交付回信.*贝壳/);
  assert.equal(sent.length, 0);
  yes = true;
  assist.startNative(row);
  assert.deepEqual(sent.at(-1).confirmItems, [2414]);
  assert.ok(!sent.at(-1).confirmTicket);
});

test("Haru's first assignment selects only the eligible north island catch", () => {
  const id = "capture:74", name = "鲁尼帖斯";
  const group = taskChoices([{ id, title: name, native: true, category: "抓宠" }]).find(g => g.title === "恐龙博士①");
  assert.equal(group.choices.get(id), "单段");
  assert.match(group.hint, /卡坦.*愿藏.*15–16.*核对/);
  const { assist } = harness();
  assist.serverTask = { id, state: "running" };
  for (const level of [15, 16]) {
    const wild = { wild: true, assistCapture: name, fighters: [
      fighter(15, name, 1, { level: 14 }), fighter(16, name, 1, { level, captureDenied: true }),
      fighter(17, name, 1, { level }), fighter(18, name, 1, { level: 17 }),
    ] };
    assist.battleStarted(wild, true);
    const options = assist.battleOptions(wild);
    assert.deepEqual([...options.capture.targets], [17]);
    const fighters = new Map([fighter(0, "人物"), fighter(5, "战宠"), wild.fighters[2]].map(f => [f.slot, f]));
    const result = round(options, mercy, { fighters });
    assert.equal(result.kind, "capture");
    assert.equal(result.target, 17);
  }
});

test("Haru hunt can keep the Katan feather without accepting a flight", t => {
  const { assist } = harness();
  const sent = [], answers = [false, false, false, true, true];
  assist.host.controlTask = cmd => sent.push(cmd);
  withConfirm(t, () => answers.shift());
  assist.serverTask = { id: "capture:74", state: "paused", ticket: "卡坦羽毛", routeHash: "one" };
  assist.toggleTaskPause();
  assert.equal(sent.length, 0);
  assist.toggleTaskPause();
  assist.toggleTaskPause();
  assert.deepEqual(sent, [{ action: "doctor-walk", routeHash: "one" }, { action: "resume", confirmTicket: true, routeHash: "one" }]);
});

test("ranch flight requires separate ticket consent", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  const answers = [true, false, true, true];
  withConfirm(t, () => answers.shift());
  const ranch = { id: "quest:ranch-blue", native: true, materialIDs: [2589, 13064], materials: ["调查证明书", "单人羽毛"], ticket: "前往卡鲁它那村的单人羽毛 1 根" };
  assist.startNative(ranch);
  assert.equal(sent.length, 0);
  assist.startNative(ranch);
  assert.equal(sent.length, 1);
  assert.equal(sent[0].confirmTicket, true);
  assert.deepEqual(sent[0].confirmItems, ranch.materialIDs);
});

test("Fooba keeps the father's reward separate from making the antidote", t => {
  const medicine = { id: "quest:fooba-antidote", category: "任务", native: true, title: "逃走的呼拔拔" };
  const father = { id: "quest:fooba-father", category: "任务", native: true, title: "送药给小孩的父亲", materialIDs: [2449] };
  assert.match(relatedScriptChoices("quest:cedar-bracelet", [medicine])[0].label, /两张乌鲁力/);
  assert.equal(relatedScriptChoices(medicine.id, [father])[0].target, father.id);
  assert.match(relatedScriptChoices(father.id, [medicine])[0].label, /已有麻痹解药.*只收一份/);
  assert.ok(taskChoices([medicine, father]).some(g => g.target === father.id));
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  assist.startNative(father);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /一份麻痹解药.*阿萨Lv3鸣子/);
  accept = true;
  assist.startNative(father);
  assert.deepEqual(sent[0].confirmItems, [2449]);
});

test("Dragon departure confirms the Uli feather before the exchange", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  const entry = { id: "quest:dragon-spear", title: "龙之枪", native: true, materialIDs: [2457, 2458, 2459, 2505, 13071], materials: ["疾速玉", "刚气玉", "钢格玉", "龙之魅笛", "乌鲁力单人羽毛"] };
  assist.startNative(entry);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /龙之枪.*消耗 1 张乌鲁力单人羽毛.*疾速玉.*刚气玉.*钢格玉.*龙之魅笛/);
  assert.equal(prompts.at(-1).split("羽毛").length, 2);
  accept = true;
  assist.startNative(entry);
  assert.deepEqual(sent.at(-1).confirmItems, entry.materialIDs);
  assist.startNative({ ...entry, materialIDs: entry.materialIDs.slice(0, 4), materials: entry.materials.slice(0, 4) });
  assert.doesNotMatch(prompts.at(-1), /羽毛/);
});

test("Dragon return has a separate Jaja ticket confirmation", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  const entry = { id: "quest:dragon-return", title: "龙洞领奖后返回加加村", category: "任务", native: true, materialIDs: [13063] };
  const group = taskChoices([entry]).find(g => g.title === "龙洞任务");
  assert.equal(group.choices.get(entry.id), "单段");
  assist.startNative(entry);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /1 张加加村单人羽毛.*不自动购票/);
  accept = true;
  assist.startNative(entry);
  assert.deepEqual(sent.at(-1).confirmItems, [13063]);
});

test("Haro stays selectable after the completed Dragon return disappears", t => {
  const { assist } = harness();
  const flight = { id: "quest:dragon-return", title: "返回加加村", native: true };
  const herb = { id: "quest:haro-herb", title: "塔姆塔姆的草药", native: true, ticket: "塔姆塔姆村单人羽毛",
    goldBudget: 2000, materialIDs: [2401, 13069], materials: ["香草", "羽毛"] };
  const checks = catalogChecks(t, assist, flight);
  const nodes = [], sent = [];
  Object.assign(assist, { show() {}, render() {}, setFirstPart() {}, manualRoute: { setAttribute() {} },
    catalogDetails: { replaceChildren() { nodes.length = 0; }, append(node) { nodes.push(node); } },
    renderCatalog() { this.describeCatalog(); } });
  assist.catalogSelect.options = [{ value: herb.id }];
  assist.host.controlTask = cmd => sent.push(cmd);
  assist.reportTask({ id: flight.id, state: "done", detail: "已返回加加村" });
  assert.equal(checks.length, 1);
  listed(assist, [herb]);
  assert.equal(assist.catalogID, null);
  const next = nodes.find(node => node.onclick && /塔姆塔姆.*步行/.test(node.textContent));
  assert.ok(next);
  next.onclick();
  assert.equal(assist.catalogID, herb.id);
  assert.equal(sent.length, 0);
  const prompts = withConfirm(t, text => !text.includes("2000"));
  assist.startNative(herb);
  assert.ok(prompts.some(text => text.includes("2000")));
  assert.equal(sent.length, 0);
});

test("Marju approach only pays for a missing Hottar return ticket after consent", t => {
  const row = { id: "quest:marju-approach", title: "卡坦步行到霍特尔 · 马祖送信备票", category: "任务", native: true, goldBudget: 2000 };
  const main = { ...row, id: "quest:marju-mail", title: "水田家送信", goldBudget: 0 };
  const group = taskChoices([main, row]).find(g => g.target === main.id);
  const leg = extra => taskChoices([main, { ...row, progress: "已到霍特尔", ...extra }]).find(g => g.target === main.id).hint;
  assert.match(leg({ progress: "萨顿已交件", reason: "先回记录点" }), /萨顿已交件.*先回记录点$/);
  assert.match(leg({}), /已到霍特尔.*2000.*再选水田家送信/);
  assert.doesNotMatch(leg({ goldBudget: 0 }), /卡坦|2000/);
  assert.match(group.hint, /单人、全体均可.*1 格.*2 格.*2000.*再选水田家送信/);
  assert.ok(group.choices.has(row.id));
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let allow = false;
  const prompts = withConfirm(t, () => allow);
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /霍特尔.*2000/);
  allow = true;
  assist.startNative(row);
  assist.startNative({ ...row, goldBudget: 0 });
  assert.deepEqual(sent.map(c => [c.confirmGold, c.goldLimit]), [[true, 2000], [false, 0]]);
  assert.equal(prompts.length, 2);
});

test("Marju mail can decline the optional Samugir ticket and still deliver", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let allow = false;
  const prompts = withConfirm(t, () => allow);
  const row = { id: "quest:marju-mail", title: "水田家送信", category: "任务", native: true, goldBudget: 2000 };
  assist.startNative(row);
  allow = true;
  assist.startNative(row);
  assist.startNative({ ...row, goldBudget: 0 });
  assert.deepEqual(sent.map(c => [c.confirmGold, c.goldLimit]), [[false, 0], [true, 2000], [false, 0]]);
  assert.equal(prompts.length, 2);
  assert.match(prompts[0], /萨村.*2000.*贝壳换花.*仍会送信/);
});

test("Samugir Meng departure confirms both flights per village and the replacement budget", t => {
  const row = { id: "quest:meng-cave", title: "梦德洞窟", category: "任务", native: true,
    materials: ["霍特尔单人羽毛", "卡坦单人羽毛", "卡坦单人羽毛", "卡坦保护石", "霍特尔单人羽毛", "霍特尔保护石", "萨姆吉尔单人羽毛"],
    materialIDs: [13072, 13070, 13070, 2420, 13072, 2419, 13061], goldBudget: 6000 };
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let allow = false;
  const prompts = withConfirm(t, text => !text.includes("6000") || allow);
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /霍特尔单人羽毛.*霍特尔单人羽毛.*萨姆吉尔单人羽毛/);
  assert.match(prompts[1], /萨村.*2000.*6000/);
  allow = true;
  assist.startNative(row);
  assert.deepEqual(sent[0].confirmItems, row.materialIDs);
  assert.equal(sent[0].goldLimit, 6000);
});

test("Yam approach confirms personal fare and exact replacement cost, and only trains on a signalled guard", t => {
  const row = { id: "quest:yam-trip", title: "去卡坦送斧", category: "任务", native: true,
    materials: ["卡坦单人羽毛"], materialIDs: [13070], goldBudget: 2000 };
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let buy = false;
  const prompts = withConfirm(t, text => !text.includes("石币") || buy);
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts[0], /卡坦单人羽毛/);
  assert.match(prompts[1], /2000.*取消将不启动/);
  buy = true;
  assist.startNative(row);
  assert.deepEqual(sent[0].confirmItems, [13070]);
  assert.equal(sent[0].goldLimit, 2000);
  assist.serverTask = { id: row.id, state: "running" };
  const event = { event: true, assistTraining: true };
  assert.equal(assist.battleOptions(event).train, true);
  for (const change of [{ watch: true }, { pvp: true }, { assistTraining: false }]) {
    assert.ok(!assist.battleOptions({ ...event, ...change }).train);
  }
});

test("Yam checkpoint asks again for the remaining fare without replaying the flight", t => {
  const { assist } = harness();
  const row = { id: "quest:yam-trip", title: "去卡坦送斧", category: "任务", native: true, goldBudget: 2000 };
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  assist.catalog = [row];
  assist.checkpointOffer = { id: row.id, title: row.title, step: 1 };
  let allow = false;
  const prompts = withConfirm(t, () => allow);
  assist.resumeCheckpoint(0);
  assert.equal(sent.length, 0);
  assert.equal(assist.checkpointOffer.id, row.id);
  allow = true;
  assist.resumeCheckpoint(0);
  assert.equal(prompts.length, 2);
  assert.equal(sent[0].action, "start");
  assert.equal(sent[0].goldLimit, 2000);
  assert.equal(sent[0].confirmItems?.length ?? 0, 0);
});

test("Marju checkpoint rejects a stale quote and starts once after fresh consent", t => {
  const { assist } = harness();
  const row = { id: "quest:marju-approach", title: "马祖备票", native: true, category: "任务", goldBudget: 2000 };
  const sent = [];
  let allow = false;
  const requests = catalogChecks(t, assist, row);
  assist.page = "general";
  assist.host.controlTask = cmd => sent.push(cmd);
  const prompts = withConfirm(t, () => allow);
  assist.catalog = [{ ...row, goldBudget: 0 }];
  assist.reportTask({ id: row.id, state: "checkpoint", step: 2 });
  assist.resumeCheckpoint(0);
  assist.resumeCheckpoint(1);
  assist.setCatalog([row], [], requests[0]);
  listed(assist, [row]);
  assert.equal(prompts.length, 0);
  assist.setCatalog([{ ...row, reason: "请先腾出空位" }], [], requests[1]);
  assert.match(assist.resumeError, /空位/);
  assist.resumeCheckpoint(2);
  assist.setCatalog([row], [], requests[2]);
  assert.equal(sent.length, 0);
  assert.equal(assist.checkpointOffer.id, row.id);
  allow = true;
  assist.resumeCheckpoint(3);
  assist.setCatalog([row], [], requests[3]);
  assist.setCatalog([row], [], requests[3]);
  assist.resumeCheckpoint(4);
  assert.equal(prompts.length, 2);
  assert.match(prompts[1], /霍特尔.*2000/);
  assert.equal(sent.length, 1);
  assert.equal(sent[0].action, "start");
  assert.equal(sent[0].goldLimit, 2000);
  assert.equal(sent[0].confirmGold, true);
  assist.reportTask({ id: row.id, state: "running" });
  assert.equal(assist.checkpointOffer, null);
});

test("Marju checkpoint preserves free delivery and never rebills an owned ticket", t => {
  const prompts = withConfirm(t, () => false);
  for (const id of ["quest:marju-mail", "quest:marju-approach"]) {
    const { assist } = harness();
    const checks = catalogChecks(t, assist, { id });
    const sent = [];
    assist.host.controlTask = cmd => sent.push(cmd);
    assist.reportTask({ id, state: "checkpoint", step: 2 });
    assist.resumeCheckpoint(0);
    assist.setCatalog([{ id, title: "马祖", native: true, category: "任务", goldBudget: id === "quest:marju-mail" ? 2000 : 0 }], [], checks[0]);
    assert.deepEqual(sent.map(c => [c.action, c.id, c.confirmGold, c.goldLimit]), [["start", id, false, 0]]);
  }
  assert.equal(prompts.length, 1);
  assert.match(prompts[0], /萨村.*仍会送信/);
});

test("discarding the Marju checkpoint invalidates its outstanding price request", t => {
  const { assist } = harness();
  const row = { id: "quest:marju-approach", native: true, goldBudget: 2000 };
  const requests = catalogChecks(t, assist, row);
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  const prompts = withConfirm(t, () => true);
  assist.reportTask({ id: row.id, state: "checkpoint" });
  assist.resumeCheckpoint(0);
  assist.discardCheckpoint();
  assist.setCatalog([row], [], requests[0]);
  assert.equal(prompts.length, 0);
  assert.deepEqual(sent, [{ action: "discard_checkpoint" }]);
});

test("personal Katan hint separates fish walks from the airline dragon exchange", () => {
  const rows = ["airline-fish-prepared", "s2-9e9e6aa16234", "airline-fish-kuo", "s2-a8e86cb82e2b-walk828", "s2-a56fc31e6126"].map(id => ({ id, native: true }));
  const hints = [{ group: "airline", script: rows[4].id, hint: "交付飞龙" }, { group: "katan-fish", hint: "第二批凭证2607" }];
  const groups = taskChoices(rows, hints);
  const fish = groups.find(g => g.handoff === "katan-fish");
  const airline = groups.find(g => g.handoff === "airline");
  assert.equal(fish.suggested, "");
  assert.equal(fish.choices.size, 4);
  const search = q => filterScriptCatalog(rows, q, "", true, "", groups).map(r => r.id);
  assert.deepEqual(new Set(search("卡坦捉鱼")), new Set(fish.choices.keys()));
  assert.deepEqual(search("金飞航空"), [rows[4].id]);
  assert.match(fish.hint, /第二批凭证2607.*2000/);
  assert.doesNotMatch(fish.hint, /交付飞龙/);
  assert.deepEqual([...airline.choices.keys()], [rows[4].id]);
  assert.equal(airline.suggested, rows[4].id);
  assert.doesNotMatch(airline.hint, /2607/);
  assert.ok(!taskChoices(rows.slice(-1), hints).some(g => g.handoff === "katan-fish"));
});

test("seal advice replaces the eight static segments and suggests only a listed route", () => {
  const ids = ["seal-ford-pool", "s2-4692bcf73b25", "s2-bb076ffd7c36-walk828", "s2-2854421f3e55", "seal-water", "seal-fire", "seal-wind", "s2-e40d2567176b"];
  const pick = (scripts, script, hint) => taskChoices(scripts.map(id => ({id, native:true})),
    [{group:"seal",script,hint}]).find(g => g.title === "封印之间");
  const water = pick(ids, "seal-water", "还缺2层水原石");
  assert.equal(water.suggested,"seal-water");
  assert.equal(water.hint,"还缺2层水原石");
  const stale = pick(ids.slice(0,4), "seal-water", "还缺2层水原石");
  assert.equal(stale.suggested,"");
  assert.match(stale.hint,/缺少建议路线/);
  const talk = pick(ids, "", "单人核对地震");
  assert.equal(talk.hint,"单人核对地震");
  assert.equal(talk.suggested,"");
});

test("sky advice waits for the ring and only locates listed exits", () => {
  const pick = (script, hint) => taskChoices([{id:"sky-after-1", native:true}],
    [{group:"sky",script,hint}]).find(g => g.title === "精灵王后传 · 天空岛");
  assert.equal(pick("", "先领地魔戒").suggested, "");
  assert.equal(pick("", "先领地魔戒").hint, "先领地魔戒");
  assert.equal(pick("sky-after-1", "去水之界").suggested, "sky-after-1");
  assert.match(pick("sky-after-2", "去火之界").hint, /缺少建议路线/);
});

test("shinzo progress waits for the second conversation and keeps helper routes separate", () => {
  const rows = ["shinzo-jade-return", "shinzo-walk-ford", "s2-14c74183f88b-p131"].map(id => ({id, native:true}));
  const pick = (script, hint) => taskChoices(rows, [{group:"shinzo", script, hint}]).find(g => g.handoff === "shinzo");
  assert.equal(pick("", "再和新藏对话").suggested, "");
  assert.equal(pick("", "再和新藏对话").hint, "再和新藏对话");
  assert.equal(pick("shinzo-walk-ford", "出洞").suggested, "shinzo-walk-ford");
  assert.match(pick("shinzo-grandmother", "领宠").hint, /缺少建议路线/);
});

test("same-map NPC exchanges refresh the visible quest once without starting an action", async () => {
  const main = readFileSync(join(modules, "main.js"), "utf8");
  for (const t of ["QuestLog", "Inventory", "Pets"]) {
    assert.ok(main.includes('c.on("' + t + '", (m) => { assist.questProgressChanged(m);'));
  }
  let requests = 0;
  const assist = Object.assign(Object.create(FieldAssist.prototype), {
    host: { requestCatalog: () => requests++ }, panel: {hidden:false}, page:"script",
    entered:true, requested:true, taskOptions:[{title:"找新藏", handoff:"shinzo"}], taskPicker:{value:"找新藏"}
  });
  const bag = {t:"Inventory", items:[{slot:8, id:19623, pile:1}]};
  assist.questProgressChanged(bag);
  assist.questProgressChanged({t:"QuestLog"});
  assist.questProgressChanged({t:"Pets", pets:[]});
  await new Promise(resolve => setTimeout(resolve, 300));
  assert.equal(requests, 1);
  assist.questProgressChanged(bag);
  assert.equal(assist.progressTimer, null);
  assist.questProgressChanged({t:"Inventory", items:[]});
  assert.ok(assist.progressTimer);
  assist.panel.hidden = true;
  await new Promise(resolve => setTimeout(resolve, 300));
  assert.equal(requests, 1);
  Object.assign(assist, {cancelPoint() {}, syncView() {}, toggle: {setAttribute() {}}});
  assist.togglePanel(true);
  await new Promise(resolve => setTimeout(resolve, 300));
  assert.equal(requests, 2);
});

test("MM Kel confirms only outstanding purchases and flight", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = false;
  const prompts = withConfirm(t, () => yes);
  const row = {id:"quest:mm-kel-stock", native:true, title:"柯尔克往返",
    purpose:"加加单人羽毛两根。", ticket:"萨村集体羽毛", goldBudget:13500};
  for (const order of [row, {...row, ticket:"", goldBudget:2000, purpose:"补萨村单人羽毛。"}, {...row, ticket:"", goldBudget:2000, purpose:"森林洞窟返程备票。"}, {...row, id:"quest:mm-blue-stock", ticket:"", goldBudget:2000, purpose:"奇喀喀备票。"}, {...row, id:"quest:mm-kel-medicine", ticket:"", goldBudget:600, purpose:"补药。"}]) {
    yes = false;
    const before = sent.length;
    assert.equal(assist.startNative(order), null);
    assert.equal(sent.length, before);
    yes = true;
    assist.startNative(order);
    assert.equal(sent.at(-1).goldLimit, order.goldBudget);
    assert.equal(sent.at(-1).confirmTicket, !!order.ticket);
    if (order.ticket) assert.match(prompts.at(-1), /加加.*13500.*单人使用萨村集体/);
    else assert.doesNotMatch(prompts.at(-1), /集体/);
  }
});

test("MM Kalu confirms the return, purchase and use together, then only use after relog", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = false;
  const prompts = withConfirm(t, () => yes);
  const row = {id:"quest:mm-kalu-transfer", title:"前往卡鲁它那", category:"宠物培养", native:true,
    purpose:"先回渔村记录点，购买集体羽毛并单人使用。", ticket:"卡鲁它那集体羽毛（13044）", goldBudget:7500};
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /回渔村.*单人使用.*7500.*使用羽毛/);
  yes = true;
  assist.startNative(row);
  assert.equal(sent[0].confirmTicket, true);
  assert.equal(sent[0].goldLimit, 7500);
  assist.startNative({...row,goldBudget:0});
  assert.match(prompts.at(-1), /13044/);
  assert.doesNotMatch(prompts.at(-1), /7500/);
  assert.equal(sent[1].confirmTicket, true);
  assert.ok(!sent[1].goldLimit);
});

test("MM Ford shopping shows the exact shortfall and cancellation sends nothing", t => {
  const { assist } = harness();
  const sent = [];
  assist.host.controlTask = cmd => sent.push(cmd);
  let yes = false;
  const prompts = withConfirm(t, () => yes);
  const row = {id:"quest:mm-ford-supply", materialIDs:[13065, ...Array(12).fill(1501)], title:"福村补给", category:"宠物培养", native:true,
    purpose:"福村单人羽毛 ×1，药 ×12。另留 1000 石币机票钱。", goldBudget:2900};
  assert.equal(assist.startNative(row), null);
  assert.equal(sent.length, 0);
  assert.match(prompts.at(-1), /单人羽毛 ×1.*药 ×12.*1000.*确认支付 2900/);
  yes = true;
  assist.startNative(row);
  assert.equal(sent[0].confirmGold, true);
  assert.equal(sent[0].goldLimit, 2900);
  assert.deepEqual(sent[0].confirmItems, row.materialIDs);
  assert.equal(prompts.length, 2);
});

test("MM journey offers only the live native step, including stops without a runnable route", () => {
  const rows = [{id:"mm-journey-kel-practice", native:true}, {id:"mm-journey-katan-camp", native:true}, {id:"mm-journey-poru-return", native:true}, {id:"quest:mm-ford-supply", native:true}, {id:"mm-socket-grandma", native:true, reason:"需回村", gaps:[{kind:"return_hub"}]}, {id:"old", native:true}, {id:"local"}];
  const pick = script => taskChoices(rows, [{group:"marefia", script, hint:"核对上限"}]).find(g => g.handoff === "marefia");
  assert.deepEqual([...pick(rows[0].id).choices.keys()], [rows[0].id]);
  assert.equal(pick("quest:mm-ford-supply").target,"quest:mm-ford-supply");
  assert.equal(pick("mm-journey-poru-return").target,"mm-journey-poru-return");
  assert.equal(pick("mm-journey-katan-camp").target,"mm-journey-katan-camp");
  assert.equal(pick("mm-socket-grandma").target, "mm-socket-grandma");
  assert.equal(pick("old").target, "old");
  assert.match(pick("local").hint, /缺少建议路线/);
  for (const id of ["", undefined, "local", "missing"]) {
    assert.equal(pick(id).choices.size, 0);
    assert.equal(pick(id).target, "");
  }
  assert.ok(!taskChoices(rows).some(g => g.handoff === "marefia"));
});

test("MM stone training is optional and exposes only the current native leg", () => {
  const rows = [{id:"mm-stone-earth", native:true}, {id:"local"}];
  const pick = script => taskChoices(rows, [{group:"marefia-stones", script, hint:"核对成长项链"}]).find(g => g.handoff === "marefia-stones");
  assert.equal(pick("").title, "MM · 满石培养");
  assert.deepEqual([...pick("mm-stone-earth").choices.keys()], ["mm-stone-earth"]);
  for (const id of ["", "local", "missing"]) {
    assert.equal(pick(id).target, "");
    assert.equal(pick(id).choices.size, 0);
    assert.match(pick(id).hint, /核对成长项链/);
  }
});

test("MM refreshes on fare payment and disband even if landing preceded disband", async () => {
  const main = readFileSync(join(modules, "main.js"), "utf8");
  assert.ok(main.includes('c.on("PartyResult", (m) => { if (m.ok) assist.questProgressChanged(m);'));
  const title = "MM · 按进度继续";
  let requests = 0;
  const assist = Object.assign(Object.create(FieldAssist.prototype), {
    host: { requestCatalog: () => requests++ }, panel: {hidden:false}, page:"script",
    taskOptions:[{title, handoff:"marefia"}], taskPicker:{value:title}
  });
  for (const message of [{t:"Inventory", gold:1500}, {t:"Inventory", gold:500}, {t:"PartyResult", request:0, ok:true}]) {
    assist.questProgressChanged(message);
    await new Promise(resolve => setTimeout(resolve, 300));
  }
  assert.equal(requests, 3);
});

test("Haru continues one native leg at a time and keeps manual exchanges unarmed", () => {
  const rows = ["capture:74", "capture:191", "s2-97af12c2955a", "doctor-haru-exit",
    "doctor-abu-10001", "doctor-abu-10005", "doctor-abu-10006"].map(id => ({id, native:true, title:id}));
  const pick = script => taskChoices(rows, [{group:"doctor", script, hint:"核对第2栏"}]).find(g => g.handoff === "doctor");
  for (const {id} of rows) {
    const g = pick(id);
    assert.equal(g.title, "恐龙博士 · 按进度继续");
    assert.deepEqual([...g.choices.keys()], [id]);
    assert.equal(g.target, id);
  }
  for (const script of ["", undefined, "missing"]) {
    assert.equal(pick(script).target, "");
    assert.equal(pick(script).choices.size, 0);
    assert.match(pick(script).hint, /第2栏/);
  }
  assert.ok(!taskChoices(rows).some(g => g.handoff === "doctor"));
});

test("north itineraries keep independent goals, opt-in detours and the original menu", () => {
  const rows = ["quest:marju-approach", "quest:mine-certificate", "quest:shell-flower",
    "katan-well-merchant", "capture:74", "s2-97af12c2955a"].map(id => ({id, title:id, native:true}));
  const menus = (six, ten, optional) => taskChoices(rows, [
    {group:"north-37",script:six,hint:"六连"},
    {group:"north-34",script:ten,hint:"十连"},
    {group:"north-34-optional",script:optional}
  ]);
  const groups = menus(rows[0].id, rows[2].id, rows[3].id);
  const short = groups.find(g => g.handoff === "north-37");
  const long = groups.find(g => g.handoff === "north-34");
  assert.equal(short.title, "北岛六连 · 按进度继续");
  assert.deepEqual([...short.choices.keys()], [rows[0].id]);
  assert.equal(long.target, rows[2].id);
  assert.equal(long.choices.get(rows[3].id), "可选带路");
  assert.ok(groups.some(g => g.title === "北岛小任务整合"));
  for (const g of menus("", "", "").filter(g => g.handoff?.startsWith("north-"))) {
    assert.equal(g.target, "");
    assert.equal(g.choices.size, 0);
  }
  assert.ok(!taskChoices(rows).some(g => g.handoff?.startsWith("north-")));
  rows.push({id:"quest:sot-D-1",native:true,title:"第一站",reason:"可选「第一站带路」。可选「补购返程羽毛」。"},
    {id:"sot-d0-to-d1",native:true,title:"萨岛环岛 SOT-D · 第一站带路"},
    {id:"sot-d1-to-d2",native:true,title:"第二站带路"},
    {id:"quest:sot-D-1-buy",native:true,title:"补购返程羽毛"});
  const station = menus("", "quest:sot-D-1", "").find(g => g.handoff === "north-34");
  assert.deepEqual([...station.choices.keys()], ["quest:sot-D-1", "sot-d0-to-d1"]);
  assert.equal(menus("", "missing", rows[3].id).find(g => g.handoff === "north-34").choices.size, 0);
  rows.push({id:"quest:sot-C-2",native:true,title:"第二站",reason:"可选「第一站出村到第二站」，无需羽毛。"},
    {id:"sot-c1-to-c2",native:true,title:"萨岛环岛 SOT-C · 第一站出村到第二站"});
  assert.deepEqual([...menus("", "quest:sot-C-2", "").find(g => g.handoff === "north-34").choices.keys()],
    ["quest:sot-C-2", "sot-c1-to-c2"]);
});

test("Giiru offers a separate exchange only beside the brothers departure", () => {
  const rows = ["quest:five-brothers","quest:compass-prize","quest:garuna-bon","quest:garuna-paru"].map(id=>({id,title:id,native:true}));
  const menu = (script, option) => taskChoices(rows, [{group:"giiru-39",script,hint:"提示"},
    {group:"giiru-39-optional",script:option}]).find(g=>g.handoff==="giiru-39");
  const g = menu(rows[0].id,rows[1].id);
  assert.equal(g.target, rows[0].id);
  assert.equal(g.choices.get(rows[1].id),"另选");
  assert.equal(menu(rows[2].id,rows[1].id).choices.size,1);
  assert.equal(menu(rows[2].id,rows[3].id).choices.size,2);
  assert.equal(menu("",rows[1].id).choices.size,0);
  assert.equal(menu(rows[0].id,"").choices.size,1);
});

function journeyPanel(t, defaultView, waitForPlayer = false) {
  class El {
    children = [];
    classList = { add() {}, remove() {}, toggle() {}, contains() { return false; } };
    dataset = {};
    style = {};
    constructor(tag) { this.tag = tag; this.value = ""; }
    get options() { return this.children; }
    setAttribute(k,v) { this[k] = v; }
    removeAttribute(k) { delete this[k]; }
    addEventListener() {}
    focus() {}
    append(...nodes) {
      for (const n of nodes) {
        if (n.parentNode) n.parentNode.children = n.parentNode.children.filter(child => child !== n);
        n.parentNode = this;
        this.children.push(...(n.tag === "fragment" ? n.children : [n]));
      }
    }
    appendChild(n) { this.append(n); return n; }
    replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
    get firstElementChild() { return this.children[0]; }
    get isConnected() { return this.tag === "stage" || !!this.parentNode?.isConnected; }
    get parentElement() { return this.parentNode; }
    show() { this.open = true; }
    showModal() { this.open = true; }
    close() { this.open = false; }
    remove() {
      if (this.parentNode) this.parentNode.children = this.parentNode.children.filter(n => n !== this);
      this.parentNode = null;
    }
    prepend(n) { n.remove(); this.children.unshift(n); n.parentNode = this; }
    contains(n) { return n === this || this.children.some(c => c.contains(n)); }
  }
  const before = globalThis.document;
  globalThis.document = {defaultView, createElement: tag => new El(tag), createDocumentFragment: () => new El("fragment")};
  t.after(() => { if (before === undefined) delete globalThis.document; else globalThis.document = before; });
  const requests = [], commands = [], prompts = withConfirm(t, () => true);
  const assist = new FieldAssist(new El("stage"), {waitForPlayer, requestCatalog: seq => requests.push(seq),
    controlTask: cmd => commands.push(cmd), state: () => ({}), takeMovement(){}, directions:[]});
  t.after(() => clearTimeout(assist.progressTimer));
  return { assist, requests, commands, prompts };
}

// #2731: a start or a continue shows that it waits until the server reports a
// task. The clock is ours, and sent and configs record every message.
const noReply = "未收到回执，请重登核对";
function replyWait(t) {
  const { assist: a, commands: sent } = journeyPanel(t);
  let clock = 1000;
  t.mock.method(performance, "now", () => clock);
  const quest = { id: "quest:haro-herb", title: "塔姆塔姆的草药" }, configs = [];
  Object.assign(a.host, { state: () => ({ field: { floor: 5 } }), configure: c => configs.push(c) });
  Object.assign(a, { entered: true, requested: true, key: "sa.assist.甲" });
  a.syncPolicy();
  a.reportPolicy({ recoveryPolicyId: a.policyId, applied: true });
  const offer = () => a.reportTask({ ...quest, state: "checkpoint", step: 7, detail: "停在第 7 步" });
  const look = () => [a.execution.textContent, a.summary.textContent];
  return { a, sent, configs, quest, offer, look,
    pass: ms => { clock += ms; },
    refresh: () => { a.tick(clock); return look(); },
    waiting: () => assert.ok(/^等待启动回执/.test(look()[0]) && look()[1].startsWith("等待回执 · " + quest.title), look().join("\n")),
    late: () => assert.ok(look()[0].startsWith(noReply) && look()[1].startsWith(`${noReply} · ${quest.title}`), look().join("\n")),
    quiet: () => assert.doesNotMatch(look().join("\n"), /回执/) };
}
const asking = {
  start: h => h.a.startNative({ ...h.quest, native: true }),
  fill: h => h.a.startNative({ ...h.quest, native: true, fillItems: [{ id: 1, count: 1 }], fillGold: 10 }, { items: [{ id: 1, count: 1 }], gold: 10, order: [] }),
  resume_checkpoint: h => { h.offer(); h.a.resumeButton.onclick(); },
};

for (const [action, ask] of Object.entries(asking)) {
  test(`2731: ${action} waits for a report, then says at 8 seconds that none came`, t => {
    const h = replyWait(t);
    ask(h);
    const task = h.a.serverTask;
    h.waiting();
    h.pass(7999); h.refresh(); h.waiting();
    h.pass(1); h.refresh(); h.late();
    h.pass(52000); h.refresh(); h.late();
    if (action === "resume_checkpoint") {
      assert.ok(h.look().every(text => text.includes("第 7 步")));
      assert.equal(h.a.resumeCheckpoint(0), null);
    }
    assert.deepEqual(h.sent.map(c => c.action), [action]);
    assert.equal(h.a.serverTask, task); // not replaced, failed or unlocked
    assert.equal(task.requested, action === "resume_checkpoint" ? undefined : true);
    h.a.reportTask({ ...h.quest, state: "running", detail: "采药中" });
    assert.match(h.look()[0], /^执行中/);
    h.pass(60000); h.refresh(); h.quiet();
    assert.equal(h.sent.length, 1);
  });

  test(`2731: ${action} with no refresh until after 8 seconds shows the notice only if still waiting`, t => {
    let h = replyWait(t);
    ask(h);
    h.pass(20000);
    h.waiting(); // nothing has redrawn yet
    h.a.render(); h.late(); // any redraw will do, not only the timed one
    h = replyWait(t);
    ask(h);
    h.pass(20000); h.refresh(); h.late();
    h = replyWait(t);
    const seen = [], show = h.a.render;
    ask(h);
    h.pass(20000);
    h.a.render = function() { show.call(this); seen.push(...h.look()); };
    h.a.reportTask({ ...h.quest, state: "running", detail: "采药中" }); // arrived before the first refresh
    h.refresh();
    assert.ok(seen.length);
    assert.doesNotMatch(seen.join("\n"), /回执/);
  });

  test(`2731: ${action} counts each request from its own click and leaves nothing behind`, t => {
    const h = replyWait(t);
    ask(h);
    h.pass(9000); h.refresh();
    h.a.reportTask({ ...h.quest, state: "stopped", detail: "请先准备羽毛" });
    assert.equal(h.a.serverTask, null);
    h.refresh(); h.quiet();
    ask(h);
    h.waiting();
    h.pass(7999); h.refresh(); h.waiting();
    h.a.leaveWorld();
    assert.equal(h.a.serverTask, null);
    h.pass(1); h.a.render(); h.quiet();
    assert.deepEqual(h.sent.map(c => c.action), [action, action]);
  });
}

test("2731: a refusal after the notice puts the saved step back, but never over a real task", t => {
  let h = replyWait(t);
  asking.resume_checkpoint(h);
  h.pass(9000); h.refresh();
  h.a.reportTask({ id: h.quest.id, state: "checkpoint", detail: "未继续" });
  assert.equal(h.a.serverTask, null);
  assert.deepEqual([h.a.checkpointOffer.step, h.a.checkpointOffer.title], [7, h.quest.title]);
  h.refresh(); h.quiet();
  assert.equal(h.sent.length, 1);

  h = replyWait(t);
  asking.resume_checkpoint(h);
  h.pass(9000); h.refresh();
  h.a.reportTask({ id: "quest:other", title: "别的任务", state: "paused", pauseKind: "user", detail: "已暂停" });
  h.a.reportTask({ id: h.quest.id, state: "checkpoint", detail: "未继续" });
  assert.equal(h.a.serverTask.id, "quest:other");
  assert.match(h.look()[0], /^暂停/);
  h.pass(9000); h.refresh(); h.quiet();
});

// The open panel hides the bar, so the panel itself has to carry the wait.
for (const [action, ask] of Object.entries(asking)) {
  test(`2731: an open panel shows the wait for ${action} once, on whichever page is up`, t => {
    const h = replyWait(t), a = h.a, line = text => stwFindNode(a.routeFields, "当前指令：" + text);
    a.togglePanel(true);
    a.selectPage("script");
    ask(h);
    const step = a.serverTask.detail;
    const shown = (script, wait) => {
      assert.ok(line(`${wait} · ${step}`), `${wait} · ${step}`);
      assert.equal(a.panelStatus.hidden, script); // a second copy would move the script page's buttons
      assert.equal(a.panelStatus.textContent, a.summary.textContent);
    };
    shown(true, "等待启动回执");
    a.selectPage("map"); shown(false, "等待启动回执");
    h.pass(8000); h.refresh(); shown(false, noReply);
    assert.ok(a.panelStatus.textContent.startsWith(noReply));
    a.selectPage("script"); shown(true, noReply);
    a.selectPage("general");
    a.singleColumn = { matches: true }; a.syncPaneTabs(); a.render(); shown(false, noReply); // one column: only 主控 is up
    a.selectPage("script"); shown(true, noReply);
    a.reportTask({ ...h.quest, state: "running", detail: "采药中" });
    assert.ok(line("采药中"));
    h.quiet();
    assert.equal(h.sent.length, 1);
  });
}

test("2731: turning the phone while waiting moves the notice to the page still in view", t => {
  const h = replyWait(t), a = h.a, stage = { dataset: {} };
  a.togglePanel(true);
  a.selectPage("script");
  asking.resume_checkpoint(h);
  a.selectPage("general"); // two columns: the script page stays on the left
  assert.equal(a.panelStatus.hidden, true);
  a.autoColumns = { matches: true };
  a.setColumnMode(stage, true, false);
  assert.equal(a.panelStatus.hidden, false);
  a.autoColumns = { matches: false };
  a.setColumnMode(stage, false, false);
  assert.equal(a.panelStatus.hidden, true);
  assert.equal(h.sent.length, 1);
});

// Held sideways, the bar is a column two characters wide.
test("2731: the sideways bar is tall enough for the whole notice and spends no width on a scrollbar", () => {
  const css = readFileSync(new URL("./assist.css", import.meta.url), "utf8");
  const rules = [...css.matchAll(/^  \.sa-assist-bar output \{(.*max-height.*)\}$/gm)];
  assert.equal(rules.length, 1);
  assert.ok(Number(rules[0][1].match(/max-height: ([\d.]+)em/)[1]) >= Math.ceil(noReply.length / 2) * 1.4);
  assert.match(rules[0][1], /scrollbar-width: none/);
});

// A report often changes how much text there is. scripts/assist-reply-hit.cjs
// presses the real buttons; this keeps the rules it depends on.
test("2731: text that comes and goes with a report never moves pause and stop", () => {
  const css = readFileSync(new URL("./assist.css", import.meta.url), "utf8");
  const rule = selector => {
    const found = css.split("\n").map(line => line.trim()).filter(line => line.startsWith(selector + " {"));
    assert.equal(found.length, 1, selector);
    return found[0];
  };
  assert.match(rule(".sa-assist > .sa-assist-bar"), /flex-flow: column nowrap; justify-content: flex-start/);
  assert.match(rule(".sa-assist-bar > output"), /order: 1;/);
  assert.match(rule(".sa-assist-bar > button"), /flex: none/);
  assert.match(rule(".sa-assist-panel > .sa-assist-actions > .sa-assist-checks"),
    /order: 1; flex: 1 0 100%; position: sticky; bottom: 0; flex-wrap: wrap-reverse/);
});

test("2731: the buttons that come and go stand after pause and stop", t => {
  const {assist:a}=journeyPanel(t);
  const row=[...a.panelStop.parentNode.children], at=b=>row.indexOf(b);
  assert.deepEqual([a.startButton,a.panelPause,a.panelStop,a.fillButton,a.sigButton].map(at),[0,1,2,3,4]);
});

// presentAssistCheckpoint ends an expired or misplaced checkpoint with these two
// texts, from a login read that does not wait for the player's clicks.
const dropped = ["已超过一天，需要时请从头开始", "但角色已不在原处，需要时请从头开始"];
const dropNotice = (id, title, why) => ({ id, title, state: "stopped", detail: `上次的脚本「${title}」停在第 7 步，${why}` });

for (const [action, ask] of Object.entries(asking).slice(0, 2)) {
  test(`2731: the login read dropping an old checkpoint does not answer a new ${action}`, t => {
    for (const why of dropped) for (const [id, title] of [["quest:old", "旧任务"], ["quest:haro-herb", "塔姆塔姆的草药"],
      ["native-village-supply", "村庄补给"], ["fishing-training-zone-478", "渔村练级"], ["quest:untitled", ""]]) {
      const h = replyWait(t), notice = dropNotice(id, title, why);
      let catalogs = 0;
      h.a.host.requestCatalog = () => { catalogs++; };
      h.a.page = "script"; h.a.render();
      assert.equal(h.a.startButton.hidden, false);
      ask(h);
      const task = h.a.serverTask, configs = h.configs.length, training = h.a.trainingID;
      const before = catalogs;
      const held = () => {
        assert.equal(h.a.serverTask, task, `${id} ${why}`);
        assert.equal(h.a.startButton.hidden, true); // still no second start
        assert.deepEqual([h.sent.map(c => c.action), h.configs.length, catalogs, h.a.trainingID], [[action], configs, before, training]);
      };
      h.pass(3000); h.a.reportTask(notice); h.waiting(); held();
      h.pass(4999); h.refresh(); h.waiting();
      h.pass(1); h.refresh(); h.late(); // counted from the click, not from the notice
      h.a.reportTask(notice); h.late(); held();
      h.pass(52000); h.refresh(); h.late(); held(); // the request itself was lost
      h.a.reportTask({ ...h.quest, state: "running", detail: "采药中" });
      assert.match(h.look()[0], /^执行中/);
      h.quiet();
      h.a.stopButton.onclick();
      assert.deepEqual(h.sent.map(c => c.action), [action, "stop"]);
      h.a.reportTask({ ...h.quest, state: "stopped", detail: "已停止，已完成的任务步骤会保留" });
      assert.equal(h.a.serverTask, null);
    }
  });

  test(`2731: every real answer still ends the wait for ${action}`, t => {
    for (const answer of [
      { id: "quest:haro-herb", title: "塔姆塔姆的草药", detail: "请先到塔姆塔姆村" },
      { id: "quest:haro-herb", detail: "没有这个脚本" },
      { id: "quest:haro-herb", pauseKind: "confirmation", detail: "请重新确认" },
      { id: "quest:haro-herb", pauseKind: "recovery_policy", detail: "请先重新应用设置" },
      { id: "native-village-supply", title: "村庄补给", detail: "请结束当前交互并回到可自由活动的地图" },
      { id: "quest:renamed", title: "另一个名字", detail: "石币不足" },
      { detail: "没有可以继续的脚本断点" },
      { id: "quest:haro-herb", title: "塔姆塔姆的草药", detail: "已停止，已完成的任务步骤会保留" },
    ]) for (const wait of [0, 9000]) for (const noticed of [false, true]) {
      const h = replyWait(t);
      ask(h);
      if (noticed) h.a.reportTask(dropNotice("quest:old", "旧任务", dropped[0]));
      h.pass(wait); h.refresh();
      h.a.reportTask({ ...answer, state: "stopped" });
      assert.equal(h.a.serverTask, null, answer.detail);
      h.a.page = "script"; h.a.render();
      assert.equal(h.a.startButton.hidden, false);
      assert.match(h.a.summary.textContent, new RegExp(answer.detail));
      h.quiet();
      assert.equal(h.sent.length, 1);
    }
  });
}

test("2731: a resupply that runs first replaces the wait, and an old checkpoint is still announced when idle", t => {
  const h = replyWait(t), supply = { id: "native-village-supply", title: "村庄补给" };
  h.a.reportTask(dropNotice("quest:old", "旧任务", dropped[0]));
  assert.match(h.a.summary.textContent, /^旧任务 · 上次的脚本「旧任务」停在第 7 步，已超过一天/);
  asking.fill(h);
  h.a.reportTask({ ...supply, state: "running", detail: "购买中" });
  assert.equal(h.a.serverTask.id, supply.id);
  h.quiet();
  h.a.reportTask({ ...supply, state: "stopped", detail: "石币不足" });
  assert.equal(h.a.serverTask, null);
});

test("2731: the server still opens a dropped checkpoint's notice the way the panel knows it", () => {
  const go = readFileSync(new URL("../../../internal/world/assist_checkpoint.go", import.meta.url), "utf8");
  assert.deepEqual([...go.matchAll(/stopped\(fmt\.Sprintf\("(.*?)", cp\.Title, cp\.Step\)\)/g)].map(m => m[1]),
    dropped.map(why => `上次的脚本「%s」停在第 %d 步，${why}`));
});

// The wait is only for display. A continued task's plan applies from the click
// and a fresh start's from the first report, so settings go out as before.
test("2731: waiting does not move when a bound STW plan reaches the server", t => {
  for (const bound of ["task", "map", ""]) for (const [action, ask] of Object.entries(asking)) {
    const h = replyWait(t);
    Object.assign(h.a.policy, { recovery: true, healHP: 60 });
    h.a.policy.stwPlans = [{ name: "方案", tasks: bound === "task" ? [h.quest.id] : [], maps: bound === "map" ? [{ id: h.quest.id, floor: 5 }] : [],
      rules: { ...h.a.policy.stw }, actions: {}, field: { healHP: 75, petHP: 75, rideHP: 75, stwMP: 75, keepMP: 75 } }];
    h.a.syncPolicy();
    h.a.reportPolicy({ recoveryPolicyId: h.a.policyId, applied: true });
    h.configs.length = 0;
    const steps = [], step = () => steps.push(h.configs.splice(0).map(c => c.healHP).join());
    h.a.stwTaskFloor = undefined; // the first task on this map
    ask(h); step();
    h.refresh(); step();
    h.pass(8000); h.refresh(); step();
    h.a.reportTask({ ...h.quest, state: "running", detail: "采药中" }); h.a.syncPolicy(); step();
    h.a.reportTask({ ...h.quest, state: "stopped", detail: "停" }); h.a.syncPolicy(); step();
    const want = !bound ? ["", "", "", "", ""] : action === "resume_checkpoint" ? ["", "75", "", "", "60"] : ["", "", "", "75", "60"];
    assert.deepEqual(steps, want, `${bound || "unbound"} ${action}`);
  }
});

test("Giiru rechecks the optional statue trade on submit and retires it after moving", t => {
  const { assist, requests, commands, prompts } = journeyPanel(t);
  const brothers = {id:"quest:five-brothers",native:true,title:"五兄弟之谜",category:"任务"};
  const prize = {id:"quest:compass-prize",native:true,title:"十楼石像兑奖",category:"任务",materialIDs:[2528,2529,2530,2531]};
  const rows = [brothers,prize], handoffs = [{group:"giiru-39",script:brothers.id,hint:"十楼"},
    {group:"giiru-39-optional",script:prize.id}];
  assist.panel.hidden = false;
  assist.selectPage("script");
  listed(assist, rows, handoffs);
  assist.taskPicker.value = "吉鲁岛五连 · 按进度继续";
  assist.taskPicker.onchange();
  assert.equal(assist.catalogID,brothers.id);
  const submit = () => {
    assist.catalogSelect.value = prize.id;
    assist.catalogSelect.onchange();
    assist.panel.onsubmit({preventDefault(){}});
    return requests.at(-1);
  };
  const first = submit();
  assert.ok(first > 0);
  assert.equal(commands.length,0);
  assist.setCatalog(rows,handoffs,first);
  assert.equal(commands[0].id,prize.id);
  assert.deepEqual(commands[0].confirmItems,prize.materialIDs);
  assist.serverTask = null;
  const second = submit();
  assert.ok(second > first);
  assist.setCatalog(rows,[handoffs[0]],second);
  assert.equal(assist.catalogID,brothers.id);
  assert.equal(commands.length,1);
  assert.equal(prompts.length,1);
});

test("South leaves the reward unselected and rechecks the chosen exchange before spending", t => {
  const { assist, requests, commands, prompts } = journeyPanel(t);
  const rows = ["spear","mail","robe"].map(name => ({id:"quest:dragon-"+name, native:true,
    title:"龙洞任务 "+name, category:"任务", materialIDs:[2457,2458,2459,2505]}));
  rows.push({id:"marlon-jan", native:true, title:"红虎带路",category:"任务"});
  const handoffs = [{group:"south-38",hint:"三选一"}, ...rows.map(r => ({group:"south-38-choice",script:r.id})),
    {group:"south-35",script:"quest:forestry-permit",hint:"八连"}];
  assist.panel.hidden = false;
  assist.selectPage("script");
  listed(assist, rows, handoffs);
  assist.taskPicker.value = "南岛七连 · 按进度继续";
  assist.taskPicker.onchange();
  assert.equal(assist.catalogID,null);
  const submit = () => {
    assist.catalogSelect.value = rows[2].id;
    assist.catalogSelect.onchange();
    assist.panel.onsubmit({preventDefault(){}});
    return requests.at(-1);
  };
  const stale = submit();
  assert.ok(stale>0);
  assist.setCatalog(rows,[handoffs[0]],stale);
  assert.equal(assist.catalogID,null);
  assert.equal(commands.length,0);
  listed(assist, rows,handoffs);
  const fresh = submit();
  assert.ok(fresh>stale);
  assist.setCatalog(rows,handoffs,fresh);
  assert.equal(commands.length,1);
  assert.equal(prompts.length,1);
  assert.equal(commands[0].id,rows[2].id);
  assert.deepEqual(commands[0].confirmItems,rows[2].materialIDs);
});

test("MM checkpoint requires a fresh order even at the same price", t => {
  let accept = false;
  const prompts = withConfirm(t, () => accept);
  for (const id of ["quest:mm-kel-stock", "quest:mm-ford-supply"]) {
    const { assist } = harness();
    const row = { id, title: "补给", purpose: "本次仅补返程票", native: true, goldBudget: 2000 };
    const requests = catalogChecks(t, assist, row);
    const sent = [];
    assist.host.controlTask = cmd => sent.push(cmd);
    assist.reportTask({ id, state: "checkpoint", step: 2 });
    accept = false;
    assist.resumeCheckpoint(0);
    assist.setCatalog([row], [], requests[0]);
    assert.equal(sent.length, 0);
    assert.equal(assist.checkpointOffer.id, id);
    accept = true;
    assist.resumeCheckpoint(1);
    assist.setCatalog([row], [], requests[0]);
    assert.equal(sent.length, 0);
    assist.setCatalog([row], [], requests[1]);
    assist.setCatalog([row], [], requests[1]);
    assert.deepEqual(sent.map(c => [c.action,c.id,c.confirmGold,c.goldLimit]), [["start",id,true,2000]]);
    assist.reportTask({ id, state: "running" });
    assert.equal(assist.checkpointOffer, null);
  }
  assert.equal(prompts.length, 4);
  for (const prompt of prompts) assert.match(prompt, /本次仅补返程票.*2000/);
});

for (const [id, name, low, high] of [["capture:224","邦恩吉",15,17], ["capture:223","加格",18,22],
  ["capture:221","克邦凯斯",15,17], ["capture:222","加克拉",18,22]]) {
test("Katan catch at destination " + name, () => {
  const group = taskChoices([{ id, native: true }, { id: "airline-fish-kuo", native: true }],
    [{ group: "katan-fish", hint: "凭证" }]).find(g => g.handoff === "katan-fish");
  assert.equal(group.choices.get(id), "单段");
  assert.doesNotMatch(group.hint, /航空委托/);
  const { assist } = harness();
  assist.serverTask = { id, state: "running" };
  for (const level of [low, high]) {
    const wild = { wild: true, assistCapture: name, fighters: [
      fighter(15, name, 1, { level: low - 1 }), fighter(16, name, 1, { level, captureDenied: true }),
      fighter(17, name, 1, { level }), fighter(18, name, 1, { level: high + 1 }),
    ] };
    assist.battleStarted(wild, true);
    const options = assist.battleOptions(wild);
    assert.deepEqual([...options.capture.targets], [17]);
    const fighters = new Map([fighter(0, "人物"), fighter(5, "战宠"), wild.fighters[2]].map(f => [f.slot, f]));
    const result = round(options, mercy, { fighters });
    assert.equal(result.kind, "capture");
    assert.equal(result.target, 17);
  }
});
}

test("Katan fish training is a separate player choice in the fish group", () => {
  for (const n of [221,222,223,224]) {
    const id = "quest:katan-train-" + n;
    const group = taskChoices([{ id, native: true }, { id: "airline-fish-kuo", native: true }],
      [{ group: "katan-fish", hint: "凭证" }]).find(g => g.handoff === "katan-fish");
    assert.equal(group.choices.get(id), "单段");
    assert.match(group.hint, /阿布一层.*战宠.*25 级.*交宠/);
  }
});

test("Katan walk ends before request or exchange", () => {
  const id = "quest:katan-contact";
  const group = taskChoices([{ id, native: true }, { id: "airline-fish-kuo", native: true }],
    [{ group: "katan-fish", hint: "格位" }]).find(g => g.handoff === "katan-fish");
  assert.equal(group.choices.get(id), "单段");
  assert.match(group.hint, /找卡坦.*愿藏.*自行对话/);
});

test("Katan land and ticket trips remain separate", () => {
  const ids = ["quest:katan-abu", "quest:katan-flight", "airline-fish-kuo"];
  const group = taskChoices(ids.map(id => ({ id, native: true })),
    [{ group: "katan-fish", hint: "卡坦" }]).find(g => g.handoff === "katan-fish");
  assert.equal(group.choices.get(ids[0]), "单段");
  assert.equal(group.choices.get(ids[1]), "单段");
  assert.match(group.hint, /步行.*2422.*确认.*羽毛/);
});

test("Katan walks precede capture, return and training", () => {
  for (const n of [223, 224, 222, 221]) {
    const ids = ["quest:katan-site-" + n, "capture:" + n, "quest:katan-abu", "quest:katan-train-" + n];
    const group = taskChoices([...ids, "airline-fish-kuo"].reverse().map(id => ({ id, native: true })),
      [{ group: "katan-fish", hint: "卡坦" }]).find(g => g.handoff === "katan-fish");
    assert.deepEqual([...group.choices.keys()].filter(id => ids.includes(id)), ids);
  }
});

test("airline offers formation only when supplied and never auto-starts it", () => {
  const id = "quest:airline-formation";
  const group = taskChoices([{ id, title: "金刚阵", category: "任务" }, { id: "s2-84e84d2df025" }],
    [{ group: "airline", script: id, hint: "金刚阵按落点接战" }]).find(g => g.title === "金飞航空");
  assert.equal(group.target, "");
  assert.equal(group.choices.get(id), "单段");
  assert.match(group.hint, /金刚阵按落点接战/);
});

test("salt errand keeps the merchant goal distinct from manual material walks", () => {
  const id = "quest:salt-merchant";
  const routes = ["s2-47b1ed0eca88", "s2-300170971948", "s2-300170971948-p27", "s2-e213c7485afe", "s2-1a1ca74050d3"];
  const groups = taskChoices([id, ...routes].map(id => ({ id, native: true, title: id, category: "任务", folder: "版本任务 › 3.0" })));
  const salt = groups.find(g => g.title === "盐矿委托");
  assert.equal(salt.target, id);
  assert.match(salt.hint, /哈罗/);
  assert.equal(groups.find(g => g.title === "3.0 任务").choices.get(id), "目标");
  for (const route of routes) assert.equal(salt.choices.get(route), "带路");
});

test("Kuga distinguishes the commission from the short Hans walk", () => {
  const id = "quest:kuga-journey", route = "s2-c05a159704b2";
  const groups = taskChoices([id, route].map(id => ({ id, native: true, title: id, category: "任务", folder: "版本任务 › 3.0" })));
  const group = groups.find(g => g.title === "古瓜委托");
  assert.equal(group.target, id);
  assert.match(group.hint, /不交宠/);
  assert.equal(group.choices.get(route), "带路");
});

test("Kuga shows the manual step after the assisted journey ends", () => {
  const reason = "带路已结束。找雅修购买尼斯特产，需 10 万石币。";
  const groups = taskChoices([{ id: "quest:kuga-journey", native: true, category: "任务", title: "古瓜", reason }]);
  assert.match(groups.find(g => g.title === "古瓜委托").hint, /10 万石币/);
});

test("水城水怪仅提供战后领宠单段，交宠由玩家决定", () => {
  const id = "quest:kraken-rescue";
  const group = taskChoices(["assa-06da460b2694", id].map(id => ({ id, native: true, category: "任务", title: id }))).find(g => g.title === "水城水怪");
  assert.equal(group.target, "");
  assert.equal(group.choices.get(id), "单段");
  assert.match(group.hint, /不可思议的贝壳/);
});

test("尼克斯城手环让玩家自行选奖励，不默认代选", () => {
  const ids = ["quest:love-power", "quest:love-heart"];
  const group = taskChoices(ids.map(id => ({ id, native: true, category: "任务", title: id }))).find(g => g.title === "尼克斯城手环");
  assert.equal(group.target, "");
  assert.equal(group.label, "尼克斯城手环（二选一）");
  assert.deepEqual([...group.choices.keys()], ids);
  assert.match(group.hint, /圣兽之鳞/);
});

test("顽皮公主按进度分段，保留原有带路，交付由玩家确认", () => {
  const phases = ["escort", "training", "kidd", "ring"].map(s => "quest:princess-" + s);
  const walk = "s2-01f33e83882b-p290";
  const group = taskChoices([...phases, walk].map(id => ({ id, native: true, category: "任务", title: id }))).find(g => g.title === "顽皮公主");
  assert.equal(group.target, "");
  for (const id of phases) assert.equal(group.choices.get(id), "单段");
  assert.equal(group.choices.get(walk), "带路");
  assert.match(group.hint, /所有符合条件/);
  assert.match(group.hint, /自行确认/);
});

test("the ride lock follows the server pet through a dismount and can be cancelled while waiting", t => {
  const { assist } = journeyPanel(t);
  const calls = [];
  assist.host.petState = (...args) => calls.push(args);
  const body = document.createElement("div");
  const pets = { ride: 1, battle: 0, pets: [tiger(0), tiger(1)] };
  function controls(battle = null) {
    assist.renderPlayer(body, {}, pets, {}, battle, () => "", p => p.name);
    const group = body.children.find(el => el["aria-label"] === "宠物");
    const rows = group.children.filter(el => el.class === "sa-assist-pet");
    return rows.flatMap(row => row.children.filter(el => el.textContent === "锁定").map(el => el.children[0]));
  }
  const [lock] = controls();
  assert.equal(lock.checked, false);
  lock.checked = true;
  lock.onchange();
  assert.deepEqual(calls, [[1, "lockRide"]]);
  assert.equal(lock.checked, false, "wait for the server acknowledgement");
  pets.pets[1].rideLocked = true;
  pets.battle = 1;
  assert.deepEqual(controls().map(el => el.checked), [true]);
  assert.equal(controls({})[0].disabled, true);
  pets.ride = -1;
  const [pending] = controls();
  assert.equal(pending.checked, true);
  pending.checked = false;
  pending.onchange();
  assert.deepEqual(calls, [[1, "lockRide"], [1, "unlockRide"]]);
  delete pets.pets[1].rideLocked;
  assert.deepEqual(controls(), []);
});

test("player catalogue keeps prerequisites visible and separates fragments and legacy scripts", t => {
  const { assist, commands } = journeyPanel(t);
  const rows = [
    { id: "assa-5cbf6511de10", title: "伊甸传送师", category: "交通", steps: ["waitmap 1"] },
    { id: "s2-92b97ba9c239", title: "渔村到卡坦", category: "交通", native: true, steps: ["到站后停止"] },
    { id: "s2-ba5c0d0b4863-1", title: "仅一段", category: "片段", native: true },
    { id: "resident-ford-grusis", title: "渔村飞福村", category: "抓宠", reason: "该脚本的启程道具流程暂只供居民使用" },
    { id: "assa-old", title: "旧任务", category: "任务", reason: "此脚本包含尚未开放给真人的任务或交互指令" },
    { id: "assa-dialog", title: "居民对话", category: "任务", reason: "真人面板暂不运行（未映射），居民可以运行" },
    { id: "assa-start", title: "天梯", category: "任务", reason: "请先到脚本的起始地图" },
    { id: "quest:adult-rite", title: "成年任务", category: "任务", native: true, reason: "等级还不足" },
  ];
  listed(assist, rows);
  const ids = () => assist.catalogSelect.options.map(o => o.value);
  assert.deepEqual(ids(), [rows[1].id, rows[0].id, rows[7].id, rows[6].id]);
  assert.equal(assist.catalogID, null, "wait for an explicit selection");
  assist.catalogSource.value = "ASSA";
  assist.catalogSource.onchange();
  assert.deepEqual(ids(), [rows[0].id, rows[6].id]);
  assist.catalogSearch.value = "旧任务";
  assist.catalogSearch.oninput();
  assert.deepEqual(ids(), ["assa-old"]);
  assist.catalogSearch.value = "ASSA-DIALOG";
  assist.catalogSearch.oninput();
  assert.deepEqual(ids(), ["assa-dialog"]);
  assist.catalogSearch.value = "";
  assist.catalogSearch.oninput();
  assert.ok(!ids().includes("assa-dialog"));
  assist.catalogSource.value = "";
  assist.catalogUse.value = "all";
  assist.catalogUse.onchange();
  assert.equal(ids().length, rows.length);
  assist.showUnavailable.checked = false;
  assist.showUnavailable.onchange();
  assert.equal(ids().length, 3);
  assert.deepEqual(commands, []);
});

test("task goal, chain, step, preparation and travel stay distinct without arming a hidden selection", t => {
  const { assist, commands } = journeyPanel(t);
  const rows = [
    ["quest:adult-rite", "成年任务", "目标"], ["quest:elemental-caves", "四大洞", "连做"],
    ["quest:genou-cave", "玄黄", "单段"], ["quest:forestry-permit", "伐木证", "准备"],
    ["s2-163beb2c0536-walk874", "福村出发", "带路"],
  ];
  listed(assist, rows.map(([id, title]) => ({ id, title, category: "任务", native: true })));
  for (const [id, , kind] of rows) {
    assist.catalogUse.value = kind;
    assist.catalogUse.onchange();
    const options = assist.catalogSelect.options;
    assert.ok(options.some(o => o.value === id && o.textContent.includes(kind)));
    if (kind === "连做") {
      assert.equal(assist.catalogID, null);
      assert.match(options[0].textContent, /四大精灵洞窟/);
    }
  }
  assist.catalogSource.value = "ASSA";
  assist.catalogSource.onchange();
  assert.equal(assist.catalogSelect.options.length, 0);
  assert.ok(assist.selectCatalogScript("quest:adult-rite"));
  assert.equal(assist.catalogSelect.value, "quest:adult-rite");
  assist.taskPicker.value = "四大精灵洞窟";
  assist.taskPicker.onchange();
  assert.deepEqual(assist.catalogSelect.options.map(o => o.value), ["quest:elemental-caves", "quest:genou-cave"]);
  assert.equal(assist.catalogSelect.value, "quest:elemental-caves");
  assert.deepEqual(commands, []);
});

test("MM 35 and 40 prefer the Kinzo crossing while old legs and ordinary transport remain addressable", t => {
  const { assist, commands } = journeyPanel(t);
  const folder = "玛蕾菲雅 › 带MM看风景脚本";
  const trips = [
    [35, "拉多拉回廊", "s2-55fcabfba6d3", "s2-e61e5ff2e4b8-w2134"],
    [40, "乌鲁力", "s2-c51875862d9a", "s2-b6523c8aa9d5-w1615"],
  ];
  const rows = trips.flatMap(([level, place, north, road]) => {
    const mm = { native: true, category: "宠物培养", folder, reason: "请先到路线入口（地图 3000）" };
    return [
      { ...mm, id: north, title: "MM · " + level + "级 · 到关口" },
      { ...mm, id: "mm-kinzo-" + level + "-jaja", title: "MM · " + level + "级（加加村经近藏桥到" + place + "）" },
      { ...mm, id: "mm-kinzo-" + level, title: "MM · " + level + "级（近藏桥南到" + place + "） · 到景点", reason: "请先到路线入口（地图 200）" },
      { native: true, category: "交通", folder: "8.0无毛交通 › 南岛", id: road, title: "近藏桥南到" + place },
    ];
  });
  const ids = () => assist.catalogSelect.options.map(o => o.value);
  listed(assist, rows);
  assert.deepEqual(ids().sort(), [1,3,5,7].map(i => rows[i].id).sort());
  assist.catalogSource.value = "STW";
  assist.catalogSource.onchange();
  assert.deepEqual(ids().sort(), [0,3,4,7].map(i => rows[i].id).sort());
  assist.taskPicker.value = "MM · 带MM看风景脚本";
  assist.taskPicker.onchange();
  assert.deepEqual(ids(), [rows[1].id, rows[5].id]);
  for (const option of assist.catalogSelect.options) assert.match(option.textContent, /近藏默认手动挑战，胜后点继续，也可开启守桥接管/);
  assist.catalogUse.value = "单段";
  assist.catalogUse.onchange();
  assert.deepEqual(ids().sort(), [0,2,4,6].map(i => rows[i].id).sort());
  assist.catalogUse.value = "";
  assist.catalogSearch.value = rows[0].id;
  assist.catalogSearch.oninput();
  assert.deepEqual(ids(), [rows[0].id]);
  assist.selectCatalogScript(rows[0].id);
  assist.catalogSearch.value = "";
  assist.catalogSearch.oninput();
  assert.equal(assist.catalogSelect.value, rows[0].id);
  assist.serverTask = { id: rows[6].id, state: "paused" };
  listed(assist, rows);
  assert.equal(assist.catalogSelect.value, rows[0].id);
  assert.ok(ids().includes(rows[6].id));
  assert.equal(assist.serverTask.state, "paused");
  assert.deepEqual(commands, []);
});

test("MM keeps a ready south-bank continuation and never folds by title or a missing crossing", t => {
  const { assist } = journeyPanel(t);
  const mm = { category: "宠物培养", folder: "玛蕾菲雅 › 带MM看风景脚本", native: true };
  const rows = [
    { ...mm, id: "mm-kinzo-35-jaja", title: "MM · 35级", reason: "请先到路线入口（地图 3000）" },
    { ...mm, id: "mm-kinzo-35", title: "到景点" },
    { ...mm, id: "s2-c51875862d9a", title: "到关口" },
    { ...mm, id: "mm-kinzo-40", title: "到景点" },
    { ...mm, id: "other", title: "到关口" },
  ];
  listed(assist, rows);
  assert.equal(assist.catalogSelect.options.length, rows.length);
  assert.equal(assist.catalogID, null);
  assist.selectCatalogScript("mm-kinzo-35");
  listed(assist, [{ ...rows[0], reason: "" }, ...rows.slice(1)]);
  assert.equal(assist.catalogSelect.value, "mm-kinzo-35");
});

test("MM gate-only routes remain when the extension needs the adult rite, level or a different start", t => {
  const { assist, commands } = journeyPanel(t);
  const rows = ["s2-dbbdab93d932", "mm-katan-15", "s2-182c05b12c2c", "mm-blue-45", "mm-katan-from-camp-15"]
    .map(id => ({ id, title: id, native: true, category: "宠物培养", folder: "玛蕾菲雅 › 带MM看风景脚本" }));
  const ids = () => assist.catalogSelect.options.map(o => o.value);
  listed(assist, rows);
  assert.deepEqual(ids(), ["mm-katan-15", "mm-blue-45", "mm-katan-from-camp-15"]);
  assert.match(assist.catalogSelect.options[0].textContent, /愿藏默认手动挑战/);
  assert.doesNotMatch(assist.catalogSelect.options[1].textContent, /挑战/);
  assist.catalogSource.value = "STW";
  assist.catalogSource.onchange();
  assert.deepEqual(ids(), ["s2-dbbdab93d932", "s2-182c05b12c2c"]);
  assist.catalogSource.value = "";
  assist.catalogSource.onchange();
  for (const reason of ["建议 65 级后使用", "请先完成成人礼"]) {
    listed(assist, rows.map(r => r.id === "mm-blue-45" ? { ...r, reason, startAnyway: true } :
      r.id === "mm-katan-15" ? { ...r, reason: "请先到路线入口（地图 1000）" } : r));
    assert.equal(ids().length, rows.length);
  }
  assert.deepEqual(commands, []);
});

function guardPanel(t, view) {
  const panel = journeyPanel(t, view);
  const { assist } = panel;
  const { state } = harness();
  document.hasFocus = () => true;
  assist.host.state = () => state;
  const connection = {};
  assist.host.guardConnection = () => connection;
  assist.hud.hidden = false;
  const id = "mm-kinzo-35-jaja";
  const pause = { id, state: "paused", pauseKind: "user", detail: "请手动挑战近藏", guardToken: "bridge-1" };
  assist.reportTask({ id, state: "running" });
  return { ...panel, state, id, pause };
}

test("bridge countdown needs prior consent and a server offer for the current task", t => {
  const { assist, commands, pause, id } = guardPanel(t);
  assert.ok(!assist.guardEnabled.checked);
  assist.reportTask(pause);
  assert.equal(assist.guardBar.hidden, true);
  assist.guardEnabled.checked = true;
  assist.reportTask(pause);
  assert.equal(assist.guardBar.hidden, true);
  for (const override of [
    { guardToken: "" }, { guardToken: 1 }, { id: "other" }, { pauseKind: "confirm_rebirth" },
    { resume: "满足条件后自动继续" }, { ticket: "卡坦村羽毛" }, { fillGold: 1 }, { fillItems: [1] },
  ]) {
    assist.reportTask({ id, state: "running" });
    assist.reportTask({ ...pause, guardToken: "bridge-2", ...override });
    assert.equal(assist.guardBar.hidden, true);
  }
  assert.deepEqual(commands, []);
});

test("one full foreground countdown sends one guard command, never a generic continue or ticket approval", t => {
  const { assist, commands, pause, id, prompts } = guardPanel(t);
  assist.guardEnabled.checked = true;
  assist.reportTask(pause);
  assert.equal(assist.guardBar.hidden, false);
  assert.match(assist.guardTime.textContent, /30 秒后自动挑战近藏/);
  const start = assist.guard.last;
  assert.equal(assist.guard.due, start + 30000);
  for (let second = 1; second <= 29; second++) {
    assist.tickGuard(start + 1000 * second);
    assist.reportTask(pause);
    assert.equal(assist.guard.due, start + 30000);
  }
  assist.tickGuard(start + 29999);
  assert.match(assist.guardTime.textContent, /^1 秒/);
  assert.deepEqual(commands, []);
  assist.tickGuard(start + 30000);
  assist.reportTask(pause);
  assert.equal(assist.guardBar.hidden, true);
  assist.tickGuard(start + 31000);
  assert.deepEqual(commands, [{ action: "guard", id, guardToken: pause.guardToken }]);
  assert.deepEqual(prompts, []);
});

test("manual takeover, focus loss, blocked input or a frozen frame revoke a bridge once", t => {
  const { assist, commands, pause, state, id } = guardPanel(t);
  assist.guardEnabled.checked = true;
  // A native modal opened en route would obscure the entire countdown.
  assist.settings.open = true;
  assist.reportTask(pause);
  assert.equal(assist.guardBar.hidden, true);
  assert.deepEqual(commands.splice(0), [{ action: "guard-cancel", id, guardToken: pause.guardToken }]);
  assist.settings.open = false;
  let token = 0;
  for (const stop of [
    () => assist.guardCancel.onclick(), () => assist.floorEntered(),
    () => { document.hidden = true; }, () => { document.hasFocus = () => false; },
    () => { state.manual = true; }, () => { state.blocked = true; }, () => { state.battle = {}; },
    () => { state.field.target = [4, 5]; }, () => assist.tickGuard(assist.guard.due),
  ]) {
    const offer = { ...pause, guardToken: String(++token), detail: "愿藏在场" };
    assist.reportTask({ id, state: "running" });
    assist.reportTask(offer);
    assert.match(assist.guardTime.textContent, /愿藏/);
    const start = assist.guard.last;
    stop();
    assist.tickGuard(start + 1000);
    document.hidden = state.manual = state.blocked = false;
    document.hasFocus = () => true;
    state.battle = state.field.target = null;
    assist.reportTask(offer);
    assert.equal(assist.guardBar.hidden, true);
    assert.deepEqual(commands.splice(0), [{ action: "guard-cancel", id, guardToken: offer.guardToken }]);
  }
});

test("stopping, disconnecting or changing tasks cannot send a late guard command", t => {
  const { assist, commands, pause, id } = guardPanel(t);
  assist.guardEnabled.checked = true;
  assist.reportTask(pause);
  assist.stopButton.onclick();
  assert.deepEqual(commands.splice(0).map(c => c.action), ["guard-cancel", "stop"]);
  assist.reportTask({ id, state: "running" });
  assist.reportTask({ ...pause, guardToken: "bridge-2" });
  assist.reportTask({ id, state: "done" });
  assert.equal(assist.guardBar.hidden, true);
  assist.reportTask({ id, state: "running" });
  assist.reportTask({ ...pause, guardToken: "bridge-3" });
  assist.host.guardConnection = () => null;
  assist.tickGuard(assist.guard.last + 1000);
  assert.equal(assist.guardBar.hidden, true);
  assist.character("another");
  assert.equal(assist.guardEnabled.checked, false);
  assert.deepEqual(commands, []);
});

test("only the server-marked bridge battle switches to smart play and ignores travel escape", () => {
  const { assist } = harness();
  assist.policy.autoFlee = true;
  assist.serverTask = { state: "paused" };
  const battle = { event: true, assistGuard: true, assistEscape: true, assistTravel: true, wild: true };
  const opted = assist.battleOptions(battle);
  assert.equal(opted.train, true);
  assert.equal(opted.flee, false);
  assert.notEqual(round(opted, attack, { noEscape: true }, { escape: true }).kind, "escape");
  for (const override of [{ watch: true }, { pvp: true }, { event: false }, { assistGuard: false }]) {
    assert.ok(!assist.battleOptions({ ...battle, ...override }).train);
  }
  assist.serverTask = null;
  assert.equal(assist.battleOptions({ wild: true }).flee, true);
});

test("pressing manual blocks expiry even if release never becomes a click", t => {
  const events = {};
  const { assist, commands, pause, id } = guardPanel(t, {
    addEventListener: (type, listener) => { events[type] = listener; },
  });
  assist.guardEnabled.checked = true;
  const target = assist.guardCancel;
  for (const action of ["click", "outside", "pointercancel", "middle", "right"]) {
    assist.reportTask({ id, state: "running" });
    assist.reportTask({ ...pause, guardToken: action });
    const due = assist.guard.due;
    const button = action === "middle" ? 1 : action === "right" ? 2 : 0;
    events.pointerdown({ target, button });
    if (!button) {
      assert.equal(assist.guardBar.hidden, false);
      assist.guard.last = due - 10;
      assist.tickGuard(due);
      assert.deepEqual(commands, []);
      if (action === "pointercancel") events.pointercancel({ target });
      else events.pointerup({ target: action === "outside" ? assist.hud : target });
      if (action === "click") {
        assert.equal(assist.guardBar.hidden, false);
        target.onclick();
      }
    }
    assert.equal(assist.guardBar.hidden, true);
    assert.deepEqual(commands.splice(0), [{ action: "guard-cancel", id, guardToken: action }]);
  }
});

test("training, adulthood and MM links only inspect available scripts", () => {
  const catalog = ["quest:adult-rite", "fishing-training-trio-140", "native-character-rebirth", "shinzo-grandfather"].map(id => ({ id, native: true }));
  const links = i => relatedScriptChoices(catalog[i].id, catalog);
  assert.equal(links(1)[0].target, catalog[0].id);
  assert.match(links(1)[0].label, /15 格/);
  assert.equal(links(2)[0].target, catalog[3].id);
  assert.match(links(2)[0].label, /1 级/);
  assert.ok(relatedScriptChoices("quest:elemental-caves", [...catalog, { id: "quest:elemental-caves", native: true }]).some(link => link.target === "shinzo-grandfather"));
  catalog[3].reason = "尚未开放给真人";
  assert.deepEqual(links(2), []);
  assert.deepEqual(relatedScriptChoices(catalog[1].id, catalog.slice(1)), []);
});

test("MM goals are distinct from travel and never authorize the character chain", () => {
  const entries = ["quest:mm-claim", "quest:mm-raise-79", "quest:mm-full-79", "quest:mm-scenery", "quest:mm-feed", "quest:mm-collect-earth", "quest:mm-bless-battle"]
    .map(id => ({ id, folder: "玛蕾菲雅 › 专训", native: true }));
  const rows = [...entries, { id: "native-character-rebirth", native: true }];
  const goals = taskChoices(rows).find(g => g.title === "MM · 专训");
  assert.deepEqual([...goals.choices.keys()], entries.map(e => e.id));
  assert.deepEqual([...new Set(goals.choices.values())], ["目标"]);
  assert.match(goals.hint, /本人确认/);
  assert.equal(relatedScriptChoices("native-character-rebirth", rows)[0].target, "quest:mm-bless-battle");
});

test("MM consumption prompts require an explicit answer for this specific offer", t => {
  const { assist } = harness();
  const commands = [];
  assist.host.controlTask = command => commands.push(command);
  const id = "quest:mm-full-79";
  const detail = "确认镶嵌地灵石？";
  const old = globalThis.confirm;
  t.after(() => { globalThis.confirm = old; });
  globalThis.confirm = prompt => {
    assert.ok(prompt.startsWith(detail));
    assert.match(prompt, /保持暂停.*继续.*停止/);
    return false;
  };
  assist.serverTask = { state: "paused", pauseKind: "confirm_mm", id, detail, routeHash: "one" };
  assist.toggleTaskPause();
  assert.deepEqual(commands, [{ action: "mm-decline", id, routeHash: "one" }]);
  assist.serverTask = { state: "paused", pauseKind: "user", id, detail: "可自行操作" };
  assist.toggleTaskPause();
  assert.deepEqual(commands[1], { action: "resume" });
  globalThis.confirm = prompt => prompt.startsWith(detail);
  assist.serverTask = { state: "paused", pauseKind: "confirm_mm", id, detail };
  assist.serverTask.routeHash = "";
  assist.toggleTaskPause();
  assist.serverTask.routeHash = "two";
  assist.toggleTaskPause();
  assert.deepEqual(commands.slice(2), [{ action: "mm-confirm", id, routeHash: "two" }]);
});

test("MM standalone scenery and feeding stay visible under MM and pet care", () => {
  const rows = [
    { id: "quest:mm-scenery", title: "MM · 自动看风景", reason: "请先练到上限" },
    { id: "quest:mm-feed", title: "MM · 自动镶嵌与智能喂养" },
  ].map(entry => ({ ...entry, category: "任务", folder: "玛蕾菲雅 › 专训", native: true }));
  for (const group of ["MM", "养宠", "任务"]) {
    assert.deepEqual(filterScriptCatalog(rows, "自动看风景", group, false, "专训"), rows.slice(0, 1));
    assert.deepEqual(filterScriptCatalog(rows, "智能喂养", group, false, "专训"), rows.slice(1));
  }
  const hint = taskChoices(rows).find(g => g.title === "MM · 专训").hint;
  assert.match(hint, /只解当前上限/);
  assert.match(hint, /已有材料、逐次确认/);
});

test("STW battle controls share one preference and sync without writes", async () => {
  const { mountStwBattle } = await import(pathToFileURL(join(modules, "assist.js")));
  const previous = globalThis.document;
  const inputs = [];
  globalThis.document = { createElement(tag) {
    const node = { setAttribute() {}, append() {} };
    if (tag === "input") inputs.push(node);
    return node;
  }};
  try {
    let mode = "auto";
    const writes = [];
    const sync = mountStwBattle({ append() {} }, {
      getBattleMode: () => mode,
      setBattleMode: value => { mode = value; writes.push(value); },
    });
    const state = () => inputs.map(box => box.checked);
    assert.deepEqual(state(), [true, false]);
    inputs[1].checked = true;
    inputs[1].onchange();
    assert.deepEqual(state(), [false, true]);
    inputs[1].checked = false;
    inputs[1].onchange();
    assert.deepEqual(state(), [false, false]);
    mode = "quick";
    sync();
    assert.deepEqual(state(), [false, true]);
    inputs[0].checked = true;
    inputs[0].onchange();
    assert.deepEqual(state(), [true, false]);
    assert.deepEqual(writes, ["quick", "manual", "auto"]);
  } finally {
    if (previous === undefined) delete globalThis.document;
    else globalThis.document = previous;
  }
});

test("STW quick history waits for playback, keeps one receipt per fight and clears on switch", () => {
  const { assist } = harness();
  assist.battleStarted({}, true);
  assist.combat.pending.push({ roster: new Map(), turn: 1, action: { text: "最后一击" } });
  const result = { seq: 1, result: "win", exp: 0, pets: [{ name: "小灰", exp: 7 }] };
  assist.reportBattleEnd(result);
  assist.tickBattleLog(100);
  assert.deepEqual(assist.quickHistory, [], "still showing the last hit");
  assist.tickBattleLog(150);
  assist.reportBattleEnd(result);
  assist.tickBattleLog(160);
  assert.deepEqual(assist.quickHistory, [{ seq: 1, summary: "人物经验 +0 · 胜利", pets: "小灰 +7" }]);
  assist.policy.combatLog = false;
  for (let seq = 1; seq <= 21; seq++) {
    assist.battleStarted({}, true);
    assist.reportBattleEnd({ seq, result: "win", exp: seq });
    if (seq === 1) {
      assist.tickBattleLog(200);
      assert.equal(assist.quickHistory.length, 1, "repeated sequence");
    }
  }
  assist.battleStarted({}, false); // no frame between the final quick fight and a normal one
  assist.reportBattleEnd({ seq: 22, result: "win", exp: 99 });
  assist.battleStarted({}, true);
  assist.reportBattleEnd(null);
  assist.tickBattleLog(500);
  assert.deepEqual(assist.quickHistory.map(row => row.seq), Array.from({ length: 20 }, (_, n) => 21 - n));
  assist.character("乙");
  assert.deepEqual(assist.quickHistory, []);
});

test("STW two panes keep their editors, inactive scripts cannot start and chat stays a draft", t => {
  const { assist: a, commands, requests } = journeyPanel(t);
  const writes = [], chat = [];
  let ready = true, flags = false;
  Object.assign(a.host, {
    getStwOptions: () => ({ chatReady: true, flagsReady: ready, party: flags }),
    setStwOption: (key, checked) => { writes.push([key, checked]); ready = false; return true; },
    fillChatDraft: text => { chat.push(text); return ""; },
  });
  a.togglePanel(true);
  const page = id => a.pages.get(id);
  a.selectPage("script");
  a.routeText.value = "wait 2";
  a.selectPage("secondary");
  assert.equal(page("script").section.hidden, true);
  assert.equal(page("general").section.hidden, false);
  assert.equal(a.startButton.hidden, true);
  a.panel.onsubmit({ preventDefault() {} });
  assert.deepEqual(commands, []);
  a.selectPage("talk");
  assert.equal(page("secondary").section.hidden, true);
  a.chatDraft.value = "请稍候";
  a.selectPage("general");
  a.togglePanel(false);
  a.togglePanel(true);
  assert.equal(a.chatDraft.value, "请稍候");
  assert.equal(a.routeText.value, "wait 2");
  const find = node => node["data-stw"] === "189-1454" || node.dataset.stw === "189-1454" ? node
    : node.children.map(find).find(Boolean);
  const party = find(page("general").section);
  party.checked = true;
  party.onchange();
  assert.equal(party.disabled, true);
  assert.equal(party.checked, false, "wait for server acceptance");
  ready = flags = true;
  a.syncView();
  assert.equal(party.checked, true);
  assert.deepEqual(writes, [["party", true]]);
  assert.deepEqual(chat, []);
  assert.equal(requests.length, 1);
  a.character("乙");
  assert.equal(a.chatDraft.value, "");
});

test("STW minimized portrait moves the same quick log below the game through rotation and settlement", t => {
  const portrait = { matches: true, addEventListener(type, fn) {
    assert.equal(type, "change");
    this.rotate = fn;
  } };
  const { assist: a, commands } = journeyPanel(t, {
    addEventListener() {},
    matchMedia: query => query === "(orientation: portrait)" ? portrait : { matches: false },
  });
  const log = a.battleLog, stage = a.hud.parentNode;
  assert.equal(log.parentNode, a.hud);
  a.policy.combatLog = true;
  a.battleStarted({}, true);
  a.combat.pending.push({ roster: new Map(), turn: 2, action: { text: "最后一击" } });
  a.togglePanel(true);
  assert.equal(log.parentNode, stage);
  a.togglePanel(false);
  assert.equal(log.parentNode, a.hud);
  portrait.matches = false;
  portrait.rotate();
  assert.equal(log.parentNode, stage);
  assert.ok(!a.hud.children.includes(log));
  portrait.matches = true;
  portrait.rotate();
  assert.equal(log.parentNode, a.hud);
  assert.ok(!stage.children.includes(log));
  assert.equal(a.battleLog, log);
  a.visible(false, false);
  assert.equal(a.hud.hidden, true);
  a.visible(true, false);
  assert.equal(a.hud.hidden, false);
  assert.equal(log.parentNode, a.hud);
  assert.equal(a.quickReplaying(), true);
  const now = performance.now();
  a.tickBattleLog(now);
  assert.equal(a.battleLogDetail.textContent, "最后一击");
  a.reportBattleEnd({ seq: 1, result: "win", exp: 8 });
  a.tickBattleLog(now + 300);
  assert.equal(a.battleLogTitle.textContent, "战斗结算");
  assert.deepEqual(a.quickHistory.map(row => row.seq), [1]);
  a.tickBattleLog(now + 6000);
  assert.equal(log.hidden, true);
  assert.deepEqual(commands, []);
});

test("STW left pane refreshes without reactivating a script after focus moves right", t => {
  const narrow = { matches: false };
  const { assist: a, requests, commands, prompts } = journeyPanel(t, {
    addEventListener() {},
    matchMedia(query) {
      if (query === "(orientation: portrait)") return { matches: false, addEventListener() {} };
      assert.equal(query, "(max-width: 359px), (orientation: landscape) and (max-width: 1169px) and (max-aspect-ratio: 97/50)");
      return narrow;
    },
  });
  a.togglePanel(true);
  a.selectPage("script");
  a.beginPreparation("quest:test", "检查中");
  a.selectPage("general");
  assert.equal(a.checkingTarget, null);
  a.floorEntered();
  assert.deepEqual(requests, [-1, -2]);
  assert.equal(a.page, "general");
  assert.equal(a.startButton.hidden, true);
  narrow.matches = true;
  a.floorEntered();
  assert.equal(requests.length, 2);
  narrow.matches = false;
  a.togglePanel(false);
  a.floorEntered();
  assert.equal(requests.length, 2);
  a.togglePanel(true);
  let draws = 0;
  a.renderDetails = () => draws++;
  a.selectPage("player");
  a.selectPage("general");
  draws = 0;
  a.stopDrops("已停止");
  assert.equal(draws, 1);
  a.selectPage("talk");
  a.redraw();
  assert.equal(draws, 1);
  assert.deepEqual(commands, []);
  assert.deepEqual(prompts, []);
});

test("STW bookmarks stay with the character and recheck floor, control and path before walking", t => {
  const { assist: a, prompts } = journeyPanel(t);
  const before = globalThis.localStorage;
  const saved = new Map();
  globalThis.localStorage = { getItem: key => saved.get(key), setItem: (key, v) => saved.set(key, v) };
  t.after(() => { if (before === undefined) delete globalThis.localStorage; else globalThis.localStorage = before; });
  const field = { floor: 10, self: {x: 1, y: 2}, plainWalkable: () => true, findPath: () => [0] };
  const state = { field };
  a.host.state = () => state;
  a.host.directions = [[1, 0]];
  a.character("甲");
  a.bookmarkTitle.value = "集合地点";
  a.bookmarkSave.onclick();
  const id = a.bookmarks[0].id;
  a.character("乙");
  assert.deepEqual(a.bookmarks, []);
  a.character("甲");
  assert.equal(a.bookmarks[0].id, id);
  a.bookmarkList.value = id;
  field.self.x = 0;
  field.floor = 12;
  a.goBookmark.onclick();
  assert.equal(field.target, undefined);
  field.floor = 10;
  state.battle = {};
  a.goBookmark.onclick();
  assert.equal(field.target, undefined);
  a.deleteBookmark.onclick();
  assert.deepEqual(prompts, []);
  assert.equal(a.bookmarks[0].id, id);
  a.syncStwTools();
  assert.equal(a.deleteBookmark.disabled, true);
  state.battle = null;
  a.syncStwTools();
  assert.equal(a.deleteBookmark.disabled, false);
  field.self.x = 3;
  a.goBookmark.onclick();
  assert.equal(field.target, undefined);
  field.self.x = 0;
  a.goBookmark.onclick();
  assert.deepEqual(field.target, [1, 2]);
  a.bookmarkSave.onclick();
  a.bookmarkList.value = id;
  a.deleteBookmark.onclick();
  assert.equal(a.bookmarks.length, 1);
  assert.notEqual(a.bookmarks[0].id, id);
});

test("STW combat page follows the reported mount, never a replacement in its old slot", t => {
  const { assist: a } = journeyPanel(t);
  const states = [];
  const p = { name: "骑宠", slot: 0, level: 10, hp: 10, maxHp: 20 };
  const pets = { ride: 0, battle: -1, pets: [p] };
  Object.assign(a.host, { details: () => ({ pets }), petState: (...args) => states.push(args) });
  a.selectPage("report");
  const lock = a.reportRide;
  lock.checked = true;
  lock.onchange();
  assert.equal(lock.checked, false);
  assert.deepEqual(states, [[0, "lockRide"]]);
  p.rideLocked = true;
  pets.ride = -1;
  a.syncQuickReport();
  assert.equal(lock.checked, true);
  assert.match(a.reportStats[2].textContent, /骑宠/);
  lock.checked = false;
  lock.onchange();
  assert.deepEqual(states.at(-1), [0, "unlockRide"]);
  pets.pets[0] = { ...p, name:"替补" };
  lock.checked = false;
  lock.onchange();
  assert.equal(states.length, 2);
});

test("STW coordinate entry checks both axes and never goes to an old mark on partial input", t => {
  const { assist: a } = journeyPanel(t);
  const field = { floor: 1, self: {x: 0, y: 0}, plainWalkable: () => true, findPath: () => [0, 1] };
  a.host.state = () => ({ field });
  a.host.directions = [[1, 0], [0, 1]];
  a.bookmarkCoords[0].value = "1";
  a.goBookmark.onclick();
  assert.equal(field.target, undefined);
  a.bookmarkCoords[1].value = "1";
  a.goBookmark.onclick();
  assert.deepEqual(field.target, [1, 1]);
});

test("STW catalog keeps task and guide entries without exposing or overwriting the route editor", t => {
  const { assist: a } = journeyPanel(t);
  a.togglePanel(true);
  a.selectPage("script");
  const route = "walkpos 3 4\nend";
  a.profile.route = route;
  a.profile.points = ["kept"];
  const rows = [{ id: "quest:check", title: "现成任务", native: true, category: "任务" },
    { id: "walk", title: "带路", steps: ["walkpos 2 3", "end"], category: "带路" }];
  listed(a, rows);
  assert.equal(a.selectCatalogScript(rows[0].id), true);
  assert.equal(a.selectCatalogScript(rows[1].id), true);
  assert.equal(a.appendPoint, undefined);
  for (const entry of [a.manualRoute, a.routeEditor]) assert.equal(entry.hidden, true);
  assert.equal(a.routeText.disabled, true);
  a.selectCatalogScript("");
  const runs = [];
  a.start = (...args) => runs.push(args);
  a.panel.onsubmit({ preventDefault() {} });
  assert.deepEqual(runs, []);
  assert.equal(a.profile.route, route);
  assert.deepEqual(a.profile.points, ["kept"]);
  a.selectCatalogScript("walk");
  a.panel.onsubmit({ preventDefault() {} });
  assert.equal(runs.length, 1);
  assert.deepEqual(runs[0].slice(1), ["route", rows[1].steps.join("\n"), "walk"]);
});

test("STW #130 immediately saves one action at a time, rejects stale skills and resolves both rounds on either side", t => {
  const { assist: a } = journeyPanel(t);
  const auto = { kind: "auto", name: "", target: "auto", label: "智能判断" };
  const spell = { kind: "magic", name: "守护", target: "self", label: "守护" };
  const skill = { kind: "skill", name: "护卫", target: "owner", label: "护卫" };
  let saved = { ...settings, first: auto, then: auto, petFirst: auto, petThen: auto };
  let writes = 0, available = true;
  Object.assign(a.host, {
    loadTactics: () => { throw Error("editing must not re-read the old AI record"); },
    actionChoices: pet => pet ? (available ? [auto, skill] : [auto]) : [auto, spell],
    actionTargets: (c, pet) => c.kind === "auto" ? [["auto", "自动"]] :
      pet ? [["owner", "主人"], ["self", "自己"]] : [["self", "自己"], ["pet", "宠物"]],
  });
  a.settings.open = true;
  a.settings.close = () => { a.settings.open = false; };
  a.tactics = a.policy.stwActions = structuredClone(saved);
  a.savePolicy = () => { writes++; saved = structuredClone(a.policy.stwActions); };
  for (const id of ["detail", "player", "pet", "supplies", "display"]) {
    assert.equal(a.settingsPages.has(id), false);
    assert.ok(!a.settingsMore.options.some(o => o.value === id));
  }
  const controls = (id, key) => {
    const page = a.settingsPages.get("stw").section;
    const find = node => node["data-action"] === key ? node : node.children.map(find).find(Boolean);
    const group = find(page);
    assert.ok(group, id + " action missing from #130");
    const [, action, target, note] = group.children;
    assert.equal(group.children.length, 4, "no inline #151 buttons");
    return { action: action.children[0], target: target.children[0], skill: target.children[1], note };
  };
  const change = (input,value) => {
    input.value = value;
    input.onchange();
  };
  a.selectSettingsPage("stw");
  const first = controls("player","first");
  assert.equal(writes,0);
  change(first.action,"1");
  assert.deepEqual(saved.first,{kind:"magic", name:spell.name, target:"self"});
  assert.equal(saved.then.kind,"auto");
  change(first.target,"pet");
  assert.equal(saved.first.target,"pet");
  change(controls("player","then").action,"1");
  assert.equal(writes,3);
  a.selectSettingsPage("petswap");
  change(first.target,"self");
  assert.equal(saved.first.target,"pet","hidden page cannot write");
  a.selectSettingsPage("stw");
  const stale = controls("pet","petFirst");
  available = false;
  change(stale.action,"1");
  assert.equal(writes,3);
  assert.match(stale.note.textContent,/未保存/);
  assert.equal(stale.action.value,"0");
  available = true;
  a.selectSettingsPage("stw");
  change(controls("pet","petFirst").action,"1");
  const regular = controls("pet","petThen");
  change(regular.action,"1");
  change(regular.target,"self");
  assert.equal(writes,6);
  a.tactics = structuredClone(a.policy.stwActions);
  a.selectSettingsPage("stw");
  assert.equal(controls("player", "first").target.value, "pet");
  assert.equal(controls("player", "then").target.value, "self");
  const inv = [{ slot: 2, magic: spell.name, magicField: 0, magicMp: 5, magicTarget: 1 }];
  const guard = { id: 8, name: skill.name, field: 0, slot: 4, target: 1 };
  for (const me of [1, 11]) {
    const fighters = new Map([fighter(me, "人物"), fighter(me + 5, "战宠"), fighter(me < 10 ? 15 : 5, "敌人")]
      .map(f => [f.slot, f]));
    for (const first of [true, false]) {
      const cmd = round(null, guard, { me, fighters, first, inv }, saved);
      assert.deepEqual([cmd.kind, cmd.item, cmd.target], ["magic", 2, first ? me + 5 : me]);
      assert.deepEqual(cmd.pet, [4, first ? me : me + 5]);
    }
  }
  const r = a.policy.stw;
  Object.assign(r, { firstProfession:"火焰", thenProfession:"#escape" });
  a.selectSettingsPage("stw");
  const special = controls("player","first");
  assert.equal(special.action.value, "profession");
  assert.equal(special.skill.value, "火焰");
  assert.equal(special.target.hidden, true);
  const later = controls("player","then");
  assert.equal(later.action.value, "escape");
  assert.equal(writes, 6, "opening an old plan does not modify it");
  change(special.skill,"  守护术  ");
  assert.equal(r.firstProfession,"守护术");
  change(special.action,"1");
  assert.equal(r.firstProfession,"");
  assert.equal(r.thenProfession,"#escape");
  assert.equal(special.target.hidden,false);
  assert.equal(saved.first.name,spell.name);
  change(later.action,"0");
  assert.equal(r.thenProfession,"");
  assert.equal(saved.then.kind,"auto");
  assert.equal(writes,9);
  change(later.action,"escape");
  assert.equal(r.thenProfession,"#escape");
  assert.equal(saved.petFirst.name,skill.name);
  const old = controls("player", "first");
  a.character("另一人物");
  change(old.target,"self");
  assert.equal(writes,10);
});

test("legacy fallback notices report skipped actions without delaying settlement", t => {
  const { assist: a } = journeyPanel(t);
  const inv = [{ slot: 2, magic: "守护", magicField: 0, magicMp: 5, magicTarget: 1 }];
  const fighters = new Map([fighter(0, "人物"), fighter(5, "战宠", 0, { gone: true }), fighter(15, "敌人")].map(f => [f.slot, f]));
  const ctx = { inv, fighters, pet: null };
  const cmd = round(null, attack, ctx, { first: { kind: "magic", name: "守护", target: "pet" } });
  const fallback = round(null, attack, ctx);
  assert.deepEqual([cmd.kind, cmd.target, cmd.item], [fallback.kind, fallback.target, fallback.item]);
  assert.deepEqual(cmd.tacticFallback, ["人物指定的目标已失效"]);
  const pet = round(null, attack, {}, { petFirst: { kind: "skill", name: "旧技能", target: "owner" } });
  assert.deepEqual(pet.pet, round(null, attack).pet);
  assert.deepEqual(pet.tacticFallback, ["战宠技能不可用"]);
  a.battleStarted({}, false);
  a.reportTacticFallback(cmd.tacticFallback);
  assert.match(a.tacticNotice.textContent, /目标已失效.*跳过指定动作/);
  a.battleStarted({}, true);
  assert.equal(a.tacticNotice.textContent, "");
  a.policy.combatLog = false;
  a.reportTacticFallback(pet.tacticFallback);
  a.reportBattleEnd({ result: "win", seq: 18 });
  assert.equal(a.quickReplaying(), false);
  a.tickBattleLog(100);
  assert.match(a.quickHistory[0].fallback, /战宠技能不可用.*跳过指定动作/);
  a.character("乙");
  assert.equal(a.tacticNotice.textContent, "");
  assert.deepEqual(a.quickHistory, []);
});

test("STW 189-1017 queues one exact standby, cancels it and clears it on battle end or logout", t => {
  const { assist: a, commands } = journeyPanel(t);
  const pet = { slot: 0, state: "standby", name: "乌力", hp: 40, level: 5, feedGuard: "first" };
  const pets = { ride: 2, battle: 1, pets: [pet, { ...pet, slot: 1 }, { ...pet, slot: 2 },
    { ...pet, slot: 3, hp: 0 }, { ...pet, slot: 4, egg: {} }] };
  a.key = "甲";
  a.host.details = () => ({ pets });
  a.policy.stw = { enabled: true };
  a.togglePanel(true);
  a.selectPage("general");
  assert.equal(a.swapSelect.children.length, 2);
  assert.equal(a.classicSwap.disabled, true);
  a.swapSelect.value = "first";
  a.swapSelect.onchange();
  a.classicSwap.onchange();
  assert.deepEqual(a.swapRequest, { name: "乌力", guard: "first", slot: 0 });
  a.classicSwap.onchange();
  assert.equal(a.swapRequest, null);
  a.classicSwap.onchange();
  a.battleStarted({ wild: true, assistSwap: true }, false);
  a.reportBattleEnd(null);
  assert.equal(a.swapRequest, null);
  a.classicSwap.onchange();
  a.battleStarted({ wild: true, assistSwap: false }, false);
  assert.match(a.swapStatus, /锁定阵容/);
  assert.equal(a.swapRequest, null);
  a.reportBattleEnd(null);
  a.classicSwap.onchange();
  assert.ok(a.swapRequest);
  a.character("乙");
  assert.equal(a.swapRequest, null);
  assert.equal(a.swapSelect.value, "");
  assert.equal(a.swapStatus, "");
  assert.deepEqual(commands, []);
});

test("STW #189 defaults to walking by hand, radio changes own one local hunt only", t => {
  const {assist:a,commands} = journeyPanel(t);
  const configs=[];
  const field={self:{id:1,x:1,y:1,moving:()=>false},floor:1,plainWalkable:()=>true,canStep:()=>true};
  Object.assign(a.host,{state:()=>({field,status:{hp:50,maxHp:50}}),directions:[[1,0]],
    configure:c=>configs.push(c.hunt),details:()=>({pets:{pets:[]}})});
  a.character("甲");
  a.togglePanel(true);
  assert.deepEqual(a.huntStyle.map(x=>x.checked),[true,false,false]);
  assert.equal(a.run,null);
  a.chooseEncounter(1);
  assert.equal(configs.at(-1),"stationary");
  const first = a.lastQuickRequest;
  a.chooseEncounter(2,first+1);
  assert.equal(configs.at(-1),"patrol");
  a.chooseEncounter(1,first+2);
  assert.equal(configs.at(-1),"");
  a.tick(first+1999);
  assert.equal(configs.at(-1),"");
  a.tick(first+2000);
  assert.equal(configs.at(-1),"stationary");
  const again = a.lastQuickRequest;
  a.chooseEncounter(0);
  assert.equal(configs.at(-1),"");
  assert.equal(a.run,null);
  a.host.details=()=>({party:[{id:1},{id:2}],pets:{pets:[]}});
  a.chooseEncounter(1,again+300);
  a.tick(again+999);
  assert.equal(configs.at(-1),"");
  a.tick(again+1000);
  assert.equal(configs.at(-1),"stationary");
  a.chooseEncounter(0);
  a.policy.protectPoint=true;
  a.chooseEncounter(1);
  assert.equal(a.run,null);
  a.serverTask={state:"running",id:"quest:a"};
  a.chooseEncounter(2);
  assert.equal(a.run,null);
  assert.deepEqual(commands,[]);
});

test("STW #188 has no duplicate encounter launcher, login or packet controls", t => {
  const {assist:a}=journeyPanel(t);
  const second=a.pages.get("secondary").section;
  for (const label of ["开始遇敌","遇敌与恢复","自动登入","封包脚本"]) assert.equal(stwFindNode(second,label),undefined);
  for (const id of [1378,1379,1527,1086,1569,1204,1198]) assert.ok(stwFindNode(second,"188-"+id,"data-stw"));
  assert.equal(a.huntStyle.length,3);
  assert.ok(a.huntStyle.every(b=>a.pages.get("general").section.contains(b)));
  assert.ok(a.settingsPages.get("recovery").section.contains(a.hp));
  a.hp.value="42";a.hp.onchange();
  assert.equal(a.profile.hp,42);
});

test("STW #102 has one selection and fixes the main controls on the right", t => {
  const query = {matches:false,addEventListener(_,fn){this.update=fn;}};
  const {assist:a}=journeyPanel(t,{addEventListener(){},matchMedia:q=>q==="(orientation: portrait)"?{}:query});
  const selected=()=>[...a.pages.keys()].filter(k=>a.pages.get(k).button?.["aria-pressed"]==="true");
  assert.deepEqual(selected(),["secondary"]);
  assert.equal(a.pages.get("general").button.disabled,true);
  query.matches=true;query.update();
  assert.equal(a.pages.get("general").button.disabled,false);
  assert.deepEqual(selected(),["general"]);
  a.selectPage("talk");
  assert.deepEqual(selected(),["talk"]);
  query.matches=false;query.update();
  assert.deepEqual(selected(),["talk"]);
  assert.equal(a.pages.get("general").section.hidden,false);
});

test("STW task dialog reuses the catalog, cancels a pending check and restores both panes", t => {
  const {assist:a,commands,prompts} = journeyPanel(t);
  const create = document.createElement;
  document.createElement = tag => {
    const n = create(tag);
    if (tag === "dialog") {
      n.showModal = () => { n.open = true; };
      n.close = () => { n.open = false; };
      n.remove = () => { n.parentNode.children = n.parentNode.children.filter(x => x !== n); };
    }
    return n;
  };
  a.togglePanel(true);
  a.selectPage("talk");
  a.selectPage("general");
  const picker = a.catalogPicker;
  a.openTasks();
  const dialog = a.tasks;
  assert.ok(dialog.open);
  a.openTasks();
  assert.equal(a.tasks,dialog);
  assert.equal(a.routeFields.parentNode.parentNode,dialog);
  assert.equal(a.panelActions.parentNode,dialog);
  a.catalogSearch.value = "带路";
  a.beginPreparation("quest:test","检查中");
  const form = a.routeFields.parentNode;
  form.onsubmit({preventDefault(){}});
  a.closeTasks();
  assert.equal(a.checkingTarget,null);
  assert.equal(dialog.open,false);
  assert.deepEqual([a.leftPage,a.rightPage,a.page],["talk","general","general"]);
  assert.equal(a.routeFields.parentNode,a.pages.get("script").pane);
  assert.equal(a.panelActions.parentNode,a.panel);
  assert.equal(a.catalogPicker,picker);
  assert.equal(a.catalogSearch.value,"带路");
  a.openTasks();
  dialog.onclose();
  assert.ok(a.tasks.open,"late close must not detach the new dialog");
  a.togglePanel(false);
  assert.equal(a.tasks,null);
  assert.deepEqual([commands,prompts],[[],[]]);
});

test("STW #102 follows the active role and level, never the battle mode", t => {
  const {assist:a} = journeyPanel(t);
  const heading = a.panel.firstElementChild;
  const caption = heading.firstElementChild;
  const title = () => caption.children.map(n=>n.textContent).filter(Boolean).join(" ");
  assert.equal(heading.children.some(c=>c.class==="stw-columns-toggle"), false);
  const status = {name:"阿明", level:37};
  a.host.state = () => ({status});
  a.host.getBattleMode = () => "quick";
  a.syncStwTools();
  assert.equal(title(), "STW 1.13");
  a.character("阿明");
  assert.equal(title(), "STW 1.13 阿明 Lv:37");
  a.host.getBattleMode = () => "auto";
  status.level++;
  a.syncStwTools();
  assert.equal(title(), "STW 1.13 阿明 Lv:38");
  a.character("小花");
  assert.equal(title(), "STW 1.13");
  Object.assign(status, {name:"小花",level:1});
  a.syncStwTools();
  assert.equal(title(), "STW 1.13 小花 Lv:1");
  a.leaveWorld();
  assert.equal(title(), "STW 1.13");
});

test("STW map retains bookmarks without a picker, legacy destinations can still be cleared", t => {
  const {assist:a} = journeyPanel(t);
  const map = a.pages.get("map").section;
  assert.ok(map.contains(a.bookmarkList) && map.contains(a.goBookmark));
  assert.equal(map.children.some(n=>n.tag==="details"), false);
  assert.equal(a.pickPoint, undefined);
  assert.equal(a.setPoint, undefined);
  assert.ok(a.settingsPages.get("recovery").section.contains(a.clearPoint));
  assert.equal(a.clearPoint.hidden,true);
  a.profile.destination = {floor:1,x:2,y:3};
  a.render();
  assert.equal(a.clearPoint.hidden,false);
  a.clearPoint.onclick();
  assert.equal(a.profile.destination,null);
  assert.equal(a.clearPoint.hidden,true);
});

test("STW F3 switches to main control or map plus main control without launching a script", t => {
  const keys = [];
  const {assist:a, commands, prompts} = journeyPanel(t, {
    addEventListener(type, fn) { if (type === "keydown") keys.push(fn); },
  });
  a.visible(true, false);
  const f3 = () => {
    let handled = false;
    for (const fn of keys) fn({key:"F3",preventDefault(){ handled = true; }});
    assert.equal(handled,true);
  };
  const selected = () => [...a.pages].filter(([,p])=>p.button?.["aria-pressed"]==="true").map(([id])=>id);
  a.togglePanel(true);
  a.selectPage("script");
  a.beginPreparation("quest:test","检查中");
  f3();
  assert.deepEqual(selected(),["general"]);
  assert.equal(a.checkingTarget,null);
  a.selectPage("secondary");
  f3();
  assert.deepEqual(selected(),["map"]);
  assert.equal(a.pages.get("general").button.disabled,true);
  assert.equal(a.page,"general");
  assert.deepEqual([commands,prompts],[[],[]]);
});

test("a catalog inspection cannot launch, pay or revive a superseded start request", t => {
  const {assist, commands, prompts, requests} = journeyPanel(t);
  const row = {id:"quest:shinku-cave", category:"任务", title:"深红洞窟", native:true, reason:"缺票", fillItems:[13062], fillGold:100};
  assist.panel.hidden = false;
  assist.selectPage("script");
  listed(assist, [row]);
  assert.equal(assist.catalogID, null);
  assert.equal(assist.startButton.disabled, true);
  assist.selectCatalogScript(row.id);
  assist.checkTarget(row);
  const launch = requests.at(-1);
  assist.inspectButton.onclick();
  const seq = requests.at(-1);
  assert.ok(seq > launch);
  assist.setCatalog([row], [], launch);
  assist.setCatalog([row], [], seq);
  assert.match(assist.inspection.textContent, /缺票.*100 石币.*未启动/);
  assist.inspectButton.onclick();
  const stale = requests.at(-1);
  assist.catalogSearch.value = "深红";
  assist.catalogSearch.oninput();
  assist.setCatalog([row], [], stale);
  assert.equal(assist.catalogID, null);
  assert.equal(assist.inspection.textContent, "");
  assert.deepEqual(commands, []);
  assert.deepEqual(prompts, []);
});

test("Lv.1 hunt stops both encounter modes at capacity, after pending releases only", () => {
  for (const stationary of [false, true]) {
    const {assist, state} = harness();
    assist.policy.stationary = stationary;
    assist.stwHunt = {stopFull:true};
    assist.start(0, "train");
    state.slots = false;
    assist.key = "test";
    const sent = [];
    assist.host.configure = config => sent.push(config);
    assist.careSession = {enabled:{release:true}, screen:{hp:39}, catches:new Map([[4,"id"]]), next:10000};
    assist.tick(100);
    assert.ok(assist.run);
    assert.ok(sent.every(c => !c.hunt));
    assist.careSession.catches.clear();
    assist.careSession.pending = {name:"release"};
    assist.tick(200);
    assert.ok(assist.run);
    assist.careSession.pending = null;
    state.slots = true;
    assist.tick(300);
    assert.ok(assist.run);
    state.slots = false;
    assist.tick(400);
    assert.equal(assist.run, null);
    assert.match(assist.status, /已满/);
  }
});

test("STW login choice disappears after entry or opting out and stays hidden on return", t => {
  const {assist: a} = journeyPanel(t, undefined, true);
  assert.equal(a.loginPower.hidden, false);
  assert.equal(a.powered, false);
  assert.equal(a.requested, true);
  a.enterWorld("甲");
  assert.equal(a.powered, true);
  assert.equal(a.loginPower.hidden, true);
  a.leaveWorld();
  assert.equal(a.loginPower.hidden, true);
  a.loginOff.onclick();
  assert.equal(a.requested, true);
});

test("STW login keeps the choice after cancel and hides it after manual-only confirmation", t => {
  const {assist: b} = journeyPanel(t, undefined, true);
  assert.equal(b.loginPower.hidden, false);
  globalThis.confirm = () => false;
  b.loginOff.onclick();
  assert.equal(b.loginPower.hidden, false);
  globalThis.confirm = () => true;
  b.loginOff.onclick();
  assert.equal(b.loginPower.hidden, true);
  assert.equal(b.requested, false);
  b.enterWorld("乙");
  assert.equal(b.powered, false);
  b.leaveWorld();
  assert.equal(b.loginPower.hidden, true);
});

test("STW waits for entry, preserves saved rules while off and resets only on reload", () => {
  const configs = [];
  const host = {waitForPlayer:true, configure:c=>configs.push(c), state:()=>({}), takeMovement(){}};
  const a = new FieldAssist(null,host);
  assert.equal(a.requested,true);
  assert.equal(a.powered,false);
  a.character("甲");
  a.enterWorld("");
  assert.equal(configs.length,0);
  Object.assign(a.policy,{recovery:true,healHP:48,petSwap:true,autoFlee:true});
  a.requested = false;
  a.enterWorld("甲");
  assert.equal(a.powered,false);
  assert.equal(a.policy.healHP,48);
  assert.equal(a.policy.recovery,true);
  a.openSettings();
  a.tick(1000);
  a.syncPolicy();
  assert.deepEqual(a.battleOptions({wild:true}),{});
  assert.equal(configs.length,1);
  const c = configs[0];
  assert.deepEqual([c.healHP,c.petSwap,c.hunt,c.regularEncounters,c.medicine,c.spirits],[0,false,"",true,false,false]);
  a.leaveWorld();
  a.enterWorld("乙");
  assert.equal(a.powered,false);
  const b = new FieldAssist(null,host);
  b.character("甲");
  b.policy.recovery = true;
  b.policy.healHP = 48;
  b.enterWorld("甲");
  assert.equal(b.powered,true);
  assert.equal(configs.at(-1).healHP,48);
  b.leaveWorld();
  assert.equal(b.powered,false);
});

test("STW field spell binds slot zero, waits for MP observation and stops on a late receipt", () => {
  const {assist:a, state} = harness();
  a.character("平时技能");
  const sent = [];
  a.host.useFieldSkill = slot => { sent.push(slot); return true; };
  state.status = {mp:25, professionFieldSkills:[{name:"追踪",mp:25}]};
  a.fieldSpell = {slot:0, name:"追踪", mp:25, seconds:2, next:0};
  for (const k of ["manual", "battle", "blocked"]) {
    state[k] = true;
    a.tickFieldSpell(0);
    state[k] = false;
  }
  a.run = {mode:"train",paused:true};
  a.tickFieldSpell(0);
  a.run = null;
  assert.deepEqual(sent, []);
  a.tickFieldSpell(0);
  a.tickFieldSpell(20);
  state.status = {...state.status,mp:0};
  a.tickFieldSpell(1000);
  state.status = {...state.status,mp:25};
  a.tickFieldSpell(1999);
  assert.deepEqual(sent,[0]);
  a.tickFieldSpell(2000);
  a.tickFieldSpell(4000);
  state.status = {...state.status,mp:0};
  a.tickFieldSpell(10000);
  assert.equal(a.fieldSpell,null);
  assert.deepEqual(sent,[0,0]);
  a.fieldSpell = {slot:0,name:"旧技能",mp:25,seconds:2,next:0};
  a.tickFieldSpell(11000);
  assert.equal(a.fieldSpell,null);
  a.fieldSpell = {slot:0,name:"追踪",mp:25,seconds:2,next:0};
  a.character("下一位");
  assert.equal(a.fieldSpell,null);
});

test("STW clear counts quick and challenge entries only once and preserves battle records", () => {
  const {assist:a} = harness();
  a.character("清屏");
  let cleared = 0;
  a.host.clearChatDisplay = () => cleared++;
  a.policy.clearBattles = 2;
  const msg = {wild:true};
  a.battleStarted({},false);
  a.battleStarted({watch:true},true);
  a.battleStarted({pvp:true},true);
  a.battleStarted(msg,true);
  a.battleStarted(msg,true);
  assert.equal(cleared,0);
  a.policy.autoChallenge = true;
  a.battleStarted({event:true},false);
  assert.equal(cleared,1);
  a.policy.clearBattles = 0;
  a.battleStarted({},true);
  a.battleStarted({},true);
  assert.equal(cleared,1);
});

test("STW #199 skips reached targets, breaks ties in stat order and never retries on a missing change", () => {
  const {assist:a,state} = harness(), calls = [];
  a.character("逐点");
  const st = state.status = {...state.status,vital:10,str:10,tgh:10,dex:10,points:3};
  a.host.details = () => ({status:st,inventory:{},pets:{}});
  a.host.spendPoint = i => { calls.push(i); return true; };
  a.statPlan = {goals:[12,11,11,12], ranks:[2,1,1,3]};
  state.battle = true;
  a.tickStatPlan(0);
  assert.deepEqual(calls,[]);
  state.battle = false;
  a.tickStatPlan(1);
  a.tickStatPlan(2);
  assert.equal(st.points,3);
  st.str++;
  a.tickStatPlan(3);
  assert.ok(a.statPlan.pending);
  st.points--;
  a.tickStatPlan(4);
  assert.equal(a.statPlan.pending,null);
  assert.deepEqual(calls,[1]);
  a.tickStatPlan(5);
  a.tickStatPlan(1004);
  assert.ok(a.statPlan.pending);
  a.tickStatPlan(1005);
  assert.equal(a.statPlan,null);
  assert.deepEqual(calls,[1,2]);
  a.statPlan = {goals:[12,11,11,12], ranks:[2,1,1,3]};
  a.serverTask = {id:"train"};
  a.tickStatPlan(1100);
  assert.equal(a.statPlan,null);
  assert.deepEqual(calls,[1,2]);
});

test("STW #199 honours a receipt that arrived while the page was suspended, but a missing one still stops", () => {
  const {assist:a,state} = harness(), calls = [];
  a.character("锁屏");
  const st = state.status = {...state.status,vital:5,str:10,tgh:10,dex:10,points:2};
  a.host.details = () => ({status:st,inventory:{},pets:{}});
  a.host.spendPoint = i => { calls.push(i); return true; };
  a.statPlan = {goals:[7,0,0,0], ranks:[1,2,3,4]};
  a.tickStatPlan(0);
  Object.assign(st, {vital:6,points:1});
  a.tickStatPlan(60000); // first frame after the browser resumed
  assert.ok(a.statPlan);
  assert.equal(a.statPlan.pending,null);
  a.tickStatPlan(60001);
  assert.deepEqual(calls,[0,0]);
  st.vital = 7; // the point count did not follow, so this is not a receipt
  a.tickStatPlan(61001);
  assert.equal(a.statPlan,null);
  st.points = 0;
  a.tickStatPlan(61002);
  assert.deepEqual(calls,[0,0]);
});

test("STW #199 gives a receipt that lands just after the page resumes one more second, once per point", () => {
  const {assist:a,state} = harness(), calls = [];
  a.character("先跑一帧");
  const st = state.status = {...state.status,vital:5,str:10,tgh:10,dex:10,points:3};
  a.host.details = () => ({status:st,inventory:{},pets:{}});
  a.host.spendPoint = i => { calls.push(i); return true; };
  const goals = {goals:[9,0,0,0], ranks:[1,2,3,4]};
  a.statPlan = {...goals};
  a.tickStatPlan(0);
  a.tickStatPlan(60000); // resumed frame, the receipt is still queued
  assert.ok(a.statPlan.pending);
  Object.assign(st, {vital:6,points:2});
  a.tickStatPlan(60016);
  assert.equal(a.statPlan.pending,null);
  a.tickStatPlan(60032);
  assert.deepEqual(calls,[0,0]);
  a.tickStatPlan(120000); // resumed again and nothing ever arrives
  for (let now = 120016; now < 121000; now += 16) a.tickStatPlan(now);
  assert.ok(a.statPlan.pending);
  a.tickStatPlan(121000);
  assert.equal(a.statPlan,null);
  a.statPlan = {...goals};
  a.tickStatPlan(130000);
  a.tickStatPlan(140000);
  a.tickStatPlan(150000); // a second gap for the same point gets no more time
  assert.equal(a.statPlan,null);
  assert.deepEqual(calls,[0,0,0]);
});

test("STW #199 stops on a receipt first seen past its deadline instead of spending the next point", () => {
  // Each run lists the frames before the receipt, the frame that first sees it
  // and whether the plan may go on to the next point.
  const frames = (from, to) => Array.from({length:Math.floor((to-from)/16)+1}, (_,i) => from+i*16);
  const runs = [
    ["steady frames, in time", frames(16,976), 992, true],
    ["steady frames, on the deadline", frames(8,984), 1000, false],
    ["steady frames, late", frames(16,992), 1008, false],
    ["already there on the first resumed frame", [], 60000, true],
    ["inside the extra second", [60000,60992], 60999, true],
    ["extra second just over", [60000,60992], 61000, false],
    ["after the extra second", [60000,60992], 61008, false],
    ["second gap for the same point", [60000,60016], 63000, false],
    ["second gap right after the first", [60000], 61001, false],
  ];
  for (const [name,before,seen,goesOn] of runs) {
    const {assist:a,state} = harness(), calls = [];
    a.character("迟到");
    const st = state.status = {...state.status,vital:5,str:10,tgh:10,dex:10,points:2};
    a.host.details = () => ({status:st,inventory:{},pets:{}});
    a.host.spendPoint = i => { calls.push(i); return true; };
    a.statPlan = {goals:[7,0,0,0], ranks:[1,2,3,4]};
    a.tickStatPlan(0);
    for (const now of before) a.tickStatPlan(now);
    assert.ok(a.statPlan?.pending, name);
    Object.assign(st, {vital:6,points:1});
    a.tickStatPlan(seen);
    assert.equal(!!a.statPlan, goesOn, name);
    for (let now = seen+16; now < seen+100; now += 16) a.tickStatPlan(now);
    assert.deepEqual(calls, goesOn ? [0,0] : [0], name);
    if (!goesOn) assert.match(a.pointsResult, /已停止/, name);
  }
});

test("STW #187 report and care use one guarded lock and wait five seconds between restores", () => {
  const {assist:a,state} = harness(), calls = [];
  a.character("原战宠");
  const pet = {feedGuard:"A",state:"battle",hp:30};
  const pets = {battle:0,ride:-1,pets:[pet]};
  a.host.details = () => ({status:state.status,inventory:{items:[]},pets});
  a.host.petState = (...args) => calls.push(args);
  a.careSession = {enabled:{lock:true},lock:"A",next:0,history:[]};
  pets.battle = -1;
  pet.state = "standby";
  state.battle = true;
  a.tick(0);
  assert.deepEqual(calls,[]);
  state.battle = false;
  a.tick(500);
  assert.deepEqual(calls,[[0,"battle:A"]]);
  pets.battle = 0;
  a.tick(1000);
  assert.equal(a.careSession.pending,null);
  pets.battle = -1;
  a.tick(5000);
  assert.equal(calls.length,1);
  a.tick(5500);
  assert.equal(calls.length,2);
  pets.battle = 0;
  a.tick(6000);
  pets.battle = -1;
  pets.pets = [{...pet,hp:0}];
  a.tick(11000);
  assert.equal(a.careSession.enabled.lock,true);
  assert.equal(calls.length,2);
  for (const patch of [{state:"rest"},{feedGuard:"B"},{egg:true}]) {
    a.careSession.enabled.lock = true;
    a.careSession.next = 0;
    pets.pets = [{...pet,...patch}];
    a.tick(12000);
    assert.equal(a.careSession.enabled.lock,false);
  }
  assert.deepEqual(calls,[[0,"battle:A"],[0,"battle:A"]]);
});

test("STW #187 arming on either page synchronizes and preserves the reason for unlocking", t => {
  const {assist:a} = journeyPanel(t);
  const p = {slot:0,name:"战宠",state:"battle",hp:10,feedGuard:"A"};
  const pets = {battle:0,ride:-1,pets:[p]};
  a.key = "甲";
  a.host.details = () => ({pets,status:{hp:20},inventory:{items:[]}});
  a.host.petState = () => assert.fail("must not change the occupied slot");
  a.selectPage("report");
  const lock = a.reportFighter;
  lock.checked = true;
  lock.onchange();
  assert.equal(a.careSession.lock,"A");
  a.settings.open = true;
  const page = a.settingsPages.get("care").section;
  page.contains = node => page.children.includes(node);
  a.selectSettingsPage("care");
  const box = a.careSession.box.lock;
  assert.equal(box.checked,true);
  box.checked = false;
  box.onchange();
  a.syncQuickReport();
  assert.equal(lock.checked,false);
  assert.match(a.lockNote.textContent,/已关闭/);
  box.checked = true;
  box.onchange();
  a.syncQuickReport();
  assert.equal(lock.checked,true);
  lock.checked = false;
  lock.onchange();
  assert.equal(box.checked,false);
});

test("STW #141 uses live slots in either battle mode and never repeats the previous choice", async () => {
  const { stwBattleBoard } = await import(pathToFileURL(join(modules, "assist.js")));
  const actor = { f:{name:"战士",level:11,rideName:"火虎",rideMaxHp:90},hp:10,rideHp:9 };
  const battle = { turns:0, fighters:new Map([[10,actor],[3,{f:{name:"敌人",level:2,maxHp:20},hp:0}]]) };
  for (const quick of [false,true]) {
    battle.quick = quick;
    battle.turns = 0;
    battle.stwChoice = {turn:1,text:"使用物品补血"};
    const board = stwBattleBoard(battle);
    assert.equal(board.rows.length,20);
    assert.match(board.rows[10],/战士.*火虎.*9\/90/);
    assert.match(board.rows[3],/0\/20/);
    assert.equal(board.rows[2],"—");
    assert.equal(board.hint,"使用物品补血");
    battle.turns++;
    battle.menuAt = 0;
    battle.sent = true;
    assert.equal(stwBattleBoard(battle).hint,"使用物品补血");
    battle.menuAt = 30;
    battle.sent = false;
    assert.doesNotMatch(stwBattleBoard(battle).hint,/补血/);
  }
  actor.rideHp = 0;
  assert.doesNotMatch(stwBattleBoard(battle).rows[10],/火虎/);
  actor.gone = true;
  assert.equal(stwBattleBoard(battle).rows[10],"—");
  assert.equal(stwBattleBoard(null).turn,0);
});

test("STW places stay read-only and a foreign coordinate cannot move the character", t => {
  const {assist:a,commands,prompts} = journeyPanel(t);
  const field = {floor:100,self:{x:1,y:1},plainWalkable:()=>true,findPath:()=>[0]};
  a.host.state = () => ({field});
  a.character("甲");
  a.stwPlaces = {places:[[200,5,1,"旧地"]],phrases:[]};
  a.placeSearch.value = "旧地";
  a.placeSearch.oninput();
  a.bookmarkList.value = "stw:0";
  a.bookmarkList.onchange();
  a.deleteBookmark.onclick();
  a.goBookmark.onclick();
  a.bookmarkSave.onclick();
  assert.equal(field.target,undefined);
  assert.equal(a.bookmarks.length,0);
  assert.deepEqual(prompts,[]);
  assert.deepEqual(commands,[]);
  assert.match(a.bookmarkNote.textContent,/当前地图/);
});

test("STW #186 keeps the selected catalog ID when labels collide and never starts on tree selection", t => {
  const {assist:a,commands,prompts} = journeyPanel(t);
  a.host.state = () => ({field:{floor:100,floorName:"村外",self:{x:21,y:15}}});
  a.togglePanel(true);
  a.selectPage("script");
  const runner = a.routeFields.children[0];
  const control = code => [...runner.children,...runner.children.flatMap(n=>n.children)].find(n=>n["data-stw"]==="186-"+code);
  const first = {title:"同名路线",category:"交通",id:"route-a",steps:["waitbattle","end"]};
  const second = {...first,id:"route-b"};
  listed(a, [first,second,{...first,id:"hidden",category:"片段"}]);
  assert.match(control(1042).textContent,/村外 100/);
  assert.match(control(1045).textContent,/21, 15/);
  assert.equal(control(1043).disabled,true);
  assert.equal(control(1516).children.length,1);
  const expand = box => { box.open = true; box.ontoggle(); };
  const folder = control(1516).children[0];
  expand(folder);
  const group = folder.children[1];
  expand(group);
  const [one,two] = group.children.slice(1);
  assert.deepEqual([one["data-script-id"],two["data-script-id"]],["route-a","route-b"]);
  two.onclick();
  assert.equal(a.catalogID,"route-b");
  assert.equal(a.catalogSelect.value,"route-b");
  assert.equal(two["aria-pressed"],"true");
  assert.equal(control(1043).disabled,false);
  assert.equal(a.taskGuard.hidden,true);
  assert.equal(a.routeEditor.hidden,true);
  assert.equal(a.routeText.disabled,true);
  assert.equal(a.appendPoint, undefined);
  assert.deepEqual([commands,prompts],[[],[]]);
  let starts = 0;
  a.startButton.click = () => { starts++; };
  control(1043).onclick();
  assert.equal(starts,1);
  listed(a, [first]);
  one.onclick(); // detached tree from the old catalog
  control(1043).onclick();
  assert.equal(a.catalogID,null);
  assert.equal(starts,1);
});

test("STW #186 keeps preparation in the dialog, and controls the original paused task", t => {
  const {assist:a,commands,prompts} = journeyPanel(t);
  a.togglePanel(true);
  a.selectPage("script");
  const runner = a.routeFields.children[0];
  const controls = runner.children.find(n=>n.class==="stw-script-buttons");
  const [run,pause,stop] = controls.children;
  const row = {title:"过愿藏桥",id:"capture:74",category:"抓宠",native:true,reason:"缺票"};
  listed(a, [row]);
  a.selectCatalogScript(row.id);
  assert.equal(a.taskGuard.hidden,false);
  assert.equal(a.taskGuard.open,true);
  assert.ok(!a.guardEnabled.checked);
  let opened = 0;
  a.openTasks = () => opened++;
  run.onclick();
  assert.equal(opened,1);
  assert.deepEqual([commands,prompts],[[],[]]);
  a.serverTask = {...row,state:"running",detail:"走向守桥人"};
  a.render();
  assert.equal(run.disabled,true);
  assert.equal(pause.disabled,false);
  assert.match(runner.children.find(n=>n["data-stw"]==="186-1203").textContent,/走向守桥人/);
  pause.onclick();
  a.serverTask.state = "paused";
  a.render();
  assert.equal(pause.textContent,"继续");
  pause.onclick();
  stop.onclick();
  assert.deepEqual(commands.map(c=>c.action),["pause","resume","stop"]);
});

function stwFindNode(root, text, attr = "textContent") {
  if (root[attr] === text) return root;
  for (const child of root.children) {
    const result = stwFindNode(child,text,attr);
    if (result) return result;
  }
}

test("185: speech tree edits the current draft only, without party or inventory controls", t => {
  const {assist:a,commands} = journeyPanel(t);
  const talk = a.pages.get("talk").section;
  for (const label of ["人物资料","队伍管理"]) assert.equal(stwFindNode(talk,label),undefined);
  a.stwPlaces = {phrases:[["jota1","加美"],["jotb1","药草"]]};
  a.phrasePicker.refresh();
  const leaf = stwFindNode(talk,"jotb1 · 药草");
  assert.equal(leaf.parentNode.firstElementChild.textContent,"JOTB");
  leaf.onclick();
  assert.equal(a.chatDraft.value,"药草");
  const search = stwFindNode(talk,"搜索短语","aria-label");
  search.value = "加美";
  search.oninput();
  assert.equal(stwFindNode(talk,"jotb1 · 药草"),undefined);
  assert.equal(a.chatDraft.value,"药草");
  assert.deepEqual(commands,[]);
});

test("187: four original groups and separate battle statistics", t => {
  const {assist:a} = journeyPanel(t);
  a.key = "session";
  a.host.details = () => ({status:{name:"甲",atk:9},inventory:{gold:23,items:[{slot:1,name:"盾"},{slot:53,name:"肉"}]}});
  a.selectPage("report");
  const report = a.pages.get("report").section;
  assert.equal(a.reportStats[0].textContent,"甲\n\nLv:1\n经验还欠:0\n当前得到:0\nHP:0/0\nMP:0/0\n攻:9　防:0\n敏:0　魅:0\n体力:0　腕力:0\n耐力:0　速度:0");
  assert.deepEqual(report.children.map(n=>n.firstElementChild.textContent),["人物资料","战宠资料","骑宠资料","锁定"]);
  assert.equal(a.reportStats[2].textContent,"");
  for (const id of [1514,1451]) assert.equal(stwFindNode(report,"187-"+id,"data-stw").tag,"select");
  for (const label of ["战斗提示","最近 20 场","本次登录 · 战斗统计"]) assert.equal(stwFindNode(report,label),undefined);
  const launch = stwFindNode(a.pages.get("secondary").section,"战斗统计");
  a.quickHistory = [{summary:"甲胜"}];
  launch.onclick();
  assert.equal(a.reportHistory.firstElementChild.textContent,"甲胜");
  assert.ok(stwFindNode(a.info.body,"本次登录 · 战斗统计"));
  a.info.close();
  assert.equal(a.reportHistory,null);
  a.quickHistory.unshift({summary:"乙胜"});
  launch.onclick();
  assert.equal(a.reportHistory.children.length,2);
  assert.equal(a.reportHistory.firstElementChild.textContent,"乙胜");
});

test("187: quick receipts settle before the first statistics view and while it is closed", t => {
  const {assist:a} = journeyPanel(t);
  a.key = "session";
  a.host.details = () => ({});
  const launch = stwFindNode(a.pages.get("secondary").section,"战斗统计");
  const settle = seq => {
    assert.ok(!a.reportHistory && !a.stwStatsView);
    a.battleStarted({},true);
    a.reportBattleEnd({seq,result:"win",exp:23*seq,pets:[{name:"战宠",exp:7}]});
    a.tickBattleLog(performance.now()+800);
  };
  settle(1);
  launch.onclick();
  assert.equal(a.reportHistory.firstElementChild.textContent,"人物经验 +23 · 胜利");
  a.info.close();
  settle(2);
  const row = a.stwStats.current;
  assert.deepEqual([row.win,row.exp,row.petExp],[2,69,14]);
  launch.onclick();
  assert.equal(a.reportHistory.children.length,2);
  assert.equal(a.reportHistory.firstElementChild.textContent,"人物经验 +46 · 胜利");
  assert.match(a.stwStatsView.current.textContent,/69/);
  a.info.close();
  a.character("新角色");
  assert.equal(a.quickHistory.length,0);
  assert.equal(a.stwStats.current,null);
});

test("recruitment from team data and secondary controls shares one dialog and never submits on open", t => {
  const {assist:a} = journeyPanel(t);
  a.key = "session";
  a.hud.hidden = false;
  const sent = [];
  a.host.recruitParty = cmd => sent.push(cmd);
  const sub = a.pages.get("secondary").section;
  stwFindNode(sub,"召集组队").onclick();
  const win = a.recruitWindow;
  assert.equal(win.open,true);
  win.close();
  stwFindNode(sub,"战斗统计").onclick();
  stwFindNode(a.info.body.parentNode,"队员管理").onclick();
  stwFindNode(a.info.body,"召集组队").onclick();
  assert.equal(win.open,true);
  assert.deepEqual(sent,[]);
  a.reportPartyRecruitment({state:"searching"});
  assert.equal(a.recruitStart.disabled,true);
  a.recruitCancel.onclick();
  assert.deepEqual(sent,[{action:"cancel"}]);
  a.visible(false,false);
  assert.equal(win.open,false);
});

test("settings groups keep the recipient visible while changing mail mode and preserve point controls", t => {
  const {assist:a} = journeyPanel(t);
  a.key = "session";
  a.host.details = () => ({});
  a.selectSettingsPage("team");
  const page = a.settingsPages.get("team").section;
  const cards = stwFindNode(page,"team-recipient","data-stw");
  const address = cards.parentNode.parentNode;
  assert.equal(address.hidden,true);
  stwFindNode(page,"名片补给").onclick();
  assert.equal(address.hidden,false);
  stwFindNode(page,"批量寄送").onclick();
  assert.equal(address.hidden,false);
  assert.equal(cards,stwFindNode(page,"team-recipient","data-stw"));
  assert.equal(stwFindNode(page,"批量寄送 · 本次登录").parentNode.hidden,false);
  stwFindNode(page,"对话").onclick();
  assert.equal(address.hidden,true);
  a.selectSettingsPage("points");
  const sheet = a.settingsPages.get("points").section;
  for (const name of ["体力","腕力","耐力","速度"]) {
    assert.equal(stwFindNode(sheet,name+"目标","aria-label").value,"0");
    assert.equal(stwFindNode(sheet,name+"顺序","aria-label").min,1);
  }
});

test("STW #199 keeps goals and order after a stop, a task or a login, but never re-arms", t => {
  const {assist:a} = journeyPanel(t);
  const st = {vital:5,str:10,tgh:10,dex:10,points:2,level:20};
  a.key = "session";
  a.host.details = () => ({status:st});
  const before = a.host.state;
  a.host.state = () => ({...before(), status:st});
  a.host.spendPoint = () => assert.fail("no point may be spent");
  a.settings.open = true;
  const open = () => {
    a.selectSettingsPage("points");
    const sheet = a.settingsPages.get("points").section;
    return (label, attr = "aria-label") => stwFindNode(sheet, label, attr);
  };
  let find = open();
  find("体力目标").value = "7";
  find("体力目标").onchange();
  find("体力顺序").value = "3";
  find("体力顺序").onchange();
  find("腕力目标").value = "-1";
  find("腕力目标").onchange();
  a.statPlan = {goals:[7,0,0,0], ranks:[3,2,3,4]};
  a.serverTask = {id:"train"};
  a.tickStatPlan(0);
  a.serverTask = null;
  assert.equal(a.statPlan, null);
  a.policy = JSON.parse(JSON.stringify(a.policy));
  find = open();
  assert.equal(find("体力目标").value, "7");
  assert.equal(find("体力顺序").value, "3");
  assert.equal(find("腕力目标").value, "0");
  assert.equal(find("199-1569","data-stw").checked, false);
  assert.equal(a.statPlan, null);
  a.policy.points = {goals:["7",null,1e9,2.5], ranks:[9,0]};
  find = open();
  for (const [i,name] of ["体力","腕力","耐力","速度"].entries()) {
    assert.equal(find(name+"目标").value, "0");
    assert.equal(find(name+"顺序").value, String(i+1));
  }
});

test("154: nested Mission paths keep equal leaf names distinct and an empty search clears the article", async t => {
  const {assist:a} = journeyPanel(t,{matchMedia:()=>({matches:false}),addEventListener(){}});
  a.key = "session";
  a.gameGuide = {read:async()=>[]};
  const before = globalThis.fetch;
  t.after(()=>{ globalThis.fetch = before; });
  globalThis.fetch = async path => {
    assert.equal(path,"/dist/stw_lore.json");
    return {ok:true,json:async()=>[
      [["任务","村庄","路线"],"村庄正文"],
      [["任务","洞窟","路线"],"洞窟正文"],
      [["任务","洞窟","四维"],"┃宠物名称│项目│体力│攻击│防御│敏捷┃\n┃001│参考成长率│１０．２０７│１．４６６│１．４１４│１．５１７┃"],
    ]};
  };
  stwFindNode(a.panel,"情报显示","aria-label").onclick();
  stwFindNode(a.info.body.parentNode,"STW 原版").onclick();
  await new Promise(resolve=>setImmediate(resolve));
  const tree = stwFindNode(a.info.body,"154-1293","data-stw");
  const article = stwFindNode(a.info.body,"154-1297","data-stw");
  assert.equal(tree.children.length,1);
  assert.ok(stwFindNode(article,"村庄正文"));
  const branch = stwFindNode(tree,"洞窟").parentNode;
  stwFindNode(branch,"路线").onclick();
  assert.ok(stwFindNode(article,"洞窟正文"));
  stwFindNode(branch,"四维").onclick();
  assert.equal(stwFindNode(article,"10.207").tag,"td");
  assert.equal(stwFindNode(article,"攻击").tag,"th");
  stwFindNode(branch,"路线").onclick();
  assert.equal(stwFindNode(article,"10.207"),undefined);
  assert.ok(stwFindNode(article,"洞窟正文"));
  const search = stwFindNode(a.info.body,"搜索情报","aria-label");
  search.value = "没有此项";
  search.oninput();
  assert.equal(tree.children.length,0);
  assert.equal(stwFindNode(article,"洞窟正文"),undefined);
  a.info.close();
});

test("146: chat window and speech pane share the draft and colour without sending on selection", t => {
  const {assist:a} = journeyPanel(t);
  a.key = "session";
  const sent = [];
  a.host.sendNearby = (...args) => sent.push(args);
  a.chatShortcut.onclick();
  const input = stwFindNode(a.info.body,"146-1197","data-stw");
  const color = stwFindNode(a.info.body,"146-1194","data-stw");
  a.phrasePicker.color.value = "4";
  a.phrasePicker.color.onchange();
  assert.equal(color.value,"4");
  stwFindNode(a.pages.get("talk").section,"你好！").onclick();
  assert.equal(input.value,"你好！");
  input.value = "出发吧";
  input.oninput();
  assert.equal(a.chatDraft.value,"出发吧");
  assert.deepEqual(sent,[]);
  a.info.close();
});

test("135: switching between monitors and the three battle lists preserves in-progress controls", t => {
  const {assist:a} = journeyPanel(t);
  a.key = "session";
  a.selectSettingsPage("watch");
  const page = a.settingsPages.get("watch").section;
  const list = stwFindNode(page,"锁定宠物名单","aria-label");
  const field = stwFindNode(page,"指定道具关键词","aria-label");
  field.value = "药草";
  a.showRosters();
  assert.equal(list.parentNode.parentNode.parentNode.hidden,false);
  stwFindNode(page,"条件监测").onclick();
  assert.equal(list.parentNode.parentNode.parentNode.hidden,true);
  assert.equal(field.value,"药草");
  stwFindNode(page,"人宠").onclick();
  assert.equal(field.parentNode.parentNode.hidden,true);
  stwFindNode(page,"库存").onclick();
  assert.equal(field.parentNode.parentNode.hidden,false);
});

function stwProfileFixture(t,tab) {
  const {assist:a,prompts} = journeyPanel(t);
  const item = {slot:53,id:1500,name:"药",guard:"dose",type:16,equip:-1,usable:true,field:0,target:101,fieldHPKey:"hp"};
  const pet = {slot:0,state:"rest",name:"小蓝",feedGuard:"pet-1",level:2,hp:12,maxHp:15,atk:3,def:4,agi:6,
    skills:[{slot:0,name:"攻击"}],ext:{init:[1,2,3,10],real:[100,200,300,450]}};
  const data = {status:{name:"甲",hp:50,points:2,level:10}, inventory:{items:[item]},
    pets:{battle:-1,ride:-1,pets:[pet]},party:[{slot:0,id:1,name:"甲"},{slot:1,id:2,name:"乙"}]};
  const sent = [];
  a.key = "session";
  a.hud.hidden = false;
  a.host.details = () => data;
  a.host.state = () => ({field:{self:{id:1}},battle:data.battle});
  a.host.itemUse = (...args) => sent.push(args);
  a.host.petState = (...args) => sent.push(args);
  a.host.spendPoint = i => {sent.push(i); return true;};
  stwFindNode(a.pages.get("secondary").section,"战斗统计").onclick();
  stwFindNode(a.info.body.parentNode,tab).onclick();
  return {a,prompts,data,item,pet,sent,find:(text,attr)=>stwFindNode(a.info.body,text,attr)};
}

// The events a browser sends for a real double-click on one row.
function stwDoubleClick(row) {
  row.onclick({detail:1,pointerType:"mouse"});
  row.onclick({detail:2,pointerType:"mouse"});
  row.ondblclick();
}

// Counts the document listeners a pending pair holds, as [pointerdown, pointercancel].
function stwWatchedDocument(row) {
  const held = {pointerdown:new Set(),pointercancel:new Set()};
  row().ownerDocument = {
    addEventListener(type,fn,capture) { assert.equal(capture,true); held[type].add(fn); },
    removeEventListener(type,fn,capture) { assert.equal(capture,true); held[type].delete(fn); },
  };
  return {
    watching:() => [held.pointerdown.size,held.pointercancel.size],
    fire(type,target) { for (const fn of [...held[type]]) fn({type,target}); },
  };
}

test("140/194: last bag slot, self exclusion and stale party or pet targets", t => {
  const {data,pet,sent,find} = stwProfileFixture(t,"装备道具");
  const row = find("[45] 药");
  let prevented = false;
  row.oncontextmenu({preventDefault(){ prevented=true; }});
  assert.equal(prevented,true);
  assert.equal(find("队友1·甲"),undefined);
  const stale = find("队友2·乙");
  data.party[1].id = 3;
  stale.onclick();
  row.oncontextmenu({preventDefault(){}});
  pet.feedGuard = "pet-2";
  find("给1·小蓝").onclick();
  assert.deepEqual(sent,[]);
  row.oncontextmenu({preventDefault(){}});
  const use = find("队友2·乙");
  use.onclick();
  use.onclick();
  stwDoubleClick(row);
  assert.deepEqual(sent,[[53,7,"dose"]]);
});

test("140/194: double click targets self, right click still offers pet targets", t => {
  const {find,sent} = stwProfileFixture(t,"装备道具");
  const row = find("[45] 药");
  row.onclick({detail:1,pointerType:"mouse"});
  row.onclick({detail:2,pointerType:"mouse"});
  assert.equal(find("自己使用"),undefined);
  assert.deepEqual(sent,[]);
  row.ondblclick();
  assert.deepEqual(sent,[[53,0,"dose"]]);
  row.oncontextmenu({preventDefault(){}});
  assert.ok(find("给1·小蓝"));
  find("给1·小蓝").onclick();
  assert.deepEqual(sent,[[53,0,"dose"]],"a second use must wait for the cooldown");
});

test("2721: one click on each of two rows never uses either, in both directions", t => {
  const {a,data,item,find,sent} = stwProfileFixture(t,"装备道具");
  data.inventory.items = [{...item,slot:9},{...item,slot:10}];
  a.info.sync(data);
  const click = (row,detail) => row.onclick({detail,pointerType:"touch"});
  for (const [from,to] of [["[1] 药","[2] 药"],["[2] 药","[1] 药"]]) {
    click(find(from),1);
    click(find(to),2);
    find(to).ondblclick();
    assert.deepEqual(sent,[]);
  }
  stwDoubleClick(find("[2] 药"));
  assert.deepEqual(sent,[[10,0,"dose"]],"a real double-click still works afterwards");
});

test("2721: a changed item, a menu, another control or a reopened window breaks the pair", t => {
  const {a,data,item,find,sent} = stwProfileFixture(t,"装备道具");
  const row = () => find("[45] 药");
  const click = detail => row().onclick({detail,pointerType:"touch"});
  const finish = () => { click(2); row().ondblclick(); assert.deepEqual(sent,[]); };
  click(1);
  item.guard = "replacement";
  a.info.sync(data);
  finish();
  click(1);
  row().oncontextmenu({preventDefault(){}});
  finish();
  const {watching,fire} = stwWatchedDocument(row);
  const press = target => fire("pointerdown",target);
  click(1);
  press({closest:()=>({dataset:{stwSlot:"53"}})});
  assert.deepEqual(watching(),[1,1],"a press on the same row keeps watching");
  click(2);
  assert.deepEqual(watching(),[1,1],"one pair never holds a second watcher");
  press({closest:()=>null});
  assert.deepEqual(watching(),[0,0]);
  finish();
  assert.deepEqual(watching(),[0,0],"a finished pair leaves nothing behind");
  click(1);
  row().oncontextmenu({preventDefault(){}});
  assert.deepEqual(watching(),[0,0],"a menu releases the watcher");
  click(1);
  a.info.close();
  assert.deepEqual(watching(),[0,0],"closing releases the watcher");
  stwFindNode(a.pages.get("secondary").section,"战斗统计").onclick();
  stwFindNode(a.info.body.parentNode,"装备道具").onclick();
  finish();
  const again = stwWatchedDocument(row);
  click(1);
  assert.deepEqual(again.watching(),[1,1]);
  stwFindNode(a.info.body.parentNode,"人物与宠物").onclick();
  assert.deepEqual(again.watching(),[0,0],"leaving the page releases the watcher");
});

test("2721: an item that left its slot and came back is not the one first clicked", t => {
  const {a,data,item,find,sent} = stwProfileFixture(t,"装备道具");
  const click = detail => find("[45] 药").onclick({detail,pointerType:"touch"});
  const other = {...item,name:"石",guard:"other"};
  for (const between of [[],[other],[{...item,pile:2}]]) {
    click(1);
    data.inventory.items = between;
    a.info.sync(data);
    data.inventory.items = [item];
    a.info.sync(data);
    click(2);
    find("[45] 药").ondblclick();
    assert.deepEqual(sent,[]);
  }
  stwDoubleClick(find("[45] 药"));
  assert.deepEqual(sent,[[53,0,"dose"]]);
});

test("2721: a cancelled press on the same row breaks the pair, also after a redraw", t => {
  const {a,data,find,sent} = stwProfileFixture(t,"装备道具");
  const row = () => find("[45] 药");
  const click = detail => row().onclick({detail,pointerType:"touch"});
  click(1);
  row().onpointercancel();
  click(2);
  row().ondblclick();
  assert.deepEqual(sent,[]);
  const {fire,watching} = stwWatchedDocument(row);
  click(1);
  data.status.level++;
  a.info.sync(data);
  fire("pointercancel",{});
  assert.deepEqual(watching(),[0,0]);
  click(2);
  row().ondblclick();
  assert.deepEqual(sent,[]);
});

test("2721: the release that ends a long press is not the first click of a pair", t => {
  const {a,data,find,sent} = stwProfileFixture(t,"装备道具");
  let fire;
  t.mock.method(globalThis,"setTimeout",(fn,ms) => { if (ms === 500) fire = fn; return 1; });
  t.mock.method(globalThis,"clearTimeout",() => { fire = undefined; });
  const row = () => find("[45] 药");
  const down = () => row().onpointerdown({pointerType:"touch"});
  const up = detail => { row().onpointerup(); row().onclick({detail,pointerType:"touch"}); };
  const redraw = () => { data.status.level++; a.info.sync(data); };
  // The menu comes from our timer, or from the browser's own long press.
  for (const menu of [() => fire(),() => row().oncontextmenu({preventDefault(){}})])
    for (const between of [() => {},redraw]) {
      down();
      menu();
      assert.ok(find("自己使用"));
      between();
      up(1);
      down();
      up(2);
      row().ondblclick();
      assert.deepEqual(sent,[]);
    }
  // A long press whose release sends no click leaves nothing behind.
  down();
  fire();
  row().onpointerup();
  down();
  up(1);
  down();
  up(2);
  row().ondblclick();
  assert.deepEqual(sent,[[53,0,"dose"]]);
});

test("2721: redrawing an unchanged item between two clicks keeps its double-click", t => {
  const {a,data,find,sent} = stwProfileFixture(t,"装备道具");
  const before = find("[45] 药");
  before.onclick({detail:1,pointerType:"touch"});
  data.status.level++;
  a.info.sync(data);
  const after = find("[45] 药");
  assert.notEqual(after,before);
  after.onclick({detail:2,pointerType:"touch"});
  after.ondblclick();
  assert.deepEqual(sent,[[53,0,"dose"]]);
});

test("2721: another slot changing between two clicks keeps the double-click", t => {
  const {a,data,item,find,sent} = stwProfileFixture(t,"装备道具");
  find("[45] 药").onclick({detail:1,pointerType:"touch"});
  for (const items of [[{...item,slot:9,name:"石"},item],[item]]) {
    data.inventory.items = items;
    a.info.sync(data);
  }
  find("[45] 药").onclick({detail:2,pointerType:"touch"});
  find("[45] 药").ondblclick();
  assert.deepEqual(sent,[[53,0,"dose"]]);
});

test("140/194: self-only items still work on double click", t => {
  const {a,data,item,find,sent} = stwProfileFixture(t,"装备道具");
  item.target = 0;
  a.info.sync(data);
  stwDoubleClick(find("[45] 药"));
  assert.deepEqual(sent,[[53,0,"dose"]]);
});

test("140/194: recheck the stack after confirmation and before explicit self use", t => {
  const {a,data,item,sent,find} = stwProfileFixture(t,"装备道具");
  a.dropItems = (...args) => sent.push(args);
  const row = find("[45] 药");
  row.oncontextmenu({preventDefault(){}});
  globalThis.confirm = () => { item.guard = "replacement"; return true; };
  find("丢弃").onclick();
  row.oncontextmenu({preventDefault(){}});
  find("自己使用").onclick();
  assert.deepEqual(sent,[]);
  a.info.sync(data);
  const fresh = find("[45] 药");
  fresh.oncontextmenu({preventDefault(){}});
  data.battle = {};
  find("自己使用").onclick();
  assert.deepEqual(sent,[]);
  data.battle = null;
  fresh.oncontextmenu({preventDefault(){}});
  const previous = find("自己使用");
  stwDoubleClick(fresh);
  assert.deepEqual(sent,[[53,0,"replacement"]]);
  previous.onclick();
  assert.deepEqual(sent,[[53,0,"replacement"]]);
});

test("140: tap is inert, long press chooses a target without spending", t => {
  const {find,sent} = stwProfileFixture(t,"装备道具");
  const row = find("[45] 药");
  let fire;
  t.mock.method(globalThis,"setTimeout",(fn,ms) => {
    assert.equal(ms,500);
    fire = fn;
    return 1;
  });
  t.mock.method(globalThis,"clearTimeout",() => { fire = undefined; });
  row.onpointerdown({pointerType:"touch"});
  row.onpointerup();
  row.onclick({detail:1,pointerType:"touch"});
  assert.equal(fire,undefined);
  assert.equal(find("给1·小蓝"),undefined);
  row.onpointerdown({pointerType:"touch"});
  row.onpointercancel();
  assert.equal(fire,undefined);
  row.onpointerdown({pointerType:"touch"});
  fire();
  row.onpointerup();
  assert.ok(find("给1·小蓝"));
  assert.deepEqual(sent,[]);
});

test("140: keyboard activation opens choices without using a dose", t => {
  const {find,sent} = stwProfileFixture(t,"装备道具");
  find("[45] 药").onclick({detail:0});
  assert.ok(find("给1·小蓝"));
  assert.deepEqual(sent,[]);
});

test("139/195: pet menu respects standby, identity, skill display and guarded battle request", t => {
  const {a,data,pet,sent,find} = stwProfileFixture(t,"人物与宠物");
  const choose = () => find("小蓝 · 宠物操作","aria-label").onclick();
  choose();
  assert.equal(find("出战").disabled,true);
  find("技能列表").onclick();
  assert.ok(find("1·攻击"));
  pet.state = "standby";
  a.info.sync(data);
  choose();
  const stale = find("出战");
  assert.equal(stale.disabled,false);
  pet.feedGuard = "new";
  stale.onclick();
  assert.deepEqual(sent,[]);
  a.info.sync(data);
  choose();
  find("出战").onclick();
  assert.deepEqual(sent,[[0,"battle:new"]]);
});

test("139: stale points after confirmation never spend another point", t => {
  const {a,data,sent,find} = stwProfileFixture(t,"人物与宠物");
  globalThis.confirm = () => { data.status.points--; return true; };
  const add = find("腕 加一点","aria-label");
  add.onclick();
  assert.deepEqual(sent,[]);
  globalThis.confirm = () => true;
  add.onclick();
  assert.deepEqual(sent,[]);
  a.info.sync(data);
  add.onclick();
  add.onclick();
  assert.deepEqual(sent,[1]);
});

test("169: growth rows map HP last on wire, first in sheet, invalidate stale forecasts", t => {
  const {find,sent} = stwProfileFixture(t,"成长率");
  const cell = name => find(name,"aria-label");
  assert.equal(cell("初始状态耐力").value,"10");
  assert.equal(cell("成长率耐力").textContent,"4.50");
  cell("预测状态等级").value = "12";
  find("预测").onclick();
  assert.equal(cell("预测状态耐力").textContent,"60");
  find("计算").onclick();
  assert.equal(cell("成长率耐力").textContent,"5.00");
  const start = cell("初始状态等级");
  start.value = "2";
  start.oninput();
  find("计算").onclick();
  assert.equal(cell("预测状态耐力").textContent,"—");
  assert.deepEqual(sent,[]);
});

test("169: a saved forecast retains observed rates, records never contain action tokens", t => {
  const store = new Map(), previous = Object.getOwnPropertyDescriptor(globalThis,"localStorage");
  Object.defineProperty(globalThis,"localStorage",{configurable:true,value:{
    getItem:k=>store.get(k) ?? null, setItem:(k,v)=>store.set(k,v),
  }});
  t.after(()=>{
    if (previous) Object.defineProperty(globalThis,"localStorage",previous);
    else delete globalThis.localStorage;
  });
  const {find,sent} = stwProfileFixture(t,"成长率");
  find("保存").onclick();
  const record = store.get("session.stw.growth");
  assert.equal(JSON.parse(record).length,1);
  assert.equal(record.includes("pet-1"),false);
  find("清空").onclick();
  const saved = find("已存成长记录","aria-label");
  saved.value = "0";
  saved.onchange();
  assert.equal(find("成长率耐力","aria-label").textContent,"4.50");
  find("删除").onclick();
  assert.equal(store.get("session.stw.growth"),"[]");
  assert.deepEqual(sent,[]);
});

test("140: necklaces require a pet and an explicit choice, detached menus cannot act", t => {
  const {a,data,item,find,sent} = stwProfileFixture(t,"装备道具");
  Object.assign(item,{necklaceId:"charm",necklace:[0,2,0,0],fieldHPKey:""});
  a.info.sync(data);
  const row = find("[45] 药");
  stwDoubleClick(row);
  assert.equal(find("给1·小蓝"),undefined);
  assert.deepEqual(sent,[]);
  row.oncontextmenu({preventDefault(){}});
  assert.equal(find("自己使用"),undefined);
  assert.equal(find("队友2·乙"),undefined);
  const target = find("给1·小蓝");
  a.info.close();
  target.onclick();
  assert.deepEqual(sent,[]);
});

test("188: preparation binds materials, skills and pet through the end of the animation", t=>{
  const {assist:a} = journeyPanel(t);
  const field={floor:1,self:{id:20}}, calls=[], connection={};
  const pet={hp:40,feedGuard:"id",skills:[{id:200,name:"合成"}]};
  const inventory={gold:10,items:[9,53].map(slot=>({slot,pile:1,flags:2,guard:"g",instance:"s"+slot,name:"材料"}))};
  a.key="test"; a.entered=a.requested=true;
  Object.assign(a.host,{state:()=>({field}),details:()=>({pets:{pets:[pet]},inventory}),
    teamReady:()=>true,guardConnection:()=>connection,placeGold:n=>calls.push(n),
    startMix:(_p,_s,items,check)=>calls.push([items.map(it=>it.slot),check])});
  const find=code=>stwFindNode(a.panel,"188-"+code,"data-stw");
  const root=stwFindNode(a.panel,"stw-workshop","class");
  a.togglePanel(true);a.selectPage("secondary");a.syncWorkshop();
  assert.equal(root.tag,"div");
  for (const slot of [9,53]) {const x=find("slot-"+slot);x.checked=true;x.onchange();}
  find("1086").onclick();
  assert.equal(calls.length,1);
  const [slots,valid]=calls[0];
  assert.deepEqual(slots,[9,53]);
  assert.equal(valid(),true);
  inventory.items[1].instance="changed";
  assert.equal(valid(),false);
  inventory.items[1].instance="s53";
  pet.feedGuard="different";
  assert.equal(valid(),false);
  const gold=stwFindNode(root,"放置石币数量","aria-label");
  for (const n of [0,1.3,10,11,9]) {gold.value=String(n);find("1204").onclick();}
  assert.deepEqual(calls.slice(1),[9]);
  field.floor=2; gold.value="5";find("1204").onclick();
  assert.equal(calls.length,2);
  a.syncWorkshop();
  assert.equal(gold.value,"");
  assert.equal(find("1086").disabled,true);
  assert.equal(find("slot-53").checked,false);
});

test("169: two-step move checks both tiles, forbids detours and respects task ownership", t=>{
  const {a,find}=stwProfileFixture(t,"成长率");
  const field={self:{id:1,x:10,y:20},plainWalkable:()=>true,findPath:()=>[6,6]};
  a.host.state=()=>({field});
  a.host.directions[6]=[1,1];
  const right=find("向右走两步","aria-label");
  a.serverTask={};
  right.onclick();
  assert.equal(field.target,undefined);
  a.serverTask=null;
  field.plainWalkable=x=>x!==11;
  right.onclick();
  assert.equal(field.target,undefined);
  field.plainWalkable=()=>true;
  field.findPath=()=>[5,7];
  right.onclick();
  assert.equal(field.target,undefined);
  field.findPath=()=>[6,6];
  right.onclick();
  assert.deepEqual(field.target,[12,22]);
});

test("187: a waiting fighter can be selected for an empty slot, never a mount or resting pet", t=>{
  const {assist:a}=journeyPanel(t);
  const pets={battle:-1,ride:1,pets:["standby","standby","rest"].map((state,slot)=>({slot,state,hp:20,name:"宠"+slot,feedGuard:"p"+slot}))};
  const sent=[];
  a.key="session";
  Object.assign(a.host,{details:()=>({pets}),petState:(...args)=>sent.push(args)});
  a.selectPage("report");
  const select=a.fighterChoice;
  assert.deepEqual(select.children.slice(1).map(o=>o.disabled),[false,true,true,true,true]);
  select.value="0";select.onchange();
  assert.deepEqual(sent,[]);
  a.reportFighter.checked=true;a.reportFighter.onchange();
  assert.equal(a.careSession.lock,"p0");
  assert.deepEqual(sent,[]);
});

test("186: successful route progress and contract totals are separate, pauses and errors stay visible",t=>{
  const {assist:a}=journeyPanel(t);
  a.togglePanel(true);
  const send=(state,detail)=>a.reportTask({id:"road",title:"前往渔村",state,detail});
  send("paused","需要补给");
  assert.equal(a.panelStatus.hidden,false);
  send("done","已到站 · 契约相符 1/3");
  assert.equal(a.panelStatus.hidden,true);
  assert.equal(a.contractResult.textContent,"前往渔村 · 契约相符 1/3");
  a.selectPage("script");
  assert.ok(stwFindNode(a.routeFields,"当前指令：已到站"));
  send("error","无法到达");
  assert.equal(a.panelStatus.hidden,false);
  assert.equal(a.contractResult.hidden,true);
});

test("187: settlement belongs to the pet present at battle start, not the next occupant",t=>{
  const {assist:a}=journeyPanel(t);
  const pets={battle:0,ride:-1,pets:[{name:"原宠",level:7,exp:300,nextExp:420,hp:11,maxHp:25,feedGuard:"id1"}]};
  a.key="session";
  a.host.details=()=>({status:{name:"行者",level:9,exp:90,nextExp:101},pets});
  a.selectPage("report");
  a.battleStarted({wild:true},false);
  a.reportBattleEnd({result:"win",exp:8,pets:[{exp:3}]});
  a.syncQuickReport();
  assert.match(a.reportStats[0].textContent,/经验还欠:11\n当前得到:8/);
  assert.match(a.reportStats[1].textContent,/经验还欠:120\n当前得到:3/);
  pets.pets[0]={...pets.pets[0],name:"替补",feedGuard:"id2"};
  a.syncQuickReport();
  assert.match(a.reportStats[1].textContent,/替补[\s\S]*当前得到:0/);
});

for (const late of [false,true]) test("187: leveling updates the displayed gain once, Pets after finish="+late,t=>{
  const {assist:a}=journeyPanel(t);
  const pets={t:"Pets",battle:0,ride:-1,pets:[{name:"小宠",level:7,hp:25,feedGuard:"p7"}]};
  a.key="session";
  a.host.details=()=>({pets});
  const level=()=>{
    pets.pets[0]={...pets.pets[0],level:8,feedGuard:"p8"};
    a.questProgressChanged(pets);
  };
  a.battleStarted({wild:true},false);
  if (!late) level();
  a.reportBattleEnd({result:"win",pets:[{name:"小宠",exp:30,level:8,levelUp:1}]});
  if (late) level();
  a.selectPage("report");
  assert.match(a.reportStats[1].textContent,/当前得到:30/);
  pets.pets[0]={...pets.pets[0],feedGuard:"other"};
  a.questProgressChanged(pets);
  a.syncQuickReport();
  assert.match(a.reportStats[1].textContent,/当前得到:0/);
});

test("139: title buttons open settings without spending an attribute point", t=>{
  const {a,find,sent}=stwProfileFixture(t,"人物与宠物");
  assert.equal(find("腕 加一点","aria-label").textContent,"腕");
  assert.equal(find("小蓝 · 宠物操作","aria-label").textContent,"〖休息〗");
  find("设").onclick();
  assert.equal(a.settingsPage,"points");
  assert.deepEqual(sent,[]);
});
test("140: slot zero unequips only with room, including a hole on the third page", t=>{
  const {a,data,find,sent}=stwProfileFixture(t,"装备道具");
  a.host.itemMove=(...args)=>sent.push(args);
  data.inventory.items=[{guard:"g",name:"帽"},...Array.from({length:45},(_,i)=>({slot:i+9,name:"物品",guard:"b"+i}))];
  a.info.sync(data);
  stwDoubleClick(find("[1] 帽"));
  assert.deepEqual(sent,[]);
  data.inventory.items.pop();
  a.info.sync(data);
  stwDoubleClick(find("[1] 帽"));
  assert.deepEqual(sent,[[0,-1,"g"]]);
});

test("186: a report landing while a button is held cannot flip the press", t=>{
  const {assist:a}=journeyPanel(t);
  a.togglePanel(true);
  a.selectPage("script");
  for(const pause of [stwFindNode(a.routeFields,"暂停"), a.panelPause, a.pauseButton]) {
    const actions=[];
    a.host.controlTask=c=>actions.push(c.action);
    const send=(state,pauseKind)=>a.reportTask({id:"road",title:"前往渔村",state,pauseKind,detail:"前往 (13,0)"});
    const press=(from,to)=>{ send(...from); pause.onpointerdown(); send(...to); pause.onclick({detail:1}); return actions.splice(0).join(); };
    const running=["running"], stopped=["paused","user"];
    assert.equal(press(running,stopped),"");
    assert.equal(press(stopped,running),"");
    assert.equal(press(running,running),"pause");
    assert.equal(press(stopped,stopped),"resume");
    // The label now shown is the one a new press, or the keyboard, acts on.
    send(...running); pause.onpointerdown(); send(...stopped);
    pause.onclick({detail:0});
    assert.equal(actions.splice(0).join(),"resume");
  }
  const actions=[];
  a.host.controlTask=c=>actions.push(c.action);
  const sig=pauseKind=>a.reportTask({id:"road",title:"席格",state:"paused",pauseKind,detail:"缺黑旗"});
  sig("sig_flag"); a.sigButton.onpointerdown(); sig("sig_hunting"); a.sigButton.onclick({detail:1});
  assert.deepEqual(actions,[]);
  a.sigButton.onpointerdown(); a.sigButton.onclick({detail:1});
  sig("sig_flag"); a.sigButton.onpointerdown(); a.sigButton.onclick({detail:1});
  assert.deepEqual(actions,["sig-flag-stop","sig-flag-start"]);
});

test("186: a key held across a report cannot flip the press either", t=>{
  const {assist:a}=journeyPanel(t);
  a.togglePanel(true);
  a.selectPage("script");
  const actions=[], sent=()=>actions.splice(0).join();
  a.host.controlTask=c=>actions.push(c.action);
  const send=(state,pauseKind)=>a.reportTask({id:"road",title:"席格",state,pauseKind,detail:"前往 (13,0)"});
  const [running,stopped,flag,hunting]=[["running"],["paused","user"],["paused","sig_flag"],["paused","sig_hunting"]];
  const pairs=[...[stwFindNode(a.routeFields,"暂停"),a.panelPause,a.pauseButton].map(b=>[b,running,stopped,"pause","resume"]),
    [a.sigButton,flag,hunting,"sig-flag-start","sig-flag-stop"]];
  // The browser clicks after Space goes up, but while Enter goes down.
  const down=(b,key,repeat=false)=>{
    let click=key==="Enter";
    b.onkeydown({key,repeat,preventDefault(){ click=false; }});
    if(click) b.onclick({detail:0});
  };
  const up=(b,key)=>{ b.onkeyup({key}); if(key===" ") b.onclick({detail:0}); };
  for(const [b,...both] of pairs) for(const [from,to,does,then] of [both,[both[1],both[0],both[3],both[2]]]) {
    send(...from); down(b," "); down(b," ",true); send(...to); down(b," ",true); up(b," ");
    assert.equal(sent(),"");
    down(b," "); up(b," ");
    assert.equal(sent(),then);
    send(...from); down(b," "); up(b," ");
    assert.equal(sent(),does);
    down(b,"Enter"); down(b,"Enter",true); send(...to); down(b,"Enter",true); up(b,"Enter");
    assert.equal(sent(),does);
    // Left without a click, the key is forgotten; a click with no key acts as shown.
    send(...from); down(b," "); b.onblur(); send(...to); b.onclick({detail:0});
    assert.equal(sent(),then);
    // Still held when the focus comes back, it repeats: not a new press.
    for(const key of [" ","Enter"]) for(const end of [to,from]) {
      send(...from); down(b,key); sent(); b.onblur(); send(...end); down(b,key,true); down(b,key,true); up(b,key);
      assert.equal(sent(),"");
      down(b,key); up(b,key);
      assert.equal(sent(),end===to?then:does);
    }
  }
});

test("186: a finger and a key down on one button send one command", t=>{
  const {assist:a}=journeyPanel(t);
  a.togglePanel(true);
  a.selectPage("script");
  const actions=[], sent=()=>actions.splice(0).join();
  a.host.controlTask=c=>actions.push(c.action);
  const send=(state,pauseKind)=>a.reportTask({id:"road",title:"席格",state,pauseKind,detail:"前往 (13,0)"});
  const [running,stopped,flag,hunting]=[["running"],["paused","user"],["paused","sig_flag"],["paused","sig_hunting"]];
  const pairs=[...[stwFindNode(a.routeFields,"暂停"),a.panelPause,a.pauseButton].map(b=>[b,running,stopped,"pause","resume"]),
    [a.sigButton,flag,hunting,"sig-flag-start","sig-flag-stop"]];
  const key=(b,key)=>b.onkeydown({key,repeat:false,preventDefault(){}}), up=(b,key)=>b.onkeyup({key});
  const presses={ // each a whole press while the other is still down
    Enter:b=>{ key(b,"Enter"); b.onclick({detail:0}); up(b,"Enter"); },
    Space:b=>{ key(b," "); up(b," "); b.onclick({detail:0}); },
    reader:b=>b.onclick({detail:0}),
  };
  for(const [b,...both] of pairs) for(const [from,to,does,then] of [both,[both[1],both[0],both[3],both[2]]]) {
    // The report may come before the second press, never, or be answered before the first lets go.
    for(const [name,press] of Object.entries(presses)) for(const [mid,want,end] of [[to,then,to],[from,does,from],[to,then,from]]) {
      send(...from); b.onpointerdown(); send(...mid); press(b);
      assert.equal(sent(),want,name);
      send(...end); b.onclick({detail:1});
      assert.equal(sent(),"",name+" let go");
      send(...from); b.onpointerdown(); b.onclick({detail:1});
      assert.equal(sent(),does,name+" anew");
    }
    for(const [mid,want,end] of [[to,then,to],[from,does,from],[to,then,from]]) {
      send(...from); key(b," "); send(...mid); b.onpointerdown(); b.onclick({detail:1});
      assert.equal(sent(),want);
      send(...end); up(b," "); b.onclick({detail:0});
      assert.equal(sent(),"");
      presses.Space(b);
      assert.equal(sent(),end===from?does:then);
    }
    // A press that never became a click does not use up the other's.
    send(...from); b.onpointerdown(); key(b," "); send(...to); up(b," "); b.onclick({detail:0});
    assert.equal(sent(),"");
    b.onclick({detail:1});
    assert.equal(sent(),"");
  }
});

test("186: a click the browser drops after Space leaves nothing behind", async t=>{
  const {assist:a}=journeyPanel(t);
  a.togglePanel(true);
  const actions=[], b=a.pauseButton;
  a.host.controlTask=c=>actions.push(c.action);
  const send=state=>a.reportTask({id:"road",title:"前往渔村",state,pauseKind:"user",detail:"前往 (13,0)"});
  send("running"); b.onkeydown({key:" "}); send("paused"); b.onkeyup({key:" "});
  await new Promise(done=>setTimeout(done,5));
  b.onclick({detail:0});
  assert.deepEqual(actions,["resume"]);
});
