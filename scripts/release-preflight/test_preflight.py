"""All IDs, times, digests and evidence in these fixtures are synthetic."""
import json
import subprocess
import sys
import unittest
from pathlib import Path

import preflight as p


def fixture(target='7640'):
    req = dict(target=target, batch='synthetic-1', sha='a' * 40, artifact_sha256='b' * 64)
    return dict(version=p.VERSION, request=req, receipts=[])


def add(doc, stage, proof=None, at=1000):
    doc['receipts'].append(dict(request=doc['request'].copy(), stage=stage, at=at,
                                proof={} if proof is None else proof))


def prepared(target='7640'):
    doc = fixture(target)
    add(doc, 'prepared', dict.fromkeys(p.PREPARE, True), at=900)
    return doc


def switched(target='7640'):
    doc = prepared(target)
    req = doc['request']
    proof = dict.fromkeys(p.GATE, True)
    proof.update(ai_game_sha=req['sha'], expected_lines=['L1', 'L2'],
                 lines={'L1': dict(at=970, humans=0), 'L2': dict(at=999, humans=0)})
    if target == '5150':
        proof['preview'] = dict(batch=req['batch'], sha=req['sha'],
                                health_and_experience_verified=True)
    add(doc, 'switch-pending-verification', proof)
    return doc


def external(doc):
    req = doc['request']
    return dict(running_sha=req['sha'], running_artifact_sha256=req['artifact_sha256'],
                health=True, external=True)


class ContractTest(unittest.TestCase):
    def invalid(self, doc):
        with self.assertRaisesRegex(ValueError, '^invalid-contract$'):
            p.validate(doc)

    def test_request_is_fixed_tuple_only(self):
        self.assertEqual(p.validate(fixture()), 'request-only')
        for key, value in [('target', 'main'), ('sha', 'a' * 39), ('batch', '../x'),
                           ('artifact_sha256', None), ('command', 'x'), ('path', 'x'),
                           ('env', {}), ('credential', 'x'), ('authorized', True)]:
            with self.subTest(key=key):
                doc = fixture()
                doc['request'][key] = value
                self.invalid(doc)

    def test_preparation_and_rejection_are_distinct(self):
        doc = prepared()
        self.assertEqual(p.validate(doc), 'prepared')
        add(doc, 'rejected', {'reason': 'missing-evidence'})
        self.assertEqual(p.validate(doc), 'rejected')
        add(doc, 'prepared', dict.fromkeys(p.PREPARE, True))
        self.invalid(doc)
        for key in p.PREPARE:
            with self.subTest(key=key):
                doc = prepared()
                del doc['receipts'][0]['proof'][key]
                self.invalid(doc)

    def test_switch_needs_every_gate_and_current_head(self):
        self.assertEqual(p.validate(switched()), 'switch-pending-verification')
        for key in p.GATE | {'ai_game_sha'}:
            for value in (None, False):
                with self.subTest(key=key, value=value):
                    doc = switched()
                    doc['receipts'][-1]['proof'][key] = value
                    self.invalid(doc)
        doc = switched()
        doc['receipts'][-1]['proof']['ai_game_sha'] = 'c' * 40
        self.invalid(doc)

    def test_every_line_must_be_current_and_empty(self):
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
        doc = switched()
        doc['receipts'][-1]['proof']['expected_lines'] = ['L1', 'L1', 'L2']
        self.invalid(doc)

    def test_live_requires_same_batch_and_head_preview(self):
        self.assertEqual(p.validate(switched('5150')), 'switch-pending-verification')
        doc = switched('5150')
        del doc['receipts'][-1]['proof']['preview']
        self.invalid(doc)
        for key, value in [('batch', 'other'), ('sha', 'c' * 40),
                           ('health_and_experience_verified', False)]:
            with self.subTest(key=key):
                doc = switched('5150')
                doc['receipts'][-1]['proof']['preview'][key] = value
                self.invalid(doc)

    def test_external_evidence_must_match_running_build_and_be_healthy(self):
        doc = switched()
        add(doc, 'externally-verified', external(doc), at=1001)
        self.assertEqual(p.validate(doc), 'externally-verified')
        for key in external(doc):
            with self.subTest(key=key):
                doc = switched()
                proof = external(doc)
                proof[key] = False
                add(doc, 'externally-verified', proof, at=1001)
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

    def test_unknown_and_rollback_never_retry_switch(self):
        doc = switched()
        add(doc, 'outcome-unknown')
        self.assertEqual(p.validate(doc), 'outcome-unknown')
        doc['receipts'].append(doc['receipts'][1].copy())
        self.invalid(doc)
        doc['receipts'].pop()
        add(doc, 'rollback-unverified')
        self.assertEqual(p.validate(doc), 'rollback-unverified')
        for key in p.ROLLBACK:
            with self.subTest(key=key):
                add(doc, 'rolled-back', dict(dict.fromkeys(p.ROLLBACK, True), **{key: False}))
                self.invalid(doc)
                doc['receipts'].pop()
        add(doc, 'rolled-back', dict.fromkeys(p.ROLLBACK, True))
        self.assertEqual(p.validate(doc), 'rolled-back')
        doc['receipts'].append(doc['receipts'][1].copy())
        self.invalid(doc)

    def test_cli_is_redacted_and_never_authorizes(self):
        command = [sys.executable, str(Path(p.__file__))]
        doc = switched()
        add(doc, 'externally-verified', external(doc), at=1001)
        inputs = [json.dumps(doc).encode(), b'{"version":"draft","version":"repeat"}',
                  b'{"path":"DO-NOT-ECHO"}', b' ' * (p.MAX_BYTES + 1),
                  b'\xff', b'{"version":NaN}', b'[' * 2000]
        for data in inputs:
            with self.subTest(data=data[:15]):
                result = subprocess.run(command, input=data, capture_output=True, timeout=5)
                verdict = json.loads(result.stdout)
                valid = data == inputs[0]
                self.assertEqual(result.returncode, 0 if valid else 2)
                self.assertEqual(verdict['contract'], 'consistent' if valid else 'invalid')
                self.assertIs(verdict['release_authorized'], False)
                self.assertEqual(result.stderr, b'')
                self.assertNotIn(b'DO-NOT-ECHO', result.stdout)


if __name__ == '__main__':
    unittest.main()
