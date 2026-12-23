package aruni

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"connect-installer.local/core/products"
)

type runtimeManifest struct {
	Distribution string `json:"distribution"`
	AruniVersion string `json:"aruniVersion"`
	Files        []struct {
		Path string `json:"path"`
		SHA  string `json:"sha256"`
	} `json:"files"`
}

func verifyChromium(raw []byte) error { return verifyRuntime(raw, "") }

func verifyRuntime(raw []byte, stage string) error {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return err
	}
	entries := map[string]*zip.File{}
	for _, f := range zr.File {
		entries[f.Name] = f
	}
	file := entries["chromium-runtime-manifest.json"]
	if file == nil {
		return fmt.Errorf("Chromium runtime manifest missing")
	}
	r, err := file.Open()
	if err != nil {
		return err
	}
	manifest, err := io.ReadAll(io.LimitReader(r, 1<<20))
	r.Close()
	if err != nil {
		return err
	}
	var m runtimeManifest
	if err = json.Unmarshal(manifest, &m); err != nil {
		return err
	}
	if stage != "" {
		staged, e := os.ReadFile(filepath.Join(stage, "chromium-runtime-manifest.json"))
		if e != nil {
			return e
		}
		if !bytes.Equal(manifest, staged) {
			return fmt.Errorf("prepared runtime manifest mismatch")
		}
	}
	cfg := products.Configure("aruni", "", nil)
	if m.Distribution == "" || (cfg.ChromiumDistribution != "" && m.Distribution != cfg.ChromiumDistribution) || m.AruniVersion != products.Version("aruni") || len(m.Files) != len(entries)-1 {
		return fmt.Errorf("unexpected Chromium distribution")
	}
	required := []string{
		executableName, m.Distribution + "/chrome.dll", m.Distribution + "/icudtl.dat",
		m.Distribution + "/resources.pak", "vpn/native-host/AruniVpnHost.exe", "aruni_adblock.dll",
		"aruni_home_speech.dll", "ui/speech/ggml-tiny.bin",
	}
	for _, name := range required {
		found := false
		for _, item := range m.Files {
			if item.Path == name {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("Chromium runtime is missing %s", name)
		}
	}
	for name := range entries {
		if strings.EqualFold(path.Base(name), "libcef.dll") {
			return fmt.Errorf("unexpected library in Chromium payload")
		}
	}
	for _, item := range m.Files {
		var reader io.ReadCloser
		if stage == "" {
			f := entries[item.Path]
			if f == nil {
				return fmt.Errorf("Chromium file missing: %s", item.Path)
			}
			reader, err = f.Open()
		} else {
			reader, err = os.Open(filepath.Join(stage, filepath.FromSlash(item.Path)))
		}
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, err = io.Copy(hash, reader)
		reader.Close()
		if err != nil {
			return err
		}
		if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), item.SHA) {
			return fmt.Errorf("Chromium file hash mismatch: %s", item.Path)
		}
	}
	return nil
}
