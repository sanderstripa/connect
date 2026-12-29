package core

import (
	"reflect"
	"testing"
)

func TestRoutingSyncMergesExistingExclusionsWithoutLoss(t *testing.T) {
	d, _ := syncDomainSet([]string{"desk.example"})
	b, _ := syncDomainSet([]string{"browser.example"})
	first := mergeRoutingSets(d, b, nil, false)
	if !reflect.DeepEqual(first, []string{"browser.example", "desk.example"}) {
		t.Fatalf("first merge: %v", first)
	}
	baseline, _ := syncDomainSet(first)
	d, _ = syncDomainSet([]string{"desk.example", "added.example"})
	b, _ = syncDomainSet([]string{"desk.example", "browser.example", "new.example"})
	if got := mergeRoutingSets(d, b, baseline, true); !reflect.DeepEqual(got, []string{"added.example", "desk.example", "new.example"}) {
		t.Fatalf("merge edits: %v", got)
	}
	if got := mergeRoutingSets(d, nil, baseline, false); !reflect.DeepEqual(got, []string{"added.example", "desk.example"}) {
		t.Fatalf("missing browser list lost exclusions: %v", got)
	}
	if _, err := syncDomainSet([]string{"http://example.com"}); err == nil {
		t.Fatal("invalid routing input accepted")
	}
}
