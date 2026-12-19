# Runtime configuration

FlashGate reads one UTF-8 TOML file at startup. Use the [configuration template](flashgate-config.toml)
and set `files.work.path` to an existing absolute data directory that you
intend to expose. The template uses the default `read` profile.
In a Windows basic TOML string, use forward slashes or
escape each backslash. A TOML literal string such as
`'C:\FlashGateData\ReadOnlyRoot'` also preserves backslashes.

![Trusted TOML supplies an active profile and effective named-root policy. A tool call requires both levels of authorization and native operand checks.](../assets/diagrams/config.svg)

## Named roots

Configure one table per root and select the default explicitly.

```toml
[files]
default_root_id = "work"

[files.work]
path = 'C:\FlashGate\Work'

[files.archive]
title = "Document archive"
path = 'D:\Archive'
```

Root IDs are case-sensitive and match `^[a-z][a-z0-9_]{0,63}$`. The keys
`default_root_id` and the global size and entry settings below are reserved.
The former `default_id` and `roots` keys are also reserved. The default
must name a configured ID exactly. Up to 256 roots fit within the configuration
contract, subject to the 64 KiB document limit. Every path must be an
existing absolute directory that passes PathGuard and native protection
checks. An invalid secondary root prevents startup.

The optional `title` is display text that the administrator explicitly
publishes to callers authorized for that root. It must be nonempty,
printable UTF-8 of at most 128 bytes, without surrounding whitespace.
With an absent title or a title identical to the ID, clients display the ID.
Filesystem operations still require an exact configured ID and relative path
for every operand. Clients can discover usable IDs through
[named-root discovery](tools.md#named-root-discovery).
The [migration guide](migration.md#public-identifier-cutover) covers
upgrading an existing TOML deployment.

The flat root configuration uses these logical field groups.

| Group | Root configuration or effective values | Public discovery |
|---|---|---|
| `identity` | Root ID and `title` | Standard summary |
| `access` | Per-root `allowed_capabilities` | Effective usage and capability IDs |
| `limits` | Root sizes and effective global entry caps | Optional applicable fields |
| `file_types` | `allowed_extensions`, `allow_files_without_extension` | Optional |
| `link_policy` | `follow_symbolic_links` | Optional |
| `exclusions` | `excluded_paths` | Internal |
| `execution` | `allow_process_working_directory` | Internal |
| `location` | `path` | Internal |
| `policy` | `policy_id` reference | Internal |
| `backend` | Future backend selection | Internal |
| `cloud_policy` | Future materialization, hydration, and sync policy | BL-345 |
| `cross_root` | Future directed relationships | BL-376 |

`max_temp_size` is internal until its activating operation owner defines
and proves a public disclosure contract.

## Named policies

![An optional named policy supplies reusable root fields. Explicit root fields override inherited values and the global limits remain ceilings.](../assets/diagrams/root-policy.svg)

Use `[policy.<name>]` to define a reusable policy in the same TOML file.
Names match `^[a-z][a-z0-9_]{0,63}$` and are referenced exactly. A definition
grants nothing by itself. A resource can reference one policy with `policy_id` and
applies the fields supported by its resource type. Its explicit values override
the referenced fields individually. Lists replace the whole value. References
between policies are unsupported.

Filesystem roots support [link policy](#symlinks-and-reparse-points), [file-type restrictions](#file-types), the five [resource limits](#resource-limits) and
`allowed_capabilities`, a list of unique full capability IDs that apply to filesystem
roots. Omit the field at both levels for `["files.read"]`. Specify
`[]` to grant no root rights, including when overriding a named policy. Unknown
references or fields, duplicate definitions or rights, and invalid types or
values fail startup, including in unused policies.

```toml
[policy.workspace]
allowed_capabilities = ["files.read", "files.write"]

[files]
default_root_id = "documents"

[files.documents]
path = 'C:\Documents'

[files.projects]
path = 'C:\Projects'
policy_id = "workspace"

[files.archive]
path = 'D:\Archive'
policy_id = "workspace"
allowed_capabilities = ["files.read"]
```

The filesystem access list accepts `files.read`, `files.write` and
`search.run`. The latter is reserved for approved search consumers and
enables no current tool. Global capabilities such as `processes.read`
are profile grants and are rejected in filesystem access lists.
Each operand uses the rights of its explicit root ID. Two IDs can point to
overlapping paths and grant different access to them. The
[tool reference](tools.md) lists each operation's required root rights.
Writing requires a root grant and the applicable profile grants and risk
ceiling. Existing write deployments can follow the
[root access migration](migration.md#root-access).

## Symlinks and reparse points

`follow_symbolic_links` is a strict boolean supported only by named policies and
root tables. An explicit root value replaces the inherited value, including
false replacing true. Omission at both levels means false. Resolve each
effective value once during startup; even unused policy definitions must be
valid. There is no global link setting and no implicit grant of access or
functional capabilities.

```toml
[policy.workspace]
allowed_capabilities = ["files.read", "files.write"]
follow_symbolic_links = false

[files.projects]
path = 'C:\Projects'
policy_id = "workspace"

[files.archive]
path = 'D:\Archive'
policy_id = "workspace"
follow_symbolic_links = true
```

False denies link traversal, including linked parents. Listings omit denied
links; stat reports a denial rather than target metadata or absence. True
permits supported relative symlinks only when their entire resolution stays
inside that root. Absolute targets, escaping links, cycles, excessive chains,
Windows junctions and unknown/unsupported reparse objects remain denied.
Root-path ancestors must also have supported resolution. Explicit root aliases
may use supported relative links when enabled; they bind one effective root
and cannot change that root during operation.

Native Linux effects require `openat2` support and reject nested mount/volume
transitions, including same-device bind mounts. There is no weaker fallback.
Windows opens content through a bound parent and rejects a final reparse
object before content I/O or truncation. All eight operations retain identity,
configuration protection, access, extension and resource checks. Unproved
relative-link relocation is denied; a same-parent leaf-link rename remains
supported. Recursive scans never descend through directory links.

See [tool semantics](tools.md#link-and-native-effect-semantics), the
[security boundary](security.md#symlinks) and the explicit
[pre-1.0 cutover](migration.md#per-root-link-policy).

## Process working directories

Set `allow_process_working_directory` only in a named policy or a root table. It accepts
the TOML booleans `true` and `false` and defaults to `false`. A root inherits
the named-policy value when its field is absent. An explicit root boolean
overrides it independently of link policy, exclusions, access and limits.

```toml
[policy.execution_workspace]
allow_process_working_directory = true

[files.work]
path = "/srv/flashgate/work"
policy_id = "execution_workspace"

[files.archive]
path = "/srv/flashgate/archive"
policy_id = "execution_workspace"
allow_process_working_directory = false
```

An internal working-directory operand names the exact root and a relative
directory. Use `.` for that root, or a path to an existing eligible
subdirectory. PathGuard, configuration protection, link rules and applicable
exclusions still apply. The setting grants directory selection only. The
[security contract](security.md#process-working-directory-and-delegated-effects)
defines the independent profile, resource and native-effect requirements.
The current tools have no process-launch route.

## File types

Set `allowed_extensions` and `allow_files_without_extension` only in a named policy or
a root table. They are additional restrictions, independent of root access,
profile grants, PathGuard, configuration protection and resource limits.
With both fields absent at both levels, existing configurations have no
additional extension restriction, including for extensionless files.

```toml
[policy.documents]
allowed_extensions = [".txt", ".md", ".tar.gz"]
allow_files_without_extension = false

[files.work]
path = "/srv/flashgate/work"
policy_id = "documents"

[files.other]
path = "/srv/flashgate/other"
policy_id = "documents"
allowed_extensions = "unrestricted"
allow_files_without_extension = true
```

Each absent root field independently inherits its policy field. A root list
replaces the entire inherited list, including `[]`. The exact scalar
`"unrestricted"` removes the suffix restriction; it does not erase an inherited
extensionless boolean. Resolve both fields before applying these defaults:

| Effective extension setting | Extensionless boolean absent at both levels | Effect of an explicit/inherited boolean |
|---|---|---|
| Absent or `"unrestricted"` | True | False denies extensionless names only |
| Any list, including `[]` | False | True also permits extensionless names |

An empty list denies every suffixed name. `[]` with true permits only
extensionless names. No wildcard or other scalar string is supported.
Unused policies are validated too; malformed/duplicate tokens, wrong types,
unknown fields or references and duplicate definitions reject startup before
exposure. The effective policy is immutable and startup does not rewrite TOML.

Tokens start with a dot and contain nonempty dot-separated ASCII segments
matching `[a-z0-9][a-z0-9_-]*`. Require lowercase tokens; filenames use ASCII-only
case folding. `.txt` permits `A.TXT`, not `a.txt.exe`. `.tar.gz` permits
`a.tar.gz`, not `a.gz`; `.gz` also permits `a.tar.gz`. `.env` is extensionless,
while `.env.txt` is suffixed. No MIME token, wildcard, separator, whitespace,
control character or Unicode lookalike is repaired into an allowed token.
With an effective restriction, portable basename checks reject trailing
dots/spaces, stream syntax and other ambiguous spellings rather than repairing
them into a match. With absent or `"unrestricted"` extensions and extensionless
names allowed, BL-106 adds no portable name restriction. Existing controls can
still address native Linux names such as `colon:token.txt`, `tail.txt.`,
`tail.txt ` and `back\slash.txt`. A colon in a Linux basename is not a Windows
alternate data stream. Native Windows device, ADS and trailing-dot/space
mappings remain denied independently in every mode. File effects always
require a provable regular-file type; a suffix never classifies contents or
grants access to a device or special object. Structural directory operations
do not require a filename suffix.

Both the supplied name and resolved native name are checked, including allowed
links and Windows short-name aliases. Under a restriction, moving a relative
link to another parent or moving a directory containing relative links is
denied when its projected target cannot be established. Same-parent link
renames and absolute links still require every other check. File effects,
overwrites and bounded recursive preflights use the same policy below MCP;
see [tool semantics](tools.md#file-type-enforcement).

## Path exclusions

```toml
[files]
default_root_id = "work"

[policy.workspace]
excluded_paths = ["A/X", "logs/my*.log", "reports/report-202?.pdf"]

[files.work]
path = "/srv/flashgate/work"
policy_id = "workspace"

[files.other]
path = "/srv/flashgate/other"
policy_id = "workspace"
excluded_paths = []
```

Set `excluded_paths` in a named policy or a root table. Omit it on a root to
inherit the policy's list, with an empty list when no policy value applies.
An explicit root list replaces the whole inherited list. In the example,
`files.other` clears its inherited list. Any effective exclusion from
another applicable root still applies to overlapping paths.

Patterns are root-relative and match complete paths or their ancestors.
`A/X` excludes `A/X` and paths such as `A/X/y.z` and `A/X/Z/file.txt`.
`A/X2`, `A/XY` and `B/file.txt` remain eligible under this rule.
Use `/` as the separator on both platforms. Within a component, `*`
matches zero or more Unicode characters and `?` matches one. Other
accepted characters are literal. The grammar rejects recursive `**`,
character classes, brace expansion, rooted or traversing patterns and
ambiguous components such as trailing dots or whitespace. The same list applies to files,
directories, symlinks and paths that have yet to be created. Matching
uses the native filesystem's verified case semantics.

Each list accepts up to 64 patterns. A pattern accepts up to 1,024 UTF-8
bytes and 64 components, with up to 255 bytes per component. The 64 KiB
configuration ceiling still applies. An active policy bounds an operand
route to 4,096 bytes, 128 components and 65,536 component-matching steps
across all its applicable rules and spellings.
The server denies unproved mappings or work beyond those limits.

Use local NTFS paths on Windows. Case-sensitive lookup uses exact spelling.
Case-insensitive lookup supports provable ASCII folding and exact Unicode
characters. A comparison that would require an unproved Unicode fold
denies access. On Linux use the native ext filesystem of the root mount,
without casefolding, bind mounts or additional mount transitions in data
routes. The server rejects configuration if it cannot bind the configured
roots when any effective exclusion list is active. A configuration with
only empty effective lists retains the existing filesystem behavior.

See [ADR-005](adr/filesystem-abstraction.md#bl-375-path-exclusions)
for link and overlap semantics and the
[security boundary](security.md#path-exclusion-boundary) for
interaction with active configuration protection.

## Resource limits

![Five independent resource dimensions cover file content, writes, scanned data, encoded results and temporary bytes. Caller limits can only tighten bounds.](../assets/diagrams/resource-budgets.svg)

`files.max_file_size`, `max_write_size`, `max_scan_size`, `max_result_size`
and `max_temp_size` are global hard ceilings. A named policy can supply any of
these fields. An explicit `files.<id>` field replaces that policy field;
an absent field inherits the policy or global value. Every effective value
must stay within its global ceiling. Invalid or expanding unused policy
definitions also prevent startup. These immutable values grant no access or
capabilities. Two root IDs may have different caps even for the same directory.

| Dimension | Current measurement |
|---|---|
| File | Content bytes read, written or copied, per file. Metadata-only stat and rename do not read file contents. |
| Write | Complete new content for write and file copy, using the same ceiling. |
| Scan | Content bytes read by read/copy; raw name bytes visited by list, recursive delete and directory-move inspection, including filtered entries. Listing/deletion entry ceilings remain independent. |
| Result | Complete serialized MCP success result, including JSON escaping, content blocks, structured metadata and revision-owned fields. The protocol response ceiling additionally counts JSON-RPC framing, request ID and newline. Mutation receipts are admitted before side effects. |
| Temp | Aggregate live temporary-data reservations per exact root ID. Current filesystem operations create no scratch files; future consumers use `Registry.ReserveTemp` before allocating and release on every exit, also enforcing tighter operation/request budgets. This is distinct from heap and transport-buffer bounds. |

Size settings accept positive TOML integers as bytes or English strings such as
`"1 234"`, `"1,234"`, `"8.3 GB"`, `"8.3 GiB"` and `"10MiB"`. Strings use
a decimal point and either correctly grouped commas or single spaces for
thousands. There is no locale inference. Units are case sensitive: `B` is bytes,
`b` is bits; SI prefixes are `k`, `M`, `G`, `T`, `P`, `E`, and IEC prefixes are
`Ki`, `Mi`, `Gi`, `Ti`, `Pi`, `Ei`. Units are optional for byte strings. One
optional space separates the number from its unit. `"8,3 GB"`, `"8.388.608"`,
mixed grouping, unknown units, zero, negatives, floats, overflow and fractional
values below one byte are invalid. Exact rational arithmetic floors fractional
bytes for hard ceilings. Strings are limited to 128 bytes; the normalized
configuration ceiling must be smaller than the signed 64-bit maximum.

`internal/resource.ParseSize` and `FormatSize` are the shared pure helpers.
The formatter chooses the largest IEC byte unit that divides the value exactly,
otherwise bytes. Thus all spellings of 10485760 bytes become `10 MiB`, and
1536 bytes becomes `1536 B`. Its output roundtrips exactly. BL-373 must reuse
this formatter. Startup normalizes in memory and never rewrites the file.

Client `read_file.max_bytes` can only tighten the global, root, file and scan
bounds. `list_roots` applies the smallest effective root result limit among
the roots returned on the current page. The limit covers the complete MCP
success result including the continuation, escaping and revision fields.
An empty page uses the applicable request and transport limits. A result
that cannot fit returns the existing safe `limit_exceeded`
error; mandatory error envelopes are outside the success-result budget and
remain subject to the existing protocol error contract. No partial success
payload is emitted. Future batch, archive and job owners must additionally
declare aggregate effects and hard backend enforcement before activation.

## Profiles

`read` grants `files.read` and exposes the three filesystem read tools and
two derived discovery tools. Select
`write` explicitly to grant `files.read` and `files.write` and expose all
eight filesystem tools. Root rights govern each call independently of the
profile's tool exposure. Path and configuration-protection checks also apply.
The server admits a profile only when its exact effective tool and variant
inventory has matching wire, schema and result evidence for the enabled
revision. A granted capability alone cannot expose a new tool.

```toml
[profiles]
base_profile_id = "dev"
additional_profile_ids = ["changes"]
max_risk = "mutation"

[profiles.dev]
allowed_capabilities = ["files.read"]

[profiles.changes]
allowed_capabilities = ["files.write"]
```

Profile IDs match `^[a-z][a-z0-9_]{0,63}$`. The built-ins `read` and `write`,
the options `base_profile_id`, `additional_profile_ids`, `max_risk`,
`excluded_tools` and `excluded_operations`,
and the former keys `active`, `include` and `definitions` are reserved.
Each definition requires an explicit array of exact, unique [capability IDs](adr/capability-profiles.md#functional-capability-contract).
An empty array contributes zero rights. Every definition is validated,
including inactive definitions. `additional_profile_ids` selects distinct additional
profiles only when `base_profile_id` is explicit. The union is independent of order.
Definitions contain grants only and cannot include other profiles.

`max_risk = "read"` restricts an otherwise writable configuration to read
operations. The default ceiling is `mutation`. An operation derives its risk
from reviewed capability definitions and its own minimum risk. The TOML
ceiling adds no grants and cannot change an operation's risk classification.
An explicit `max_risk = "high"` is valid. High-risk operations still require
their exact grants, a measured executable view, and any separate security
policy. The current STDIO host exposes only the same measured filesystem
catalogs with this ceiling.

The current STDIO host admits the measured `files.read` and
`files.read` plus `files.write` combinations, including equivalent custom
profiles and explicit compositions. Selecting an unmeasured combination
fails startup with `invalid_profile`. Known capabilities for future tools may
appear in valid inactive definitions. The host supports one or more named
roots under either measured catalog.

### Restrict tools and operations

Use the optional lists in `[profiles]` to narrow the effective profile:

```toml
[profiles]
base_profile_id = "write"
excluded_tools = ["delete_path"]
excluded_operations = ["overwrite"]
```

`excluded_tools` removes the named tool and all its operation variants.
`excluded_operations` accepts a special kind such as `overwrite` for all
tools that declare it, or a specific selector such as `move_path:overwrite`.
The specific example still allows an otherwise authorized move to a new
destination. `recursive` currently selects only recursive deletion.

The lists combine as a union and preserve existing behavior when omitted or
empty. An overlapping global and specific selector is valid. Unknown names,
duplicates within a list and unsupported tool/kind pairs fail configuration
validation. Names match exactly. The lists accept neither wildcards nor
regular expressions, and there is no selector for the ordinary variant.
Root, capability, risk and resource checks still apply to every eligible operation.

The table is derived from the declarations used by the policy and dispatch.
The [machine-readable tool catalog](mcp-tool-catalog.json) publishes the same
selector inventory under `server.profileConfiguration.selection`.
Every tool below can appear in `excluded_tools`. For entries with a special
kind, use that kind alone or join the tool and kind with a colon.

<!-- operation-inventory:begin -->
| Tool | Special operation kinds |
| --- | --- |
| `copy_path` | `overwrite` |
| `create_directory` | None |
| `delete_path` | `recursive` |
| `get_path_info` | None |
| `get_root_info` | None |
| `list_directory` | None |
| `list_roots` | None |
| `move_path` | `overwrite` |
| `read_file` | None |
| `write_file` | `overwrite` |
<!-- operation-inventory:end -->

## Source and trust

![The server selects one trusted configuration, binds and validates the source, then uses an immutable snapshot. A source or validation failure stops startup.](../assets/diagrams/configuration-source.svg)

| Executing host | Default |
|---|---|
| Direct STDIO or a future user-scoped host | `~/.flashgate/flashgate_config.toml` under the executing user's OS profile |
| Future Windows system service | `C:\ProgramData\FlashGate\flashgate_config.toml` |
| Future Linux system service | `/etc/flashgate-mcp/flashgate_config.toml` |

Run `flashgate-mcp` for the user default, or pass `--config <absolute-path>`
to select one alternate file. Pass the flag and path as separate arguments.
An override replaces the default even when the selected file is absent.
The executable directory, project directory, working directory, and
environment supply no alternative sources. The operating system account
mapping supplies the user home. The host binds its role before the file opens.

Provision the configuration with OS permissions appropriate to the executing
account. FlashGate requires a readable regular file that it can open
consistently. Linux opens components relative to verified directories.
Windows opens the source with short-lived handles and restricted sharing.
Source paths through symbolic links, junctions or other redirects fail
source validation.

Before enabling tools, FlashGate rechecks the source identity and verifies
that it can bind one protection snapshot to all resolved data roots.
Overlapping roots are allowed when native identity and mount checks support
the binding.
A failed binding or changed source identity reports `root_not_allowed`.

The file is limited to 64 KiB. Use the exact lowercase key names in the
template. Unknown keys, duplicate keys, wrong types,
unsupported settings, and invalid limits fail startup. The running process
uses a validated snapshot and reads the file again on restart. Startup
performs no configuration writes. Failed startup leaves stdout empty and
reports a safe category on stderr. See [startup troubleshooting](client-setup.md#startup-troubleshooting).

## Runtime diagnostics

Run `flashgate-mcp check` to validate the trusted configuration, native
runtime and backend binding, roots and configured support. The passive
check uses the same profile and effective catalog admission as STDIO
startup for the production revisions. If admission fails, it reports
`invalid_profile`, preserves the established configuration and root
findings, and leaves identity and component observations unchecked.
The report lists the production revision policy and the audit configuration.
Configured audit does not establish that its store is healthy. Passive checks
create no test objects, open no audit store and start no MCP transport.
For files, `files` reports backend support and `files_admission` counts
allowed, denied and unchecked roots under the current execution policy.
`files_probe` records whether the active probe ran. Passive permission
observations establish admission only for the diagnostic sequence and do
not verify actual native writes, reads or cleanup.
The diagnostic route requires storage that can be inspected locally. It
reports unproved mounts, drive mappings and linked storage paths without
following them.

```text
flashgate-mcp check --json
flashgate-mcp check --config <absolute-path>
flashgate-mcp check --active files
flashgate-mcp check --active files --root work
flashgate-mcp check --active files --all_roots --json
flashgate-mcp check --help
```

`--config` uses the ordinary trusted absolute override in either mode.
`--all_roots` selects each configured logical root once in canonical order
and takes precedence over a syntactically valid `--root` in either argument
order. Otherwise `--root` selects the exact ID. With neither option, the
active check uses only `files.default_root_id`. Missing or unrecognized
selections fail without fallback. Root detail is given by position. Large
runs report counts with up to 32 detail rows. The cleanup-failure,
remaining-object, unknown-poststate and uncertain-effect counts include
all checked roots, including those omitted from the detail rows.

An actively checked root needs read and write policies, a permitted test
filename, enough bounded scratch and normal audit admission. The probe uses
a distinct randomly named file with a text or extensionless name. It verifies
actual content, byte counts and write close. Nonrecursive cleanup requires the
identity obtained during exclusive creation. The report separates removal
from the independently observed poststate. See [diagnostic effects](security.md#diagnostic-effects).

Exit `0` means readiness was established or all selected active probes
passed. Exit `4` means every selected active probe confirmed a denial
without a native file effect. The passive authorization summary describes
preflight and does not determine the active exit code. Exit `1` covers
other failures, such as a run that checked only some roots or observed a
mix of outcomes. Exit `2` means malformed arguments or an unknown selected
root, `3` an unavailable diagnostic, and `6` missing or invalid
configuration or root binding, including a rejected effective profile.
An incomplete or unverified operation takes precedence with exit `195`.
A run blocked by unavailable required audit admission before any file effect
can return `196`. Text and JSON expose the same result codes. Relative-path
selection and repair are planned separately.

## Configuration protection

The operating system and its administrators control permissions and
provisioning. FlashGate protects the selected resource from ordinary tool
reads, disclosure and mutation.
Contents remain protected under ordinary root read grants, including when
the selected file is used as a copy source. Ordinary listing and stat can
still return allowed content-independent metadata. BL-373 owns future
administratively authorized redacted views. The snapshot stays effective
after independent file changes until a validated restart or a later
authorized configuration mechanism. See the [security contract](security.md#configuration-trust-and-protection).

## Supported settings

TOML booleans use `true` or `false`. Size fields accept positive byte integers
or the exact strings above. Entry/record counts remain integers and timeouts
remain milliseconds.

| Key | Type and runtime default | Effect |
|---|---|---|
| `runtime.mode` | String, host-selected (`"stdio"` in the current executable) | Must match the bound runtime role. |
| `files.default_root_id` | Required string | Must name an existing root ID. Tool calls provide their own explicit IDs. |
| `files.<id>.path` | Required string per root | Existing absolute data directory, subject to PathGuard. |
| `files.<id>.title` | Optional display string | Shown to callers authorized for the root. |
| `files.<id>.policy_id` | Optional policy name | Reference one named policy. |
| `files.<id>.allowed_capabilities` | Optional capability ID array | Replace the referenced access list. Missing access at both levels defaults to `["files.read"]`. |
| `policy.<name>.allowed_capabilities` | Optional rights array | Supply shared filesystem rights for roots that reference the policy. |
| `policy.<name>.excluded_paths`, `files.<id>.excluded_paths` | Optional pattern array | Inherit the policy list or replace it in full. An explicit empty list clears it for that root. |
| `policy.<name>.allowed_extensions`, `files.<id>.allowed_extensions` | Optional extension array or exact `"unrestricted"` | Independent per-field inheritance; absent is unrestricted, `[]` denies suffixed names. |
| `policy.<name>.allow_files_without_extension`, `files.<id>.allow_files_without_extension` | Optional boolean | Inherit independently; default true with absent/unrestricted extensions, false with a list. |
| `profiles.base_profile_id` | String, `"read"` | Select a built-in or validated custom base profile. |
| `profiles.additional_profile_ids` | Array of strings, empty | Explicit composition with additional distinct grant sets. Requires explicit `base_profile_id`. |
| `profiles.max_risk` | String, `"mutation"` | Operation risk ceiling. Accepts `"read"`, `"mutation"`, or explicit `"high"`. |
| `profiles.excluded_tools` | Array of exact tool names, empty | Remove all variants of each named tool. |
| `profiles.excluded_operations` | Array of exact operation selectors, empty | Remove a declared special kind globally or for one tool. |
| `profiles.<id>.allowed_capabilities` | Required array of capability IDs per definition | Declare the custom profile's exact grants. |
| `files.max_file_size` | Size, 10485760 | Maximum file content for read, write and copy. |
| `files.max_write_size` | Size, 10485760 | Maximum complete write or copied content. |
| `files.max_scan_size` | Size, 10485760 | Maximum inspected content/name bytes per operation. |
| `files.max_result_size` | Size, 16777216 | Maximum serialized MCP success result. |
| `files.max_temp_size` | Size, 10485760 | Maximum aggregate live temporary-data reservations per exact root ID across concurrent operations. |
| `policy.<name>.max_*_size`, `files.<id>.max_*_size` | Optional size for the five resource fields above | Inherit and replace per field, within global hard ceilings. |
| `files.max_list_entries` | Integer, 1000 | Maximum scanned directory entries, including filtered entries. |
| `files.max_delete_entries` | Integer, 1000 | Maximum entries for recursive deletion. |
| `security.allow_hidden_files` | Boolean, `false` | Allows dot-prefixed data paths subject to other checks. |
| `security.allow_unc_paths` | Boolean, `false` | Allows a UNC data root subject to other checks. |
| `policy.<name>.follow_symbolic_links`, `files.<id>.follow_symbolic_links` | Boolean, `false` | Root override replaces the named-policy value; supported relative in-root links only. |
| `policy.<name>.allow_process_working_directory`, `files.<id>.allow_process_working_directory` | Boolean, `false` | Independently inherited root permission to select an eligible process working directory. |
| `protocol.max_message_size` | Size, 16777216 | Maximum inbound JSON-RPC message, including newline. |
| `protocol.max_argument_size` | Size, 12582912 | Maximum tool call params or arguments. |
| `protocol.max_response_size` | Size, 16777216 | Maximum serialized JSON-RPC response, including newline. |
| `logging.level` | String, `"off"` | Select `"debug"` for optional diagnostics. |
| `logging.target` | String, `"stderr"` | The only supported diagnostics target. Stdout carries MCP only. |
| `logging.format` | String, `"text"` | Select `"json"` for one JSON object per diagnostic line. |
| `logging.max_record_size` | Size, 4096 | 128 to 65536 bytes per emitted record, including its newline. |
| `logging.max_records` | Integer, 10000 | 1 to 1000000 diagnostic records per process. |

Optional diagnostics are redacted before emission and omit messages that
exceed the output bounds. Startup failures use fixed stderr messages.

## Audit

Omitting `[audit]` enables asynchronous audit with the defaults below.
`enabled = false` disables new recording. It cannot be combined with
`audit_required`. Ordinary tools remain excluded from the reserved store.
See [structured audit](audit-lifecycle.md) for path, ownership and failure semantics.

| Setting | Default | Meaning |
|---|---|---|
| `enabled` | `true` | Enable audit recording. |
| `failure_policy` | `"operation_first"` | Select the normal asynchronous path or `"audit_required"` for selected intents. |
| `store_path` | Empty | Use the protected default beside the trusted configuration. An override is an absolute local path with an existing parent. |
| `max_store_size` | `"256 MiB"` | Shared limit for all managed file bytes. |
| `max_segment_size` | `"16 MiB"` | Limit for a segment including its header. |
| `retention` | `"30 d"` | Maximum age measured conservatively from the start of the UTC observation day. |
| `max_event_size` | `"4 KiB"` | Bound for an encoded record including its line break. |
| `max_queue_events` | `1024` | Maximum queued events per process. |
| `max_queue_size` | `"4 MiB"` | Maximum queued encoded bytes per process. |
| `max_batch_events` | `128` | Maximum events in one writer batch. |
| `max_batch_size` | `"256 KiB"` | Maximum encoded bytes in one writer batch. |
| `flush_interval` | `"100 ms"` | Maximum regular batch interval before writer or store delay. |
| `flush_timeout` | `"2 s"` | Upper bound on the host's shutdown wait. |
| `required_intent_timeout` | `"2 s"` | Maximum wait for the selected pre-effect confirmation. |
| `required_operations` | `[]` | Explicit declarations in Audit Required mode. Use a name, name and variant, or declared risk class. |

Sizes use the same SI, IEC, and numeric byte grammar as other resource
settings. Durations accept a positive integer followed by a space and `ms`,
`s`, `min`, `h`, or `d`. A day is 24 hours. Name examples include
`filesystem.write` and `filesystem.write:overwrite`. Class selectors are
`risk:read`, `risk:mutation`, and `risk:high` when present in the declaration
set. Unknown, duplicate or incompatible selectors fail configuration
validation.

## Complete STDIO example

Set both paths to existing absolute data directories. This example composes
a read base with a custom write grant, then applies an independent root
policy to each operand. The root `archive` overrides the shared capability,
extension and size settings. It inherits the shared exclusions. Use the
[starter template](flashgate-config.toml) for the read-only default.

```toml
[runtime]
mode = "stdio"

[files]
default_root_id = "work"
max_file_size = "10 MiB"
max_write_size = "10 MiB"
max_scan_size = "10 MiB"
max_result_size = "16 MiB"
max_temp_size = "10 MiB"
max_list_entries = 1000
max_delete_entries = 1000

[files.work]
path = "/srv/flashgate/work"
title = "Work documents"
policy_id = "documents"
allow_process_working_directory = false
follow_symbolic_links = false

[files.archive]
path = "/srv/flashgate/archive"
title = "Read-only archive"
policy_id = "documents"
allowed_capabilities = ["files.read"]
allowed_extensions = "unrestricted"
allow_files_without_extension = true
max_file_size = 1048576

[policy.documents]
allowed_capabilities = ["files.read", "files.write"]
excluded_paths = ["private", "logs/my*.log"]
allowed_extensions = [".txt", ".md"]
allow_files_without_extension = false
allow_process_working_directory = false
follow_symbolic_links = false
max_file_size = "2 MiB"
max_write_size = "2 MiB"
max_scan_size = "4 MiB"
max_result_size = "4 MiB"
max_temp_size = "2 MiB"

[profiles]
base_profile_id = "read"
additional_profile_ids = ["changes"]
max_risk = "mutation"

[profiles.changes]
allowed_capabilities = ["files.write"]

[security]
allow_hidden_files = false
allow_unc_paths = false

[protocol]
max_message_size = "16 MiB"
max_argument_size = "12 MiB"
max_response_size = "16 MiB"

[endpoints]
windows_pipe_name = ""
linux_socket_path = ""
connect_timeout_ms = 5000
request_timeout_ms = 30000
shutdown_timeout_ms = 5000
max_frame_size = "16 MiB"
ipc_version = 1
fallback = "disabled"

[logging]
level = "off"
target = "stderr"
format = "text"
max_record_size = "4 KiB"
max_records = 10000

[audit]
enabled = true
failure_policy = "operation_first"
store_path = ""
max_store_size = "256 MiB"
max_segment_size = "16 MiB"
retention = "30 d"
max_event_size = "4 KiB"
max_queue_events = 1024
max_queue_size = "4 MiB"
max_batch_events = 128
max_batch_size = "256 KiB"
flush_interval = "100 ms"
flush_timeout = "2 s"
required_intent_timeout = "2 s"
required_operations = []
```

## Planned first-run configuration and administration

[BL-395 first-run setup](planning/implementation-contract.md#bl-395-safe-first-run-provisioning-and-configuration)
will explicitly create one validated configuration using the version-matched
template. The planned default is a verified temporary directory dedicated
to the executing user, with initial root `work`, profile `write`,
risk ceiling `mutation` and explicit `files.read` and `files.write` for
that root. Setup will also support the explicit selection of another
valid absolute data directory. Planned setup accepts optional `--root`, `--path`
and `--config`. Their defaults are `work`, the verified dedicated temporary
directory, and the role-specific configuration path. BL-395 decides the
command spelling in coordination with BL-373. Temporary contents can
disappear when the operating system cleans up. Startup fails safely if the
root is missing and does not create setup state.

The current manual configuration continues to use the documented
[`read` profile fallback](#profiles) when no profile is specified.
Future setup preserves existing configuration on repeat and update.
New root grants default to read-only, and changing the default root
does not change grants. The binary, config and audit store stay outside
the initial data root.

[BL-373 administration](planning/implementation-contract.md#bl-373-authorized-mcp-configuration-management)
will use separate authority for native CLI and supported MCP callers.
It will provide protected effective views, typed previews and authorized
updates. [BL-396 reporting](planning/implementation-contract.md#bl-396-effective-configuration-and-tool-availability-reporting)
will extend the existing check model with bounded configuration, effective
access and tool availability explanations. [BL-397 registration](planning/implementation-contract.md#bl-397-opt-in-mcp-client-registration)
will opt in the selected client and preserve unrelated settings. It consumes
a valid FlashGate configuration. Follow [client setup](client-setup.md)
for the current shipped workflow.

## Planned duration input

[BL-399](planning/implementation-contract.md#bl-399-unified-duration-input)
will converge the endpoint and audit duration inputs on one typed grammar.
For example, the future inputs `2000`, `"2 s"`, and `"2s"` mean the same
duration. Use the current setting names and value types in the tables on
this page with current FlashGate releases. The duration owner will publish
the exact key placement, accepted spellings and migration for the delivered
change. Request and connection timeouts, audit domain limits, and the
absolute host-shutdown deadline serve different scopes.

## Managed runtime contract

The central model reserves the role values `proxy`, `auto`, `service`, and
`user-host` for future hosts. The current executable starts direct STDIO.
Keep the `endpoints` defaults in a direct STDIO configuration. Future hosts
bind their role and consume these typed values from the same configuration:

| Endpoint key | Type and default | Validated scope |
|---|---|---|
| `windows_pipe_name` | String, empty | Local pipe name of up to 128 ASCII letters, digits, periods, underscores, or hyphens. |
| `linux_socket_path` | String, empty | Clean absolute local socket path of up to 107 bytes. |
| `connect_timeout_ms` | Integer, 5000 | Connection timeout, 1 to 3600000 milliseconds. |
| `request_timeout_ms` | Integer, 30000 | Request timeout, 1 to 3600000 milliseconds. |
| `shutdown_timeout_ms` | Integer, 5000 | Host shutdown timeout, 1 to 3600000 milliseconds. Direct STDIO uses the existing 5000 ms default. |
| `max_frame_size` | Size, 16777216 | Frame limit, 1 to 67108864 bytes. |
| `ipc_version` | Integer, 1 | The only supported contract version. |
| `fallback` | String, `"disabled"` | `"direct-if-absent"` is accepted for a future auto host only. Configuration failures are terminal. |

Endpoint discovery belongs to BL-229. Transport, service, and HTTP owners
implement activation separately. Future service logging targets such as
Windows Event Log and journald require native integration. BL-166 owns
structured audit and its lifecycle. The other planned configuration domains
are defined in the [runtime modes ADR](adr/runtime-modes.md#configuration-contract).

On direct STDIO termination, the host applies the default shutdown timeout
once. Audit `flush_timeout` can shorten its share of that deadline. The
reporting boundary distinguishes verified cleanup from an incomplete shutdown.

An activating host treats authority replacement as a new policy revision
within its actual host lifetime. It resolves current action rights before
retained use and preserves compatible original scope. The
[retained-state contract](planning/implementation-contract.md#bl-239-execution-context-state-binding)
adds no configuration keys or live-reload activation.

See [migration](migration.md#root-configuration) for conversion and rollback
from environment-based releases, and [client setup](client-setup.md) for
launch and acceptance.
