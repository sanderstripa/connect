package aruni

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"connect-installer.local/core/products"
)

func zipPayload(t *testing.T, files map[string]string, mutate func(*runtimeManifest)) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	manifest := runtimeManifest{Distribution: products.Configure("aruni", "", nil).ChromiumDistribution, AruniVersion: products.Version("aruni")}
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(data))
		manifest.Files = append(manifest.Files, struct {
			Path string `json:"path"`
			SHA  string `json:"sha256"`
		}{Path: name, SHA: hex.EncodeToString(sum[:])})
	}
	if mutate != nil {
		mutate(&manifest)
	}
	raw, _ := json.Marshal(manifest)
	w, err := zw.Create("chromium-runtime-manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func completeRuntime() map[string]string {
	dist := products.Configure("aruni", "", nil).ChromiumDistribution
	return map[string]string{
		"Aruni.exe":                        "exe",
		dist + "/chrome.dll":               "dll",
		dist + "/icudtl.dat":               "icu",
		dist + "/resources.pak":            "pak",
		"vpn/native-host/AruniVpnHost.exe": "vpn",
		"aruni_adblock.dll":                "adblock",
		"aruni_home_speech.dll":            "speech",
		"ui/speech/ggml-tiny.bin":          "model",
	}
}

func TestVerifyChromiumAcceptsHashedPayload(t *testing.T) {
	if err := verifyChromium(zipPayload(t, completeRuntime(), nil)); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyChromiumRejectsHashMismatch(t *testing.T) {
	raw := zipPayload(t, completeRuntime(), func(m *runtimeManifest) {
		m.Files[0].SHA = "00"
	})
	if err := verifyChromium(raw); err == nil {
		t.Fatal("accepted a hash mismatch")
	}
}

func TestVerifyChromiumRejectsMissingRuntimeFile(t *testing.T) {
	files := completeRuntime()
	delete(files, "Aruni.exe")
	if err := verifyChromium(zipPayload(t, files, nil)); err == nil {
		t.Fatal("accepted a payload without Aruni.exe")
	}
}

func TestVerifyChromiumRejectsCEFLibrary(t *testing.T) {
	files := completeRuntime()
	files["libcef.dll"] = "cef"
	if err := verifyChromium(zipPayload(t, files, nil)); err == nil {
		t.Fatal("accepted libcef.dll")
	}
}
