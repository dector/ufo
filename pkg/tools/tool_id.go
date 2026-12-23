package tools

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// ToolID identifies a tool implementation independently of its model-facing name.
// A selection requires the same major version and at least the given minor version.
type ToolID struct {
	Namespace string
	Name      string
	Variant   string // Optional.
	Major     uint32 // Starts at 1.
	Minor     uint32 // Starts at 0.
}

// String returns the canonical ID, such as ufo:read+host/v1.0.
func (id ToolID) String() string {
	name := id.Namespace + ":" + id.Name
	if id.Variant != "" {
		name += "+" + id.Variant
	}
	return fmt.Sprintf("%s/v%d.%d", name, id.Major, id.Minor)
}

// MarshalText encodes the ID as a versioned string, including in JSON.
func (id ToolID) MarshalText() ([]byte, error) {
	if !id.valid() {
		return nil, fmt.Errorf("invalid tool ID %q", id.String())
	}
	return []byte(id.String()), nil
}

// UnmarshalText accepts canonical IDs and treats legacy unversioned IDs as v1.0.
func (id *ToolID) UnmarshalText(text []byte) error {
	name, version, versioned := strings.Cut(string(text), "/")
	namespace, tool, hasNamespace := strings.Cut(name, ":")
	tool, variant, hasVariant := strings.Cut(tool, "+")
	parsed := ToolID{Namespace: namespace, Name: tool, Variant: variant, Major: 1}
	if !hasNamespace || (hasVariant && variant == "") || !parsed.valid() {
		return fmt.Errorf("invalid tool ID %q", text)
	}
	if versioned {
		major, minor, hasMinor := strings.Cut(strings.TrimPrefix(version, "v"), ".")
		majorNum, majorErr := strconv.ParseUint(major, 10, 32)
		minorNum, minorErr := strconv.ParseUint(minor, 10, 32)
		if !strings.HasPrefix(version, "v") || !hasMinor || majorErr != nil || minorErr != nil || majorNum == 0 {
			return fmt.Errorf("invalid tool ID version in %q", text)
		}
		parsed.Major, parsed.Minor = uint32(majorNum), uint32(minorNum)
	}
	*id = parsed
	return nil
}

func (id ToolID) valid() bool {
	return id.Major != 0 && validIDPart(id.Namespace) && validIDPart(id.Name) &&
		(id.Variant == "" || validIDPart(id.Variant))
}

func validIDPart(part string) bool {
	return part != "" && strings.IndexFunc(part, func(r rune) bool {
		return r == ':' || r == '+' || r == '/' || unicode.IsSpace(r) || unicode.IsControl(r)
	}) == -1
}
