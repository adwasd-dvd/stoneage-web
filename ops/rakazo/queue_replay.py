"""Compare scheduling with fixed recorded service costs. Only output aggregates."""
from collections import defaultdict, deque
import json
import math
import statistics
import sys

END = 48 * 3600
DAY = END // 2


def replay(rows, mode="fifo", credit=0):
    waiting = deque()
    t = float("-inf")
    events = []
    queue = []
    for x in rows:
        if x["trigger"] == "bot_message" or (mode == "serial" and x["trigger"] == "tickets"):
            queue.append(x)
        elif not x["detached"]:
            events.append((x["started"], x["ended"]))
    events.sort()
    queue.sort(key=lambda x: x["arrival"])
    q = e = 0
    while q < len(queue) or waiting:
        if not waiting:
            t = max(t, queue[q]["arrival"])
        while e < len(events) and events[e][0] <= t:
            t = max(t, events[e][1])
            e += 1
        while q < len(queue) and queue[q]["arrival"] <= t:
            waiting.append(queue[q])
            q += 1
        x = waiting.popleft()
        group = [x]
        if mode == "batch" and x["linked"]:
            while waiting and len(group) < 4 and waiting[0]["linked"] and waiting[0]["parent"] == x["parent"]:
                group.append(waiting.popleft())
        for j, w in enumerate(group):
            d = w["ended"] - w["started"]
            while e < len(events) and events[e][0] <= t:
                t = max(t, events[e][1])
                e += 1
            start = t
            # Conservative sensitivity only. No parallelism or work dropping.
            t += d - (min(credit, d * 0.25) if j else 0)
            yield w, start, t, j


def stats(records):
    waits = sorted(max(0, s - x["arrival"]) for x, s, _, _ in records)
    if not waits:
        return None
    return [len(waits), round(statistics.mean(waits),1),
            round(waits[math.ceil(.9 * len(waits))-1],1), round(waits[-1],1),
            sum(j>0 for _,_,_,j in records)]


def gate(fifo, candidate):
    """Commit to the stock scheduler if work moves to a slower queue or proof is missing."""
    reasons = []
    for key, before in fifo.items():
        if key[2]=="tickets":
            reasons.append(("incomparable: fifo tickets observed, serial simulated", key))
            continue
        if key[2] not in {"bot_message", "user"}:
            continue
        prior = stats(before)
        after = stats(candidate.get(key, []))
        if not after or after[0] != prior[0] or any(a > b for a, b in zip(after[1:4], prior[1:4])):
            reasons.append(key)
    pm = [k for k in fifo if k[0] == "PM" and k[2] == "bot_message"]
    if len(pm) != 2 or any(not candidate.get(k) or stats(candidate[k])[1] >= stats(fifo[k])[1] for k in pm):
        reasons.append("need improvement on both days")
    return reasons


def run(stream):
    channels = defaultdict(list)
    omitted = defaultdict(int)
    for line in stream:
        x = json.loads(line)
        if x["seat"] not in {"PM","DEV-01","DEV-02","DEV-03","QA"}:
            raise ValueError("unexpected seat")
        if (x["status"] != "completed" or x["ended"] is None or x["started"] is None
                or not x["arrival"] <= x["started"] <= x["ended"] < END):
            omitted[x["seat"],int(x["arrival"]//DAY),x["trigger"]] += 1
            continue
        channels[x["seat"], x["channel"]].append(x)
    print("omitted",dict(omitted))
    results = {}
    for mode, credit in [("observed",0), ("fifo",0), ("serial",0), ("batch",0), ("batch",30), ("batch",60)]:
        data = defaultdict(list)
        for (seat,_), rows in channels.items():
            runs = ([(x,x["started"],x["ended"],0) for x in rows] if mode=="observed"
                    else replay(rows,mode,credit))
            if mode != "observed":
                fixed = [(x, x["started"], x["ended"], 0) for x in rows
                         if x["trigger"] == "user" or (x["trigger"] == "tickets" and mode != "serial")]
                runs = list(runs) + fixed
            for x,s,t,j in runs:
                if x["arrival"] >= 0:
                    key = (seat, int(x["arrival"]//DAY), x["trigger"])
                    data[key].append((x,s,t,j))
        if mode == "fifo":
            fifo = data
        if mode == "serial":
            reasons = gate(fifo, data)
            if omitted:
                reasons.append("incomplete records")
            print("serial_regressions", reasons)
        results[mode, credit] = data
        print(mode, credit, "tickets=simulated" if mode=="serial" else "tickets=observed", sorted((k,stats(v)) for k,v in data.items() if k[2] in {"bot_message","tickets","user"}))

    return results

if __name__ == "__main__":
    run(sys.stdin)
