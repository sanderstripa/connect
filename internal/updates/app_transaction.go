package updates

import "errors"

type AppFileTransaction struct {
	plan      []appReplacement
	access    AppFileAccess
	journal   string
	applied   bool
	committed bool
}

// BeginAppFileTransaction records all original application-owned files
// before replacing anything. installDir and userExtension must have been
// resolved and permission-checked by the platform updater.
func BeginAppFileTransaction(p *AppPackage, installDir, userExtension, journalDir string) (*AppFileTransaction, error) {
	return BeginAppFileTransactionWithAccess(p, installDir, userExtension, journalDir, directAppAccess)
}
func BeginAppFileTransactionWithAccess(p *AppPackage, installDir, userExtension, journalDir string, access AppFileAccess) (*AppFileTransaction, error) {
	if access == nil {
		return nil, errors.New("missing file access policy")
	}
	plan, err := planAppReplacementWithAccess(p, installDir, userExtension, access)
	if err != nil {
		return nil, err
	}
	if err = createAppJournal(journalDir, plan); err != nil {
		return nil, err
	}
	return &AppFileTransaction{plan: plan, journal: journalDir, access: access}, nil
}

func (t *AppFileTransaction) Apply() error {
	if t == nil || t.applied || t.committed {
		return errors.New("invalid application replacement state")
	}
	if err := applyAppReplacementWithAccess(t.plan, writeAtomic, t.access); err != nil {
		return err
	}
	t.applied = true
	return nil
}

// Commit is deliberately separate from Apply: launch and Chrome
// acknowledgement have to be verified before committing the new files.
func (t *AppFileTransaction) Commit() error {
	if t == nil || !t.applied || t.committed {
		return errors.New("application replacement has not been applied")
	}
	if err := markAppJournalCommitted(t.journal); err != nil {
		return err
	}
	t.committed = true
	return nil
}
func (t *AppFileTransaction) Rollback() error {
	if t == nil || t.committed {
		return errors.New("application replacement already committed")
	}
	allowed := map[string]bool{}
	for _, entry := range t.plan {
		allowed[entry.target] = true
	}
	if err := recoverAppJournalWithAccess(t.journal, allowed, t.access); err != nil {
		return err
	}
	t.applied = false
	return nil
}
