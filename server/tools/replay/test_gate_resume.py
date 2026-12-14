"""Exercise the gate runner without launching a game or using saved worlds."""

from contextlib import closing
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
import unittest


RUNNER = Path(__file__).resolve().with_name("prepare-gate-resume-replay.py")
PROBE = """
from contextlib import closing
import os
from pathlib import Path
import sqlite3
import sys

output = Path(os.environ["STONEAGE_FAST_REPLAY_OUTPUT"])
overlay = Path(os.environ["STONEAGE_REPLAY_OVERLAY"])
with closing(sqlite3.connect(os.environ["STONEAGE_REPLAY_DATABASE"])) as db:
    value = db.execute("SELECT value FROM seed").fetchone()[0]
    db.execute("UPDATE seed SET value = 99")
    db.commit()
(output / "result").write_text(f"{overlay.read_text()} {value}")
sys.exit(17 if output.name == sys.argv[1] else 0)
"""


class GateResumeTest(unittest.TestCase):
    def check_run(self, failure, expected_arms):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            seed = root / "seed.db"
            with closing(sqlite3.connect(seed)) as db:
                db.execute("CREATE TABLE seed AS SELECT 42 AS value")
                db.commit()
            original = seed.read_bytes()
            output = root / "output"
            command = [sys.executable, RUNNER, "--baseline", seed, "--output", output]
            for arm in ("baseline", "candidate"):
                overlay = root / arm
                overlay.write_text(arm)
                command.extend([f"--{arm}-overlay", overlay])

            result = subprocess.run(
                [*command, "--", sys.executable, "-c", PROBE, failure],
                capture_output=True, text=True, timeout=15,
            )
            if failure:
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("exit status 17", result.stderr)
            else:
                self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(seed.read_bytes(), original)
            self.assertCountEqual([p.name for p in output.iterdir()], expected_arms)
            for arm in expected_arms:
                marker = output / arm / "result"
                self.assertEqual(list(marker.parent.iterdir()), [marker])
                self.assertEqual(marker.read_text(), f"{arm} 42")

    def test_success(self):
        self.check_run("", ["baseline", "candidate"])

    def test_baseline_failure_stops_candidate(self):
        self.check_run("baseline", ["baseline"])

    def test_candidate_failure_reaches_caller(self):
        self.check_run("candidate", ["baseline", "candidate"])
