# Stoneage development and research workflow

Use GitHub Issues in `adwasd-dvd/stoneage-web` for development work, maintenance, requests, regressions and research questions. Find and link an existing issue or open one before making changes. Record the evidence, scope, and acceptance conditions. Update the issue during implementation and after testing.

Distinguish local tests, isolated replay, staged binaries, deployed builds and results verified in the live world. Close a work item after its acceptance conditions are met. Reopen or link another issue for a regression. If GitHub is temporarily unavailable, preserve the pending issue/update locally and synchronize when available.

Avoid restarting the live game while human players are online. Validate routine releases in isolation first. Immediately before a restart, check the timestamp and the human count for every line in the live world status. Defer a routine restart if players are online or the status cannot be verified. Record only aggregate counts.

Research reporting goes to the overview in issue #6 every six hours. Method and experiments live in #7, economy in #8, and ecology in #9. Publish only aggregate research data. Keep credentials, private conversations, raw saves and host details local.

## Branch workflow

Start each development topic from the current origin/ai-game in its own worktree. Use issue-<number>/<short-topic> for new topic branches and link the issue in the PR. Target ai-game for integration. For a stacked PR, record its parent PR and retarget the child after the parent lands. Keep main changes explicit.

At issue closeout, record the merged commit and verification level. Review the remote branch tip against the integration branch, both ends of open PRs, worktree use, and release-source references before retiring a topic branch. Preserve the tip in the issue and use a deletion lease tied to that exact commit. Track deferred cleanup in #204.

## Temporary files and Claude collaboration

1. Use `~/.cache/stoneage-work/<task-name>/` for source extraction, build directories, and release packaging. Use `/tmp` only for short-lived files of a few MB or less, and remove them after use. For builds that need a temporary directory, set `TMPDIR` to an existing directory inside the task workspace.
2. Share disk-backed Go caches across tasks. Use `export GOCACHE=~/.cache/go-build GOMODCACHE=~/go/pkg/mod` or Go's defaults if both resolve outside `/tmp`. Use the same cache locations across tasks.
3. At task completion, remove the temporary directories you created. Move artifacts that need to be retained, such as release source snapshots, to `~/stoneage-archive/` and record their paths and purposes in the corresponding GitHub issue.
4. Run `df -h /tmp ~` before starting a large task to check available space.
5. When collaborating with Claude, comment on the GitHub issue to claim it before starting work. Follow the branch workflow above and use a dedicated worktree and `issue-<number>/<short-topic>` branch for each task. Make edits only in your own worktree.

## Disk space and simulation retention

1. Use a single Go build cache per machine. Set `GOCACHE=~/.cache/go-build` for all tasks, simulations, and release builds. Keep per-task and simulation directories free of their own `gocache/`. Run `go clean -cache` against the shared cache monthly or when it exceeds 15 GB.
2. Check free disk space before starting work. When the root filesystem has less than 20 GB available, clean up or report the shortage before starting a new simulation or release build.
3. Associate every `.local/simulation/*` directory with a GitHub issue. Record aggregate results in the issue and remove the directory within seven days of issue closure. Document the reason in the issue when a directory needs longer retention.
4. Run the live game using binaries and data in fixed release directories outside temporary locations such as `.local/simulation/*`.
5. Use `/dev/shm` only for short-lived builds, keep total usage at or below 1 GB, and clean up immediately after each build. Keep persistent worktrees on disk.
6. Create worktrees under `~/project/stoneage-game/worktrees/issue-<number>-<topic>/`. Keep them outside simulation directories and `/dev/shm`. Remove a worktree with `git worktree remove` after its PR is merged or the task is abandoned. Use detached HEAD worktrees only for short reviews or builds and remove them the same day after use.
7. After a PR merges into `ai-game`, record the topic branch tip in its issue, remove its worktree, and retire the remote and local branches following the checks and deletion lease in the branch workflow above. Use `git branch -d` for local branches. Review and clear deferred merged branches weekly through #204.
