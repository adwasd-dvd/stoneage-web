r"""Check the #615 replay bin directory before taking a snapshot.

By default the two arms use different builds. With --same-version both must
use the pinned #699 candidate. --batch7 requires the #709 merge on both arms.
For an off/on comparison, verify STONEAGE_AI_LEDGER
separately at runtime for each arm.

Run python3 ledger_preflight.py BIN under the caller's build/replay lock.
Keep that lock through the replay and propagate failures at both entry points.
This read-only check cannot prevent a subsequent replacement of the files.

sources.txt lists the control and candidate source SHAs in that order,
with each SHA preceded by its arm name. The legacy hashes use the #700
ledger_windows.py overlay at 112102088.

To reproduce the batch 7 hash with Go 1.27.1, run:

    git archive 87fe182fdde76cea601d42e9b6560f842e5dae7f server | tar -x -C BUILD_ROOT
    cd BUILD_ROOT/server
    python3 -B tools/replay/ledger_windows.py overlay DIR
    CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=mod GOOS=linux GOARCH=amd64 GOAMD64=v1 \
        go build -p 1 -trimpath -buildvcs=false -overlay=DIR/overlay.json ./cmd/saserver

Use absolute paths for BUILD_ROOT (an empty directory) and DIR (a new directory). Build directly from the
generated overlay without running gofmt on it.
"""
import argparse
import hashlib
import os
from pathlib import Path
import sys


ARMS = {
    "control": ("44edb4026358ec7f6518be6f4ae3db4dc774b32e",
                "d402e9b209ffeea50c8cc9a8e17378454c84a4b8987727a738293e6be3f10a6b"),
    "candidate": ("656db0ed1abbae15f54fcfbe1d8fda6d48c43b11",
                  "a2d53e9a701d06e0248073269cf97a54bdef34633379e997c25a8e2c851d86fe"),
}


BATCH7 = ("87fe182fdde76cea601d42e9b6560f842e5dae7f",
          "9f6b0726c90f8b10c320d908ec4dd526cb8726a98dda31c0333fdb8a927cc7e2")


def verify(directory, *, same_version=False, batch7=False):
    if same_version and batch7:
        raise ValueError("conflicting replay modes")
    arms = ARMS
    if same_version or batch7:
        pin = BATCH7 if batch7 else ARMS["candidate"]
        arms = dict.fromkeys(ARMS, pin)
    if not (directory / "READY").is_file():
        raise ValueError("missing READY")
    sources = (directory / "sources.txt").read_text(encoding="ascii").split()
    if sources != [word for arm, (sha, _) in arms.items() for word in (arm, sha)]:
        raise ValueError("unexpected source pair")
    digests = (directory / "digests.txt").read_text(encoding="ascii").splitlines()
    expected = [f"{digest}  saserver-{arm}" for arm, (_, digest) in arms.items()]
    if sorted(digests) != sorted(expected):
        raise ValueError("unexpected digest manifest")
    for arm, (_, digest) in arms.items():
        binary = directory / f"saserver-{arm}"
        if not binary.is_file() or not os.access(binary, os.X_OK):
            raise ValueError(f"{arm} executable missing")
        sha = hashlib.sha256()
        with binary.open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                sha.update(chunk)
        if sha.hexdigest() != digest:
            raise ValueError(f"{arm} binary mismatch")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument("--batch7", action="store_true",
                       help="Require the batch 7 replay build on both arms.")
    modes.add_argument(
        "--same-version", action="store_true",
        help="Require the pinned #699 candidate on both arms. "
             "Verify runtime ledger settings separately.",
    )
    args = parser.parse_args()
    try:
        verify(args.directory, same_version=args.same_version, batch7=args.batch7)
    except (ValueError, OSError) as exc:
        print(f"ledger replay refused: {exc}", file=sys.stderr)
        return 65
    return 0


if __name__ == "__main__":
    sys.exit(main())
