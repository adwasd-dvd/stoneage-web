# #615 interruption diagnosis

Run this with the #615 isolated executor resources and the closed B seed on the remote build account. Place a clean server source tree under a fresh private diagnostic directory as `source/server`, then run:

```sh
bash source/server/tools/replay/run_ledger_interrupts.sh \
    . "$closed_baseline_directory" "$executor_directory" 1202
```

Use an `issue-615-` directory prefix or register the issue, purpose and retention deadline in an `OWNER` file. Record the commit with the run. The report identifies the actual input tree by `source_server_sha256` (GNU tar of `source/server` with sorted names, fixed time and numeric ownership) and the instrumented executable by `saserver_sha256`. The wrapper rejects source changes during the build and binary changes during observation.

The wrapper reserves the pair lock and all three suite slots, verifies the seed and resources, and builds a separate program using the existing ledger window overlay plus the interruption overlay. It observes ordinary autonomous resident steps with the ledger on, one loopback line, 16 residents, and the executor's loopback model. Check `verified` before using `aggregate.json`. Keep the program, save, status and event log on the build account.

Every counted interruption gets one reason. The original resumable decision takes precedence, followed by defeat, entry waiting or marked for possible abandonment, a task with its own continuation, freight, and other. The detour type is counted separately. Entering return mode with no booked work or a missing ledger entry is recorded outside `Interrupts`. In this ledger, a finished or abandoned entry can also prevent queueing when the detour ends. The primary reasons here are assigned when the detour starts, using the entry's state before the interruption changes it.

The report checks that all six reason counts add up to `interrupts`, the resumable class equals `resumable`, and existing queue and terminal traces match their process-local ledger counters. Status sampling provides mode and active-script coverage. A zero-queue diagnostic is valid and yields no recovery rate. These measurements do not establish either 600-second acceptance window or switch benefit.

`humans_peak` covers sampled statuses only. Every sample must report zero humans.
The last periodic status may precede events logged during shutdown. If trace counts
disagree with that status, the runner writes `failure.json` with
`failure=counter_mismatch` and the failed comparison, then exits unsuccessfully.
Check the shutdown interval before retrying in a fresh directory. A mismatch
alone cannot establish timing as its cause. Never discard trailing events to
make the counters agree.
