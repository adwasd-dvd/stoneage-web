"""Draft-6 admission cutoff; all times and references are synthetic."""
import copy
import itertools
import unittest

from test_preflight import add, external, p, prepared, switched
from test_receipt_order import reconcile, recovered, thaw
from test_reference_history import next_receipt, sampled


def checked(target):
    doc = prepared(target)
    doc['receipts'][0]['proof']['window']['closes_at'] = 1120
    first = sampled(doc, 1080, refresh=False)
    first['lines']['L1']['at'] = 1076
    next_receipt(doc, first, 'check', 1080)
    return doc


def next_facts(doc, at, samples, covered=None):
    proof = sampled(doc, at, refresh=True)
    proof.pop('line_order', None)
    for sample, time in zip(proof['lines'].values(), samples):
        sample['at'] = time
    if covered is not None:
        proof['line_order'] = dict(lines=covered, ref='second-line-order')
    return proof


class ResamplingTest(unittest.TestCase):
    def invalid(self, doc):
        with self.assertRaisesRegex(ValueError, '^invalid-contract$'):
            p.validate(doc)

    def expect(self, doc, proof, reason, *, when=1085, loss=None):
        modes = ('check', 'switch') if doc['receipts'][-1]['stage'] == 'prepared' else ('switch',)
        for mode in modes:
            probe = copy.deepcopy(doc)
            next_receipt(probe, copy.deepcopy(proof), mode, when)
            if reason is None:
                self.assertEqual(p.validate(probe)['claimed_stage'], probe['receipts'][-1]['stage'])
            else:
                self.invalid(probe)
        probe = copy.deepcopy(doc)
        next_receipt(probe, copy.deepcopy(proof), 'unknown', when)
        if loss is not None:
            last = probe['receipts'][-1]
            last['at'] = loss
            if when not in (doc['receipts'][-1]['at'], loss):
                del last['proof']['admission']['order_ref']
        result = p.validate(probe)
        self.assertEqual((result['admission_reason'], result['admission'], result['recorded_switch_count'],
                          result['frozen_targets']),
                         (reason, {None: 'consistent', 'missing-evidence': 'unverified'}.get(reason, 'not-met'),
                          None, list(p.TARGETS)))
        if reason is not None:
            refused = copy.deepcopy(doc)
            add(refused, 'rejected', dict(facts=proof, reason=reason, no_switch_ref='independent-zero'), when)
            result = p.validate(refused)
            self.assertEqual((result['reason'], result['recorded_switch_count']), (reason, 0))

    def test_old_sample_new_reference_and_exact_limits(self):
        cases = [((1076, 1084), None, 'line-unsafe'), ((1076, 1076), None, 'line-unsafe'),
                 ((1086, 1085), None, 'line-unsafe'), ((1085, 1085), None, None),
                 ((1080, 1084), None, 'missing-evidence'), ((1080, 1084), ['L1'], None),
                 ((1080, 1080), ['L1'], 'missing-evidence'), ((1080, 1080), ['L1', 'L2'], None),
                 ((1080, 1080), ['L1', 'L1'], 'missing-evidence'),
                 ((1080, 1084), ['L2'], 'missing-evidence'), ((1080, 1084), ['L1', 'L2'], 'missing-evidence'),
                 ((1084, 1084), None, None)]
        for target, (samples, covered, reason) in itertools.product(p.TARGETS, cases):
            with self.subTest(target=target, samples=samples, covered=covered):
                doc = checked(target)
                self.expect(doc, next_facts(doc, 1085, samples, covered), reason, loss=1100)

    def test_age_bound_and_previous_receipt_both_apply(self):
        for target, first in itertools.product(p.TARGETS, (True, False)):
            doc = checked(target)
            if first:
                doc['receipts'] = doc['receipts'][:1]
                doc['receipts'][0]['at'] = 1080
            for when, samples, order, reason in (
                    (1085, (1079, 1085), None, 'line-unsafe'),
                    (1090, (1080, 1090), ['L1'], None),
                    (1091, (1080, 1091), ['L1'], 'line-unsafe'),
                    (1091, (1081, 1091), None, None),
                    (1080, (1080, 1080), ['L1', 'L2'], None),
                    (1080, (1080, 1080), None, 'missing-evidence')):
                with self.subTest(target=target, first=first, when=when, samples=samples, order=order):
                    self.expect(doc, next_facts(doc, when, samples, order), reason, when=when, loss=1105)

    def test_same_second_order_is_dynamic_independent_and_preserves_reasons(self):
        for target in p.TARGETS:
            doc = checked(target)
            prior = doc['receipts'][-1]['proof']
            tied = next_facts(doc, 1085, (1080, 1085), ['L1'])
            for conflicting in (prior['line_status_ref'], tied['line_status_ref'], 'batch-window'):
                bad = copy.deepcopy(tied)
                bad['line_order']['ref'] = conflicting
                self.expect(doc, bad, 'missing-evidence')
            prior['line_order'] = dict(lines=['L1', 'L2'], ref='first-line-order')
            doc['receipts'][0]['at'] = 1080
            for sample in prior['lines'].values():
                sample['at'] = 1080
            bad = copy.deepcopy(tied)
            bad['line_order']['ref'] = 'first-line-order'
            self.expect(doc, bad, 'missing-evidence')
            self.expect(doc, tied, None)
            for role in ('new-order', 'new-loss'):
                probe, proof = copy.deepcopy(doc), copy.deepcopy(tied)
                proof['line_order']['ref'] = role
                next_receipt(probe, proof, 'unknown', 1085)
                self.assertEqual(p.validate(probe)['admission_reason'], 'missing-evidence')
            for role, value, reason in (('authorization', 'denied', 'unauthorized'),
                                        ('coordination', 'busy', 'attempt-conflict')):
                explicit = next_facts(doc, 1085, (1080, 1085))
                explicit[role]['result'] = value
                self.expect(doc, explicit, reason)

    def test_unknown_uses_snapshot_time_and_allows_independent_recovery(self):
        for target, n in itertools.product(p.TARGETS, (0, 1)):
            doc = checked(target)
            bad = next_facts(doc, 1085, (1076, 1085))
            add(doc, 'outcome-unknown', dict(incident_ref='new-loss', admission=dict(at=1085, facts=bad)), 1100)
            self.assertIsNone(p.validate(doc)['recorded_switch_count'])
            false_success = copy.deepcopy(doc)
            reconcile(false_success, when=1085)
            self.invalid(false_success)
            if n:
                reconcile(doc, when=1085, rolled_back=True)
            else:
                recovered(doc, dict(build=doc['receipts'][0]['proof']['rollback']))
                doc['receipts'][-1]['at'] = 1200
            result = p.validate(doc)
            self.assertEqual((result['recorded_switch_count'], result['admission_reason'],
                              result['switch_anomaly'], result['frozen_targets']),
                             (n, 'line-unsafe', bool(n), list(p.TARGETS)))
            thaw(doc)
            if n:
                self.invalid(doc)
            else:
                self.assertEqual(p.validate(doc)['frozen_targets'], [])

    def test_post_fault_reswitch_has_no_other_gate_failure(self):
        for target in p.TARGETS:
            doc = switched(target)
            switch = doc['receipts'][-1]['proof']
            add(doc, 'externally-verified', external(doc), 1001)
            add(doc, 'post-verification-fault', dict(incident_ref='fault'), 1001)
            second = next_facts(doc, 1001, (1001, 1001), ['L1', 'L2'])
            receipt = dict(second, switch_ref='new-switch')
            self.assertIsNone(p.admit(receipt, doc['request'], 1001, 1001,
                                      doc['receipts'][0]['proof'], 900,
                                      set().union(*(p.record_refs(r['proof']) for r in doc['receipts'])),
                                      dict(p.fixed_evidence(switch)), switched=True))
            add(doc, 'switch-pending-verification', receipt, 1001)
            self.invalid(doc)

    def test_preview_four_proofs_reuse_is_per_role_and_binding(self):
        roles = ('process', 'health', 'external', 'experience')
        for role in roles:
            doc = checked('5150')
            good = next_facts(doc, 1085, (1084, 1085))
            for other in roles:
                if other != role:
                    good['preview']['evidence'][other]['ref'] += '-new'
            self.expect(doc, good, None)
            changed = copy.deepcopy(good)
            changed['preview_manifest']['ref'] += '-new'
            for key in ('preview', 'preview_manifest'):
                changed[key]['request']['artifact_sha256'] = '2' * 64
            self.expect(doc, changed, 'missing-evidence')
            changed['preview']['evidence'][role]['ref'] += '-new'
            self.expect(doc, changed, None)
        doc = checked('5150')
        bad = next_facts(doc, 1085, (1084, 1085))
        evidence = bad['preview']['evidence']
        evidence['process']['ref'], evidence['health']['ref'] = evidence['health']['ref'], evidence['process']['ref']
        self.expect(doc, bad, 'missing-evidence')
