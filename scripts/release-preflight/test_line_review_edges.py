"""Isolated draft-6 review boundary pairs; no transport or host fixtures."""
import copy
import json
from pathlib import Path
import subprocess
import sys
import unittest

from test_preflight import add, p
from test_reference_history import next_receipt
from test_resampling import checked, next_facts


class LineReviewEdgesTest(unittest.TestCase):
    def assert_switch_claim(self, doc, facts, accepted):
        probe = copy.deepcopy(doc)
        next_receipt(probe, facts, 'switch', 1085)
        if accepted:
            result = p.validate(probe)
            self.assertEqual((result['claimed_stage'], result['recorded_switch_count']),
                             ('switch-pending-verification', 1))
        else:
            with self.assertRaisesRegex(ValueError, '^invalid-contract$'):
                p.validate(probe)

    def assert_rejected_and_unknown(self, doc, facts, reason):
        refused = copy.deepcopy(doc)
        add(refused, 'rejected', dict(facts=facts, reason=reason, no_switch_ref='independent-zero'), 1085)
        result = p.validate(refused)
        self.assertEqual((result['reason'], result['recorded_switch_count']), (reason, 0))
        unknown = copy.deepcopy(doc)
        next_receipt(unknown, facts, 'unknown', 1085)
        result = p.validate(unknown)
        self.assertEqual((result['admission_reason'], result['recorded_switch_count'], result['frozen_targets']),
                         (reason, None, list(p.TARGETS)))
        self.assert_switch_claim(doc, facts, False)

    def test_no_ties_reject_even_empty_order_proof(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                doc = checked(target)
                good = next_facts(doc, 1085, (1084, 1085))
                bad = dict(good, line_order=dict(lines=[], ref='second-line-order'))
                self.assert_switch_claim(doc, good, True)
                self.assert_rejected_and_unknown(doc, bad, 'missing-evidence')

    def test_single_tie_reject_duplicate_order_entry(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                doc = checked(target)
                good = next_facts(doc, 1085, (1080, 1085), ['L1'])
                bad = copy.deepcopy(good)
                bad['line_order']['lines'].append('L1')
                self.assert_switch_claim(doc, good, True)
                self.assert_rejected_and_unknown(doc, bad, 'missing-evidence')

    def test_null_sample_time_is_line_unsafe(self):
        for target in p.TARGETS:
            with self.subTest(target=target):
                doc = checked(target)
                good = next_facts(doc, 1085, (1084, 1085))
                bad = copy.deepcopy(good)
                bad['lines']['L1']['at'] = None
                self.assert_switch_claim(doc, good, True)
                self.assert_rejected_and_unknown(doc, bad, 'line-unsafe')

    def test_bad_order_reference_is_cli_invalid(self):
        for target in p.TARGETS:
            doc = checked(target)
            good = next_facts(doc, 1085, (1080, 1085), ['L1'])
            bad = copy.deepcopy(good)
            bad['line_order']['ref'] = 'bad ref'
            for facts, code, status in ((good, 0, 'consistent'), (bad, 2, 'invalid')):
                with self.subTest(target=target, status=status):
                    claim = copy.deepcopy(doc)
                    next_receipt(claim, facts, 'switch', 1085)
                    run = subprocess.run([sys.executable, '-B', str(Path(p.__file__).resolve())],
                                         input=json.dumps(claim), capture_output=True, text=True, timeout=5)
                    self.assertEqual(run.returncode, code, run.stderr)
                    result = json.loads(run.stdout)
                    self.assertEqual((result['mode'], result['release_authorized'], result['contract']),
                                     ('offline', False, status))
                    if code == 2:
                        self.assertEqual(set(result), {'mode', 'release_authorized', 'contract'})
                    else:
                        self.assertEqual(result['claimed_stage'], 'switch-pending-verification')
