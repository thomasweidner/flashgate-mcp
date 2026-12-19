# MCP conformance validation

Native Go tests cover production revision `2025-11-25` and the compiled
`2026-07-28` candidate under an injected test policy, each with `read` and
`write` profiles. The candidate remains disabled in production. The
[protocol matrix](protocol.md) and [ADR-013](adr/mcp-compatibility.md) retain
their existing activation gates.

## Run and report

From the repository root:

```bash
go test -mod=vendor ./cmd/server ./cmd/mcpcheck -run 'Test(MCPConformance|Report|Coverage|Stateless|ProtocolRevision|Filesystem.*Wire|ToolsListWire)' -count=1
go run -mod=vendor ./cmd/mcpcheck -report /absolute/output-directory/mcp-conformance.md
```

For the report, supply an existing caller-controlled directory outside the
source tree; Windows callers use an absolute Windows path. Both the Markdown
output and adjacent `.tests.jsonl` log paths must be new. The tool runs focused
server tests and requires passing evidence for every mandatory family and
every snapshot revision/profile row. It rejects failures, skips, missing
evidence, and source drift. A failed run can leave its actual JSON log.
Source must remain quiescent during validation.

Full local `CANDIDATE` and both hosted regression jobs use the same
conformance evaluator on admitted Coverage evidence. The producing run binds
successful, uncached Coverage to the platform, source and toolchain, input
length and SHA-256, and original run identity. The consumer verifies the
bytes it actually reads. Its active
top-level test selection comes from the Go package's selected test sources.
Coverage also requires the exact reviewed subtest identities in
`cmd/mcpcheck/main.go`, bound to the active selected test files and the
inputs in `cmd/mcpcheck/native-inventory-helpers.json`. The catalog budget
helper and revision definitions affect the child names. The comparison detects
a missing subtest even if its parent completes and the log contains no event
for that child. Skips outside the selection do not affect MCP. Missing,
unexpected, failed, skipped, cached or inconsistent selected evidence fails
the gate.

Changes to the bound test sources stop Coverage reuse until the subtest
inventory is reviewed. Derive the names from the current cases, confirm the
exact list with the standalone run on the supported platforms, then update
the inventory and its digest. The digest reported on a source mismatch covers
the sorted source paths and their LF-normalized SHA-256 values. Coverage
reuse never updates the inventory or starts the standalone test process.

Local validation schedules `mcp-inventory` first for changes to potential
server test sources, declared helpers or the conformance tool, and in the
full matrix. It runs the inventory assertion from `cmd/mcpcheck` before
Coverage, Race and native directory acceptance. The full hosted regression
continues to execute the same assertion as part of its Go package suite.

The report identifies the Coverage producer and its original input. Its
`.tests.jsonl` sidecar contains the original selected events. The full
Coverage log remains a separate bound artifact. A Candidate correction can
reuse that producer while regenerating the report for the current source
binding. Both modes
require the same native families, executed snapshot rows and requirement
mapping. The official suite remains `NOT_RUN`.

The Windows and Linux regression jobs run this command as a blocking step
after Coverage and its baseline comparison. Each runner writes the report and
log under `RUNNER_TEMP` and retains available evidence for 14 days in the
MCP conformance artifact. CI compares snapshot bytes with the checked-in
fixtures. See the [integration contract](testing.md#integration-evidence-before-merge)
for the required checks and readback.

The regular conformance proof includes small native directory budget tests and
a large in-memory directory result through the product MCP output path. The
[large native directory gate](testing.md#directory-checks-by-purpose) separately
requires the two revision results from a 33,000-file native fixture on each
supported AMD64 platform. The full local Candidate and independent hosted
native directory jobs invoke the same command:

```bash
go run -mod=vendor ./cmd/mcpcheck -native-directory -report /absolute/output-directory/native-directory.md
```

Its source-bound report and original `.tests.jsonl` sidecar carry the
large-fixture evidence. Hosted CI retains both as
`native-directory-<platform>-<run-id>-<attempt>`.

The report binds HEAD, a deterministic hash of tracked and nonignored source
bytes, snapshot hashes, individual tests and official requirement mappings.
It does not replace repository-wide gates, native Linux validation or
independent review. BL-369 may consume this focused evidence later; this is
not a general release-report generator.

## Snapshots and completeness

Conformance checks the spelling of actual tool names and FlashGate-owned
schema properties, including nested result objects. Catalog and snapshot
parity bind those definitions to each effective runtime view. Review the
meaning and quality of new names under the
[public naming contract](tool-conventions.md#naming-and-exposure).

Four snapshots under `cmd/server/testdata/mcp` bind actual startup-registry
definitions, including name, title, description, complete input/output schemas
and every explicit boolean annotation. They also bind actual `tools/list`
wire results, initialization/discovery capabilities, revision metadata, and
successful calls for every registered result variant and a denied call for
each exposed tool in each profile.

Every successful filesystem call supplies the exact root field or fields
declared by its input schema. Negative cases cover strict argument decoding,
missing and unknown IDs, traversal, and combinations of source and target IDs.

The wire negatives also exercise `read_file` encoding in every
revision/profile combination. Valid and empty UTF-8 round-trip byte for byte
and malformed UTF-8 returns the safe `invalid_text_encoding` result.

Definitions are sorted by name; wire lists preserve their actual stable
registration order. Object keys are canonical, UTF-8 and indented, with LF
and a final newline. Fixtures use fixed content, relative names and fixed
server identity; no host paths, timestamps or secrets are recorded. Ordinary
tests only compare bytes. Deliberate updates require an explicit flag:

```bash
go test -mod=vendor ./cmd/server -run '^TestMCPConformanceSnapshots$' -count=1 -args -update-mcp-snapshots
git diff -- cmd/server/testdata/mcp
```

Review the complete diff, including new untracked snapshots, then rerun normal
tests without the flag. Tool owners add executable cases for every declared
result variant and a denial case to `mcpToolCases`, assert result placement
and new or changed parameter semantics, and
update the catalog and affected snapshots. Capability, profile, and revision
owners extend the existing discovery, revision/profile matrix, and wire
contracts, including a snapshot for every supported combination. The CI entry
point stays the same. Runtime and test declarations establish what the gate
can verify. Feature specifications and independent review establish whether
the declarations and assertions cover the intended behavior.

An intentional snapshot update requires independent review of the diff.
A technical PASS records executed coverage and accepted byte parity.
`docs/mcp-tool-catalog.json` remains the product catalog; snapshots are test
baselines of runtime/wire behavior, not another product catalog.

Mutation tests register an additional tool and reject missing coverage,
missing result variants, and snapshot drift. They also reject changed input/output schemas or descriptive
metadata, missing explicit-false annotations, missing tools, changed profile
membership, activated/announced revisions and unknown capabilities/members.
New capabilities require explicit tests or justified non-applicability.

## JSON Schema Draft 2020-12

The snapshot run compiles every registered tool's input and output schema in
each matrix entry, validates the functional success and security inputs and wire
`structuredContent`, and checks complete runtime/catalog parity in the `write`
profile. Input roots must be closed objects. Output roots describe success
objects. Error responses follow the separate tool and JSON-RPC error tests.
Future effective profiles extend the shared matrix under BL-110.

The Read and Write paths bind exact inventory, definitions, outcomes and
revision-specific wire measurements to the R and F hard classes. The
named-root cases cover closed inputs and success schemas, protected root
errors, derived operation eligibility, and compact structured delivery.
See the [catalog budget contract](planning/efficiency.md#tool-catalog-and-initialization-budgets).

The vendored test compiler pins Draft 2020-12 and rejects other dialect
declarations. Published schemas omit `$schema`. Reference resolution uses
the registered schema and embedded standard metaschemas. Missing external
resources fail without host file or network access. Put local reference targets
at standard schema positions such as `$defs`. The default dialect
treats `format` as annotation. Patterns use Go's regular expression engine
and its supported syntax. Schema validation does not model filesystem guards,
configured limits, Go integer decoding, or authorization.

`TestMCPConformanceSchema202012` exercises invalid metaschemas, dialect and
reference failures, Draft 2020-12 keywords, strict arguments and output
instance failures, and catalog mutations. `mcpcheck` requires this family and
the snapshot and completeness families in its test evidence.

## Wire coverage

The native suite exercises the complete legacy initialize and initialized
sequence before measuring a tools request, and exercises stateless requests
independently. The framing tests cover exact LF and CRLF budgets, bounded
recovery, invalid Unicode and duplicate names, correlation and transcript
ordering, and complete success and error frame limits. Negative cases inspect
whether malformed inputs reach a handler or release a protected result.
These are FlashGate tests. Official suite results are tracked separately.

The same gate checks [catalog and entry budgets](planning/efficiency.md#tool-catalog-and-initialization-budgets)
on captured executable responses. It reports catalog text and schema costs
and checks instruction presence and size separately from each complete frame.
The initialize and candidate discovery fixtures bind the exact
[profile instructions](protocol.md#server-instructions) to their admitted
catalog and measure decoded text, encoded result and LF framing independently.

The [wire efficiency gate](../benchmarks/README.md#deterministic-wire-efficiency)
reuses the registry, revision/profile matrix, executable cases and reviewed
snapshots. It captures complete frames with framing intact. Add the matching
semantic references and wire budget binding when a result or path changes.

The real parser, STDIO transport, router and serializers process requests.
Child-process tests also run real startup/environment loading under both
profiles, enforce protocol-only stdout, verify write authorization and reject
production candidate requests. No candidate CLI/environment switch is added.

Native contracts cover negotiation, notifications, unknown methods, malformed
envelopes, strict arguments, result/error shape, traversal and read-only denial.
BL-371 adds native `2025-11-25` ping tests for exact empty results, request IDs,
optional metadata, invalid parameters, message limits, both tool profiles and
tool-registry independence. The injected `2026-07-28` policy rejects the method
even when the handler is registered.
Candidate tests cover `server/discover`, calls before discovery, per-request
metadata, `UnsupportedProtocolVersion`, `serverInfo`, `resultType`, conservative
`ttlMs:0`/`cacheScope:"private"` hints and cross-revision behavior. Client
metadata and extensions grant no authorization.

## Official evaluation and limits

The [official suite](https://github.com/modelcontextprotocol/conformance/tree/c37eec888e1c6ff140af79987a40008548b7cc5f)
is pinned to `c37eec888e1c6ff140af79987a40008548b7cc5f`
(`0.2.0-alpha.12`). Its [2025-11-25 requirements](https://github.com/modelcontextprotocol/conformance/blob/c37eec888e1c6ff140af79987a40008548b7cc5f/requirements/2025-11-25.yaml)
and [2026-07-28 requirements](https://github.com/modelcontextprotocol/conformance/blob/c37eec888e1c6ff140af79987a40008548b7cc5f/requirements/2026-07-28.yaml)
use anchor `0.2.0-alpha.10`. The older set was reconstructed at that anchor;
the newer set was frozen at release. Each revision needs a separate run.

`official-requirements.json` maps all 83 server entries, preserving scored and
not-scored membership and upstream reasons. Client-leg scenarios are not
applicable to this server. Applicability, official execution and native subset
evidence remain distinct. Every official scenario is `NOT_RUN`: the pinned
runner connects to HTTP and expects named fixture behavior. No installation,
runtime dependency or HTTP bridge is used. Native PASS is never an official
suite PASS. Full MCP conformance is not claimed.

Absent resources, prompts, completion, Tasks, media, MRTR and HTTP/SSE behavior
is explicitly classified. The `2025-11-25` ping mapping points to BL-371's native
STDIO test. Its official HTTP scenario retains `NOT_RUN`. Fingerprints/cache semantics remain BL-219,
general release reporting BL-369 and HTTP transport BL-370. Snapshot success
does not activate the candidate or close those owners.

## Future support matrix evidence

BL-219 and BL-263 record the exact revision, transport, build and relevant
feature/profile combinations that are enabled and actually shipped. Record
disabled candidates and unsupported routes explicitly. Report **Native
FlashGate Conformance** and **Official Conformance** separately. `NOT_RUN`
means an official invocation did not produce execution evidence.
`NOT_APPLICABLE` requires a scoped reason, such as the official client leg
when FlashGate is tested as a server. An unavailable feature, suite or test
route does not itself exempt a scored requirement or confer a pass.

For HTTP, BL-370 must run the official server suite for each negotiated and
supported revision on its actual HTTP path. Keep separate results for
`2025-11-25` legacy initialization and `2026-07-28` stateless dispatch, even
where the two requirement sets contain the same scenario name. Bind the
suite version and commit, requirement-file identity and anchor, applicable
feature and test role, scored and not-scored membership with source reasons,
and actual invocation, output and exit evidence. Keep scored failures,
not-scored observations, unexecuted tests and justified inapplicability
visible. Preserve the historical `NOT_RUN` evidence above. Neither this
evidence plan nor the separate evaluation of direct official STDIO testing
adds an HTTP listener or an HTTP release requirement for Version 1.0.
