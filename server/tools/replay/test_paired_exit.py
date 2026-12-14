import signal
from types import SimpleNamespace
import unittest

from paired_exit import check_arm_exits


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
