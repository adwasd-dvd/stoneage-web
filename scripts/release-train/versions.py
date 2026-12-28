"""Source ledger for #2771. Only committed trees, no build, tag or rollout."""
import argparse
import hashlib
import json
import re
import subprocess
from pathlib import PurePosixPath

BASE = "23678a186bd837fdbe018da6f2d1e5b21124f731"
KEYS = "SCTADQKP"


def git(*args):
    return subprocess.check_output(["git", "--no-replace-objects", *args])


def impact(path):
    """Conservative source ownership, not a claim of runtime activation."""
    source = PurePosixPath(path)
    name = source.name
    if name.endswith(("_test.go", ".test.ts", ".test.js")) or path.startswith(
            ("docs/", "server/tests/", "scripts/", "client/test/", "client/tests/")):
        return ""
    # Fixture snapshots can have production extensions, e.g. a frozen battle.ts.
    if path.startswith(("server/", "proto/")) and "testdata" in source.parts[:-1]:
        return ""
    if path.startswith(("client/", "server/cmd/saserver/client_compat/")) and name.endswith(
            (".test.mjs", ".test.cjs")):
        return ""
    if path.startswith(("proto/", "server/internal/proto/")) or name == "proto.gen.ts":
        return "P"
    if path.startswith(("assets/", "gamedata/")):
        return "D"
    if path in ("config.yaml", "config.local.yaml"):
        return "K"
    if path.startswith("server/internal/world/"):
        if name.startswith("ai_"):
            return "A"
        if name.startswith(("assist", "training_", "script")):
            return "Q"
    if path.startswith(("client/", "server/cmd/saserver/client_")):
        return "T" if re.search(r"(^|[/_.-])(assist|stw)([/_.-]|$)", path) else "C"
    if path.startswith("server/"):
        return "S"
    return "?"


def changes(parent, rev):
    raw = git("diff", "--no-ext-diff", "--no-renames", "--name-only", "-z", parent, rev)
    return [s.decode("utf-8") for s in raw.split(b"\0") if s]


def fingerprint(data):
    return hashlib.sha256(json.dumps(data, sort_keys=True, separators=(",", ":")).encode()).hexdigest()


def ledger(head, previous, base=BASE):
    for ref in (head, previous, base):
        if not re.fullmatch("[0-9a-f]{40}", ref) or git("rev-parse", ref+"^{commit}").decode().strip() != ref:
            raise ValueError("expected full commit")
    history = git("rev-list", "--first-parent", "--reverse", base+".."+head).decode().split()
    counts = dict.fromkeys(KEYS, 0)
    parent = base
    events = []
    in_batch = previous == base
    manual = set()
    for rev in history:
        parents = git("show", "-s", "--format=%P", rev).decode().split()
        if not parents or parents[0] != parent:
            raise ValueError("baseline outside first-parent chain")
        paths = changes(parent, rev)
        touched = {impact(p) for p in paths}
        modules = "".join(k for k in KEYS if k in touched)
        for k in modules:
            counts[k] += 1
        if in_batch:
            manual.update(p for p in paths if impact(p) == "?" or re.search(
                r"(save|schema|migrat|persist|\.sql$|config\.|^ops/|^\.github/)", p, re.I))
            events.append(dict(sha=rev, modules=modules, parents=parents))
        parent = rev
        in_batch |= parent == previous
    if parent != head or not in_batch:
        raise ValueError("unexpected release order")
    net = changes(previous, head)
    result = dict(format=1, base=base, from_sha=previous, sha=head,
                  tree=git("rev-parse", head+"^{tree}").decode().strip(),
                  counters=counts, display=" ".join(k+str(v) for k, v in counts.items()),
                  commits=events, changes=len(net), paths_hash=fingerprint(net),
                  manual_paths=sorted(manual))
    return dict(result, ledger_sha256=fingerprint(result))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("previous")
    parser.add_argument("head")
    args = parser.parse_args()
    print(json.dumps(ledger(args.head, args.previous), indent=2))
