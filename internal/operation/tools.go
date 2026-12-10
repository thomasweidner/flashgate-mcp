package operation

const (
	ListDirectory   ID = "filesystem.list"
	ReadFile        ID = "filesystem.read"
	GetPathInfo     ID = "filesystem.stat"
	WriteFile       ID = "filesystem.write"
	CreateDirectory ID = "filesystem.mkdir"
	DeletePath      ID = "filesystem.delete"
	CopyPath        ID = "filesystem.copy"
	MovePath        ID = "filesystem.move"
	ListRoots       ID = "roots.list"
	GetRootInfo     ID = "roots.info"

	OverwriteVariant VariantID = "overwrite"
	RecursiveVariant VariantID = "recursive"

	ListDirectoryTool   = "list_directory"
	ReadFileTool        = "read_file"
	GetPathInfoTool     = "get_path_info"
	WriteFileTool       = "write_file"
	CreateDirectoryTool = "create_directory"
	DeletePathTool      = "delete_path"
	CopyPathTool        = "copy_path"
	MovePathTool        = "move_path"
	ListRootsTool       = "list_roots"
	GetRootInfoTool     = "get_root_info"
)

// FilesystemTools is the operation inventory from which the filesystem domain
// binds its typed dispatch and the policy derives public selectors.
func FilesystemTools() []Tool {
	return []Tool{
		declaredTool(ListDirectoryTool, ListDirectory),
		declaredTool(ReadFileTool, ReadFile),
		declaredTool(GetPathInfoTool, GetPathInfo),
		declaredTool(WriteFileTool, WriteFile, OverwriteVariant),
		declaredTool(CreateDirectoryTool, CreateDirectory),
		declaredTool(DeletePathTool, DeletePath, RecursiveVariant),
		declaredTool(CopyPathTool, CopyPath, OverwriteVariant),
		declaredTool(MovePathTool, MovePath, OverwriteVariant),
	}
}

func RootDiscoveryTools() []Tool {
	return []Tool{
		declaredTool(ListRootsTool, ListRoots),
		declaredTool(GetRootInfoTool, GetRootInfo),
	}
}

func PublicTools() []Tool { return append(FilesystemTools(), RootDiscoveryTools()...) }

func declaredTool(name string, id ID, kinds ...VariantID) Tool {
	variants := []Variant{{ID: DefaultVariant}}
	for _, kind := range kinds {
		variants = append(variants, Variant{ID: kind, Kinds: []string{string(kind)}})
	}
	return Tool{Name: name, Operation: id, Variants: variants}
}
