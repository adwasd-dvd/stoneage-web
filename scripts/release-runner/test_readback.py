"""Author fixtures; only disposable SQLite and in-memory state, never a host API."""
import sqlite3
import unittest
from contextlib import closing, contextmanager
from dataclasses import replace
from pathlib import Path
from tempfile import TemporaryDirectory

from ledger import Evidence, FakePolicy, Interrupted, Refusal, Request, Role, Scenario, sandbox
from readback import read_receipt
from test_receipt_gap import after_commit


class ReadbackTests(unittest.TestCase):
    @contextmanager
    def fixture(self, target):
        with sandbox() as box:
            request = Request(target, 'fake-batch', 'a' * 40, 'b' * 64)
            preview = replace(request, target='7640', artifact_sha256='c' * 64)
            policy = FakePolicy(10, (request.batch, 10, 20), preview.artifact_sha256)
            publisher = box.session(enabled=True, role=Role.PUBLISHER, now=10, policy=policy)
            if target == '5150':
                publisher.publish(preview)
            yield box, request, publisher

    def effects(self, box, request):
        with closing(sqlite3.connect(box.database.as_uri() + '?mode=ro', uri=True)) as db:
            return db.execute('SELECT count(*) FROM event e JOIN attempt a ON a.id=e.attempt '
                              "WHERE a.target=? AND a.batch=? AND e.kind='fake-effect'",
                              (request.target, request.batch)).fetchone()[0]

    def test_refusals_and_absence_do_not_prove_zero(self):
        for target in ('7640', '5150'):
            with self.subTest(target=target), self.fixture(target) as (box, key, publisher):
                wrong = replace(key, artifact_sha256='d' * 64)
                missing = read_receipt(publisher, key)
                self.assertEqual((missing.status, missing.switches, missing.frozen), ('not-found', None, None))
                publisher.publish(key, Scenario.ZERO)
                for session, request, reason in (
                    (box.session(), key, 'disabled'),
                    (box.session(enabled=True), key, 'unauthorized'),
                    (publisher, replace(key, batch='/not-a-path-input'), 'invalid'),
                    (publisher, wrong, 'attempt-conflict'),
                ):
                    result = read_receipt(session, request)
                    self.assertEqual((result.status, result.reason, result.switches, result.original_kind,
                                      result.frozen), ('query-refused', reason, None, None, None))
                    self.assertNotIn('/not-a-path-input', repr(result))
                zero = read_receipt(publisher, key)
                self.assertEqual((zero.status, zero.switches, zero.destination),
                                 ('synthetic-zero', 0, 'unchanged'))
                self.assertFalse(zero.release_authorized)

    def test_repeat_and_reopen_query_original(self):
        for target in ('7640', '5150'):
            with self.subTest(target=target), self.fixture(target) as (box, key, publisher):
                first = publisher.publish(key)
                self.assertEqual(publisher.publish(key).receipt, first.receipt)
                observer = box.session(enabled=True, role=Role.OBSERVER, now=30, policy=None)
                one, two = read_receipt(observer, key), read_receipt(observer, key)
                self.assertEqual(one, two)
                self.assertEqual((one.status, one.switches, one.destination, one.frozen),
                                 ('synthetic-verified', 1, 'candidate', False))
                self.assertEqual(self.effects(box, key), 1)

    def test_missing_store_unknown_and_not_created(self):
        with sandbox() as box:
            with TemporaryDirectory() as root:
                path = Path(root) / 'missing.sqlite3'
                session = replace(box.session(enabled=True, role=Role.OBSERVER), database=path)
                value = read_receipt(session, Request('7640', 'fake-batch', 'a' * 40, 'b' * 64))
                self.assertEqual((value.status, value.reason, value.switches, value.frozen),
                                 ('outcome-unknown', 'ledger-unavailable', None, None))
                self.assertFalse(path.exists())

    def test_observation_is_not_a_fact(self):
        for target in ('7640', '5150'):
            with self.subTest(target=target), self.fixture(target) as (box, key, publisher):
                with self.assertRaises(Interrupted):
                    publisher.publish(key, Scenario.CUT_AFTER_EFFECT)
                intent = publisher.query(key).receipt
                observer = box.session(enabled=True, role=Role.OBSERVER, now=30, policy=None)
                observer.observe(key, Evidence.RECOVER_ZERO, intent.seq, 'fake-observation')
                value = read_receipt(observer, key)
                self.assertEqual((value.status, value.original_kind, value.switches, value.destination,
                                  value.frozen, value.has_unverified_observation),
                                 ('outcome-unknown', 'intent', None, None, True, True))
                self.assertEqual(self.effects(box, key), 1)

    def test_withdrawal_keeps_history_not_current_health(self):
        for target in ('7640', '5150'):
            with self.subTest(target=target), self.fixture(target) as (box, key, publisher):
                receipt = publisher.publish(key).receipt
                observer = box.session(enabled=True, role=Role.OBSERVER, now=30, policy=None)
                observer.observe(key, Evidence.Y05_HEALTH, receipt.seq, 'fake-contradiction')
                self.assertEqual(observer.query(key).receipt, receipt)
                self.assertEqual(publisher.publish(key).receipt, receipt)
                value = read_receipt(observer, key)
                self.assertEqual((value.status, value.original_kind, value.switches, value.destination,
                                  value.frozen, value.withdrawn),
                                 ('outcome-unknown', 'verified', None, None, True, True))
                if key.target == '5150':
                    preview = replace(key, target='7640', artifact_sha256='c' * 64)
                    other = read_receipt(observer, preview)
                    self.assertEqual((other.status, other.switches, other.frozen),
                                     ('synthetic-verified', 1, True))
                self.assertEqual(self.effects(box, key), 1)

    def test_late_conflicting_receipt_does_not_become_current(self):
        for target in ('7640', '5150'):
            with self.subTest(target=target), self.fixture(target) as (box, key, publisher):
                observer = box.session(enabled=True, role=Role.OBSERVER, now=30, policy=None)

                def misreport():
                    intent = observer.query(key).receipt
                    observer.observe(key, Evidence.RECOVER_ROLLBACK, intent.seq, 'fake-wrong-destination')

                with after_commit(publisher, 2, misreport):
                    original = publisher.publish(key).receipt
                history = observer.query(key).history
                self.assertEqual([e.kind for e in history],
                                 ['intent', 'reconciled-rollback', 'verified', 'reconciliation-conflict'])
                self.assertEqual(publisher.publish(key).receipt, original)
                result = read_receipt(observer, key)
                self.assertEqual((result.status, result.original_kind, result.switches, result.destination,
                                  result.frozen, result.withdrawn, result.has_unverified_observation),
                                 ('outcome-unknown', 'verified', None, None, True, True, True))
                self.assertEqual(self.effects(box, key), 1)

    def test_nonfixture_cannot_supply_a_query_callback(self):
        # Real call takes only a ledger fixture, not a host/client object with a query callback.
        class NotASession:
            def query(self, request):
                raise AssertionError('not called')
        key = Request('7640', 'fake-batch', 'a' * 40, 'b' * 64)
        self.assertEqual(read_receipt(NotASession(), key).reason, 'disabled')

    def test_health_failure_rehearsal_and_negative_controls(self):
        for fault in (None, 'data-loss', 'wrong-config', 'unhealthy', 'no-proof'):
            for target in ('7640', '5150'):
                with self.subTest(target=target, fault=fault), self.fixture(target) as (box, key, publisher):
                    previous = ('old-program', 'old-config')  # Sealed separately from running candidate.
                    running, progress, actions = previous, 7, []
                    self.assertEqual(read_receipt(publisher, key).status, 'not-found')
                    self.assertEqual((running, progress, actions, self.effects(box, key)),
                                     (previous, 7, [], 0))  # Prepare-only; no call to publish.

                    def after_switch():
                        nonlocal running, progress
                        # D01-style model at the committed fake action / receipt gap. No host I/O.
                        self.assertEqual(self.effects(box, key), 1)
                        running = ('new-program', 'new-config')
                        actions.append('switch')
                        progress += 1
                        actions.append('health-failed')
                        running = (previous[0], 'wrong-config') if fault == 'wrong-config' else previous
                        if fault == 'data-loss':
                            progress = 7  # A naive old backup restore rewinds progress.
                        actions.append('restore-and-check')
                        if running != previous or progress != 8 or fault in ('unhealthy', 'no-proof'):
                            raise Interrupted()  # No verified restoration receipt; preserve intent.

                    with after_commit(publisher, 2, after_switch):
                        if fault is None:
                            publisher.publish(key, Scenario.ROLLED_BACK)
                        else:
                            with self.assertRaises(Interrupted):
                                publisher.publish(key, Scenario.ROLLED_BACK)
                    value = read_receipt(publisher, key)
                    self.assertEqual(actions, ['switch', 'health-failed', 'restore-and-check'])
                    self.assertEqual((value.status, value.switches, value.destination, value.frozen),
                                     ('synthetic-rolled-back', 1, 'rollback', False) if fault is None
                                     else ('outcome-unknown', None, None, True))
                    self.assertEqual(publisher.publish(key).receipt.kind, value.original_kind)
                    self.assertEqual(self.effects(box, key), 1)
                    if fault is not None:
                        for other_target in ('7640', '5150'):
                            fresh = replace(key, target=other_target, batch='fake-fresh')
                            with self.assertRaisesRegex(Refusal, '^attempt-conflict$'):
                                publisher.publish(fresh)
                            self.assertEqual(self.effects(box, fresh), 0)
                    self.assertFalse(value.release_authorized)
