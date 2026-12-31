import hashlib
import io
from pathlib import Path
import tempfile
import unittest
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

from sa_route import check, decide

def digest(data):
    return hashlib.sha256(data).hexdigest()


class TestRoute(unittest.TestCase):
    def test_routes(self):
        h = "b" * 40
        for card, person in [(20, "DEV-01"), (21, "DEV-02"), (22, "DEV-03"), (23, "QA")]:
            for stage, current, target, state in [
                ("deliver", person, "PM", "doing"), ("fix", "PM", person, "review")
            ]:
                with self.subTest(card=card, stage=stage):
                    d = decide(card, stage, h, h, current, state, "clear", "NOT_CHECKED")
                    self.assertEqual(d["owner"], target)
                    self.assertEqual(d["status"], "review" if stage == "deliver" else "todo")
                    for who, version, status, hist in [
                        (current, h, state, "pending"), (current, h, state, "handled"),
                        (current, h, state, "unknown"), (target, h, state, "clear"),
                        (current, "a"*40, state, "clear"), ("other", h, state, "clear"),
                        (current, h, "blocked", "clear"), (current, h, "closed", "clear")
                    ]:
                        self.assertNotIn("owner", decide(card, stage, h, version, who, status, hist, "NOT_CHECKED"))
        self.assertNotIn("owner", decide(18, "fix", h, h, "PM", "review", "clear", "NOT_CHECKED"))
        with self.assertRaises(ValueError):
            decide(21, "fix", "1234", "1234", "PM", "review", "clear", "NOT_CHECKED")

    def test_files(self):
        data = b"package world\n"
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            def run(raw, name="test.go", expected=data):
                (root / "opaque.zip").write_bytes(raw)
                return check(root, digest(raw), len(raw), name, digest(expected), len(expected))
            def pack(names, link=False):
                buf = io.BytesIO()
                with ZipFile(buf, "w") as z:
                    for n in names:
                        info = ZipInfo(n)
                        if link:
                            info.external_attr = 0o120777 << 16
                        z.writestr(info, data, compress_type=ZIP_DEFLATED)
                return buf.getvalue()
            good = pack(["test.go"])
            self.assertEqual(run(good), "MATCH")
            for bad in [good[:-3], b"not zip", pack(["../test.go"]), pack(["test.go", "two.go"]),
                        pack(["test.go"], True)]:
                self.assertEqual(run(bad), "INVALID")
            self.assertEqual(run(good, expected=data.upper()), "INVALID")
            self.assertEqual(check(root, "0"*64, len(good), "test.go", digest(data), len(data)), "MISSING")
            self.assertEqual(list(root.iterdir()), [root / "opaque.zip"])

class TestInbox(unittest.TestCase):
    def test_realistic_backlog(self):
        from sa_route import inbox
        def card(n, status, owner="PM"):
            return dict(number=n, ref=f"RAK-{n}", id=str(n), status=status, owner=owner,
                        updatedAt="2026-12-31T11:00:00Z")
        jobs = [card(18, "doing"), card(21, "review"), card(20, "review"),
                card(22, "blocked"), card(23, "blocked", "QA")]
        self.assertEqual([r["card"] for r in inbox(jobs * 13, "PM")], [20,21,18,22])
        self.assertEqual(inbox(jobs, "QA")[0]["action"], "WAIT_EVIDENCE")
        self.assertEqual(inbox(jobs, "DEV-01"), [])
        for invalid in [card(20, "doing"), card(20, "review", "QA"),
                        dict(card(20, "review"), ref="RAK-21"), dict(card(20,"review"), archivedAt="1")]:
            with self.assertRaises(ValueError):
                inbox(jobs + [invalid], "PM")

    def test_native_board_no_number(self):
        from sa_route import board
        row = dict(id="abc",ref="RAK-21",assigneeBotId="p",updatedAt="2026-12-31",status="review")
        page = dict(tickets=[row,row],people={"p":"PM"})
        self.assertEqual([a["card"] for a in board(page,"PM")], [21])
        for bad in [dict(page,nextCursor="x"),dict(page,tickets=[dict(row,number=20)]),
                    dict(page,tickets=[dict(row,ref="abc")]),dict(page,tickets=None)]:
            with self.assertRaises(ValueError):
                board(bad,"PM")
