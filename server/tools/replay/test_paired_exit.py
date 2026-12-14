from contextlib import ExitStack
import os
from pathlib import Path
import sys
import signal
from types import SimpleNamespace
import unittest
from unittest.mock import Mock
import subprocess

from paired_exit import check_arm_exits, monitor_pair


class PairedExitTest(unittest.TestCase):
    def test_requested_shutdown(self):
        procs = dict(a=SimpleNamespace(returncode=0),
                     b=SimpleNamespace(returncode=-signal.SIGINT))
        check_arm_exits(procs, set(procs))

    def test_late_failure(self):
        for arm in ("baseline", "candidate"):
            for rc, requested in ((0, False), (17, False), (17, True),
                                  (-signal.SIGKILL, True)):
                with self.subTest(arm=arm, rc=rc, requested=requested):
                    procs = {name: SimpleNamespace(returncode=0)
                             for name in ("baseline", "candidate")}
                    procs[arm].returncode = rc
                    interrupted = set(procs)
                    if not requested:
                        interrupted.remove(arm)
                    with self.assertRaisesRegex(SystemExit, f"{arm} exited rc={rc}"):
                        check_arm_exits(procs, interrupted)


class MonitorPairTest(unittest.TestCase):
    def setUp(self):
        self.servers = {arm: Mock(returncode=0) for arm in ("a", "b")}
        for proc in self.servers.values():
            proc.poll.return_value = None
        self.helpers = {"model": Mock()}
        self.monitor = monitor_pair(self.servers, self.helpers, Mock())

    def assert_reaped(self):
        self.servers["b"].send_signal.assert_called_once_with(signal.SIGINT)
        self.helpers["model"].terminate.assert_called_once()
        for proc in [*self.servers.values(), *self.helpers.values()]:
            proc.wait.assert_called_with(timeout=90)

    def test_clean(self):
        with self.monitor:
            pass
        self.assert_reaped()

    def test_signal_failure(self):
        self.servers["a"].send_signal.side_effect = OSError("signal failed")
        with self.assertRaisesRegex(SystemExit, "signal failed"):
            with self.monitor:
                pass
        self.assert_reaped()

    def test_monitor_failure_remains_primary(self):
        self.servers["a"].poll.side_effect = OSError("poll failed")
        original = SystemExit(17)
        with self.assertRaises(SystemExit) as caught:
            with self.monitor:
                raise original
        self.assertIs(caught.exception, original)
        self.assertIn("poll failed", original.__notes__[0])
        self.assert_reaped()

    def test_timeout(self):
        first = self.servers["a"]
        first.wait.side_effect = [subprocess.TimeoutExpired("a", 90), 0]
        with self.assertRaisesRegex(SystemExit, "shutdown timed out"):
            with self.monitor:
                pass
        first.kill.assert_called_once()
        self.assertEqual(first.wait.call_count, 2)
        self.assert_reaped()

    def test_failed_kill_still_waits_and_reports_failure(self):
        first = self.servers["a"]
        first.wait.side_effect = [subprocess.TimeoutExpired("a", 90), 0]
        first.kill.side_effect = OSError("kill failed")
        with self.assertRaisesRegex(SystemExit, "shutdown timed out.*kill failed"):
            with self.monitor:
                pass
        first.kill.assert_called_once()
        self.assertEqual(first.wait.call_count, 2)
        self.assert_reaped()

    def test_second_timeout_preserves_monitor_error(self):
        first = self.servers["a"]
        first.wait.side_effect = subprocess.TimeoutExpired("a", 90)
        original = SystemExit(17)
        with self.assertRaises(SystemExit) as caught:
            with self.monitor:
                raise original
        self.assertIs(caught.exception, original)
        self.assertEqual(caught.exception.code, 17)
        self.assertRegex(original.__notes__[0], "shutdown timed out.*TimeoutExpired")
        first.kill.assert_called_once()
        self.assertEqual(first.wait.call_count, 2)
        self.assert_reaped()

    def test_interrupt_during_cleanup(self):
        self.servers["a"].wait.side_effect = KeyboardInterrupt()
        with self.assertRaisesRegex(SystemExit, "a: KeyboardInterrupt"):
            with self.monitor:
                pass
        self.assert_reaped()

    def test_second_interrupt_preserves_monitor_error(self):
        self.servers["a"].poll.side_effect = KeyboardInterrupt()
        original = SystemExit(17)
        with self.assertRaises(SystemExit) as caught:
            with self.monitor:
                raise original
        self.assertIs(caught.exception, original)
        self.assertIn("a: KeyboardInterrupt", original.__notes__[0])
        self.assert_reaped()

    def test_zero_exit_does_not_mask_cleanup_failure(self):
        self.helpers["model"].terminate.side_effect = OSError("terminate failed")
        with self.assertRaisesRegex(SystemExit, "terminate failed"):
            with self.monitor:
                raise SystemExit(0)
        self.assert_reaped()

    def test_implicit_success_does_not_mask_arm_failure(self):
        self.servers["b"].returncode = 17
        with self.assertRaisesRegex(SystemExit, "b exited rc=17"):
            with self.monitor:
                raise SystemExit()
        self.assert_reaped()

    def test_clean_zero_exit_still_exits(self):
        original = SystemExit(0)
        with self.assertRaises(SystemExit) as caught:
            with self.monitor:
                raise original
        self.assertIs(caught.exception, original)
        self.assert_reaped()


def run_monitored_child(*modes, monitor_rc=None):
    child = """
import signal
import sys

mode = sys.argv[1]
if mode == "early":
    sys.exit(0)
if mode == "default":
    signal.signal(signal.SIGINT, signal.SIG_DFL)
else:
    signal.signal(signal.SIGINT, lambda *_: sys.exit(int(mode)))
signal.alarm(5)
print("ready", flush=True)
signal.pause()
"""
    with ExitStack() as stack:
        procs = {}
        with monitor_pair(procs, {}, print):
            for index, mode in enumerate(modes):
                arm = f"arm{index}"
                proc = stack.enter_context(subprocess.Popen(
                    [sys.executable, "-B", "-c", child, mode],
                    stdout=subprocess.PIPE, text=True))
                procs[arm] = proc
                if mode == "early":
                    # Observe exit without reaping it on the monitor's behalf.
                    os.waitid(os.P_PID, proc.pid, os.WEXITED | os.WNOWAIT)
                elif proc.stdout.readline() != "ready\n":
                    raise RuntimeError("child failed to start")
            if monitor_rc is not None:
                raise SystemExit(monitor_rc)


class ShutdownProcessTest(unittest.TestCase):
    def run_monitor(self, *modes, monitor_rc=None):
        # Run the monitor in its own interpreter to check its shell exit code.
        driver = ("import sys; from test_paired_exit import run_monitored_child; "
                  f"run_monitored_child(*sys.argv[1:], monitor_rc={monitor_rc!r})")
        return subprocess.run(
            [sys.executable, "-B", "-c", driver, *modes],
            cwd=Path(__file__).resolve().parent,
            capture_output=True, text=True, timeout=15)

    def test_early_exit_with_clean_peer(self):
        for early, modes in enumerate((("early", "0"), ("0", "early"))):
            with self.subTest(early=early):
                result = self.run_monitor(*modes)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertEqual(result.stdout.splitlines(),
                                 ["exited arm0 0", "exited arm1 0"])
                self.assertEqual(result.stderr.strip(), f"arm{early} exited rc=0")

    def test_explicit_success_with_clean_shutdown(self):
        result = self.run_monitor("0", "default", monitor_rc=0)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout.splitlines(),
                         ["exited arm0 0", f"exited arm1 {-signal.SIGINT}"])
        self.assertEqual(result.stderr, "")

    def test_both_arms_fail_shutdown(self):
        for monitor_rc in (None, 0):
            with self.subTest(monitor_rc=monitor_rc):
                result = self.run_monitor("17", "23", monitor_rc=monitor_rc)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertEqual(result.stdout.splitlines(),
                                 ["exited arm0 17", "exited arm1 23"])
                self.assertEqual(result.stderr.strip(),
                                 "arm0 exited rc=17, arm1 exited rc=23")

    def test_monitor_exit_survives_both_shutdown_failures(self):
        result = self.run_monitor("17", "23", monitor_rc=41)
        self.assertEqual(result.returncode, 41, result.stderr)
        self.assertEqual(result.stdout.splitlines(),
                         ["exited arm0 17", "exited arm1 23"])

    def test_shutdown_status(self):
        for mode, arm_rc, status in (("0", 0, 0), ("default", -signal.SIGINT, 0),
                                     ("early", 0, 1), ("17", 17, 1)):
            with self.subTest(mode=mode):
                result = self.run_monitor(mode)
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertEqual(result.stdout.strip(), f"exited arm0 {arm_rc}")
                error = f"arm0 exited rc={arm_rc}" if status else ""
                self.assertEqual(result.stderr.strip(), error)
