"""Synthetic two-target regressions for review-6497181766 and Y02/03/08."""
import copy
import itertools
import unittest

from test_preflight import add, external, facts, fixture, p, prepared, refs, switched

OLD = p.VERSION.endswith('-3')  # Same assertions, only draft-3 wire limitations are adapted.


def snapshot_facts(doc, when, *, fresh=False):
    result = facts(doc)
    result['lines'] = {line: dict(at=when - 1, humans=0) for line in result['expected_lines']}
    if doc['version'] == 'release-preflight-draft-6' and doc['receipts']:
        last = doc['receipts'][-1]['at']
        if when in (last, last + 1):
            result['lines'] = {line: dict(at=last, humans=0) for line in result['expected_lines']}
            result['line_order'] = dict(lines=result['expected_lines'].copy(),
                                        ref='line-order-new' if fresh else 'line-order-first')
    if doc['request']['target'] == '5150':
        result['preview']['status']['at'] = when
        if fresh:
            result['preview']['status']['ref'] += '-new'
    if fresh:
        for role in ('coordination', 'preparation_rechecked', 'latest_head', 'login_protection'):
            result[role]['ref'] += '-new'
        for key in ('inventory_ref', 'line_status_ref'):
            result[key] += '-new'
    return result


def checked_then_unknown(target, when, *, order=False, checked_at=1080, unknown_at=1100):
    doc = prepared(target)
    doc['receipts'][0]['at'] = 1000
    doc['receipts'][0]['proof']['window']['closes_at'] = 1120
    add(doc, 'checked-not-switched', snapshot_facts(doc, checked_at), at=checked_at)
    snapshot = dict(at=when, facts=snapshot_facts(doc, when, fresh=True))
    if order and not OLD:
        snapshot['order_ref'] = 'independent-order'
    add(doc, 'outcome-unknown', dict(incident_ref='lost-contact', admission=snapshot), at=unknown_at)
    return doc


def reconcile(doc, *, rolled_back=False, when):
    add(doc, 'rolled-back' if rolled_back else 'externally-verified',
        dict(external(doc, rollback=rolled_back), switched_at=when), at=1200)


def thaw(doc):
    add(doc, 'freeze-released', dict(reconciliation_ref=doc['receipts'][-1]['proof']['evidence']['batch_ledger'],
                                    reviews=dict(publisher='publisher-review', pm='pm-review')), at=1300)


def early_loss(target, *, sealed=True):
    doc = fixture(target)
    previous = dict(target=target, batch=doc['request']['batch'], sealed_at=900, ref='preserved-original',
                    build=prepared(target)['receipts'][0]['proof']['rollback'])
    proof = dict(incident_ref='lost-contact', admission=None)
    if sealed and not OLD:
        proof['previous_build'] = previous
    add(doc, 'outcome-unknown', proof, at=1000)
    return doc, previous


def recovered(doc, previous, n=0):
    proof = dict(running=previous['build'].copy(), switch_count=n,
                 switched_at=990 if n == 1 else None, evidence=refs(p.RUN))
    if n == 0:
        proof['no_switch_ref'] = 'old-process-never-replaced'
    add(doc, 'reconciled-not-switched' if n == 0 else 'rolled-back', proof, at=9000)


class ReceiptOrderTest(unittest.TestCase):
    def invalid(self, doc):
        with self.assertRaisesRegex(ValueError, '^invalid-contract$'):
            p.validate(doc)

    def test_review_and_qa_1080_no_switch_1050_snapshot_is_not_compliant(self):
        for target, rollback in itertools.product(p.TARGETS, (False, True)):
            with self.subTest(target=target, rollback=rollback):
                doc = checked_then_unknown(target, 1050)
                reconcile(doc, when=1050, rolled_back=rollback)
                thaw(doc)
                self.invalid(doc)

    def test_qa_y02_zero_before_preparation_can_reconcile_then_review(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                doc, previous = early_loss(target)
                result = p.validate(doc)
                self.assertEqual((result['recorded_switch_count'], result['frozen_targets']), (None, list(p.TARGETS)))
                recovered(doc, previous)
                result = p.validate(doc)
                self.assertEqual((result['recorded_switch_count'], result['frozen_targets']), (0, list(p.TARGETS)))
                self.assertEqual(result['admission'], 'unverified')
                doc['receipts'][-1]['at'] = 1200
                thaw(doc)
                self.assertEqual(p.validate(doc)['frozen_targets'], [])

    def test_qa_y03_one_before_preparation_can_rollback_but_not_thaw(self):
        for target, count in itertools.product(p.TARGETS, (1, 2)):
            with self.subTest(target=target, count=count):
                doc, previous = early_loss(target)
                add(doc, 'switch-anomaly', dict(switch_count=count, switched_at=990 if count == 1 else None,
                                                ledger_ref='external-switch-ledger'), at=1200)
                recovered(doc, previous, count)
                result = p.validate(doc)
                self.assertEqual((result['recorded_switch_count'], result['resolution']), (count, 'rolled-back'))
                self.assertEqual((result['admission'], result['switch_anomaly']), ('unverified', True))
                self.assertEqual(result['frozen_targets'], list(p.TARGETS))
                doc['receipts'][-1]['at'] = 1200
                thaw(doc)
                self.invalid(doc)

    def test_qa_y08_independent_decisions_must_not_share_a_reference(self):
        roles = ('authorization', 'coordination', 'risk_gate', 'preparation_rechecked', 'latest_head')
        for target in p.TARGETS:
            self.assertEqual(p.validate(switched(target))['recorded_switch_count'], 1)
            for matching in [roles, *itertools.combinations(roles, 2)]:
                with self.subTest(target=target, matching=matching):
                    doc = switched(target)
                    for role in matching:
                        doc['receipts'][-1]['proof'][role]['ref'] = 'same-assertion'
                    self.invalid(doc)

    def test_snapshot_bounds_and_tied_order(self):
        for target, (when, order, ok) in itertools.product(p.TARGETS, (
                (1079, False, False), (1080, False, False), (1080, True, True), (1081, False, True),
                (1090, False, True), (1099, False, True), (1100, False, False), (1100, True, True),
                (1101, False, False), (1090, True, False))):
            with self.subTest(target=target, when=when, order=order):
                doc = checked_then_unknown(target, when, order=order)
                if ok:
                    reconcile(doc, when=when)
                    thaw(doc)
                    self.assertEqual(p.validate(doc)['frozen_targets'], [])
                else:
                    self.invalid(doc)
        for target in p.TARGETS:
            self.invalid(checked_then_unknown(target, 1080, order=True, unknown_at=1079))
            doc = checked_then_unknown(target, 1080, order=True, unknown_at=1080)
            reconcile(doc, when=1080)
            self.assertEqual(p.validate(doc)['recorded_switch_count'], 1)
            for old_ref in ('lost-contact', 'head-record', 'batch-window'):
                with self.subTest(target=target, old_ref=old_ref):
                    reused = copy.deepcopy(doc)
                    reused['receipts'][2]['proof']['admission']['order_ref'] = old_ref
                    self.invalid(reused)

    def test_contradictory_observation_is_logged_as_anomaly_not_clean_recovery(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                doc = checked_then_unknown(target, 1090)
                add(doc, 'switch-anomaly', dict(switch_count=1, switched_at=1050, ledger_ref='contradiction'), at=1200)
                reconcile(doc, when=1050, rolled_back=True)
                result = p.validate(doc)
                self.assertEqual((result['switch_anomaly'], result['admission']), (True, 'unverified'))
                self.assertEqual(result['frozen_targets'], list(p.TARGETS))
                thaw(doc)
                self.invalid(doc)

    def test_early_previous_build_has_strict_binding_timing_and_independence(self):
        for target in p.TARGETS:
            for field, value in [('target', next(t for t in p.TARGETS if t != target)), ('batch', 'other-batch'),
                                 ('sealed_at', 1000), ('sealed_at', 1001), ('ref', 'lost-contact'),
                                 ('build', dict(sha='d' * 40, artifact_sha256='b' * 64, config_sha256='f' * 64))]:
                with self.subTest(target=target, field=field, value=value):
                    doc, _ = early_loss(target)
                    doc['receipts'][0]['proof']['previous_build'][field] = value
                    self.invalid(doc)
            for count in (0, 1):
                doc, previous = early_loss(target, sealed=False)
                self.assertEqual(p.validate(doc)['frozen_targets'], list(p.TARGETS))
                recovered(doc, previous, count)
                self.invalid(doc)
            doc, previous = early_loss(target)
            recovered(doc, previous)
            doc['receipts'][-1]['proof']['evidence']['process'] = previous['ref']
            self.invalid(doc)
            doc, previous = early_loss(target, sealed=False)
            add(doc, 'rollback-unverified', dict(incident_ref='manual-recovery-unproved', previous_build=previous), at=1001)
            self.invalid(doc)
            doc = checked_then_unknown(target, 1090)
            doc['receipts'][-1]['proof']['previous_build'] = previous
            self.invalid(doc)

    def test_early_previous_build_cannot_stand_in_for_a_prepared_candidate(self):
        for target in p.TARGETS:
            doc, previous = early_loss(target)
            doc['receipts'][0]['proof']['admission'] = dict(at=990, facts=snapshot_facts(doc, 990))
            self.assertEqual(p.validate(doc)['admission_reason'], 'missing-evidence')
            recovered(doc, previous, 1)
            run = doc['receipts'][-1]['proof']
            run['running'] = dict(previous['build'], sha=doc['request']['sha'], artifact_sha256=doc['request']['artifact_sha256'])
            doc['receipts'][-1]['stage'] = 'externally-verified'
            self.invalid(doc)

    def test_qa_y08_business_rejection_retains_reason_and_no_switch(self):
        for target in p.TARGETS:
            doc = prepared(target)
            gate = facts(doc)
            gate['risk_gate']['ref'] = gate['authorization']['ref']
            add(doc, 'rejected', dict(facts=gate, reason='missing-evidence', no_switch_ref='independent-zero'))
            result = p.validate(doc)
            self.assertEqual((result['reason'], result['recorded_switch_count']), ('missing-evidence', 0))
            doc['receipts'][-1]['proof']['no_switch_ref'] = gate['authorization']['ref']
            self.invalid(doc)

    def test_fault_transitions_and_switch_snapshot_are_not_replaceable(self):
        for target in p.TARGETS:
            doc = switched(target)
            unknown = copy.deepcopy(doc)
            add(unknown, 'outcome-unknown', dict(incident_ref='lost-contact', admission=dict(
                at=1001, facts=snapshot_facts(doc, 1001), order_ref='independent-order')), at=1001)
            self.invalid(unknown)
            add(doc, 'externally-verified', external(doc), at=1001)
            add(doc, 'post-verification-fault', dict(incident_ref='late-fault'), at=1001)
            for stage, proof, at in (('externally-verified', dict(external(doc), evidence={k: 'after-' + k.replace('_', '-') for k in p.RUN}), 1001),
                                     ('switch-pending-verification', dict(snapshot_facts(doc, 1001, fresh=True), switch_ref='second-execution'), 1001)):
                with self.subTest(target=target, stage=stage):
                    retry = copy.deepcopy(doc)
                    add(retry, stage, proof, at=at)
                    self.invalid(retry)
            add(doc, 'rollback-unverified', dict(incident_ref='recovery-awaiting-proof'), at=1002)
            add(doc, 'externally-verified', dict(external(doc), evidence={
                k: 'after-' + k.replace('_', '-') for k in p.RUN}), at=1003)
            self.invalid(doc)
            doc = checked_then_unknown(target, 1090)
            reconcile(doc, when=1090)
            thaw(doc)
            add(doc, 'post-verification-fault', dict(incident_ref='late-fault'), at=1301)
            state = p.validate(doc)
            self.assertEqual((state['recorded_switch_count'], state['frozen_targets']), (1, list(p.TARGETS)))

    def test_preview_matching_pair_cannot_both_target_the_wrong_release(self):
        for key, bad in (('target', '5150'), ('batch', 'other-batch'), ('sha', '3' * 40)):
            with self.subTest(key=key):
                doc = switched('5150')
                gate = doc['receipts'][-1]['proof']
                gate['preview_manifest']['request'][key] = gate['preview']['request'][key] = bad
                self.invalid(doc)


if __name__ == '__main__':
    unittest.main()
