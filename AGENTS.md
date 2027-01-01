# Stoneage development and research workflow

**Start with [CORE.md](CORE.md).** Codex, Claude and Rakazo share one delivery process [#2771](https://github.com/adwasd-dvd/stoneage-web/issues/2771). Use the rules below for authority, review and safety. Neither a merge, a document nor a scheduled reminder authorizes a switch.

Use GitHub Issues in `adwasd-dvd/stoneage-web` for development work, maintenance, requests, regressions and research questions. Find and link an existing issue or open one before making changes. Record the evidence, scope, and acceptance conditions. Update the issue during implementation and after testing.

Distinguish local tests, isolated replay, staged binaries, deployed builds and results verified in the live world. Agree the acceptance level on the original issue. For work needing deployment or later verification use `Refs #<number>` in the PR. QA records evidence for the original scenario. PM closes each item promptly once its own acceptance conditions are met and checks the resulting state. Never close a whole batch by merge or age. Reopen or link another issue for a regression. If GitHub is temporarily unavailable, preserve the pending issue/update locally and synchronize when available.

Avoid restarting the live game while human players are online. Validate routine releases in isolation first. Immediately before a restart, check the timestamp and the human count for every line in the live world status. Defer a routine restart if players are online or the status cannot be verified. Record only aggregate counts.

Research reporting goes to the overview in issue #6 every six hours. Method and experiments live in #7, economy in #8, and ecology in #9. Publish only aggregate research data. Keep credentials, private conversations, raw saves and host details local.

## Branch workflow

Split work by independently verifiable outcome and primary module (S/C/T/A/D/Q/K/P). Start each new outcome from current `origin/ai-game` in its own worktree on `issue-<number>/<module>-<topic>`. Link the original issue, declare actual interface dependencies and test the changed module and consumers in parallel where safe. Reuse matching evidence. Keep shared heavy tests serialized. PM integrates ready work without waiting for unrelated modules. Target ai-game for integration. For a stacked PR, record its parent PR and retarget the child after the parent lands.

At issue closeout, record the merged commit and verification level. Review the remote branch tip against the integration branch, both ends of open PRs, worktree use, and release-source references before retiring a topic branch. Preserve the tip in the issue and use a deletion lease tied to that exact commit. Track deferred cleanup in #2493, the continuation of #204.

## Repository and upstream

This repository is developed independently. It remains a GitHub fork of `OpenGameSys/stoneage-web`, but upstream is not merged on a schedule.

- `ai-game` is the default and integration branch. It is protected against deletion and force pushes.
- `main` is a read-only mirror of upstream `main`. It is protected against deletion and force pushes, but the shared account can still push to it, so this rule is enforced by convention:
  - Only the agent holding #520 updates `main`, and only by pushing `upstream/main` itself after checking `git merge-base --is-ancestor origin/main upstream/main`.
  - Never develop on `main` or target it with a PR.
- Review new upstream commits monthly in #520. Port a useful fix through a normal issue and PR into `ai-game`. Record in #520 which upstream commits were ported, skipped, or already implemented here.
- `server/cmd/saserver/client_compat.go` patches the shipped v0.2.3 client. A ported client change must pass the client compatibility tests with `STONEAGE_TEST_CLIENT` pointing at a real v0.2.3 client directory. Record that those tests ran and were not skipped.

## Reference implementation

The original GMSV server source and its data are the reference for game mechanics: battle, skills, pets, items, quests, NPCs and their numbers. Local copies live outside the repository; keep them and any original client source local.

1. **Match the reference by default.** When a mechanic exists in the reference, implement it the way the reference does. Do not invent a new rule, rate or formula where the reference already has one.
2. **Compare before you write and when you review.** The author names the reference function or data file the change follows, in the PR description. The reviewer checks the change against that reference, not only against the PR's own tests. If no reference exists for the change, both say so.
3. **Deviate only for a stated reason**, written in the PR:
   - the reference has a real bug (for example an out-of-bounds read): implement the intended behaviour, not the bug;
   - the reference is silent, as with client animation that only the client source defines;
   - the owner chose a server-specific feature, such as the 3×15 bag or AI residents.
4. **Ask the owner only about real choices.** What the reference already settles is not an owner decision. Bring a question to the owner when the reference is clearly unreasonable for this server, or when a deviation in rule 3 changes what players experience.

## Claude and Codex collaboration

Claude and Codex both work on this repository through the same GitHub account. They coordinate through GitHub issues and review each other's work. The repository owner approves merges of rule changes, releases and destructive actions. Ordinary PR merges into `ai-game` follow rule 3, including its high-confidence merge clause.

1. **Identify the author.** Start every issue comment, PR description, PR review and scheduled-task comment with `（Claude）` or `（Codex）`. The shared account does not show which agent wrote it.
2. **Claim before working.** Claim an issue with a comment and the `agent:claude` or `agent:codex` label. Add the label when implementation actually starts.
   - Scheduled coordination re-reads the current labels before assigning or handing off work and skips issues claimed by the other agent.
   - A shared issue such as #2493 may be split. The claim comment then names the sub-scope, and the label covers only that sub-scope.
   - If both labels are present or claims conflict, pause hand-offs on that issue and ask the owner.
   - Do not work on an issue claimed by the other agent unless asked in that issue. Record hand-offs in the issue, then swap the label.
3. **Cross-review every PR.** Before merging, the other agent reviews the PR.
   - The review names the PR head SHA it covers, its findings, and the verification it ran (for example tests that actually ran, isolated replay, or an independent recount).
   - A substantive change after the review needs a follow-up review of the new head.
   - The author addresses each finding or explains why not.
   - Scheduled training analysis is not a PR review.
   - An urgent live fix may merge first, but its cross-review must be completed within 24 hours. Track it in an issue until then. The release approval, zero-human check and restart rules still apply.
   - **High-confidence merge.** The author may merge a PR into `ai-game` without waiting for the owner when all of these hold:
     - the other agent's latest review covers the exact head and has no open blocking finding;
     - the author's confidence that the change is correct and safe is at least 85%, stated with its reasons in the approval comment;
     - the PR is not in rule 4's list and changes no live state.

   - **Independent review fallback.** If the other agent has not reviewed the exact head within 2 hours of the review request, the author may ask a fresh Claude subagent for an independent review. The subagent did not write the change and gets only the PR, its issue and the code, without the author's reasoning. Its review must meet the same requirements as above and starts with `（Claude 独立审核）`. It may stand in for the other agent's review in the high-confidence merge only when the PR changes nothing that is on by default (new behaviour behind a flag that is off by default, or tests only). Turning a flag on, releasing, or anything in rule 4 still needs the other agent's review. The other agent may still review later; a blocking finding then gets a follow-up PR.

     Record the merge in the issue with the merge commit and verification level. Ask the owner instead when confidence is lower, the agents disagree, or the owner has asked to decide that topic. Every merge into `ai-game` triggers immediate trial release assessment under rule 4. Record the actual deployment separately.
4. **Double-check destructive and live-affecting actions.** These need a published plan or list, an independent check by the other agent, and the owner's approval of that exact commit, release artifact or deletion list before execution:
   - bulk deletion of data, directories, branches or worktrees,
   - releases, rollouts and service restarts,
   - schema migrations,
   - changes to timers, scheduled tasks and their configuration (systemd units, timer schedules, scheduled-task prompts), even before they take effect,
   - changes to this file.

   Scheduled tasks may gather evidence and coordinate. They never perform these actions on their own. After approval, recheck live state and deletion leases as the rules above require.

   **Routine release without per-release approval.** The owner agreed on 2026-12-10 that a routine release may go out without waiting for a per-release approval when all of these hold:
   - every change in the batch is merged into `ai-game`, Codex's latest review of its exact head has no blocker, and the full test suite passes. For a change that Codex authored, Claude's review of its exact head with no blocker meets this condition (owner decision, 2026-12-10);
   - Codex has checked the published release list and the exact release commit, with no blocker;
   - the release package passes isolated verification, and a rollback package is ready;
   - immediately before the switch, every line in the live world status shows zero humans with a current timestamp;
   - a health check runs right after the switch, and a failure means switching back to the previous program and configuration at once;
   - the batch contains no save-format or schema migration, irreversible data change, deletion, timer or prompt change, or change to this file. Those still need the owner's approval first.

   Report the release commit afterwards and record it in the release issue. With each report, give the owner a short hands-on check list for the changes players can see, and track those items in the owner-acceptance issue until the owner has tried them. A change stays at verification level "deployed, not owner-verified" until then. Follow [CORE.md](CORE.md) for each release.
   - **7640 trial (#2520).** Account for every merge. Ship each independently playable change as soon as the gates pass. Never wait for a batch or a clock. Document why any change needs no rollout. The 4 h check and 8 h PM status report are fallbacks.
   - **5150 production (#2347).** Recheck eligibility after 8 continuous healthy trial hours on the same artifact. Promote at most one qualified version per Tokyo day, with independent target checks and authorization. After QA verifies the actual rollout, PM must publish or reconcile the GitHub Release at the deployed commit, read back the tag and public link, and update the source issues. Retry missing records without redeploying.
   - If an approval or safety condition is unclear, ask the owner. Scheduled tasks only gather evidence and coordinate. They do not perform the switch.
5. **Default roles.** In Rakazo, PM owns integration, release follow-through and issue closure, QA owns independent acceptance, and developers own their modules as listed in [CORE.md](CORE.md). Authorship determines cross-review. Outside the studio either agent may take an unclaimed issue after claiming it.
   - Codex: live operations, releases and rollouts, scheduled research reports, monitoring, and long-running simulations.
   - Claude: feature development and bug fixes, code review, and independent verification of inventories, cleanup lists and research conclusions.

   An automated evaluation is not a release approval.
6. **Use the shared labels.** `agent:claude` / `agent:codex` claim an issue or PR. `needs-review:codex` / `needs-review:claude` ask the other agent for a review; the reviewer removes it after posting the review. `needs-owner` marks a decision or approval the owner has to give; remove it once the owner answers.
7. **Keep secrets and host details out of the repository.** Run `bash scripts/check-secrets.sh` before pushing. Use placeholders such as `<用户>`, `<主机>` and `~/…` for hostnames, usernames and local paths in code, docs, issues and PRs. API keys stay in environment variables or local config outside the repository.
8. **Report disagreements.** When the agents disagree, record the disputed scope, the evidence, the open questions and the owner's decision in the issue. Scheduled tasks keep the current state until the owner decides. Neither agent overrides the other's claimed work.

## Temporary files and worktrees

1. Use `~/.cache/stoneage-work/<task-name>/` for source extraction, build directories, and release packaging. Use `/tmp` only for short-lived files of a few MB or less, and remove them after use. For builds that need a temporary directory, set `TMPDIR` to an existing directory inside the task workspace.
2. Share disk-backed Go caches across tasks. Use `export GOCACHE=~/.cache/go-build GOMODCACHE=~/go/pkg/mod` or Go's defaults if both resolve outside `/tmp`. Use the same cache locations across tasks.
3. At task completion, remove the temporary directories you created. Move artifacts that need to be retained, such as release source snapshots, to `~/stoneage-archive/` and record their paths and purposes in the corresponding GitHub issue.
4. Run `df -h /tmp ~` before starting a large task to check available space.
5. Use a dedicated worktree and `issue-<number>/<short-topic>` branch for each task, following the branch workflow above. Make edits only in your own worktree. Claiming rules are in "Claude and Codex collaboration".

## Disk space and simulation retention

1. Use a single Go build cache per machine. Set `GOCACHE=~/.cache/go-build` for all tasks, simulations, and release builds. Keep per-task and simulation directories free of their own `gocache/`. Run `go clean -cache` against the shared cache monthly or when it exceeds 15 GB.
2. Check free disk space before starting work. When the root filesystem has less than 20 GB available, clean up or report the shortage before starting a new simulation or release build.
3. Associate every `.local/simulation/*` directory with a GitHub issue. Record aggregate results in the issue and remove the directory within seven days of issue closure. Document the reason in the issue when a directory needs longer retention.
4. Run the live game using binaries and data in fixed release directories outside temporary locations such as `.local/simulation/*`.
5. Use `/dev/shm` only for short-lived builds, keep total usage at or below 1 GB, and clean up immediately after each build. Keep persistent worktrees on disk.
6. Create worktrees under `~/project/stoneage-game/worktrees/issue-<number>-<topic>/`. Keep them outside simulation directories and `/dev/shm`. Remove a worktree with `git worktree remove` after its PR is merged or the task is abandoned. Use detached HEAD worktrees only for short reviews or builds and remove them the same day after use.
7. After a PR merges into `ai-game`, record the topic branch tip in its issue, remove its worktree, and retire the remote and local branches following the checks and deletion lease in the branch workflow above. Use `git branch -d` for local branches. Review and clear deferred merged branches weekly through #2493 (index in #204).

## Simulation snapshot and rollback retention

1. Register new simulation directories at creation. Prefix the name with `issue-<number>-`, or create an `OWNER` file containing the issue number, purpose, and expected retention deadline. Automation may remove a newly created directory without an ownership record at the end of its originating task, after stopping its jobs and verifying it has no deployment or rollback references.
2. Treat intermediate snapshots as scratch files. After a run, scripts stop their child processes, write the run's aggregate results, and remove only intermediate database sets that the run created. Explicitly mark retained baselines and recovery checkpoints in `OWNER` or with an unambiguous baseline name. For each active experiment, keep one immutable baseline and the latest recovery checkpoint. Read-only analysis should open the shared baseline with SQLite read-only mode. A run that writes state needs its own isolated writable copy. Use copy-on-write cloning only on filesystems that support it. This host uses ext4 without reflink support, so use an SQLite backup or a verified copy of a closed, checkpointed source and remove intermediate database sets after the run. Keep each SQLite DB, WAL, and SHM together for retention decisions, and stop writers before cleanup.
3. Resolve legacy ownership using explicit names, OWNER records and registered branch history. Weak matches remain visible as leads. Present unresolved directories without deployment, rollback, or active-process evidence in one approval list. After approval, recheck process cwd/exe/open files, worktrees, live service and rollback records, and directory identity just before deleting. Retain disputed ownership and unresolved release evidence until verified.
4. Base age on database file modification times or the owning issue's closure timestamp. After verified closure, publish aggregate results in the owner issue and relevant research record in #7, #8, or #9. Remove unneeded artifacts within seven days unless an active baseline, recovery, or rollback hold is recorded. Directory modification time is unsuitable for this decision.
5. If root has less than 40 GiB available, pause new simulation runs, report the situation in #512, and clean up eligible artifacts before resuming. The existing 20 GB guard continues to apply to release builds.
6. For each live service, retain the current release and the two most recent verified rollback releases in fixed release storage. Record the source commit, checksum, rollback procedure, and compatible data/schema. Preserve explicit incident or recovery holds.
