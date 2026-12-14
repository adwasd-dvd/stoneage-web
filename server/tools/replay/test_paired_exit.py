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
