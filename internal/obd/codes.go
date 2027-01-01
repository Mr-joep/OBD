package obd

import (
	"strconv"
	"strings"
)

// FailureText explains the last part of a code such as C0035-13, or returns "".
// What the code itself means comes from the website.
func FailureText(code string) string {
	_, part, _ := strings.Cut(code, "-")
	kind, err := strconv.ParseUint(part, 16, 8)
	if err != nil {
		return ""
	}
	return failures[byte(kind)]
}
