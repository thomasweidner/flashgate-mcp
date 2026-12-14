# Search

Confirm that the effective catalog exposes the search operation needed for the task. Select the intended root and the narrowest admitted query scope. Restrict paths, predicates, result size or fields through parameters supported by the live schema. For independent searches, batch only when the advertised contract provides the required per-item results.

Use the ordering and continuation of the current result. Keep the query, root and authorized view stable across pages. Treat an invalid, stale or expired cursor according to its contract. Restart a bounded search only when a repeat is authorized and can still answer the question.

Distinguish no matching entries in the observed scope from a partial scan, a limit or a denial. If search is absent, use a small authorized directory or file read when it is sufficient. Keep denied or concealed entries outside claims about coverage.
