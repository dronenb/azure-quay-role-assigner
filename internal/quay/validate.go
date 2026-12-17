package quay

import (
	"regexp"
	"strings"
)

// uuidPattern matches a canonical, hyphenated UUID (case-insensitive),
// matching the shape of Microsoft Entra ID Object IDs.
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsEntraGroupID reports whether a Quay team name is shaped like a
// Microsoft Entra ID group Object ID (a canonical, hyphenated UUID). Team
// names that aren't UUID-shaped are ignored by the controller entirely.
func IsEntraGroupID(teamName string) bool {
	return uuidPattern.MatchString(strings.TrimSpace(teamName))
}
