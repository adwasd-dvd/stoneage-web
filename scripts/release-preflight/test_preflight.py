"""All IDs, times, digests and evidence in these fixtures are synthetic."""
import copy
import json
import subprocess
import sys
import unittest
from pathlib import Path

import preflight as p


def fixture(target='7640'):
    req = dict(target=target, batch='synthetic-1', sha='a' * 40, artifact_sha256='b' * 64)
    return dict(version=p.VERSION, request=req, receipts=[])


def add(doc, stage, proof, at=1000):
    doc['receipts'].append(dict(request=doc['request'].copy(), stage=stage, at=at, proof=proof))


def refs(keys):
    return {k: 'source-' + k.replace('_', '-') for k in keys}


def prepared(target='7640'):
    doc = fixture(target)
    proof = dict(evidence=refs(p.PREPARE), tests=dict(completed=11, failed=0, skipped=1),
                 window=dict(batch=doc['request']['batch'], opened_at=899, closes_at=1001, ref='batch-window'),
                 config_sha256='c' * 64, rollback=dict(sha='d' * 40, artifact_sha256='e' * 64,
                                                       config_sha256='f' * 64))
    add(doc, 'prepared', proof, at=900)
    return doc


def facts(doc):
    req = doc['request']
    proof = dict(authorization=dict(result='authorized', ref='publisher-record'),
                 coordination=dict(result='clear', ref='ledger-snapshot'),
                 risk_gate=dict(result='routine', ref='risk-record'),
                 preparation_rechecked=dict(result='met', ref='recheck-record'),
                 latest_head=dict(sha=req['sha'], ref='head-record'),
                 manifest=dict(request=req.copy(), ref='formal-manifest' if req['target'] == '5150'
                               else 'preview-manifest'), expected_lines=['L1', 'L2'],
                 inventory_ref='inventory-record', line_status_ref='line-record',
                 login_protection=dict(held='held', sessions=0,
                                                                         ref='login-record'),
                 lines={'L1': dict(at=990, humans=0), 'L2': dict(at=999, humans=0)})
    if req['target'] == '5150':
        preview = dict(req, target='7640', artifact_sha256='1' * 64)
        proof['preview_manifest'] = dict(request=preview.copy(), ref='preview-manifest')
        proof['preview'] = dict(request=preview, at=950,
                                status=dict(at=1000, result='verified', ref='preview-ledger'),
                                evidence={k: dict(result='met', ref='preview-' + k) for k in
                                          ('process', 'health', 'external', 'experience')})
    return proof


def switched(target='7640'):
    doc = prepared(target)
    add(doc, 'switch-pending-verification', dict(facts(doc), switch_ref='switch-record'))
    return doc


def external(doc, rollback=False):
    prepared_proof = doc['receipts'][0]['proof']
    running = (prepared_proof['rollback'].copy() if rollback else
               dict(sha=doc['request']['sha'], artifact_sha256=doc['request']['artifact_sha256'],
                    config_sha256=prepared_proof['config_sha256']))
    return dict(running=running, switch_count=1, switched_at=1000, evidence=refs(p.RUN))


class ContractTest(unittest.TestCase):
    def invalid(self, doc):
        with self.assertRaisesRegex(ValueError, '^invalid-contract$'):
            p.validate(doc)

    def verdict(self, doc, stage, *, reason=None, count=0, frozen=False):
        result = p.validate(doc)
        for key, value in dict(claimed_stage=stage, reason=reason, recorded_switch_count=count,
                               frozen_targets=list(p.TARGETS) if frozen else []).items():
            self.assertEqual(result[key], value, key)

    def test_request_is_fixed_tuple_only(self):
        self.verdict(fixture(), 'request-only')
        for key, value in [('target', 'main'), ('sha', 'a' * 39), ('batch', '../x'),
                           ('artifact_sha256', None), ('command', 'x'), ('path', 'x'),
                           ('env', {}), ('credential', 'x'), ('authorized', True)]:
            with self.subTest(key=key):
                doc = fixture()
                doc['request'][key] = value
                self.invalid(doc)

    def test_preparation_does_not_claim_empty_lines_or_switch(self):
        doc = prepared()
        self.verdict(doc, 'prepared')
        proof = facts(doc)
        add(doc, 'checked-not-switched', proof)
        self.verdict(doc, 'checked-not-switched')
        add(doc, 'switch-pending-verification', dict(proof, switch_ref='switched'), at=1001)
        self.invalid(doc)  # Recheck the lines again for the actual switch time.
        for key in p.PREPARE:
            with self.subTest(key=key):
                doc = prepared()
                del doc['receipts'][0]['proof']['evidence'][key]
                self.invalid(doc)
        doc = prepared()
        doc['receipts'][0]['proof']['tests']['failed'] = 1
        self.invalid(doc)

    def test_rejection_must_be_derived_and_must_record_no_switch(self):
        examples = [('authorization', dict(result='denied', ref='deny'), 'unauthorized'),
                    ('latest_head', dict(sha='f' * 40, ref='updated'), 'wrong-head'),
                    ('inventory_ref', None, 'line-unsafe'),
                    ('coordination', dict(result='frozen', ref='both-hold'), 'attempt-conflict'),
                    ('preparation_rechecked', None, 'missing-evidence'),
                    ('preview', None, 'preview-unverified')]
        for field, value, reason in examples:
            for target in (('5150',) if field == 'preview' else p.TARGETS):
                with self.subTest(field=field, target=target):
                    doc = prepared(target)
                    proof = facts(doc)
                    proof[field] = value
                    add(doc, 'rejected', dict(facts=proof, reason=reason, no_switch_ref='no-switch'))
                    self.verdict(doc, 'rejected', reason=reason, frozen=field == 'coordination')
                    decision = doc['receipts'][-1]['proof']
                    decision['reason'] = 'made-up'
                    self.invalid(doc)
                    decision.clear()
                    decision['reason'] = reason
                    self.invalid(doc)
        doc = prepared()
        add(doc, 'rejected', dict(facts=facts(doc), reason='unauthorized', no_switch_ref='no-switch'))
        self.invalid(doc)

    def test_switch_needs_every_gate_and_current_head(self):
        self.verdict(switched(), 'switch-pending-verification', count=1)
        for key in p.GATE | {'switch_ref'}:
            with self.subTest(key=key):
                doc = switched()
                del doc['receipts'][-1]['proof'][key]
                self.invalid(doc)
        for key, decision in [('authorization', None), ('risk_gate', None),
                              ('coordination', dict(result='busy', ref='busy')),
                              ('latest_head', dict(sha='c' * 40, ref='other-head')),
                              ('login_protection', dict(held='held', sessions=1, ref='pending-login')),
                              ('preparation_rechecked', dict(result='not-met', ref='stale-prep'))]:
            with self.subTest(key=key):
                doc = switched()
                doc['receipts'][-1]['proof'][key] = decision
                self.invalid(doc)

    def test_every_line_must_be_named_current_and_empty(self):
        for sample in ({'at': 969, 'humans': 0}, {'at': 1001, 'humans': 0},
                       {'at': 999, 'humans': 1}, {'at': 999, 'humans': None},
                       {'at': 999, 'humans': False}, None):
            with self.subTest(sample=sample):
                doc = switched()
                lines = doc['receipts'][-1]['proof']['lines']
                if sample is None:
                    del lines['L2']
                else:
                    lines['L2'] = sample
                self.invalid(doc)
        for expected in (['L1', 'L1', 'L2'], ['L1'], ['L1', 'L2', 'L3']):
            doc = switched()
            doc['receipts'][-1]['proof']['expected_lines'] = expected
            self.invalid(doc)

    def test_manifest_binds_all_four_fields_independently(self):
        for target in p.TARGETS:
            for key, value in [('target', '5150' if target == '7640' else '7640'), ('batch', 'other'),
                               ('sha', 'c' * 40), ('artifact_sha256', 'd' * 64)]:
                with self.subTest(target=target, key=key):
                    doc = switched(target)
                    proof = doc['receipts'][-1]['proof']
                    proof['manifest']['request'][key] = value
                    self.invalid(doc)
                    del proof['switch_ref']
                    doc['receipts'].pop()
                    reason = 'wrong-head' if key == 'sha' else 'manifest-mismatch'
                    add(doc, 'rejected', dict(facts=proof, reason=reason, no_switch_ref='no-switch'))
                    self.verdict(doc, 'rejected', reason=reason)

    def test_live_must_bind_the_separate_preview_manifest_and_observation(self):
        self.verdict(switched('5150'), 'switch-pending-verification', count=1)
        for key, value in [('target', '5150'), ('batch', 'other'), ('sha', 'c' * 40),
                           ('artifact_sha256', 'b' * 64)]:
            for field in ('preview', 'preview_manifest'):
                with self.subTest(field=field, key=key):
                    doc = switched('5150')
                    doc['receipts'][-1]['proof'][field]['request'][key] = value
                    self.invalid(doc)
        for key in ('preview', 'preview_manifest'):
            doc = switched('5150')
            del doc['receipts'][-1]['proof'][key]
            self.invalid(doc)
        doc = switched('5150')
        proof = doc['receipts'][-1]['proof']
        proof['preview']['evidence']['experience']['result'] = 'not-met'
        self.invalid(doc)
        del proof['switch_ref']
        doc['receipts'].pop()
        add(doc, 'rejected', dict(facts=proof, reason='preview-unverified', no_switch_ref='no-switch'))
        self.verdict(doc, 'rejected', reason='preview-unverified')

    def test_running_evidence_and_rollback_match_the_frozen_build(self):
        for stage in ('externally-verified', 'rolled-back'):
            doc = switched()
            proof = external(doc, rollback=stage == 'rolled-back')
            add(doc, stage, proof, at=1001)
            self.verdict(doc, stage, count=1)
            for key in proof['running']:
                with self.subTest(stage=stage, key=key):
                    changed = copy.deepcopy(doc)
                    changed['receipts'][-1]['proof']['running'][key] = '0' * len(proof['running'][key])
                    self.invalid(changed)
            for key in p.RUN:
                changed = copy.deepcopy(doc)
                changed['receipts'][-1]['proof']['evidence'][key] = False
                self.invalid(changed)
            proof['switch_count'] = 2
            self.invalid(doc)

    def test_replay_wrong_binding_and_reverse_time_are_invalid(self):
        doc = switched()
        doc['receipts'].append(doc['receipts'][-1].copy())
        self.invalid(doc)
        doc = switched()
        doc['receipts'][-1]['request']['batch'] = 'other'
        self.invalid(doc)
        doc = switched()
        add(doc, 'externally-verified', external(doc), at=999)
        self.invalid(doc)

    def test_unknown_and_rollback_unverified_freeze_both_until_explicit_release(self):
        for target in p.TARGETS:
            for known_switch in (False, True):
                for resolution in ('externally-verified', 'rolled-back'):
                    with self.subTest(target=target, known_switch=known_switch, resolution=resolution):
                        doc = switched(target) if known_switch else prepared(target)
                        retry = switched(target)['receipts'][-1]
                        add(doc, 'outcome-unknown', dict(incident_ref='timeout', admission=None if known_switch else dict(at=1000, facts=facts(doc), order_ref='frozen-order')))
                        known_count = 1 if known_switch else None
                        self.verdict(doc, 'outcome-unknown', count=known_count, frozen=True)
                        add(doc, 'rollback-unverified', dict(incident_ref='awaiting-rollback-proof'))
                        self.verdict(doc, 'rollback-unverified', count=known_count, frozen=True)
                        doc['receipts'].append(retry)
                        self.invalid(doc)
                        doc['receipts'].pop()
                        proof = external(doc, rollback=resolution == 'rolled-back')
                        add(doc, resolution, proof)
                        self.verdict(doc, resolution, count=1, frozen=True)
                        release = dict(reconciliation_ref=proof['evidence']['batch_ledger'],
                                       reviews=dict(publisher='publisher-review', pm='pm-review'))
                        add(doc, 'freeze-released', release)
                        self.verdict(doc, 'freeze-released', count=1)
                        for key, value in [('reviews', dict(publisher='same', pm='same')),
                                           ('reconciliation_ref', 'other-attempt')]:
                            bad = copy.deepcopy(doc)
                            bad['receipts'][-1]['proof'][key] = value
                            self.invalid(bad)
                        doc['receipts'].append(retry)
                        self.invalid(doc)

    def test_unknown_can_reconcile_directly_but_not_thaw_without_reconciliation(self):
        doc = prepared()
        add(doc, 'outcome-unknown', dict(incident_ref='timeout', admission=dict(at=1000, facts=facts(doc), order_ref='frozen-order')))
        add(doc, 'freeze-released', dict(reconciliation_ref='unproved',
                                         reviews=dict(publisher='publisher-review', pm='pm-review')))
        self.invalid(doc)
        doc['receipts'].pop()
        add(doc, 'externally-verified', external(doc), at=1001)
        self.verdict(doc, 'externally-verified', count=1, frozen=True)

    def test_cli_is_redacted_and_never_authorizes(self):
        command = [sys.executable, '-B', str(Path(p.__file__))]
        doc = switched()
        add(doc, 'externally-verified', external(doc), at=1001)
        inputs = [json.dumps(doc).encode(), b'{"version":"draft","version":"repeat"}',
                  b'{"path":"DO-NOT-ECHO"}', b' ' * (p.MAX_BYTES + 1),
                  b'\xff', b'{"version":NaN}', b'[' * 2000]
        for index, data in enumerate(inputs):
            with self.subTest(index=index):
                result = subprocess.run(command, input=data, capture_output=True, timeout=5)
                verdict = json.loads(result.stdout)
                self.assertEqual(result.returncode, 0 if index == 0 else 2)
                self.assertEqual(verdict['contract'], 'consistent' if index == 0 else 'invalid')
                self.assertIs(verdict['release_authorized'], False)
                self.assertEqual(result.stderr, b'')
                self.assertNotIn(b'DO-NOT-ECHO', result.stdout)


if __name__ == '__main__':
    unittest.main()
