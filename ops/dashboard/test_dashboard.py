from contextlib import closing
import importlib.util
import io
import json
from pathlib import Path
import sqlite3
from tempfile import TemporaryDirectory
import time
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("dashboard_server", Path(__file__).with_name("server.py"))
dashboard = importlib.util.module_from_spec(spec)
spec.loader.exec_module(dashboard)


class MemoryHandler(dashboard.Handler):
    def setup(self):
        self.rfile = io.BytesIO(self.request)
        self.wfile = io.BytesIO()

    def finish(self):
        self.response = self.wfile.getvalue()

    def log_message(self, fmt, *args):
        pass


class DashboardTest(unittest.TestCase):
    def test_training_progress_uses_flat_live_population(self):
        import shutil
        import subprocess
        node = shutil.which("node")
        if not node:
            self.skipTest("node unavailable")
        source = Path(__file__).with_name("app.js").read_text()
        fn = source[source.index("function trainingProgress("):source.index("function renderTrainingProgress(")]
        script = fn + """
const live = {updated:1000, lines:[{resident_count:2, human_players:[{LastBattleXPAt:999}]},
                                   {resident_count:3}]};
const residents = [700,699,1000,1001,undefined].map((time, i) => ({
  Profile:String(i), LastBattleXPAt:time,
  TrainingWait:i < 3 ? {reason:i ? "背包" : "路线", checks:[{},{}]} : undefined
}));
const valid = trainingProgress({live,residents});
console.log(JSON.stringify([
  valid.earned.map(a => a.Profile), valid.waiting.map(a => a.Profile), valid.reasons,
  trainingProgress({live,residents:residents.slice(1)}),
  trainingProgress({live,residents:residents.map(() => residents[0])}),
  trainingProgress({live:{...live, updated:null},residents}),
  trainingProgress({residents}), trainingProgress(null),
  trainingProgress({live:{updated:1000,lines:[{resident_count:0}]},residents:[]})
]));
"""
        result = json.loads(subprocess.check_output([node, "-e", script], text=True))
        self.assertEqual(result[:3], [["0", "2"], ["0", "1", "2"], [["背包", 2], ["路线", 1]]])
        self.assertEqual(result[3:-1], [None] * 5)
        self.assertEqual(result[-1], {"earned": [], "waiting": [], "reasons": []})

    def script_help_card_prelude(self):
        import re
        import shutil
        node = shutil.which("node")
        if not node:
            self.skipTest("node unavailable")
        source = Path(__file__).with_name("app.js").read_text()
        self.assertIn("...scriptHelpCards(lines)", source)
        fn = re.search(r"\nfunction scriptHelpCards\(.*?\n}\n", source, re.S).group()
        return node, "const metricCard = (...parts) => parts.join(' '), number = String;" + fn

    def test_script_help_choice_replies(self):
        import subprocess
        node, prelude = self.script_help_card_prelude()
        script = prelude + """
const pending = {requested:1, valid:0, selected:0, executed:0, advanced:0};
const row = {...pending, requested:3, valid:2};
const stale = {requested:1, keep:0, check:0, retry:0, executed:0, advanced:0,
               model_keep:0, model_check:1, model_retry:0};
const reviewed = {...stale, requested:3, keep:1, check:1, model_keep:2};
const line = (player, resident, group) => ({script_help:{
  player, resident, player_paths:{with_retry:group},
  resident_paths:{without_retry:group},
}});
const activity = {script_help:{player:pending, resident:row, interpreter_choices:{activity:reviewed}}};
console.log(JSON.stringify([
  scriptHelpCards([
    line(pending, pending, stale),
    line(row, row, reviewed),
    line(row, row, {...reviewed, model_check:undefined}),
    activity,
  ]),
  scriptHelpCards([
    line(row, row, {...reviewed, model_keep:0}),
    line(row, row, {...reviewed, model_check:null}),
    line(pending, pending, {...stale, model_retry:1}),
    line(pending, pending, {...stale, model_check:0, model_retry:undefined}),
    line(pending, pending, {...stale, model_check:0}),
    {script_help:{player:pending, resident:{...pending, requested:2},
                  interpreter_choices:{npc:{...stale, requested:2, model_retry:1}}}},
  ]),
]));
"""
        (player, resident), invalid = json.loads(subprocess.check_output([node, "-e", script], text=True))
        for card, label in ((player, "共享辅助路径"), (resident, "共享辅助路径未提供重试")):
            self.assertIn(label + "诊断回复（2/4 线）请求 4，模型返回维持 2、检查 2，复核通过维持 1、检查 1", card)
            self.assertIn("（3/4 线）请求 7，复核后维持 2、检查 2", card)
        self.assertIn("解释器活动诊断回复（1/4 线）请求 3，模型返回维持 2、检查 1，复核通过维持 1、检查 1", resident)
        self.assertNotIn("诊断回复", "".join(invalid))

    def test_script_help_cards(self):
        import subprocess
        node, prelude = self.script_help_card_prelude()
        script = prelude + """
const idle = {requested:0, valid:0, selected:0, executed:0, advanced:0};
const preview = {...idle, requested:1, valid:1, selected:1};
const done = {...preview, executed:1, advanced:1, guide:{requested:1, advanced:1}};
const line = (player, resident, extra) => ({script_help:{player, resident, ...extra}});
const wait = (n, sent) => ({routing:{shared_budget_waits:n, shared_budget_sent:sent}});
const fill = {...preview, guide:{requested:1, advanced:0, fill:1}};
const retry = {...done, guide:{...done.guide, retry:1, executed:1}};
const checks = {...idle, requested:3, valid:2, guide:{requested:3, advanced:0, keep:1, check:1}};
const skips = {already_asked:0, disabled:0, ledger:0, cooldown:0, expired:0,
  unsupported:0, provider:0, planning:0, busy:0, shared_budget:0, actor_budget:0};
const offered = {requested:1, keep:0, check:0, retry:1};
const diagnosis = {requested:2, keep:1, check:1, retry:0};
const both = {with_retry:offered, without_retry:diagnosis};
const all = {...preview, requested:3, valid:3};
const history = (row, advanced) => ({...row, with_feather_proof:1,
  ...(advanced ? {advanced_with_feather_proof:advanced} : {}),
  guide:{...row.guide, exchange_requested:1, exchange_advanced:advanced}});
const interpreter = {activity:diagnosis, npc:diagnosis, path_without_retry:diagnosis, path_with_retry:offered};
const timeout = {...idle, requested:1, timeout:1, handback:1};
const entry = (player, player_offers, player_attempts) =>
  line(player, idle, {routing:{player_offers, player_attempts}});
const route = (routing, resident = idle) => line(idle, resident, {routing});
const exchange = (row, usage = row.guide) => ({...history(row, row.advanced), exchange_guide:usage});
const pending = {...idle, requested:1, guide:{requested:1, advanced:0}};
const proof = (row, usage = row.guide) => ({...history(row, row.advanced), feather_proof:usage});
const warning = row => ({...proof(row), forum_fare_warning:row.guide});
const peer = row => ({...proof(row), forum_feather_use:row.guide});
const plain = {...pending, guide:{...pending.guide, exchange_requested:0, exchange_advanced:0}};
const fare = {...plain, forum_fare_warning:pending.guide};
const use = {...plain, forum_feather_use:pending.guide};
const flight = {...plain, with_feather_proof:1, feather_proof:pending.guide};
const legacy = history(pending, 0);
const inconsistent = exchange(pending, {requested:1, advanced:0, check:1});
const split = (extra, part) => ({
  ...preview, requested:2, valid:2, selected:2, executed:1, advanced:1,
  guide:{requested:2, advanced:1, retry:1, fill:1, executed:1,
    exchange_requested:1, exchange_advanced:part.advanced, ...extra},
  exchange_guide:part,
});
const mixedGuide = guide => ({...preview, requested:2, valid:2, selected:2, executed:1, advanced:1, guide});
const path = (executed, advanced) => ({...offered, executed, advanced});
const paths = (shared, direct) => ({
  player_paths:{with_retry:shared}, resident_paths:{with_retry:shared},
  interpreter_choices:{path_with_retry:direct},
});
const returned = (model_retry, more) => ({...path(0, 0), retry:0, model_retry, ...more});
const twice = {...done, requested:2, valid:2, selected:2, executed:2};
const quote = {requested:1, keep:0, check:0, model_fill:1, fill:0, started:0, paid:0, executed:0, advanced:0};
const paid = {...quote, fill:1, started:1, paid:1};
const settled = {...paid, executed:1, advanced:1};
const reduced = {...paid, reduced_resumed:1, reduced_advanced:1, reduced_paused:0};
const paused = {...reduced, reduced_advanced:0, reduced_paused:1};
const oneReply = {...pending.guide, fill_offered:1, model_fill:1};
const twoOffers = {...pending, requested:2, guide:{...oneReply, requested:2, fill_offered:2}};
const zero = {retry_executed:0, retry_advanced:0, fill_executed:0, fill_advanced:0};
const byRetry = {...zero, retry_executed:1, retry_advanced:1};
const byFill = {...zero, fill_executed:1, fill_advanced:1};
const confirmed = {...oneReply, fill:1};
const fillPart = {...confirmed, ...byFill, executed:1, advanced:1};
const combo = {...byFill, fill_offered:1, model_fill:1};
const together = split(combo, fillPart);
const pendingFill = {...fill, guide:{...confirmed, ...zero}};
const badSplit = split({...combo, ...byRetry}, fillPart); // negative fill in the remainder
const wrong = fields => warning({...done, guide:{...fillPart, ...fields}});
const retryReply = {fill_offered:0, model_fill:0, retry_offered:1, model_retry:1};
const stale = {...pending.guide, ...retryReply, ...zero};
const arrived = {...retry.guide, ...retryReply, ...byRetry};
const withRetry = (row, fields) => ({...row, guide:{...row.guide, ...fields}});
const stalePair = {...pending, requested:2, guide:{...stale, requested:2, retry_offered:2}};
const diagnostic = {...pending.guide, ...retryReply, retry_offered:0, model_retry:0, model_keep:1, model_check:0};
const diagnosed = withRetry(checks, {...diagnostic, ...checks.guide, model_keep:2, model_check:1});
const signal = fields => warning(withRetry(pending, {...diagnostic, ...fields}));
console.log(JSON.stringify([
  scriptHelpCards([
    line(exchange(diagnosed, diagnostic), exchange(diagnosed, {...diagnostic, model_keep:0, model_check:1})),
    line(checks, {...exchange(diagnosed, {...diagnostic, model_check:undefined}),
                  travel_reference:{...diagnosed.guide, fill_offered:3}}),
  ]),
  scriptHelpCards([
    line(signal({}), signal({model_check:null})),
    line(signal({model_keep:0}), signal({model_check:1})),
    line(warning(checks), signal(retryReply)),
    line(warning(pending), signal({fill_offered:1, model_fill:1})),
  ]),
  scriptHelpCards([
    line(exchange(stalePair, stale), exchange({...stalePair, guide:{...stale, requested:2}}, {...stale, model_retry:0})),
    line(exchange(withRetry(retry, arrived)), exchange(stalePair, {...stale, retry_offered:0})),
    line(exchange(withRetry(retry, {...retry.guide, ...byRetry, fill_offered:0, model_fill:0})),
         exchange(stalePair, {...stale, model_retry:undefined})),
  ]),
  scriptHelpCards([
    line(warning(withRetry(pending, stale)), warning(withRetry(pending, {...stale, model_retry:null}))),
    line(warning(withRetry(retry, arrived)), warning(withRetry(retry, {...arrived, model_retry:0}))),
    line(warning(pending), warning(withRetry(pending, {...stale, retry_offered:true}))),
    line(warning(withRetry(pending, {...stale, model_retry:0})), warning(withRetry(pending, {...stale, fill_offered:1}))),
    line(warning(withRetry(pending, {...stale, model_retry:2})),
         warning(withRetry(checks, {...retryReply, fill_offered:1, model_fill:1}))),
  ]),
  scriptHelpCards([
    line(together, badSplit),
    line(exchange(pendingFill), exchange(fill)), // preview and old report
    line(split({...combo, ...byRetry}, {...confirmed, ...zero}), split(combo, confirmed)),
  ]),
  scriptHelpCards([
    line({...wrong({}), feather_price_conflict:fillPart, feather_needs_recheck:fillPart},
         {...wrong({fill_advanced:0}), feather_price_conflict:pending.guide}),
    line(wrong({fill_executed:null}), wrong({retry_advanced:1})),
    line(wrong({retry_executed:undefined}), wrong(byRetry)),
    line(wrong({fill_advanced:true}), wrong({fill_executed:0})),
  ]),
  scriptHelpCards([
    line(exchange(twoOffers, oneReply), exchange({...pending, guide:{...oneReply, model_fill:0}}, oneReply)),
    line(exchange(twoOffers, {...oneReply, model_fill:0}), exchange(twoOffers, pending.guide)),
  ]),
  scriptHelpCards([
    line({...warning({...pending, guide:oneReply}), feather_price_conflict:oneReply},
         {...exchange({...fill, guide:confirmed}), feather_needs_recheck:confirmed}),
    line(warning({...pending, guide:{...pending.guide, fill_offered:1, model_fill:0}}),
         exchange({...pending, guide:{...pending.guide, fill_offered:1, model_fill:1}})),
    line(warning(fill), exchange(fill)),
    line(warning({...pending, guide:{...pending.guide, fill_offered:1, model_fill:null}}),
         exchange({...fill, guide:{...fill.guide, fill_offered:1, model_fill:0}})),
    line(warning({...pending, guide:{...pending.guide, fill_offered:0, model_fill:1}}),
         exchange({...retry, guide:{...retry.guide, fill_offered:1, model_fill:1}})),
    line(warning({...checks, guide:{...checks.guide, fill_offered:3, model_fill:2}}),
         exchange({...pending, guide:{...pending.guide, model_fill:1}})),
  ]),
  scriptHelpCards([
    line({...pending, travel_reference:{...oneReply, ...zero}}, {...preview, travel_reference:{...confirmed, ...zero}},
         {player_fills:quote, resident_fills:paid}),
    line({...preview, travel_reference:{...confirmed, ...zero}}, {...pending, travel_reference:fillPart},
         {player_fills:{...quote, fill:1}, resident_fills:{...quote, model_fill:0}}),
    line({...twice, travel_reference:fillPart}, {...done, travel_reference:fillPart},
         {...paths(path(1,0)), player_fills:settled, resident_paths:undefined, resident_fills:settled}),
    line(done, done), // old line
    line(done, done, {...paths(path(1,1)), player_fills:settled, resident_fills:settled}), // double allocation
    line(preview, preview, {player_fills:{...paid, started:0}, resident_fills:{...paid, model_fill:0}}),
    line(preview, preview, {player_fills:{...paid, paid:true}, resident_fills:{...paid, paid:undefined}}),
    line(done, done, {player_fills:{...settled, paid:0}, resident_fills:{...settled, advanced:0}}),
    line(preview, preview, {player_fills:reduced, resident_fills:paused}),
    line(preview, preview, {player_fills:{...reduced, reduced_paused:1}, resident_fills:{...paused, reduced_advanced:true}}),
    line(done, preview, {player_fills:{...reduced, ...settled}, resident_fills:{...paused, reduced_paused:undefined}}),
  ]),
  scriptHelpCards([
    line(pending, {...idle, requested:2}, paths(returned(1), returned(0))),
    line(done, twice, paths(returned(1, path(1, 1)), returned(1, path(1, 0)))),
    line(done, done, paths(path(1, 1))), // predates model reply counts
    line(done, done, paths(returned(0, path(1, 1)))), // more adoptions than replies
    line(pending, pending, paths(returned(true))),
    line(pending, pending, paths(returned(2))),
    line({...idle, requested:1, valid:1}, idle, paths(returned(1, {check:1}))),
    line(done, idle, paths(returned(1, {...path(1, 1), advanced:2}))),
  ]),
  scriptHelpCards([
    line(preview, {...twice, executed:1}, paths(path(0, 0), path(1, 1))),
    line(done, twice, paths(path(1, 1), path(1, 0))),
    line(done, done, paths(offered)), // legacy, no outcomes
    line(done, done, paths(path(1, undefined))),
    line(done, done, paths(path(true, 1))),
    line(done, done, paths(path(0, 1))),
    line(done, twice, paths(path(1, 0), path(1, 1))), // player remainder impossible
    line(idle, twice, paths(path(1, 1), path(1, 1))), // combined advances exceed total
    line(idle, {...twice, executed:1}, {interpreter_choices:{path_with_retry:path(0, 0)}}),
  ]),
  scriptHelpCards([
    line(mixedGuide(retry.guide), mixedGuide(fill.guide)),
    line(mixedGuide(done.guide), mixedGuide(undefined)),
    line(mixedGuide({...retry.guide, executed:0}), mixedGuide({...fill.guide, fill:2})),
    line(fill, retry),
  ]),
  scriptHelpCards([
    line(split({}, retry.guide), split({}, fill.guide)),
    line(split({exchange_requested:2}, retry.guide), split({}, {...fill.guide, fill:2})),
    line(exchange(fill), exchange(retry)),
    line(history(fill, 0), history(retry, 1)),
    line(fill, retry),
  ]),
  scriptHelpCards([
    line(fare, use), line(use, flight), line(flight, fare),
    line(plain, plain), line({...plain, with_feather_proof:1}, plain),
    line({...fare, forum_fare_warning:{requested:1}}, {...flight, with_feather_proof:2}),
    line({...use, forum_feather_use:{...pending.guide, keep:1}}, {...flight, feather_proof:null}),
    line(plain, fare),
  ]),
  scriptHelpCards([
    line(exchange(pending), exchange(pending)),
    line(legacy, inconsistent),
    line(inconsistent, legacy),
  ]),
  scriptHelpCards([
    line(warning(fill), peer(retry)),
    line(peer(fill), warning(retry)),
    line({...pending, forum_fare_warning:pending.guide}, {...pending, forum_feather_use:pending.guide}),
    line(proof(fill), proof(retry)),
    line({...fill, forum_fare_warning:{requested:1}, forum_feather_use:pending.guide},
      {...retry, forum_fare_warning:fill.guide, forum_feather_use:{...retry.guide, executed:null}}),
  ]),
  scriptHelpCards([
    line(proof(fill), proof(retry)),
    line(proof(pending), proof(checks, {requested:1, advanced:0, check:1})),
    line(history(fill, 0), history(retry, 1)),
    line(proof(checks), proof(retry, {...retry.guide, executed:0})),
    line(proof(fill, {...fill.guide, fill:null}), proof({...retry, requested:2, valid:2, selected:2, executed:2}, {...retry.guide, advanced:0})),
    line(proof(fill, pending.guide), {...retry, feather_proof:retry.guide}),
  ]),
  scriptHelpCards([
    line(exchange(fill), exchange(retry)),
    line(history(fill, 0), history(retry, 1)),
    line(exchange(pending), exchange(checks, {requested:1, advanced:0, check:1})),
    line(exchange(fill, {...fill.guide, fill:null}), exchange(retry, {...retry.guide, executed:0})),
    line(exchange(fill, {...fill.guide, fill:0, retry:1}), exchange(retry, {...retry.guide, advanced:0})),
    line(exchange(fill, {...fill.guide, requested:2}), exchange(checks, {requested:1, advanced:0, fill:1})),
  ]),
  scriptHelpCards([
    route({interpreter_retries:3, interpreter_item_handbacks:1}),
    route({interpreter_checks:2}),
    route({shared_checks:5, shared_waits:2}),
    route({shared_gate_pauses:1, shared_unclassified:3}),
    route({interpreter_checks:null, interpreter_retries:9, shared_checks:null, shared_waits:10}),
    route({interpreter_item_handbacks:-1, shared_gate_pauses:-1}),
    route({interpreter_checks:1, shared_checks:1}, {}),
  ]),
  scriptHelpCards([entry(idle, 1, 2), entry(idle, 2), line(idle, idle, wait(1))]),
  scriptHelpCards([entry(done, 1, 2), entry(done, 1), entry(done, 1, 0),
    entry(idle, 1, null), entry(idle, false, 2), entry(idle, 0, 1), entry({}, 1, 1)]),
  scriptHelpCards([
    line(timeout, timeout),
    line({...preview, timeout:0}, {...preview, handback:1}),
    line(done, {...done, timeout:1, handback:1}),
    line({...idle, timeout:null}, {...idle, timeout:false, handback:-1}),
    line(idle, {...idle, timeout:0, handback:0}),
  ]),
  scriptHelpCards([
    line(done, {...done, requested:9, valid:9, advanced:0},
      {interpreter_choices:interpreter, resident_paths:{without_retry:diagnosis}}),
    line(idle, checks, {interpreter_choices:{npc:diagnosis}}),
    line(done, done),
    line(done, done, {interpreter_choices:{activity:offered}}),
    line(done, preview, {interpreter_choices:{path_with_retry:offered}}),
    line(done, checks, {interpreter_choices:{npc:diagnosis}, resident_paths:{without_retry:diagnosis}}),
    line(done, checks, {interpreter_choices:{npc:{...diagnosis, retry:null}}}),
  ]),
  scriptHelpCards([
    line(history(fill, 0), history(retry, 1)),
    line(done, {...done, guide:{...done.guide, exchange_requested:1}}),
    // The only advance cannot come from outside a subset covering all requests.
    line(history(done, 0), history(fill, 1)),
    line({...done, with_feather_proof:true}, {...done, with_feather_proof:1,
      advanced_with_feather_proof:null, guide:{requested:0, advanced:0, exchange_requested:1, exchange_advanced:1}}),
  ]),
  scriptHelpCards([
    line(preview, checks, {player_paths:{with_retry:offered}, resident_paths:{without_retry:diagnosis}}),
    line(all, done, {player_paths:both}), line(done, idle),
  ]),
  scriptHelpCards([
    line(preview, done, {player_paths:{without_retry:offered}, resident_paths:both}),
    line(checks, all, {player_paths:{with_retry:offered}, resident_paths:{with_retry:{...offered, retry:true}}}),
    line(all, all, {player_paths:{...both, without_retry:null},
      resident_paths:{without_retry:{...diagnosis, check:0}}}),
    line(all, all, {player_paths:{without_retry:{...diagnosis, keep:2, check:1}},
      resident_paths:{with_retry:{...offered, retry:0, keep:1}, without_retry:diagnosis}}),
  ]),
  scriptHelpCards([{work_ledger:{model:{calls:10}}}, line(idle)]),
  scriptHelpCards([line(preview, done), line({...idle, requested:true}, preview),
    line({...preview, executed:2}, {...done, guide:{requested:1, advanced:0}})]),
  scriptHelpCards([line(idle, idle, {...wait(2),
    shared_assist_skips:{shared_budget:1, actor_budget:0},
    interpreter_skips:{shared_budget:0, actor_budget:3}})]),
  scriptHelpCards([line(idle, done, wait(2, 1)), line(idle, idle, wait(1, 1)),
    line(idle, done, wait(0, 1)), line(idle, done, wait(3, null)),
    line(idle, done, {routing:{shared_waits:4}, interpreter_skips:{shared_budget:1}})]),
  scriptHelpCards([line(fill, retry), line(done, checks), line(idle, done)]),
  scriptHelpCards([
    line({...fill, guide:{...fill.guide, fill:true}}, {...retry, guide:{...retry.guide, executed:null}}),
    line({...fill, guide:{...fill.guide, executed:1}}, {...retry, guide:{...retry.guide, executed:0}}),
    // The only selected action cannot belong to the non-guide requests.
    line({...preview, requested:2, guide:{requested:1, advanced:0, keep:1}}, done),
  ]),
  scriptHelpCards([
    line(idle, idle, {shared_assist_skips:{...skips, cooldown:2, call_limit:1},
      interpreter_skips:{...skips, expired:3, busy:1}}),
    line(idle, idle, {shared_assist_skips:{...skips, cooldown:1, ledger:2}}),
    line(idle, idle, {shared_assist_skips:{...skips, disabled:true, cooldown:8},
      interpreter_skips:{...skips, planning:-1}}),
    line(idle, idle, {shared_assist_skips:{cooldown:9},
      interpreter_skips:{...skips, busy:1.5}}),
    line(idle, idle, {shared_assist_skips:{...skips, call_limit:null}}),
    line(idle, null, {shared_assist_skips:{...skips, ledger:9}}),
  ]),
]));
"""
        (diagnostics, bad_diagnostics), (signals, bad_replies), (retry_groups, bad_groups), (retry_signals, bad_signals), (outcomes, inconsistent), (outcome_forum, invalid_forum), (split_evidence, inconsistent_evidence), (player_evidence, resident_evidence), (player_fill, resident_fill), (player_reply, resident_reply), (player_retry, resident_retry), (no_guide_preview, no_guide_done), (plain_preview, plain_done), (plain_player, plain_resident), pending_cards, (forum_player, forum_resident), (flight_preview, flight_done), (exchange_preview, exchange_done), (viewer, routed), (before, other), (sent, _), (human_timeout, returned), (player_card, interpreter), (past_preview, past_done), (paths, diagnosis), bad_paths, (idle, missing), (player, resident), (human, waiting), (_, mixed), (preview, choices), invalid, (person, skipped) = json.loads(
            subprocess.check_output([node, "-e", script], text=True))
        self.assertIn("羽毛采购或柜台资料诊断回复（1/2 线）请求 3，模型返回维持 2、检查 1，复核通过维持 1、检查 1", bad_diagnostics)
        self.assertIn("携攻略明细诊断回复（1/2 线）请求 3，模型返回维持 2、检查 1，复核通过维持 1、检查 1", diagnostics)
        self.assertIn("交换攻略明细诊断回复（1/2 线）请求 1，模型返回维持 1、检查 0，复核通过维持 0、检查 0", diagnostics)
        self.assertIn("攻略不含交换记录诊断回复（1/2 线）请求 2，模型返回维持 1、检查 1，复核通过维持 1、检查 1", diagnostics)
        self.assertIn("携攻略明细诊断回复（2/2 线）", bad_diagnostics)
        for name in ("交换攻略明细", "攻略不含交换记录"):
            self.assertNotIn(name + "诊断回复", bad_diagnostics)
        for name in ("论坛异价提醒", "同票购飞凭据明细"):
            self.assertIn(name + "诊断回复（2/4 线）请求 2，模型返回维持 1、检查 0", signals)
        self.assertNotIn("诊断回复", bad_replies)
        self.assertIn("携攻略明细重试回复（2/3 线）可选重试 3，模型返回重试 2，复核通过 1", retry_groups)
        self.assertIn("交换攻略明细重试回复（2/3 线）可选重试 2，模型返回重试 2，复核通过 1", retry_groups)
        self.assertIn("攻略不含交换记录重试回复（1/3 线）可选重试 1，模型返回重试 0，复核通过 0", retry_groups)
        self.assertIn("携攻略明细分项（3/3 线）重试复核通过 2，执行 2，越过原步 2", retry_groups)
        for name in ("交换攻略明细", "攻略不含交换记录"):
            self.assertNotIn(name + "重试回复", bad_groups)
        for name in ("论坛异价提醒", "同票购飞凭据明细"):
            self.assertIn(name + "重试回复（3/5 线）可选重试 3，模型返回重试 2，复核通过 1", retry_signals)
        self.assertNotIn("重试回复", bad_signals + outcomes)
        self.assertIn("携攻略明细分项（3/3 线）重试复核通过 2，执行 1，越过原步 1。补给复核通过 3，按原报价结算 1，越过原步 1", outcomes)
        self.assertIn("交换攻略明细分项（3/3 线）补给复核通过 3，按原报价结算 1，越过原步 1", outcomes)
        self.assertIn("攻略不含交换记录分项（2/3 线）重试复核通过 2，执行 1，越过原步 1", outcomes)
        self.assertIn("携攻略明细分项（2/3 线）", inconsistent)
        for name in ("交换攻略明细", "攻略不含交换记录"):
            self.assertNotIn(name + "分项", inconsistent)
        self.assertIn("交换攻略明细补给回复", inconsistent)
        for name in ("论坛异价提醒", "同票购飞凭据明细"):
            self.assertIn(name + "分项（1/4 线）补给复核通过 1，按原报价结算 1，越过原步 1", outcome_forum)
            self.assertNotIn(name + "分项", invalid_forum)
        for name in ("羽毛历史异价", "羽毛历史待复验"):
            self.assertIn(name + "分项（1/4 线）补给复核通过 1，按原报价结算 1，越过原步 1", outcome_forum)
            self.assertNotIn(name, invalid_forum + forum_player + forum_resident)
        self.assertIn("羽毛历史异价补给回复（1/6 线）可选补给 1，模型返回补给 1，复核通过 0", player_evidence)
        self.assertNotIn("羽毛历史待复验", player_evidence)
        self.assertIn("羽毛历史待复验补给回复（1/6 线）可选补给 1，模型返回补给 1，复核通过 1", resident_evidence)
        self.assertNotIn("羽毛历史异价", resident_evidence)
        self.assertNotIn("分项", player_evidence + resident_evidence)
        for name in ("交换攻略明细", "攻略不含交换记录"):
            self.assertIn(name + "补给回复（2/2 线）可选补给 2，模型返回补给 1，复核通过 0", split_evidence)
            self.assertNotIn(name + "补给回复", inconsistent_evidence)
        for name in ("论坛异价提醒", "同票购飞凭据明细"):
            self.assertIn(name + "补给回复（2/6 线）可选补给 2，模型返回补给 1，复核通过 0", player_evidence)
        for name in ("携攻略明细", "交换攻略明细"):
            self.assertIn(name + "补给回复（2/6 线）可选补给 2，模型返回补给 2，复核通过 1", resident_evidence)
        self.assertNotIn("补给回复", forum_player + forum_resident + flight_preview + flight_done)
        self.assertIn("羽毛采购或柜台资料补给回复（3/11 线）可选补给 3，模型返回补给 3，复核通过 2", player_fill)
        self.assertIn("羽毛采购或柜台资料分项（3/11 线）补给复核通过 2，按原报价结算 1，越过原步 1", player_fill)
        self.assertIn("羽毛采购或柜台资料分项（2/11 线）补给复核通过 2，按原报价结算 1，越过原步 1", resident_fill)
        self.assertNotIn("羽毛采购或柜台资料", player_reply + resident_reply)
        self.assertIn("共享辅助可补给（6/11 线）请求 6，模型返回补给 6，复核通过 5，启动 4，实际付款 4，按原报价结算 2，越过原步 2", player_fill)
        self.assertIn("共享辅助可补给（6/11 线）请求 6，模型返回补给 5，复核通过 5，启动 5，实际付款 5，按原报价结算 1，越过原步 1", resident_fill)
        self.assertIn("减量付款后（1/11 线）接回原步 1，越过原步 1，原步再暂停 0", player_fill)
        self.assertIn("减量付款后（1/11 线）接回原步 1，越过原步 0，原步再暂停 1", resident_fill)
        self.assertNotIn("减量付款后", player_reply + resident_reply)
        self.assertNotIn("共享辅助可补给", player_reply + resident_reply)
        for card in (player_reply, resident_reply):
            self.assertIn("共享辅助路径回复（2/8 线）请求 2，模型返回重试 2，复核通过 1，引擎执行 1，越过原步 1", card)
        self.assertIn("解释器路径回复（2/8 线）请求 2，模型返回重试 1，复核通过 1，引擎执行 1，越过原步 0", resident_reply)
        self.assertNotIn("模型返回重试", player_retry + resident_retry)
        self.assertIn("共享辅助路径重试结果（2/9 线）选重试 2，引擎执行 1，越过原步 1", player_retry)
        self.assertNotIn("解释器路径", player_retry)
        self.assertIn("共享辅助路径重试结果（3/9 线）选重试 3，引擎执行 2，越过原步 1", resident_retry)
        self.assertIn("解释器路径重试结果（3/9 线）选重试 3，引擎执行 3，越过原步 2", resident_retry)
        self.assertNotIn("重试结果", paths + interpreter)
        paired = "同线携任务攻略（1/4 线）请求 1，复核有效 1，选重试或补给 1，引擎执行 "
        self.assertIn(paired + "1，越过原步 1", no_guide_preview)
        self.assertIn(paired + "0，越过原步 0", no_guide_done)
        for card in (no_guide_preview, no_guide_done):
            self.assertIn("携攻略明细（2/4 线）请求 2", card)
        self.assertNotIn("同线携任务攻略", "".join(pending_cards + invalid))
        mixed_prefix = "同线未携任务攻略（1/4 线）请求 1，复核有效 1，选重试或补给 1，引擎执行 "
        self.assertIn(mixed_prefix + "0，越过原步 0", no_guide_preview)
        self.assertIn(mixed_prefix + "1，越过原步 1", no_guide_done)
        self.assertNotIn("同线未携任务攻略", "".join(pending_cards + invalid))
        prefix = "攻略不含交换记录（1/5 线）请求 1，复核后维持 0、检查 0、"
        self.assertIn(prefix + "重试 0、补给 1，引擎执行 0，越过原步 0", plain_preview)
        self.assertIn(prefix + "重试 1、补给 0，引擎执行 1，越过原步 1", plain_done)
        for card, n in [(plain_player, 3), (plain_resident, 4)]:
            self.assertIn(f"携攻略明细（{n}/8 线）请求 {n}，复核后维持 0、检查 0、重试 0、补给 0，引擎执行 0，越过原步 0", card)
            self.assertIn(f"攻略不含交换记录（{n}/8 线）请求 {n}", card)
            self.assertNotIn("交换攻略明细", card)
        for card in pending_cards:
            self.assertIn("携任务攻略（3/3 线）请求 3", card)
            for group in ("携攻略明细", "交换攻略明细"):
                self.assertIn(group + "（1/3 线）请求 1，复核后维持 0、检查 0、重试 0、补给 0，引擎执行 0，越过原步 0", card)
        self.assertIn("共享辅助（2/6 线）其他跳过（台账不可用 2，冷却中 3）", skipped)
        self.assertIn("共享辅助（1/6 线）达到求助次数上限 1 次", skipped)
        self.assertIn("解释器（1/6 线）其他跳过（脚本过期 3，决策队列已满 1）", skipped)
        self.assertIn("已报线路未发起", skipped)
        self.assertNotIn("引擎执行", skipped)
        self.assertNotIn("其他跳过", person + waiting)
        self.assertNotIn("求助次数上限", person + waiting)
        self.assertIn("解释器求助前（2/7 线）自动重试 3 次，缺物交回 1 次，检查求助条件 2 次", routed)
        self.assertIn("共享辅助求助前（2/7 线）等开门 1 次，暂停等待 2 次，未分类交回 3 次，检查求助条件 5 次", routed)
        self.assertIn("同一暂停可先等待再检查", routed)
        self.assertNotIn("共享辅助求助前", viewer + other + waiting)
        self.assertIn("已报线路未发起", routed)
        self.assertNotIn("引擎执行", routed)
        self.assertNotIn("解释器求助前", viewer + other)
        self.assertIn("可求助停点（2/3 线）3 次，尝试 2 次，发出请求 0 次", before)
        self.assertIn("未发起", before)
        self.assertNotIn("可求助停点", other)
        self.assertIn("可求助停点（1/7 线）1 次，尝试 2 次，发出请求 1 次", sent)
        self.assertIn("诊断超时（2/5 线）请求 2，超时 1", human_timeout)
        self.assertIn("诊断超时（2/5 线）请求 1，超时 1", returned)
        self.assertNotIn("交回台账", human_timeout)
        self.assertIn("交回台账（3/5 线）请求 2，交回 2", returned)
        self.assertIn("超时与交回可能重叠", returned)
        self.assertNotIn("诊断超时", idle + missing + player + resident)
        self.assertNotIn("解释器", player_card)
        for label in ("解释器活动", "解释器路径未提供重试", "共享辅助路径未提供重试"):
            self.assertIn(label + "（1/7 线）请求 2，复核后维持 1、检查 1。", interpreter)
        self.assertIn("解释器 NPC（2/7 线）请求 4，复核后维持 2、检查 2。", interpreter)
        self.assertIn("解释器路径可重试（1/7 线）请求 1，复核后维持 0、检查 0、选重试 1。", interpreter)
        for card in (forum_player, forum_resident):
            self.assertIn("请求 5 次", card)
            self.assertIn("同票购飞凭据明细（3/5 线）请求 3", card)
            self.assertIn("同一请求可携带多种线索，各组不相加", card)
        self.assertNotIn("论坛", flight_preview + flight_done)
        for label, player_count, resident_count in (("论坛异价提醒", 2, 1), ("论坛同价多人实耗", 1, 2)):
            self.assertIn(f"{label}（{player_count}/5 线）请求 {player_count}，复核后维持 0、检查 0、重试 0、补给 1，引擎执行 0，越过原步 0", forum_player)
            self.assertIn(f"{label}（{resident_count}/5 线）请求 {resident_count}，复核后维持 0、检查 0、重试 1、补给 0，引擎执行 1，越过原步 1", forum_resident)
        self.assertIn("同票购飞凭据明细（2/6 线）请求 2，复核后维持 0、检查 0、重试 0、补给 1，引擎执行 0，越过原步 0", flight_preview)
        self.assertIn("同票购飞凭据明细（2/6 线）请求 2，复核后维持 0、检查 1、重试 1、补给 0，引擎执行 1，越过原步 1", flight_done)
        self.assertIn("携同票购飞凭据（6/6 线）请求 6", flight_preview)
        self.assertNotIn("同票购飞凭据明细", past_preview + past_done)
        self.assertIn("交换攻略明细（2/6 线）请求 2，复核后维持 0、检查 0、重试 0、补给 1，引擎执行 0，越过原步 0", exchange_preview)
        self.assertIn("交换攻略明细（2/6 线）请求 2，复核后维持 0、检查 1、重试 1、补给 0，引擎执行 1，越过原步 1", exchange_done)
        self.assertIn("攻略含同阶段交换记录（6/6 线）请求 6", exchange_preview)
        self.assertNotIn("交换攻略明细", past_preview + past_done)
        for label in ("攻略含同阶段交换记录", "携同票购飞凭据"):
            self.assertIn(label + "（1/4 线）请求 1，越过原步 0", past_preview)
            self.assertIn(label + "（1/4 线）请求 1，越过原步 1", past_done)
            self.assertNotIn(label, preview + choices)
        self.assertIn("共享辅助路径可重试（2/3 线）请求 2，复核后维持 0、检查 0、选重试 2", paths)
        self.assertIn("引擎执行 1", paths)
        for card in (paths, diagnosis):
            self.assertIn("共享辅助路径未提供重试（1/3 线）请求 2，复核后维持 1、检查 1。", card)
        self.assertNotIn("选重试 2", diagnosis)
        self.assertNotIn("共享辅助路径", "".join(bad_paths) + resident)
        self.assertIn("真人脚本求助 已报线路未发起", idle)
        self.assertIn("1/2", idle)
        self.assertIn("居民脚本求助 暂无完整数据", missing)
        self.assertIn("1/3", player)
        self.assertIn("选重试或补给 1 · 引擎执行 0 · 越过原步 0", player)
        self.assertIn("暂无完整的任务攻略统计", player)
        self.assertIn("请求 3 次", resident)
        self.assertIn("引擎执行 2 · 越过原步 2", resident)
        self.assertIn("携任务攻略（1/3 线）请求 1，越过原步 1", resident)
        self.assertNotIn("%", idle + missing + player + resident)
        self.assertNotIn("额度", human + resident)
        self.assertIn("已报线路未发起", waiting)
        self.assertIn("共享辅助（1/1 线）等额度 2 次，等待后发出 0 次", waiting)
        self.assertIn("共享辅助（1/1 线）额度跳过（共享 1，个人 0）", waiting)
        self.assertIn("解释器（1/1 线）额度跳过（共享 0，个人 3）", waiting)
        self.assertIn("不计为求助失败", waiting)
        self.assertIn("共享辅助（1/5 线）等额度 2 次，等待后发出 1 次", mixed)
        self.assertNotIn("额度跳过", mixed)
        self.assertIn("携任务攻略（2/3 线）请求 2，越过原步 1", preview)
        self.assertIn("携攻略明细（1/3 线）请求 1，复核后维持 0、检查 0、重试 0、补给 1，引擎执行 0，越过原步 0", preview)
        self.assertIn("携攻略明细（2/3 线）请求 4，复核后维持 1、检查 1、重试 1、补给 0，引擎执行 1，越过原步 1", choices)
        self.assertNotIn("携攻略明细", "".join(invalid) + resident)

    def test_career_books_join_by_profile_and_only_show_settled_exchanges(self):
        with TemporaryDirectory() as directory:
            root = Path(directory)
            path = root / "saserver-ai.db"
            keys = ["ai-player:v1:1:a", "ai-player:v1:1:b"]
            entry = {"kind": "pet", "grade": "B", "at": 88, "id": 32, "price": 60,
                     "before": 580, "after": 520, "private": "omit"}
            ledger = {"spent": 60, "counts": {"pet:B": 1}, "entries": [entry],
                      "score": {"start": 500, "points": 80, "earned": 90, "lost": 10}}
            with closing(sqlite3.connect(path)) as db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [
                    (keys[0], json.dumps({"aiBehaviorLedger": ledger})),
                    (keys[1], json.dumps({"aiHistory": [{"kind": "行为分兑换", "text": "暂不换"}]}))])
                db.commit()
            (root / "unified-world").touch()
            work = {"interrupted": "待接回", "blocked": [{"reason": "缺道具"}]}
            residents = [{"Profile": keys[1], "Mount": ""}, {"Profile": keys[0], "Mount": "", "WorkLedger": work}]
            status = {"updated": int(time.time()), "lines": [{"residents": residents}]}
            (root / "resident-world.json").write_text(json.dumps(status))
            other, actor = dashboard.game_world(path)["residents"]
            self.assertEqual(actor["WorkLedger"], work)
            self.assertEqual(actor["TotalPoints"], 520)
            self.assertEqual(actor["ScoreBook"]["start"], 500)
            self.assertEqual(actor["BehaviorExchanges"], {"pet:B": 1})
            self.assertEqual(actor["ExchangeReceipts"][0]["after"], 520)
            self.assertNotIn("private", actor["ExchangeReceipts"][0])
            self.assertEqual(other["ExchangeReceipts"], [])
            self.assertNotIn("WorkLedger", other)

    def test_live_spending_never_overlays_an_older_saved_balance(self):
        saved = {"TotalPoints": 520, "BehaviorSpent": 0, "BehaviorExchanges": {}, "ExchangeReceipts": []}
        live = {"Mount": "", "BehaviorSpent": 100, "BehaviorExchanges": {"pet:B": 1},
                "BehaviorScore": {"balance": 420, "earned": 25, "lost": 5}}
        actor = dashboard.resident_snapshot(saved, live)
        self.assertEqual((actor["TotalPoints"], actor["BehaviorSpent"], actor["BehaviorExchanges"]), (520, 0, {}))
        fresh = dashboard.resident_snapshot({}, live)
        self.assertEqual((fresh["TotalPoints"], fresh["BehaviorSpent"], fresh["BehaviorSource"]), (420, 100, "live"))
        self.assertEqual(fresh["ScoreBook"]["earned"], 25)
        self.assertNotIn("ExchangeReceipts", fresh)

    def test_receipts_are_bounded_newest_first_and_distinguish_pet_ids(self):
        entries = [dict(kind="item", id=12, at=i, price=1, before=10, after=9) for i in range(6)]
        entries.extend([dict(entries[0], kind="pet", at=6), None, {"kind": "item"}, dict(entries[0], price=10**400)])
        receipts = dashboard.exchange_receipts({"entries": entries}, {12: "羽毛"})
        self.assertEqual([r["at"] for r in receipts], [6, 5, 4, 3, 2])
        self.assertNotIn("name", receipts[0])
        self.assertEqual(receipts[1]["name"], "羽毛")
        self.assertEqual(dashboard.exchange_receipts({"entries": "bad"}, {}), [])

    def test_model_budget_alert_uses_the_cross_line_total(self):
        # #622 review: two lines at $25 each are $50 a month, over the $40 budget.
        lines = [{"model_usage": {"cost_today_usd": 0.8, "projected_month_usd": 25.0, "usage_spike": False}}
                 for _ in range(2)]
        total = dashboard.model_usage_total(lines)
        self.assertEqual(total["projected_month_usd"], 50.0)
        self.assertTrue(total["usage_spike"])
        self.assertFalse(dashboard.model_usage_total(lines[:1])["usage_spike"])
        lines[0]["model_usage"]["usage_spike"] = True  # a per-line 2x spike still flags
        self.assertTrue(dashboard.model_usage_total(lines[:1])["usage_spike"])
        self.assertFalse(dashboard.model_usage_total([{}])["usage_spike"])

    def test_saved_profile_preserves_slots_and_omits_unrelated_save_data(self):
        save = {"Vital": 10, "Str": 5, "Tgh": 4, "Dex": 7, "Points": 3,
                "Charm": 50, "Luck": 0, "HP": -1, "AddressBook": "private",
                "Items": json.dumps([{"id": 10}] + [None] * 8 + [{"id": 20, "n": 4, "name": "药",
                                                                   "arg": "internal"}]),
                "Pets": json.dumps({"pets": [None, {"name": "乌力", "free": "小乌", "lv": 2, "owner": 99}],
                                    "battle": 1, "ride": -1, "standby": 2})}
        profile = dashboard.resident_profile(save, {10: "头盔", 20: "药草"})
        self.assertEqual(profile["BaseCombat"], (56, 6, 5, 7))
        self.assertEqual((profile["Points"], profile["Luck"], profile["HP"]), (3, 0, -1))
        self.assertEqual((profile["Equipment"][0]["Name"], profile["Equipment"][0]["Count"]), ("头盔", 1))
        bag = profile["Backpack"][0]
        self.assertEqual((bag["Slot"], bag["Name"], bag["Count"]), (9, "药", 4))
        pet = profile["Pets"][0]
        self.assertEqual((pet["Slot"], pet["Name"], pet["Species"]), (1, "小乌", "乌力"))
        self.assertTrue(pet["Battle"] and pet["Standby"])
        self.assertFalse(pet["Riding"])
        self.assertNotIn("owner", pet)
        self.assertNotIn("arg", bag)
        self.assertNotIn("AddressBook", profile)

    def test_saved_profile_distinguishes_empty_and_unavailable(self):
        self.assertEqual(dashboard.resident_profile({"Items": "", "Pets": ""}, {}),
                         {"Equipment": [], "Backpack": [], "Pets": []})
        self.assertEqual(dashboard.resident_profile({"Items": "invalid", "Pets": []}, {}), {})

    def test_unified_world_prefers_live_positions_and_ignores_stale_state(self):
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "unified-world").touch()
            status = {"updated": int(time.time()), "lines": [
                {"humans": 1, "speed": 1, "residents": [
                    {"Profile": "ai-player:v1:1:reef", "Name": "礁芽·AI", "X": 20, "Mount": "老虎"}
                ]}
            ]}
            live = root / "resident-world.json"
            live.write_text(json.dumps(status))
            saved = {"residents": [{"Profile": "ai-player:v1:1:reef", "X": 10, "History": [{"kind": "升级"}]}]}
            with patch.object(dashboard, "game_saves", return_value=saved):
                game = dashboard.game_world(root / "saserver-ai.db")
                self.assertEqual(game["live"]["lines"][0]["humans"], 1)
                self.assertIsNone(game["live"]["activity_phases"])
                counts = dict.fromkeys(dashboard.PHASE_KEYS, 0)
                status["lines"][0]["activity_phases"] = {
                    "humans": dict(counts, route=1), "residents": dict(counts, waiting=1), "private": "secret"}
                live.write_text(json.dumps(status))
                game = dashboard.game_world(root / "saserver-ai.db")
                self.assertNotIn("secret", json.dumps(game))
                self.assertNotIn("activity_phases", game["live"]["lines"][0])
                self.assertEqual(game["live"]["activity_phases"]["residents"]["waiting"], 1)
                self.assertEqual(game["residents"][0]["X"], 20)
                self.assertEqual(game["residents"][0]["History"], [{"kind": "升级"}])
                status["updated"] -= 30
                live.write_text(json.dumps(status))
                game = dashboard.game_world(root / "saserver-ai.db")
                self.assertNotIn("live", game)
                self.assertEqual(game["residents"][0]["X"], 10)

    def test_activity_phases_refresh_after_a_line_without_counts(self):
        zero = dict.fromkeys(dashboard.PHASE_KEYS, 0)
        player_line = {"humans": 1, "residents": [], "activity_phases": {
            "humans": dict(zero, route=1), "residents": zero}}
        script_line = {"humans": 0, "residents": [{"Profile": "ai-player:v1:1:reef", "Mount": ""}],
                       "activity_phases": {"humans": zero, "residents": dict(zero, script=1)}}
        with TemporaryDirectory() as directory, patch.object(dashboard, "game_saves", return_value={"residents": []}):
            root = Path(directory)
            (root / "unified-world").touch()

            def refresh(now):
                status = {"updated": now, "lines": [player_line, script_line]}
                (root / "resident-world.json").write_text(json.dumps(status))
                with patch.object(dashboard.time, "time", return_value=now):
                    live = dashboard.game_world(root / "saserver-ai.db")["live"]
                for line in live["lines"]:
                    self.assertNotIn("activity_phases", line)
                return live["activity_phases"]

            self.assertEqual(refresh(100), {"humans": dict(zero, route=1), "residents": dict(zero, script=1)})
            player_line["activity_phases"]["humans"] = dict(zero, battle=1)
            del script_line["activity_phases"]
            self.assertIsNone(refresh(102))
            script_line["activity_phases"] = {"humans": zero, "residents": dict(zero, waiting=1)}
            self.assertEqual(refresh(104), {"humans": dict(zero, battle=1), "residents": dict(zero, waiting=1)})

    def test_activity_phases_require_complete_counts(self):
        zero = dict.fromkeys(dashboard.PHASE_KEYS, 0)
        phases = {"humans": dict(zero, battle=1, private=99), "residents": zero}
        line = {"humans": 1, "residents": None, "activity_phases": phases}
        self.assertEqual(dashboard.activity_phases([line, line]),
                         {"humans": dict(zero, battle=2), "residents": zero})
        for invalid in (None, {}, dict(phases, residents={}), dict(phases, humans=None)):
            self.assertIsNone(dashboard.activity_phases([line, dict(line, activity_phases=invalid)]))
        for value in (True, -1, 0, 2, "1", 1.0):
            phases["humans"]["battle"] = value
            self.assertIsNone(dashboard.activity_phases([line]))

    def test_spend_funnel_sums_fixed_keys_across_lines(self):
        lines = [
            {"spend_funnel": {"asked_model": 3, "exchanged": 1, "fallback": True, "free text": 9,
                              "considered": {"total": 5, "rank_risk": 2, "某人": 7},
                              "model_none": {"rank_risk": 1, "other": 1, "raw reply": 4},
                              "exchanged_by_life": {"life_3_10": 1},
                              "no_candidates_pet": {"pets_full": 4, "budget": 1, "a name": 3},
                              "no_candidates_item": {"bag_full": 2, "unusable": True}}},
            {"spend_funnel": {"asked_model": 2, "exchanged": -4, "considered": "bad",
                              "model_none": {"save": 2}, "no_candidates_pet": {"pets_full": 1},
                              "no_candidates_item": "bad"}},
            {"humans": 0},
        ]
        funnel = dashboard.spend_funnel(lines)
        self.assertEqual(funnel["asked_model"], 5)
        self.assertEqual(funnel["exchanged"], 1)
        self.assertEqual(funnel["fallback"], 0)
        self.assertNotIn("free text", funnel)
        self.assertEqual(funnel["considered"], {"total": 5, "no_pet": 0, "weak_pet": 0, "stall": 0,
                                                "surplus": 0, "rank_risk": 2})
        self.assertEqual(funnel["model_none"], {"rank_risk": 1, "not_needed": 0, "save": 2, "no_fit": 0, "other": 1})
        self.assertEqual(funnel["exchanged_by_life"]["life_3_10"], 1)
        self.assertEqual(funnel["no_candidates_pet"], {"pets_full": 5, "bag_full": 0, "budget": 1, "cooldown": 0,
                                                       "life_cap": 0, "taken": 0, "unusable": 0, "other": 0, "none": 0})
        self.assertEqual(funnel["no_candidates_item"]["bag_full"], 2)
        self.assertEqual(funnel["no_candidates_item"]["unusable"], 0)
        self.assertIsNone(dashboard.spend_funnel([{"humans": 1}]))
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "unified-world").touch()
            (root / "resident-world.json").write_text(json.dumps({"updated": int(time.time()), "lines": [
                {"humans": 0, "residents": [], "spend_funnel": {"exchanged": 2}}]}))
            with patch.object(dashboard, "game_saves", return_value={"residents": []}):
                game = dashboard.game_world(root / "saserver-ai.db")
            self.assertEqual(game["live"]["spend_funnel"]["exchanged"], 2)
            self.assertNotIn("spend_funnel", game["live"]["lines"][0])

    def test_model_script_outcomes_mixed_versions(self):
        old = dict(calls=5, dispatched=2, changed=4, completed=3, script_failed=1, private="secret")
        line = lambda m: {"work_ledger": {"model": m}}
        self.assertIsNone(dashboard.work_blocks([line({})])["planner"])
        self.assertIsNone(dashboard.work_blocks([line(old)])["planner"]["outcomes"])
        row = dict.fromkeys(dashboard.SCRIPT_OUTCOMES, 0)
        new = dict(old, script_outcomes=dict(row, useful=2, private="secret"))
        bad = dict(old, script_outcomes=dict(row, useful=True))
        total = dashboard.work_blocks([line(old), line(new), line(new), line(bad)])["planner"]
        self.assertEqual(total["calls"], 20)
        self.assertEqual((total["lines"], total["outcome_lines"]), (4, 2))
        self.assertEqual(total["outcomes"], dict(row, useful=4))
        self.assertNotIn("secret", json.dumps(total))
        self.assertNotIn("script_failed", total)
        partial = dashboard.work_blocks([line(new), line({}), {"humans": 0}])["planner"]
        self.assertEqual((partial["lines"], partial["model_lines"], partial["outcome_lines"]), (3, 1, 1))

    def test_planner_triggers(self):
        old = dict(calls=10, dispatched=1, changed=1, completed=0)
        idle = dict(calls=0, dispatched=0, changed=0, completed=0, blocked=0, life=0, reviews=0, budget=4)
        row = dict(idle, calls=2, changed=1, completed=1, blocked=2, life=1, reviews=1, budget=5)

        def aggregate(*rows):
            return dashboard.planner_totals([{"model": m} for m in rows], len(rows))

        self.assertIsNone(aggregate(old)["triggers"])
        mixed = aggregate(old, row, idle)
        self.assertEqual(mixed["calls"], 12)
        self.assertEqual(mixed["triggers"], dict(lines=2, calls=2, changed=1, completed=1,
                                                 blocked=2, life=1, reviews=1, budget=9))
        for bad in (dict(budget=-1), dict(life=True), dict(blocked=3), dict(reviews=None),
                    dict(completed=3), dict(changed=3), dict(dispatched=3), dict(calls=7)):
            self.assertIsNone(aggregate(dict(row, **bad))["triggers"], bad)

    def test_planner_callbacks(self):
        def aggregate(*rows):
            return dashboard.planner_totals([{"model": m} for m in rows], len(rows))

        old = dict(calls=12, dispatched=3, changed=1, completed=0)
        timings = dict(under_2s=1, from_2_to_under_5s=2, from_5s=2, request_deadline=2, discarded=2)
        row = dict(old, calls=6, callbacks=dict(timings, private="secret"))
        empty = dict(old, calls=0, dispatched=0, callbacks=dict.fromkeys(timings, 0))
        self.assertIsNone(aggregate(old)["callbacks"])
        self.assertEqual(aggregate(empty)["callbacks"]["received"], 0)
        # Both late replies were also discarded. One call has no callback yet.
        mixed = aggregate(old, row, empty, dict(row, calls=4), dict(row, dispatched=4))
        self.assertEqual(mixed["calls"], 28)
        self.assertEqual(mixed["callbacks"], dict(lines=2, calls=6, dispatched=3, received=5, **timings))
        other = dict(empty, calls=1, callbacks=dict(empty["callbacks"], under_2s=1, discarded=1))
        self.assertEqual(aggregate(row, other)["callbacks"],
                         dict(timings, lines=2, calls=7, dispatched=3, received=6, under_2s=2, discarded=3))
        for bad in (None, {"under_2s": 1}, dict(timings, under_2s=True), dict(timings, discarded=-1),
                    dict(timings, discarded=3), dict(timings, request_deadline=3),
                    dict(timings, from_5s=1, under_2s=2)):
            self.assertIsNone(aggregate(dict(row, callbacks=bad))["callbacks"], bad)

    def test_planner_timeout_reasons(self):
        def aggregate(*rows):
            return dashboard.planner_totals([{"model": m} for m in rows], len(rows))

        old = dict(calls=12, dispatched=3, changed=1, completed=0, timeout=4)
        reasons = dict(request=1, before_callback=2, after_callback=1)
        row = dict(old, timeout_reasons=reasons)
        idle = dict(old, timeout=0, timeout_reasons=dict.fromkeys(reasons, 0))
        self.assertIsNone(aggregate(old)["timeout_reasons"])
        mixed = aggregate(old, row, idle, dict(row, timeout=3), dict(row, timeout=5))
        self.assertEqual(mixed["timeout_reasons"], dict(lines=2, timeout=4, **reasons))
        for bad in (dict(timeout=True), dict(timeout=-1), dict(calls=3), dict(dispatched=9),
                    dict(timeout_reasons=dict(reasons, request=True)),
                    dict(timeout_reasons=dict(reasons, before_callback=-1, after_callback=4)),
                    dict(timeout_reasons={"request": 4})):
            self.assertIsNone(aggregate(dict(row, **bad))["timeout_reasons"], bad)

    def test_planner_stale_reasons(self):
        zero = dict.fromkeys(("event", "floor", "life", "goal", "intent_until", "busy",
                              "wish", "action", "supply_need", "supply_quote", "training_quote"), 0)
        old = dict(calls=10, dispatched=1, changed=1, completed=0, stale=9)
        empty = dict(old, stale=0, stale_before_callback=zero, stale_after_callback=zero)
        before = dict(zero, floor=2, busy=1)
        after = dict(zero, goal=1, wish=1, action=1, supply_need=1, supply_quote=1, training_quote=1)
        row = dict(old, stale_before_callback=before, stale_after_callback=after)

        def aggregate(*rows):
            return dashboard.planner_totals([{"model": m} for m in rows], len(rows))["stale_reasons"]

        self.assertIsNone(aggregate(old))
        self.assertEqual(aggregate(empty)["after"], 0)
        self.assertEqual(aggregate(old, empty, row, row, dict(row, stale=8), dict(row, stale=10)),
                         dict(lines=3, before=6, after=12, wish=2, action=2, supply_need=2,
                              supply_quote=2, training_quote=2,
                              before_state=dict(event=0, floor=4, life=0, goal=0, intent_until=0, busy=2),
                              after_state=dict(event=0, floor=0, life=0, goal=2, intent_until=0, busy=0)))
        for bad in (dict(calls=8), dict(dispatched=2), dict(stale=True), dict(stale_before_callback=None),
                    dict(stale_before_callback=dict(before, busy=0, action=1)),
                    dict(stale_after_callback=dict(after, wish=True)),
                    dict(stale_after_callback=dict(after, wish=-1, action=3)),
                    dict(stale_after_callback={k: v for k, v in after.items() if k != "life"})):
            self.assertIsNone(aggregate(dict(row, **bad)))

    def test_planner_decisions(self):
        old = dict(calls=9, dispatched=4, changed=1, completed=0)
        row = dict(old, kept=1, invalid=1, timeout=1, stale=1, wishes=5, dispatch_failed=1)
        empty = dict.fromkeys(row, 0)

        def aggregate(*rows):
            return dashboard.planner_totals([{"model": m} for m in rows], len(rows))["decisions"]

        self.assertIsNone(aggregate(old))
        self.assertEqual(aggregate(empty)["calls"], 0)
        self.assertEqual(aggregate(old, row, empty, dict(row, calls=10, wishes=6)),
                         dict(lines=3, calls=19, dispatched=8, kept=2, invalid=2, timeout=2,
                              stale=2, wishes=11, dispatch_failed=2))
        for bad in (dict(invalid=True), dict(kept=None), dict(timeout=-1), dict(stale=2),
                    dict(wishes=6), dict(dispatch_failed=2), dict(dispatched=5)):
            with self.subTest(bad=bad):
                self.assertEqual(aggregate(row, dict(row, **bad)), aggregate(row))

    def test_planner_peer_fare(self):
        old = dict(calls=1, dispatched=0, changed=1, completed=0)
        keys = ("requests", "forage_replies", "trips", "funded", "resumed", "completed")

        def stage(n):
            fare = {k: int(i < n) for i, k in enumerate(keys)}
            totals = {"forage_" + k: 1 for k in keys[2:5] if fare[k]}
            return dict(old, dispatched=fare["trips"], peer_fare=dict(fare, private="secret"), **totals)

        def aggregate(*models):
            return dashboard.work_blocks([{"work_ledger": {"model": m}} for m in models])["planner"]

        rows = [stage(n) for n in range(1, 7)]
        done = rows[-1]
        expired = dict(rows[2], forage_expired_short=1, peer_fare=dict(rows[2]["peer_fare"], expired_short=1))
        other = dict(done, calls=2, dispatched=2, forage_trips=2, forage_expired_short=1)
        self.assertEqual(aggregate(expired, other)["peer_fare"]["trips"], 2)
        bad = [dict(done, peer_fare=value) for value in
               (None, {}, dict(done["peer_fare"], trips=True), dict(done["peer_fare"], completed=-1),
                {k: 1 for k in keys[:-1]},
                dict(done["peer_fare"], requests=2), dict(done["peer_fare"], resumed=0))]
        bad.extend([dict(expired, forage_expired_short=0), dict(done, forage_expired_short=1),
                    dict(done, dispatched=0), dict(done, forage_resumed=0), dict(done, forage_funded=True),
                    dict(rows[2], forage_funded=1), dict(rows[1], dispatched=1, forage_trips=1)])
        self.assertIsNone(aggregate(old, *bad)["peer_fare"])
        mixed = aggregate(old, *rows, *bad)
        self.assertEqual(mixed["peer_fare"], dict(lines=6, requests=6, forage_replies=5, trips=4,
                                                funded=3, resumed=2, completed=1))
        self.assertEqual(mixed["calls"], 7 + len(bad))
        self.assertNotIn("secret", json.dumps(mixed))

        def own(row):
            model = row.copy()
            model["own_fare_gap"] = model.pop("peer_fare", None)
            return model

        self.assertIsNone(aggregate(old, *rows, *map(own, bad))["own_fare_gap"])
        # A completed trip can carry both signals. Each also has exclusive lines.
        both = dict(done, own_fare_gap=done["peer_fare"])
        peer_only = dict(rows[1], own_fare_gap={"requests": 1})
        own_only = dict(own(expired), peer_fare=None)
        result = aggregate(old, both, peer_only, own_only, *map(own, rows[:5]))
        self.assertEqual(result["peer_fare"], dict(lines=2, requests=2, forage_replies=2,
                                                   trips=1, funded=1, resumed=1, completed=1))
        self.assertEqual(result["own_fare_gap"], dict(lines=7, requests=7, forage_replies=6,
                                                      trips=5, funded=3, expired_short=1, resumed=2, completed=1))
        self.assertNotIn("secret", json.dumps(result))
        self.assertEqual(aggregate(own(stage(0)))["own_fare_gap"]["requests"], 0)

    def test_planner_training(self):
        old = dict(calls=5, dispatched=3, changed=1, completed=0)
        empty = dict(old, training_offers=0, training_preparations=0,
                     training_route_starts=0, training_pet_levels=0)
        row = dict(empty, training_offers=4, training_preparations=2,
                   training_route_starts=1, training_pet_levels=1, private="secret")

        def aggregate(*rows):
            return dashboard.planner_totals([{"model": m} for m in rows], len(rows))["training"]

        self.assertIsNone(aggregate(old))
        self.assertEqual(aggregate(old, empty, row, dict(row, training_pet_levels=0)),
                         dict(lines=3, offers=8, preparations=4, route_starts=2, pet_levels=1))
        for bad in (dict(training_pet_levels=None), dict(training_route_starts=True),
                    dict(training_offers=6), dict(training_preparations=-1), dict(training_offers=1),
                    dict(dispatched=1), dict(training_pet_levels=2)):
            with self.subTest(bad=bad):
                self.assertIsNone(aggregate(dict(row, **bad)))
                self.assertEqual(aggregate(empty, dict(row, **bad)), aggregate(empty))

    def test_planner_forum_training(self):
        old = dict(calls=5, dispatched=3, changed=1, completed=0, training_offers=5,
                   training_preparations=3, training_route_starts=1, training_pet_levels=1)
        sale = dict(offers=3, replies=2, dispatched=1, progressed=1)
        practice = dict(offers=1, replies=1, dispatched=1, progressed=1)
        row = dict(old, forum_training=dict(sale=dict(sale, private="secret"), practice=practice))
        zero = dict.fromkeys(sale, 0)
        keep = dict(old, forum_training=dict(sale=dict(zero, offers=1), practice=zero))

        def aggregate(*rows):
            return dashboard.planner_totals([{"model": m} for m in rows], len(rows))

        self.assertIsNone(aggregate(old)["forum_training"])
        mixed = aggregate(old, row, keep)
        self.assertEqual(mixed["training"]["lines"], 3)
        self.assertEqual(mixed["forum_training"], dict(lines=2, sale=dict(sale, offers=4), practice=practice))
        self.assertNotIn("secret", json.dumps(mixed))
        bad = [dict(row, forum_training=g) for g in (
            {}, dict(sale=sale), dict(sale=sale, practice=None),
            dict(sale=dict(sale, replies=True), practice=practice),
            dict(sale=dict(sale, replies=4), practice=practice),
            dict(sale=dict(sale, dispatched=0), practice=practice),
            dict(sale=sale, practice=dict(practice, progressed=-1)),
            dict(sale=sale, practice=dict(practice, replies=0)))]
        bad.extend([dict(row, training_offers=4), dict(row, training_route_starts=0),
                    dict(row, training_pet_levels=0), dict(row, training_preparations=1),
                    dict(row, training_pet_levels=2, training_preparations=2)])
        self.assertIsNone(aggregate(*bad)["forum_training"])

    def test_planner_forum_training_cards(self):
        import subprocess
        node, prelude = self.planner_card_prelude()
        script = prelude + """
const sale = {offers: 3, replies: 2, dispatched: 1, progressed: 1};
const practice = {offers: 1, replies: 1, dispatched: 1, progressed: 0};
const rows = [null, {lines:1, sale, practice:{offers:0}}, {lines:2, sale, practice}];
console.log(JSON.stringify(rows.map(forum_training => plannerCards({lines:3, forum_training})
  .find(card => card.includes("带论坛复验")))));
"""
        absent, partial, active = json.loads(subprocess.check_output([node, "-e", script], text=True))
        self.assertIsNone(absent)
        self.assertIn("补练战宠暂无方案样本", partial)
        self.assertNotIn("升级", partial)
        self.assertIn("覆盖 2/3 条线路", active)
        self.assertIn("提供方案 4 次", active)
        self.assertIn("卖杂物方案 3 次，模型选中 2 次，引擎派发 1 次，启动原路线 1 次", active)
        self.assertIn("补练战宠方案 1 次，模型选中 1 次，引擎派发 1 次，原宠在目标区域升级 0 次", active)
        self.assertNotIn("%", active)

    def test_planner_floor_rechecks(self):
        old = dict(calls=8, dispatched=2, changed=1, completed=0)
        base = dict(old, stale=5, stale_before_callback=dict(floor=2, private="secret"),
                    stale_after_callback=dict(floor=1))
        queued = dict(base, floor_rechecks_queued=2)
        sent = dict(queued, floor_rechecks_sent=1)

        def aggregate(*rows):
            return dashboard.work_blocks([{"work_ledger": {"model": m}} for m in rows])["planner"]

        self.assertIsNone(aggregate(old)["floor_stale"])
        self.assertIsNone(aggregate(base)["floor_rechecks"])
        mixed = aggregate(old, base, queued, sent)
        self.assertEqual(mixed["floor_stale"], dict(lines=3, before=6, after=3))
        self.assertEqual(mixed["floor_rechecks"], dict(lines=2, queued=4, sent=1))
        self.assertEqual(mixed["calls"], 32)
        self.assertNotIn("secret", json.dumps(mixed))
        for bad in (dict(stale=2), dict(stale=9), dict(dispatched=4), dict(stale_after_callback={}),
                    dict(stale_before_callback=dict(floor=True))):
            result = aggregate(dict(sent, **bad))
            self.assertIsNone(result["floor_stale"])
            self.assertIsNone(result["floor_rechecks"])
        for bad in (dict(floor_rechecks_sent=1), dict(floor_rechecks_queued=4),
                    dict(floor_rechecks_queued=2, floor_rechecks_sent=3),
                    dict(floor_rechecks_queued=True), dict(floor_rechecks_queued=1, floor_rechecks_sent=-1)):
            result = aggregate(dict(base, **bad))
            self.assertIsNone(result["floor_rechecks"])
            self.assertEqual(result["floor_stale"]["before"], 2)

    def test_planner_supply_receipts(self):
        old = dict(calls=6, dispatched=4, changed=1, completed=0)
        empty = dict(old, supplies_bought=0, supplies_withdrawn=0, supply_failed=0, supply_gold=0)
        active = dict(old, supplies_bought=2, supplies_withdrawn=1, supply_failed=1, supply_gold=70,
                      private="secret")

        def aggregate(*rows):
            return dashboard.work_blocks([{"work_ledger": {"model": m}} for m in rows])["planner"]["supply"]

        self.assertIsNone(aggregate(old))
        self.assertEqual(aggregate(empty), dict(lines=1, bought=0, withdrawn=0, failed=0, gold=0))
        self.assertEqual(aggregate(old, empty, active, active),
                         dict(lines=3, bought=4, withdrawn=2, failed=2, gold=140))
        timeout = dict(active, dispatched=1, supplies_bought=1, supplies_withdrawn=0)
        self.assertEqual(aggregate(timeout), dict(lines=1, bought=1, withdrawn=0, failed=1, gold=70))
        self.assertIsNone(aggregate(dict(timeout, dispatched=0, supply_failed=0)))
        for bad in (dict(supplies_bought=True), dict(supply_failed=-1), dict(supply_gold="70"),
                    dict(supplies_withdrawn=4), dict(supplies_bought=0)):
            self.assertEqual(aggregate(dict(active, **bad), empty), aggregate(empty))

    def test_planner_flight_receipts(self):
        old = dict(calls=5, dispatched=4, changed=4, completed=3)
        direct = dict(old, flights_paid=3, flights_advanced=2)
        forum = dict(paid=2, advanced=1, promoted=1, private="secret")
        new = dict(direct, forum_flights=forum)

        def aggregate(*rows):
            return dashboard.work_blocks([{"work_ledger": {"model": m}} for m in rows])["planner"]

        self.assertIsNone(aggregate(old, dict(direct, flights_paid=True),
                                    dict(direct, flights_advanced=4))["flights"])
        empty = aggregate(dict(old, flights_paid=0, flights_advanced=0))
        self.assertEqual(empty["flights"], dict(lines=1, paid=0, advanced=0))
        self.assertIsNone(empty["forum_flights"])
        self.assertIsNone(empty["other_flights"])
        only = dict(new, flights_paid=2, flights_advanced=1)
        self.assertEqual(aggregate(only)["other_flights"], dict(lines=1, paid=0, advanced=0))
        mixed = aggregate(old, direct, new, new)
        self.assertEqual(mixed["other_flights"], dict(lines=2, paid=2, advanced=2))
        partial = aggregate(direct, only, dict(new, flights_advanced=1), dict(new, forum_flights={}))
        self.assertEqual(partial["other_flights"], dict(lines=2, paid=1, advanced=0))
        self.assertEqual(mixed["flights"], dict(lines=3, paid=9, advanced=6))
        self.assertEqual(mixed["forum_flights"], dict(lines=2, paid=4, advanced=2, promoted=2))
        self.assertNotIn("secret", json.dumps(mixed))
        for bad in (None, {}, dict(forum, promoted=True), dict(forum, promoted=2),
                    dict(forum, paid=3), dict(forum, paid=1, advanced=2), dict(forum, advanced=-1)):
            with self.subTest(bad=bad):
                result = aggregate(dict(new, forum_flights=bad))
                self.assertIsNone(result["forum_flights"])
                self.assertIsNone(result["other_flights"])
                self.assertEqual(result["flights"]["paid"], 3)

    def test_planner_forum_flight_stages(self):
        import subprocess

        def line(requests, replies, dispatched, paid, advanced):
            forum = dict(requests=requests, replies=replies, dispatched=dispatched,
                         paid=paid, advanced=advanced, promoted=0, private="secret")
            return dict(calls=requests, dispatched=dispatched, changed=0, completed=0,
                        flights_paid=paid, flights_advanced=advanced, forum_flights=forum)

        def aggregate(*rows):
            return dashboard.work_blocks([{"work_ledger": {"model": m}} for m in rows])["planner"]

        current = line(1, 1, 1, 1, 1)
        legacy = dict(current, forum_flights=dict(paid=1, advanced=1, promoted=0))
        self.assertIsNone(aggregate(legacy)["forum_flight_stages"])
        for bad in (dict(requests=True), dict(requests=2), dict(replies="1"), dict(replies=-1),
                    dict(replies=0), dict(dispatched=0), dict(promoted=2)):
            with self.subTest(bad=bad):
                broken = dict(current, forum_flights=dict(current["forum_flights"], **bad))
                self.assertIsNone(aggregate(broken)["forum_flight_stages"])
        for bad in (dict(current, dispatched=0), dict(current, dispatched=2),
                    dict(line(1, 1, 0, 0, 0), dispatched=1),
                    dict(current, flights_paid=2), line(1, 2, 1, 1, 1)):
            self.assertEqual(aggregate(current, bad)["forum_flight_stages"],
                             aggregate(current)["forum_flight_stages"])

        empty = aggregate(line(0, 0, 0, 0, 0))
        offered = aggregate(line(1, 0, 0, 0, 0))
        selected = aggregate(line(1, 1, 0, 0, 0))
        extra = dict(current, calls=2, dispatched=2, flights_paid=2)
        mixed = aggregate(legacy, extra, line(1, 0, 0, 0, 0), line(1, 1, 0, 0, 0),
                          line(1, 1, 1, 0, 0), line(1, 1, 1, 1, 0))
        self.assertEqual(mixed["forum_flights"], dict(lines=6, paid=3, advanced=2, promoted=0))
        self.assertEqual(mixed["forum_flight_stages"],
                         dict(lines=5, requests=5, replies=4, dispatched=3, paid=2, advanced=1))
        self.assertNotIn("secret", json.dumps(mixed))

        node, prelude = self.planner_card_prelude()
        rows = [aggregate(legacy), empty, offered, selected, mixed]
        script = prelude + "const rows = " + json.dumps(rows) + """
console.log(JSON.stringify(rows.map(p => plannerCards(p).find(c => c.includes("论坛补票决策")))));
"""
        old, zero, request, reply, full = json.loads(subprocess.check_output([node, "-e", script], text=True))
        self.assertIsNone(old)
        self.assertIn("暂无请求样本", zero)
        self.assertIn("带线索请求 1 次，模型选中 0 次", request)
        self.assertIn("模型选中 1 次", reply)
        self.assertIn("引擎派发 0 次", reply)
        self.assertIn("覆盖 5/6 条线路", full)
        self.assertIn("带线索请求 5 次，模型选中 4 次", full)
        self.assertIn("引擎派发 3 次，实付 2 次，原步骤推进 1 次", full)

    def test_planner_personal_flight_stages(self):
        import subprocess

        def line(requests, replies, dispatched, paid, advanced):
            own = dict(requests=requests, replies=replies, dispatched=dispatched,
                       paid=paid, advanced=advanced, private="secret")
            return dict(calls=requests, dispatched=dispatched, changed=0, completed=0,
                        flights_paid=paid, flights_advanced=advanced, personal_flights=own)

        def aggregate(*rows):
            return dashboard.work_blocks([{"work_ledger": {"model": m}} for m in rows])["planner"]

        paid = line(1, 1, 1, 1, 0)
        done = line(1, 1, 1, 1, 1)
        own = done["personal_flights"]
        forum = dict(own, promoted=1)
        both = dict(done, calls=2, dispatched=2, flights_paid=2, flights_advanced=2, forum_flights=forum)
        legacy = dict(both, forum_flights=dict(paid=1, advanced=1, promoted=1))
        del legacy["personal_flights"]
        self.assertIsNone(aggregate(legacy)["personal_flight_stages"])
        for bad in (None, {}, dict(own, requests=True), dict(own, replies="1"), dict(own, dispatched=-1),
                    dict(own, paid=0), dict(own, advanced=2), dict(own, requests=3)):
            with self.subTest(bad=bad):
                result = aggregate(dict(both, personal_flights=bad))
                self.assertIsNone(result["personal_flight_stages"])
                self.assertEqual(result["forum_flight_stages"]["advanced"], 1)

        # Two sources can appear in a request, but cannot claim the same
        # selection or ticket. Legacy forum payments still count as payments.
        shared = dict(done, forum_flights=dict(line(1, 0, 0, 0, 0)["personal_flights"], promoted=0))
        self.assertEqual(aggregate(shared)["personal_flight_stages"]["advanced"], 1)
        self.assertEqual(aggregate(shared)["forum_flight_stages"]["replies"], 0)
        for bad in (dict(done, forum_flights=forum), dict(done, forum_flights=legacy["forum_flights"]),
                    dict(both, flights_advanced=1), dict(done, flights_advanced=0),
                    dict(line(1, 1, 0, 0, 0), forum_flights=dict(own, dispatched=0, paid=0, advanced=0, promoted=0))):
            self.assertIsNone(aggregate(bad)["personal_flight_stages"])

        selected = line(1, 1, 0, 0, 0)
        mixed = aggregate(legacy, line(1, 0, 0, 0, 0), selected, line(1, 1, 1, 0, 0), paid, both)
        self.assertEqual(mixed["personal_flight_stages"],
                         dict(lines=5, requests=5, replies=4, dispatched=3, paid=2, advanced=1))
        self.assertEqual(mixed["forum_flight_stages"]["lines"], 1)
        self.assertEqual(mixed["forum_flights"], dict(lines=2, paid=2, advanced=2, promoted=2))
        self.assertNotIn("secret", json.dumps(mixed))

        node, prelude = self.planner_card_prelude()
        rows = [aggregate(legacy), aggregate(line(0, 0, 0, 0, 0)), aggregate(selected), aggregate(paid), mixed]
        script = prelude + "const rows = " + json.dumps(rows) + """
console.log(JSON.stringify(rows.map(p => plannerCards(p).find(c => c.includes("本人经验补票决策")))));
"""
        old, zero, reply, pending, full = json.loads(subprocess.check_output([node, "-e", script], text=True))
        self.assertIsNone(old)
        self.assertIn("暂无请求样本", zero)
        self.assertIn("模型选中 1 次", reply)
        self.assertIn("引擎派发 0 次", reply)
        self.assertIn("实付 1 次，原步骤推进 0 次", pending)
        self.assertIn("覆盖 5/6 条线路", full)
        self.assertIn("带线索请求 5 次，模型选中 4 次", full)
        self.assertIn("引擎派发 3 次，实付 2 次，原步骤推进 1 次", full)
        self.assertNotIn("攻略升级", full)

    def planner_card_prelude(self):
        import re
        import shutil
        node = shutil.which("node")
        if not node:
            self.skipTest("node unavailable")
        source = Path(__file__).with_name("app.js").read_text()
        cards = re.search(r"\nfunction plannerCards\(.*?\n}\n", source, re.S).group(0)
        return node, "const metricCard = (...args) => args.join(' '), number = String;" + cards

    def test_planner_callback_cards(self):
        import subprocess
        node, prelude = self.planner_card_prelude()
        script = prelude + """
const callbacks = {lines: 2, calls: 6, dispatched: 3, received: 5, under_2s: 1,
                   from_2_to_under_5s: 2, from_5s: 2, request_deadline: 2, discarded: 2};
const rows = [{}, {callbacks: {lines: 1, calls: 0, received: 0}}, {callbacks}, {callbacks, outcomes: {}}];
console.log(JSON.stringify(rows.map(row => plannerCards({...row, lines: 3, calls: 18, dispatched: 9})
  .find(card => card.includes("规划回调")))));
"""
        absent, idle, active, with_outcomes = json.loads(subprocess.check_output([node, "-e", script], text=True))
        self.assertIn("暂无有效回执", absent)
        self.assertIn("暂无回调样本", idle)
        self.assertNotIn("丢弃", idle)
        self.assertEqual(active, with_outcomes)
        self.assertIn("覆盖 2/3 条线路，调用 6 次，派发 3 次", active)
        self.assertIn("收到回调 5 次", active)
        self.assertIn("不足 2 秒 1 次，2 秒至不足 5 秒 2 次，5 秒及以上 2 次", active)
        self.assertIn("请求到期 2 次，丢弃 2 次，两者可重叠", active)
        self.assertIn("无法判断原目标是否推进", active)

    def test_planner_decision_cards(self):
        import subprocess
        node, prelude = self.planner_card_prelude()
        script = prelude + """
const floor_stale = {lines: 2, before: 3, after: 1};
const floor_rechecks = {lines: 1, queued: 2, sent: 0};
const supply = {lines: 2, bought: 2, withdrawn: 1, failed: 1, gold: 70};
const training = {lines: 2, offers: 4, preparations: 3, route_starts: 1, pet_levels: 1};
const decisions = {lines: 2, calls: 9, kept: 1, wishes: 5, dispatched: 4, dispatch_failed: 1, invalid: 1, timeout: 1, stale: 1};
const stale_reasons = {lines: 2, before: 3, after: 7, wish: 1, action: 2, supply_need: 1, supply_quote: 0, training_quote: 1};
stale_reasons.before_state = {event: 1, floor: 0, life: 1, goal: 0, intent_until: 0, busy: 1};
stale_reasons.after_state = {event: 0, floor: 0, life: 0, goal: 1, intent_until: 1, busy: 0};
const triggers = {lines: 2, calls: 2, life: 1, changed: 1, completed: 1, blocked: 2, reviews: 1, budget: 9};
const idle = {
  triggers: {lines: 1, calls: 0, budget: 4}, timeout_reasons: {lines: 1, timeout: 0},
  stale_reasons: {lines: 1, before: 0, after: 0}, decisions: {lines: 1, calls: 0},
  training: {lines: 1, offers: 0}, floor_stale,
  supply: {lines: 1, bought: 0, withdrawn: 0, failed: 0, gold: 0}
};
const timeout_reasons = {lines: 2, timeout: 4, request: 1, before_callback: 2, after_callback: 1};
const rows = [{}, idle, {floor_stale, floor_rechecks, supply, training, decisions, stale_reasons,
                         triggers, timeout_reasons, outcomes: {}}];
const result = rows.map(row => plannerCards({...row, lines: 3}));
result.push(plannerCards({lines: 1, triggers: {lines: 1, calls: 0, budget: 0}}));
console.log(JSON.stringify(result));
"""
        cards = json.loads(subprocess.check_output([node, "-e", script], text=True))
        self.assertIn("未发生预算拦截", next(c for c in cards.pop() if "台账模型" in c))
        absent, idle, active = (next(c for c in group if "台账模型" in c) for group in cards)
        self.assertIn("缺少完整触发统计", absent)
        self.assertIn("暂无调用样本", idle)
        self.assertIn("预算拦截 4 次", idle)
        self.assertIn("覆盖 2/3 条线路，调用 2 次", active)
        self.assertIn("首次观察 1、状态变化 1、工作完成 1、受阻 2、复盘 1", active)
        self.assertIn("可重叠", active)
        self.assertIn("预算拦截 9 次，未发起调用", active)
        absent, idle, expired = (next(c for c in group if "规划超时" in c) for group in cards)
        self.assertIn("暂无有效回执", absent)
        self.assertIn("暂无超时样本", idle)
        self.assertIn("覆盖 2/3 条线路", expired)
        self.assertIn("超时 4 次", expired)
        self.assertIn("请求到期 1 次，回调前 2 次，回调后 1 次", expired)
        self.assertIn("未派发", expired)
        absent, idle, stale = (next(c for c in group if "规划失效" in c) for group in cards)
        self.assertIn("暂无有效回执", absent)
        self.assertIn("暂无失效样本", idle)
        self.assertIn("覆盖 2/3 条线路", stale)
        self.assertIn("回调前 3 次，回调后 7 次", stale)
        self.assertIn("状态变化 2 次", stale)
        self.assertIn("回调前新事件 1、换图 0、等级或转数变化 1、目标变化 0、意图期限变化 0、未就绪 1", stale)
        self.assertIn("回调后新事件 0、换图 0、等级或转数变化 0、目标变化 1、意图期限变化 1、未就绪 0", stale)
        self.assertNotIn("新事件", idle)
        self.assertIn("愿望 1、行动 2、补给需求 1、补给报价 0、练级方案 1", stale)
        self.assertIn("未派发", stale)
        absent, idle, chosen = (next(c for c in group if "规划选择" in c) for group in cards)
        self.assertIn("暂无有效回执", absent)
        self.assertIn("暂无调用样本", idle)
        self.assertIn("覆盖 2/3 条线路，调用 9 次", chosen)
        self.assertIn("保留原计划 1 次，优先愿望 5 次", chosen)
        self.assertIn("派发 4 次，派发失败 1 次", chosen)
        self.assertIn("无效回复 1 次，超时 1 次，失效 1 次", chosen)
        self.assertIn("优先愿望可与派发重叠", chosen)
        self.assertIn("无法判断原目标是否推进", chosen)
        absent, empty_training, active = (next(c for c in group if "练级准备" in c) for group in cards)
        self.assertIn("暂无有效回执", absent)
        self.assertIn("暂无可选方案样本", empty_training)
        self.assertIn("覆盖 1/3 条线路", empty_training)
        self.assertIn("提供方案 4 次，派发准备动作 3 次", active)
        self.assertIn("覆盖 2/3 条线路", active)
        self.assertIn("售杂物后启动原路线 1 次，原出战宠在目标区域升级 1 次", active)
        self.assertIn("无法据此判断原目标是否接回", active)
        unknown, zero, actual = (next(c for c in group if "模型补给" in c) for group in cards)
        self.assertIn("暂无有效回执", unknown)
        self.assertIn("暂无执行结果", zero)
        self.assertIn("覆盖 1/3 条线路", zero)
        self.assertIn("购买 2 次，柜台取回 1 次", actual)
        self.assertIn("覆盖 2/3 条线路", actual)
        self.assertIn("支出 70 石币，购买流程启动后失败 1 次", actual)
        self.assertIn("无法据此判断原目标是否推进", actual)
        absent, partial, full = (next(c for c in group if "换图作废" in c) for group in cards)
        self.assertIn("暂无有效回执", absent)
        self.assertIn("未见重查记录", partial)
        self.assertIn("回调前 3 次，回调后 1 次", full)
        self.assertIn("覆盖 2/3 条线路", full)
        self.assertIn("重查覆盖 1/3 条线路，排队 2 次，发出 0 次", full)

    def test_planner_flight_cards(self):
        import subprocess
        node, prelude = self.planner_card_prelude()
        script = prelude + """
const flights = {lines: 2, paid: 3, advanced: 2};
const forum_flights = {lines: 1, paid: 2, advanced: 1, promoted: 1};
const cases = [{}, {flights: {lines: 1, paid: 0}}, {flights, forum_flights},
  {flights, forum_flights, other_flights: {lines: 1, paid: 1, advanced: 0}, outcomes: {}},
  {flights, forum_flights, other_flights: {lines: 1, paid: 0, advanced: 0}}];
console.log(JSON.stringify(cases.map(row => plannerCards({...row, lines: 3}).find(c => c.includes("补票")))));
"""
        missing, empty, legacy, mixed, only = json.loads(subprocess.check_output([node, "-e", script], text=True))
        self.assertIn("暂无有效回执", missing)
        self.assertIn("暂无付费样本", empty)
        self.assertIn("未见有效论坛分项", empty)
        self.assertNotIn("其余补票", legacy)
        self.assertIn("同批线路的其余补票，暂无付费样本", only)
        self.assertIn("同批线路的其余补票，付费 1 次，原步骤推进 0 次", mixed)
        self.assertIn("付费 3 次，原步骤推进 2 次", mixed)
        self.assertIn("覆盖 2/3 条线路", mixed)
        self.assertIn("覆盖 1/3 条线路，付费 2 次，原步骤推进 1 次，攻略升级 1 次", mixed)

    def test_resume_attempts_by_process(self):
        row = dict(resume_inherited=0, resume_queued=12, resume_pending=1, resume_applied=17,
                   resumed=4, resume_failed=7, private="secret")
        inherited = dict(row, resume_inherited=2, resume_queued=0, resume_pending=2,
                         resume_applied=0, resumed=0, resume_failed=0)

        def aggregate(*rows):
            return dashboard.work_blocks([{"work_ledger": r} for r in rows] + [{}])["resume"]

        # Opposite discrepancies must not cancel across lines.
        bad = [dict(row, resume_queued=n) for n in (11, 13)]
        bad.extend(dict(row, resume_applied=n) for n in (True, -1, 2.5, "17"))
        bad.append({"resume_queued": 0})
        self.assertIsNone(aggregate(*bad))
        self.assertEqual(aggregate(row, inherited, *bad), dict(
            lines=2, total_lines=10, resume_inherited=2, resume_queued=12, resume_pending=3,
            resume_applied=17, resumed=4, resume_failed=7, decided=11))
        self.assertEqual(aggregate(inherited)["decided"], 0)

    def test_resume_miss_coverage(self):
        zero = dict.fromkeys(dashboard.RESUME_MISSES, 0)
        row = dict(resume_inherited=0, resume_queued=3, resume_pending=0,
                   resume_applied=5, resumed=1, resume_failed=2)
        good = dict(row, resume_misses=dict(zero, blocked=1, deadline=1))
        bad = [dict(row, resume_misses=dict(zero, blocked=n)) for n in (1, 3, True, 2.0, "2")]
        bad.extend([dict(row, resume_misses=dict(zero, blocked=-1, deadline=3)),
                    dict(row, resume_misses={"deadline": 2}), dict(row, resume_misses=None)])
        rows = [good, row, *bad, dict(good, resume_pending=1)]
        totals = dashboard.work_blocks([{"work_ledger": r} for r in rows])["resume"]
        self.assertEqual(totals["resume_failed"], 2 * (len(rows) - 1))
        self.assertEqual(totals["misses"], dict(lines=1, count=2, reasons=good["resume_misses"]))
        empty = dict(row, resume_misses=zero, resumed=3, resume_failed=0)
        self.assertEqual(dashboard.resume_totals([empty], 1)["misses"]["count"], 0)

    def test_peer_fare_cards(self):
        import re
        import subprocess
        node, prelude = self.planner_card_prelude()
        source = Path(__file__).with_name("app.js").read_text()
        cards = re.search(r"\nfunction workBlockCards\(.*?\n}\n", source, re.S).group()
        script = prelude + cards + """
const rows = [null, {lines:1, requests:0},
  {lines:6, requests:6, forage_replies:5, trips:4, funded:3, resumed:2, completed:1}];
const cardsFor = (peer_fare, own_fare_gap) => workBlockCards({total_lines:7, planner:{lines:7, peer_fare, own_fare_gap}})
  .filter(c => c.includes("采猎筹款"));
const own = {...rows[2], lines:5, expired_short:1};
console.log(JSON.stringify([...rows.map(row => cardsFor(row)[0]), cardsFor(rows[2], own),
  cardsFor(null, rows[1]), cardsFor(null, own)]));
"""
        missing, empty, mixed, both, (own_empty,), (own,) = json.loads(
            subprocess.check_output([node, "-e", script], text=True))
        self.assertEqual(both, [mixed, own])
        self.assertIn("本人上趟差额", own_empty)
        self.assertIn("暂无请求样本", own_empty)
        self.assertNotIn("完成原任务", own_empty)
        self.assertIn("覆盖 5/7 条线路", own)
        self.assertIn("带本人上趟差额的请求 6 次，模型选择采猎 5 次", own)
        self.assertIn("引擎派出 4 次，筹足 3 次，到期未筹足 1 次，接回原任务 2 次，完成原任务 1 次", own)
        self.assertIn("不能相加", own)
        self.assertNotIn("到期未筹足", mixed)
        self.assertIsNone(missing)
        self.assertIn("暂无请求样本", empty)
        self.assertNotIn("完成原任务", empty)
        self.assertIn("覆盖 6/7 条线路", mixed)
        self.assertIn("带同伴完成先例的请求 6 次，模型选择采猎 5 次", mixed)
        self.assertIn("引擎派出 4 次，筹足 3 次，接回原任务 2 次，完成原任务 1 次", mixed)
        self.assertNotIn("%", mixed)

    def test_work_block_cards(self):
        import re
        import shutil
        import subprocess
        node = shutil.which("node")
        if not node:
            self.skipTest("node unavailable")
        source = Path(__file__).with_name("app.js").read_text()
        cards = re.search(r"\nfunction workBlockCards\(.*?\n}\n", source, re.S).group()
        script = "const metricCard = (...args) => args.join(' '), number = String, plannerCards = () => [];" + cards + """
const pending = {lines:1, total_lines:2, resume_inherited:1, resume_queued:0, resume_pending:1,
                 resume_applied:3, resumed:0, resume_failed:0, decided:0};
const rows = [null, pending, {...pending, resume_queued:2, resumed:1, resume_failed:1, decided:2}];
rows.push({...rows[2], misses:{lines:1, count:1, reasons:{deadline:1}}},
          {...pending, misses:{lines:1, count:0, reasons:{}}});
const receipts = rows.map(resume => workBlockCards({resume}).find(c => c.includes("台账接回")));
const counts = {blocks:4, block_lines:2, total_lines:3, reason_lines:1,
  by_reason:{no_spot:2, gold:1, item:0, pet_weak:0, quest_location:0, route:0}};
const events = {total_lines:3, release_lines:1, block_releases:0, switch_lines:2, switched_after_block:1,
  filler_lines:1, fillers:0, fillers_closed:1};
console.log(JSON.stringify([...receipts, workBlockCards({})[0], workBlockCards(counts)[0],
  workBlockCards({})[1], workBlockCards(events)[1],
  workBlockCards({...events, block_releases:2, average_blocked_minutes:12.5})[1]]));
"""
        output = subprocess.check_output([node, "-e", script], text=True)
        missing, pending, done, detailed, zero, absent, partial, unknown, empty, released = json.loads(output)
        self.assertEqual(unknown.count("暂无有效回执"), 3)
        self.assertIn("暂无已结束样本（覆盖 1/3", empty)
        self.assertIn("改做别的 1 次（覆盖 2/3", empty)
        self.assertIn("新开补缺目标 0 个，按时补上 1 个", empty)
        self.assertIn("已结束 2 次，平均受阻 12.5 分钟", released)
        self.assertNotIn("%", unknown + empty + released)
        self.assertIn("暂无完整一致的原因分项", absent)
        self.assertNotIn("没有合适的练级点 0", absent)
        self.assertIn("4 次（覆盖 2/3", partial)
        self.assertIn("原因覆盖 1/3 条线路：没有合适的练级点 2", partial)
        self.assertIn("同一目标重试可重复记账", partial)
        self.assertIn("暂无有效回执", missing)
        self.assertIn("暂无已判定样本", pending)
        self.assertIn("待定 1", pending)
        self.assertIn("覆盖 1/2", done)
        self.assertIn("已判定 2 次，接回 1 次，未接回 1 次", done)
        self.assertIn("意图应用 3 次", done)
        self.assertIn("未接回原因缺报或计数不一致", done)
        self.assertIn("原因覆盖 1/2 条线路，解释 1/1 次未接回", detailed)
        self.assertIn("超过接回时限 1", detailed)
        self.assertNotIn("再次受阻", detailed)
        self.assertIn("覆盖线路暂无未接回记录", zero)
        self.assertNotIn("%", pending + done)

    def test_work_block_reason_coverage(self):
        zero = dict.fromkeys(dashboard.WORK_BLOCK_REASONS, 0)

        def totals(*rows):
            return dashboard.work_blocks([{"work_ledger": row} for row in rows] + [{}])

        missing = {"blocks": 3}
        self.assertIsNone(totals(missing)["by_reason"])
        empty = dict(blocks=0, blocked_by_reason=zero)
        self.assertEqual(totals(empty)["by_reason"], zero)
        valid = dict(blocks=3, blocked_by_reason=dict(zero, no_spot=2, gold=1))
        bad = [dict(blocks=1, blocked_by_reason=dict(zero, no_spot=n))
               for n in (0, 2, True, -1, 1.0, "1")]
        bad.extend([dict(blocks=1, blocked_by_reason={"no_spot": 1}), dict(empty, blocks=False)])
        self.assertIsNone(totals(*bad)["by_reason"])
        total = totals(valid, missing, empty, *bad)
        self.assertEqual(total["by_reason"], valid["blocked_by_reason"])
        self.assertEqual(total["reason_lines"], 2)
        self.assertEqual(total["block_lines"], 10)
        self.assertEqual(total["total_lines"], 12)
        self.assertEqual(total["blocks"], 13)

    def test_work_block_events_need_matching_process_counters(self):
        def totals(*rows):
            return dashboard.work_blocks([{"work_ledger": row} for row in rows])

        invalid = totals({"block_releases": 1, "fillers": 1}, {"blocked_seconds": 600, "fillers_closed": 1},
                         {"block_releases": 0, "blocked_seconds": 600, "switched_after_block": False},
                         {"block_releases": True, "blocked_seconds": 60, "switched_after_block": -1})
        for key in ("block_releases", "blocked_seconds", "average_blocked_minutes",
                    "switched_after_block", "fillers", "fillers_closed"):
            self.assertIsNone(invalid[key])
        inherited = totals(dict(blocks=0, block_releases=0, blocked_seconds=0, switched_after_block=1,
                                fillers=0, fillers_closed=1))
        self.assertEqual(inherited["switched_after_block"], 1)
        self.assertEqual(inherited["fillers_closed"], 1)
        self.assertEqual(inherited["block_releases"], 0)
        self.assertIsNone(inherited["average_blocked_minutes"])
        self.assertNotIn("switched_share", inherited)

    def test_work_blocks_sum_across_lines(self):
        lines = [
            {"work_ledger": {"mode": "on", "blocks": 4, "block_releases": 2, "blocked_seconds": 1500,
                             "switched_after_block": 3, "fillers": 1, "fillers_closed": 1,
                             "blocked_by_reason": {"quest_location": 3, "gold": 1, "某人": 9,
                                                   "no_spot": 0, "item": 0, "pet_weak": 0, "route": 0}}},
            {"work_ledger": {"mode": "on", "blocks": 0, "block_releases": 1, "blocked_seconds": "bad"}},
            {"humans": 0},
        ]
        total = dashboard.work_blocks(lines)
        self.assertEqual(total["blocks"], 4)
        self.assertEqual(total["blocked_seconds"], 1500)
        self.assertEqual(total["by_reason"], {"no_spot": 0, "pet_weak": 0, "gold": 1, "item": 0,
                                              "quest_location": 3, "route": 0})
        self.assertEqual(total["average_blocked_minutes"], 12.5)
        self.assertEqual(total["block_releases"], 2)
        self.assertEqual(total["switched_after_block"], 3)
        for key in ("release_lines", "switch_lines", "filler_lines"):
            self.assertEqual(total[key], 1)
        self.assertEqual(total["mode"], "on")
        self.assertIsNone(dashboard.work_blocks([{"humans": 1}]))
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "unified-world").touch()
            (root / "resident-world.json").write_text(json.dumps({"updated": int(time.time()), "lines": [
                {"humans": 0, "residents": [], "work_ledger": {"blocks": 2}}]}))
            with patch.object(dashboard, "game_saves", return_value={"residents": []}):
                game = dashboard.game_world(root / "saserver-ai.db")
            self.assertEqual(game["live"]["work_blocks"]["blocks"], 2)
            self.assertNotIn("work_ledger", game["live"]["lines"][0])

    def test_spend_funnel_block_split_and_room_sum_across_lines(self):
        lines = [
            {"spend_funnel": {"no_candidates": 3, "room_queued": 2, "room_stored": 1, "floor_raised": 4, "floor_exchanged": 1,
                              "no_candidates_pet": {"pets_full": 2, "budget": 1},
                              "no_candidates_item": {"bag_full": 1, "unusable": 2}}},
            {"spend_funnel": {"no_candidates": 2, "room_queued": 1, "room_dropped": 1, "floor_raised": 2,
                              "no_candidates_pet": {"pets_full": 1, "none": 1},
                              "no_candidates_item": {"budget": 2}}},
            {"spend_funnel": {"no_candidates": 1, "no_candidates_pet": {"cooldown": 1},
                              "no_candidates_item": {"taken": 1, "free text": 5}}},
        ]
        funnel = dashboard.spend_funnel(lines)
        self.assertEqual(funnel["no_candidates"], 6)
        self.assertEqual((funnel["room_queued"], funnel["room_stored"], funnel["room_dropped"]), (3, 1, 1))
        self.assertEqual((funnel["floor_raised"], funnel["floor_exchanged"]), (6, 1))
        self.assertEqual(funnel["no_candidates_pet"], {"pets_full": 3, "bag_full": 0, "budget": 1, "cooldown": 1,
                                                       "life_cap": 0, "taken": 0, "unusable": 0, "other": 0, "none": 1})
        self.assertEqual(funnel["no_candidates_item"], {"pets_full": 0, "bag_full": 1, "budget": 2, "cooldown": 0,
                                                        "life_cap": 0, "taken": 1, "unusable": 2, "other": 0, "none": 0})
        # Each line's reasons add up to that line's no_candidates, and so do the sums.
        self.assertEqual(sum(funnel["no_candidates_pet"].values()), funnel["no_candidates"])
        self.assertEqual(sum(funnel["no_candidates_item"].values()), funnel["no_candidates"])

    def test_game_financial_interactions_keep_offline_freight_and_filter_event_kinds(self):
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "unified-world").touch()
            (root / "resident-world.json").write_text(json.dumps({
                "updated": int(time.time()),
                "lines": [{"residents": [{"Profile": "online", "Name": "在线", "Mount": ""}]}],
            }))
            saved = {"residents": [
                {"Profile": "online", "Name": "在线", "History": [
                    {"kind": "摊位买入", "peer": "卖家", "at": 12, "text": "买入宠物"},
                    {"kind": "交易", "peer": "居民", "at": 13, "text": "交付装备", "points": 2},
                    {"kind": "私信", "at": 14, "text": "不加入经济列表"},
                ]},
                {"Profile": "offline", "Name": "离线", "History": [
                    {"kind": "摊位售出", "peer": "买家", "at": 11, "text": "售出宠物"},
                    {"kind": "货运结算", "at": 15, "text": "净收益 +600 石币"},
                    {"kind": "交货", "at": 15, "text": "交货入账"},
                    {"kind": "石币流水", "at": 15, "text": "分件收款", "goldDelta": 600},
                ]},
            ]}
            with patch.object(dashboard, "game_saves", return_value=saved):
                world = dashboard.game_world(root / "saserver-ai.db")
            self.assertEqual(len(world["residents"]), 1)
            rows = world["financial_interactions"]
            self.assertEqual([(row["Category"], row["Kind"]) for row in rows],
                             [("交易", "交易"), ("交易", "摊位买入"),
                              ("交易", "摊位售出"), ("经济", "货运结算")])
            self.assertEqual(rows[-1]["Actor"], "离线")
            self.assertEqual(rows[0]["Points"], 2)
            self.assertEqual(rows[1]["Peer"], "卖家")

    def test_game_financial_archive_recovers_rolled_off_current_life_without_duplicates(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "saserver-ai.db"
            key = "ai-player:v1:1:test"
            old = {"seq": 1, "kind": "货运结算", "at": 11, "text": "上一生涯"}
            boundary = {"seq": 2, "kind": "新生涯", "at": 12, "text": "第 2 生涯"}
            freight = {"seq": 3, "kind": "货运结算", "at": 13, "text": "当前货运"}
            sale = {"seq": 4, "kind": "摊位售出", "at": 14, "text": "当前摆摊"}
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE ai_resident_history (profile TEXT, seq INTEGER, event TEXT)")
                db.executemany("INSERT INTO ai_resident_history VALUES (?,?,?)",
                               [(key, event["seq"], json.dumps(event)) for event in (old, boundary, freight, sale)])
            actors = [{"Profile": key, "Name": "角色", "History": [sale], "aiLivelihood": {"generation": 2}}]
            rows = dashboard.resident_financial_interactions(path, actors)
            self.assertEqual([row["Text"] for row in rows], ["当前摆摊", "当前货运"])

    def test_resident_history_exports_archive_and_falls_back_to_legacy_history(self):
        profile = "ai-player:v1:1:reef"
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / ".local").mkdir()
            db = sqlite3.connect(root / ".local" / "saserver-ai.db")
            db.execute("CREATE TABLE kv (key TEXT, value TEXT)")
            db.execute("INSERT INTO kv VALUES (?, ?)", (profile, json.dumps({"Name": "礁芽·AI",
                "Items": "not part of export", "aiHistory": [{"seq": 2, "kind": "升级"}]})))
            db.commit()
            with patch.object(dashboard, "REPO", root):
                route = "/api/resident-history?profile=" + profile
                _, body = self.request(route)
                self.assertEqual([row["seq"] for row in json.loads(body)["events"]], [2])
                db.execute("CREATE TABLE ai_resident_history(profile TEXT, seq INTEGER, event TEXT)")
                db.executemany("INSERT INTO ai_resident_history VALUES (?, ?, ?)", [
                    (profile, 2, '{"seq":2,"kind":"升级"}'), (profile, 1, '{"seq":1,"kind":"创建"}'),
                    ("ai-player:v1:1:other", 1, '{"seq":1,"kind":"其他居民"}'),
                ])
                db.commit()
                headers, body = self.request(route)
                self.assertIn(b"Content-Disposition: attachment", headers)
                archive = json.loads(body)
                self.assertTrue(archive["has_archive"])
                self.assertEqual([row["seq"] for row in archive["events"]], [1, 2])
                self.assertNotIn("Items", archive)
                self.assertEqual(self.request("/8802" + route)[1], body)
                self.assertIn(b"400", self.request("/api/resident-history?profile=private")[0])
                db.executemany("INSERT INTO ai_resident_history VALUES (?, ?, ?)", [
                    (profile, 3, '{"seq":3,"kind":"石币流水","goldDelta":20,"goldBalance":20}'),
                    (profile, 4, '{"seq":4,"kind":"石币流水","goldDelta":-20,"goldBalance":0}'),
                    ("ai-player:v1:1:other", 2, '{"seq":2,"kind":"石币流水","goldDelta":500,"goldBalance":500}'),
                ])
                db.commit()
                headers, body = self.request(route + "&view=money")
                self.assertNotIn(b"Content-Disposition", headers)
                wallet = json.loads(body)
                self.assertEqual((wallet["income"], wallet["spent"]), (20, 20))
                self.assertEqual([event["goldBalance"] for event in wallet["events"]], [0, 20])
                self.assertEqual(wallet["market"]["events"], [])
                db.executemany("INSERT INTO ai_resident_history VALUES (?, ?, ?)", [
                    (profile, 5, '{"seq":5,"kind":"摊位售出","text":"成交 100 石币，税 10","goldDelta":90}'),
                    (profile, 6, '{"seq":6,"kind":"摊位买入","goldDelta":-42}'),
                    (profile, 7, '{"seq":7,"kind":"交易","text":"互换可用的备用装备"}'),
                    ("ai-player:v1:1:other", 3, '{"seq":3,"kind":"摊位售出","goldDelta":500}'),
                    *((profile, seq, json.dumps({"seq": seq, "kind": "石币流水", "goldDelta": 1}))
                      for seq in range(8, 32)),
                ])
                db.commit()
                wallet = json.loads(self.request(route + "&view=money")[1])
                market = wallet["market"]
                self.assertEqual((wallet["income"], wallet["spent"]), (134, 62))
                self.assertEqual((market["stall_sales"], market["stall_income"]), (1, 90))
                self.assertEqual((market["stall_buys"], market["stall_spent"]), (1, 42))
                self.assertEqual(market["direct_trades"], 1)
                self.assertEqual([event["seq"] for event in market["events"]], [7, 6, 5])
                self.assertTrue(all(event["kind"] == "石币流水" for event in wallet["events"]))
            db.close()

    def test_wallet_uses_life_markers_for_current_and_retired_money(self):
        profile = "ai-player:v1:1:reef"
        with TemporaryDirectory() as directory:
            path = Path(directory) / "game.db"
            with sqlite3.connect(path) as db:
                db.execute("CREATE TABLE kv (key TEXT, value TEXT)")
                db.execute("CREATE TABLE ai_resident_history(profile TEXT, seq INTEGER, event TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [
                    (profile, json.dumps({"Gold": 119, "aiLivelihood": {"generation": 2}})),
                    (f"retired-resident:v1:{profile}:1", json.dumps({
                        "Gold": 1490, "aiLivelihood": {"generation": 1},
                        "aiHistory": [{"seq": 5, "kind": "新生涯", "text": "第 2 生涯"}],
                    })),
                ])
                rows = [
                    {"seq": 1, "kind": "石币流水", "goldDelta": 200},
                    {"seq": 2, "kind": "摊位售出", "goldDelta": 90, "goldBalance": 1290},
                    {"seq": 3, "kind": "石币流水", "goldDelta": 200, "goldBalance": 1490},
                    {"seq": 4, "kind": "居民退役"},
                    {"seq": 5, "kind": "新生涯", "text": "第 2 生涯以 Lv.1 出生"},
                    {"seq": 6, "kind": "摊位售出", "goldDelta": 30, "goldBalance": 130},
                    {"seq": 7, "kind": "摊位买入", "goldDelta": -11, "goldBalance": 119},
                    {"seq": 8, "kind": "交易", "text": "以物易物"},
                ]
                db.executemany("INSERT INTO ai_resident_history VALUES (?, ?, ?)", [
                    (profile, e["seq"], json.dumps(e, ensure_ascii=False)) for e in rows
                ])
            wallet = dashboard.game_history_archive(path, profile, money=True)
            self.assertEqual((wallet["generation"], wallet["opening_balance"], wallet["balance"]), (2, 100, 119))
            self.assertEqual((wallet["income"], wallet["spent"], wallet["unreconciled"]), (30, 11, 0))
            self.assertEqual([e["seq"] for e in wallet["market"]["events"]], [8, 7, 6])
            self.assertEqual(wallet["market"]["direct_trades"], 1)
            prior = wallet["previous"]
            self.assertEqual((prior["generation"], prior["opening_balance"], prior["balance"]), (1, 1000, 1490))
            self.assertEqual((prior["income"], prior["spent"], prior["unreconciled"]), (490, 0, 0))
            self.assertEqual(prior["market"]["stall_income"], 90)
            self.assertNotIn("events", prior)

    def test_wallet_does_not_label_missing_life_marker_as_current(self):
        profile = "ai-player:v1:1:reef"
        with TemporaryDirectory() as directory:
            path = Path(directory) / "game.db"
            with sqlite3.connect(path) as db:
                db.execute("CREATE TABLE kv (key TEXT, value TEXT)")
                db.execute("CREATE TABLE ai_resident_history(profile TEXT, seq INTEGER, event TEXT)")
                db.execute("INSERT INTO kv VALUES (?, ?)", (profile, json.dumps({
                    "Gold": 12030, "aiLivelihood": {"generation": 2},
                })))
                db.execute("INSERT INTO ai_resident_history VALUES (?, ?, ?)", (profile, 1, json.dumps({
                    "seq": 1, "kind": "石币流水", "goldDelta": 30, "goldBalance": 12030,
                })))
            wallet = dashboard.game_history_archive(path, profile, money=True)
            self.assertIsNone(wallet["generation"])
            self.assertEqual((wallet["opening_balance"], wallet["income"]), (12000, 30))
            self.assertNotIn("previous", wallet)

    def test_real_game_data_contains_only_ai_profiles(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "game.db"
            db = sqlite3.connect(path)
            db.execute("CREATE TABLE kv (key TEXT, value TEXT)")
            db.executemany("INSERT INTO kv VALUES (?, ?)", [
                ("ai-player:v1:1:reef", json.dumps({"Name": "礁芽·AI", "aiMount": "老虎", "Level": 4,
                    "Items": "private", "aiHistory": [{"kind": "升级", "text": "Lv.3 → Lv.4"}]})),
                ("unrelated", json.dumps({"Name": "别的资料"})),
            ])
            db.commit()
            db.close()
            result = dashboard.game_saves(path)
        self.assertIsNotNone(result["updated"])
        self.assertEqual(len(result["residents"]), 1)
        self.assertEqual(result["residents"][0]["aiMount"], "老虎")
        self.assertEqual(result["residents"][0]["History"][0]["kind"], "升级")
        self.assertNotIn("Items", result["residents"][0])

    def request(self, path, method="GET"):
        message = f"{method} {path} HTTP/1.1\r\nHost: localhost\r\n\r\n".encode()
        response = MemoryHandler(message, ("127.0.0.1", 1), None).response
        return response.split(b"\r\n\r\n", 1)

    def test_large_responses_are_gzipped_only_when_accepted(self):
        import gzip
        plain = MemoryHandler(b"GET /app.js HTTP/1.1\r\nHost: localhost\r\n\r\n", ("127.0.0.1", 1), None).response
        headers, body = plain.split(b"\r\n\r\n", 1)
        self.assertNotIn(b"Content-Encoding", headers)
        zipped = MemoryHandler(b"GET /app.js HTTP/1.1\r\nHost: localhost\r\nAccept-Encoding: gzip, br\r\n\r\n",
                               ("127.0.0.1", 1), None).response
        zheaders, zbody = zipped.split(b"\r\n\r\n", 1)
        self.assertIn(b"Content-Encoding: gzip", zheaders)
        self.assertIn(f"Content-Length: {len(zbody)}".encode(), zheaders)
        self.assertEqual(gzip.decompress(zbody), body)
        self.assertLess(len(zbody), len(body))
        self.assertIn(b"Vary: Accept-Encoding", headers)
        self.assertIn(b"Vary: Accept-Encoding", zheaders)

    def test_gzip_negotiation_honours_q_values(self):
        cases = {"gzip": True, "gzip, br": True, "GZIP;q=0.5": True, "br, *": True,
                 "gzip;q=0, identity": False, "gzip; q=0.0": False, "identity": False,
                 "*;q=0": False, "*, gzip;q=0": False, "gzip;q=0, *": False, "": False,
                 "x-gzip": True, "gzip;q=bad": False}
        for header, want in cases.items():
            with self.subTest(header=header):
                self.assertEqual(dashboard.accepts_gzip(header), want)
        refused = MemoryHandler(b"GET /app.js HTTP/1.1\r\nHost: localhost\r\nAccept-Encoding: gzip;q=0, identity\r\n\r\n",
                                ("127.0.0.1", 1), None).response
        rheaders, _ = refused.split(b"\r\n\r\n", 1)
        self.assertNotIn(b"Content-Encoding", rheaders)
        self.assertIn(b"Vary: Accept-Encoding", rheaders)

    def test_snapshot_and_source_rules(self):
        headers, body = self.request("/api/snapshot?campaign=residents-10000")
        self.assertIn(b"200 OK", headers)
        self.assertIn(b"Cache-Control: no-store", headers)
        snapshot = json.loads(body)
        self.assertEqual(snapshot["rules"]["max_level"], 140)
        self.assertEqual(snapshot["rules"]["min_rebirth_level"], 80)
        self.assertEqual(snapshot["rules"]["event_ids"], [39, 40, 42, 46])
        if not snapshot["residents"]:
            self.skipTest("needs local training-run data under STONEAGE_ROOT/.local/simulation")
        names = {resident["Name"] for resident in snapshot["residents"]}
        self.assertEqual(len(names), len(snapshot["residents"]))
        self.assertIn(len(names), range(2, 17))
        self.assertGreaterEqual(snapshot["series"][-1]["round"], 20000)
        self.assertTrue(snapshot["development"])
        self.assertTrue(snapshot["tests"])
        self.assertTrue(any(r.get("Activity") for r in snapshot["residents"]))
        self.assertTrue(snapshot["histories"])

    def test_routes_and_method_limits(self):
        for path in ("/", "/app.js", "/style.css", "/work.js", "/resident-story.js", "/bbs.js"):
            headers, body = self.request(path)
            self.assertIn(b"200 OK", headers)
            self.assertTrue(body)
        headers, body = self.request("/", "HEAD")
        self.assertIn(b"200 OK", headers)
        self.assertFalse(body)
        headers, _ = self.request("/8802?campaign=residents-10000")
        self.assertIn(b"308", headers)
        self.assertIn(b"Location: /8802/?campaign=residents-10000", headers)
        for path in ("/", "/app.js", "/style.css"):
            self.assertEqual(self.request("/8802" + path)[1], self.request(path)[1])
        headers, _ = self.request("/8802/api/snapshot?campaign=residents-10000", "HEAD")
        self.assertIn(b"200 OK", headers)
        self.assertIn(b"404", self.request("/88020/")[0])
        headers, _ = self.request("/%2e%2e/server.py")
        self.assertIn(b"404", headers)
        headers, _ = self.request("/api/snapshot?campaign=../test")
        self.assertIn(b"400", headers)
        headers, _ = self.request("/api/snapshot", "POST")
        self.assertIn(b"501", headers)

    def test_resident_forum_renders_boards_posts_and_adoptions(self):
        now = 1_800_000_000
        post = {"v": 1, "id": 3, "line": 1, "board": "train", "author": "ai-player:v1:1:reef", "authorName": "礁芽·AI",
                "created": now - 600, "adopted": 2, "succeeded": 1, "poor": 0, "failed": 1,
                "scored": True, "support": 1, "oppose": 1, "points": 9,
                "votes": {"ai-player:v1:1:a": 1, "ai-player:v1:1:b": -1},
                "training": {"floor": 100, "floorName": "<b>渔村外</b>", "area": 7, "x": 150, "y": 620,
                             "levelMin": 20, "levelMax": 22, "party": 1, "xpPerMinute": 120.4, "score": 1.5,
                             "minutes": 6, "battles": 10, "windows": 2, "petDowns": 1, "monsters": ["乌力", "布伊"]},
                "adoptions": [
                    {"reader": "ai-player:v1:1:a", "readerName": "甲", "at": now - 300, "level": 21,
                     "xpPerMinute": 110, "minutes": 3, "battles": 5, "result": "good"},
                    {"reader": "ai-player:v1:1:b", "readerName": "乙", "at": now - 200, "level": 20,
                     "xpPerMinute": 0, "minutes": 2, "battles": 1, "petDowns": 2, "result": "fail"}]}
        old = {"v": 1, "id": 1, "line": 1, "board": "train", "authorName": "旧帖", "created": now - 7 * 3600,
               "training": {"floorName": "萨村", "x": 1, "y": 2, "levelMin": 5, "levelMax": 5, "party": 2,
                            "xpPerMinute": 30, "minutes": 4, "battles": 8}}
        with TemporaryDirectory() as directory:
            path = Path(directory) / "saserver-ai.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [
                    ("bbs:post:1:train:003", json.dumps(post, ensure_ascii=False)),
                    ("bbs:post:1:train:001", json.dumps(old, ensure_ascii=False)),
                    ("bbs:post:1:train:002", "not json"),
                    ("bbs:post:1:train:004", json.dumps({"board": "train", "adopted": "many"})),
                    ("bbs:post:1:other:001", json.dumps({"board": "secret", "id": 9})),
                    ("ai-player:v1:1:reef", json.dumps({"Name": "礁芽·AI"})),
                ])
            forum = dashboard.resident_forum(path, now)
        self.assertTrue(forum["available"])
        self.assertEqual([b["name"] for b in forum["boards"]], ["练级情报", "任务攻略", "交易公告板", "组队", "求助", "闲聊"])
        train = forum["boards"][0]
        self.assertEqual((train["count"], [p["id"] for p in train["posts"]]), (2, [3, 1]))
        first, second = train["posts"]
        self.assertEqual(first["title"], "<b>渔村外</b> (150,620) · Lv20–22")  # escaped by the page, not here
        self.assertEqual(first["facts"], ["每分钟实得 120.4 经验（缺基础记录，未验证）", "10 场战斗、6 分钟", "单人", "宠物倒下 1 次", "遇到 乌力、布伊"])
        self.assertEqual(first["summary"], "2 位居民照着试过：相符 1，偏低 0，失败 1")
        self.assertFalse(first["stale"])
        self.assertEqual([(a["reader"], a["result"], a["color"]) for a in first["adoptions"]],
                         [("乙", "没有成功", "red"), ("甲", "效果相符", "mint")])
        self.assertEqual(first["adoptions"][0]["text"], "Lv20 去试，每分钟实得 0 经验（缺基础记录，未验证），1 场，宠物倒下 2 次")
        self.assertNotIn("ai-player:", json.dumps(forum))  # names only, no profile keys
        self.assertEqual((second["title"], second["stale"], second["summary"]),
                         ("萨村 (1,2) · Lv5", True, "还没有居民照着去试"))
        self.assertIn("2 人组队", second["facts"])
        self.assertEqual((first["support"], first["oppose"], first["points"], first["score"]),
                         (1, 1, 9, "支持 1，反对 1，本帖 9 分"))
        self.assertEqual((second["points"], second["score"]), (0, "支持 0，反对 0，本帖不计分"))
        self.assertEqual(forum["totals"], {"posts": 2, "adopted": 2, "good": 1, "poor": 0, "fail": 1})
        self.assertTrue(all(b["count"] == 0 for b in forum["boards"][1:]))

    def test_resident_forum_shows_event_posts(self):
        now = 1_800_000_000
        stall = {"v": 1, "id": 7, "line": 1, "board": "trade", "author": "ai-player:v1:1:reef", "authorName": "礁芽·AI",
                 "created": now - 600, "event": {"kind": "stall", "floor": 2000, "floorName": "渔村", "x": 50, "y": 60,
                                                 "level": 21, "until": now - 500, "items": [
                                                     {"name": "石斧", "price": 120}, {"name": "乌力", "price": 300, "pet": True},
                                                     "bad", {"price": 1}]}}
        team = {"v": 1, "id": 8, "line": 1, "board": "team", "authorName": "甲", "created": now - 60,
                "event": {"kind": "pair", "floorName": "渔村外", "x": 1, "y": 2, "level": 20, "levelMin": 19,
                          "levelMax": 20, "party": 2, "until": "never"}}
        odd = {"id": 9, "board": "help", "created": now, "event": {"kind": ["x"], "target": "<b>", "items": {"a": 1}}}
        with TemporaryDirectory() as directory:
            path = Path(directory) / "saserver-ai.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                for key, post in (("trade:000", stall), ("team:000", team), ("help:000", odd)):
                    db.execute("INSERT INTO kv VALUES (?, ?)", ("bbs:post:1:" + key, json.dumps(post, ensure_ascii=False)))
            forum = dashboard.resident_forum(path, now)
        boards = {board["id"]: board for board in forum["boards"]}
        trade, = boards["trade"]["posts"]
        self.assertEqual((trade["title"], trade["stale"], trade["event"], trade["summary"]),
                         ("渔村 (50,60) · 摆摊出售", True, True, ""))
        self.assertEqual(trade["facts"], ["发帖时 Lv21", "石斧 120 石币", "宠物 乌力 300 石币"])
        pair, = boards["team"]["posts"]
        self.assertEqual((pair["title"], pair["facts"], pair["stale"]),
                         ("渔村外 (1,2) · 组成 2 人练级队", ["发帖时 Lv20", "队员 Lv19–20"], False))
        self.assertEqual(boards["help"]["posts"][0]["title"], "未知地图 (0,0) · 居民帖子")
        self.assertNotIn("ai-player:", json.dumps(forum))

    def test_resident_forum_camp_uses_witnessed_levels_only(self):
        camp = dict(species=100, area=2, **{"from": 51, "to": 52})
        event = dict(kind="mountPractice", party=1, floorName="吉鲁岛", camp=camp,
                     target="库胖达从 Lv.51 升至 Lv.52，出发时可能已有经验")
        post = dict(v=1, board="chat", event=event, authorName="private", created=100,
                    adopted=9, adoptions=[dict(readerName="private")])
        view = dashboard.bbs_view(post, 100)
        self.assertIn("吉鲁岛", view["title"])
        self.assertIn("库胖达从 Lv.51 升至 Lv.52", view["facts"][0])
        self.assertEqual((view["adopted"], view["experienceStatus"]), (0, "单次实测"))
        self.assertNotIn("private", str(view))
        self.assertEqual(dashboard.bbs_view(post, 100 + dashboard.BBS_FRESH)["experienceStatus"], "历史记录")
        for target in ("private", "private从 Lv.50 升至 Lv.52，出发时可能已有经验", {"private": 1}):
            result = dashboard.bbs_view(dict(post, event=dict(event, target=target)), 100)
            self.assertNotIn("private", str(result))
            self.assertIn("宠物从 Lv.51 升至 Lv.52", result["facts"][0])
        for change in (dict(camp=dict(camp, to=53)), dict(camp=dict(camp, TO=52)), dict(party=True),
                       dict(questHelp={}), dict(kind="stall")):
            with self.assertRaises(ValueError):
                dashboard.bbs_view(dict(post, event=dict(event, **change)), 100)

    def test_resident_forum_distinguishes_replies_completion_and_expiry(self):
        until = 100 + dashboard.BBS_FRESH
        question = dict(quest="genou-cave", reason="pet", need=1)
        def show(**updates):
            event = dict(kind="quest_help_v1", target="private", until=until, questHelp=dict(question, **updates))
            return dict(v=1, board="help", created=100, event=event, authorName="private", adopted=3)
        with patch.object(dashboard, "bbs_quest_titles", return_value={"genou-cave": "玄黄洞窟"}):
            view = dashboard.bbs_view(show(), 100)
        self.assertIn("玄黄洞窟", view["title"])
        self.assertIn("宠物栏留出 1 格", view["facts"][0])
        self.assertEqual(view["experienceStatus"], "等待实测")
        self.assertNotIn("private", str(view))
        self.assertEqual(dashboard.bbs_view(show(), until)["experienceStatus"], "求助已过期")
        for reason, proof in (("pet", "pass"), ("bag", "pass"), ("feather", "flight")):
            post = show(reason=reason, proof=proof, witnessLevel=90, item="卡坦村")
            result = dashboard.bbs_view(post, until - 1)
            self.assertIn("Lv.90", result["summary"])
            self.assertIn("卡坦村" if reason == "feather" else "同一步", result["summary"])
            self.assertEqual((result["experienceStatus"], result["adopted"]), ("已有实测回复", 0))
            post["event"]["questHelp"]["resolved"] = True
            self.assertEqual(dashboard.bbs_view(post, until)["experienceStatus"], "求助者已完成任务")
        for fields in (dict(witnessLevel=90), dict(proof="pass", witnessLevel=True),
                       dict(proof="flight", witnessLevel=90), dict(proof="private", witnessLevel=90)):
            self.assertEqual(dashboard.bbs_view(show(**fields), 100)["summary"], "")
        for fields in (dict(need=True), dict(need=46), dict(reason="private"), dict(resolved=1)):
            with self.assertRaises(ValueError):
                dashboard.bbs_view(show(**fields), 100)

    def test_resident_forum_counts_independent_checks_before_pagination(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv(key TEXT PRIMARY KEY, value TEXT)")
                for seq in (1, 2):
                    post = dict(id=seq, line=1, seq=seq, board="train", created=100 + seq,
                                author="private-author", training=dict(pace=1, baseXPPerMinute=100),
                                crossChecks={"private-witness": "close", "private-author": "lower"})
                    db.execute("INSERT INTO kv VALUES (?,?)", (f"bbs:post:1:train:{seq:03}", json.dumps(post)))
            with patch.object(dashboard, "BBS_PAGE", 1):
                forum = dashboard.resident_forum(path, 200)
        train = forum["boards"][0]
        view, = train["posts"]
        self.assertEqual((train["count"], train["checked"], view["checked"]), (2, 2, 1))
        self.assertEqual(forum["totals"]["adopted"], 0)
        self.assertIn("已有顺路复验", view["summary"])
        self.assertNotIn("private", str(forum))

    def test_resident_forum_observations_only_in_original_slot(self):
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv(key TEXT PRIMARY KEY, value TEXT)")
                event = dict(kind="quest_help_v1", until=100 + dashboard.BBS_FRESH,
                             questHelp=dict(quest="genou-cave", reason="pet", need=1))
                post = dict(v=1, board="help", created=100, event=event, line=1, seq=1, id=1)
                db.execute("INSERT INTO kv VALUES (?,?)", ("bbs:post:1:help:001", json.dumps(post)))
                db.commit()
                self.assertEqual(dashboard.resident_forum(path, 100)["totals"]["posts"], 1)
                db.execute("INSERT INTO kv VALUES (?,?)", ("bbs:post:1:help:002", json.dumps(post)))
                db.commit()
                self.assertEqual(dashboard.resident_forum(path, 100)["totals"]["posts"], 0)

    def test_resident_forum_trade_announcements(self):
        lot = dict(name="肉", quantity=3, price=120, internal="private")
        pet = dict(name="乌力", quantity=1, price=3100, pet=True, sold=True)
        event = dict(kind="stall", floor=2000, floorName="渔村", x=30, y=20, items=[lot, pet],
                     stallState="open", advertised=True, until=120, private="private")
        post = dict(v=1, board="trade", author="private", line=1, id=15, created=90)
        def render(now=100, **changes):
            return dashboard.bbs_view(dict(post, event=dict(event, **changes)), now)
        current = render()
        self.assertNotIn("private", json.dumps(current))
        self.assertEqual(current["stall"], dict(state="open", advertised=True, place="渔村", x=30, y=20,
                                               until=120, items=[dict(name="肉", quantity=3, price=120), pet]))
        self.assertFalse(current["stale"])
        self.assertEqual(render(120)["stall"]["state"], "expired")
        self.assertEqual(render(130, stallState="sold", items=[pet])["recordStatus"], "已售罄")
        self.assertEqual(render(stallState="closed")["recordStatus"], "已收摊")
        self.assertEqual(render(stallState=None)["recordStatus"], "历史报价")
        for changes in (dict(items=[]), dict(items=[pet]), dict(stallState="sold"), dict(advertised=1),
                        dict(until=90), dict(until=True), dict(x=-1), dict(STALLSTATE="closed"),
                        *(dict(items=[dict(lot, **patch)]) for patch in
                          (dict(sold=1), dict(quantity=True), dict(price=0), dict(SOLD=True, sold=False)))):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                render(**changes)

    def test_resident_forum_trade_only_current_slots_and_active_first(self):
        event = dict(kind="stall", floor=2000, floorName="渔村", x=20, y=30, until=500,
                     items=[dict(name="肉", price=100, quantity=2)])
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                for seq in range(1, dashboard.BBS_PAGE + 4):
                    state = "open" if seq <= 3 else "closed"
                    post = dict(v=1, id=seq, seq=seq, line=1, created=seq, board="trade",
                                event=dict(event, stallState=state))
                    # Slot 2 only has a stale copy. Slot 3 has conflicting identities.
                    for slot in {1: [1], 2: [112], 3: [3, 113]}.get(seq, [seq]):
                        db.execute("INSERT INTO kv VALUES (?, ?)", (f"bbs:post:1:trade:{slot:03}", json.dumps(post)))
            forum = dashboard.resident_forum(path, 100)
        board = next(b for b in forum["boards"] if b["id"] == "trade")
        self.assertEqual(board["count"], dashboard.BBS_PAGE + 1)
        self.assertEqual([p["id"] for p in board["posts"] if not p["stale"]], [1])
        self.assertEqual(board["posts"][0]["id"], 1)

    def test_resident_forum_deadlines_are_not_live_offers(self):
        def status(kind, until):
            return dashboard.bbs_view(dict(event=dict(kind=kind, until=until), created=100), 110)
        self.assertEqual(status("assembly", None)["recordStatus"], "成队记录")
        self.assertEqual(status("pair", 120)["recordStatus"], "成队记录")
        self.assertEqual(status("stall", "120")["recordStatus"], "摆摊记录")
        self.assertEqual(status("stall", 111)["recordStatus"], "报价公示中")
        self.assertEqual(status("stall", 110)["recordStatus"], "公告已过期")
        self.assertTrue(status("stall", 110)["stale"])

    def test_resident_forum_aid_receipts_never_award_points(self):
        for stage, until, status in (("", 101, "等待支援"), ("", 100, "求助已结束"),
                                     ("funded", 101, "已收到支援"), ("stocked", 101, "已买到回复药"),
                                     ("joined", 101, "已带药入队")):
            with self.subTest(stage=stage, until=until):
                post = dict(board="help", scored=True, support=2, oppose=1, points=10,
                            event=dict(kind="supplies", until=until, aid=stage))
                view = dashboard.bbs_view(post, 100)
                self.assertEqual(view["aidStatus"], status)
                self.assertEqual((view["support"], view["oppose"], view["points"], view["score"]),
                                 (0, 0, 0, "支持 0，反对 0，本帖不计分"))

    def test_resident_forum_aid_needs_receipts(self):
        event = {"kind": "supplies", "until": 101, "floorName": "渔村", "x": 2, "y": 3,
                 "items": [{"name": "private", "price": 12345}], "donor": "private"}
        post = {"board": "help", "event": event}
        self.assertEqual(dashboard.bbs_view(post, 100)["aidStatus"], "等待支援")
        self.assertEqual(dashboard.bbs_view(post, 101)["aidStatus"], "求助已结束")
        event["aidClosed"] = True
        self.assertEqual(dashboard.bbs_view(post, 100)["aidStatus"], "求助已结束")
        for stage, status in (("funded", "已收到支援"), ("stocked", "已买到回复药"),
                              ("joined", "已带药入队"), ([], "求助已结束")):
            event["aid"] = stage
            view = dashboard.bbs_view(post, 102)
            self.assertEqual(view["aidStatus"], status)
            self.assertTrue(view["stale"])
            self.assertNotIn("private", str(view))
            self.assertNotIn("12345", str(view))

    def test_resident_forum_requires_a_valid_open_aid_window(self):
        event = dict(kind="supplies", until=101, aidClosed=False, aid="")
        post = dict(board="help", event=event)
        self.assertEqual(dashboard.bbs_view(post, 100)["aidStatus"], "等待支援")
        for change in (dict(until=None), dict(until=0), dict(until="101"),
                       dict(until=101.5), dict(until=1 << 63),
                       dict(aidClosed=1), dict(aidClosed="true"), dict(aidClosed=None),
                       dict(aid="unknown"), dict(aid=[]), dict(aid=None)):
            with self.subTest(change=change):
                view = dashboard.bbs_view(dict(post, event=dict(event, **change)), 100)
                self.assertEqual(view["aidStatus"], "求助状态未知")
                self.assertTrue(view["stale"])
                self.assertNotIn("确认支援", view["summary"])

    def test_resident_forum_isolates_malformed_aid_before_pagination(self):
        event = dict(kind="supplies", until=200, aid="funded", floorName="渔村",
                     target="private-target", items=[dict(name="private-item", price=12345)])
        valid = dict(board="help", created=90, event=event, adopted=3, succeeded=1, poor=1, failed=1,
                     adoptions=[dict(readerName="private-reader", result="good")])
        rows = [valid, dict(valid, board="trade"), dict(valid, board="train", succeeded=2),
                dict(valid, board="experience", experience={"key": {}}, succeeded=2),
                dict(valid, created=110, training={"floorName": "private-training"}),
                dict(valid, created=120, event=dict(event, floorName={"donor": "private-name"}))]
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [
                    (f"bbs:post:1:{row['board']}:{i:03}", json.dumps(dict(row, id=i, line=1, seq=i)))
                    for i, row in enumerate(rows, 1)])
            with patch.object(dashboard, "BBS_PAGE", 1):
                forum = dashboard.resident_forum(path, now=130)
        self.assertNotIn("private-", json.dumps(forum))
        self.assertNotIn("12345", json.dumps(forum))
        self.assertEqual(forum["totals"], {"posts": 1, "adopted": 0, "good": 0, "poor": 0, "fail": 0})
        self.assertEqual(forum["supplyRecords"], {"consumed": 0, "unchanged": 0})
        post, = next(b["posts"] for b in forum["boards"] if b["id"] == "help")
        self.assertEqual((post["id"], post["aidStatus"]), (1, "已收到支援"))
        self.assertEqual((post["adopted"], post["adoptions"]), (0, []))
        self.assertEqual(post["results"], {"good": 0, "poor": 0, "fail": 0})

    def test_resident_forum_reads_supply_event_fields_without_exposing_stall_data(self):
        event = dict(Kind="supplies", Until=200, FloorName="渔村",
                     items=[dict(name="private-item", price=12345)])
        rows = [
            dict(event, AidClosed=True),
            dict(event, Aid="funded"),
            dict(event, kind="stall"),
            dict(event, Aid="joined", aid="funded"),
            dict(event, aidClosed=False, AidClosed=True),
            dict(Kind="supplies", Until=200, **{"\ufb02oorName": "private-ligature"}),
        ]
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [
                    (f"bbs:post:1:help:{i:03}", json.dumps(dict(id=i, line=1, seq=i, board="help", event=row,
                        adoptions=[dict(readerName="private-reader")])))
                    for i, row in enumerate(rows, 1)])
            forum = dashboard.resident_forum(path, now=130)
        self.assertNotIn("private-", json.dumps(forum))
        self.assertNotIn("12345", json.dumps(forum))
        posts = next(b["posts"] for b in forum["boards"] if b["id"] == "help")
        self.assertEqual({p["id"]: p["aidStatus"] for p in posts}, {1: "求助已结束", 2: "已收到支援", 6: "等待支援"})
        self.assertTrue(all("渔村" in p["title"] for p in posts if p["id"] != 6))

    def test_resident_forum_distinguishes_same_named_guide_conditions(self):
        key = dict(version=1, revision="a" * 64, program="supply", step=1, count=1, levelBand=0,
                   floor=100, shopFloor=200, item=42)
        exp = dict(floorName="村庄", shopFloorName="村庄", itemName="羽毛", minCost=0, maxCost=0)

        def guide(**changes):
            return dashboard.bbs_view(dict(board="experience", created=100, succeeded=1,
                                           experience=dict(exp, key={**key, **changes})), 101)

        original = guide()
        for field, label in (("floor", "任务地图"), ("shopFloor", "商店地图"), ("item", "道具")):
            with self.subTest(field=field):
                other = guide(**{field: 301})
                self.assertNotEqual(original["facts"], other["facts"])
                self.assertIn(f"{label} 301", " ".join(other["facts"]))
                self.assertEqual(other["supplyRecords"], original["supplyRecords"])
                invalid = guide(**{field: {"name": "private-reader"}})
                self.assertNotIn("private-reader", json.dumps(invalid))
                self.assertTrue(invalid["stale"])
    def test_resident_forum_counts_only_original_supply_request_slot(self):
        request = dict(board="help", line=1, id=7, seq=dashboard.BBS_RING + 1,
                       created=90, event=dict(Kind="supplies", Until=200))
        old = dict(request, created=99, event=dict(Kind="supplies", Aid="funded"))
        rows = [
            ("1:help:001", request),
            ("1:help:002", old),
            ("2:help:001", old),
            ("1:chat:001", old),
            ("1:help:003", dict(old, seq=3.0)),
            ("1:help:004", dict(old, seq=4, id="8")),
            ("1:help:005", dict(old, seq=5, line=True)),
        ]
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)",
                               [("bbs:post:" + k, json.dumps(v)) for k, v in rows])
            with patch.object(dashboard, "BBS_PAGE", 1):
                forum = dashboard.resident_forum(path, now=100)
        self.assertEqual(forum["totals"]["posts"], 1)
        post, = next(b["posts"] for b in forum["boards"] if b["id"] == "help")
        self.assertEqual((post["id"], post["aidStatus"]), (7, "等待支援"))

    def test_resident_forum_experience_requires_valid_conditions(self):
        key = dict(version=1, revision="a" * 64, program="supply", step=1, count=1, levelBand=0,
                   floor=100, shopFloor=100, item=42)
        post = dict(board="experience", created=100, succeeded=2, experience=dict(reliable=True, key=key, minCost=0, maxCost=0))
        valid = dashboard.bbs_view(post, 101)
        self.assertFalse(valid["stale"])
        self.assertIn("样本等级 1–5", valid["facts"][1])
        self.assertEqual(valid["experienceStatus"], "至少两名居民曾独立确认道具消耗")
        self.assertIn("×1", valid["title"])
        for field in ("floor", "shopFloor", "item"):
            for bad in (None, True, "42", 42.0, 2**63, -(2**63) - 1):
                with self.subTest(field=field, value=bad):
                    partial = dict(key)
                    if bad is None:
                        del partial[field]
                    else:
                        partial[field] = bad
                    post["experience"]["key"] = partial
                    view = dashboard.bbs_view(post, 101)
                    self.assertTrue(view["stale"])
                    self.assertEqual(view["experienceStatus"], "攻略适用条件不完整，暂不采信")
                    self.assertEqual(view["supplyRecords"], valid["supplyRecords"])
        for field, marker in (("step", "步号未知"), ("count", "×未知"), ("levelBand", "样本等级 未知")):
            invalid = (None, True, "2", 1.5, 2**63, -1 if field == "levelBand" else 0)
            if field == "count":
                invalid += (2, 2**63 - 1)
            for bad in invalid:
                with self.subTest(field=field, value=bad):
                    post["experience"]["key"] = {**key, field: bad}
                    view = dashboard.bbs_view(post, 101)
                    self.assertTrue(view["stale"])
                    self.assertEqual(view["experienceStatus"], "攻略适用条件不完整，暂不采信")
                    self.assertIn(marker, " ".join([view["title"], *view["facts"]]))
                    self.assertEqual(view["supplyRecords"], valid["supplyRecords"])

    def test_resident_forum_experience_does_not_stringify_nested_fields(self):
        key = dict(version=1, revision="a" * 64, program="supply", step=1, count=1, levelBand=0,
                   floor=100, shopFloor=100, item=42)
        exp = dict(key=key, reliable=True, minCost=0, maxCost=0, itemName=["private-item"],
                   floorName={"author": "private-name"}, shopFloorName=["private-shop"])
        post = dict(board="experience", created=100, succeeded=2, experience=exp)
        view = dashboard.bbs_view(post, 101)
        self.assertNotIn("private-", json.dumps(view))
        self.assertIn("指定道具", view["title"])
        self.assertIn("未知地图", view["facts"][1])
        self.assertIn("对应地图", view["facts"][2])
        self.assertFalse(view["stale"])
        for program in (None, "  ", True, ["private-id"], {"reader": "private-reader"}):
            with self.subTest(program=program):
                key["program"] = program
                invalid = dashboard.bbs_view(post, 101)
                self.assertNotIn("private-", json.dumps(invalid))
                self.assertIn("脚本 未知", invalid["facts"][0])
                self.assertTrue(invalid["stale"])
                self.assertEqual(invalid["experienceStatus"], "攻略适用条件不完整，暂不采信")
                self.assertEqual(invalid["supplyRecords"], view["supplyRecords"])

    def test_resident_forum_separates_supply_history_from_planner_cautions(self):
        key = dict(version=1, revision="a" * 64, program="supply", step=1, count=1, levelBand=0,
                   floor=100, shopFloor=100, item=42)
        guide = dict(key=key, minCost=100, maxCost=100, reliable=True)
        post = dict(board="experience", created=100, succeeded=2, experience=guide)
        caution = "台账规划只把这条攻略作为提醒，不作为补给推荐"
        for high, failed, expected in ((100, 0, 0), (120, 0, 1), (100, 1, 1), (120, 2, 1)):
            with self.subTest(high=high, failed=failed):
                sample = dict(post, failed=failed, experience=dict(guide, maxCost=high))
                view = dashboard.bbs_view(sample, 101)
                self.assertEqual(view["facts"].count(caution), expected)
                self.assertEqual(view["supplyRecords"], {"consumed": 2, "unchanged": failed})
                self.assertEqual("仅凭数量未减少无法判断任务成败" in view["facts"], bool(failed))
                expired = dashboard.bbs_view(sample, 100 + dashboard.BBS_FRESH)
                self.assertNotIn(caution, expired["facts"])
                partial = dict(sample, experience=dict(guide, minCost=None))
                self.assertNotIn(caution, dashboard.bbs_view(partial, 101)["facts"])

    def test_resident_forum_experience_is_anonymous_and_versioned(self):
        now = 1_800_000_000
        post = {"id": 1, "seq": 1, "line": 1, "board": "experience", "created": now - 10, "authorName": "private-author",
                "adoptions": [{"readerName": "private-reader"}], "succeeded": 1,
                "experience": {"itemName": "精灵羽毛", "floorName": "渔村", "shopFloorName": "渔村",
                               "minCost": 7500, "maxCost": 7500,
                               "key": {"version": 1, "revision": "a" * 64, "program": "route-feather",
                                       "step": 3, "levelBand": 3, "count": 1,
                                       "floor": 100, "shopFloor": 100, "item": 42}}}
        with TemporaryDirectory() as directory:
            path = Path(directory) / "test.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.execute("INSERT INTO kv VALUES (?, ?)", ("bbs:post:1:experience:001", json.dumps(post)))
            forum = dashboard.resident_forum(path, now)
        guide, = next(board["posts"] for board in forum["boards"] if board["id"] == "experience")
        self.assertEqual(guide["author"], "匿名居民")
        self.assertEqual(guide["experienceStatus"], "一次消耗记录，待复验")
        self.assertEqual(guide["summary"], "道具已消耗 1 条，使用后数量未减少 0 条")
        self.assertEqual(forum["totals"], {"posts": 1, "adopted": 0, "good": 0, "poor": 0, "fail": 0})
        self.assertEqual(forum["supplyRecords"], {"consumed": 1, "unchanged": 0})
        self.assertIn("实测花费 7,500–7,500 石币", guide["facts"])
        self.assertNotIn("private-", json.dumps(guide))
        post["succeeded"], post["experience"]["reliable"] = 2, True
        self.assertEqual(dashboard.bbs_view(post, now)["experienceStatus"], "至少两名居民曾独立确认道具消耗")
        warning = "历史成交价不一，购买前请核对柜台报价"
        self.assertNotIn(warning, guide["facts"])
        for low, high in ((None, 7500), (True, 7500), ("invalid", 7500), (-1, 7500),
                          (7501, 7500), (0, False), (0, 1.0), (7000, 10_001), (7000, 10**20)):
            with self.subTest(low=low, high=high):
                exp = dict(post["experience"], minCost=low, maxCost=high)
                invalid = dashboard.bbs_view(dict(post, experience=exp), now)
                facts = " ".join(invalid["facts"])
                self.assertNotIn(warning, facts)
                self.assertNotIn("实测花费", facts)
                self.assertTrue(invalid["stale"])
                self.assertEqual(invalid["experienceStatus"], "攻略适用条件不完整，暂不采信")
                self.assertEqual(invalid["supplyRecords"], {"consumed": 2, "unchanged": 0})
        post["experience"].update(minCost=7000, maxCost=10_000)
        boundary = dashboard.bbs_view(post, now)
        self.assertFalse(boundary["stale"])
        self.assertIn(warning, boundary["facts"])
        post["experience"]["maxCost"] = 7500
        varied = dashboard.bbs_view(post, now)
        self.assertIn("实测花费 7,000–7,500 石币", varied["facts"])
        self.assertIn(warning, varied["facts"])
        self.assertEqual(varied["experienceStatus"], "至少两名居民曾独立确认道具消耗")
        post["failed"] = 1
        mixed = dashboard.bbs_view(post, now)
        self.assertEqual(mixed["experienceStatus"], "有不同结果，请核对条件")
        self.assertIn(warning, mixed["facts"])
        self.assertEqual(mixed["adopted"], 0)
        self.assertNotIn("失败", str(mixed))
        post["failed"] = 2
        self.assertEqual(dashboard.bbs_view(post, now)["experienceStatus"], "多条记录显示数量未减少，暂不采信")
        post["failed"] = 0
        post["experience"]["reliable"] = False
        self.assertEqual(dashboard.bbs_view(post, now)["experienceStatus"], "待独立复验")
        self.assertTrue(dashboard.bbs_view(post, post["created"] + dashboard.BBS_FRESH)["stale"])
        post["experience"]["reliable"] = True
        for created in (str(now), float(now), now + 0.5, now + 1):
            with self.subTest(created=created):
                invalid = dashboard.bbs_view(dict(post, created=created), now)
                self.assertEqual(invalid["created"], 0)
                self.assertTrue(invalid["stale"])
                self.assertEqual(invalid["experienceStatus"], "攻略已过期或版本不可用")
        for created in (now, now - dashboard.BBS_FRESH + 1):
            with self.subTest(created=created):
                fresh = dashboard.bbs_view(dict(post, created=created), now)
                self.assertFalse(fresh["stale"])
                self.assertEqual(fresh["experienceStatus"], "至少两名居民曾独立确认道具消耗")
        for version in (0, True, 1.0, "1"):
            with self.subTest(version=version):
                post["experience"]["key"]["version"] = version
                invalid = dashboard.bbs_view(post, now)
                self.assertTrue(invalid["stale"])
                self.assertEqual(invalid["experienceStatus"], "攻略已过期或版本不可用")

    def test_resident_forum_limits_each_witness_count_separately(self):
        limit = dashboard.BBS_RING
        key = dict(version=1, revision="a" * 64, program="supply", step=1, count=1, levelBand=0,
                   floor=100, shopFloor=100, item=42)
        guide = dict(board="experience", created=100, succeeded=limit,
                     experience=dict(reliable=True, key=key, minCost=0, maxCost=0))
        self.assertIn("独立确认", dashboard.bbs_view(guide, 101)["experienceStatus"])
        for failed in (1, limit):
            view = dashboard.bbs_view(dict(guide, failed=failed), 101)
            self.assertEqual(view["supplyRecords"], {"consumed": limit, "unchanged": failed})
        for field in ("succeeded", "failed"):
            with self.subTest(field=field), self.assertRaises(ValueError):
                dashboard.bbs_view(dict(guide, **{field: limit + 1}), 101)

    def test_forum_api_separates_training_from_supply_records_before_pagination(self):
        now = int(time.time())
        training = {"board": "train", "id": 1, "training": {"floorName": "渔村外"},
                    "created": now, "succeeded": 1, "adopted": 1}
        guide = {"board": "experience", "line": 1, "id": 2, "created": now, "succeeded": 2, "failed": 1,
                 "authorName": "private-author", "experience": {"reliable": True,
                 "key": {"version": 1, "revision": "a" * 64, "program": "supply"}}}
        older = dict(guide, id=3, created=now - dashboard.BBS_FRESH, failed=2)
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / ".local").mkdir()
            with closing(sqlite3.connect(root / ".local" / "saserver-ai.db")) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [
                    (f"bbs:post:1:{row['board']}:{row['id']:03}", json.dumps(dict(row, seq=row["id"])))
                    for row in (training, guide, older, dict(guide, id=4, succeeded=2.9),
                                dict(guide, id=5, failed=True), dict(guide, id=6, succeeded="2"),
                                dict(guide, id=7, failed=-1), dict(guide, id=8, succeeded=2**63),
                                dict(guide, id=9, succeeded=dashboard.BBS_RING + 1),
                                dict(guide, id=10, failed=dashboard.BBS_RING + 1))])
            with patch.object(dashboard, "REPO", root), patch.object(dashboard, "BBS_PAGE", 1):
                headers, body = self.request("/api/bbs")
        self.assertIn(b"200 OK", headers)
        self.assertNotIn(b"private-author", body)
        data = json.loads(body)
        self.assertEqual(data["totals"], {"posts": 3, "adopted": 1, "good": 1, "poor": 0, "fail": 0})
        self.assertEqual(data["supplyRecords"], {"consumed": 4, "unchanged": 3})
        board = next(b for b in data["boards"] if b["id"] == "experience")
        self.assertEqual((board["count"], len(board["posts"])), (2, 1))
        self.assertEqual(board["posts"][0]["supplyRecords"], {"consumed": 2, "unchanged": 1})
        self.assertEqual(dashboard.bbs_view(older, now)["experienceStatus"], "攻略已过期或版本不可用")

    def test_resident_forum_distinguishes_saved_evidence_from_current_use(self):
        key = dict(version=1, revision="a" * 64, program="supply", step=1, count=1,
                   levelBand=0, floor=100, shopFloor=100, item=42)
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                for line, reliable in ((1, True), (2, False)):
                    post = dict(board="experience", line=line, id=1, seq=1, created=100, succeeded=2,
                                experience=dict(key=key, reliable=reliable, minCost=0, maxCost=0))
                    db.execute("INSERT INTO kv VALUES (?, ?)", (f"bbs:post:{line}:experience:001", json.dumps(post)))
            forum = dashboard.resident_forum(path, 101)
        board = next(b for b in forum["boards"] if b["id"] == "experience")
        self.assertEqual({p["line"]: p["experienceStatus"] for p in board["posts"]},
                         {1: "至少两名居民曾独立确认道具消耗", 2: "待独立复验"})
        self.assertEqual(forum["supplyRecords"], {"consumed": 4, "unchanged": 0})
        for limit in ("重载后", "模型是否采用", "任务是否推进"):
            self.assertIn(limit, board["note"])

    def test_resident_forum_checks_guide_origin_before_pagination(self):
        guide = dict(board="experience", id=7, seq=1, line=1, created=90, succeeded=2,
                     experience={"key": {}, "reliable": True})
        rows = [("bbs:post:1:experience:001", guide),
                ("bbs:post:2:experience:001", dict(guide, line=2, created=91))]
        bad = [dict(line=value) for value in (2, True, "1", 1.0, None)]
        bad.extend(dict(id=value) for value in ("8", 8.5, True, 0, -1, 2**63))
        for slot, fields in enumerate(bad, 2):
            rows.append((f"bbs:post:1:experience:{slot:03}", dict(guide, created=99, **fields)))
        with TemporaryDirectory() as directory:
            path = Path(directory) / "test.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [(k, json.dumps(v)) for k, v in rows])
            with patch.object(dashboard, "BBS_PAGE", 1):
                forum = dashboard.resident_forum(path, 100)
        board = next(b for b in forum["boards"] if b["id"] == "experience")
        self.assertEqual(board["count"], 2)
        self.assertEqual(forum["totals"]["posts"], 2)
        self.assertEqual(forum["supplyRecords"], {"consumed": 4, "unchanged": 0})
        visible, = board["posts"]
        self.assertEqual((visible["line"], visible["id"]), (2, 7))

    def test_resident_forum_counts_each_guide_once_and_omits_conflicts(self):
        guide = dict(board="experience", id=7, seq=1, line=1, created=90, succeeded=2,
                     experience={"key": {}, "reliable": True})
        other = dict(guide, id=8, seq=2, created=99, failed=1)
        # A later copy must not resurrect an ambiguous ID.
        rows = [guide, dict(reversed(list(guide.items()))), other,
                dict(other, failed=0), other, dict(guide, line=2, seq=5, created=91)]
        with TemporaryDirectory() as directory:
            path = Path(directory) / "test.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [
                    (f"bbs:post:{post['line']}:experience:{slot:03}", json.dumps(post))
                    for slot, post in enumerate(rows)])
            with patch.object(dashboard, "BBS_PAGE", 1):
                forum = dashboard.resident_forum(path, 100)
        board = next(b for b in forum["boards"] if b["id"] == "experience")
        self.assertEqual(board["count"], 2)
        self.assertEqual(forum["totals"]["posts"], 2)
        self.assertEqual(forum["supplyRecords"], {"consumed": 4, "unchanged": 0})
        visible, = board["posts"]
        self.assertEqual((visible["line"], visible["id"]), (2, 7))

    def test_resident_forum_requires_live_slot_and_line_wide_id(self):
        # Mirror the reload fixture in ai_resident_bbs_guide_test.go with
        # complete conditions so a stale copy could look trustworthy.
        guide = dict(board="experience", line=1, created=90, succeeded=2,
                     experience=dict(reliable=True, minCost=1, maxCost=1,
                                     key=dict(version=1, revision="a" * 64, program="supply",
                                              step=1, levelBand=0, count=1, floor=1, shopFloor=2, item=3)))
        rows = [("bbs:post:1:experience:014", dict(guide, id=7, seq=7)),
                ("bbs:post:1:experience:005", dict(guide, id=5, seq=5)),
                ("bbs:post:1:chat:005", dict(board="chat", line=1, id=5, seq=5, created=90)),
                ("bbs:post:1:experience:001", dict(guide, id=1, seq=1)),
                ("bbs:post:1:experience:010", dict(guide, id=1, seq=1)),
                ("bbs:post:2:experience:001", dict(guide, id=1, line=2, seq=121, created=89))]
        with TemporaryDirectory() as directory:
            path = Path(directory) / "test.db"
            for order in (rows, rows[::-1]):
                with closing(sqlite3.connect(path)) as db, db:
                    db.execute("CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT)")
                    db.execute("DELETE FROM kv")
                    db.executemany("INSERT INTO kv VALUES (?, ?)", [(k, json.dumps(v)) for k, v in order])
                with self.subTest(first=order[0][0]), patch.object(dashboard, "BBS_PAGE", 1):
                    forum = dashboard.resident_forum(path, 100)
                    boards = {b["id"]: b for b in forum["boards"]}
                    self.assertEqual(boards["chat"]["count"], 1)
                    self.assertEqual(boards["experience"]["count"], 2)
                    self.assertEqual(forum["supplyRecords"], {"consumed": 4, "unchanged": 0})
                    visible, = boards["experience"]["posts"]
                    self.assertEqual((visible["line"], visible["id"]), (1, 1))

    def test_resident_forum_matches_go_post_field_case(self):
        guide = dict(board="experience", line=1, created=90, succeeded=2,
                     experience=dict(reliable=True, minCost=1, maxCost=1,
                                     key=dict(version=1, revision="a" * 64, program="supply",
                                              step=1, levelBand=0, count=1, floor=1, shopFloor=2, item=3)))
        rows = [("experience:001", dict(guide, id=1, seq=1, Failed=2)),
                ("experience:002", dict(guide, id=2, seq=2)),
                ("chat:002", dict(board="chat", ID=2, Line=1, seq=2, created=90)),
                ("train:003", dict(board="train", id=3, line=1, seq=3, created=90,
                                   authorName="hidden-author", Experience=guide["experience"])),
                ("experience:004", dict(guide, id=4, seq=4, failed=2, FAILED=None)),
                ("experience:005", dict(guide, id=5, seq=5))]
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)",
                               [("bbs:post:1:" + k, json.dumps(v)) for k, v in rows])
                # Preserve the last ID in wire order, even when the exact key repeats.
                db.execute("INSERT INTO kv VALUES (?, ?)", ("bbs:post:1:chat:005",
                           '{"board":"chat","line":1,"ID":1,"id":3,"ID":5,"seq":5}'))
                malformed = json.dumps(dict(guide, id=6, seq=6))[:-1] + ',"failed":"2","failed":0}'
                db.execute("INSERT INTO kv VALUES (?, ?)", ("bbs:post:1:experience:006", malformed))
            forum = dashboard.resident_forum(path, now=100)
        self.assertNotIn("hidden-author", json.dumps(forum))
        self.assertEqual(forum["supplyRecords"], {"consumed": 2, "unchanged": 2})
        post, = next(b["posts"] for b in forum["boards"] if b["id"] == "experience")
        self.assertEqual(post["id"], 1)
        self.assertIn("暂不采信", post["experienceStatus"])

    def test_resident_forum_matches_nested_guide_tags_before_counting(self):
        key = dict(version=1, revision="a" * 64, program="supply", step=1, levelBand=0,
                   count=1, floor=1, shopFloor=2, item=3)
        exp = dict(key=key, reliable=True, minCost=1, maxCost=2, itemName="药")

        def row(i, experience):
            return json.dumps(dict(board="experience", line=1, id=i, seq=i, created=90,
                                   succeeded=2, experience=experience))

        rows = [(1, row(1, dict(KEY={k.upper(): v for k, v in key.items()}, Reliable=True,
                                MINCOST=1, MaxCost=2, ItemName="药"))),
                (2, row(2, dict(exp, Reliable=False))),
                (3, row(3, dict(exp, key=dict(key, VERSION=0)))),
                (4, row(4, exp)),
                (5, row(4, exp).replace('"version": 1', '"version": "bad", "version": 1')),
                (6, row(6, dict(exp, MaxCost=0)))]
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            for order in (rows, rows[::-1]):
                with closing(sqlite3.connect(path)) as db, db:
                    db.execute("CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT)")
                    db.execute("DELETE FROM kv")
                    db.executemany("INSERT INTO kv VALUES (?, ?)",
                                   [(f"bbs:post:1:experience:{slot:03}", raw) for slot, raw in order])
                forum = dashboard.resident_forum(path, now=100)
                self.assertEqual(forum["supplyRecords"], {"consumed": 2, "unchanged": 0})
                post, = next(b["posts"] for b in forum["boards"] if b["id"] == "experience")
                self.assertEqual(post["id"], 1)
                self.assertIn("独立确认", post["experienceStatus"])
                self.assertIn("药", post["title"])
                self.assertIn("实测花费 1–2 石币", post["facts"])

    def test_resident_forum_rejects_misfiled_anonymous_guides(self):
        guide = dict(id=1, board="train", created=100, authorName="hidden-author",
                     adoptions=[{"readerName": "hidden-reader"}], adopted=2, succeeded=2,
                     experience={"key": {"version": 1}})
        ordinary = dict(id=2, board="train", created=90, authorName="public", experience=None)
        with TemporaryDirectory() as directory:
            path = Path(directory) / "forum.db"
            with closing(sqlite3.connect(path)) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.executemany("INSERT INTO kv VALUES (?, ?)", [
                    (f"bbs:post:1:{row['board']}:{row['id']}", json.dumps(row))
                    for row in (guide, ordinary, dict(guide, board="chat", id=3, experience={}))])
            with patch.object(dashboard, "BBS_PAGE", 1):
                forum = dashboard.resident_forum(path, now=110)
        self.assertNotIn("hidden-", json.dumps(forum))
        self.assertEqual(forum["totals"], {"posts": 1, "adopted": 0, "good": 0, "poor": 0, "fail": 0})
        self.assertEqual(forum["supplyRecords"], {"consumed": 0, "unchanged": 0})
        post, = next(b["posts"] for b in forum["boards"] if b["id"] == "train")
        self.assertEqual(post["author"], "public")

    def test_resident_forum_tolerates_corrupt_adoption_rows(self):
        now = 1_800_000_000
        good = {"id": 2, "line": 1, "board": "train", "authorName": "甲", "created": now - 60, "adopted": 1,
                "succeeded": 1, "training": {"floorName": "渔村外", "x": 1, "y": 2, "levelMin": 9, "levelMax": 9,
                                             "party": 1, "xpPerMinute": 50, "minutes": 4, "battles": 8},
                "adoptions": [None, "x", {"readerName": "乙", "at": "soon", "level": 9, "result": "good"},
                              {"readerName": "丙", "at": now - 30, "level": 9, "result": "good"}]}
        broken = [{"id": 3, "board": "train", "created": now, "adoptions": [None], "training": {"floorName": "坏"}},
                  {"id": 4, "board": "train", "created": "later", "adoptions": {"a": 1}, "training": "x"},
                  {"id": 5, "board": "train", "created": [1], "adopted": {"n": 1}}]
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / ".local").mkdir()
            with closing(sqlite3.connect(root / ".local" / "saserver-ai.db")) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.execute("INSERT INTO kv VALUES (?, ?)", ("bbs:post:1:train:002", json.dumps(good, ensure_ascii=False)))
                for i, post in enumerate(broken):
                    db.execute("INSERT INTO kv VALUES (?, ?)", (f"bbs:post:1:train:9{i}", json.dumps(post, ensure_ascii=False)))
            with patch.object(dashboard, "REPO", root):
                headers, body = self.request("/api/bbs")
        self.assertIn(b"200 OK", headers)
        train = json.loads(body)["boards"][0]
        normal = next(post for post in train["posts"] if post["id"] == 2)
        self.assertEqual([row["reader"] for row in normal["adoptions"]], ["丙", "乙"])
        self.assertEqual(normal["adoptions"][1]["at"], 0)
        self.assertEqual(train["count"], 4)

    def test_resident_forum_survives_huge_and_non_finite_numbers(self):
        now = 1_800_000_000
        good = {"id": 2, "line": 1, "board": "train", "authorName": "甲", "created": now - 60,
                "training": {"floorName": "渔村外", "x": 1, "y": 2, "levelMin": 9, "levelMax": 9, "party": 1,
                             "xpPerMinute": 50, "minutes": 4, "battles": 8}}
        huge = "1" + "0" * 400
        raw = [
            '{"id": 3, "board": "train", "created": 1, "training": {"xpPerMinute": %s, "minutes": %s}}' % (huge, huge),
            '{"id": 4, "board": "train", "created": 1, "training": {"xpPerMinute": 1e999, "party": %s},'
            ' "adoptions": [{"at": %s, "xpPerMinute": -1e999, "level": 9}]}' % (huge, huge),
            '{"id": 5, "board": "train", "created": NaN, "adopted": Infinity,'
            ' "training": {"xpPerMinute": NaN, "battles": Infinity}}',
        ]
        with TemporaryDirectory() as directory:
            root = Path(directory)
            (root / ".local").mkdir()
            with closing(sqlite3.connect(root / ".local" / "saserver-ai.db")) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
                db.execute("INSERT INTO kv VALUES (?, ?)", ("bbs:post:1:train:002", json.dumps(good, ensure_ascii=False)))
                for i, value in enumerate(raw):
                    db.execute("INSERT INTO kv VALUES (?, ?)", (f"bbs:post:1:train:9{i}", value))
            with patch.object(dashboard, "REPO", root):
                headers, body = self.request("/api/bbs")
        self.assertIn(b"200 OK", headers)
        for token in (b"NaN", b"Infinity"):
            self.assertNotIn(token, body)
        train = json.loads(body)["boards"][0]
        normal = next(post for post in train["posts"] if post["id"] == 2)
        self.assertEqual(normal["facts"][0], "每分钟实得 50 经验（缺基础记录，未验证）")
        self.assertEqual(dashboard.bbs_number(int(huge)), "0")
        self.assertEqual(dashboard.bbs_number(float("nan")), "0")

    def test_resident_fare_report(self):
        event = {"kind": "quest_fare_v1", "target": "深红洞窟", "fare": {"quest": "shinku-cave", "revision": "a"*64}}
        post = {"v": 1, "board": "chat", "authorName": "private", "line": 1, "id": 2,
                "event": event, "created": 123, "adopted": 9, "adoptions": [{"reader": "private"}]}
        view = dashboard.bbs_view(post, 124)
        self.assertIn("深红洞窟", view["title"])
        self.assertNotIn("private", str(view))
        self.assertEqual(view["adopted"], 0)
        self.assertEqual(view["experienceStatus"], "单次实测")
        self.assertEqual(dashboard.bbs_view(post, 123+dashboard.BBS_FRESH)["experienceStatus"], "历史记录")
        with self.assertRaises(ValueError):
            dashboard.bbs_view(dict(post, board="trade"), 124)
        with TemporaryDirectory() as d:
            path = Path(d) / "forum.db"
            with closing(sqlite3.connect(path)) as db:
                db.execute("CREATE TABLE kv(key TEXT, value TEXT)")
                for slot, expected in [(0, 1), (1, 0)]:
                    db.execute("INSERT INTO kv VALUES (?, ?)", (f"bbs:post:1:chat:{slot:03}", json.dumps(post)))
                    db.commit()
                    report = dashboard.resident_forum(path, 124)
                    self.assertEqual(report["totals"]["posts"], expected)

    def test_resident_forum_separates_personal_and_base_xp(self):
        post = {"training": {"xpPerMinute": 500, "baseXPPerMinute": 100},
                "adoptions": [{"xpPerMinute": 100, "baseXPPerMinute": 100, "result": "good"}]}
        view = dashboard.bbs_view(post, 123)
        self.assertEqual(view["facts"][0], "每分钟基础 100 经验，实得 500")
        self.assertIn("基础 100 经验，实得 100", view["adoptions"][0]["text"])
        self.assertIn("请先核对", view["facts"][-1])
        for rate in (None, True, 25, float("inf"), 10**400):
            post["adoptions"][0]["baseXPPerMinute"] = rate
            self.assertNotIn("请先核对", str(dashboard.bbs_view(post, 123)["facts"]))
        self.assertIn("未验证", dashboard.bbs_xp_text({"baseXPPerMinute": True}))

    def test_resident_forum_passive_observations_are_aggregate_only(self):
        post = {"author": "private-author", "training": {"pace": 1, "baseXPPerMinute": 100},
                "readers": {"private-reader": "good"},
                "crossChecks": {"private-witness": "close", "private-author": "higher",
                                "private-reader": "higher", "private-other": "lower", "bad": []}}
        view = dashboard.bbs_view(post, 123)
        self.assertIn("一半到两倍之间 1 人，低于一半 1 人，高于两倍 0 人", view["facts"][-1])
        self.assertNotIn("private", str(view))
        self.assertEqual(view["adopted"], 0)
        post["training"].pop("pace")
        self.assertNotIn("顺路复验", str(dashboard.bbs_view(post, 123)))

    def test_resident_forum_without_database_is_empty(self):
        with TemporaryDirectory() as directory:
            forum = dashboard.resident_forum(Path(directory) / "missing.db", 100)
            self.assertFalse(forum["available"])
            self.assertEqual(forum["totals"]["posts"], 0)
            root = Path(directory)
            (root / ".local").mkdir()
            with closing(sqlite3.connect(root / ".local" / "saserver-ai.db")) as db, db:
                db.execute("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
            with patch.object(dashboard, "REPO", root):
                headers, body = self.request("/api/bbs")
                self.assertIn(b"200 OK", headers)
                self.assertEqual(json.loads(body)["totals"]["posts"], 0)
                self.assertIn(b"501", self.request("/api/bbs", "POST")[0])

    def test_work_board_groups_owner_agents_and_pr_status(self):
        label = lambda *names: [{"name": n} for n in names]
        prs = [
            {"number": 10, "title": "（Claude）A", "url": "u10", "isDraft": False, "labels": label("agent:claude", "needs-review:codex"), "reviews": []},
            {"number": 11, "title": "B", "body": "（Codex）body", "url": "u11", "isDraft": True, "labels": [], "reviews": []},
            {"number": 12, "title": "C", "url": "u12", "isDraft": False, "labels": label("agent:claude", "needs-owner"), "reviews": [{}]},
            {"number": 13, "title": "D", "url": "u13", "isDraft": False, "labels": label("agent:codex"), "reviews": [],
             "headRefOid": "abcdef1234567890"},
            # An approval for an older head, or one quoted while review is pending, must not count.
            {"number": 14, "title": "E", "url": "u14", "isDraft": False, "labels": label("agent:codex"), "reviews": [],
             "headRefOid": "9999999999aaaa"},
            {"number": 15, "title": "F", "url": "u15", "isDraft": False, "labels": label("agent:codex", "needs-review:claude"),
             "reviews": [], "headRefOid": "1111111111bbbb"},
            {"number": 16, "title": "G", "url": "u16", "isDraft": False, "labels": label("agent:codex"), "reviews": [],
             "headRefOid": "90ec23d1c300665d"},
            {"number": 17, "title": "H", "url": "u17", "isDraft": False, "labels": label("agent:codex"), "reviews": [],
             "headRefOid": "90ec23d1c300665d"},
        ]
        issues = [
            {"number": 6, "title": "overview", "url": "u6", "labels": label("needs-owner")},
            {"number": 20, "title": "E", "url": "u20", "labels": label("needs-owner")},
            {"number": 21, "title": "F", "url": "u21", "labels": []},
        ]
        comments = {13: {"body": "（Codex）审核意见", "createdAt": "2026-12-08T00:00:00Z"},
                    "approvals:13": ["（Claude）所有者已批准合并此 PR（head `abcdef1234`）"],
                    "approvals:14": ["（Claude）所有者已批准合并此 PR（head `0000000000`）"],
                    "approvals:15": ["（Claude）所有者已批准合并此 PR（head `1111111111`）"],
                    # Mentions the current head, but the approved object is the old one.
                    "approvals:16": ["（Claude）所有者已批准旧版（head `5d404b1d63`）；新版 90ec23d1c3 仍待批准"],
                    "approvals:17": ["（Claude）所有者已批准 5d404b1d63；新版 90ec23d1c3 仍待批准"],
                    7: {"body": "（Codex）**研究** 更新", "createdAt": "2026-12-08T01:00:00Z"}, "title:7": "研究记录"}
        board = dashboard.summarize_work(prs, issues, [{"number": 30, "title": "G", "url": "u30", "mergedAt": "2026-12-07T00:00:00Z"}],
                                         [{"number": 31, "title": "H", "url": "u31", "closedAt": "2026-12-08T00:00:00Z"}], comments, 1)
        status = {i["number"]: i["status"] for agent in board["active"].values() for i in agent if i["kind"] == "pr"}
        self.assertEqual(status, {10: "等 Codex 审", 11: "草稿", 12: "审过了等你批准", 13: "已批准待合并",
                                  14: "未请求审核", 15: "等 Claude 审", 16: "未请求审核", 17: "未请求审核"})
        self.assertEqual([i["number"] for i in board["owner"]], [12, 20])
        self.assertEqual([i["number"] for i in board["active"]["codex"]], [11, 13, 14, 15, 16, 17])
        self.assertEqual(board["unclaimed"], 3)  # issues 6, 20 and 21 carry no agent label
        self.assertEqual([d["number"] for d in board["done"]], [31, 30])
        note = next(r for r in board["research"] if r["number"] == 7)
        self.assertEqual((note["title"], note["text"]), ("研究记录", "（Codex） 研究 更新"))

    def test_work_endpoint_reports_gh_failure(self):
        dashboard._work_cache.update(at=0.0, data=None)
        with patch.object(dashboard.subprocess, "check_output", side_effect=OSError):
            headers, body = self.request("/api/work")
        self.assertIn(b"200 OK", headers)
        self.assertIn("error", json.loads(body))
        dashboard._work_cache.update(at=0.0, data=None)

    def test_work_board_shares_one_refresh_and_keeps_last_good_data(self):
        import threading
        dashboard._work_cache.update(at=0.0, data=None)
        calls, gate = [], threading.Event()

        def slow_refresh():
            calls.append(1)
            gate.wait(2)
            return {"updated": len(calls)}

        results = []
        with patch.object(dashboard, "refresh_work_board", side_effect=slow_refresh):
            threads = [threading.Thread(target=lambda: results.append(dashboard.work_board())) for _ in range(4)]
            for t in threads:
                t.start()
            gate.set()
            for t in threads:
                t.join(5)
        self.assertEqual(len(calls), 1)
        self.assertEqual(results, [{"updated": 1}] * 4)
        # A failed refresh after expiry falls back to the last good board.
        dashboard._work_cache["at"] = 0.0
        with patch.object(dashboard, "refresh_work_board", side_effect=OSError):
            self.assertEqual(dashboard.work_board(), {"updated": 1})
        dashboard._work_cache.update(at=0.0, data=None)


class ResidentStoryTest(unittest.TestCase):
    def test_cooperation_matches_exact_milestones_without_peer_or_private_text(self):
        events = [{"at": 1, "kind": "组队", "text": "响应第 1 级召集并在渔村入队"},
                  {"at": 2, "kind": "私信", "text": "响应玩家邀请，加入练级队"},
                  {"at": 3, "kind": "陪玩", "text": "陪真人玩满 30 分钟 · 行为分 +20"},
                  {"at": 4, "kind": "组队", "text": "响应玩家邀请，加入练级队", "peer": "private"},
                  {"at": 5, "kind": "学习", "text": "跟随真人走过原生公共路线，获胜并得到经验后记入共用路线"},
                  {"at": 6, "kind": "陪练生成", "text": "为 Lv.12 真人召集临时生成，用完收回"},
                  {"at": 7, "kind": "陪练回队", "text": "原真人在等待期内再次召集，同一陪练回来会合"}]
        data = dashboard.resident_story(events)["cooperation"]
        self.assertEqual(data["counts"], dict(joined=1, learned=1, created=1, returned=1))
        self.assertEqual(data["recent"][-1], {"at": 4, "action": "joined"})
        self.assertNotIn("private", json.dumps(data))
        many = dashboard.resident_story([dict(events[3], at=i) for i in range(18)])["cooperation"]
        self.assertEqual(many["counts"], {"joined": 18})
        self.assertEqual([e["at"] for e in many["recent"]], list(range(17, 7, -1)))

    def test_confirmed_human_summon_join_only(self):
        events = [dict(at=i, kind="组队", text=f"响应真人第 {i} 级召集并在渔村入队", peer="private")
                  for i in range(1, 5)]
        events += [dict(events[0], kind="私信"), dict(events[0], text=events[0]["text"] + " private"),
                   dict(events[0], text="响应第 1 级召集并在渔村入队"),
                   dict(events[0], text="响应真人第 5 级召集并在渔村入队")]
        self.assertEqual(dashboard.resident_story(events)["cooperation"], {
            "counts": {"joined": 4},
            "recent": [{"at": n, "action": "joined"} for n in range(4, 0, -1)]})

    def test_human_aid_receipts(self):
        texts = ["应真人召集，在论坛发帖求助回复药", "真人队长的购药支援已到账",
                 "收到真人队长支援后买到回复药", "带着回复药加入真人队长的队伍"]
        keys = ["aid_requested", "aid_funded", "aid_stocked", "aid_joined"]
        events = [dict(at=i, kind="真人合作", text=text, peer="private") for i, text in enumerate(texts, 1)]
        events += [dict(events[1], kind="私聊"), dict(events[2], text=texts[2] + " private")]
        for n in range(1, 5):
            report = dashboard.resident_story(events[:n] + events[4:])["cooperation"]
            self.assertEqual(report["counts"], dict.fromkeys(keys[:n], 1))
            self.assertEqual(report["recent"], [{"at": i, "action": keys[i-1]} for i in range(n, 0, -1)])
        self.assertNotIn("private", json.dumps(report))
        source = Path(__file__).with_name("resident-story.js").read_text()
        for key in keys:
            self.assertIn(key + ": [", source)

    def test_human_interactions_exposes_only_daily_totals(self):
        score = {"day": "2026-12-13", "peers": {"human:3": 5, "human:9": 2, "human:0": 7,
                 "human:19": True, "human:90": -1, "human:private": 3, "ai-player:v1:x": 98}}
        self.assertEqual(dashboard.human_interactions(score),
                         {"day": "2026-12-13", "characters": 2, "events": 7})
        self.assertIsNone(dashboard.human_interactions({}))

    def test_rebirth_drops_curve_at_rebirth_time(self):
        events = [
            {"at": 100, "kind": "存档基线", "text": "开始记录履历 · Lv.101 · 0 转 · 原存档宠物：甲"},
            {"at": 200, "kind": "升级", "text": "Lv.101 → Lv.102"},
            {"at": 300, "kind": "转生", "text": "Lv.102 完成第 1 次转生 · 回到 Lv.102，等六转满级核算用时与点数"},
            {"at": 300, "kind": "转生", "text": "Lv.102 完成人物第 1 转 · +35 行为分"},
        ]
        story = dashboard.resident_story(events)
        self.assertEqual(story["curve"][-1], [300, 1, 1])
        self.assertEqual(story["days"][0]["rebirths"], 1)
        events.append({"at": 400, "kind": "升级", "text": "Lv.1 → Lv.5"})
        curve = dashboard.resident_story(events)["curve"]
        self.assertEqual(curve[-2:], [[300, 1, 1], [400, 5, 1]])


class RosterColumnsTest(unittest.TestCase):
    def test_generation_and_balance_markers(self):
        import re
        import shutil
        import subprocess
        here = Path(__file__).parent
        html = (here / "index.html").read_text()
        head = html.split('id="game-sort-headers"')[1].split("</thead>")[0]
        self.assertIn("第几世", head)
        node = shutil.which("node")
        if not node:
            self.skipTest("node unavailable")
        source = (here / "app.js").read_text()
        pieces = [re.search(r"\nfunction %s\(.*?\n}\n" % name, source, re.S).group(0)
                  for name in ("residentPointLedger", "signedBehaviorPoints", "residentCareer", "residentTableRow")]
        script = "const activityLabels = {}, stamp = () => '时间';\n" + "".join(pieces) + """
const rows = [
  {Name: "a", TotalPoints: -3, aiLivelihood: {generation: 3, due: "2026-01-01T00:00:00Z"}},
  {Name: "b", TotalPoints: 520, aiLivelihood: {generation: 1}},
  {Name: "c", Human: true},
  {Name: "d", TotalPoints: 640, aiLivelihood: {generation: 2, due: "2026-01-01T00:00:00Z"}},
  {aiLivelihood: {generation: 1, reincarnate: {cause: "末尾淘汰", lastWords: "secret"}}},
  {Livelihood: {generation: 2}, aiLivelihood: {generation: 1, reincarnate: {cause: "末尾淘汰"}}},
  {Human: true, aiLivelihood: {generation: 1, reincarnate: {cause: "末尾淘汰"}}},
  {Livelihood: {generation: 2, due: "2026-01-01T00:00:00Z", reincarnate: {cause: "负分淘汰"}}},
  {Livelihood: {generation: 3, reincarnate: {cause: "secret"}}},
].map(actor => ({...residentTableRow(actor), status: residentCareer(actor).status}));
console.log(JSON.stringify(rows.map((row) => ({values: row.values, cells: row.cells, status: row.status}))));
"""
        out = json.loads(subprocess.check_output([node, "-e", script], text=True))
        columns = head.count("<th ")
        for row in out:
            self.assertEqual(len(row["values"]), columns)
            self.assertEqual(len(row["cells"]), columns - 1)
        self.assertEqual(out[0]["values"][3], 3)
        self.assertEqual(out[0]["cells"][2], "第 3 世")
        self.assertEqual(out[0]["cells"][4], "-3.0 · 负分 · 生计观察")
        self.assertEqual(out[1]["cells"][4], "520.0")
        self.assertIsNone(out[2]["values"][3])
        # A positive balance can still be under 生计观察; no cull wording, no 负分.
        self.assertEqual(out[3]["cells"][4], "640.0 · 生计观察")
        self.assertEqual(out[3]["status"], "生计观察 · 时间复核")
        self.assertEqual(out[4]["cells"][2], "第 1 世 · 待投胎")
        self.assertEqual(out[4]["status"], "末尾淘汰 · 待投胎")
        self.assertEqual(out[5]["cells"][2], "第 2 世")
        self.assertEqual(out[5]["status"], "正常")
        self.assertIsNone(out[6]["cells"][2])
        self.assertEqual(out[7]["status"], "负分淘汰 · 待投胎")
        self.assertNotIn("生计观察", out[7]["cells"][4])
        self.assertEqual(out[8]["status"], "待投胎")


if __name__ == "__main__":
    unittest.main()
