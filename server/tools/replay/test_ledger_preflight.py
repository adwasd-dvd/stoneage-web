import hashlib
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import ledger_preflight as gate


class Preflight(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.ready = self.root / "READY"
        self.ready.touch()
        self.sources = self.root / "sources.txt"
        self.sources.write_text("control a\ncandidate b\n")
        self.control = self.root / "saserver-control"
        self.candidate = self.root / "saserver-candidate"
        self.control.write_bytes(b"one")
        self.candidate.write_bytes(b"two")
        for binary in (self.control, self.candidate):
            binary.chmod(0o700)
        self.manifest = self.root / "digests.txt"
        self.rehash()
        pins = patch.object(gate, "ARMS", {
            "control": ("a", hashlib.sha256(b"one").hexdigest()),
            "candidate": ("b", hashlib.sha256(b"two").hexdigest()),
        })
        pins.start()
        self.addCleanup(pins.stop)

    def rehash(self):
        self.manifest.write_text("".join(
            f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}\n"
            for path in (self.candidate, self.control)
        ))

    def test_valid_reverse_digest_order(self):
        gate.verify(self.root)

    def test_sources(self):
        for text in ("control old candidate older", "control b candidate a",
                     "control a candidate b control a"):
            with self.subTest(text=text), self.assertRaisesRegex(ValueError, "source"):
                self.sources.write_text(text)
                gate.verify(self.root)

    def test_self_consistent_wrong_binaries(self):
        for left, right in [(b"two", b"one"), (b"one", b"one"), (b"old", b"older")]:
            self.control.write_bytes(left)
            self.candidate.write_bytes(right)
            self.rehash()
            with self.assertRaisesRegex(ValueError, "manifest"):
                gate.verify(self.root)

    def test_pinned_manifest_changed_executable(self):
        self.candidate.write_bytes(b"one")
        with self.assertRaisesRegex(ValueError, "candidate binary"):
            gate.verify(self.root)

    def test_incomplete(self):
        for path in (self.ready, self.sources, self.manifest, self.control, self.candidate):
            data = path.read_bytes()
            path.unlink()
            with self.subTest(path=path), self.assertRaises((ValueError, OSError)):
                gate.verify(self.root)
            path.write_bytes(data)
            path.chmod(0o700)

    def test_same_version_rejects_mixed_sources(self):
        with self.assertRaisesRegex(ValueError, "source"):
            gate.verify(self.root, same_version=True)

    def test_same_version_rejects_mixed_manifest(self):
        self.sources.write_text("control b\ncandidate b\n")
        with self.assertRaisesRegex(ValueError, "manifest"):
            gate.verify(self.root, same_version=True)

    def prepare_matching_candidates(self):
        self.sources.write_text("control b\ncandidate b\n")
        self.control.write_bytes(self.candidate.read_bytes())
        self.rehash()

    def test_same_version_cli_accepts_matching_candidates(self):
        self.prepare_matching_candidates()
        with patch("sys.argv", ["ledger_preflight.py", str(self.root), "--same-version"]):
            self.assertEqual(gate.main(), 0)

    def test_default_rejects_matching_candidates(self):
        self.prepare_matching_candidates()
        with self.assertRaisesRegex(ValueError, "source"):
            gate.verify(self.root)

    def test_same_version_rejects_replaced_control_binary(self):
        self.prepare_matching_candidates()
        self.control.write_bytes(b"one")
        with self.assertRaisesRegex(ValueError, "control binary"):
            gate.verify(self.root, same_version=True)

    def test_same_version_rejects_two_old_builds(self):
        self.sources.write_text("control a\ncandidate a\n")
        self.candidate.write_bytes(self.control.read_bytes())
        self.rehash()
        with self.assertRaisesRegex(ValueError, "source"):
            gate.verify(self.root, same_version=True)

    def test_batch7_cli_and_binary_integrity(self):
        self.prepare_matching_candidates()
        self.sources.write_text("control c candidate c")
        with patch.object(gate, "BATCH7", ("c", hashlib.sha256(b"two").hexdigest())):
            with patch("sys.argv", ["ledger_preflight.py", str(self.root), "--batch7"]):
                self.assertEqual(gate.main(), 0)
            with self.assertRaisesRegex(ValueError, "source"):
                gate.verify(self.root, same_version=True)
            for arm, binary in (("control", self.control), ("candidate", self.candidate)):
                with self.subTest(arm=arm):
                    binary.write_bytes(b"one")
                    with self.assertRaisesRegex(ValueError, f"{arm} binary"):
                        gate.verify(self.root, batch7=True)
                    binary.write_bytes(b"two")
            self.control.write_bytes(b"one")
            self.rehash()
            with self.assertRaisesRegex(ValueError, "manifest"):
                gate.verify(self.root, batch7=True)

    def test_batch7_and_same_version_are_mutually_exclusive(self):
        with self.assertRaisesRegex(ValueError, "conflicting replay modes"):
            gate.verify(self.root, same_version=True, batch7=True)
        args = ["ledger_preflight.py", str(self.root), "--batch7", "--same-version"]
        with patch("sys.argv", args), patch("sys.stderr"), self.assertRaises(SystemExit) as exc:
            gate.main()
        self.assertEqual(exc.exception.code, 2)

    def test_batch7_rejects_old_and_mixed_sources(self):
        for left, right in (("b", "b"), ("b", gate.BATCH7[0]), (gate.BATCH7[0], "b")):
            self.sources.write_text(f"control {left} candidate {right}")
            with self.subTest(left=left, right=right), self.assertRaisesRegex(ValueError, "source"):
                gate.verify(self.root, batch7=True)
