"""#615 isolated interruption diagnosis layered on the ledger window overlay."""
import argparse
from collections import Counter
import json
from pathlib import Path

import ledger_windows

CAUSES = ("resumable", "self_resuming", "freight", "defeat", "waiting_or_drop", "other")
UNSTACKED = ("no_work", "missing_entry")
DETOURS = ("supply", "bag", "defeat")


def instrument(source):
    def patch(anchor, replacement):
        nonlocal source
        if source.count(anchor) != 1:
            raise ValueError(f"unexpected ledger diagnostic anchor {anchor!r}")
        source = source.replace(anchor, replacement, 1)

    def before(anchor, code):
        patch(anchor, code + anchor)

    for anchor, event in (
        ('if item.Key == "" {', "no_work"),
        ('x := l.find(residentTierShort, item.Key)\n\tif x == nil {', "missing_entry"),
    ):
        check = anchor + "\n\t\treturn"
        patch(check, anchor + f'\n\t\tfmt.Fprintln(os.Stderr, "ledger615-interrupt {event} -")\n\t\treturn')
    before("\tif !residentWorkClosed(x.Status) {\n\t\tx.Status, x.Pause = residentWorkPaused, \"打断：\"+kind", """
    // Use the original eligibility decision. For overlaps, prefer the
    // immediate interruption/entry state over the work's own policy.
    cause := "other"
    switch {
    case frame.Resumable:
        cause = "resumable"
    case kind == "倒下":
        cause = "defeat"
    case x.Status == residentWorkWaiting || x.Status == residentWorkDrop:
        cause = "waiting_or_drop"
    case residentLedgerSelfResuming(item.Key) ||
         residentLedgerSelfResuming(strings.TrimPrefix(item.Key, "script:")):
        cause = "self_resuming"
    case item.Bid.Goal == "freight" || residentFreightProgram(strings.TrimPrefix(item.Key, "script:")):
        cause = "freight"
    }
    detour := "supply"
    switch kind {
    case "倒下":
        detour = "defeat"
    case "背包":
        detour = "bag"
    }
""")
    before("\tif frame.Resumable {\n\t\tstats.Resumable++", """
    fmt.Fprintf(os.Stderr, "ledger615-interrupt %s %s\\n", cause, detour)
""")
    return source


def overlay(directory):
    ledger_windows.overlay(directory)
    ledger = directory / "ai_resident_work_ledger.go"
    ledger.write_text(instrument(ledger.read_text()))


class CounterMismatch(ValueError):
    """The full trace and the last published counters cannot be paired."""


def reconcile_run(lines, ledger, run):
    try:
        return reconcile(lines, ledger)
    except CounterMismatch as error:
        failure = {"failure": "counter_mismatch", "detail": str(error)}
        (run / "failure.json").write_text(json.dumps(failure) + "\n")
        raise


def reconcile(lines, ledger):
    causes = Counter(dict.fromkeys(CAUSES, 0))
    unstacked = Counter(dict.fromkeys(UNSTACKED, 0))
    detours = Counter(dict.fromkeys(DETOURS, 0))
    cross = {cause: dict.fromkeys(DETOURS, 0) for cause in CAUSES}
    window_events = Counter()
    for line in lines:
        if line.startswith("ledger615 "):
            _, _, event, _ = line.split()
            window_events[event] += 1
        if not line.startswith("ledger615-interrupt "):
            continue
        _, cause, detour = line.split()
        if cause in unstacked and detour == "-":
            unstacked[cause] += 1
        elif cause in causes and detour in detours:
            causes[cause] += 1
            detours[detour] += 1
            cross[cause][detour] += 1
        else:
            raise ValueError("unrecognized interruption event")
    if sum(causes.values()) != ledger["interrupts"]:
        raise CounterMismatch("interrupt reason totals disagree with Interrupts")
    if causes["resumable"] != ledger["resumable"]:
        raise CounterMismatch("resumable reason total disagrees with Resumable")
    for event, field in (("queue", "resume_queued"), ("resume", "resumed"), ("fail", "resume_failed")):
        if window_events[event] != ledger[field]:
            raise CounterMismatch(f"{event} trace total disagrees with {field}")
    return {
        "causes": causes,
        "detours": detours,
        "cause_by_detour": cross,
        "unstacked": unstacked,
        "returning_edges": sum(causes.values()) + sum(unstacked.values()),
        "window_events": window_events,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    build = commands.add_parser("overlay")
    build.add_argument("directory", type=Path)
    report = commands.add_parser("summary")
    report.add_argument("log", type=Path)
    report.add_argument("status", type=Path)
    args = parser.parse_args()
    if args.command == "overlay":
        overlay(args.directory)
    else:
        lines = json.loads(args.status.read_text())["lines"]
        if len(lines) != 1 or lines[0]["humans"] != 0 or lines[0]["work_ledger"]["mode"] != "on":
            raise ValueError("expected one isolated enabled line with zero humans")
        with args.log.open(errors="replace") as log:
            print(json.dumps(reconcile(log, lines[0]["work_ledger"]), indent=2))


if __name__ == "__main__":
    main()
