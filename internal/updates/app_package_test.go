package updates

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func chromeArchive(t *testing.T, version, additional string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../extension/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["version"] = version
	raw, _ = json.Marshal(manifest)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range []string{"manifest.json", "background.js", "popup.html", "popup.js", "style.css"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		data := []byte("fixture")
		if name == "manifest.json" {
			data = raw
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if additional != "" {
		w, err := z.Create(additional)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("unexpected"))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestChromePackageRequiresMatchingVersionAndIdentity(t *testing.T) {
	valid := chromeArchive(t, "1.5.3", "")
	if _, err := verifiedChromePackage("1.5.3", valid); err != nil {
		t.Fatal(err)
	}
	if _, err := verifiedChromePackage("1.5.4", valid); err == nil {
		t.Fatal("mismatched version accepted")
	}
	for _, name := range []string{"../outside", "assets/../outside", "assets/CON", "assets/file.png:stream", "Manifest.JSON", "assets/unknown.js"} {
		t.Run(name, func(t *testing.T) {
			if _, err := verifiedChromePackage("1.5.3", chromeArchive(t, "1.5.3", name)); err == nil {
				t.Fatal("unsafe or unexpected entry accepted")
			}
		})
	}
}

func TestAppPackageAssetsMustComeFromSameVersion(t *testing.T) {
	a := asset{Digest: "sha256:" + hash([]byte("fixture")), Size: 7}
	p, e, c := a, a, a
	p.Name = "Connect-1.5.3-Release-x64.zip"
	e.Name = "Connect-1.5.3-Release-x64.exe"
	c.Name = "Connect-Chrome.zip"
	r := Release{Version: "v1.5.3", Assets: []asset{p, e, c}}
	assets, version, err := appPackageAssets(r)
	if err != nil || len(assets) != 3 || version != "1.5.3" {
		t.Fatal(assets, version, err)
	}
	r.Version = "v1.5.4"
	if _, _, err := appPackageAssets(r); err == nil {
		t.Fatal("mismatched release assets accepted")
	}
	r.Version = "v1.5.3"
	r.Assets = r.Assets[:2]
	if _, _, err := appPackageAssets(r); err == nil {
		t.Fatal("missing extension accepted")
	}
}

func TestAppStageNeverReplacesCurrentFiles(t *testing.T) {
	root := t.TempDir()
	current := filepath.Join(root, "Connect.exe")
	if err := os.WriteFile(current, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	p := &AppPackage{Version: "1.5.3", Files: map[string][]byte{"Connect.exe": []byte("new"), "ChromeExtension/manifest.json": []byte("new extension")}}
	dir, err := p.Stage(root)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(current)
	newData, _ := os.ReadFile(filepath.Join(dir, "Connect.exe"))
	if string(before) != "existing" || string(newData) != "new" {
		t.Fatal("staging altered live installation")
	}
}

func TestPrepareAppPackageRejectsBadDigestBeforeStaging(t *testing.T) {
	m, releases, files := fixture(t)
	payload := []byte("fixture bytes")
	(*files)["/portable"] = payload
	(*files)["/chrome"] = payload
	(*files)["/setup"] = payload
	*releases = []githubRelease{{Tag: "v1.5.3", Assets: []asset{
		{Name: "Connect-1.5.3-Release-x64.zip", URL: m.api + "/portable", Size: int64(len(payload)), Digest: "sha256:" + hash(payload)},
		{Name: "Connect-Chrome.zip", URL: m.api + "/chrome", Size: int64(len(payload)), Digest: "sha256:" + hash([]byte("other"))},
		{Name: "Connect-1.5.3-Release-x64.exe", URL: m.api + "/setup", Size: int64(len(payload)), Digest: "sha256:" + hash(payload)},
	}}}
	var last int64
	_, err := m.PrepareAppPackage(t.Context(), "v1.5.3", func(done, total int64) {
		if done < last || done > total || total != 3*int64(len(payload)) {
			t.Errorf("progress %d/%d after %d", done, total, last)
		}
		last = done
	})
	if err == nil {
		t.Fatal("tampered package accepted")
	}
	if last == 0 {
		t.Fatal("download progress absent")
	}
	if entries, err := os.ReadDir(m.Root); err != nil || len(entries) != 0 {
		t.Fatal("failed download wrote files", err)
	}
}

func TestLoadAppStageRechecksFilesBeforeRestart(t *testing.T) {
	exe := executable(t)
	if verifyExecutable(exe) != nil {
		t.Skip("requires Windows PE fixture")
	}
	chrome, err := verifiedChromePackage("1.5.3", chromeArchive(t, "1.5.3", ""))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"Connect.exe": exe, "Uninstall.exe": append(append([]byte{}, exe...), []byte("fixture")...)}
	for name, data := range chrome {
		files["ChromeExtension/"+name] = data
	}
	p := &AppPackage{Version: "1.5.3", Files: files}
	dir, err := p.Stage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadAppStage(dir)
	if err != nil || got.Version != p.Version || len(got.Files) != len(p.Files) {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "ChromeExtension", "background.js"), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadAppStage(dir); err == nil {
		t.Fatal("tampered stage accepted")
	}
}
