"""Local, advisory plan. Does not read messages, send, grant or write."""
import hashlib
import json
import re
import sys

SEATS = {"PM", "QA", "DEV-01", "DEV-02", "DEV-03"}
# Only passive, completed evidence for the SAME request can share a response.
# Never postpone an available item to fill a batch.
KEYS = {"sender", "receiver", "request", "issue", "card", "head",
        "stage", "evidence", "kind", "part"}


def token(value):
    return isinstance(value, str) and re.fullmatch(r"[a-zA-Z0-9_.-]{1,100}", value)


def plan(rows):
    if not isinstance(rows, list) or not rows or len(rows) > 200:
        raise ValueError("expected 1..200 receipts")
    output, seen = [], {}
    evidence = set()
    for i, row in enumerate(rows):
        if (not isinstance(row, dict) or set(row) != KEYS
                or not all(token(row[k]) for k in KEYS)
                or row["sender"] not in SEATS or row["receiver"] not in SEATS
                or row["sender"] == row["receiver"]
                or not re.fullmatch("[1-9][0-9]*",row["issue"])
                or not re.fullmatch("RAK-[1-9][0-9]*",row["card"])
                or not re.fullmatch("[a-f0-9]{40}|[a-f0-9]{64}",row["head"])):
            raise ValueError("check original at index " + str(i))
        group = tuple(row[k] for k in ("sender","receiver","request","issue","card","head","stage"))
        key = group + (row["part"],)
        if key in seen:
            raise ValueError("conflicting or repeated evidence; verify original at index " + str(i))
        proof = row["evidence"].lower()
        if (group, proof) in evidence or proof in (hashlib.sha256(b"").hexdigest(), hashlib.sha1(b"").hexdigest()):
            raise ValueError("duplicate or empty evidence at index " + str(i))
        evidence.add((group, proof))
        seen[key] = i
        if row["kind"] != "complete":
            output.append({"action":"SEPARATE_NOW", "indices":[i]})
        elif (output and output[-1]["action"] == "ONE_RESULT"
              and prior == group and len(output[-1]["indices"]) < 4):
            output[-1]["indices"].append(i)
        else:
            output.append({"action":"ONE_RESULT", "indices":[i]})
        prior = group
    return output


if __name__ == "__main__":
    try:
        print(json.dumps(plan(json.load(sys.stdin))))
    except (TypeError, ValueError) as exc:
        sys.exit("STOP " + str(exc))
