package rootdiscovery

import (
	"github.com/thomasweidner/flashgate-mcp/internal/config"
	"github.com/thomasweidner/flashgate-mcp/internal/resource"
)

type Group string

const (
	Limits          Group = "limits"
	FileTypePolicy  Group = "file_types"
	LinkPolicyGroup Group = "link_policy"
)

var groups = [...]struct {
	group  Group
	fields config.RootDisclosure
}{
	{Limits, config.RootLimitFields},
	{FileTypePolicy, config.RootFileTypes},
	{LinkPolicyGroup, config.RootFollowSymlinks},
}

func Groups() []Group {
	names := make([]Group, 0, len(groups))
	for _, spec := range groups {
		names = append(names, spec.group)
	}
	return names
}

func ValidGroups(fields []Group) bool {
	if len(fields) > len(groups) {
		return false
	}
	var selected config.RootDisclosure
	for _, field := range fields {
		var found config.RootDisclosure
		for _, spec := range groups {
			if spec.group == field {
				found = spec.fields
				break
			}
		}
		if found == 0 || selected&found != 0 {
			return false
		}
		selected |= found
	}
	return true
}

var limitFields = [...]struct {
	name string
	mask config.RootDisclosure
}{
	{"max_file_size", config.RootMaxFileSize},
	{"max_write_size", config.RootMaxWriteSize},
	{"max_scan_size", config.RootMaxScanSize},
	{"max_result_size", config.RootMaxResultSize},
	{"max_list_entries", config.RootMaxListEntries},
	{"max_delete_entries", config.RootMaxDeleteEntries},
}

func LimitNames() []string {
	names := make([]string, 0, len(limitFields))
	for _, field := range limitFields {
		names = append(names, field.name)
	}
	return names
}

func projectLimits(mask config.RootDisclosure, limits resource.Limits, list, deleteEntries int) map[string]int64 {
	values := [...]int64{limits.File, limits.Write, limits.Scan, limits.Result, int64(list), int64(deleteEntries)}
	result := make(map[string]int64, len(limitFields))
	for i, field := range limitFields {
		if mask&field.mask != 0 {
			result[field.name] = values[i]
		}
	}
	return result
}
