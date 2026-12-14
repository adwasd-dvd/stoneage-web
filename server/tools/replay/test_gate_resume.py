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
        wait, analysis, queue, reader = [
            block.split("```", 1)[0] for block in handoff.split("```bash\n")[1:]
        ]
        for failure, status, log_error, cleanup_failure in (
            ("driver", 37, False, None), ("driver", 37, True, None),
            ("a652", 17, False, None), ("routes652", 23, False, None),
            ("a652", 17, True, None), ("routes652", 23, True, None),
            ("publish a652", 29, False, None), ("publish routes", 31, False, None),
            ("publish a652", 29, True, None), ("publish routes", 31, True, None),
            ("a652", 17, False, "all"), ("routes652", 23, False, "all"),
            ("publish a652", 29, False, "all"),
            ("publish routes", 31, False, "all"),
            ("publish routes", 31, False, "a652.json"),
            ("publish routes", 31, False, "routes.json.part"),
            ("consume", 0, False, None),
            ("after_read", 0, False, None),
            ("none", 0, False, None),
        ):
            with self.subTest(failure=failure, log_error=log_error, cleanup_failure=cleanup_failure), \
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
                if cleanup_failure:
                    inject = f"keep={cleanup_failure}\n" + """
set -e
rm() {
    if [[ ${!#} == "$PWD/run1/routes.json.part" ]]; then
        if [[ $keep != all ]]; then
            for file in "$@"; do
                [[ $file == -f || $file == "$PWD/run1/$keep" ]] || command rm -f -- "$file"
            done
        fi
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
                (root / "queue.sh").write_text(script)
                caller = """
run="$PWD/run1"
run_queue() { bash queue.sh; }
consume_report() {
    echo "$1" >> read-attempts
    if [ "$stage" = consume ]; then return 43; fi
    cat "$1" > consumed || return "$?"
    if [ "$stage" = after_read ]; then return 44; fi
}
""" + reader
                read_status = {"consume": 43, "after_read": 44}.get(failure, 0)
                caller = f"stage='{failure}'\n" + caller
                result = subprocess.run(
                    ["bash", "-c", caller], cwd=root, capture_output=True, text=True, timeout=15,
                )
                self.assertEqual(result.returncode, status or read_status, result.stderr)
                self.assertIn(f"wrapper finished rc={status}", result.stdout)
                self.assertFalse(any(copy.exists() for copy in copies))
                attempts = root / "read-attempts"
                if status:
                    self.assertFalse(attempts.exists())
                else:
                    self.assertEqual(attempts.read_text().splitlines(), [str(run / "a652.json")])
                consumed = root / "consumed"
                self.assertEqual("report consumed" in result.stdout, not status and not read_status)
                if status or failure == "consume":
                    self.assertFalse(consumed.exists())
                else:
                    self.assertEqual(consumed.read_text(), "a652\n")
                residual = []
                rollback_failed = cleanup_failure and failure == "publish routes"
                if cleanup_failure:
                    self.assertIn("part cleanup failed", result.stderr)
                    if not rollback_failed:
                        residual.append(run / "a652.json.part")
                    if failure in ("routes652", "publish a652") or (
                        rollback_failed and cleanup_failure != "a652.json"
                    ):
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
                    expected = []
                    if rollback_failed and cleanup_failure != "routes.json.part":
                        expected.append(run / "a652.json")
                    self.assertEqual(list(run.glob("*.json")), expected)
                    if expected:
                        self.assertEqual(expected[0].read_text(), "a652\n")
                    if failure == "publish a652" and cleanup_failure:
                        self.assertEqual((run / "a652.json.part").read_text(), "a652\n")
                    if (rollback_failed or failure == "publish a652") and residual:
                        self.assertEqual((run / "routes.json.part").read_text(), "routes652\n")
                else:
                    self.assertIn("all finished", result.stdout)
                    self.assertEqual((run / "a652.json").read_text(), "a652\n")
                    self.assertEqual((run / "routes.json").read_text(), "routes652\n")
