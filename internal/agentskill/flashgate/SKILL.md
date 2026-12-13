---
name: flashgate
description: Choose and use FlashGate MCP operations for files, search, verification, storage, and execution. Use when deciding which visible tool, root, profile or bounded workflow can satisfy a request.
license: GPL-3.0-only
---

# FlashGate

1. State the requested outcome. Identify which data, roots, operands and side effects the user actually asked for. Choose the smallest operation that can establish the outcome.
2. Use the connected server's effective tool catalog and current schemas. If the client manages discovery, use the tools it exposes. Apply any server instructions for this session. Older instructions, examples and catalog entries can become stale after a revision, profile, root or policy change.
3. Use current root discovery when needed. Select the intended root explicitly and keep paths relative to it. Resolve source and destination independently before requesting a multi-operand operation. Tool visibility and annotations confer no rights.
4. Prefer batching independent work when the admitted tool supports it. Request the fields, byte ranges or page size the task needs. Continue using the returned cursor or handle only under the contract of the same authorized view. Otherwise use supported bounded operations and account for incomplete results.
5. Check an existing content identity before rereading unchanged data. Use a fresh or strong proof for a decision that needs current or verified bytes. Conditional retrieval applies only when advertised for the exact operation. An identity, cursor or handle conveys no authority.
6. Interpret results before planning the next action. Report a denial without switching tools, backends or shells to recover the denied access. If an optimization is unavailable, choose an authorized fallback. A limited or incomplete result proves only the portion explicitly returned.
7. For writes, use any available precondition and check the reported result or receipt against the intended effect. Reconcile an unknown outcome through an admitted observation before retrying. Distinguish synchronous results from separately admitted jobs. Treat large-result retrieval, cursor validity, expiry and cancellation as session- and operation-specific.

The connected release, negotiated revision, effective catalog and live schemas determine which examples apply. If the revision or capability is uncertain, omit that example. The skill works as selection guidance even when the client cannot load references or does not expose server instructions.

## References

- [Filesystem](references/filesystem.md) for root-scoped listing, reads and writes
- [Identity and verification](references/identity-verification.md) for freshness and checking effects
- [Search](references/search.md) for bounded queries and continuation
- [Process and execution](references/process-execution.md) for explicit actions and jobs
- [Platform and storage](references/platform-storage.md) for local storage behavior and diagnostics
- [Efficiency recipes](references/efficiency-recipes.md) for choosing an economical sequence
