"""Frozen #2705 R08–R10: independent sessions at committed transaction boundaries."""
import multiprocessing
import sqlite3
import unittest
from contextlib import closing, contextmanager
from dataclasses import replace
from unittest.mock import patch

from ledger import Evidence, Interrupted, Refusal, Role, Scenario, sandbox
from test_ledger import LIVE, PREVIEW, publisher


def observer(box):
    return box.session(enabled=True, role=Role.OBSERVER, now=105)


def seed_preview(box, request):
    if request.target == '5150':
        publisher(box).publish(PREVIEW)


def restart_read(box, request, pipe):
    with pipe:
        session = replace(publisher(box, request), policy=None)
        pipe.send((session.query(request), session.publish(request)))


@contextmanager
def after_commit(session, boundary, injection):
    """Inject a separate connection after commit, not while holding a write lock."""
    cls = type(session)
    transact = cls._tx
    writes = 0

    @contextmanager
    def hook(actor, *, write=False):
        nonlocal writes
        with transact(actor, write=write) as db:
            yield db
        if actor is session and write:
            writes += 1
            if writes == boundary:
                injection()

    with patch.object(cls, '_tx', hook):
        yield


class ReceiptGapTests(unittest.TestCase):
    def blocked(self, reason, call, *args):
        with self.assertRaisesRegex(Refusal, f'^{reason}$'):
            call(*args)

    def effects(self, box, request):
        # Only test oracle, never exposed to a session or used to validate observations.
        with closing(sqlite3.connect(box.database)) as db:
            return db.execute("SELECT count(*) FROM event e JOIN attempt a ON a.id=e.attempt "
                              "WHERE a.target=? AND a.batch=? AND e.kind='fake-effect'",
                              (request.target, request.batch)).fetchone()[0]

    def assert_frozen(self, box):
        for request in (replace(PREVIEW, batch='fixture-fresh'), replace(LIVE, batch='fixture-fresh')):
            pub = publisher(box, request)
            self.blocked('attempt-conflict', pub.publish, request)
            self.assertIsNone(pub.query(request))
            self.assertEqual(self.effects(box, request), 0)

    def compare_restart(self, box, request, state, *, process=False):
        if process:
            ctx = multiprocessing.get_context('spawn')
            receive, send = ctx.Pipe(duplex=False)
            child = ctx.Process(target=restart_read, args=(box, request, send))
            child.start()
            send.close()
            try:
                self.assertTrue(receive.poll(10), 'no restarted query')
                query, replay = receive.recv()
            finally:
                receive.close()
                child.join(5)
                if child.is_alive():
                    child.terminate()
                    child.join()
            self.assertEqual(child.exitcode, 0)
        else:
            reopened = publisher(box, request)
            query, replay = reopened.query(request), reopened.publish(request)
        self.assertEqual(query, state)
        self.assertEqual(replay, replace(state, replay=True))
        self.assertEqual(observer(box).query(request), state)
        self.assertNotIn('fake-effect', [entry.kind for entry in state.history])

    def test_r08_action_front_guard_survives_old_withdrawal_or_current_observation(self):
        for request in (PREVIEW, LIVE):
            for evidence in (Evidence.Y05_HEALTH, Evidence.RECOVER_ZERO, Evidence.RECOVER_ROLLBACK):
                with self.subTest(target=request.target, evidence=evidence.name), sandbox() as box:
                    seed_preview(box, request)
                    pub, obs = publisher(box, request), observer(box)
                    old = replace(PREVIEW, batch='fixture-old')
                    old_receipt = publisher(box, old).publish(old).receipt

                    def inject():
                        source = old_receipt if evidence is Evidence.Y05_HEALTH else obs.query(request).receipt
                        target = old if evidence is Evidence.Y05_HEALTH else request
                        obs.observe(target, evidence, source.seq, 'fake-front')

                    with after_commit(pub, 1, inject):
                        self.blocked('attempt-conflict', pub.publish, request)
                    state = obs.query(request)
                    self.assertEqual(state.receipt.kind, 'intent')
                    self.assertFalse(any(e.kind in ('verified', 'zero-verified', 'rolled-back') for e in state.history))
                    self.assertTrue(state.frozen)
                    self.assertEqual(self.effects(box, request), 0)
                    self.assert_frozen(box)

    def test_r08_old_batch_withdrawal_after_action_records_both_results(self):
        for request in (PREVIEW, LIVE):
            with self.subTest(target=request.target), sandbox() as box:
                seed_preview(box, request)
                pub, obs = publisher(box, request), observer(box)
                old = replace(PREVIEW, batch='fixture-old')
                old_receipt = publisher(box, old).publish(old).receipt

                def inject():
                    obs.observe(old, Evidence.Y05_HEALTH, old_receipt.seq, 'fake-withdraw')

                with after_commit(pub, 2, inject):
                    state = pub.publish(request)
                self.assertEqual((state.receipt.kind, state.current_switches), ('verified', 1))
                self.assertEqual(tuple(e.kind for e in state.history), ('intent', 'verified'))
                self.assertFalse(state.health_withdrawn)
                self.assertTrue(state.frozen)
                old_state = obs.query(old)
                self.assertEqual(old_state.receipt, old_receipt)
                self.assertEqual(old_state.history[-1].kind, 'verification-withdrawn')
                self.assertTrue(old_state.health_withdrawn)
                self.assertIsNone(old_state.current_switches)
                self.compare_restart(box, request, state, process=True)
                self.assert_frozen(box)
                self.assertEqual(self.effects(box, request), 1)

    def test_r09_late_receipt_checks_count_and_destination_without_thawing(self):
        # Explicit expected facts; not derived from the implementation's pairing table.
        matrix = (
            (Scenario.HEALTHY, Evidence.RECOVER_ZERO, 'verified', 1, 'candidate', 'reconciled-zero', 0, 'unchanged', True),
            (Scenario.HEALTHY, Evidence.RECOVER_ROLLBACK, 'verified', 1, 'candidate', 'reconciled-rollback', 1, 'rollback', True),
            (Scenario.ZERO, Evidence.RECOVER_ZERO, 'zero-verified', 0, 'unchanged', 'reconciled-zero', 0, 'unchanged', False),
            (Scenario.ZERO, Evidence.RECOVER_ROLLBACK, 'zero-verified', 0, 'unchanged', 'reconciled-rollback', 1, 'rollback', True),
            (Scenario.ROLLED_BACK, Evidence.RECOVER_ZERO, 'rolled-back', 1, 'rollback', 'reconciled-zero', 0, 'unchanged', True),
            (Scenario.ROLLED_BACK, Evidence.RECOVER_ROLLBACK, 'rolled-back', 1, 'rollback', 'reconciled-rollback', 1, 'rollback', False),
        )
        for request in (PREVIEW, LIVE):
            for scenario, evidence, receipt, actual, dest, claimed_kind, claimed, claimed_dest, conflict in matrix:
                with self.subTest(target=request.target, scenario=scenario.name, evidence=evidence.name), sandbox() as box:
                    seed_preview(box, request)
                    pub, obs = publisher(box, request), observer(box)
                    first = None

                    def inject():
                        nonlocal first
                        initial = obs.query(request)
                        first = replace(obs, now=106).observe(request, evidence, initial.receipt.seq, 'fake-first')

                    with after_commit(pub, 2, inject):
                        state = pub.publish(request, scenario)
                    self.assertEqual((state.receipt.kind, state.receipt.switches, state.receipt.destination),
                                     (receipt, actual, dest))
                    self.assertEqual(state.history[:2], first.history)
                    self.assertEqual(state.history[1].kind, claimed_kind)
                    self.assertEqual(state.history[2], state.receipt)
                    self.assertEqual((state.observed_switches, state.observed_destination, state.observation_verified),
                                     (claimed, claimed_dest, False))
                    self.assertEqual(state.health_withdrawn, conflict)
                    self.assertEqual(state.current_switches, None if conflict else actual)
                    self.assertEqual(state.current_destination, None if conflict else dest)
                    self.assertEqual(len(state.history), 4 if conflict else 3)
                    if conflict:
                        marker = state.history[-1]
                        self.assertEqual((marker.kind, marker.source, marker.switches),
                                         ('reconciliation-conflict', first.history[-1].seq, None))
                    self.assertTrue(state.frozen)
                    correction = Evidence.Y05_ZERO if claimed == 0 else Evidence.Y04
                    self.blocked('missing-evidence', obs.observe, request, correction,
                                 first.history[-1].seq, 'fake-backdated')
                    self.compare_restart(box, request, state, process=True)
                    self.assert_frozen(box)
                    self.assertEqual(self.effects(box, request), actual)

    def test_r09_later_observation_rejects_without_rewriting_first(self):
        for request in (PREVIEW, LIVE):
            for initial, contrary, correction in (
                (Evidence.RECOVER_ZERO, Evidence.RECOVER_ROLLBACK, Evidence.Y05_ZERO),
                (Evidence.RECOVER_ROLLBACK, Evidence.RECOVER_ZERO, Evidence.Y04),
            ):
                with self.subTest(target=request.target, first=initial.name), sandbox() as box:
                    seed_preview(box, request)
                    pub, obs = publisher(box, request), observer(box)
                    with self.assertRaises(Interrupted):
                        pub.publish(request, Scenario.CUT_BEFORE_EFFECT)
                    intent = pub.query(request).receipt
                    first = obs.observe(request, initial, intent.seq, 'fake-first')
                    self.blocked('attempt-conflict', obs.observe, request, initial, intent.seq, 'fake-repeat')
                    self.blocked('attempt-conflict', obs.observe, request, contrary, intent.seq, 'fake-reverse')
                    self.assertEqual(obs.query(request), first)
                    corrected = obs.observe(request, correction, first.history[-1].seq, 'fake-corrected')
                    self.assertEqual(corrected.history[:-1], first.history)
                    self.assertTrue(corrected.health_withdrawn and corrected.frozen)
                    self.assertIsNone(corrected.current_switches)
                    self.assertEqual(self.effects(box, request), 0)
                    self.compare_restart(box, request, corrected)

    def test_r10_observation_only_never_claims_actual_count_or_destination(self):
        for request in (PREVIEW, LIVE):
            for cut, actual in ((Scenario.CUT_BEFORE_EFFECT, 0), (Scenario.CUT_AFTER_EFFECT, 1)):
                for evidence, claim, dest in ((Evidence.RECOVER_ZERO, 0, 'unchanged'),
                                              (Evidence.RECOVER_ROLLBACK, 1, 'rollback')):
                    with self.subTest(target=request.target, fired=actual, claim=claim), sandbox() as box:
                        seed_preview(box, request)
                        pub, obs = publisher(box, request), observer(box)
                        with self.assertRaises(Interrupted):
                            pub.publish(request, cut)
                        intent = pub.query(request).receipt
                        state = obs.observe(request, evidence, intent.seq, 'fake-only-claim')
                        self.assertIsNone(state.current_switches)
                        self.assertIsNone(state.current_destination)
                        self.assertEqual((state.observed_switches, state.observed_destination, state.observation_verified),
                                         (claim, dest, False))
                        self.assertEqual(state.receipt, intent)
                        self.assertTrue(state.frozen)
                        self.assertFalse(state.health_withdrawn)
                        self.compare_restart(box, request, state)
                        self.assert_frozen(box)
                        self.assertEqual(self.effects(box, request), actual)

    def test_r10_none_policy_refuses_new_without_writing_but_allows_existing_work(self):
        for request in (PREVIEW, LIVE):
            with self.subTest(target=request.target), sandbox() as box:
                seed_preview(box, request)
                pub = publisher(box, request)
                no_policy = replace(pub, policy=None)
                initial_bytes = box.database.read_bytes()
                self.blocked('missing-evidence', no_policy.publish, request)
                self.assertEqual(box.database.read_bytes(), initial_bytes)
                self.assertIsNone(no_policy.query(request))
                with self.assertRaises(Interrupted):
                    pub.publish(request, Scenario.CUT_BEFORE_EFFECT)
                intent = no_policy.query(request).receipt
                self.assertEqual(no_policy.publish(request).receipt, intent)
                obs = replace(observer(box), policy=None, now=1000)
                observed = obs.observe(request, Evidence.RECOVER_ZERO, intent.seq, 'fake-no-policy')
                self.assertIsNone(observed.current_switches)
                self.assertTrue(observed.frozen)
                self.assertEqual(no_policy.publish(request), replace(observed, replay=True))

    def test_review_terminal_recovery_preview_and_window_gates(self):
        for scenario in (Scenario.ZERO, Scenario.ROLLED_BACK):
            with self.subTest(scenario=scenario.name), sandbox() as box:
                pub, obs = publisher(box), observer(box)
                state = pub.publish(PREVIEW, scenario)
                self.blocked('preview-unverified', pub.publish, LIVE)
                self.blocked('attempt-conflict', obs.observe, PREVIEW, Evidence.RECOVER_ZERO,
                             state.history[0].seq, 'fake-too-late')
                self.assertEqual(obs.query(PREVIEW), state)
                self.assertNotIn('fake-effect', [e.kind for e in state.history])
        with sandbox() as box:
            pub = publisher(box)
            wrong_window = replace(pub, policy=replace(pub.policy, window=('fixture-other', 100, 110)))
            self.blocked('missing-evidence', wrong_window.publish, PREVIEW)
            self.assertIsNone(pub.query(PREVIEW))
            valid = pub.publish(PREVIEW)
            self.assertEqual(valid.receipt.kind, 'verified')
            self.assertNotIn('fake-effect', [e.kind for e in valid.history])
            self.assertEqual(pub.publish(LIVE).receipt.kind, 'verified')


if __name__ == '__main__':
    unittest.main()
