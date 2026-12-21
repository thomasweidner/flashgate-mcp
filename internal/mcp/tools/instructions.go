package tools

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/thomasweidner/flashgate-mcp/internal/execution"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/entry"
	"github.com/thomasweidner/flashgate-mcp/internal/mcp/handlers"
	"github.com/thomasweidner/flashgate-mcp/internal/operation"
	"github.com/thomasweidner/flashgate-mcp/internal/protocol"
)

// Instructions reads the same activated composition as tools/list.
func (r *Registry) Instructions(ctx handlers.Context) (string, *protocol.Error) {
	text, _, rpcErr := r.DiscoveryInstructions(ctx)
	return text, rpcErr
}

// DiscoveryInstructions returns the text and freshness from the same
// freshly authorized view used by tools/list.
func (r *Registry) DiscoveryInstructions(ctx handlers.Context) (string, bool, *protocol.Error) {
	view, _, err := r.activeView(ctx)
	if err != nil || view.instructions == "" {
		return "", false, &protocol.Error{Code: protocol.ErrInternalError, Message: "internal error"}
	}
	return view.instructions, view.privateCache, nil
}

// Instructions returns the projection for startup validation of this view.
func (v *CatalogView) Instructions() string { return v.instructions }

// PrivateCache reports the intended wire qualification of this projection.
// Only an admitted view may be served to a client.
func (v *CatalogView) PrivateCache() bool { return v.privateCache }

// instructionProjection describes only the current native STDIO representations.
// The executable activation fixtures independently bind their schemas and results.
func (v *CatalogView) instructionProjection() (string, error) {
	composition := v.Composition()
	if composition.Origin() != execution.InheritedSTDIO ||
		(composition.Protocol() != execution.MCP20251125 && composition.Protocol() != execution.MCP20260728) {
		return "", nil
	}
	has := func(name string, id operation.ID, variant operation.VariantID) bool {
		route, exists := v.Route(name)
		return exists && route.Backend() == execution.CurrentProcess && route.Representation() == "" &&
			slices.Contains(v.entries[name].variants, operation.Key{Name: id, Variant: variant})
	}
	defaultVariant := operation.DefaultVariant
	roots := has(operation.ListRootsTool, operation.ListRoots, defaultVariant)
	rootInfo := has(operation.GetRootInfoTool, operation.GetRootInfo, defaultVariant)
	stat := has(operation.GetPathInfoTool, operation.GetPathInfo, defaultVariant)
	list := has(operation.ListDirectoryTool, operation.ListDirectory, defaultVariant)
	read := has(operation.ReadFileTool, operation.ReadFile, defaultVariant)
	write := has(operation.WriteFileTool, operation.WriteFile, defaultVariant)
	writeOverwrite := has(operation.WriteFileTool, operation.WriteFile, operation.OverwriteVariant)
	mkdir := has(operation.CreateDirectoryTool, operation.CreateDirectory, defaultVariant)
	remove := has(operation.DeletePathTool, operation.DeletePath, defaultVariant)
	removeRecursive := has(operation.DeletePathTool, operation.DeletePath, operation.RecursiveVariant)
	copyFile := has(operation.CopyPathTool, operation.CopyPath, defaultVariant)
	copyOverwrite := has(operation.CopyPathTool, operation.CopyPath, operation.OverwriteVariant)
	move := has(operation.MovePathTool, operation.MovePath, defaultVariant)
	moveOverwrite := has(operation.MovePathTool, operation.MovePath, operation.OverwriteVariant)
	mutates := write || writeOverwrite || mkdir || remove || removeRecursive || copyFile || copyOverwrite || move || moveOverwrite

	clauses := [...]struct {
		applies bool
		text    string
	}{
		/* C01 */ {true, "Use the most specific available operation. Follow its current schema, scope and limits; discovery and these instructions do not grant rights. Do not bypass a denial through another route."},
		/* C02 */ {stat || list || read || mutates, "Use the exact authorized root ID and root-relative path for each filesystem operand; a label or host path does not establish access."},
		/* C03 */ {roots, "Use list_roots when the root ID is unknown. Continue only when next_after_root_id is returned, passing it as after_root_id; each page uses current authorization."},
		/* C04 */ {rootInfo, "Use get_root_info for root policy. Request only needed groups from available_fields; an omitted group is not proof of unrestricted access."},
		/* C05 */ {stat, "Use get_path_info for metadata or existence, without a separate existence check. For this query, exists:false reports genuine path absence; a denial is not absence."},
		/* C06 */ {list, "Use list_directory for immediate children; use . for the selected root. A limit error is not a partial listing."},
		/* C07 */ {read, "Use read_file for complete UTF-8 text. max_bytes is a bound, not a byte range or continuation; invalid encoding or an exceeded limit yields no file content."},
		/* C08 */ {stat && read, "Reuse still-valid metadata. Avoid a separate stat when the next operation already performs the required checks and no independent observation is needed."},
		/* C09 */ {mutates, "Check the actual result and any effect status. After an uncertain mutation or lost receipt, establish the affected state through authorized observation before considering another action."},
		/* C10 */ {write || writeOverwrite || copyFile || copyOverwrite, "COMPLETE confirms the required effect even if its success result is unavailable. NO_EFFECT confirms the operation caused no mutation; PARTIAL or UNCERTAIN requires state reconciliation. A missing effect field gives no postcondition."},
		/* C11 */ {write || writeOverwrite, "Use write_file for text; omitting content writes an empty file. Provide the intended content explicitly."},
		/* C12 */ {write, "Use the non-overwrite write operation for a new file; do not replace an existing target unintentionally."},
		/* C13 */ {writeOverwrite, "Set overwrite:true for write_file only when replacing an existing target is intended and authorized."},
		/* C14 */ {mkdir, "Use create_directory to ensure a directory exists; it creates missing parents and created:false can be a successful existing-directory result."},
		/* C15 */ {remove || removeRecursive, "Use delete_path only for the intended child path; the bound root itself cannot be deleted."},
		/* C16 */ {remove, "Use nonrecursive deletion for a file or empty directory."},
		/* C17 */ {removeRecursive, "Set recursive:true only when deleting the directory contents is intended and authorized; deletion remains bounded."},
		/* C18 */ {copyFile || copyOverwrite, "Use copy_path to duplicate a regular file while keeping the source. Supply matching source and target root IDs; directory copy is not supported on this route."},
		/* C19 */ {copyFile, "Use the non-overwrite copy operation for a new destination."},
		/* C20 */ {copyOverwrite, "Set overwrite:true on copy_path only for an intended, authorized target replacement."},
		/* C21 */ {move || moveOverwrite, "Use move_path for a rename or move within the same root and volume. A rejected move is not permission to emulate it with copy and delete."},
		/* C22 */ {move, "Use the non-overwrite move operation when the destination must be absent."},
		/* C23 */ {moveOverwrite, "For move_path, overwrite:true replaces an existing file only with another file; directory replacement is not supported."},
	}
	lines := make([]string, 0, len(clauses))
	for _, clause := range clauses {
		if clause.applies && !slices.Contains(lines, clause.text) {
			lines = append(lines, clause.text)
		}
	}
	text := strings.Join(lines, "\n")
	if len(text) > entry.MaxInstructionBytes || !utf8.ValidString(text) {
		return "", execution.ErrMismatch
	}
	return text, nil
}
