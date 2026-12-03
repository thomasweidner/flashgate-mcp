# ADR-007: Domain-Separated Local System Core

## Status

Accepted

## Context

The implemented filesystem server is expected to grow into search, process, execution, and system-information functionality. Coupling those domains to MCP or JSON-RPC types would make reuse, testing, and later extraction difficult.

## Decision

Separate the local system core conceptually from the MCP adapter. Core packages must not depend on MCP, JSON-RPC, tool schema, or tool response types.

The accepted domains are filesystem, search, process, execution, system information, policy/capabilities, limits, diagnostics/audit, Windows adapters, Linux adapters, and the MCP adapter. Operations/jobs are an optional shared runtime service rather than a competing business domain or mandatory layer. Files and directories remain one filesystem domain.

The MCP adapter owns transport, tool registration, tool schemas, input validation, error translation, and structured serialization. Operating-system logic remains below it.

## Rationale

Domain ownership and inward dependency direction reduce duplication, keep policy enforcement consistent, and allow Go callers to reuse core behavior without MCP-to-MCP calls.

## Consequences

- BL-236 places the eight current filesystem operations behind a typed
  application dispatcher. The MCP adapter maps wire input and results at its
  edge, and the current-process backend calls the protected native registry.
- BL-239 adds shared retained-state admission to the same dispatcher.
  Domain consumers supply their object guards, native proofs, retention and
  cleanup. Transport adapters own wire projection and release handoff.
- Go components in the same codebase call the core directly.
- Future MCPs do not chain MCP calls internally.
- The core remains extractable without promising a stable public Go API prematurely.

## Security Impact

Policies, limits, validation, audit, and redaction remain shared boundaries below tool serialization. Domain adapters cannot bypass them.

## Implementation Guidance

The MCP adapter validates the wire and operation arguments before constructing
typed domain inputs. Requests rejected at that boundary cannot create native
effects or release protected results. The application preserves its own
authorization and native effect checks.

Introduce package boundaries incrementally. Keep DTO translation at adapter edges. Test domain behavior without MCP protocol types and test MCP translation separately.

## Deferred Decisions

- exact package names and interface shapes
- timing of any extracted core package or library
- public Go API and compatibility commitment
