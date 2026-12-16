# Platform and storage

Use the advertised operations on the current native backend. Keep root policy, storage state and tool capabilities distinct. For a path that may involve remote, placeholder or unavailable storage, inspect what the admitted metadata actually states. Do not promise hydration, availability, compression or a local copy based on the platform alone.

For an explicitly requested local FlashGate diagnostic, first run the installed binary's `--version` and inspect `check --help`. If that release advertises the expected syntax, `flashgate-mcp check` runs passive diagnosis. Its output concerns the selected local runtime and conveys no MCP or filesystem rights. Check the actual session revision and effective catalog independently before recommending an MCP call.

The files self-check is a separate active operation. Use `flashgate-mcp check --active files --root <id>` only when the installed help confirms the syntax and the user explicitly authorizes the probe on that configured root. Completion concerns an owned probe file whose effect and cleanup are reported by the check. Report a denial, incomplete result or unverified cleanup as such. MCP diagnostic tools require their own availability and admission.

Use the installed release's exit contract. In the typed CLI, 6 means the
selected configuration could not be admitted. Exit 195 indicates attempted
non-host work with effects that were partial or could not be confirmed.
Use the diagnostic report to distinguish a verified cleanup from an
uncertain effect. An exit code provides no authority to retry the probe or
select a different root.
