"""Offline tests for the replay controller. No model or game credentials."""

import contextlib
import io
import os
import threading
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import replay


class ReplayTest(unittest.TestCase):
    def test_world_home(self):
        for mode in ("native", "hermes"):
            with contextlib.ExitStack() as stack:
                args = SimpleNamespace(mode=mode, seed=42)
                with patch.dict(os.environ, HOME="private", TRIAL_KEY="private",
                                XDG_CONFIG_HOME="private", HERMES_HOME="private",
                                OPENAI_API_KEY="private", PATH="private"):
                    env = replay.world_env(stack, args)
                home = Path(env["HOME"])
                self.assertEqual(home.stat().st_mode & 0o777, 0o700)
                self.assertFalse(list(home.iterdir()))
                self.assertNotIn("private", env.values())
                self.assertEqual(env["TMPDIR"], str(home))
                self.assertEqual(env["CAREER_PILOT"], mode)
                self.assertEqual(env["CAREER_SEED"], "42")
            self.assertFalse(home.exists())

    def test_budget(self):
        for hours in range(1, 25):
            count, timeout = replay.limits(hours)
            reviews = sum(1 for i in range(1, hours + 1)
                          if i == hours or i % 3 == 0)
            self.assertEqual(count, hours * 12 + reviews * 9)
            self.assertGreater(int(timeout.split("=")[1][:-1]), count * 90)
        self.assertEqual(replay.limits(12)[0], 180)
        self.assertEqual(replay.limits(24)[0], 360)
        for hours in (0, 25):
            with self.assertRaises(ValueError):
                replay.limits(hours)

    def test_relay_rejected(self):
        rejected = threading.Event()
        with contextlib.redirect_stdout(io.StringIO()):
            replay.usage(SimpleNamespace(stdout=["USAGE 1 2 0 100 100\n"]), rejected)
            self.assertFalse(rejected.is_set())
            replay.usage(SimpleNamespace(stdout=["REJECT budget-or-input\n"]), rejected)
            self.assertTrue(rejected.is_set())
