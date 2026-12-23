"""Drive one in-memory career. The world process has no model credentials."""

import argparse
import contextlib
import json
import os
import secrets
import subprocess
import tempfile
import threading
import time
from pathlib import Path


def emit(*args):
    print(*args, flush=True)


@contextlib.contextmanager
def start(command, env, cwd=None):
    p = subprocess.Popen(
        command,
        env=env,
        cwd=cwd,
        text=True,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
    )
    try:
        yield p
    finally:
        with contextlib.suppress(OSError):
            p.stdin.close()
        try:
            p.wait(timeout=15)
        except subprocess.TimeoutExpired:
            p.kill()
            p.wait()
        p.stdout.close()


def send(p, item):
    p.stdin.write((item if isinstance(item, str) else json.dumps(item)) + "\n")
    p.stdin.flush()


def receive(p, tag):
    for line in p.stdout:
        if line.rstrip() == tag or line.startswith(tag + " "):
            return line[len(tag) :].strip()
    raise RuntimeError("child stopped before " + tag)


def usage(p, rejected):
    for line in p.stdout:
        if line.startswith(("USAGE ", "REJECT ")):
            emit(line.strip())
            if line.startswith("REJECT "):
                rejected.set()


def limits(hours):
    if not 1 <= hours <= 24:
        raise ValueError("invalid career duration")
    # Nine regular steps, three spare requests and a separate review window.
    requests = 12 * hours + 9 * ((hours + 2) // 3)
    return requests, f"-test.timeout={600 + 60 * hours + 90 * requests}s"


def world_env(stack, args):
    home = stack.enter_context(tempfile.TemporaryDirectory(prefix="career-world-"))
    allowed = (
        "LANG",
        "GOMAXPROCS",
        "STONEAGE_TEST_DATA",
        "STONEAGE_FISHING_AREA_TEST_DATA",
        "STONEAGE_SCRIPT_TEST_DATA",
    )
    env = {k: os.environ[k] for k in allowed if k in os.environ}
    env.update(
        HOME=home,
        TMPDIR=home,
        PATH="/usr/bin:/bin",
        CAREER_PILOT=args.mode,
        CAREER_SEED=str(args.seed),
    )
    return env


def agent(stack, args, rejected):
    requests, timeout = limits(args.hours)
    emit("LIMIT", requests, timeout)
    key = secrets.token_hex(32)
    relay = stack.enter_context(
        start(
            [
                args.provider,
                "-test.run=^TestProviderRelay$",
                "-test.v",
                timeout,
            ],
            dict(os.environ, TRIAL_KEY=key, TRIAL_REQUEST_LIMIT=str(requests)),
        )
    )
    port = int(receive(relay, "PORT"))
    reader = threading.Thread(target=usage, args=(relay, rejected), daemon=True)
    reader.start()
    # Never start a resident with the human's HOME, plugins or login.
    base = args.home.resolve()
    base.mkdir(mode=0o700, parents=True, exist_ok=False)
    profile = base / "profile"
    profile.mkdir(mode=0o700)
    if args.learned:
        # Restore only synthetic memory and skills. Do not load any plugins or config.
        for kind in ("skills", "memories"):
            root = args.learned / kind
            if not root.is_dir() or root.is_symlink():
                continue
            for src in root.rglob("*.md"):
                if src.is_symlink() or not src.is_file():
                    continue
                dest = profile / kind / src.relative_to(root)
                dest.parent.mkdir(parents=True, exist_ok=True)
                dest.write_bytes(src.read_bytes())
    env = {
        "HOME": str(base),
        "HERMES_HOME": str(profile),
        "XDG_CONFIG_HOME": str(base / "config"),
        "PATH": "/usr/bin:/bin",
        "LANG": "C.UTF-8",
        "PYTHONDONTWRITEBYTECODE": "1",
        "TRIAL_KEY": key,
        "BASE_URL": f"http://127.0.0.1:{port}/v1",
        "HERMES_QUIET": "1",
        "DO_NOT_TRACK": "1",
    }
    bootstrap = 'import sys,runpy;sys.path.insert(0,sys.argv[1]);import hermes_bootstrap;import pathlib;sys.path.insert(0,str(pathlib.Path(sys.argv[2]).parent));runpy.run_path(sys.argv[2],run_name="__main__")'
    brain = stack.enter_context(
        start(
            [
                args.python.absolute(),
                "-I",
                "-B",
                "-u",
                "-c",
                bootstrap,
                args.hermes.resolve(),
                Path(__file__).resolve().with_name("resident_runner.py"),
            ],
            env,
            base,
        )
    )
    receive(brain, "ONLINE")
    return brain, relay, reader


def run(args, stack):
    start_time = time.monotonic()
    rejected = threading.Event()
    brain = None
    if args.mode == "hermes":
        brain, relay, reader = agent(stack, args, rejected)
    env = world_env(stack, args)
    world = stack.enter_context(
        start(
            [
                args.world.resolve(),
                "-test.run=^TestHermesCareer$",
                "-test.v",
                limits(args.hours)[1],
                "-test.parallel=1",
            ],
            env,
        )
    )

    def observe():
        state = json.loads(receive(world, "STATE"))
        if rejected.is_set():
            raise RuntimeError("provider rejected request")
        if state["nativeCalls"] or (brain and state["nativePlans"]):
            raise RuntimeError("native controller bypass")
        return state

    def play(action, span):
        if not action.isascii() or not action.isalpha() or not 1 <= span <= 60:
            raise ValueError("invalid command")
        send(world, f"{action} {span}")
        return observe()

    state = observe()
    for hour in range(1, args.hours + 1):
        deadline = 60 * hour
        if brain:
            send(
                brain,
                {
                    "phase": hour,
                    "until": deadline,
                    "state": state,
                    "reset": hour % 3 == 1,
                    "review": hour % 3 == 0 or hour == args.hours,
                },
            )
            for line in brain.stdout:
                if line.startswith("PLAY "):
                    _, action, span = line.split()
                    if int(span) > deadline - state["minute"]:
                        raise ValueError("window exceeded")
                    state = play(action, int(span))
                    emit(
                        "ACTION",
                        action,
                        state["minute"],
                        state["starts"],
                        state["refused"],
                        state["scriptSamples"],
                        state["assistSamples"],
                    )
                    send(brain, state)
                elif line.startswith(("TRACE ", "PROFILE ", "REVIEW ", "INVALID ")):
                    emit(line.strip())
                elif line.startswith("TURN "):
                    break
            else:
                raise RuntimeError("resident stopped")
        if state["minute"] < deadline:
            emit("FILL", hour, deadline - state["minute"])
            state = play("wait", deadline - state["minute"])
        if state["minute"] != deadline or bool(state["ticks"]) != bool(brain):
            raise RuntimeError("incomplete hour or wrong controller")
        emit(
            "HOUR",
            hour,
            *(
                state[k]
                for k in (
                    "level",
                    "cash",
                    "encounters",
                    "feathers",
                    "reward",
                    "gap",
                    "ticks",
                    "nativePlans",
                    "nativeCalls",
                )
            ),
        )
    send(world, "end")
    receive(world, "PASS")
    for line in world.stdout:
        if line.startswith("RESOURCE "):
            emit("RESOURCE", *(float(x) for x in line.split()[1:]))
    if world.wait(timeout=20):
        raise RuntimeError("world failed")
    if brain:
        send(brain, {"end": True})
        if brain.wait(timeout=30):
            raise RuntimeError("resident failed")
        # Include the last review even when there is no more game activity.
        relay.stdin.close()
        if relay.wait(timeout=20):
            raise RuntimeError("relay failed")
        reader.join(timeout=5)
        if reader.is_alive() or rejected.is_set():
            raise RuntimeError("incomplete or rejected usage")
    emit("SECONDS", round(time.monotonic() - start_time, 2))
    emit("SUCCESS")


if __name__ == "__main__":
    os.umask(0o077)
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode", choices=["native", "hermes"])
    p.add_argument("--world", type=Path, required=True)
    p.add_argument("--hours", type=int, choices=range(1, 25), default=12)
    p.add_argument("--seed", type=int, default=42)
    for key in ("provider", "home", "python", "hermes", "learned"):
        p.add_argument("--" + key, type=Path)
    a = p.parse_args()
    if a.mode == "hermes" and not all([a.home, a.python, a.hermes, a.provider]):
        p.error("Hermes needs --home, --python, --hermes and --provider")
    with contextlib.ExitStack() as stack:
        run(a, stack)
