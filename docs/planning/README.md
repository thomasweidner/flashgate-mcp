# Product planning

These documents contain accepted product targets, not claims that all listed
features are implemented. `BACKLOG.md` remains authoritative for backlog
ownership, status, and milestones. Accepted issue fixes follow the
[implementation contract](implementation-contract.md) using their bound
GitHub Issue and fix scope. Keep product plans consistent with their
owning backlog rows and the accepted architecture decisions. Release procedures
and tooling follow the [contributor scope](../../CONTRIBUTING.md#scope).

| Plan | Purpose |
|---|---|
| [Implementation contract](implementation-contract.md) | Shared architecture, reuse, retrofit, validation and closure obligations. |
| [Architecture traceability](architecture-traceability.md) | Requirements, prerequisites, reuse, retrofit targets, validation and closure evidence. |
| [Tool adapters](tool-adapters.md) | Future public tool names, capability detail, adapter taxonomy, security, and resource constraints. |
| [Runtime modes](runtime-modes.md) | Direct STDIO, local proxy/auto, and operating-system service targets. |
| [Efficiency](efficiency.md) | Payload, catalog, latency, resource, and benchmark requirements. |
| [Release scope](release-scope.md) | Regular and prerelease publication, Version 1.0 acceptance and release-unassigned capabilities. |

See the [roadmap](../roadmap.md) for workstream orientation and the
[backlog](../../BACKLOG.md) for canonical implementation ownership. Accepted
plans do not authorize unrelated implementation, installation, credentials,
remote operations, or release actions.

Personal work queues, individual review batches, and execution reports are
not product plans and are kept outside this public documentation tree.
Removing such a report does not implement a feature or close a finding.
