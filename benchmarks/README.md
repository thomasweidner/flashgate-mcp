# FlashGate MCP benchmarks

FlashGate provides one reproducible benchmark system with three layers. It extends the existing `tools/call` serialization fixtures instead of creating a competing serialization suite.

## Layers

1. In-process Go benchmarks measure direct `tools/call` handler work, result construction, JSON serialization, allocations, result bytes, response bytes, and `tools/list` wire output for `read` and `write`.
2. `cmd/benchmark` starts the real previously built FlashGate binary and exchanges JSON-RPC over STDIO.
3. Ten reference workflows use a deterministic temporary corpus and report calls, wire sizes, result sizes, duration, filesystem counters, entry counts, resources, and the optional byte-based token approximation.

Use a server binary with capability profiles. The runner creates trusted
TOML fixtures for `read` and `write` in the process temporary directory.
The artifact keys `read_only` and `default` preserve the benchmark baseline
identities. Set the temporary directory to a trusted local
path if its default does not pass the [configuration checks](../docs/configuration.md#source-and-trust).

`cmd/benchmark` is a development tool. Release workflows continue to build and publish only `cmd/server`.

## Commands

Windows standard run (one first process plus 30 subsequent processes and 30 repetitions per workflow):

```powershell
& ".\scripts\benchmark.ps1"
```

Windows quick run (one first process plus 10 subsequent processes and 10 repetitions per workflow):

```powershell
& ".\scripts\benchmark.ps1" -Quick
```

Linux equivalents:

```bash
bash scripts/benchmark.sh
bash scripts/benchmark.sh --quick
```

The legacy `-RecordBaseline` and `--record-baseline` flags remain recognized for
compatibility but fail closed before any Go command, build, directory creation,
benchmark execution, or output write. These wrappers are diagnostic development
entry points, not an authoritative baseline-recording path. Every explicit or
default non-authoritative output name is checked physically. The wrappers reject
alias, junction, symlink, and other reparse parents into the repository baseline
directory, as well as existing final file symlinks/reparse points and unresolved
canonical baseline targets. The Linux default output is subject to the same
checks as an explicit path, and both wrappers repeat their policy check
immediately before starting the benchmark binary.

The runner then enforces the write boundary independently of the wrapper. It
opens the protected baseline directory and validated output parent as stable
`os.Root` handles (a directory handle on Windows and dirfd-based root on Linux),
compares their physical identities, and never opens an existing output target
for writing. The result is written and synced to a new exclusive temporary file
through the bound output root and published through a handle-relative rename,
which replaces rather than follows a final symlink introduced after validation.
The published directory entry must still identify the same opened file. An
output-parent or protected-directory path that changes after validation causes
fail-closed cleanup through the bound root. Normal diagnostic output therefore
cannot write through an alias into a versioned baseline; authoritative baseline
recording remains a separate process.

## Measurement environment

Qualified performance series require measured host load, sufficient available
resources, and a stable environment throughout the run. Apply the relevant
controller's resource limits and bounded runtime. Missing, conflicting, or
insufficient host observations prevent acceptance. Calendar time, time zone, and
daylight saving transitions have no effect on admission. Record the start and
end timestamps, time zone, and host observations as provenance.

Retain runs affected by competing load or an unstable environment as diagnostic
evidence. Exclude those runs from approval, regression comparison, and budget
tuning. Preserve the original evidence and assess the full series.

The local wrappers and quick runs provide diagnostic results. Authoritative
baseline recording requires the qualified two-phase workflow below. Incidental
timing and resource observations from functional validation are diagnostic only.

The audit workload for BL-244 reuses the STDIO runner and native process
metrics. BL-166 ships conservative configurable defaults supported by
deterministic tests. With qualified host admission, bind the exact unmodified
reference server with `FLASHGATE_AUDIT_REFERENCE_BINARY` and the candidate
server with `FLASHGATE_AUDIT_BENCH_BINARY`. Both paths must be absolute. Run
`go test ./internal/benchmark -run '^$' -bench '^BenchmarkAuditSTDIO$' -benchmem -benchtime=10x`
on each native platform using the task-owned temporary filesystem. The
reference, audit-disabled candidate and Operation First candidate receive
the same workload, profile and filesystem layout. The reported metrics
include read and write p50 and p95, throughput, startup, shutdown, CPU,
peak RSS, retained bytes and events, and persisted losses by cause.
The additional cases compare batch and flush settings, pressure, rotation
and durable intent, including ten processes sharing one configured server.
Assess the host after Windows and the native Linux environment are running.
Keep host pressure evidence alongside the per-process results.

The durable-intent cases exercise the configured default and an explicit
five-second wait. Before aggregating, the common runner qualifies each exact
read, denial and write response. The workload checks written bytes, absent
refused targets and unchanged read and denied fixtures. Request latency ends
at frame arrival. Throughput includes the controller's wire checks and excludes
the native fixture readback. Unexpected results fail the workload.

Process I/O counters are sampled after the final response, before shutdown.
Linux procfs reports storage-attributed bytes. Windows process transfer
counters include pipes and other nonstorage I/O. Compare Windows counters
against the disabled workload with the same wire traffic and use retained
store bytes as a separate measure after shutdown. Retained loss records
report delivered summaries, which retention can remove.

Run `go test ./internal/audit -run '^$' -bench '^BenchmarkAudit' -benchmem -benchtime=10x`
under the same admitted host conditions for controlled slow-sink, simulated disk-full,
native lock wait, saturated queue use and loss, start retention, partial-write
recovery and durable versus buffered native append with batches of 1, 32 and
128 records. Keep those results identified separately from the productive
STDIO workload. This audit comparison does not record a new general product
baseline. Existing deterministic wire, schema, and budget gates remain in
force.

Run only the in-process benchmarks:

```bash
go test -run '^$' -bench 'Benchmark(CallToolResultSerialization|CallToolHandlerProcessing.*|ToolsListWireSerialization)$' -benchmem ./internal/mcp/tools ./cmd/server
```

## Start and resource semantics

`first_process_start` is the first new server process started by the benchmark command. In a diagnostic wrapper run it follows the wrapper build; in an authoritative run it uses the previously prepared binary after the required quiet period and host gate. `subsequent_process_start` contains later new processes in the same run. These labels do not claim that an operating-system cold filesystem or executable cache was guaranteed or cleared.

Startup duration begins immediately before the operating-system process start call and ends when a valid `initialize` response has been received. The runner validates the negotiated protocol version, `serverInfo`, and `capabilities`, then sends the no-ID `notifications/initialized` notification before any later request or controlled exit. Workflow duration begins at process start and ends when the final valid response has been received. Controlled stdin closure and process exit validation happen after the measured response interval.

On Windows, the runner uses `OpenProcess`, `GetProcessMemoryInfo`, and `GetProcessTimes` to read current/peak working set plus user/kernel CPU time. On Linux, it reads `VmRSS` and `VmHWM` from `/proc/<pid>/status` and user/system CPU ticks from `/proc/<pid>/stat` independently. Available Linux values remain present when another metric is missing; each missing value is named in `unsupported_metrics`. Other operating systems report resource status `not_supported`, omit unsupported numeric metrics, and never emit plausible zero placeholders.

Idle working set is sampled immediately after `initialize`. Peak working set and CPU time are sampled after the final workflow response while the server is still alive.

## Counter definitions

- `request_bytes`: complete UTF-8 JSON-RPC request including its JSONL newline.
- `response_bytes`: complete UTF-8 JSON-RPC response including its JSONL newline.
- `result_bytes`: only the serialized JSON value in the JSON-RPC `result` member.
- `read_bytes`: content bytes successfully returned by `read_file`.
- `written_bytes`: content bytes successfully written or copied; all current read-only reference workflows correctly report zero.
- `scanned_bytes`: bytes actually inspected for search, hashing, classification, or comparable content analysis. All current read-only workflows report zero; ordinary `read_file` return bytes are not scans.
- `entries`: directory entries actually returned by successful reference calls.
- `calls`: `tools/call` requests whose expected result or tool-level denial was verified. `initialize` and `tools/list` are not counted.

These benchmark counters are runner-side measurements only. They are not added to public MCP tool results.

Workflow request byte counts include the initialization request and the 55-byte `notifications/initialized` JSONL notification. The notification has no response and never increments `calls`. The separate `tools_list_measurements` entries contain only the `tools/list` request and response.

## Reference workflows

New runs use the [V2 workflow catalog](v2/workflows.json). It covers
initialize, initialize plus `tools/list`, existing and missing
`get_path_info`, small and 64-KiB reads, small and 500-entry directory
listings, ten independent path checks, and ten independent file reads.
Every repetition starts a new read-only server process. The ten batch file
fixtures have distinct content and the same 26-byte length.

The corpus is created below the operating-system temporary directory, is removed after the run, and is never serialized into results.

The runner qualifies each handshake, ordered response, and final process
exit before including the sample in an aggregate. It checks read bytes
against the fixture, exact rooted metadata and ordered directory entries,
and the complete effective tools catalog against the reviewed revision and
profile snapshot. For filesystem calls it retains the projected decision,
intent and outcome. The post-run validator can replay the correlation checks
against the ordered request, including event IDs and parents, opaque caller
and effective identity, policy, authorized root, actual backend and operand,
and native counters. The final native corpus check verifies that the observed
tree still has the expected file identities and bytes.

V2 retains digests, request identities and counters per operation without
copying large payloads into the result. The post-run validator independently
reconstructs the expected fixtures, checks startup, catalog and workflow
inventories, and reconciles each deterministic aggregate and budget verdict:

```bash
go run -mod=vendor ./cmd/benchmark -contracts benchmarks/v2 -validate /path/to/benchmark-result.json
```

Result qualification applies even when the optional budget report is omitted.
V2 workflow duration excludes the preceding per-operation content checks
where the measurement can separate them. The protocol and initialization
checks needed before sending the initialized notification remain on the
measured path. The final content comparison, audit and native corpus checks, and
controlled shutdown happen outside the final-response measurement.

The controller-side qualification microbenchmark isolates the frame and
payload checks from server I/O. Use `BenchmarkV2Qualification` with
`-benchmem` to characterize its allocation costs. Its application-level
timing and allocation observations are diagnostic and separate from any
qualified server performance series.

## Token approximation

`approx_tokens_bytes4` is exactly:

```text
ceil(utf8_bytes / 4)
```

It is an orientation only, is not model-specific, does not use a tokenizer, and is not suitable for billing. Workflow values approximate complete response bytes; `tools/list` values approximate its complete response bytes.

## Baselines and budgets

[V2 result schema](v2/result.schema.json) and [V2 suite](v2/suite.json)
govern new results. Hard V2 catalog and response limits are derived from
the independently specified fixtures and reviewed profile snapshots,
including the BL-386 descriptions and schemas. They do not reuse sizes
from the historical three/eight-tool artifact or separate wire fixtures.
Soft CPU, memory and timing limits remain advisory.

`baseline.schema.json` and the adjacent V1 catalog, budgets and baseline
files describe historical `flashgate-benchmark/v1` results. The historical
reader checks the exact reference counters recorded in the V1 workflow
catalog. V1 artifacts do not contain the per-operation evidence required by
V2. The changed corpus, catalogs and measurement boundaries require a
separately qualified V2 series before any like-for-like comparison.

Versioned baseline creation is deliberately two-stage. First complete tests, vet,
lint, parser validation, and builds in isolated Windows and native Linux checkouts
from the same clean implementation commit. After the final preparation operation,
wait at least 180 seconds without further build, Git, scan, archive, or analysis
work. Then run exactly one authoritative three-block host preflight that records
CPU, disk activity, memory, and per-process CPU deltas. Only a passed preflight may
be followed by direct invocation of the already prepared benchmark and server
binaries. Run a 15-second intermediate gate before Linux and a final host gate
before copying, hashing, verifying, or archiving results.

The Windows source bundle, checkout, prepared binaries, output, logs, verification,
and controller stay below an explicit caller-provided task-bound workspace on
local fixed NTFS storage without reparse points. OneDrive, Dropbox, redirected folders, network
shares, and other synchronized paths are prohibited during the measured phase.
The Linux checkout and temporary output stay on native ext4 under `/home`, never
under `/mnt` or `/media`. OneDrive archival occurs only after the final host gate.
The legacy wrapper record flags are intentionally blocked; a policy-compliant
controller is prepared and independently reviewed for each authoritative attempt.

Ordinary local benchmark runs on dirty trees remain diagnostic and record
`working_tree_dirty: true` accurately.

Versioned results must not contain absolute host paths, user names, secrets, temporary directory names, or raw private environment variables. The runner never serializes its binary path, corpus root, or environment and replaces known paths in captured stderr.

Repository artifact tests load the Windows and Linux baselines together, enforce
complete provenance, budget, resource, sample, exit-status, stderr, warning, and
unsupported-metric gates, and compare an explicit deterministic cross-platform
projection while excluding only time, memory, CPU, generation time, and platform
identity fields.

`budgets.json` separates deterministic hard contracts from noisy soft review limits:

- Hard: complete and exact tool-profile/workflow measurement sets, tool/schema counts, wire/result byte maxima, reference workflow calls/counters, and all six selected-result allocation/payload records loaded from `budgets.json`.
- Soft: startup p95, workflow p95, idle/peak working set, and CPU time.

The versioned-artifact gate does not trust embedded `budget_evaluation`. It strictly
decodes each platform artifact and the canonical budget/workflow definitions,
rejecting unknown, duplicate, missing, mistyped, null, or trailing JSON content.
Typed Go invariants cover the complete current `baseline.schema.json` contract
without a third-party schema dependency. Hard and soft results are recomputed from
the loaded measurements only after exact hard/soft workflow key sets and positive
soft limits have been validated. The result is compared exactly with the embedded
evaluation, and any hard failure is rejected before the independent Windows/Linux
consistency check. Matching soft warnings retain their review-only meaning through
the complete platform gate and are excluded from deterministic cross-platform
projection. Runner result construction records budget messages only in
`budget_evaluation`; general result `warnings` contain only non-budget runtime
warnings and remain forbidden in clean versioned baselines.

Payload and allocation contracts are both validated in ordinary tests. Under race
instrumentation the functional serialization, payload, fixture, and budget-contract
checks still run, while only the `testing.AllocsPerRun` assertion is skipped because
the race detector changes allocation behavior. The authoritative race gate runs on
a supported race platform; on a Windows host without supported CGO/GCC, that absence is an
infrastructure limitation and does not justify relaxing allocation budgets. Native
Linux `go test -race ./...` remains required.

A hard failure makes the local benchmark command fail after writing its JSON result. A soft excess is recorded as a warning for review. The full process benchmark is not currently run in CI; cross-run baseline comparison and CI enforcement remain BL-249 and BL-250.

## Deterministic wire efficiency

BL-214 runs in ordinary Go tests. Use
`go test -mod=vendor ./cmd/server -run '^TestMCPConformanceWireEfficiency$' -count=1 -v`
to report measurements by exact revision, effective profile, route, tool
variant, fixture and transport. The test uses actual STDIO response frames.
It exercises both current startup modes under the production `2025-11-25`
path and the `2026-07-28` candidate policy. Initialization, discovery and
catalog frames are separate cases. Synthetic deliveries have a separate path
group and represent unavailable product mechanisms.

The verifier compares the complete decoded body to an independent expected
result and checks ordered payload locations against reference bytes. Response
bytes include transport framing. Result bytes count the JSON value in
`result`. A JSON-RPC error or event without a result has zero result bytes.
Useful bytes count text in UTF-8, decoded binary and media, or compact
canonical JSON at the declared structured payload location. The fixture
validates reported counters such as `size` separately. Metadata receipts and
resource links have zero useful bytes. Ordered ranges consume each reference
part once, even across several frames.

For strings, encoded payload bytes exclude the JSON quotes. The measurement
attributes escaping, structured formatting and Base64 expansion separately.
Payload class and encoding are independent so a new class can use an existing
decoder. The measurement attributes the
serialized values of compatibility fields, revision `_meta`, `resultType`,
cache fields and cursors. Shared JSON syntax stays in the envelope or residual
metadata cost. Domain and cursor bytes are included in metadata. Total
response bytes and useful bytes are accumulated over all frames. Reported
amplification divides total response bytes by useful bytes, and token cost
divides `ceil(total response bytes / 4)` by useful bytes. Both ratios are
absent for zero-payload results.

The fixture trace checks explicit response-side serialization passes and
buffer-to-string conversions at the instrumented boundaries. Its copy count
includes small metadata or error conversions where they occur. Internal Go
and OS copies are unobserved. The existing allocation benchmarks and budgets
remain separate from explicit copy counts. Synthetic frames have no observed
trace.

[Wire budgets](../cmd/server/testdata/wire-budgets.json) use the benchmark package's strict JSON
loader and have a separate versioned definition. Paths group only executable
combinations and named synthetic examples. A class sets absolute response,
result and overhead limits, with integer-scaled amplification and token
ceilings for nonzero payload. Choose bounds from the fixture's input range
and permitted representation and envelope costs. Review changes explicitly.
Historical `flashgate-benchmark/v1` artifacts, workflow counters and host
baselines retain their definitions.

The same gate reports BL-215 catalog and entry dimensions. Catalog text
costs sum decoded UTF-8 bytes of each name, title and description across
the response. Schema costs sum the exact emitted JSON values separately for
input and output. Instruction cost counts decoded UTF-8 and tracks whether
the field was present. Missing optional fields contribute zero. The complete
frame still charges JSON escaping, keys, syntax, JSON-RPC, revision values
and transport framing. Approximate tokens are computed from each aggregate
byte count independently.

Reference fixture measurements in bytes, with approximate tokens in parentheses:

| Executable policy | Entry response | Read-only catalog | Default catalog |
|---|---:|---:|---:|
| Production `2025-11-25` | 161 (41) | 2,426 (607) | 6,472 (1,618) |
| Candidate `2026-07-28` | 256 (64) | 2,583 (646) | 6,629 (1,658) |

![Horizontal bars comparing the read-only and default catalog frame sizes under the production and candidate policies. Exact byte values are listed in the table above.](../assets/branding/catalog-frame-bytes.svg)

The chart uses the same byte scale for these catalog frames. The candidate
revision is an internal fixture, and the measurements describe wire size.

Each reference frame has 34 JSON-RPC envelope bytes and one LF byte.
Revision-specific result values add 111 attributed bytes on the candidate
path and zero on the production path. Additional result syntax and revision
fields are reflected in the total. Entry instructions are absent in both.
The [effective composition contract](../docs/planning/efficiency.md#tool-catalog-and-initialization-budgets)
defines how future producers apply these ceilings.

### Producer integration

Add semantic references, placement checks and exact budget bindings for
material tool, representation, profile or revision changes. The registry and
conformance matrix determine which tool variants must have fixtures. For a
non-tool route, its owner supplies the actual negotiated producer inventory,
captures the applicable frames, validates authorization and capability
negatives, and uses the same measurement and exact coverage/budget checks.
Include per-part and total retrieval costs for pages, chunks, resource reads
and events. Distinguish compatibility fallback, control-only output and
errors from content delivery. A synthetic reference cannot satisfy an active
route binding. The
[successor matrix](../docs/planning/architecture-traceability.md#result-delivery-successors)
names the owners.

## Version 1.0 benchmark expansion

Versioned baselines are created only from a clean implementation commit. They are not retroactively rewritten when Version 1.0 contracts change.

Version 1.0 extends the benchmark system with the following measurements:

- useful payload bytes distinct from response and result bytes;
- wire amplification factor: `response_bytes / useful_payload_bytes` for payload-bearing operations;
- approximate token cost per useful byte;
- initialization instructions bytes and approximate tokens;
- per-profile `tools/list` bytes, approximate tokens, tool count, and deterministic catalog fingerprint;
- direct STDIO, proxy-to-service, and service-backend latency/CPU/memory overhead;
- per-principal queue, concurrency, fairness, and overload behavior;
- large-result inline, page, cursor, stream, and resource-handle behavior;
- text, media, binary, directory, search, process-output, and system-information payload classes;
- audit/logging overhead under bounded normal load;
- native adapter versus any proposed external native-program adapter before adoption.

Payload-heavy content must be counted once as useful payload even when a client-compatibility fallback causes additional wire bytes. Metadata-only operations report zero useful payload and are evaluated through absolute response/catalog budgets rather than division by zero.

## Runtime-mode benchmark matrix

Version 1.0 records at least:

| Mode | Required measurements |
|---|---|
| Direct STDIO | startup, initialize, catalog, workflow latency, CPU, RSS/working set, wire/result/useful bytes |
| Proxy plus local service | proxy startup, connection/handshake, end-to-end latency, proxy/service CPU and memory, IPC bytes |
| System service backend | idle service cost, per-client cost, concurrency, queueing, caller authorization, service-account backend cost |
| Auto mode | successful service discovery and no-service direct fallback without elevation |

Windows and Linux results remain separate. A platform result must not substitute unsupported metrics with plausible zero values.

## Cross-project comparison

`BL-261` adds a reproducible comparison against pinned versions or commits of:

1. FlashGate MCP;
2. the official Node.js filesystem reference server;
3. one selected native Rust filesystem MCP;
4. one selected Go filesystem MCP.

The comparison uses the same host, corpus, requested functionality, warm-up policy, repetitions, payload definitions, and reporting format. Missing functionality is reported as `not_supported`; it is not emulated through unmeasured wrappers. The report must archive exact versions, configurations, commands, and raw machine-readable results and must not claim superiority outside the measured workflows.

## Version 1.0 release use

The Version 1.0 gate in `BL-263` requires approved hard budgets for deterministic protocol/catalog/payload contracts and reviewed soft budgets for host-sensitive latency, CPU, and memory. New optional accelerators or external programs are not accepted into the initial release unless they demonstrate a material benefit and pass the same security and portability review.

<!-- FLASHGATE_PERFORMANCE_WORKSPACE_POLICY_START -->
## Primary Windows host workspace isolation

Authoritative performance and baseline attempts on the primary Windows
development host use an explicit caller-provided task-bound workspace on local
nonsynchronized NTFS storage. No personal global benchmark path is project
authority.

The source bundle, Windows checkout, prepared binaries, output JSON files, logs,
verification evidence, and measurement controller must remain below that local
workspace until both platform measurements and the final host-load gate are complete.

OneDrive, Dropbox, redirected profile folders, network shares, and other
synchronized locations are not valid measurement workspaces. Final reports and
review bundles may be copied to archival synchronized storage only after the
measured phase has ended.

Native Linux measurements continue to use the distribution's native ext4
filesystem under `/home`, never a Windows-mounted path such as `/mnt`.
<!-- FLASHGATE_PERFORMANCE_WORKSPACE_POLICY_END -->

## Interpreting result-envelope comparisons

The serialization suite compares the historical direct-domain result,
text-only MCP content, and the implemented text-plus-structured envelope.
The historical direct form is a comparison fixture, not a valid client
compatibility fallback. Small results can have high relative wrapper overhead;
large duplicated JSON payloads amplify wire bytes. Protocol correctness and
client compatibility remain hard constraints even when a smaller fixture is
faster.

Do not promote timings or allocation observations from a single historical
machine into a current performance claim. Compare the exact fixture, variant,
request/result/response byte definitions, toolchain, platform, and source
identity. Versioned JSON baselines and budgets, not an individual review report,
are the current machine-readable inputs. Planned payload classes must reduce
heavy duplication without silently changing the implemented result contract.
