# Sequence 15 exit status handoff (#517)

The external paired job currently runs a directory-based command once for
both arms. Its Python driver ignores the result, the shell wrapper overwrites
wait's status with reporting, and the queue ends with a log call. Apply the
following changes together when migrating the job. These examples leave the
running queue unchanged.

## Driver

Replace the foreground call inside the existing try block. Keep the finally
block that removes the private copies. Preserve the child status even when
the driver logs completion. Map a signal to the usual shell status.

```python
with (D / "run.log").open("w") as log_file:
    result = subprocess.run(
        ["python3", "tools/run.py", str(D), MINUTES, MINUTES],
        cwd=D, stdout=log_file, stderr=subprocess.STDOUT,
    )
if result.returncode:
    raise SystemExit(result.returncode if result.returncode > 0 else 128 - result.returncode)
```

## Wrapper

Keep the existing EXIT cleanup trap and signal handling. Replace the bare
wait with this block. A failed driver leaves incomplete results, so exit
before success reports and let the trap clean up. On success retain the
existing cleanup before analysis.

```bash
wait "$DRV" || {
    rc=$?
    say "driver failed rc=$rc" || true
    exit "$rc"
}
```

Replace the two analysis calls after cleanup with this block. The run
directory must be fresh. Keep the panic count and completion log after
this block. A failed analyzer may emit partial JSON, so publish neither
report until both analyzers succeed. Keep stderr for diagnosis. Roll back both outputs on a rename error.
If cleanup fails, keep the original failure status and inspect stderr. Treat
the whole report pair as invalid even if a final JSON file remains. For
example, a failed second rename and rollback can leave a652.json alongside
routes.json.part. Use a fresh directory on retry.
Readers must wait for wrapper success because the two renames are separate.

```bash
run="$B/run$N"
for analyzer in a652 routes652; do
    name=${analyzer/routes652/routes}
    python3 "$B/tools/$analyzer.py" "$run" > "$run/$name.json.part" 2> "$run/$name.err" || {
        rc=$?
        rm -f "$run/a652.json.part" "$run/routes.json.part" || true
        say "$analyzer failed rc=$rc" || true
        exit "$rc"
    }
done
for name in a652 routes; do
    mv -T "$run/$name.json.part" "$run/$name.json" || {
        rc=$?
        rm -f "$run"/{a652,routes}.json{,.part} || true
        say "publish $name failed rc=$rc" || true
        exit "$rc"
    }
done
```

## Queue

Put the existing foreground wrapper invocation, including its working
directory and scheduling options, in run_wrapper. Replace the final
invocation and log with the following block.

```bash
rc=0
run_wrapper || rc=$?
say "wrapper finished rc=$rc" || true
exit "$rc"
```

## Reading a single report

For a caller that needs only a652.json, run the foreground queue for
the same fresh directory in a separate shell. Let run_queue invoke that
shell and return its status unchanged. Never infer success from the file
alone. Do not use this example for a queue that only acknowledges submission.

```bash
run_queue || exit "$?"
consume_report "$run/a652.json" || exit "$?"
echo "report consumed"
```

The current sequence 15 queue ends with a log call. Its exit status cannot
gate a reader until the queue and wrapper changes above are in place.
A consumer can fail even after reading the entire report. Discard any
partial results on failure and check the caller status before using them.

Verify with a synthetic child returning 0 and 17, then inject a driver
failure directly. Check the final status and cleanup markers in each case.
This covers failures reported by the child. Separately verify that the
child reports either arm failing and that required analysis failures are
handled before switching jobs.

The gate runner invokes a foreground command **per arm**. The paired
command above still reads a directory seed. Do not pass it directly to
the gate runner. First provide a single-arm consumer of
STONEAGE_REPLAY_DATABASE, STONEAGE_REPLAY_OVERLAY and
STONEAGE_FAST_REPLAY_OUTPUT and verify both arms against one immutable seed.

## Paired child

The sequence 15 child polls both servers before sampling. An early exit
at that poll already raises SystemExit. An exit during the last sample
can escape that check. The cleanup loop logs wait results and continues
to final snapshots even after a kill on timeout.

Stage paired_exit.py beside tools/run.py (Python 3.11+). Replace the monitoring
try and its entire cleanup finally block with the following. Keep final
snapshots and completion logging outside the block.

```python
from paired_exit import monitor_pair

with monitor_pair(procs, fakes, log):
    ...  # existing monitoring body
```

Cleanup attempts each server and model helper even after an operation fails.
This includes KeyboardInterrupt raised inside a cleanup operation. Interrupts
between operations can still abort cleanup.
Each wait is bounded to 90 seconds, including after a kill attempt. Check for
surviving processes if cleanup fails. A monitoring failure remains primary
and carries cleanup failures as an exception note. Explicit successful exits
(SystemExit with zero or None) still require cleanup and arm checks to pass. Only a
requested shutdown may return zero or negative SIGINT. A child already
dead at cleanup fails even with status zero. A process can still exit
between poll and signal delivery, so a clean return in that interval
cannot prove delivery. Verify normal shutdown codes before rollout.
