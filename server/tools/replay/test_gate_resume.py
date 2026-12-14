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


class GateHandoffTest(unittest.TestCase):
    def test_queue_log_failure_preserves_wrapper_status(self):
        handoff = RUNNER.with_name("GATE_HANDOFF.md").read_text()
        queue = handoff.split("```bash\n")[3].split("```", 1)[0]
        script = """set -e
run_wrapper() { return "$wrapper_status"; }
say() { echo "$*"; return 47; }
"""
        for status in (0, 17):
            with self.subTest(status=status):
                result = subprocess.run(
                    ["bash", "-c", script + f"wrapper_status={status}\n" + queue],
                    capture_output=True, text=True, timeout=15,
                )
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertEqual(result.stdout, f"wrapper finished rc={status}\n")

    def test_analysis_status_reaches_queue(self):
        handoff = RUNNER.with_name("GATE_HANDOFF.md").read_text()
        wait, analysis, queue = [
            block.split("```", 1)[0] for block in handoff.split("```bash\n")[1:]
        ]
        for failure, status, log_error, cleanup_error in (
            ("driver", 37, False, False), ("driver", 37, True, False),
            ("a652", 17, False, False), ("routes652", 23, False, False),
            ("a652", 17, True, False), ("routes652", 23, True, False),
            ("publish a652", 29, False, False), ("publish routes", 31, False, False),
            ("publish a652", 29, True, False), ("publish routes", 31, True, False),
            ("a652", 17, False, True), ("routes652", 23, False, True),
            ("publish routes", 31, False, True),
            ("none", 0, False, False),
        ):
            with self.subTest(failure=failure, log_error=log_error, cleanup_error=cleanup_error), \
                    tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                run = root / "run1"
                tools = root / "tools"
                tools.mkdir()
                copies = [run / arm / "world.db" for arm in ("control", "candidate")]
                for copy in copies:
                    copy.parent.mkdir(parents=True)
                    copy.touch()
                for analyzer in ("a652", "routes652"):
                    code = status if analyzer == failure else 0
                    (tools / f"{analyzer}.py").write_text(
                        "from pathlib import Path\nPath('analysis-started').touch()\n"
                        f"print('{analyzer}')\nraise SystemExit({code})\n"
                    )
                inject = ""
                if cleanup_error:
                    inject = """
set -e
rm() {
    if [[ ${!#} == "$PWD/run1/routes.json.part" ]]; then
        echo "part cleanup failed" >&2
        return 49
    fi
    command rm "$@"
}
"""
                if failure == "publish a652":
                    inject += """
mv() {
    echo "${!#}" >> attempts
    [[ -f run1/a652.json.part && -f run1/routes.json.part ]] || return 30
    return 29
}
"""
                elif failure == "publish routes":
                    inject += """
mv() {
    if [[ ${!#} == "$PWD/run1/routes.json" ]]; then
        [[ -f run1/a652.json && -f run1/routes.json.part ]] || return 32
        return 31
    fi
    command mv "$@"
}
"""
                logger = 'say() { echo "$*"; }'
                if log_error:
                    logger = '''set -e
say() {
    echo "$*" >> log-attempts
    return 47
}'''
                driver_status = status if failure == "driver" else 0
                wrapper = inject + logger + """
B=$PWD
N=1
cleanup() { rm -f run1/{control,candidate}/world.db; }
trap cleanup EXIT
(exit %d) & DRV=$!
""" % driver_status + wait + "cleanup\n" + analysis + 'say "all finished"\n'
                (root / "wrapper.sh").write_text(wrapper)
                script = 'say() { echo "$*"; }\nrun_wrapper() { bash wrapper.sh; }\n' + queue
                result = subprocess.run(
                    ["bash", "-c", script], cwd=root, capture_output=True, text=True, timeout=15,
                )
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertIn(f"wrapper finished rc={status}", result.stdout)
                self.assertFalse(any(copy.exists() for copy in copies))
                residual = []
                rollback_failed = cleanup_error and failure == "publish routes"
                if cleanup_error:
                    self.assertIn("part cleanup failed", result.stderr)
                    if not rollback_failed:
                        residual.append(run / "a652.json.part")
                    if failure == "routes652" or rollback_failed:
                        residual.append(run / "routes.json.part")
                self.assertCountEqual(run.glob("*.part"), residual)
                self.assertEqual((root / "analysis-started").exists(), failure != "driver")
                if failure == "publish a652":
                    self.assertEqual(
                        (root / "attempts").read_text().splitlines(), [str(run / "a652.json")]
                    )
                if status:
                    message = f"{failure} failed rc={status}"
                    if log_error:
                        self.assertEqual((root / "log-attempts").read_text(), message + "\n")
                        self.assertNotIn(message, result.stdout)
                    else:
                        self.assertIn(message, result.stdout)
                    self.assertNotIn("all finished", result.stdout)
                    expected = [run / "a652.json"] if rollback_failed else []
                    self.assertEqual(list(run.glob("*.json")), expected)
                    if rollback_failed:
                        self.assertEqual(expected[0].read_text(), "a652\n")
                        self.assertEqual((run / "routes.json.part").read_text(), "routes652\n")
                else:
                    self.assertIn("all finished", result.stdout)
                    self.assertEqual((run / "a652.json").read_text(), "a652\n")
                    self.assertEqual((run / "routes.json").read_text(), "routes652\n")
