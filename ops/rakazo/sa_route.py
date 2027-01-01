"""NPC ticket handoff decisions. No network, ticket writes, extraction or execution."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import stat
import struct
import sys
from zipfile import BadZipFile, ZipFile, ZIP_DEFLATED, ZIP_STORED
import zlib

AUTHORS = {18: "DEV-01", 20: "DEV-01", 21: "DEV-02", 22: "DEV-03", 23: "QA"}
MAX = 4 * 1024 * 1024


def decide(card, stage, head, current, owner, state, history, evidence):
    """Only the original ticket can wake a peer. Ambiguity never permits a retry."""
    if card not in AUTHORS or stage not in ("deliver", "fix", "accept"):
        raise ValueError("unsupported card/stage")
    if not all(re.fullmatch("[0-9a-f]{40}|[0-9a-f]{64}", v) for v in (head, current)):
        raise ValueError("full git id / SHA256 required")
    key = f"RAK-{card}/{stage}/{head}"
    sender, receiver = (("PM", AUTHORS[card]) if stage == "fix"
                        else (AUTHORS[card], "PM"))
    def result(action):
        return {"key": key, "action": action}
    if head != current:
        return result("STOP_STALE")
    if owner not in ("PM", AUTHORS[card]) or state in ("done", "closed"):
        return result("STOP_CARD")
    if history not in {"clear", "pending", "handled"}:
        return result("CHECK_ORIGINAL")
    if history == "handled":
        return result("ALREADY_HANDLED")
    if evidence in ("MISSING", "INVALID"):
        return result("CHECK_ORIGINAL" if evidence == "MISSING" else "STOP_BYTES")
    if stage == "accept":
        return result("VERIFY_RECEIPT" if evidence == "MATCH" and owner == "PM"
                      else "CHECK_ORIGINAL")
    if history == "pending":
        return result("FOLLOW_EXISTING")
    if state == "blocked":
        return result("CHECK_DEPENDENCY")
    if card == 18:
        return result("KEEP_PM_ON_PARENT")
    if owner == receiver:
        return result("ALREADY_ROUTED")
    if owner != sender or history != "clear":
        return result("CHECK_ORIGINAL")
    if state != {"fix": "review", "deliver": "doing"}[stage]:
        return result("CHECK_STAGE")
    return dict(result("TRANSFER_ONCE"), owner=receiver,
                status="todo" if stage == "fix" else "review")


def inspect_zip(data, member, digest, size):
    # Single regular file only. Never extract or use archive names as filesystem paths.
    eocd = struct.unpack("<4s4H2LH", data[-22:])
    if eocd[:5] != (b"PK\x05\x06", 0, 0, 1, 1) or eocd[-1] or eocd[5] > 1024:
        return False
    with ZipFile(io.BytesIO(data)) as package:
        if len(package.infolist()) != 1:
            return False
        info = package.infolist()[0]
        if (info.orig_filename != member or info.header_offset or info.flag_bits & 1
                or stat.S_IFMT(info.external_attr >> 16) not in (0, stat.S_IFREG)
                or info.compress_type not in (ZIP_STORED, ZIP_DEFLATED)
                or info.file_size != size):
            return False
        with package.open(info) as stream:
            content = stream.read(MAX + 1)
        return len(content) == size and hashlib.sha256(content).hexdigest() == digest


def check(folder, archive, length, member, digest, size):
    if not (0 < length <= MAX and 0 < size <= MAX
            and all(re.fullmatch("[0-9a-f]{64}", x) for x in (archive, digest))
            and re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9._-]{0,159}", member)):
        raise ValueError("invalid file index")
    if not folder.is_dir() or folder.is_symlink():
        return "MISSING"
    for path in folder.glob("*.zip"):
        try:
            st = path.lstat()
            if not stat.S_ISREG(st.st_mode) or st.st_size != length:
                continue
            with os.fdopen(os.open(path, os.O_NOFOLLOW | os.O_RDONLY | os.O_NONBLOCK), "rb") as f:
                if not os.path.samestat(st, os.fstat(f.fileno())):
                    continue
                data = f.read(length + 1)
        except OSError:
            continue
        if len(data) != length or hashlib.sha256(data).hexdigest() != archive:
            continue
        try:
            return "MATCH" if inspect_zip(data, member, digest, size) else "INVALID"
        except (BadZipFile, RuntimeError, EOFError, ValueError, struct.error, zlib.error, OSError):
            return "INVALID"
    return "MISSING"


def inbox(items, seat):
    """Coalesce by ticket, prefer fresh state over stale chat, reject conflicts."""
    if seat not in {"PM", *AUTHORS.values()}:
        raise ValueError("unknown seat")
    cards = {}
    for t in items:
        n = t["number"]
        if n not in AUTHORS and n != 19:
            continue
        if t["ref"] != f"RAK-{n}" or not t["id"] or t.get("archivedAt"):
            raise ValueError("mismatched or archived card")
        if n in cards and cards[n] != t:
            raise ValueError("conflicting snapshots: read original card")
        cards[n] = t
    queue = []
    for n, t in cards.items():
        state = t["status"]
        if state in ("done", "closed"):
            continue
        owner = t["owner"]
        if owner not in ("PM", AUTHORS.get(n, "PM")):
            raise ValueError("unexpected owner")
        if owner != seat:
            continue
        kind = {"todo":"TAKE_ORIGINAL", "review":"CHECK_DELIVERY",
                "doing":"CONTINUE_EXISTING", "blocked":"WAIT_EVIDENCE"}[state]
        if n in (18, 19):
            kind = "COORDINATE" if state != "blocked" else "WAIT_EVIDENCE"
        queue.append({"card": n, "action": kind, "updatedAt": t["updatedAt"]})
    rank = ["CHECK_DELIVERY", "TAKE_ORIGINAL", "CONTINUE_EXISTING", "COORDINATE", "WAIT_EVIDENCE"]
    return sorted(queue, key=lambda row: (rank.index(row["action"]), row["updatedAt"], row["card"]))


def board(payload, seat):
    if payload.get("nextCursor") or not isinstance(payload["tickets"], list):
        raise ValueError("complete board pages required")
    items = []
    for row in payload["tickets"]:
        ref = row["ref"]
        if not re.fullmatch(r"RAK-[1-9][0-9]*", ref):
            raise ValueError("resolve opaque references with ticket_get")
        n = int(ref[4:])
        if row.get("number", n) != n:
            raise ValueError("number mismatch")
        if n in AUTHORS or n == 19:
            items.append(dict(number=n, ref=ref, id=row["id"], status=row["status"],
                              owner=payload["people"][row["assigneeBotId"]],
                              updatedAt=row["updatedAt"], archivedAt=row.get("archivedAt")))
    return inbox(items, seat)


def main():
    if sys.argv[1:2] == ["inbox"]:
        try:
            payload = json.load(sys.stdin)
            print(json.dumps(board(payload, sys.argv[2])))
        except (ValueError, IndexError, TypeError, KeyError, AttributeError):
            sys.exit("STOP: refresh ticket snapshot and current seat mapping")
        return
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("card", type=int, choices=AUTHORS)
    p.add_argument("stage", choices=["deliver", "fix", "accept"])
    p.add_argument("head", help="full handoff revision or file digest")
    p.add_argument("current", help="independently read current revision or digest")
    p.add_argument("owner", help="current ticket owner")
    p.add_argument("state", choices="todo doing review blocked done closed".split())
    p.add_argument("history", choices="clear pending handled unknown".split(),
                   help="clear only after checking this key, open requests and recipient availability")
    p.add_argument("--zip", nargs=5, metavar=("ZIP_SHA", "ZIP_BYTES", "FILE", "FILE_SHA", "BYTES"))
    p.add_argument("--folder", type=Path, default=Path.home() / "attachments")
    a = p.parse_args()
    evidence = "NOT_CHECKED"
    try:
        if a.zip:
            archive, length, member, digest, size = a.zip
            if a.stage != "accept" or a.head != digest:
                p.error("accept requires full file SHA256 as head")
            evidence = check(a.folder, archive, int(length), member, digest, int(size))
        decision = decide(a.card, a.stage, a.head, a.current, a.owner, a.state, a.history, evidence)
    except ValueError as exc:
        p.error(str(exc))
    print(json.dumps(dict(decision, file=evidence), sort_keys=True))


if __name__ == "__main__":
    main()
