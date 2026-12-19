package updates

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type appStageManifest struct {
	Version string            `json:"version"`
	Hashes  map[string]string `json:"hashes"`
}

// LoadAppStage rechecks every staged digest and package invariant in the
// separate restart process. Its caller must first ensure the stage was
// created in a directory that unprivileged processes cannot modify.
func LoadAppStage(dir string) (*AppPackage, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("invalid staged package directory")
	}
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil, err
	}
	var m appStageManifest
	if err = json.Unmarshal(data, &m); err != nil || !appVersionPattern.MatchString(m.Version) || len(m.Hashes) < 7 || len(m.Hashes) > 100 {
		return nil, errors.New("invalid staged package manifest")
	}
	p := &AppPackage{Version: m.Version, Files: map[string][]byte{}}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for name, digest := range m.Hashes {
		if name != "Connect.exe" && name != "Uninstall.exe" {
			if !strings.HasPrefix(name, "ChromeExtension/") {
				return nil, errors.New("unexpected staged file")
			}
			relative := strings.TrimPrefix(name, "ChromeExtension/")
			switch relative {
			case "manifest.json", "background.js", "popup.html", "popup.js", "style.css", "README.txt":
			default:
				if !extensionAssetPattern.MatchString(relative) {
					return nil, errors.New("unexpected staged extension file")
				}
			}
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err = checkReplacementPath(path); err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		limit := int64(250 << 20)
		if strings.HasPrefix(name, "ChromeExtension/") {
			limit = 8 << 20
		}
		if err != nil || info.Size() <= 0 || info.Size() > limit {
			return nil, fmt.Errorf("invalid staged file: %s", name)
		}
		contents, err := os.ReadFile(path)
		if err != nil || hash(contents) != digest {
			return nil, fmt.Errorf("staged file checksum mismatch: %s", name)
		}
		p.Files[name] = contents
		if strings.HasPrefix(name, "ChromeExtension/") {
			entry, err := writer.Create(strings.TrimPrefix(name, "ChromeExtension/"))
			if err != nil {
				return nil, err
			}
			if _, err = entry.Write(contents); err != nil {
				return nil, err
			}
		}
	}
	if err = writer.Close(); err != nil {
		return nil, err
	}
	if err = verifyExecutable(p.Files["Connect.exe"]); err != nil {
		return nil, err
	}
	if err = verifyExecutable(p.Files["Uninstall.exe"]); err != nil {
		return nil, err
	}
	if !bytes.Contains(p.Files["Uninstall.exe"], p.Files["Connect.exe"]) {
		return nil, errors.New("stage installer and app do not match")
	}
	if _, err = verifiedChromePackage(strings.TrimPrefix(p.Version, "v"), archive.Bytes()); err != nil {
		return nil, err
	}
	return p, nil
}
