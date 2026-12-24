// Package parser demonstrates reading several declarations.
package parser

import "strings"

func Words(s string) []string {
	return strings.Fields(s)
}

// First returns the first word, or an empty string.
func First(s string) string {
	words := Words(s)
	if len(words) == 0 {
		return ""
	}
	return words[0]
}
