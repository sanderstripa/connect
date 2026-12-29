package updates

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func replacementFixture(t *testing.T) (*AppPackage, string, string) {
	t.Helper()
	root := t.TempDir()
	install := filepath.Join(root, "Install")
	user := filepath.Join(root, "Data", "ChromeExtension")
	files := map[string][]byte{"Connect.exe": []byte("new app"), "Uninstall.exe": []byte("new uninstall")}
	for _, name := range []string{"manifest.json", "background.js", "popup.html", "popup.js", "style.css", "assets/icon-64.png"} {
		files["ChromeExtension/"+name] = []byte("new " + name)
	}
	for _, dir := range []string{install, filepath.Join(install, "ChromeExtension"), user} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Connect.exe", "Uninstall.exe", "preferences.json"} {
		if err := os.WriteFile(filepath.Join(install, name), []byte("old "+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{filepath.Join(install, "ChromeExtension"), user} {
		for _, name := range []string{"manifest.json", "background.js", "popup.html", "popup.js", "style.css", "settings.json"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("old "+name), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return &AppPackage{Version: "1.5.3", Files: files}, install, user
}

func assertFileContent(t *testing.T, name, want string) {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil || string(got) != want {
		t.Fatalf("%s: %q, %v; want %q", name, got, err, want)
	}
}

func TestApplicationReplacementPreservesSettingsAndBothExtensionLocations(t *testing.T) {
	p, install, user := replacementFixture(t)
	plan, err := planAppReplacement(p, install, user)
	if err != nil {
		t.Fatal(err)
	}
	if err = applyAppReplacement(plan, writeAtomic); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(install, "Connect.exe"), "new app")
	assertFileContent(t, filepath.Join(install, "Uninstall.exe"), "new uninstall")
	assertFileContent(t, filepath.Join(install, "preferences.json"), "old preferences.json")
	for _, dir := range []string{filepath.Join(install, "ChromeExtension"), user} {
		assertFileContent(t, filepath.Join(dir, "manifest.json"), "new manifest.json")
		assertFileContent(t, filepath.Join(dir, "assets", "icon-64.png"), "new assets/icon-64.png")
		assertFileContent(t, filepath.Join(dir, "settings.json"), "old settings.json")
	}
}
func TestApplicationReplacementRollsBackOnExecutableFailure(t *testing.T) {
	p, install, user := replacementFixture(t)
	plan, err := planAppReplacement(p, install, user)
	if err != nil {
		t.Fatal(err)
	}
	err = applyAppReplacement(plan, func(target string, data []byte) error {
		if filepath.Base(target) == "Connect.exe" {
			return errors.New("locked executable")
		}
		return writeAtomic(target, data)
	})
	if err == nil {
		t.Fatal("expected failure")
	}
	assertFileContent(t, filepath.Join(install, "Connect.exe"), "old Connect.exe")
	assertFileContent(t, filepath.Join(install, "Uninstall.exe"), "old Uninstall.exe")
	for _, dir := range []string{filepath.Join(install, "ChromeExtension"), user} {
		assertFileContent(t, filepath.Join(dir, "manifest.json"), "old manifest.json")
		assertFileContent(t, filepath.Join(dir, "background.js"), "old background.js")
		if _, err := os.Stat(filepath.Join(dir, "assets", "icon-64.png")); !os.IsNotExist(err) {
			t.Fatalf("new file remains: %v", err)
		}
	}
}
func TestApplicationReplacementRejectsConcurrentChange(t *testing.T) {
	p, install, user := replacementFixture(t)
	plan, err := planAppReplacement(p, install, user)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(install, "Connect.exe"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = applyAppReplacement(plan, writeAtomic); err == nil {
		t.Fatal("changed installation accepted")
	}
	assertFileContent(t, filepath.Join(user, "manifest.json"), "old manifest.json")
}
func TestApplicationReplacementRejectsLinkedExtension(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires symbolic link privileges")
	}
	p, install, user := replacementFixture(t)
	if err := os.RemoveAll(user); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(install, "ChromeExtension"), user); err != nil {
		t.Fatal(err)
	}
	if _, err := planAppReplacement(p, install, user); err == nil {
		t.Fatal("linked directory accepted")
	}
}

func TestApplicationJournalRecoversInterruptedReplacement(t *testing.T) {
	p, install, user := replacementFixture(t)
	plan, err := planAppReplacement(p, install, user)
	if err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "journal")
	if err = createAppJournal(journal, plan); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	for _, e := range plan {
		allowed[e.target] = true
	}
	// Simulate process interruption at a partially completed set of swaps.
	for _, e := range plan[:len(plan)-1] {
		if err = writeAtomic(e.target, e.newData); err != nil {
			t.Fatal(err)
		}
	}
	if err = recoverAppJournal(journal, allowed); err != nil {
		t.Fatal(err)
	}
	if err = recoverAppJournal(journal, allowed); err != nil {
		t.Fatal("recovery must be idempotent", err)
	}
	assertFileContent(t, filepath.Join(install, "Connect.exe"), "old Connect.exe")
	assertFileContent(t, filepath.Join(user, "manifest.json"), "old manifest.json")
}
func TestCommittedApplicationJournalDoesNotUndoVerifiedReplacement(t *testing.T) {
	p, install, user := replacementFixture(t)
	plan, err := planAppReplacement(p, install, user)
	if err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "journal")
	if err = createAppJournal(journal, plan); err != nil {
		t.Fatal(err)
	}
	if err = applyAppReplacement(plan, writeAtomic); err != nil {
		t.Fatal(err)
	}
	if err = markAppJournalCommitted(journal); err != nil {
		t.Fatal(err)
	}
	if err = recoverAppJournal(journal, nil); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(install, "Connect.exe"), "new app")
}
func TestApplicationJournalRejectsUnlistedTargetAndChangedContent(t *testing.T) {
	p, install, user := replacementFixture(t)
	plan, err := planAppReplacement(p, install, user)
	if err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(t.TempDir(), "journal")
	if err = createAppJournal(journal, plan); err != nil {
		t.Fatal(err)
	}
	if err = recoverAppJournal(journal, nil); err == nil {
		t.Fatal("unlisted targets accepted")
	}
	allowed := map[string]bool{}
	for _, e := range plan {
		allowed[e.target] = true
	}
	if err = os.WriteFile(filepath.Join(install, "Connect.exe"), []byte("external change"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = recoverAppJournal(journal, allowed); err == nil {
		t.Fatal("changed file silently overwritten")
	}
	assertFileContent(t, filepath.Join(install, "Connect.exe"), "external change")
}

func TestAppFileTransactionRequiresApplyBeforeCommit(t *testing.T) {
	p, install, user := replacementFixture(t)
	tx, err := BeginAppFileTransaction(p, install, user, filepath.Join(t.TempDir(), "journal"))
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err == nil {
		t.Fatal("committed without applying")
	}
	if err = tx.Apply(); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(install, "Connect.exe"), "old Connect.exe")
	if err = tx.Apply(); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err == nil {
		t.Fatal("committed files rolled back")
	}
	assertFileContent(t, filepath.Join(user, "manifest.json"), "new manifest.json")
}

func TestCheckAppReplacementRejectsInaccessibleTargets(t *testing.T) {
	dir := t.TempDir()
	// Invalid package must fail without writing any files to the installed directory.
	p := &AppPackage{Version: "1.6.0", Files: map[string][]byte{"Connect.exe": []byte("test")}}
	if err := CheckAppReplacement(p, dir, "", directAppAccess); err == nil {
		t.Fatal("preflight accepted incomplete package")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("preflight changed install directory")
	}
}
