"""#615 isolated replay only. Use one uninterrupted process and clock per log.

From each server tree (44edb4026 and 656db0ed1), run this tool with
overlay DIR (a fresh private directory outside the source), then pass
-overlay=DIR/overlay.json to go build. Keep stderr local. Run
summary LOG END_NS with the final simulated Unix nanoseconds from the
replay driver, never wall time or the last resume event. Check queue and
terminal totals against the ledger counters before accepting a run.
Pass --deltas QUEUED RESUMED FAILED (end minus start ledger counters)
to reject mismatches. Only for a verified off control, use --off-control
with measured --deltas 0 0 0. Verify process completion and elapsed simulation
time separately. Zero denominators mean no rate can be reported.
ID zero events have no observed start, e.g. snapshot
entries. Audit these separately against the snapshot before accepting either
arm. Only resume and fail contribute to terminal counter deltas.
Overwrite and life-end losses are separate non-successes, even after expiry.
Like late resumes they remain in each started window's denominator.
Never-current attempts have no execution window.
queue_by_current maps each observed queue outcome to counts by execution
outcome for the same attempts. Missing cells are zero. The table includes
incomplete observations, so its total is attempts, not a rate denominator.
"""
import argparse
from collections import Counter
import json
from pathlib import Path

TERMINALS = ("resume", "fail", "overwrite", "life_end")
WINDOW = 600_000_000_000

# The opaque sequence travels with the queue element, including slice copies.
# No resident, life, goal or profile data needs to leave the world.
HELPER = """
var replaySequence atomic.Uint64

func (r *residentWorkResume) traceReplay(event string, now time.Time) {
	if event == "queue" {
		r.replayID = replaySequence.Add(1)
	}
	fmt.Fprintf(os.Stderr, "ledger615 %d %s %d\\n", r.replayID, event, now.UnixNano())
}
"""


def instrument(source, blocked):
    def patch(anchor, replacement, count=1):
        nonlocal source
        if source.count(anchor) != count:
            raise ValueError(f"unexpected ledger source at {anchor!r}")
        source = source.replace(anchor, replacement)

    def after(anchor, code, count=1):
        patch(anchor, anchor + "\n" + code, count)

    if blocked:
        after("stats.ResumeQueued++", 'res.traceReplay("queue", now)')
        after("l.Resume = &res", 'l.Resume.traceReplay("current", now)', 2)
        patch("stats.ResumeFailed++\n\t\t\tl.Resume = nil",
              'stats.ResumeFailed++\nres.traceReplay("fail", now)\nl.Resume = nil')
        patch("stats.ResumeFailed++\n\t\t\tl.ResumeNext =",
              'stats.ResumeFailed++\nl.ResumeNext[i].traceReplay("fail", now)\nl.ResumeNext =')
        after("w.aiActors.workLedgerStats.ResumeFailed++",
              'res.traceReplay("fail", w.now())', 2)
    else:
        after("import (", '"os"\n"sync/atomic"')
        after("type residentWorkResume struct {", "replayID uint64")
        assignment = "l.Resume = &residentWorkResume{"
        patch(assignment, 'if l.Resume != nil { l.Resume.traceReplay("overwrite", now) }\n' + assignment)
        after("successor residentDisposition, key string) (*residentWorkLedger, string) {", """
        if old.Resume != nil { old.Resume.traceReplay("life_end", w.now()) }
        for i := range old.ResumeNext { old.ResumeNext[i].traceReplay("life_end", w.now()) }
        """)
        after("stats.ResumeQueued++", 'l.Resume.traceReplay("queue", now)\n'
              'l.Resume.traceReplay("current", now)')
        after("stats.Resumed++", 'res.traceReplay("resume", now)')
        after("stats.ResumeFailed++", 'l.Resume.traceReplay("fail", now)', 2)
        source += HELPER
    return source


def overlay(directory):
    directory.mkdir(mode=0o700)
    replacements = {}
    for part in ("ledger", "blocked"):
        path = Path(f"internal/world/ai_resident_work_{part}.go").resolve()
        dest = directory.resolve() / path.name
        dest.write_text(instrument(path.read_text(), part == "blocked"))
        replacements[str(path)] = str(dest)
    (directory / "overlay.json").write_text(json.dumps({"Replace": replacements}))


def window_outcome(attempt, window, end):
    if window not in attempt:
        return "never_current"
    deadline = attempt[window] + WINDOW
    # At the deadline the ledger checks success before expiring the attempt.
    for loss in ("overwrite", "life_end"):
        if loss in attempt:
            return loss
    if "resume" in attempt:
        return "success" if attempt["resume"] <= deadline else "late"
    if "fail" in attempt:
        return "failed" if attempt["fail"] < deadline else "timeout"
    return "timeout" if end >= deadline else "insufficient"


def summary(lines, end, deltas=None, *, off_control=False):
    if off_control and (deltas is None or tuple(deltas) != (0, 0, 0)):
        raise ValueError("off control requires three zero counter deltas")
    untracked = Counter(dict.fromkeys(("current", *TERMINALS), 0))
    attempts = {}
    for line in lines:
        if off_control and line.startswith("ledger615"):
            raise ValueError("unexpected ledger trace in off control")
        if not line.startswith("ledger615 "):
            continue
        _, number, event, stamp = line.split()
        stamp = int(stamp)
        number = int(number)
        if number == 0:
            if event not in untracked or stamp > end:
                raise ValueError("invalid untracked event")
            untracked[event] += 1
            continue
        attempt = attempts.setdefault(number, {})
        allowed = {"queue"} if not attempt else {"current", "fail", "life_end"}
        if "current" in attempt:
            allowed = TERMINALS
        if (any(k in attempt for k in TERMINALS) or event not in allowed
                or stamp > end or any(t > stamp for t in attempt.values())):
            raise ValueError(f"invalid event or clock for attempt {number}")
        attempt[event] = stamp
    if (not attempts and not off_control) or sorted(attempts) != list(range(1, len(attempts) + 1)):
        raise ValueError("missing queue events")
    result = {"attempts": len(attempts)}
    if off_control:
        result["off_control"] = True
    for event in TERMINALS:
        result[event] = sum(event in a for a in attempts.values())
    result["pending"] = len(attempts) - sum(result[k] for k in TERMINALS)
    result["untracked_events"] = untracked
    totals = (len(attempts), result["resume"] + untracked["resume"],
              result["fail"] + untracked["fail"])
    if deltas is not None and tuple(deltas) != totals:
        raise ValueError(f"ledger counter mismatch: observed {totals}, expected {deltas}")
    result["counters_checked"] = deltas is not None
    outcomes = ("success", "failed", "timeout", "late", "overwrite", "life_end")
    for window in ("queue", "current"):
        result[window] = Counter(dict.fromkeys((*outcomes, "insufficient", "never_current"), 0))
    table = {}
    for attempt in attempts.values():
        queued = window_outcome(attempt, "queue", end)
        current = window_outcome(attempt, "current", end)
        result["queue"][queued] += 1
        result["current"][current] += 1
        table.setdefault(queued, Counter())[current] += 1
    result["queue_by_current"] = table
    for window in ("queue", "current"):
        counts = result[window]
        counts["denominator"] = sum(counts[k] for k in outcomes)
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("overlay").add_argument("directory", type=Path)
    report = commands.add_parser("summary")
    report.add_argument("log", type=Path)
    report.add_argument("end_ns", type=int)
    report.add_argument("--deltas", nargs=3, type=int, metavar=("QUEUED", "RESUMED", "FAILED"))
    report.add_argument("--off-control", action="store_true",
                        help="require no traces and measured --deltas 0 0 0 for a verified disabled control")
    args = parser.parse_args()
    if args.command == "overlay":
        overlay(args.directory)
    else:
        with args.log.open(errors="replace") as log:
            print(json.dumps(summary(log, args.end_ns, args.deltas, off_control=args.off_control), indent=2))
