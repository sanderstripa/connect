package core

import (
	"testing"
)


func TestShellQuote(t *testing.T) {
	tests := map[string]string{
		"":             "''",
		"plain-value":  "plain-value",
		"two words":    "'two words'",
		"single'quote": `'single'"'"'quote'`,
	}
	for input, want := range tests {
		if got := shellQuote(input); got != want {
			t.Fatalf("shellQuote(%q) = %q, want %q", input, got, want)
		}
	}
}
