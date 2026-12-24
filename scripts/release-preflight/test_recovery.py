"""Same assertions on both drafts; only the fixtures adapt to the wire version."""
import copy
import unittest

from test_preflight import add, external, facts, p, prepared, switched

OLD = p.VERSION.endswith('-2')  # Reproduce the preserved draft-2 red run.


def unknown(doc, admission=None):
    proof = dict(incident_ref='timeout')
    if not OLD:
        proof['admission'] = (dict(admission, order_ref='frozen-order')
                              if admission is not None and p.VERSION.endswith('-4') else admission)
    add(doc, 'outcome-unknown', proof)


def thaw(doc):
    add(doc, 'freeze-released', dict(reconciliation_ref=doc['receipts'][-1]['proof']['evidence']['batch_ledger'],
                                    reviews=dict(publisher='publisher-review', pm='pm-review')), at=1201)


class RecoveryTest(unittest.TestCase):
    def invalid(self, doc):
        with self.assertRaisesRegex(ValueError, '^invalid-contract$'):
            p.validate(doc)

    def test_review_1_unproved_or_unsafe_admission_cannot_thaw(self):
        for target in p.TARGETS:
            for observed in (None, 'unsafe'):
                with self.subTest(target=target, observed=observed):
                    doc = prepared(target)
                    gate = facts(doc)
                    gate['lines']['L2']['humans'] = 4
                    unknown(doc, None if observed is None else dict(at=1000, facts=gate))
                    self.assertIsNone(p.validate(doc)['recorded_switch_count'])
                    add(doc, 'externally-verified', external(doc))
                    thaw(doc)
                    self.invalid(doc)

    def test_review_2_reconcile_zero_using_previous_build_and_independent_no_execution(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                doc = prepared(target)
                unknown(doc)
                proof = dict(external(doc, rollback=True), switch_count=0, no_switch_ref='independent-zero')
                if not OLD:
                    proof['switched_at'] = None
                add(doc, 'reconciled-not-switched', proof, at=1200)
                result = p.validate(doc)
                self.assertEqual((result['recorded_switch_count'], result['frozen_targets']), (0, list(p.TARGETS)))
                thaw(doc)
                self.assertEqual(p.validate(doc)['frozen_targets'], [])

    def test_review_3_prior_references_cannot_be_reused(self):
        for target in p.TARGETS:
            for field, old_ref in [('batch_ledger', 'timeout'), ('process', 'switch-record'),
                                   ('health', 'source-qa'), ('external', 'source-backup-readback'),
                                   ('save_progress', 'source-rollback-ready'),
                                   ('publisher', 'timeout'), ('pm', 'switch-record')]:
                with self.subTest(target=target, field=field):
                    doc = switched(target)
                    unknown(doc)
                    add(doc, 'externally-verified', external(doc))
                    thaw(doc)
                    proof = (doc['receipts'][-1]['proof']['reviews'] if field in ('publisher', 'pm')
                             else doc['receipts'][-2]['proof']['evidence'])
                    proof[field] = old_ref
                    if field == 'batch_ledger':
                        doc['receipts'][-1]['proof']['reconciliation_ref'] = old_ref
                    self.invalid(doc)

    def test_review_4_and_k06a_to_d_same_artifact_is_not_rollback(self):
        for target in p.TARGETS:
            for case in ('K06a', 'K06b', 'K06c', 'K06d'):
                with self.subTest(target=target, case=case):
                    doc = prepared(target) if case == 'K06c' else switched(target)
                    prior = doc['receipts'][0]['proof']
                    prior['rollback']['artifact_sha256'] = doc['request']['artifact_sha256']
                    if case != 'K06a':
                        prior['rollback'].update(sha=doc['request']['sha'], config_sha256=prior['config_sha256'])
                    if case == 'K06d':
                        add(doc, 'rolled-back', external(doc, rollback=True))
                    self.invalid(doc)

    def test_unknown_with_and_without_snapshot_and_one_switch_recovery(self):
        for target in p.TARGETS:
            for quality, reason in (('good', None), ('missing', 'missing-evidence'), ('unsafe', 'line-unsafe')):
                with self.subTest(target=target, quality=quality):
                    doc = prepared(target)
                    gate = facts(doc)
                    if quality == 'unsafe':
                        gate['lines']['L2']['humans'] = 1
                    snapshot = None if quality == 'missing' else dict(at=1000, facts=gate)
                    unknown(doc, snapshot)
                    waiting = p.validate(doc)
                    self.assertIsNone(waiting['recorded_switch_count'])
                    self.assertEqual(waiting['admission_reason'], reason)
                    self.assertEqual(waiting['admission'], {'good': 'consistent', 'missing': 'unverified',
                                                            'unsafe': 'not-met'}[quality])
                    self.assertEqual(waiting['frozen_targets'], list(p.TARGETS))
                    checked = copy.deepcopy(doc)
                    add(checked, 'externally-verified', external(checked), at=1200)
                    if quality == 'good':
                        self.assertEqual(p.validate(checked)['recorded_switch_count'], 1)
                        thaw(checked)
                        self.assertEqual(p.validate(checked)['resolution'], 'externally-verified')
                        self.assertEqual(p.validate(checked)['frozen_targets'], [])
                        checked['receipts'][-2]['proof']['switched_at'] = 1001
                        self.invalid(checked)
                    else:
                        self.invalid(checked)
                        add(doc, 'switch-anomaly', dict(switch_count=1, switched_at=1000,
                                                         ledger_ref='independent-one'), at=1100)
                        self.assertTrue(p.validate(doc)['switch_anomaly'])
                    add(doc, 'rolled-back', external(doc, rollback=True), at=1200)
                    result = p.validate(doc)
                    self.assertEqual(result['resolution'], 'rolled-back')
                    self.assertEqual(result['admission_reason'], reason)
                    self.assertEqual(result['switch_anomaly'], quality != 'good')
                    thaw(doc)
                    if quality != 'good':
                        self.invalid(doc)
                    else:
                        self.assertEqual(p.validate(doc)['frozen_targets'], [])

    def test_count_reconciliation_never_invents_zero_or_one(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                doc = switched(target)
                unknown(doc)
                bad = copy.deepcopy(doc)
                add(bad, 'reconciled-not-switched', dict(external(bad, rollback=True), switch_count=0,
                                                         switched_at=None, no_switch_ref='independent-zero'))
                self.invalid(bad)
                add(doc, 'switch-anomaly', dict(switch_count=2, switched_at=None, ledger_ref='independent-two'))
                result = p.validate(doc)
                self.assertEqual((result['recorded_switch_count'], result['frozen_targets']), (2, list(p.TARGETS)))
                add(doc, 'rolled-back', dict(external(doc, rollback=True), switch_count=2, switched_at=None))
                self.assertEqual(p.validate(doc)['recorded_switch_count'], 2)
                thaw(doc)
                self.invalid(doc)
                zero = prepared(target)
                unknown(zero)
                add(zero, 'reconciled-not-switched', dict(external(zero, rollback=True), switch_count=0,
                                                          switched_at=None, no_switch_ref='timeout'))
                self.invalid(zero)
                zero['receipts'][-1]['proof']['no_switch_ref'] = 'independent-zero'
                zero['receipts'][-1]['proof']['running']['config_sha256'] = '9' * 64
                self.invalid(zero)

    def test_n07_verified_then_fault_preserves_history_and_recovers_after_window(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                doc = switched(target)
                add(doc, 'externally-verified', external(doc), at=1001)
                add(doc, 'post-verification-fault', dict(incident_ref='late-fault'), at=1100)
                status = p.validate(doc)
                self.assertEqual((status['recorded_switch_count'], status['frozen_targets']), (1, list(p.TARGETS)))
                add(doc, 'rollback-unverified', dict(incident_ref='recovery-awaiting-proof'), at=1101)
                proof = external(doc, rollback=True)
                proof['evidence'] = {k: 'late-' + r for k, r in proof['evidence'].items()}
                add(doc, 'rolled-back', proof, at=1200)
                self.assertEqual(p.validate(doc)['resolution'], 'rolled-back')
                thaw(doc)
                self.assertEqual(p.validate(doc)['recorded_switch_count'], 1)
                self.assertEqual(p.validate(doc)['frozen_targets'], [])
                self.assertEqual(doc['receipts'][2]['stage'], 'externally-verified')
                doc['receipts'][-2]['stage'] = 'externally-verified'
                self.invalid(doc)
        for status in ('fault', 'unresolved', 'rolled-back', None):
            with self.subTest(preview=status):
                doc = switched('5150')
                observed = doc['receipts'][-1]['proof']['preview']
                observed['status'] = None if status is None else dict(observed['status'], result=status)
                self.invalid(doc)

    def test_n10_n15_and_window_boundaries(self):
        for target in p.TARGETS:
            for key, value, allowed in [('opened_at', 900, True), ('opened_at', 901, False),
                                        ('closes_at', 1000, True), ('closes_at', 999, False),
                                        ('batch', 'different-batch', False)]:
                with self.subTest(target=target, field=key, value=value):
                    doc = switched(target)
                    doc['receipts'][0]['proof']['window'][key] = value
                    if allowed:
                        self.assertEqual(p.validate(doc)['recorded_switch_count'], 1)
                    else:
                        self.invalid(doc)
            doc = switched(target)
            doc['receipts'][0]['proof']['window'] = None
            self.invalid(doc)
            # N15: a one-year-old preparation, with the current window and a fresh line/preview sample.
            doc = switched(target)
            year = 31_536_000
            first, last = doc['receipts']
            last['at'] += year
            gate = last['proof']
            for sample in gate['lines'].values():
                sample['at'] += year
            if target == '5150':
                gate['preview']['at'] += year
                gate['preview']['status']['at'] += year
            window = first['proof']['window']
            for key in ('opened_at', 'closes_at'):
                window[key] += year
            self.invalid(doc)
        for at, allowed in ((1, False), (898, False), (899, True), (1000, True), (1001, False)):
            with self.subTest(preview_at=at):
                doc = switched('5150')
                doc['receipts'][-1]['proof']['preview']['at'] = at
                if allowed:
                    self.assertEqual(p.validate(doc)['recorded_switch_count'], 1)
                else:
                    self.invalid(doc)
        doc = switched('5150')
        doc['receipts'][-1]['proof']['preview']['status']['at'] = 999
        self.invalid(doc)

    def test_missing_reasons_and_independent_sources(self):
        for target in p.TARGETS:
            for key, value, reason in [('coordination', None, 'missing-evidence'),
                                       ('risk_gate', None, 'missing-evidence'),
                                       ('authorization', None, 'missing-evidence'),
                                       ('coordination', dict(result='busy', ref='busy'), 'attempt-conflict'),
                                       ('risk_gate', dict(result='denied', ref='risk-denied'), 'unauthorized'),
                                       ('login_protection', dict(held='not-held', sessions=0,
                                                                 ref='not-held'), 'line-unsafe'),
                                       ('line_status_ref', 'formal-manifest' if target == '5150' else 'preview-manifest',
                                       'missing-evidence')]:
                with self.subTest(target=target, key=key):
                    doc = prepared(target)
                    gate = facts(doc)
                    gate[key] = value
                    add(doc, 'rejected', dict(facts=gate, no_switch_ref='no-switch', reason=reason))
                    result = p.validate(doc)
                    self.assertEqual((result['reason'], result['recorded_switch_count']), (reason, 0))
                    doc['receipts'][-1]['proof']['no_switch_ref'] = gate['manifest']['ref']
                    self.invalid(doc)
        doc = switched('5150')
        gate = doc['receipts'][-1]['proof']
        gate['preview_manifest']['ref'] = gate['manifest']['ref']
        self.invalid(doc)
