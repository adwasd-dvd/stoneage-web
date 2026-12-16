"""Check partial startup cleanup without launching either game binary."""

from contextlib import closing
from pathlib import Path
import runpy
import sqlite3
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import ANY, Mock, call, patch

import yaml


RUNNER = Path(__file__).with_name("compare-saved-world.py")


class CompareSavedWorldTest(unittest.TestCase):
    def test_second_launch_fails_and_first_child_needs_kill(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            replica = root / "replica"
            replica.mkdir()
            baseline = replica / "baseline.db"
            with closing(sqlite3.connect(baseline)) as db:
                db.execute("CREATE TABLE kv (key TEXT, value TEXT)")
            original = baseline.read_bytes()
            (root / "observation-priority").write_text("fixture")
            template = root / "template.yaml"
            template.write_text("{}")
            reference = root / "reference.json"
            reference.write_text('{"fixed": []}')

            child = Mock()
            child.poll.return_value = None
            copies = []

            def launch(_command, *, cwd, **kwargs):
                config = yaml.safe_load((cwd / "config.yaml").read_text())
                copies.append(Path(config["db"]))
                if cwd.name == "candidate":
                    raise OSError("candidate launch failed")
                return child

            def wait(timeout=None):
                for path in copies:
                    self.assertTrue(path.is_file())
                if timeout is not None:
                    raise subprocess.TimeoutExpired("control", timeout)
                return 0

            child.wait.side_effect = wait
            argv = list(map(str, (RUNNER, root, replica, template, baseline, reference)))
            with (
                patch.object(sys, "argv", argv),
                patch("signal.signal"),
                patch("subprocess.Popen", side_effect=launch),
                self.assertRaisesRegex(OSError, "candidate launch failed"),
            ):
                runpy.run_path(str(RUNNER), run_name="__main__")

            self.assertEqual(child.method_calls, [
                call.poll(), call.terminate(), call.wait(timeout=ANY), call.kill(), call.wait(),
            ])
            self.assertEqual(len(set(copies)), 2)
            for path in copies:
                self.assertFalse(path.parent.exists())
            self.assertEqual(baseline.read_bytes(), original)
