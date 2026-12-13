import unittest

from ledger_interrupts import reconcile


class InterruptDiagnosticsTest(unittest.TestCase):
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
