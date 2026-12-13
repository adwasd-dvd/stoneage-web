import unittest

from ledger_windows import summary


def report(*rows, end=1000):
    lines = []
    for i, (queued, current, resumed, failed) in enumerate(rows, 1):
        for event, sec in zip(("queue", "current", "resume", "fail"),
                              (queued, current, resumed, failed)):
            if sec is not None:
                lines.append(f"ledger615 {i} {event} {sec * 10**9}")
    return summary(lines, end * 10**9)


class LedgerWindows(unittest.TestCase):
    def test_off_control(self):
        zero = [0, 0, 0]
        result = summary(["server stopped"], 10**12, zero, off_control=True)
        self.assertTrue(result["off_control"])
        self.assertTrue(result["counters_checked"])
        self.assertEqual(result["attempts"], 0)
        self.assertEqual(result["queue_by_current"], {})
        for window in ("queue", "current"):
            self.assertEqual(result[window]["denominator"], 0)
        with self.assertRaises(ValueError):
            summary([], 10**12, zero)
        for deltas in (None, [1, 0, 0], [0, 1, 0], [0, 0, 1]):
            with self.subTest(deltas=deltas), self.assertRaises(ValueError):
                summary([], 10**12, deltas, off_control=True)
        for trace in ("1 queue 0", "0 current 1", "0 life_end 2", "broken"):
            with self.subTest(trace=trace), self.assertRaises(ValueError):
                summary(["ledger615 " + trace], 10**12, zero, off_control=True)

    def test_two_clocks(self):
        result = report((0, 400, 601, None), (0, 0, 600, None),
                        (0, 400, 1000, None), (300, 700, None, None),
                        (401, 401, None, None), (400, None, None, None),
                        (400, 400, None, None), (0, 0, 601, None))
        self.assertEqual((result["resume"], result["fail"], result["pending"]), (4, 0, 4))
        self.assertEqual(result["queue"], dict(success=1, denominator=7, late=3,
                         timeout=3, insufficient=1, never_current=0, failed=0, overwrite=0, life_end=0))
        self.assertEqual(result["current"], dict(success=3, denominator=5, late=1,
                         timeout=1, insufficient=2, never_current=1, failed=0, overwrite=0, life_end=0))

    def test_paired_outcomes(self):
        result = report((0, 400, 1000, None), (0, 0, 601, None),
                        (0, None, None, None), (0, 700, None, None),
                        (0, 400, None, 600), (401, None, None, None),
                        (0, 600, 600, None), (0, 601, 602, None))
        table = result["queue_by_current"]
        self.assertEqual(table, {
            "late": {"success": 2, "late": 1},
            "timeout": {"never_current": 1, "insufficient": 1, "failed": 1},
            "insufficient": {"never_current": 1},
            "success": {"success": 1},
        })
        for outcome, row in table.items():
            self.assertEqual(sum(row.values()), result["queue"][outcome])
        for outcome, count in result["current"].items():
            if outcome != "denominator":
                self.assertEqual(sum(row.get(outcome, 0) for row in table.values()), count)

    def test_terminal_failure(self):
        result = report((0, None, None, 1), (0, 100, None, 600))
        self.assertEqual(result["queue"]["failed"], 1)
        self.assertEqual(result["queue"]["timeout"], 1)
        self.assertEqual(result["current"]["failed"], 1)
        self.assertEqual(result["current"]["denominator"], 1)

    def test_counter_deltas(self):
        lines = ["ledger615 " + row for row in (
            "0 current 1", "0 resume 2", "0 fail 3", "1 queue 4", "1 current 5",
            "1 resume 6", "2 queue 7", "2 fail 8")]
        self.assertFalse(summary(lines, 9)["counters_checked"])
        result = summary(lines, 9, [2, 2, 2])
        self.assertTrue(result["counters_checked"])
        self.assertEqual(result["untracked_events"], dict(current=1, resume=1, fail=1, overwrite=0, life_end=0))
        self.assertEqual(result["queue"]["denominator"], 2)
        self.assertEqual(result["current"]["denominator"], 1)
        for deltas in ([3, 2, 2], [2, 3, 2], [2, 2, 3]):
            with self.subTest(deltas=deltas), self.assertRaisesRegex(ValueError, "mismatch"):
                summary(lines, 9, deltas)

    def test_silent_losses(self):
        lines = ["ledger615 " + row for row in (
            "0 overwrite 0", "0 life_end 0", "1 queue 1", "1 current 1",
            "1 overwrite 2", "2 queue 3", "2 life_end 4", "3 queue 5",
            "3 current 6", "3 life_end 700000000000")]
        result = summary(lines, 800000000000, [3, 0, 0])
        self.assertEqual(result["pending"], 0)
        self.assertEqual(result["queue_by_current"], {
            "overwrite": {"overwrite": 1},
            "life_end": {"never_current": 1, "life_end": 1},
        })
        for key, denominator in (("queue", 3), ("current", 2)):
            self.assertEqual(result[key]["denominator"], denominator)
            self.assertEqual(result[key]["timeout"], 0)
            self.assertEqual(result[key]["overwrite"], 1)
            self.assertEqual(result[key]["life_end"], denominator - 1)
        for event in ("overwrite", "life_end"):
            self.assertEqual(result["untracked_events"][event], 1)
        for extra in (["1 resume 6"], ["2 current 6"], ["4 queue 7", "4 overwrite 8"]):
            with self.assertRaises(ValueError):
                summary(lines + ["ledger615 " + row for row in extra], 800000000000)

    def test_invalid_traces(self):
        for events in ([], ["1 queue 0", "0 queue 1"], ["1 queue 0", "0 fail 3"], ["2 queue 0"], ["1 queue 0", "1 queue 1"],
                       ["1 queue 0", "1 resume 1"], ["1 queue 2", "1 current 1"],
                       ["1 queue 0", "1 fail 1", "1 current 2"], ["1 queue 3"]):
            with self.subTest(events=events), self.assertRaises(ValueError):
                summary(["ledger615 " + event for event in events], 2)
