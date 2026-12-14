"""Check paired server exits after all servers and model helpers are reaped."""

import signal


def check_arm_exits(procs, interrupted):
    failures = []
    for arm, proc in procs.items():
        if arm not in interrupted or proc.returncode not in (0, -signal.SIGINT):
            failures.append(f"{arm} exited rc={proc.returncode}")
    if failures:
        raise SystemExit(", ".join(failures))
