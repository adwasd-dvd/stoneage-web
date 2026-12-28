import hashlib
import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock
from promotion import inventory, plan, roots


class Promotion(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.bin = Path(tmp.name)/"candidate"
        self.bin.write_bytes(b"exact trial program")
        h = hashlib.sha256(self.bin.read_bytes()).hexdigest()
        self.trial = dict(inputs=roots(True), program=h, distribution="a"*64, data="b"*64, files={"client":39,"gamedata":4353})
        self.live = dict(self.trial, inputs=roots(False), program="c"*64)
        self.card = dict(sha="e"*40, tree="f"*40, binary=h, trial_seconds=28800, check_paths=0,
                         seal="1"*64, ledger="3"*64, web="4"*64)

    def test_eligible(self):
        result = plan(self.trial,self.live,self.card,self.bin,self.live["program"])
        self.assertEqual(result["prior"], self.live["program"])
        self.assertEqual(result["program"], self.trial["program"])
        self.assertEqual(result["status"], "eligible-for-isolated-checks")

    def test_refuse(self):
        for trial, live, card in [
                (dict(self.trial,inputs=roots(False)), self.live, self.card),
                (self.trial, dict(self.live,program="0"*64), self.card),
                (self.trial, dict(self.live,distribution="0"*64), self.card),
                (self.trial, self.live, dict(self.card,trial_seconds=28799)),
                (self.trial, self.live, dict(self.card,check_paths=1)),
                (self.trial, self.live, dict(self.card,binary="0"*64))]:
            with self.assertRaises(ValueError):
                plan(trial,live,card,self.bin,self.live["program"])
        self.bin.write_bytes(b"rebuilt")
        with self.assertRaises(ValueError):
            plan(self.trial,self.live,self.card,self.bin,self.live["program"])

    def test_link(self):
        (self.bin.parent/"client").symlink_to(self.bin.parent)
        with self.assertRaises(ValueError):
            inventory(self.bin.parent,False)

    def test_distributions(self):
        directory = self.bin.parent
        trial = directory/"trial"
        live = directory/"live"
        for where in [trial/"fixtures", live]:
            (where/"client").mkdir(parents=True)
            (where/"scripts.json").write_bytes(b"[]")
            for n in range(39):
                (where/"client"/str(n)).write_bytes(b"client")
        for where in [trial/"current", live]:
            (where/"gamedata").mkdir(parents=True)
            for n in range(4353):
                (where/"gamedata"/str(n)).write_bytes(b"data")
            for name in ["GAMEDATA.SHA256SUMS", "config.yaml"]:
                (where/name).write_bytes(b"same")
        (trial/"current/saserver").write_bytes(self.bin.read_bytes())
        (live/"saserver-ai").write_bytes(b"old")
        a, b = inventory(trial, True), inventory(live, False)
        self.assertEqual(plan(a,b,self.card,self.bin,b["program"])["program"],a["program"])
        # The counts still match if a directory cannot be listed. Simulate
        # this deterministically, even for an account that can read mode 000.
        blocked = (trial/"fixtures/client").resolve()/"extra"
        blocked.mkdir()
        (blocked/"unseen").write_bytes(b"extra")
        original = os.scandir

        def deny_one(path):
            if Path(path) == blocked:
                raise PermissionError("fixture")
            return original(path)

        with mock.patch("os.scandir", side_effect=deny_one):
            with self.assertRaisesRegex(PermissionError, "fixture"):
                inventory(trial, True)
        with self.assertRaisesRegex(ValueError, "unexpected client"):
            inventory(trial, True)
        (blocked/"unseen").unlink()
        (trial/"fixtures/client/0").write_bytes(b"drift")
        with self.assertRaises(ValueError):
            plan(inventory(trial,True),b,self.card,self.bin,b["program"])
        (trial/"fixtures/client/0").rename(trial/"extra")
        with self.assertRaises(ValueError):
            inventory(trial,True)
