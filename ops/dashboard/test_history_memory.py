"""Read-only dashboard regressions for large resident histories (#2819)."""
import importlib.util
import io
import json
from pathlib import Path
import shutil
import sqlite3
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

_spec = importlib.util.spec_from_file_location("resident_dashboard", Path(__file__).with_name("server.py"))
board = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(board)


class Handler(board.Handler):
    def setup(self):
        self.rfile, self.wfile = io.BytesIO(self.request), io.BytesIO()

    def finish(self):
        self.headers_out, self.body = self.wfile.getvalue().split(b"\r\n\r\n", 1)

    def log_message(self, *args):
        pass


class HistoryTest(unittest.TestCase):
    profile = "ai-player:v1:1:history"

    def setUp(self):
        root = TemporaryDirectory()
        self.addCleanup(root.cleanup)
        self.path = Path(root.name).resolve() / ".local" / "saserver-ai.db"
        self.path.parent.mkdir()
        repo = patch.object(board, "REPO", self.path.parent.parent)
        repo.start()
        self.addCleanup(repo.stop)
        self.db = sqlite3.connect(self.path, timeout=0.1)
        self.addCleanup(self.db.close)
        self.db.executescript("""
            CREATE TABLE kv(key TEXT PRIMARY KEY, value TEXT);
            CREATE TABLE ai_resident_history(profile TEXT, seq INTEGER, event TEXT,
                                             PRIMARY KEY(profile,seq)) WITHOUT ROWID;
        """)
        self.db.execute("INSERT INTO kv VALUES (?,?)", (self.profile, json.dumps({
            "Name": "测试", "Items": "hidden", "aiHistory": [{"kind": "出售", "at": 1}]})))
        self.db.commit()

    def put(self, rows):
        self.db.executemany("INSERT INTO ai_resident_history VALUES (?,?,?)", (
            (self.profile, row["seq"], json.dumps(row, ensure_ascii=False)) for row in rows))
        self.db.commit()

    def request(self, view="", method="GET"):
        url = "/8802/api/resident-history?profile=" + self.profile + "&view=" + view
        return Handler(f"{method} {url} HTTP/1.1\r\nHost: localhost\r\n\r\n".encode(), ("127.0.0.1", 1), None)

    def test_download_pages_bounded_to_first_snapshot_and_release_db_before_io(self):
        events = [{"seq": 2*i, "text": "装备：弓 🏹", "at": i} for i in range(1, 1900)]
        self.put(events)
        self.db.execute("INSERT INTO ai_resident_history VALUES ('other', 2, '{}')")
        self.db.commit()
        with board.history_download(self.path, self.profile) as (length, chunks):
            parts = [next(chunks), next(chunks)]
            self.put([{"seq": 5000, "kind": "升级"}])  # would lock with a live reader
            parts.extend(chunks)
        self.assertGreaterEqual(len(parts), 6)
        data = b"".join(parts)
        self.assertEqual(len(data), length)
        self.assertEqual(json.loads(data)["events"], events)
        self.assertNotIn(b"hidden", data)
        get = self.request()
        self.assertIn(b"200 OK", get.headers_out)
        self.assertIn(b"Content-Disposition: attachment", get.headers_out)
        self.assertIn(f"Content-Length: {len(get.body)}".encode(), get.headers_out)
        self.assertEqual(json.loads(get.body)["events"][-1]["seq"], 5000)
        head = self.request(method="HEAD")
        self.assertIn(f"Content-Length: {len(get.body)}".encode(), head.headers_out)
        self.assertEqual(head.body, b"")

    def test_story_consumes_one_pass_and_keeps_last_200_highlights(self):
        rows = [{"seq": i, "kind": "装备", "at": 1700000000, "text": str(i)} for i in range(1, 2501)]
        self.put(rows)
        expected = board.resident_story(iter(rows))
        def consume(items):
            self.assertIs(iter(items), items)
            return original(items)
        original = board.resident_story
        with patch.object(board, "resident_story", side_effect=consume):
            result = json.loads(self.request("story").body)
        self.assertEqual(result["days"], expected["days"])
        self.assertEqual([h[2] for h in result["days"][0]["highlights"]],
                         [str(i) for i in range(2301, 2501)])
        self.assertTrue(result["has_archive"])
        self.assertNotIn("events", result)

    def test_slots_independent_and_returned_after_errors_and_disconnect(self):
        slot = Handler._history_slots["file"]
        with slot:
            self.assertIn(b"503", self.request().headers_out)
            self.assertIn(b"200", self.request("story").headers_out)
            self.assertIn(b"200", self.request("money").headers_out)
        self.put([{"seq": 1, "kind": "打算"}])
        with patch.object(board, "_history_chunks", return_value=iter_broken()):
            broken = self.request()
        self.assertIn(b"200", broken.headers_out)
        self.assertNotIn(b"503", broken.body)
        self.assertTrue(broken.close_connection)
        self.assertIn(b"200", self.request().headers_out)
        self.db.execute("UPDATE ai_resident_history SET event='no-json'")
        self.db.commit()
        for view in ("", "story"):
            self.assertIn(b"503", self.request(view).headers_out)
        self.db.execute("DELETE FROM ai_resident_history")
        self.db.commit()
        for view in ("", "story"):
            self.assertFalse(json.loads(self.request(view).body)["has_archive"])

    def test_verified_boundary_uses_hint_but_never_trusts_it(self):
        prior = f"retired-resident:v1:{self.profile}:1"
        def hint(seq):
            self.db.execute("INSERT OR REPLACE INTO kv VALUES (?,?)",
                            (prior, json.dumps({"aiHistory": [{"seq": seq}]})))
            self.db.commit()

        def lower():
            return board.recent_life_lower(self.db, self.profile, 2, 1000)

        hint(2)
        self.assertIsNone(lower())  # no marker even though a retired actor exists
        self.put([{"seq": 3, "kind": "新生涯", "text": "第 2 生涯开始"}])
        for value in (2, 3):
            hint(value)
            with patch.object(board, "life_marker", side_effect=AssertionError("full scan")):
                self.assertEqual(lower(), 1000)
        hint(500)
        self.assertEqual(lower(), 1000)  # stale hint falls back to the full exact lookup
        self.put([{"seq": 1100, "kind": "新生涯", "text": "第 2 生涯开始"},
                  {"seq": 1211, "kind": "新生涯", "text": "第 2 生涯重开"}])
        hint(3)
        self.assertEqual(lower(), 1211)  # newer marker within window wins

    @unittest.skipUnless(shutil.which("node"), "node unavailable")
    def test_story_selection_uses_one_reader_and_follows_latest_choice(self):
        script = Path(__file__).with_name("resident-story.js").read_text()
        check = r"""
const assert = require("node:assert/strict");
const calls = [], pending = [], box = {dataset:{},children:[],replaceChildren(){}};
let selected = "A";
const el = id => id === "game-story" ? box : id === "game-profile" ? {value:selected} : null;
const empty = s => s;
const AbortSignal = {timeout: x => x};
const fetch = (url, opt) => {
  calls.push([url, opt.signal]);
  return new Promise(resolve => pending.push(resolve));
};
renderStory("A");
renderStory(selected = "B");
renderStory(selected = "C");
assert.equal(calls.length, 1);
assert(calls[0][1] > 8000);
pending.shift()({ok:false,status:503});
setImmediate(() => {
  assert.equal(calls.length, 2);
  assert(calls[1][0].endsWith("profile=C"));
  assert.equal(storyCache.pending, "C");
  selected = "";
  pending.shift()({ok:false,status:503});
  setImmediate(() => assert.equal(storyCache.pending, null));
});
"""
        subprocess.run(["node", "-"], input=script + "\n" + check, text=True, check=True, timeout=8)


def iter_broken():
    yield b"{"
    raise BrokenPipeError()
