package updates

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"path/filepath"
	"testing"
)

func zipFiles(t *testing.T, names []string, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range names {
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		w.Write(data)
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func fixture(t *testing.T) (*Manager, *[]githubRelease, *map[string][]byte) {
	t.Helper()
	releases := []githubRelease{}
	files := map[string][]byte{}
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data, ok := files[r.URL.Path]; ok {
			w.Write(data)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(releases)
	}))
	t.Cleanup(server.Close)
	m := New(t.TempDir(), map[string]Baseline{})
	m.api = server.URL
	m.client = server.Client()
	return m, &releases, &files
}
func executable(t *testing.T) []byte {
	t.Helper()
	file, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestInstallSurvivesRestartRollbackAndTamperDetection(t *testing.T) {
	m, releases, files := fixture(t)
	exe := executable(t)
	if verifyExecutable(exe) != nil {
		t.Skip("Windows executable test")
	}
	baseline := filepath.Join(t.TempDir(), "xray.exe")
	os.WriteFile(baseline, exe, 0600)
	m.Baselines["xray"] = Baseline{Version: "v1", Files: map[string]string{"xray.exe": baseline}}
	archive := zipFiles(t, []string{"nested/xray.exe"}, exe)
	(*files)["/x.zip"] = archive
	*releases = []githubRelease{{Tag: "v2-preview", Prerelease: true, Assets: []asset{{Name: "Xray-windows-64.zip", URL: m.api + "/x.zip", Size: int64(len(archive)), Digest: "sha256:" + hash(archive)}}}}
	stable := m.Status("xray", true, false)
	if len(stable.Releases) != 0 {
		t.Fatal("prerelease leaked into stable catalog")
	}
	preview := m.Status("xray", true, true)
	if len(preview.Releases) != 1 || !preview.Releases[0].Prerelease {
		t.Fatal("prerelease missing")
	}
	if _, e := m.Install("xray", "v2-preview"); e != nil {
		t.Fatal(e)
	}
	status := m.Status("xray", false, true)
	if status.Installed != "v2-preview" || status.Previous != "v1" {
		t.Fatalf("wrong versions: %+v", status)
	}
	path, e := m.Resolve("xray", "xray.exe", baseline)
	if e != nil || path == baseline {
		t.Fatal("new slot not active")
	}
	reloaded := New(m.Root, m.Baselines)
	if result, e := reloaded.Rollback("xray"); e != nil || result.Version != "v1" {
		t.Fatal("rollback after restart failed", e)
	}
	old, e := reloaded.Resolve("xray", "xray.exe", baseline)
	if e != nil {
		t.Fatal(e)
	}
	os.WriteFile(old, []byte("damaged"), 0600)
	if _, e = reloaded.Resolve("xray", "xray.exe", baseline); e == nil {
		t.Fatal("tampered binary accepted")
	}
	original, _ := os.ReadFile(baseline)
	if !bytes.Equal(original, exe) {
		t.Fatal("bundled baseline modified")
	}
}
func TestBundleUpgradeKeepsNewerSlotsAndManualRollback(t *testing.T) {
	dir := t.TempDir()
	bundled := Baseline{Version: "202611252204", Files: map[string]string{}}
	oldFiles := map[string][]byte{}
	for _, name := range requiredFiles("geo") {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, bytes.Repeat([]byte("bundle "+name), 8), 0600); err != nil {
			t.Fatal(err)
		}
		bundled.Files[name] = file
		oldFiles[name] = bytes.Repeat([]byte("download "+name), 8)
	}
	m := New(t.TempDir(), map[string]Baseline{"geo": bundled})
	old, err := m.store("geo", "202610250000", oldFiles)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.save("geo", state{Current: old}); err != nil {
		t.Fatal(err)
	}

	check := func(installed, previous string, useBundle bool) {
		t.Helper()
		status := m.Status("geo", false, false)
		if status.Installed != installed || status.Previous != previous || status.Error != "" {
			t.Fatalf("unexpected update status: %+v", status)
		}
		path, err := m.Resolve("geo", "geoip.dat", bundled.Files["geoip.dat"])
		if err != nil || (path == bundled.Files["geoip.dat"]) != useBundle {
			t.Fatalf("unexpected active path %q: %v", path, err)
		}
	}

	check(bundled.Version, old.Version, true)
	if _, err := m.Rollback("geo"); err != nil {
		t.Fatal(err)
	}
	m = New(m.Root, m.Baselines)
	check(old.Version, bundled.Version, false)

	newer, err := m.store("geo", "202611260000", oldFiles)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.save("geo", state{Current: newer}); err != nil {
		t.Fatal(err)
	}
	check(newer.Version, "", false)
}

func TestChecksumFailureDoesNotChangeActiveSlot(t *testing.T) {
	m, releases, files := fixture(t)
	data := bytes.Repeat([]byte{1}, 64)
	(*files)["/geoip"] = data
	(*files)["/geosite"] = data
	*releases = []githubRelease{{Tag: "20261017", Assets: []asset{{Name: "geoip.dat", URL: m.api + "/geoip", Digest: "sha256:" + hash(data), Size: int64(len(data))}, {Name: "geosite.dat", URL: m.api + "/geosite", Digest: "sha256:" + hash([]byte("wrong")), Size: int64(len(data))}}}}
	if _, e := m.Install("geo", "20261017"); e == nil {
		t.Fatal("bad digest accepted")
	}
	s, e := m.readState("geo")
	if e != nil || s.Current != nil {
		t.Fatal("partial Geo update became active")
	}
}
func TestArchiveSelectionAndUntrustedDownloads(t *testing.T) {
	data := []byte("test")
	files, e := extract(zipFiles(t, []string{"../../xray.exe"}, data), []string{"xray.exe"})
	if e != nil || !bytes.Equal(files["xray.exe"], data) {
		t.Fatal("basename extraction failed")
	}
	if _, e = extract(zipFiles(t, []string{"xray.exe", "sub/XRAY.EXE"}, data), []string{"xray.exe"}); e == nil {
		t.Fatal("duplicate executable accepted")
	}
	if _, e = extract(zipFiles(t, []string{"other.exe"}, data), []string{"xray.exe"}); e == nil {
		t.Fatal("missing executable accepted")
	}
	m := New(t.TempDir(), nil)
	for _, raw := range []string{"http://github.com/a", "https://evil.example/a", "file:///tmp/a", "https://name:password@github.com/a"} {
		if m.allowed(raw) == nil {
			t.Fatal("unsafe URL accepted")
		}
	}
	if validDigest("sha256:123") || verifyExecutable(data) == nil {
		t.Fatal("invalid content accepted")
	}
}

func TestGeoFirstInstallCanRollBackToNotInstalled(t *testing.T) {
	m, releases, files := fixture(t)
	m.Baselines["geo"] = Baseline{Files: map[string]string{"geoip.dat": filepath.Join(t.TempDir(), "geoip.dat"), "geosite.dat": filepath.Join(t.TempDir(), "geosite.dat")}}
	data := bytes.Repeat([]byte{1}, 64)
	(*files)["/geoip"] = data
	(*files)["/geosite"] = data
	*releases = []githubRelease{{Tag: "20261017", Assets: []asset{{Name: "geoip.dat", URL: m.api + "/geoip", Digest: "sha256:" + hash(data), Size: int64(len(data))}, {Name: "geosite.dat", URL: m.api + "/geosite", Digest: "sha256:" + hash(data), Size: int64(len(data))}}}}
	if _, e := m.Install("geo", "20261017"); e != nil {
		t.Fatal(e)
	}
	if m.Status("geo", false, true).Previous != "Not installed" {
		t.Fatal("missing rollback to absent databases")
	}
	if _, e := m.Rollback("geo"); e != nil {
		t.Fatal(e)
	}
	if m.Status("geo", false, true).Installed != "" {
		t.Fatal("databases still active after rollback")
	}
	file, e := m.Resolve("geo", "geoip.dat", "no-geodata")
	if e != nil || file != "no-geodata" {
		t.Fatal("rollback to baseline failed")
	}
}

func TestApplicationRollbackUsesCachedInstallerOffline(t *testing.T) {
	m, releases, files := fixture(t)
	exe := executable(t)
	if verifyExecutable(exe) != nil {
		t.Skip("Windows executable test")
	}
	baseline := filepath.Join(t.TempDir(), "Uninstall.exe")
	os.WriteFile(baseline, exe, 0600)
	m.Baselines["app"] = Baseline{Version: "1.0.0", Executable: baseline, Files: map[string]string{"Connect-Setup.exe": baseline}}
	(*files)["/setup.exe"] = exe
	*releases = []githubRelease{{Tag: "v2.0.0", Assets: []asset{{Name: "Connect-Setup.exe", URL: m.api + "/setup.exe", Size: int64(len(exe)), Digest: "sha256:" + hash(exe)}}}}
	result, e := m.Install("app", "v2.0.0")
	if e != nil || result.Installer == "" {
		t.Fatal("application staging failed", e)
	}
	if m.Status("app", false, true).Installed != "1.0.0" {
		t.Fatal("staged installer was reported as running application")
	}
	m.Baselines["app"] = Baseline{Version: "2.0.0"}
	reopened := New(m.Root, m.Baselines)
	if reopened.Status("app", false, true).Previous != "1.0.0" {
		t.Fatal("previous installer not recorded")
	}
	// New manager has no test HTTP server configured: rollback must stay local.
	result, e = reopened.Rollback("app")
	if e != nil || result.Installer == "" || result.Version != "1.0.0" {
		t.Fatal("offline app rollback failed", e)
	}
	if reopened.Status("app", false, true).Previous != "1.0.0" {
		t.Fatal("failed or cancelled installer lost offline rollback")
	}
	if retry, e := reopened.Rollback("app"); e != nil || retry.Version != "1.0.0" {
		t.Fatal("cannot retry offline rollback", e)
	}
	saved, e := os.ReadFile(result.Installer)
	if e != nil || !bytes.Equal(saved, exe) {
		t.Fatal("wrong cached installer")
	}
}

func TestPatchedXrayInstallRestartAndRollback(t *testing.T) {
	m, releases, files := fixture(t)
	exe := executable(t)
	if verifyExecutable(exe) != nil {
		t.Skip("Windows executable test")
	}
	baselineBytes, updatedBytes := exe, exe
	updatedVersion := "v26.12.31"
	real := os.Getenv("CONNECT_TEST_XRAY_UPDATE_BIN") != ""
	if real {
		if tag := os.Getenv("CONNECT_TEST_XRAY_UPDATE_VERSION"); tag != "" { updatedVersion = tag }
		var err error
		baselineBytes, err = os.ReadFile(os.Getenv("CONNECT_TEST_XRAY_BASELINE_BIN"))
		if err != nil { t.Fatal(err) }
		updatedBytes, err = os.ReadFile(os.Getenv("CONNECT_TEST_XRAY_UPDATE_BIN"))
		if err != nil { t.Fatal(err) }
	}
	baseline := filepath.Join(t.TempDir(), "xray.exe")
	if err := os.WriteFile(baseline, baselineBytes, 0600); err != nil { t.Fatal(err) }
	m.Baselines["xray"] = Baseline{Version: "v26.11.9", Build: "Connect", Files: map[string]string{"xray.exe": baseline}}
	// A slot from a previous app version cannot override the patched bundle.
	if err := m.save("xray", state{Current: &generation{Version: "v99", Slot: hash([]byte("old raw slot"))}}); err != nil {
		t.Fatal(err)
	}
	archive := zipFiles(t, []string{"xray.exe"}, updatedBytes)
	(*files)["/patched.zip"] = archive
	patched := asset{Name: connectXrayAsset, URL: m.api + "/patched.zip", Size: int64(len(archive)), Digest: "sha256:" + hash(archive)}
	raw := asset{Name: "Xray-windows-64.zip", URL: m.api + "/raw.zip", Size: int64(len(archive)), Digest: "sha256:" + hash(archive)}
	*releases = []githubRelease{
		{Tag: updatedVersion, Assets: []asset{raw}},
		{Tag: "v99", Assets: []asset{patched}}, // wrong tag namespace
		{Tag: "xray-v27.1.1", Prerelease: true, Assets: []asset{patched}},
		{Tag: "xray-" + updatedVersion, Assets: []asset{patched}},
		{Tag: "xray-v26.12.22", Assets: []asset{patched}},
	}
	unchecked := m.Status("xray", false, false)
	if unchecked.Installed != "v26.11.9" || unchecked.Build != "Connect" || len(unchecked.Releases) != 0 || unchecked.Error != "" {
		t.Fatalf("unexpected local status: %+v", unchecked)
	}
	stable := m.Status("xray", true, false)
	if stable.Installed != "v26.11.9" || stable.Previous != "" || stable.Source != "sanderstripa/connect" || stable.Error != "" ||
		len(stable.Releases) != 2 || stable.Releases[0].Version != updatedVersion || stable.Releases[1].Version != "v26.12.22" {
		t.Fatalf("missing compatible stable releases: %+v", stable)
	}
	preview := m.Status("xray", true, true)
	if len(preview.Releases) != 3 || preview.Releases[0].Version != "v27.1.1" {
		t.Fatalf("unexpected preview catalog: %+v", preview.Releases)
	}
	if _, err := m.Install("xray", "v99"); err == nil { t.Fatal("unapproved package accepted") }
	if _, err := m.Install("xray", updatedVersion); err != nil { t.Fatal(err) }
	reloaded := New(m.Root, m.Baselines)
	installed := reloaded.Status("xray", false, false)
	if installed.Installed != updatedVersion || installed.Previous != "v26.11.9" || installed.Build != "Connect" {
		t.Fatalf("updated slot not active: %+v", installed)
	}
	path, err := reloaded.Resolve("xray", "xray.exe", baseline)
	if err != nil || path == baseline { t.Fatalf("updated executable not resolved: %s %v", path, err) }
	if real {
		out, err := exec.Command(path, "version").CombinedOutput()
		if err != nil || !strings.Contains(string(out), strings.TrimPrefix(updatedVersion, "v")) { t.Fatalf("updated Xray launch: %s %v", out, err) }
	}
	if _, err := reloaded.Rollback("xray"); err != nil { t.Fatal(err) }
	restore := reloaded.Status("xray", false, false)
	if restore.Installed != "v26.11.9" || restore.Previous != updatedVersion || restore.Build != "Connect" {
		t.Fatalf("old version not restored: %+v", restore)
	}
	path, err = reloaded.Resolve("xray", "xray.exe", baseline)
	if err != nil { t.Fatal(err) }
	if real {
		out, err := exec.Command(path, "version").CombinedOutput()
		if err != nil || !strings.Contains(string(out), "26.11.9") { t.Fatalf("restored Xray launch: %s %v", out, err) }
	}
	*releases = []githubRelease{{Tag: "v27.1.2", Assets: []asset{raw}}}
	pending := m.Status("xray", true, false)
	if pending.Error == "" || pending.Installed != "v26.11.9" || len(pending.Releases) != 0 {
		t.Fatalf("unpackaged upstream must not be installable: %+v", pending)
	}
}
