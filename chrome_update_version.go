package main

import (
	"strconv"
	"strings"
)

// Connect releases use the three-component version supported by Chrome.
func validExtensionVersion(version string) bool {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		n, err := strconv.ParseUint(part, 10, 16)
		if err != nil || strconv.FormatUint(n, 10) != part {
			return false
		}
	}
	return true
}
