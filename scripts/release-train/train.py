"""Batch accounting. All actions go to the PM, never a shell or a game."""
import datetime as dt
import hashlib
import json
import re
import sqlite3

JST = dt.timezone(dt.timedelta(hours=9))


def window(now):
    """First 10 minutes only. Prepare one hour before trial."""
    t = dt.datetime.fromtimestamp(now, JST)
    if t.minute >= 10:
        return None
    if t.hour % 4 == 3:
        kind = "prepare"
        t += dt.timedelta(hours=1)
    elif t.hour % 4 == 0:
        kind = "trial"
    elif t.hour == 6:
        kind = "promote"
    else:
        return None
    return kind, t.strftime("%Y%m%d-%H")


def require(value, reason):
    if not value:
        raise ValueError(reason)


def check_digest(text, size=64):
    require(isinstance(text, str) and re.fullmatch("[a-f0-9]{%d}" % size, text), "digest")
    return text


def release_card(book, manifest, seal):
    """Verify linkage of the PM console's immutable stage report. No signature implied."""
    require(hashlib.sha256(json.dumps(manifest, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
            == check_digest(seal), "seal")
    require(manifest["target"] == "7640" and manifest["sha"] == book["sha"]
            and manifest["old"] == book["from_sha"] and book["commits"], "wrong batch")
    for name in ("web", "prior", "priorFiles", "priorBinaries", "plan", "inputs", "fixture"):
        check_digest(manifest[name])
    for name in ("checks", "restorechecks", "drill.log"):
        check_digest(manifest["proof"][name])
    require(len(manifest["qa"]) == 2, "simulation runs")
    tasks = [manifest["full"]["id"], manifest["inspect"]]
    for run, expected in zip(manifest["qa"], [["origins"], ["origins", "trio-open"]]):
        require(run["slots"] == len(expected) and [x["line"] for x in run["lines"]] == expected, "lines")
        for line in run["lines"]:
            groups = line["groups"]
            require(set(groups) == set("023" if line["line"] == "origins" else "012")
                    and all(type(x) is int and x > 0 for x in groups.values())
                    and sum(groups.values()) == line["total"], "incomplete run")
        check_digest(run["log"])
        tasks.append(run["id"])
    require(len({check_digest(x, 16) for x in tasks}) == 4, "duplicate task")
    return dict(sha=book["sha"], tree=book["tree"], previous=book["from_sha"],
                modules=book["display"], ledger=book["ledger_sha256"], seal=seal,
                binary=check_digest(manifest["full"]["binary_sha256"]),
                rollback=manifest["prior"], web=manifest["web"], check_paths=len(book["manual_paths"]))


def soak(card, receipt, binary, uptime):
    require(receipt["state"] == "verified" and receipt["operation"] in ("publish", "return")
            and receipt["target"] == "7640" and receipt["running"] == receipt["sha"] == card["sha"]
            and receipt["binary"] == card["binary"] == binary and receipt["backups"] == 2,
            "trial mismatch")
    require(type(uptime) is int and uptime >= 8 * 3600, "insufficient continuous runtime")
    return dict(card, trial_seconds=uptime)


class Queue:
    """Store before sending. An ambiguous delivery never triggers a second submission."""
    def __init__(self, path):
        self.db = sqlite3.connect(path, timeout=3)
        self.db.execute("CREATE TABLE IF NOT EXISTS slots (kind TEXT, slot TEXT, event TEXT, "
                        "state TEXT, PRIMARY KEY(kind, slot))")

    def get(self, kind, slot):
        row = self.db.execute("SELECT event,state FROM slots WHERE kind=? AND slot=?", (kind, slot)).fetchone()
        return (json.loads(row[0]), row[1]) if row else (None, None)

    def record(self, kind, slot, event, deliver):
        with self.db:
            count = self.db.execute("INSERT OR IGNORE INTO slots VALUES (?,?,?,?)",
                                    (kind, slot, json.dumps(event), "unknown")).rowcount
        if not count:
            return "duplicate"
        status = deliver(event) if event else "skipped"
        with self.db:
            self.db.execute("UPDATE slots SET state=? WHERE kind=? AND slot=?", (status, kind, slot))
        return status


def route(queue, now, head, running, stable):
    when = window(now)
    if not when:
        return None
    kind, slot = when
    if kind == "promote":
        card = stable()
        if card is None:
            return None
        require(card["sha"] == running, "wrong trial")
        return dict(id="sa-promote-" + slot, kind=kind, slot=slot, candidate=card)
    if head == running:
        return None
    check_digest(head, 40)
    check_digest(running, 40)
    event = dict(id="sa-" + kind + "-" + slot, kind=kind, slot=slot, sha=head, previous=running)
    if kind == "trial":
        ticket, status = queue.get("prepare", slot)
        if (status != "delivered" or not ticket or ticket["sha"] != head
                or ticket["previous"] != running):
            event["kind"] = "hold"
    return event
