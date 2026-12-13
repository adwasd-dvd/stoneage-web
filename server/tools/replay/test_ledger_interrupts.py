import json
from pathlib import Path
import runpy
import sys
import tempfile
import unittest
from unittest import mock

from ledger_interrupts import CounterMismatch, reconcile, reconcile_run


class InterruptDiagnosticsTest(unittest.TestCase):
    def test_missing_status_only_allowed_during_startup(self):
        executor = mock.Mock(InvalidRun=ValueError)
        with tempfile.TemporaryDirectory() as directory, mock.patch.dict(sys.modules, replay=executor), \
                mock.patch.object(sys, "argv", ["runner", directory]), mock.patch.object(sys, "path", sys.path.copy()), \
                mock.patch.object(sys, "dont_write_bytecode", True):
            sample = runpy.run_path(str(Path(__file__).with_name("run_ledger_interrupts.py")))["sample"]
            self.assertIsNone(sample(Path(directory)))
            with self.assertRaisesRegex(ValueError, "missing final status"):
                sample(Path(directory), required=True)

    def test_each_reason_and_unstacked_edge(self):
        lines = [
            "ledger615-interrupt resumable supply",
            "ledger615-interrupt self_resuming supply",
            "ledger615-interrupt freight bag",
            "ledger615-interrupt defeat defeat",
            "ledger615-interrupt waiting_or_drop bag",
            "ledger615-interrupt other supply",
            "ledger615-interrupt no_work -",
            "ledger615-interrupt missing_entry -",
            "ledger615 1 queue 100",
            "ledger615 1 current 100",
            "ledger615 1 resume 200",
        ]
        ledger = dict(interrupts=6, resumable=1, resume_queued=1, resumed=1, resume_failed=0)
        result = reconcile(lines, ledger)
        self.assertEqual(list(result["causes"].values()), [1] * 6)
        self.assertEqual(result["detours"], {"supply": 3, "bag": 2, "defeat": 1})
        self.assertEqual(result["cause_by_detour"]["freight"]["bag"], 1)
        self.assertEqual(result["unstacked"], {"no_work": 1, "missing_entry": 1})
        self.assertEqual(result["returning_edges"], 8)

    def test_empty_diagnostic_is_valid(self):
        ledger = dict(interrupts=0, resumable=0, resume_queued=0, resumed=0, resume_failed=0)
        self.assertEqual(reconcile([], ledger)["returning_edges"], 0)

    def test_rejects_unbalanced_or_unknown_events(self):
        lines = ["ledger615-interrupt resumable supply", "ledger615 1 queue 100"]
        ledger = dict(interrupts=1, resumable=1, resume_queued=1, resumed=0, resume_failed=0)
        for field in ("interrupts", "resumable", "resume_queued", "resumed", "resume_failed"):
            with self.subTest(field=field), self.assertRaisesRegex(ValueError, "disagrees|disagree"):
                reconcile(lines, {**ledger, field: ledger[field] + 1})
        with self.assertRaisesRegex(ValueError, "unrecognized"):
            reconcile(lines + ["ledger615-interrupt unknown supply"], ledger)

    def test_trace_ahead_of_status_is_reported_and_rejected(self):
        ledger = dict(interrupts=0, resumable=0, resume_queued=0, resumed=0, resume_failed=0)
        with tempfile.TemporaryDirectory() as directory:
            run = Path(directory)
            failure = run / "failure.json"
            with self.assertRaisesRegex(ValueError, "unrecognized"):
                reconcile_run(["ledger615-interrupt unknown supply"], ledger, run)
            self.assertFalse(failure.exists())
            with self.assertRaises(CounterMismatch):
                reconcile_run(["ledger615-interrupt other supply"], ledger, run)
            report = json.loads(failure.read_text())
            self.assertEqual(report["failure"], "counter_mismatch")
            self.assertIn("Interrupts", report["detail"])
