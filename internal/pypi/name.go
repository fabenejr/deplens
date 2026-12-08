package pypi

import (
	"regexp"
	"strings"
)

var (
	nameRE     = regexp.MustCompile(`(?i)^[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?$`)
	separators = regexp.MustCompile(`[-_.]+`)
)

// ValidName reports whether name is a package name. Such a name never starts
// with "-", so a command line cannot read it as a flag.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Normalize returns the form PyPI compares names in: "Typing_Extensions" and
// "typing.extensions" are both "typing-extensions".
func Normalize(name string) string {
	return separators.ReplaceAllString(strings.ToLower(name), "-")
}
