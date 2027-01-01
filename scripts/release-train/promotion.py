"""Offline same-binary promotion inventory. No network or service operations."""
import argparse
import json
import hashlib
import os
from pathlib import Path

from train import require, check_digest
from versions import fingerprint


def digest(path):
    require(path.is_file() and not path.is_symlink(), "missing file or link")
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def roots(trial):
    prefix = "fixtures/" if trial else ""
    build = "current/" if trial else ""
    return dict(client=prefix+"client", scripts=prefix+"scripts.json",
                data=build+"gamedata", exe=build+("saserver" if trial else "saserver-ai"))


def package_files(root):
    # rglob can silently omit an unreadable subtree, even if counts still match.
    with os.scandir(root) as entries:
        for entry in entries:
            require(not entry.is_symlink(), "linked package member")
            path = Path(entry.path)
            if entry.is_dir(follow_symlinks=False):
                yield from package_files(path)
            else:
                yield path


def inventory(root, trial):
    """The trial stores its distribution fixtures outside the source tree."""
    root = Path(root).resolve(strict=True)
    build = (root/"current").resolve(strict=True) if trial else root
    static = (root/"fixtures") if trial else root
    require(not static.is_symlink(), "linked fixtures")
    rows = {}
    for where, key in ((static, "client"), (build, "gamedata")):
        top = where/key
        require(top.is_dir() and not top.is_symlink(), "linked root")
        for path in package_files(top):
            rows[path.relative_to(where).as_posix()] = digest(path)
    rows["config.yaml"] = digest(build/"config.yaml")
    rows["scripts.json"] = digest(static/"scripts.json")
    files = {"client": 39, "gamedata": 4353}
    for folder, count in files.items():
        require(sum(name.startswith(folder+"/") for name in rows) == count, "unexpected "+folder)
    return dict(program=digest(root/roots(trial)["exe"]), inputs=roots(trial),
                distribution=fingerprint(rows), files=files,
                data=digest(build/"GAMEDATA.SHA256SUMS"))


def plan(trial, live, card, source, live_approval):
    """live_approval is an independently recorded digest of the actual prior program."""
    require(trial["inputs"] == roots(True) and live["inputs"] == roots(False), "unexpected inputs")
    require(live["program"] == check_digest(live_approval), "changed rollback baseline")
    require(trial["program"] == check_digest(card["binary"]) == digest(source), "rebuild or wrong bytes")
    require(trial["program"] != live["program"], "already running")
    require(trial["files"] == live["files"] == {"client":39, "gamedata":4353}, "inventory")
    for key in ("data", "distribution"):
        require(check_digest(trial[key]) == live[key], "distribution drift")
    require(type(card["trial_seconds"]) is int and card["trial_seconds"] >= 28800, "short trial")
    require(card["check_paths"] == 0, "requires separate manual path assessment")
    return dict(sha=check_digest(card["sha"], 40), tree=check_digest(card["tree"], 40),
                seal=check_digest(card["seal"]), ledger=check_digest(card["ledger"]),
                program=trial["program"], prior=live["program"], web=check_digest(card["web"]),
                distribution=trial["distribution"], status="eligible-for-isolated-checks")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="action", required=True)
    inv = sub.add_parser("inventory")
    inv.add_argument("side", choices=["trial", "live"])
    inv.add_argument("root", type=Path)
    ticket = sub.add_parser("plan")
    for key in ("trial", "live", "card", "source"):
        ticket.add_argument(key, type=Path)
    ticket.add_argument("prior")
    opt = parser.parse_args()
    if opt.action == "inventory":
        obj = inventory(opt.root, opt.side == "trial")
    else:
        obj = plan(*(json.loads(p.read_text()) for p in (opt.trial, opt.live, opt.card)),
                   opt.source, opt.prior)
    print(json.dumps(obj, sort_keys=True))
