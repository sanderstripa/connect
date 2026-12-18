package updates

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Durable file-replacement recovery. The updater must create this journal
// under an exclusive, ACL-protected staging root before applying any swap.
type appJournalEntry struct {
	Target  string `json:"target"`
	Backup  string `json:"backup,omitempty"`
	OldHash string `json:"oldHash,omitempty"`
	NewHash string `json:"newHash"`
	Existed bool   `json:"existed"`
}
type appJournal struct {
	Entries   []appJournalEntry `json:"entries"`
	Committed bool              `json:"committed"`
}

func createAppJournal(dir string, plan []appReplacement) error {
	if !filepath.IsAbs(dir) || len(plan) == 0 {
		return errors.New("invalid application journal")
	}
	// Do not overwrite an existing recovery record.
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	ready := false
	defer func() {
		if !ready {
			_ = os.RemoveAll(dir)
		}
	}()
	j := appJournal{}
	for i, e := range plan {
		row := appJournalEntry{Target: e.target, NewHash: hash(e.newData), Existed: e.existed}
		if e.existed {
			row.Backup = fmt.Sprintf("backup-%03d", i)
			row.OldHash = hash(e.oldData)
			if err := writeAtomic(filepath.Join(dir, row.Backup), e.oldData); err != nil {
				return err
			}
		}
		j.Entries = append(j.Entries, row)
	}
	if err := saveAppJournal(dir, j); err != nil {
		return err
	}
	ready = true
	return nil
}

func saveAppJournal(dir string, j appJournal) error {
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, "journal.json"), data)
}

func loadAppJournal(dir string) (appJournal, error) {
	var j appJournal
	data, err := os.ReadFile(filepath.Join(dir, "journal.json"))
	if err != nil {
		return j, err
	}
	if err = json.Unmarshal(data, &j); err != nil {
		return j, err
	}
	if len(j.Entries) == 0 || len(j.Entries) > 100 {
		return j, errors.New("invalid recovery record")
	}
	return j, nil
}

// markAppJournalCommitted is called only after every replacement and
// external version/registry verification succeeds. The record is retained
// until the caller can clean it up safely.
func markAppJournalCommitted(dir string) error {
	j, err := loadAppJournal(dir)
	if err != nil {
		return err
	}
	j.Committed = true
	return saveAppJournal(dir, j)
}

// recoverAppJournal restores interrupted swaps using a caller-supplied
// allowlist of exact application-owned targets. It never writes to a path
// solely because a journal says so. A changed file is not overwritten.
func recoverAppJournal(dir string, allowed map[string]bool) error {
	return recoverAppJournalWithAccess(dir, allowed, directAppAccess)
}
func recoverAppJournalWithAccess(dir string, allowed map[string]bool, access AppFileAccess) error {
	j, err := loadAppJournal(dir)
	if err != nil {
		return err
	}
	if j.Committed {
		return nil
	}
	type restore struct {
		entry  appJournalEntry
		data   []byte
		needed bool
	}
	validated := make([]restore, 0, len(j.Entries))
	seen := map[string]bool{}
	for i, e := range j.Entries {
		if !filepath.IsAbs(e.Target) || filepath.Clean(e.Target) != e.Target || !allowed[e.Target] || seen[e.Target] {
			return errors.New("unexpected application recovery target")
		}
		seen[e.Target] = true
		if err := access(e.Target, func() error { return checkReplacementPath(e.Target) }); err != nil {
			return err
		}
		item := restore{entry: e}
		if e.Existed {
			if e.Backup != fmt.Sprintf("backup-%03d", i) {
				return errors.New("invalid application recovery backup")
			}
			backup := filepath.Join(dir, e.Backup)
			if err := checkReplacementPath(backup); err != nil {
				return err
			}
			data, err := os.ReadFile(backup)
			if err != nil || hash(data) != e.OldHash {
				return errors.New("application recovery backup corrupted")
			}
			item.data = data
		} else if e.Backup != "" || e.OldHash != "" {
			return errors.New("invalid application recovery entry")
		}
		if err := access(e.Target, func() error {
			current, err := os.ReadFile(e.Target)
			if os.IsNotExist(err) && !e.Existed {
				// Was never created or already rolled back.
			} else if err == nil && e.Existed && hash(current) == e.OldHash {
				// Already original.
			} else if err == nil && hash(current) == e.NewHash {
				item.needed = true
			} else {
				return fmt.Errorf("application recovery conflict: %s", e.Target)
			}
			return nil
		}); err != nil {
			return err
		}
		validated = append(validated, item)
	}
	// Validate every backup and target before the first restoration.
	for i := len(validated) - 1; i >= 0; i-- {
		item := validated[i]
		if !item.needed {
			continue
		}
		err = access(item.entry.Target, func() error {
			if item.entry.Existed {
				return writeAtomic(item.entry.Target, item.data)
			}
			return os.Remove(item.entry.Target)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// AppJournalCommitted is used by the platform to select only the previous
// package of a completed, verified update, not an interrupted transaction.
func AppJournalCommitted(dir string) (bool, error) {
	j, err := loadAppJournal(dir)
	return j.Committed, err
}
