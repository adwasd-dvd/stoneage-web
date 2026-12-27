import hashlib
import tempfile
import unittest
from pathlib import Path
from promotion import inventory, plan


class Promotion(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.bin = Path(tmp.name)/"candidate"
        self.bin.write_bytes(b"exact trial program")
        h = hashlib.sha256(self.bin.read_bytes()).hexdigest()
        self.trial = dict(program=h, distribution="a"*64, data="b"*64, files={"client":39,"gamedata":4353})
        self.live = dict(self.trial, program="c"*64)
        self.card = dict(sha="e"*40, tree="f"*40, binary=h, trial_seconds=28800, check_paths=0,
                         seal="1"*64, ledger="3"*64, web="4"*64)

    def test_eligible(self):
        result = plan(self.trial,self.live,self.card,self.bin,self.live["program"])
        self.assertEqual(result["prior"], self.live["program"])
        self.assertEqual(result["program"], self.trial["program"])
        self.assertEqual(result["status"], "eligible-for-isolated-checks")

    def test_refuse(self):
        for trial, live, card in [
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
