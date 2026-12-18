# Structured audit lifecycle

Each independently configured server owns one persistent audit store and a
single managed-file byte budget. A server instance is one running process.
A client instance communicates through a transport session, which may carry
many requests. Multiple direct STDIO instances for the same configuration
coordinate one store. Restart creates a new process namespace for event IDs
while preserving storage and the managed-file budget.

FlashGate uses the trusted role and canonical configuration path as the store
binding. The standard configuration name uses an `audit` directory beside the
file. Other names in the same directory use a distinct `audit-<binding>`
directory. A configured absolute override must identify a local store with an
existing parent. A store persists its server and storage policy binding.
Another configuration cannot open it. Conflicting limits for the same
configuration take effect only after previous policy holders exit and the new
policy is admitted under native coordination. A content edit or restart does
not change the configuration identity.

The [planned duration migration](planning/implementation-contract.md#bl-399-unified-duration-input)
will validate audit retention, interval, flush and intent settings through
the shared typed input while preserving their effective limits and failure
policy. In the [planned host lifecycle](adr/host-lifecycle.md), audit
finalization uses the time remaining under the host's absolute deadline and
its own tighter cap where applicable. A missed deadline or failed
finalization stays visible in the shutdown outcome.

An incomplete Direct STDIO shutdown includes a bounded audit snapshot in its
existing failure diagnostic on stderr. The host reports its shutdown reason,
phase and whether its deadline elapsed. If the recorder stopped waiting on a
deadline, `audit_wait_deadline` names the budget that supplied that deadline.
The host can still have time remaining when the audit budget expires.

The snapshot records the worker phase, initial maintenance result, latest
maintenance result and resource-close result. A result of `unobserved` means
the operation had yet to return or was never entered. A maintenance result of
`failed` identifies a rejected store operation without attributing it to a
specific native call. A phase sampled after a deadline may already have
advanced. The deadline field reports the wait outcome separately. Native
paths, store data, credentials and error text stay outside the diagnostic.
Successful shutdown adds no diagnostic output. The snapshot leaves audit
health, authorization, shutdown budgets and process exit classification intact.

## Event and correlation

Invalid frames and protocol requests never enter native operation dispatch.
Client-supplied request IDs, capabilities and descriptive metadata grant no
authority. If egress fails after an admitted effect, the audit projection
retains the available observed completion and native effect facts.

Audit observes declared operations at the core decision, native effect
admission and outcome boundaries. Each event has an immutable event ID formed
from a random process namespace and a monotonic number. The request reference
uses the existing trusted generation and request sequence. A parent reference
names a specific event across namespaces. A later independently authorized
action may carry the original request reference. IDs and retained references
give no permission.

BL-239 supplies the originating reference for authorized retained use while
each later action keeps its current request correlation. Audit distinguishes
its authorization decision, any admitted effect intent, completed release
handoff and outcome. Denied lookups omit the protected origin and operands.

One versioned UTF-8 JSON object occupies each line. Events have bounded
operation, version, UTC time, phase, reason and correlation fields, with optional
typed declaration, ordered operands, identity references and counters. An
allowed decision records authorized logical IDs. Only a positively bound native
intent or outcome can include an eligible normalized relative path. Caller and
effective execution references have distinct fields. Decisions made before
effective execution omit the effective identity.

Sensitive fields are excluded before encoding and queue admission. Native
paths, raw requests or errors, credentials, arguments and file contents stay
out of events. Optional paths are omitted if their safe form cannot be
established. Counts distinguish requested bytes from native bytes read and
written. An observed zero is recorded explicitly. Unobserved counts are omitted,
including when a failure occurs before the corresponding I/O.
Control characters, ambiguous relative paths and unsafe values have no record
boundary or field-name authority. Mandatory projection failures enter the
configured audit loss and availability policy.

Bound copy and write outcomes may include `counters.io`. Its closed
`effect` and `cause` fields summarize the filesystem outcome. It also
carries `expected_bytes` when eligible, and observed `created`,
`truncated`, `source_close` and `destination_close` steps. A step can
be `applied`, `not_applied` or `indeterminate`. A missing field has
no observation to record. Counts of native reads and writes remain
independent. Untrusted or missing completions have no native counters.
The `release_reason` can record a release failure after a confirmed
`COMPLETE` effect in the same bounded outcome.
The recorder aggregates these observations within the existing request
correlation without storing data blocks or payload contents.

### Catalog denial auditing

The trusted catalog composition binds one audit recorder to its exact
execution policy. All routes must share that policy and recorder. A mismatch
prevents the composition from binding. Auditing remains disabled when every
route in the composition has auditing disabled.

When an authenticated request reaches an admitted catalog and the requested
tool is unavailable there, the catalog submits one opaque denial decision
through its bound recorder. The decision uses the server-assigned request
correlation, pseudonymous caller, ingress origin, effective profile, and
opaque policy label. It omits the requested name, operation, variant,
arguments, operands, backend, and effective identity. Unknown and unavailable
tool names use the same generic Invalid params response.

Direct STDIO retains the policy label associated with its default route.
An audited composition containing only named routes uses a server-generated
label for the lifetime of that composition. The existing recorder bounds and
loss policy apply. An admitted invocation and any durable intent continue
to use the selected route's audit contract.

## Availability and lifecycle

Audit defaults to `operation_first`. A bounded asynchronous recorder owns one
writer per process. A slow, full or unavailable store produces explicit
degradation and bounded loss reporting. Ordinary operations remain governed by
their existing authorization and native safety checks.

When configured as `audit_required`, selected declarations require durable
intent before the protected native effect. The native adapter completes its
proof first and revalidates after the bounded wait. The file sink confirms
complete bytes and synchronizes the file before acknowledging. Linux also
synchronizes newly created directory entries. Windows confirms file data
through the platform flush contract. Filesystem, controller and power-loss
guarantees remain those of the native platform. A failed or late confirmation
prevents the selected effect. The actual outcome is captured separately.

![Standard audit records events asynchronously. Selected audit-required operations wait for durable intent and revalidate the native proof before the effect. Failed or late confirmation denies the effect. Outcome observation remains separate.](../assets/diagrams/audit-intent.svg)

The default queue caps both event count and encoded bytes per process.
The regular 100 ms batch interval limits the scheduled wait under light
load. Required intent wakes the writer immediately. Its configurable
two-second wait uses the same starting allowance as the writer I/O
budget. The two deadlines are independent, and queue or store failure
can refuse the effect earlier. The 256 MiB store cap can shorten the
nominal 30-day retention under sustained event volume. These defaults
bound resource use and waiting. BL-244 owns quantitative comparison and
tuning across native platforms and runtime modes.

Critical P0 records outrank High P1, Normal P2 and Low P3. When either queue
limit is reached, the oldest eligible event in the lowest priority class loses,
including the incoming event if it ranks below all eligible records. Ordinary
P0 events compete by age when only P0 remains. Durable intents and in-flight
records are protected from eviction. A bounded counters snapshot reports
observable losses after recovery. The shutdown deadline bounds the host wait.
An unclean shutdown can leave an observable intent without a known outcome.
Recovery never invents a terminal result.

## Storage and access

The sink appends bounded batches to UTC day partitions such as
`audit/2026/11/25/audit-000001.jsonl`. Each record uses its observation day,
including when it waits across midnight in the queue. Late records can open a
new segment in an earlier partition. A segment is closed at the configured
size, day boundary or an unrecoverable tail. A partial terminal record can be
truncated to the last validated boundary under the same native lock. Other
unexpected file states degrade the store.

Native file locks serialize append, rotation, retention and budget admission
across direct instances. A second lease keeps the store policy stable while
processes use it. The store refreshes its inventory on a structural change or
recovery and checks the current segment identity and size before each append.
The byte budget includes segment headers and coordination files. Every segment
written by a durable batch stays protected until confirmation under the writer
lock. If the full batch cannot fit, required intents receive a failure.
Filesystem metadata and block allocation are outside the managed-file byte count.

Retention checks age on startup, on writes and at one-minute maintenance
intervals subject to writer scheduling and native lock availability. It enforces
the byte budget before writing. The start of the
observation day is the conservative age bound for a partition. Records in the
same partition can therefore expire together. A shared UTC-minute checkpoint
preserves observed progress across backward clock steps and restarts. Unknown
objects and unproved links stop safe storage or retention. FlashGate neither deletes
foreign files nor repairs existing filesystem ownership or permissions.

Native OS permissions govern direct access. On Linux store nodes belong to the
server user and allow no group or other access. On Windows each new store
node receives the runtime account as its explicit owner and a protected
private ACL. The runtime verifies existing nodes before use. Ordinary FlashGate
tools cannot read, list, copy, write, move or delete the reserved audit tree.
For protected operands, the public denial is independent of whether the
selected object exists. Existing path and link safeguards still govern native
resolution. An authorized missing operand outside the protected scope uses
the operation's ordinary missing-object result.
Listing an admitted directory omits aliases to protected targets in either
presence state and preserves the ordinary entries in the result.
For a permitted relative symlink, the store guard checks the selected entry
and its parent separately from the resolved target and its parent. The native
hardlink check applies to the bound regular target, including an audit object
addressed by a hardlink outside the store.
Local actors with effective OS
access to the server account or privileged filesystem administration remain
within the OS trust boundary. Audit and technical diagnostics have separate
purposes and neither writes to MCP stdout.

BL-361 owns administrative queries, field and scope authorization, and any
integrity or indexing extension. Future producers reuse the central audit
contract and specify their own decision, correlation, field and release
acceptance. See [Configuration](configuration.md#audit),
[Testing](testing.md#audit-and-failure-path-tests), and the
[implementation contract](planning/implementation-contract.md#bl-166-structured-audit-and-correlation).
