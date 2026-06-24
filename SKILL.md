---
name: auto-profiling-skill
description: Autonomously deploy, operate, query, and troubleshoot continuous Linux CPU profiling from a Codex workspace. Use when users mention CPU 持续监控、CPU 飙升、凌晨 CPU 故障、历史 CPU 现场、perf、火焰图、根因分析, or ask to start/stop/check a profiler or analyze CPU stacks around a past timestamp. Execute the workflow on the local or connected Linux host and place reports in the current workspace; do not merely provide setup commands.
---

# Auto Profiling

Act as an operator, not as a documentation generator. Execute the requested profiling task with the bundled implementation and return concrete results. Do not require the user to enter this Skill's source directory or interact with its Go code.

## Establish paths

Set these concepts before acting:

- `SKILL_DIR`: the directory containing this `SKILL.md`. Resolve resources relative to it. Never assume the current directory is the Skill directory. If the runtime does not expose the loaded file path, locate `${CODEX_HOME:-$HOME/.codex}/skills/auto-profiling-skill`.
- `WORKSPACE`: the user's current working directory. Keep generated reports under `$WORKSPACE/autoprof-reports/` unless the user specifies another output path.
- `TARGET`: the Linux host that should be profiled. Use the current host when it is Linux. When the current host is not Linux, use an already connected SSH/remote execution tool if the user identified a target; otherwise ask for the target host because collection cannot run on macOS or Windows.

Never copy runtime recordings into the Skill directory.

## Determine the requested operation

Map the prompt to one or more operations and execute them:

1. `setup`: install and start continuous collection.
2. `status`: verify service state, newest slice, retention coverage, and disk usage.
3. `query`: analyze a requested incident time and generate a flamegraph plus report.
4. `configure`: change frequency, slice duration, retention, capacity, or data directory.
5. `stop` or `uninstall`: stop collection or remove the runtime while preserving recordings by default.
6. `troubleshoot`: diagnose permissions, missing symbols, decoding errors, gaps, overhead, or storage growth.

Infer obvious defaults. Ask only when the missing value materially changes the target or outcome, especially an absent Linux target or an ambiguous incident timezone.

## Execute instead of instructing

- Run safe read-only discovery immediately: OS, architecture, init system, `perf`, `autoprof`, service state, kernel perf policy, free disk, and current workspace.
- Use the installed `autoprof` when available. Otherwise build/install from `$SKILL_DIR` with `$SKILL_DIR/scripts/install.sh`; treat bundled Go files as an internal implementation resource, not a user project.
- Request tool approval directly when installation, package management, writing `/usr/local` or `/etc/systemd`, changing service state, or other privileged mutation is required. The user's explicit request to start/setup/stop profiling authorizes that operation, but it does not bypass the platform's approval mechanism.
- Do not silently change `perf_event_paranoid`, `kptr_restrict`, lockdown, or other security controls. First try the existing policy, then explain and request the smallest concrete change if the failure proves it necessary.
- Do not start a real system-wide profiler when the user only asks what the Skill does, requests a plan, or asks to inspect the repository.
- Do not end with commands the agent could have run. Continue until the requested outcome succeeds or a genuine permission/target blocker remains.

Read [references/operations.md](references/operations.md) before deployment, configuration, or troubleshooting. Use [packaging/autoprof.service](packaging/autoprof.service) as the systemd baseline and adapt paths/limits to the target host.

## Setup workflow

1. Inspect `uname`, architecture, available init system, `perf --version`, kernel perf policy, free disk, CPU count, existing `autoprof`, and existing service/data.
2. Reuse a healthy installation. Do not overwrite configuration or recordings unnecessarily.
3. If `perf` or Go is missing, identify the target distribution's package manager and request approval to install only the required packages. Go is only needed to build the bundled engine once.
4. Build the bundled engine from `SKILL_DIR`. Install the binary and service only after approval.
5. Choose defaults unless the user supplied values: 60-second slices, 99 Hz, seven-day retention, 20 GiB capacity, `/var/lib/autoprof` storage.
6. Ensure the service data path, group permissions, and systemd `ReadWritePaths` agree.
7. Start/enable the service when setup/start was explicitly requested.
8. Verify service health, one completed metadata/data pair, recent logs, and `autoprof status`. Do not wait for two full slices unless the user asks for extended monitoring.
9. Report what changed, active configuration, data path, service state, and any unresolved symbol/security limitation.

Do not perform destructive cleanup of existing recordings during setup.

## Query workflow

1. Normalize the incident timestamp. Prefer RFC3339 with an explicit offset. If the prompt gives a local time, use the target host timezone only when that intent is clear; otherwise ask for the timezone.
2. Default to five minutes before and five minutes after the incident unless the user specifies a range.
3. Check that retained slices overlap both the target window and, when possible, the immediately preceding equal-length baseline.
4. Create a unique directory under `$WORKSPACE/autoprof-reports/<incident-time>/`.
5. Run `autoprof query` against the target data. For a remote target, generate there and copy only the resulting `analysis.md`, `flamegraph.svg`, and `stacks.folded` into the workspace. Avoid copying raw `perf.data` unless necessary and authorized.
6. Inspect the generated analysis and flamegraph rather than returning paths alone.
7. Summarize the dominant process, widest relevant stack, symbols with the largest increase over baseline, supporting evidence, coverage gaps, and confidence limits. Link the workspace report files in the final response.

Treat the generated root-cause statement as an evidence-ranked candidate. CPU samples locate on-CPU paths but do not independently prove business causality; correlate with metrics, logs, traffic, and deployment events when available.

## Status and troubleshooting workflow

For `status`, verify all of the following rather than checking only systemd:

- service active state and restart count;
- newest completed slice age;
- oldest/newest retained timestamps;
- current bytes and free filesystem space;
- recent collection errors;
- `[unknown]`/symbol quality when a recent report exists.

For failures, distinguish permission policy, missing packages, incompatible `perf.data`, absent unwind/debug information, disk pressure, and actual collection gaps. Do not claim continuous coverage when slice metadata shows a gap.

## Stop and uninstall workflow

- For `stop`, stop/disable the service but preserve the binary, configuration, and recordings.
- For `uninstall`, remove the service and binary after approval. Preserve `/var/lib/autoprof` unless the user explicitly asks to delete recordings and acknowledges the loss of incident evidence.
- State exactly what remains after completion.

## Operational limits

- Support Linux collection only. Analysis also requires a compatible `perf` version.
- Keep continuous frequency within 49–199 Hz unless overhead measurements justify another value.
- Keep both age and byte retention enabled.
- Never remove active `.tmp` files manually; let startup recovery handle abandoned files.
- Recommend frame pointers or usable DWARF/unwind information and debug symbols when stacks contain significant `[unknown]` frames.
