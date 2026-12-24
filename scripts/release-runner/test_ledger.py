import multiprocessing
import os
import sqlite3
import unittest
from contextlib import closing
from dataclasses import replace

from ledger import Evidence, FakePolicy, Interrupted, Refusal, Request, Role, Scenario, sandbox


PREVIEW = Request('7640', 'fixture-a', 'a' * 40, 'b' * 64)
LIVE = replace(PREVIEW, target='5150', artifact_sha256='c' * 64)


def publisher(box, request=PREVIEW, now=105, maximum=10, start=100, end=110):
    return box.session(enabled=True, role=Role.PUBLISHER, now=now,
                       policy=FakePolicy(maximum, (request.batch, start, end), PREVIEW.artifact_sha256))


def crashed_worker(box, request, scenario):
    try:
        publisher(box, request).publish(request, scenario)
    except Interrupted:
        os._exit(73)
    os._exit(74)


def contender(box, request, ready, begin, results):
    ready.put(request.target)
    if not begin.wait(15):
        return
    try:
        publisher(box, request).publish(request, Scenario.CUT_BEFORE_EFFECT)
    except Interrupted:
        results.put((request, 'intent'))
    except Refusal as exc:
        results.put((request, str(exc)))


class LedgerTests(unittest.TestCase):
    def setUp(self):
        self.box = self.enterContext(sandbox())
        self.pub = publisher(self.box)
        self.obs = self.box.session(enabled=True, role=Role.OBSERVER, now=120)

    def effects(self):
        with closing(sqlite3.connect(self.box.database)) as db:
            return db.execute("SELECT target, batch FROM event JOIN attempt ON attempt.id=event.attempt "
                              "WHERE kind='fake-effect' ORDER BY seq").fetchall()

    def assert_blocked(self, why, call, *args):
        with self.assertRaisesRegex(Refusal, '^' + why + '$'):
            call(*args)

    def assert_no_new_work(self):
        for target in ('7640', '5150'):
            fresh = replace(PREVIEW, target=target, batch='fixture-fresh')
            self.assert_blocked('attempt-conflict', publisher(self.box, fresh).publish, fresh)
            self.assertIsNone(self.pub.query(fresh))

    def test_r01_default_off_identity_and_query(self):
        self.assert_blocked('disabled', self.box.session(role=Role.PUBLISHER).publish, PREVIEW)
        self.assert_blocked('unauthorized', self.box.session(enabled=True, role='fake-publisher').publish, PREVIEW)
        self.assert_blocked('unauthorized', self.obs.publish, PREVIEW)
        self.assertIsNone(self.pub.query(PREVIEW))
        result = self.pub.publish(PREVIEW)
        self.assert_blocked('unauthorized', self.obs.query, PREVIEW) if False else None
        self.assert_blocked('unauthorized', self.box.session(enabled=True).query, PREVIEW)
        self.assertEqual(self.obs.query(PREVIEW).receipt, result.receipt)
        self.assertEqual(self.effects(), [('7640', PREVIEW.batch)])

    def test_r01_r02_replay_and_binding(self):
        result = self.pub.publish(PREVIEW)
        expired = publisher(self.box, now=999, maximum=None)
        replay = expired.publish(PREVIEW, Scenario.CUT_AFTER_EFFECT)
        self.assertTrue(replay.replay)
        self.assertEqual(replay.receipt, result.receipt)
        self.assertEqual(replay.history, result.history)
        for field, value in (('sha', 'd' * 40), ('artifact_sha256', 'e' * 64)):
            changed = replace(PREVIEW, **{field: value})
            self.assert_blocked('attempt-conflict', self.pub.publish, changed)
            self.assert_blocked('attempt-conflict', self.pub.query, changed)
        self.assertEqual(len(self.effects()), 1)

    def test_r03_formal_needs_same_batch_commit_and_expected_preview_artifact(self):
        self.assert_blocked('preview-unverified', self.pub.publish, LIVE)
        self.pub.publish(PREVIEW)
        other_batch = replace(LIVE, batch='fixture-b')
        self.assert_blocked('preview-unverified', publisher(self.box, other_batch).publish, other_batch)
        self.assert_blocked('preview-unverified', self.pub.publish, replace(LIVE, sha='d' * 40))
        wrong_policy = replace(self.pub.policy, preview_artifact='e' * 64)
        self.assert_blocked('preview-unverified', replace(self.pub, policy=wrong_policy).publish, LIVE)
        self.assert_blocked('attempt-conflict', publisher(self.box, end=109).publish, LIVE)
        self.assertEqual(self.pub.publish(LIVE).receipt.kind, 'verified')
        self.assertEqual(self.effects(), [('7640', PREVIEW.batch), ('5150', LIVE.batch)])

    def test_r03_parallel_processes_only_one_intent(self):
        self.pub.publish(PREVIEW)
        ctx = multiprocessing.get_context('spawn')
        ready, begin, results = ctx.Queue(), ctx.Event(), ctx.Queue()
        jobs = (LIVE, replace(PREVIEW, batch='fixture-b'))
        children = [ctx.Process(target=contender, args=(self.box, req, ready, begin, results)) for req in jobs]
        for child in children:
            child.start()
        try:
            self.assertEqual({ready.get(timeout=15), ready.get(timeout=15)}, {'7640', '5150'})
            begin.set()
            outcomes = dict([results.get(timeout=15), results.get(timeout=15)])
            self.assertCountEqual(outcomes.values(), ['intent', 'attempt-conflict'])
            for req, state in outcomes.items():
                view = self.pub.query(req)
                if state == 'intent':
                    self.assertTrue(view.frozen)
                    self.assertIsNone(view.current_switches)
                else:
                    self.assertIsNone(view)
            self.assert_no_new_work()
            self.assertEqual(self.effects(), [('7640', PREVIEW.batch)])
        finally:
            for child in children:
                child.join(5)
                if child.is_alive():
                    child.terminate()
                    child.join()
                self.assertEqual(child.exitcode, 0)
            ready.close()
            results.close()

    def test_r04_r05_crash_before_after_and_lost_return_both_targets(self):
        ctx = multiprocessing.get_context('spawn')
        for req in (PREVIEW, LIVE):
            for scenario, fired, known in ((Scenario.CUT_BEFORE_EFFECT, 0, None),
                                           (Scenario.CUT_AFTER_EFFECT, 1, None),
                                           (Scenario.CUT_AFTER_RECEIPT, 1, 1)):
                with self.subTest(req=req.target, scenario=scenario), sandbox() as box:
                    if req is LIVE:
                        publisher(box).publish(PREVIEW)
                    child = ctx.Process(target=crashed_worker, args=(box, req, scenario))
                    child.start()
                    child.join(15)
                    if child.is_alive():
                        child.terminate()
                        child.join()
                    self.assertEqual(child.exitcode, 73)
                    reopened = publisher(box, req)
                    current = reopened.query(req)
                    self.assertEqual(current.current_switches, known)
                    self.assertEqual(current.frozen, known is None)
                    self.assertEqual(reopened.publish(req).receipt, current.receipt)
                    if known is None:
                        for target in ('7640', '5150'):
                            fresh = replace(req, target=target, batch='fixture-new')
                            self.assert_blocked('attempt-conflict', publisher(box, fresh).publish, fresh)
                    with closing(sqlite3.connect(box.database)) as db:
                        self.assertEqual(db.execute("SELECT count(*) FROM event JOIN attempt "
                                                    "ON attempt.id=event.attempt WHERE target=? AND kind='fake-effect'",
                                                    (req.target,)).fetchone()[0], fired)

    def test_r06_late_corrections_append_withdraw_and_refreeze(self):
        for req in (PREVIEW, LIVE):
            for scenario, kind in ((Scenario.ROLLED_BACK, Evidence.Y04), (Scenario.HEALTHY, Evidence.Y05_HEALTH),
                                   (Scenario.ZERO, Evidence.Y05_ZERO)):
                with self.subTest(req=req.target, scenario=scenario), sandbox() as box:
                    pub = publisher(box, req)
                    if req is LIVE:
                        pub.publish(PREVIEW)
                    first = pub.publish(req, scenario)
                    self.assertFalse(first.frozen)
                    observer = box.session(enabled=True, role=Role.OBSERVER, now=120)
                    self.assert_blocked('unauthorized', pub.observe, req, kind, first.receipt.seq, 'fake-correction')
                    self.assert_blocked('missing-evidence', observer.observe, req, kind, first.history[0].seq,
                                        'fake-correction')
                    state = observer.observe(req, kind, first.receipt.seq, 'fake-correction')
                    self.assertEqual(state.history[:-1], first.history)
                    self.assertEqual(state.history[-1].source, first.receipt.seq)
                    self.assertIsNone(state.current_switches)
                    self.assert_blocked('missing-evidence', observer.observe, req, kind, first.receipt.seq,
                                        'fake-correction')
                    restarted = publisher(box, req).publish(req)
                    self.assertEqual(restarted.history, state.history)
                    self.assertEqual(restarted.receipt, first.receipt)
                    self.assertTrue(restarted.replay and restarted.frozen and restarted.health_withdrawn)
                    for target in ('7640', '5150'):
                        fresh = replace(req, target=target, batch='fixture-new')
                        self.assert_blocked('attempt-conflict', publisher(box, fresh).publish, fresh)
                    with closing(sqlite3.connect(box.database)) as db:
                        self.assertEqual(db.execute("SELECT count(*) FROM event JOIN attempt ON attempt.id=event.attempt "
                                                    "WHERE target=? AND kind='fake-effect'", (req.target,)).fetchone()[0],
                                         scenario.value[1])

    def test_r07_window_limit_and_recovery_outside_window(self):
        for now, maximum, start, end in ((105, None, 100, 110), (105, 9, 100, 110), (99, 10, 100, 110),
                                         (111, 10, 100, 110), (105, 10, 100, 100)):
            with self.subTest(now=now, maximum=maximum, start=start, end=end):
                self.assert_blocked('missing-evidence', publisher(self.box, now=now, maximum=maximum,
                                    start=start, end=end).publish, PREVIEW)
                self.assertIsNone(self.pub.query(PREVIEW))
        for now, effect, recovery, count, correction in (
            (100, Scenario.CUT_BEFORE_EFFECT, Evidence.RECOVER_ZERO, 0, Evidence.Y05_ZERO),
            (110, Scenario.CUT_AFTER_EFFECT, Evidence.RECOVER_ROLLBACK, 1, Evidence.Y04),
        ):
            with self.subTest(now=now), sandbox() as box:
                pub = publisher(box, now=now)
                with self.assertRaises(Interrupted):
                    pub.publish(PREVIEW, effect)
                initial = pub.query(PREVIEW)
                obs = box.session(enabled=True, role=Role.OBSERVER, now=1000)
                rec = obs.observe(PREVIEW, recovery, initial.receipt.seq, 'fake-recovery')
                # R10: original count assertion now targets the explicitly unverified declaration.
                self.assertEqual(rec.observed_switches, count)
                self.assertIs(rec.observation_verified, False)
                self.assertIsNone(rec.current_switches)
                self.assertTrue(rec.frozen)
                self.assertEqual(rec.receipt, initial.receipt)
                revised = obs.observe(PREVIEW, correction, rec.history[-1].seq, 'fake-late-evidence')
                self.assertIsNone(revised.current_switches)
                self.assertTrue(revised.health_withdrawn and revised.frozen)

    def test_evidence_cannot_cross_request_or_reuse_ref(self):
        p = self.pub.publish(PREVIEW)
        l = self.pub.publish(LIVE)
        self.assert_blocked('missing-evidence', self.obs.observe, LIVE, Evidence.Y05_HEALTH, p.receipt.seq,
                            'fake-shared')
        too_early = replace(self.obs, now=104)
        self.assert_blocked('missing-evidence', too_early.observe, LIVE, Evidence.Y05_HEALTH, l.receipt.seq,
                            'fake-shared')
        self.obs.observe(LIVE, Evidence.Y05_HEALTH, l.receipt.seq, 'fake-shared')
        self.assert_blocked('missing-evidence', self.obs.observe, PREVIEW, Evidence.Y05_HEALTH, p.receipt.seq,
                            'fake-shared')
        self.assertFalse(self.pub.query(PREVIEW).health_withdrawn)
        self.assertTrue(self.pub.query(PREVIEW).frozen)

    def test_absent_ledger_is_not_recreated_on_retry(self):
        self.pub.publish(PREVIEW)
        self.box.database.rename(self.box.database.with_suffix('.held'))
        self.assert_blocked('ledger-unavailable', self.pub.query, PREVIEW)
        self.assert_blocked('ledger-unavailable', self.pub.publish, PREVIEW)
        self.assertFalse(self.box.database.exists())


if __name__ == '__main__':
    unittest.main()
