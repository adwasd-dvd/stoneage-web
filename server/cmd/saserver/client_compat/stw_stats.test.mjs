import assert from "node:assert/strict";
import { test } from "node:test";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const modules = process.env.STONEAGE_ASSIST_MODULES;
const { FieldAssist, clearStwStats, startStwStats, settleStwStats, resetStwStats, formatStwStats, syncStwStats } =
  await import(modules ? pathToFileURL(join(modules, "assist.js")) : "./stw_stats.js");

test("STW stats combine normal and quick receipts, including elapsed time between fights", () => {
  const a = { key: "甲" };
  startStwStats(a, {}, false, 0);
  const first = { seq: 1, result: "win", exp: 5, pets: [{ slot: 0, exp: 4 }, { slot: 1, exp: 6 }] };
  settleStwStats(a, first, 500);
  assert.match(formatStwStats(a.stwStats.current), /不足 1 秒/);
  settleStwStats(a, { ...first, seq: 2 }, 600); // no start
  for (const seq of [2, 3]) {
    startStwStats(a, {}, true, seq * 10000);
    settleStwStats(a, first, seq * 10000 + 500); // late first receipt
    settleStwStats(a, { seq, result: seq === 2 ? "escape" : "lose" }, seq * 20000);
  }
  assert.deepEqual(a.stwStats.current, {
    start: 0, elapsed: 60000, win: 1, lose: 1, escape: 1, quick: 2, exp: 5, petExp: 10,
  });
  assert.match(formatStwStats(a.stwStats.current), /00:01:00.*3 场.*快速 2[\s\S]*人物 300 · 宠物 600/);
});

test("STW stats reject aborted, spectator, PvP and unnumbered results", () => {
  const a = { key: "甲" };
  for (const message of [{ watch: true }, { pvp: true }]) {
    startStwStats(a, message, false);
    settleStwStats(a, { seq: 1, result: "win", exp: 900 });
  }
  for (const receipt of [null, { result: "win" }, { seq: 0, result: "win" }, { seq: 1, result: "watch" }]) {
    startStwStats(a, {}, false);
    settleStwStats(a, receipt);
  }
  assert.equal(a.stwStats.current, null);
  assert.equal(a.stwStats.seq, 0);
});

test("STW stats compare a frozen sample, clear mid-fight and isolate characters", () => {
  const a = { key: "甲", stwStatsView: { current: {}, previous: {}, compare: {}, reset: {} } };
  startStwStats(a, {}, true, 10);
  settleStwStats(a, { seq: 7, result: "win", pets: [{ exp: 4 }] }, 110);
  syncStwStats(a);
  assert.match(a.stwStatsView.current.textContent, /宠物 4/);
  resetStwStats(a, true);
  assert.equal(a.stwStatsView.previous.hidden, false);
  assert.equal(a.stwStatsView.compare.disabled, true);
  startStwStats(a, {}, false, 120);
  settleStwStats(a, { seq: 7, result: "win", exp: 50 }, 130);
  assert.equal(a.stwStats.current, null);
  settleStwStats(a, { seq: 8, result: "win", exp: 15 }, 220);
  assert.equal(a.stwStats.current.exp, 15);
  assert.equal(a.stwStats.previous.exp, 0);
  startStwStats(a, {}, true, 230);
  resetStwStats(a);
  settleStwStats(a, { seq: 9, result: "win", exp: 50 }, 260);
  assert.equal(a.stwStats.current, null);
  assert.equal(a.stwStatsView.previous.textContent, "");
  assert.equal(a.stwStatsView.reset.disabled, true);
  startStwStats(a, {}, false);
  a.key = "乙";
  settleStwStats(a, { seq: 10, result: "win" });
  assert.equal(a.stwStats.current, null);
  startStwStats(a, {}, true);
  settleStwStats(a, { seq: 1, result: "win", exp: 2 });
  assert.equal(a.stwStats.current.exp, 2);
  clearStwStats(a);
  assert.equal(a.stwStats.seq, 0);
});

// The compatibility run loads the final joined module, so exercise its hooks
// as well as the deterministic counters above.
if (modules) test("STW stats wait for playback, count once and outlive the 20-row quick log", () => {
  const a = new FieldAssist(null, {});
  a.character("甲");
  a.policy.combatLog = true;
  a.battleStarted({}, true);
  a.combat.pending.push({ roster: new Map(), turn: 1, action: { text: "最后一击" } });
  const first = { seq: 1, result: "win", exp: 3 };
  a.reportBattleEnd(first);
  a.tickBattleLog(100);
  assert.equal(a.stwStats.current, null);
  a.tickBattleLog(150);
  assert.equal(a.stwStats.current.exp, 3);
  a.policy.combatLog = false;
  for (let seq = 2; seq <= 22; seq++) {
    a.battleStarted({}, true);
    a.reportBattleEnd({ seq, result: "win", exp: 1 });
  }
  a.battleStarted({}, false);
  a.reportBattleEnd({ seq: 23, result: "escape" });
  a.reportBattleEnd({ seq: 23, result: "escape" });
  assert.equal(a.quickHistory.length, 20);
  assert.equal(a.stwStats.current.quick, 22);
  assert.equal(a.stwStats.current.exp, 24);
  assert.equal(a.stwStats.current.escape, 1);
  a.character("乙");
  assert.equal(a.stwStats.current, null);
  assert.equal(a.stwStats.seq, 0);
});
