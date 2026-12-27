import datetime as dt
import os
import subprocess
import tempfile
import unittest

from train import JST, Queue, window, route, release_card, soak
from versions import ledger, impact, fingerprint


def moment(hour, minute=0):
    return dt.datetime(2026, 12, 31, hour, minute, tzinfo=JST).timestamp()


class TestTrain(unittest.TestCase):
    def setUp(self):
        self.sha = "a" * 40
        self.old = "b" * 40
        self.q = Queue(":memory:")
        self.addCleanup(self.q.db.close)

    def test_slots(self):
        self.assertEqual([h for h in range(24) if window(moment(h)) and window(moment(h))[0] == "trial"],
                         [0, 4, 8, 12, 16, 20])
        self.assertEqual(window(moment(23)), ("prepare", "20270101-00"))
        self.assertEqual(window(moment(6)), ("promote", "20261231-06"))
        self.assertIsNone(window(moment(4, 10)))
        self.assertIsNone(window(moment(2)))

    def test_pin(self):
        def event(t, sha):
            return route(self.q, moment(t), sha, self.old, None)
        self.assertIsNone(event(3, self.old))
        self.assertEqual(event(4, self.sha)["kind"], "hold")
        self.q.record("prepare", "20261231-04", event(3, self.sha), lambda _: "delivered")
        self.assertEqual(event(4, self.sha)["kind"], "trial")
        self.assertEqual(event(4, "c" * 40)["kind"], "hold")
        self.assertIsNone(route(self.q, moment(6), self.sha, self.old, lambda: None))

    def test_unknown_not_repeated(self):
        with tempfile.TemporaryDirectory() as d:
            a, b = Queue(d+"/queue"), Queue(d+"/queue")
            try:
                with self.assertRaises(TimeoutError):
                    a.record("trial", "T", {"id": "T"}, lambda _: (_ for _ in ()).throw(TimeoutError()))
                self.assertEqual(b.record("trial", "T", {"id": "T"}, self.fail), "duplicate")
                self.assertEqual(b.get("trial", "T")[1], "unknown")
            finally:
                a.db.close()
                b.db.close()

    def test_handoff(self):
        sha, h = self.sha, "a" * 64
        book = dict(commits=[1], sha=sha, from_sha=self.old, display="S1", tree=sha,
                    ledger_sha256=h, manual_paths=[])
        m = dict(target="7640", old=self.old, sha=sha, web=h, prior=h, priorFiles=h,
                 priorBinaries=h, plan=h, inputs=h, fixture=h, inspect="d"*16,
                 proof=dict.fromkeys(["checks", "restorechecks", "drill.log"], h),
                 full=dict(id="a"*16, binary_sha256=h), qa=[])
        one = dict(line="origins", groups=dict.fromkeys("023", 1), total=3)
        two = dict(line="trio-open", groups=dict.fromkeys("012", 1), total=3)
        for n, lines in enumerate([[one], [one, two]], 1):
            m["qa"].append(dict(id=str(n)*16, slots=n, lines=lines, log=h))
        card = release_card(book, m, fingerprint(m))
        r = dict(state="verified", operation="publish", target="7640", running=sha,
                 sha=sha, binary=h, backups=2)
        self.assertEqual(soak(card, r, h, 28800)["sha"], sha)
        for receipt, binary, age in [(r, h, 28799), (r, "b"*64, 30000),
                                     (dict(r, state="reverted"), h, 99999),
                                     (dict(r, operation="rollback"), h, 99999)]:
            with self.assertRaises(ValueError):
                soak(card, receipt, binary, age)
        for x in [dict(m, target="5150"), dict(m, inspect="a"*16), dict(m, qa=m["qa"][:1])]:
            with self.assertRaises(ValueError):
                release_card(book, x, fingerprint(x))
        with self.assertRaises(ValueError):
            release_card(book, m, "0"*64)
        two["total"] = 5
        with self.assertRaises(ValueError):
            release_card(book, m, fingerprint(m))

    def test_impact(self):
        for path, key in (("server/cmd/saserver/client_compat/assist.css", "T"),
                          ("client/src/main.ts", "C"), ("client/src/proto.gen.ts", "P"),
                          ("server/internal/world/ai_resident.go", "A"),
                          ("server/internal/world/assist_tasks.go", "Q"), ("server/go.mod", "S"),
                          ("server/abc_test.go", ""), ("config.yaml", "K"), ("gamedata/item", "D"),
                          ("AGENTS.md", "?")):
            self.assertEqual(impact(path), key)

    def test_history(self):
        with tempfile.TemporaryDirectory() as d:
            self.addCleanup(os.chdir, os.getcwd())
            os.chdir(d)
            def git(*args):
                return subprocess.check_output(["git", "-c", "user.name=fixture",
                                                "-c", "user.email=test@example.invalid",
                                                "-c", "commit.gpgSign=false", *args]).decode().strip()
            git("init", "-q", "-b", "fixture")
            def commit(*paths):
                for p in paths:
                    with open(p, "a") as f:
                        f.write("change\n")
                git("add", ".")
                git("commit", "-q", "-m", "fixture")
                return git("rev-parse", "HEAD")
            base = commit("base")
            os.mkdir("server")
            first = commit("server/a.go", "server/b.go")
            end = commit("server/b.go", "config.yaml")
            a, b = ledger(end, base, base), ledger(end, first, base)
            self.assertEqual(a["counters"], b["counters"])
            self.assertEqual(b["counters"]["S"], 2)
            self.assertEqual(b["manual_paths"], ["config.yaml"])
            self.assertEqual(len(b["commits"]), 1)
            with self.assertRaises(ValueError):
                ledger(first, end, base)
            with self.assertRaises(ValueError):
                ledger("HEAD", base, base)
