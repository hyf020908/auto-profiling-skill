# Linux operations reference

## Prerequisites

- Linux with `perf` matching the running kernel closely enough to record and decode data.
- Root or a service identity with the capabilities permitted by the host's `perf_event_paranoid`, `kptr_restrict`, container, and lockdown policies.
- Application symbols and unwindable stacks. Frame pointers give the most predictable continuous profiling behavior.
- Capacity for sampling data. Measure actual bytes per minute on the workload before choosing production retention.

Useful read-only checks:

```bash
uname -r
perf --version
sysctl kernel.perf_event_paranoid kernel.kptr_restrict
df -h /var/lib/autoprof
```

Do not change sysctls merely because a generic value is documented. First try the service under the existing policy and use its concrete error to select the smallest change.

## Stored files

Each completed slice has `<UTC timestamp>.perf.data` and `<UTC timestamp>.json`. Metadata contains wall-clock and monotonic anchors, allowing query samples to be filtered against a wall-clock incident range. `.tmp` files are incomplete recordings and are removed on daemon restart. The daemon lock prevents two writers sharing a data directory.

Age retention runs after every slice. Byte retention then removes the oldest remaining slices until the configured limit is met. A query needs both target-window and preceding baseline slices for the strongest comparison, but still produces a target report when baseline samples are absent.

## Reading reports

Flamegraph width represents sampled on-CPU stack frequency, not elapsed request latency. Frames are root-to-leaf from bottom to top. Wide leaf frames identify where CPU samples ended; wide ancestors group aggregate call paths.

The Markdown report uses inclusive symbol counts, so a sample can contribute to multiple symbols. Percentages are useful for ranking but must not be summed. The baseline is the equal-length interval immediately before the target window.

## Common failures

- `Permission denied`: inspect service capabilities and kernel perf policy; do not automatically set permissive sysctls.
- Empty or unknown stacks: install symbols, preserve frame pointers, or configure application-specific unwind support.
- `perf script` decode errors: use a compatible `perf` version on the capture host or a matching analysis host.
- Missing time window: check retention boundaries, timezone offset, daemon logs, and metadata timestamps.
- High overhead: lower `--frequency`, measure again, and inspect storage write rate.
