"""Synthetic Y09 regressions; QA frozen expectations are maintained separately."""
import copy
import itertools
import unittest

from test_preflight import add, external, facts, p, prepared, switched
from test_receipt_order import reconcile, recovered, snapshot_facts, thaw

FIXED = [('authorization', 'ref'), ('risk_gate', 'ref'), ('manifest', 'ref')]
TRIAL = [('preview_manifest', 'ref'), *[('preview', 'evidence', k, 'ref')
                                         for k in ('process', 'health', 'external', 'experience')]]
DYNAMIC = [(k, 'ref') for k in ('coordination', 'preparation_rechecked', 'latest_head', 'login_protection')]
DYNAMIC += [('inventory_ref',), ('line_status_ref',)]


def paths(target):
    return (FIXED + (TRIAL if target == '5150' else []),
            DYNAMIC + ([('preview', 'status', 'ref')] if target == '5150' else []))


def get(node, path):
    for key in path:
        node = node[key]
    return node


def set_value(node, path, value):
    get(node, path[:-1])[path[-1]] = value


def sampled(doc, at, *, refresh):
    proof = snapshot_facts(doc, at)
    if refresh:
        for path in paths(doc['request']['target'])[1]:
            set_value(proof, path, 'fresh-' + get(proof, path))
    return proof


def next_receipt(doc, proof, mode, at=1000):
    if mode == 'unknown':
        snapshot = dict(at=at, facts=proof, order_ref='new-order')
        add(doc, 'outcome-unknown', dict(incident_ref='new-loss', admission=snapshot), at=at)
    elif mode == 'switch':
        add(doc, 'switch-pending-verification', dict(proof, switch_ref='new-switch'), at=at)
    else:
        add(doc, 'checked-not-switched', proof, at=at)


def y09_minimal(target):
    doc = prepared(target)
    proof = facts(doc)
    proof['authorization']['ref'] = doc['receipts'][0]['proof']['evidence']['exact_head_review']
    next_receipt(doc, proof, 'unknown')
    reconcile(doc, when=1000)
    thaw(doc)
    return doc


class ReferenceHistoryTest(unittest.TestCase):
    def invalid(self, doc):
        with self.assertRaisesRegex(ValueError, '^invalid-contract$'):
            p.validate(doc)

    def rejected_reuse(self, doc, proof, mode):
        probe = copy.deepcopy(doc)
        next_receipt(probe, proof, mode)
        if mode == 'unknown':
            result = p.validate(probe)
            self.assertEqual((result['admission_reason'], result['admission'], result['frozen_targets']),
                             ('missing-evidence', 'unverified', list(p.TARGETS)))
            reconcile(probe, when=1000)
        self.invalid(probe)
        add(doc, 'rejected', dict(facts=proof, reason='missing-evidence', no_switch_ref='independent-zero'))
        result = p.validate(doc)
        self.assertEqual((result['reason'], result['recorded_switch_count']), ('missing-evidence', 0))

    def test_y09_minimal_full_outcome_cannot_thaw(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                self.invalid(y09_minimal(target))

    def test_y09_each_preparation_reference_and_group_cannot_become_admission(self):
        for target, mode in itertools.product(p.TARGETS, ('check', 'switch', 'unknown')):
            fixed, dynamic = paths(target)
            probe = prepared(target)
            prior = list(probe['receipts'][0]['proof']['evidence'].values()) + ['batch-window']
            roles = fixed + dynamic
            single = [((role, old),) for role, old in itertools.product(roles, prior)]
            full = tuple(zip(FIXED + DYNAMIC, prior, strict=True))
            for roles_and_values in [*single, full]:
                with self.subTest(target=target, mode=mode, reuse=roles_and_values):
                    doc = prepared(target)
                    proof = sampled(doc, 1000, refresh=False)
                    for role, old in roles_and_values:
                        set_value(proof, role, old)
                    self.rejected_reuse(doc, proof, mode)

    def test_checked_reuse_only_fixed_same_value_and_fresh_dynamic_even_in_same_second(self):
        for target, mode in itertools.product(p.TARGETS, ('switch', 'unknown')):
            _, dynamic = paths(target)
            doc = prepared(target)
            first = sampled(doc, 1000, refresh=False)
            next_receipt(doc, first, 'check')
            second = sampled(doc, 1000, refresh=True)
            good = copy.deepcopy(doc)
            next_receipt(good, second, mode)
            if mode == 'unknown':
                reconcile(good, when=1000)
                thaw(good)
            self.assertEqual(p.validate(good)['admission'], 'consistent')
            for stale in [*((role,) for role in dynamic), dynamic]:
                with self.subTest(target=target, mode=mode, stale=stale):
                    bad = copy.deepcopy(second)
                    for role in stale:
                        set_value(bad, role, get(first, role))
                    self.rejected_reuse(copy.deepcopy(doc), bad, mode)
            bad = copy.deepcopy(second)
            bad['authorization']['ref'], bad['risk_gate']['ref'] = (
                bad['risk_gate']['ref'], bad['authorization']['ref'])
            self.rejected_reuse(copy.deepcopy(doc), bad, mode)

    def test_history_is_not_just_the_previous_receipt(self):
        for target, mode in itertools.product(p.TARGETS, ('switch', 'unknown')):
            doc = prepared(target)
            next_receipt(doc, sampled(doc, 999, refresh=False), 'check', at=999)
            second = sampled(doc, 1000, refresh=True)
            second['authorization']['ref'] = doc['receipts'][0]['proof']['window']['ref']
            with self.subTest(target=target, mode=mode):
                self.rejected_reuse(doc, second, mode)

    def test_fixed_content_and_binding_must_not_change_under_same_id(self):
        for target, mode in itertools.product(p.TARGETS, ('switch', 'unknown')):
            changes = ['risk'] + (['trial-time', 'trial-artifact'] if target == '5150' else [])
            for what in changes:
                with self.subTest(target=target, mode=mode, what=what):
                    doc = prepared(target)
                    next_receipt(doc, sampled(doc, 1000, refresh=False), 'check')
                    second = sampled(doc, 1000, refresh=True)
                    if what == 'risk':
                        second['risk_gate']['result'] = 'approved'
                    elif what == 'trial-time':
                        second['preview']['at'] += 1
                    else:
                        for role in ('preview', 'preview_manifest'):
                            second[role]['request']['artifact_sha256'] = '2' * 64
                    self.rejected_reuse(copy.deepcopy(doc), second, mode)
                    # New evidence IDs may legitimately attest to the new facts.
                    for role in paths(target)[0]:
                        set_value(second, role, 'fresh-' + get(second, role))
                    next_receipt(doc, second, mode)
                    self.assertEqual(p.validate(doc)['admission'], 'consistent')

    def test_y09_preserves_explicit_reason_priority(self):
        for target in p.TARGETS:
            for field, value, reason in [('authorization', 'denied', 'unauthorized'),
                                         ('coordination', 'busy', 'attempt-conflict')]:
                doc = prepared(target)
                proof = facts(doc)
                proof['risk_gate']['ref'] = 'batch-window'
                proof[field]['result'] = value
                add(doc, 'rejected', dict(facts=proof, reason=reason, no_switch_ref='independent-zero'))
                self.assertEqual(p.validate(doc)['reason'], reason)

    def test_y09_unknown_can_recover_zero_or_keep_anomalous_rollback_frozen(self):
        for target, n in itertools.product(p.TARGETS, (0, 1)):
            doc = y09_minimal(target)
            del doc['receipts'][-2:]
            previous = dict(build=doc['receipts'][0]['proof']['rollback'])
            recovered(doc, previous, n=n)
            doc['receipts'][-1]['at'] = 1200
            result = p.validate(doc)
            self.assertEqual((result['recorded_switch_count'], result['admission_reason'],
                              result['switch_anomaly'], result['frozen_targets']),
                             (n, 'missing-evidence', bool(n), list(p.TARGETS)))
            thaw(doc)
            if n:
                self.invalid(doc)
            else:
                self.assertEqual(p.validate(doc)['frozen_targets'], [])

    def test_review_direct_unverified_rollback_cannot_thaw(self):
        for target in p.TARGETS:
            doc = prepared(target)
            add(doc, 'outcome-unknown', dict(incident_ref='new-loss', admission=None))
            reconcile(doc, when=1000, rolled_back=True)
            self.assertTrue(p.validate(doc)['switch_anomaly'])
            thaw(doc)
            self.invalid(doc)

    def test_review_receipt_time_cannot_go_back(self):
        for target in p.TARGETS:
            doc = switched(target)
            add(doc, 'outcome-unknown', dict(incident_ref='new-loss', admission=None), at=999)
            self.invalid(doc)

    def test_review_anomaly_count_cannot_decrease(self):
        for target in p.TARGETS:
            doc = prepared(target)
            add(doc, 'outcome-unknown', dict(incident_ref='new-loss', admission=None))
            add(doc, 'switch-anomaly', dict(ledger_ref='first-count', switch_count=3, switched_at=None))
            add(doc, 'rollback-unverified', dict(incident_ref='unproved-rollback'))
            add(doc, 'switch-anomaly', dict(ledger_ref='later-count', switch_count=2, switched_at=None))
            self.invalid(doc)

    def test_review_fault_after_zero_thaw_is_external_not_a_verification_fault(self):
        for target in p.TARGETS:
            doc = prepared(target)
            add(doc, 'outcome-unknown', dict(incident_ref='new-loss', admission=None))
            recovered(doc, dict(build=doc['receipts'][0]['proof']['rollback']))
            doc['receipts'][-1]['at'] = 1200
            thaw(doc)
            add(doc, 'post-verification-fault', dict(incident_ref='new-fault'), at=1301)
            self.invalid(doc)

    def test_review_run_cannot_observe_a_future_switch(self):
        for target in p.TARGETS:
            doc = prepared(target)
            add(doc, 'outcome-unknown', dict(incident_ref='new-loss', admission=None))
            add(doc, 'rolled-back', dict(external(doc, rollback=True), switched_at=1002), at=1001)
            self.invalid(doc)
