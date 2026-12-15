"""Check paired server exits after all servers and model helpers are reaped."""

from contextlib import contextmanager
import signal
import subprocess


def check_arm_exits(procs, interrupted):
    failures = []
    for arm, proc in procs.items():
        if arm not in interrupted or proc.returncode not in (0, -signal.SIGINT):
            failures.append(f"{arm} exited rc={proc.returncode}")
    if failures:
        raise SystemExit(", ".join(failures))


@contextmanager
def monitor_pair(procs, fakes, log):
    """Keep monitoring errors primary while attempting every cleanup step."""
    interrupted = set()
    failures = []

    def attempt(name, operation, *args, **kwargs):
        try:
            operation(*args, **kwargs)
            return True
        except (Exception, KeyboardInterrupt) as exc:
            failures.append(f"{name}: {exc!r}")
            return False

    def interrupt(arm, proc):
        if proc.poll() is None:
            proc.send_signal(signal.SIGINT)
            interrupted.add(arm)

    def reap(name, proc):
        try:
            proc.wait(timeout=90)
        except subprocess.TimeoutExpired:
            failures.append(f"{name}: shutdown timed out")
            attempt(name, proc.kill)
            proc.wait(timeout=90)

    primary = None
    try:
        yield
    except BaseException as exc:
        # A successful explicit exit must still pass cleanup and arm checks.
        if not (isinstance(exc, SystemExit) and
                (exc.code is None or isinstance(exc.code, int) and exc.code == 0)):
            primary = exc
        raise
    finally:
        for arm, proc in procs.items():
            attempt(arm, interrupt, arm, proc)
        for arm, proc in procs.items():
            attempt(arm, reap, arm, proc)
            attempt(arm, log, "exited", arm, proc.returncode)
        for name, proc in fakes.items():
            attempt(name, proc.terminate)
            attempt(name, reap, name, proc)
        if failures:
            message = "cleanup failed: " + ", ".join(failures)
            if primary is None:
                raise SystemExit(message)
            primary.add_note(message)
        if primary is None:
            check_arm_exits(procs, interrupted)
