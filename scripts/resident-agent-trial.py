"""Run a single isolated resident comparison with prebuilt Go test binaries.

Run under the normal simulation queue. The caller supplies the four test
data paths. Use --luna only for an authorized, metered model experiment.
"""
import argparse
import os
from pathlib import Path
import subprocess


def run(arm, args):
    env = {k: v for k, v in os.environ.items() if k in {
        "STONEAGE_TEST_DATA", "STONEAGE_FISHING_AREA_TEST_DATA",
        "STONEAGE_TEST_ORIGINAL_DATA", "STONEAGE_SCRIPT_TEST_DATA",
        "TMPDIR", "GOMAXPROCS", "TZ", "PATH"}}
    env.update(STONEAGE_PERSONAL_ARM=arm, STONEAGE_PERSONAL_SEED=str(args.seed))
    model = None
    calls = metered = tokens_in = cached = tokens_out = 0
    try:
        if arm == "luna":
            model = subprocess.Popen(
                [args.luna, "-test.run=^TestPersonalLunaBridge$", "-test.timeout=8m"],
                text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                env=dict(os.environ, STONEAGE_PERSONAL_LUNA="1"))
        proc = subprocess.Popen(
            [args.world, "-test.run=^TestPersonalClock$", "-test.v",
             "-test.parallel=1", "-test.timeout=9m"],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env=env)
        try:
            done = False
            for line in proc.stdout:
                if line.startswith(("RECEIPTS ", "RESULT ", "SUCCESSION ")):
                    print(line, end="", flush=True)
                    done |= line.startswith("RESULT ")
                elif line.startswith("ASK "):
                    if model is None or calls >= 24:
                        raise RuntimeError("unexpected model request")
                    model.stdin.write(line[4:])
                    model.stdin.flush()
                    reply = model.stdout.readline().split()
                    if len(reply) != 6 or reply[0] != "REPLY":
                        raise RuntimeError("model bridge failed")
                    calls += 1
                    metered += int(reply[5] == "true")
                    tokens_in += int(reply[2])
                    cached += int(reply[3])
                    tokens_out += int(reply[4])
                    proc.stdin.write(reply[1] + "\n")
                    proc.stdin.flush()
            if proc.wait() or not done:
                raise RuntimeError(f"{arm} did not complete")
        finally:
            if proc.poll() is None:
                proc.kill()
            proc.wait()
    finally:
        if model:
            model.stdin.close()
            print(f"calls={calls} metered={metered} input={tokens_in} cached={cached} output={tokens_out}")
            if model.wait() or not calls or calls != metered:
                raise RuntimeError("missing model or incomplete usage")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--world", type=Path, required=True)
    parser.add_argument("--luna", type=Path, help="authorized saserver test binary")
    parser.add_argument("--seed", type=int, default=0)
    options = parser.parse_args()
    options.world = options.world.resolve(strict=True)
    if options.luna:
        options.luna = options.luna.resolve(strict=True)
    for name in ("control", "rules", "luna"):
        if name != "luna" or options.luna:
            run(name, options)
