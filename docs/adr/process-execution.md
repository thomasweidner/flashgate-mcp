# ADR-011: Managed Process and Command Execution

## Status

Accepted

## Context

Process observation and program execution are useful host operations but expose command lines, environments, identities, and powerful control surfaces.

## Decision

Use a Managed Process Registry. Every server-started process receives an opaque process handle used for status, output, waiting, and stopping. PIDs may be diagnostic fields but are not the sole security identity; PID reuse must not cause false association.

Apply [retained-state admission](../planning/implementation-contract.md#bl-239-execution-context-state-binding)
with independently declared status, wait, output and control. Bind process
identity and any retained CWD proof at the operation that needs them.
Separate execution deadlines, live management and terminal result expiry.
Compatible principal reconnect can preserve a handle to the same live
managed process. A replaced process or worker requires fresh native proof.

Stopping defaults to server-managed processes. External PID control requires the distinct `processes.control` capability plus a high-risk policy classification and is excluded from standard profiles. Process data, command lines, and environments are filtered and redacted.

Command execution uses configured executable IDs resolved server-side to allowed absolute program paths. Arguments are separate arrays. Working directories use an exact configured root ID and explicit relative directory under the [process working-directory and delegated-effects contract](../security.md#process-working-directory-and-delegated-effects). Environment propagation is allowlisted or explicitly defined. stdout and stderr are separate and bounded. Runtime, output, and concurrency are limited.

A future `run_command` is a synchronous wrapper over the Managed Process Engine.
Native Tool adapters use that same central launch and lifecycle boundary under
the [BL-220 policy](../planning/tool-adapters.md#bl-220-managed-execution).
Version 1.0 permits only typed no-shell execution with the configured
executable identity and effective platform controls. Interactive shells
require a separate future decision.

The [staged activation contract](../planning/implementation-contract.md#managed-process-activation)
keeps the SPR-056 foundations non-launching. BL-151 integrates the native
launcher in SPR-057 with effective BL-163 policy and native security and
lifecycle evidence before enabling public routes.

## Rationale

Opaque handles provide stronger lifecycle identity than reusable PIDs. A single execution engine prevents divergent policy and cleanup behavior.

## Consequences

- Process observation and control use separate capabilities.
- Windows and Linux adapters must implement equivalent policy outcomes.
- Output needs bounded ring buffers or equivalent streaming storage.
- Server restart behavior must be defined.

## Security Impact

Executable allowlisting, argument separation, root-confined working directories, environment allowlisting, output limits, redaction, and least privilege are mandatory boundaries.

## Implementation Guidance

Threat-model observation and execution separately. Implement registry identity and cleanup before control tools. Test PID reuse assumptions, races, timeouts, redaction, and platform isolation.

## Decision Gates

- external PID control remains separately capable, high-risk classified, and opt-in
- interactive input requires a later risk decision
- interactive shell support requires separate interactive/high-risk policy decisions
- CPU/RAM isolation mechanisms are selected per platform after research
