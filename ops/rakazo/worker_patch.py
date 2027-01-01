"""Print an opt-in first-turn patch target for Rakazo 0.42.0. Never edit the source in place."""
from hashlib import sha256
import sys

SOURCE = "e3d1a2b828ec81ec23a3aa37f2488a5b956e6bc9da8e706dc9530b6c035607d1"


STEERING = "565dc489d4b8449db592530a08001c3863a279816f7429dd3242795e86f039fe"


def patch(raw):
    if sha256(raw).hexdigest() == STEERING:
        # Keep human continuations ahead of unstarted, opted-in tickets.
        return raw.decode().replace(
            'trigger: { in: [...CHAT_WAITING_RUN_TRIGGERS] },',
            """trigger: {
                  in: input.botId && input.botId !== "*" &&
                    process.env.RAKAZO_FAIR_TICKET_BOTS?.split(",").includes(input.botId)
                    ? [...CHAT_WAITING_RUN_TRIGGERS, "tickets"]
                    : [...CHAT_WAITING_RUN_TRIGGERS],
                },""")

    if sha256(raw).hexdigest() != SOURCE:
        raise ValueError("unexpected Rakazo source revision")
    source = raw.decode()
    def change(a, b, n=1):
        nonlocal source
        if source.count(a) != n:
            raise ValueError("source anchor mismatch")
        source = source.replace(a, b)
    change('interface ChatWaitingRun {', '''// Opt-in per bot. An empty, wildcard or absent value never enrols a seat.
function fairSeat(id: string) {
  return Boolean(id && id !== "*" && process.env.RAKAZO_FAIR_TICKET_BOTS?.split(",").includes(id));
}

interface ChatWaitingRun {''')
    change('Pick<ChatWaitingRun, "trigger" | "clientNonce"', 'Pick<ChatWaitingRun, "botId" | "trigger" | "clientNonce"', 2)
    change('    CHAT_WAITING_TRIGGERS.includes(run.trigger) ||', '''    (run.trigger === "tickets" && fairSeat(run.botId)) ||
    CHAT_WAITING_TRIGGERS.includes(run.trigger) ||''')
    change('          trigger: { in: [...CHAT_WAITING_TRIGGERS] },', '''          trigger: {
            in: fairSeat(run.botId)
              ? [...CHAT_WAITING_TRIGGERS, "tickets"]
              : [...CHAT_WAITING_TRIGGERS],
          },''')
    # A held first turn may have a future wakeAt. Do not jump it on arrival.
    # Never pull a delayed retry forward, nor wake a scheduled routine early.
    change('      { status: { not: "queued" } },', '''      { status: { not: "queued" } },
      ...(fairSeat(run.botId)
        ? [{
            status: "queued" as const,
            trigger: { in: ["tickets", "bot_message"] },
            startedAt: null,
            wakeAt: { gt: now },
            retryOfRunId: null,
            attempts: { none: {} },
            OR: [
              { createdAt: { lt: run.createdAt } },
              { createdAt: run.createdAt, id: { lt: run.id } },
            ],
          }]
        : []),''')
    return source


if __name__ == "__main__":
    sys.stdout.write(patch(sys.stdin.buffer.read()))
