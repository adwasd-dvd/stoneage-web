import datetime as dt
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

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

    def test_japan_new_year_from_utc(self):
        # Don't use the implementation's JST constant to compute the input.
        utc = dt.datetime(2026, 12, 31, 15, 6, tzinfo=dt.timezone.utc)
        self.assertEqual(window((utc - dt.timedelta(hours=1)).timestamp()),
                         ("prepare", "20270101-00"))
        self.assertEqual(window(utc.timestamp()), ("trial", "20270101-00"))
        self.assertEqual(window((utc + dt.timedelta(hours=6)).timestamp()),
                         ("promote", "20270101-06"))

    def test_pin(self):
        def event(t, sha):
            return route(self.q, moment(t), sha, self.old, None)
        self.assertIsNone(event(3, self.old))
        self.assertEqual(event(4, self.sha)["kind"], "hold")
        self.q.record("prepare", "20261231-04", event(3, self.sha), lambda _: "delivered")
        self.assertEqual(event(4, self.sha)["kind"], "trial")
        self.assertEqual(event(4, "c" * 40)["kind"], "hold")
        # Same candidate, but the installed version changed after preparation.
        self.assertEqual(route(self.q, moment(4), self.sha, "c" * 40, None)["kind"], "hold")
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
        for x in [dict(m, target="5150"), dict(m, inspect="a"*16),
                  dict(m, qa=m["qa"][:1]), dict(m, old="c"*40)]:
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

    def test_fixtures_and_runtime_files(self):
        compat = "server/cmd/saserver/client_compat/"
        for path in ("client/test/drop-modal.cjs", compat+"assist.test.mjs",
                     compat+"ui.test.cjs", "server/cmd/saserver/testdata/battle_a89d3c3d.ts",
                     "proto/testdata/pets_feedable_egg.json"):
            with self.subTest(path=path):
                self.assertEqual(impact(path), "")
        for path, key in ((compat+"assist.mjs", "T"), (compat+"battle.mjs", "C"),
                          ("client/src/drop-modal.cjs", "C"), ("server/internal/battle/combo.go", "S"),
                          ("server/internal/world/testdata_loader.go", "S"),
                          ("gamedata/testdata/item", "D"), ("proto/pets.proto", "P")):
            with self.subTest(path=path):
                self.assertEqual(impact(path), key)

    def repository(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, os.getcwd())
        os.chdir(tmp.name)

        def git(*args):
            return subprocess.check_output(["git", "-c", "user.name=fixture",
                                            "-c", "user.email=test@example.invalid",
                                            "-c", "commit.gpgSign=false", *args]).decode().strip()

        git("init", "-q", "-b", "fixture")

        def commit(*paths):
            for p in paths:
                Path(p).parent.mkdir(exist_ok=True, parents=True)
                with open(p, "a") as f:
                    f.write("change\n")
            git("add", ".")
            git("commit", "-q", "-m", "fixture")
            return git("rev-parse", "HEAD")

        return git, commit

    def test_history(self):
        _, commit = self.repository()
        base = commit("base")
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

    def test_first_parent_and_test_only_revision(self):
        git, commit = self.repository()
        base = commit("base")
        first = commit("server/game.go")
        git("checkout", "-qb", "client-fix")
        commit("client/src/battle.ts", "server/cmd/saserver/testdata/battle_a89d3c3d.ts")
        side = commit("client/src/battle.ts")
        git("checkout", "-q", "fixture")
        git("merge", "--no-ff", "-qm", "one integration", "client-fix")
        integrated = git("rev-parse", "HEAD")
        tests = commit("client/test/drop-modal.cjs", "server/cmd/saserver/client_compat/assist.test.mjs")
        final = commit("server/internal/battle/combo.go", "server/internal/battle/combo_test.go")
        book = ledger(final, first, base)
        self.assertEqual([(rev["sha"], rev["modules"]) for rev in book["commits"]],
                         [(integrated, "C"), (tests, ""), (final, "S")])
        self.assertEqual(book["display"], "S2 C1 T0 A0 D0 Q0 K0 P0")
        self.assertEqual(ledger(final, tests, base)["display"], book["display"])
        with self.assertRaises(ValueError):
            ledger(final, side, base)
