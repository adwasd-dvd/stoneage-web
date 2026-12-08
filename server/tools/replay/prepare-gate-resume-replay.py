"""Run the baseline and candidate gate replays from one read-only SQLite seed."""

import argparse
from contextlib import closing
import os
from pathlib import Path
import signal
import sqlite3
import subprocess
import tempfile


def copy_seed(source, target):
    with closing(sqlite3.connect(source.as_uri() + "?mode=ro", uri=True)) as db:
        with closing(sqlite3.connect(target)) as copy:
            db.backup(copy)


def stop_on_signal(signum, _frame):
    raise SystemExit(128 + signum)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", type=Path, required=True)
    parser.add_argument("--baseline-overlay", type=Path, required=True)
    parser.add_argument("--candidate-overlay", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args()
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    if not command:
        parser.error("provide a foreground replay command after --")

    signal.signal(signal.SIGTERM, stop_on_signal)
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=True)
    for arm, overlay in (
        ("baseline", args.baseline_overlay), ("candidate", args.candidate_overlay)
    ):
        result = output / arm
        result.mkdir()
        with tempfile.TemporaryDirectory(prefix="gate-resume-db-", dir=result) as scratch:
            database = Path(scratch) / "resident-snapshot.db"
            copy_seed(args.baseline.resolve(), database)
            env = dict(
                os.environ,
                STONEAGE_REPLAY_DATABASE=str(database),
                STONEAGE_REPLAY_OVERLAY=str(overlay.resolve()),
                STONEAGE_FAST_REPLAY_OUTPUT=str(result),
            )
            subprocess.run(command, env=env, check=True)


if __name__ == "__main__":
    main()
