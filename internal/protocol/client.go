package protocol

import (
	"encoding/json"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

// ValidateInitialize checks the three required fields of a legacy handshake.
func ValidateInitialize(fields map[string]json.RawMessage, limits strictjson.Limits) *Error {
	version, ok := strictjson.String(fields["protocolVersion"])
	if !ok || version == "" || !ValidClientCapabilities(fields["capabilities"], limits, false) ||
		!ValidImplementation(fields["clientInfo"], limits) {
		return InvalidParams()
	}
	return nil
}

// ValidImplementation checks the schema of descriptive client information.
func ValidImplementation(raw json.RawMessage, limits strictjson.Limits) bool {
	info, err := strictjson.Object(raw, limits)
	if err != nil {
		return false
	}
	for _, key := range []string{"name", "version"} {
		if _, ok := strictjson.String(info[key]); !ok {
			return false
		}
	}
	for _, key := range []string{"title", "description", "websiteUrl"} {
		if value, present := info[key]; present {
			if _, ok := strictjson.String(value); !ok {
				return false
			}
		}
	}
	if icons, present := info["icons"]; present {
		return validIcons(icons, limits)
	}
	return true
}

func validIcons(raw json.RawMessage, limits strictjson.Limits) bool {
	var icons []json.RawMessage
	if raw[0] != '[' || json.Unmarshal(raw, &icons) != nil {
		return false
	}
	for _, rawIcon := range icons {
		icon, err := strictjson.Object(rawIcon, limits)
		if err != nil {
			return false
		}
		if _, ok := strictjson.String(icon["src"]); !ok {
			return false
		}
		if value, present := icon["mimeType"]; present {
			if _, ok := strictjson.String(value); !ok {
				return false
			}
		}
		if value, present := icon["theme"]; present {
			theme, _ := strictjson.String(value)
			if theme != "light" && theme != "dark" {
				return false
			}
		}
		if value, present := icon["sizes"]; present {
			var sizes []json.RawMessage
			if value[0] != '[' || json.Unmarshal(value, &sizes) != nil {
				return false
			}
			for _, size := range sizes {
				if _, ok := strictjson.String(size); !ok {
					return false
				}
			}
		}
	}
	return true
}

// ValidClientCapabilities validates defined capability shapes and leaves
// additional capability names available to future revisions and extensions.
func ValidClientCapabilities(raw json.RawMessage, limits strictjson.Limits, stateless bool) bool {
	caps, err := strictjson.Object(raw, limits)
	if err != nil || !optionalObjectMembers(caps, limits, "sampling", "context", "tools") ||
		!optionalObjectMembers(caps, limits, "elicitation", "form", "url") {
		return false
	}
	if raw, present := caps["roots"]; present {
		roots, err := strictjson.Object(raw, limits)
		if err != nil {
			return false
		}
		if raw, present := roots["listChanged"]; present && !stateless {
			if string(raw) != "true" && string(raw) != "false" {
				return false
			}
		}
	}
	if raw, present := caps["experimental"]; present && !validObjectMap(raw, limits, false) {
		return false
	}
	if stateless {
		raw, present := caps["extensions"]
		return !present || validObjectMap(raw, limits, true)
	}
	if raw, present := caps["tasks"]; present {
		tasks, err := strictjson.Object(raw, limits)
		if err != nil || !objectMembers(tasks, "list", "cancel") {
			return false
		}
		if raw, present := tasks["requests"]; present {
			requests, err := strictjson.Object(raw, limits)
			return err == nil && optionalObjectMembers(requests, limits, "sampling", "createMessage") &&
				optionalObjectMembers(requests, limits, "elicitation", "create")
		}
	}
	return true
}

func validObjectMap(raw json.RawMessage, limits strictjson.Limits, extensionIDs bool) bool {
	fields, err := strictjson.Object(raw, limits)
	if err != nil {
		return false
	}
	for name, value := range fields {
		if !IsObject(value) {
			return false
		}
		if extensionIDs && (!strings.Contains(name, "/") || !metadataName.MatchString(name)) {
			return false
		}
	}
	return true
}

func optionalObjectMembers(parent map[string]json.RawMessage, limits strictjson.Limits, key string, names ...string) bool {
	raw, present := parent[key]
	if !present {
		return true
	}
	fields, err := strictjson.Object(raw, limits)
	return err == nil && objectMembers(fields, names...)
}

func objectMembers(fields map[string]json.RawMessage, names ...string) bool {
	for _, name := range names {
		if value, present := fields[name]; present && !IsObject(value) {
			return false
		}
	}
	return true
}
