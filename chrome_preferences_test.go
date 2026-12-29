package main

import "testing"

func TestChromePreferencesContainsConnect(t *testing.T) {
	for _, tc := range []struct{ raw string; want bool }{
		{`{"extensions":{"settings":{"gmhibjohmhkchkongeibochdfidjiiic":{"state":1}}}}`, true},
		{`{"extensions":{"settings":{"other":{"state":1}}}}`, false},
		{`{"extensions":{"settings":{"gmhibjohmhkchkongeibochdfidjiiic":null}}}`, false},
		{`broken`, false},
	} {
		if got := chromePreferencesContainsConnect([]byte(tc.raw)); got != tc.want {
			t.Fatalf("%s: got %v, want %v",tc.raw,got,tc.want)
		}
	}
}
