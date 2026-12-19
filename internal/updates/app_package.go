package updates

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// AppPackage is a verified preparation result, not an installed update.
// Applying it requires a separate Windows transaction and a browser version
// acknowledgement. Preparing a package must never change active.json.
type AppPackage struct {
	Version string
	Files   map[string][]byte
}

const connectExtensionID = "gmhibjohmhkchkongeibochdfidjiiic"

var appVersionPattern = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)$`)
var extensionAssetPattern = regexp.MustCompile(`^assets/(Montserrat-OFL\.txt|Montserrat\.ttf|icon(-[0-9]+)?\.png)$`)

func appPackageAssets(release Release) ([]asset, string, error) {
	match := appVersionPattern.FindStringSubmatch(release.Version)
	if match == nil {
		return nil, "", errors.New("invalid application release version")
	}
	version := match[1]
	names := []string{
		"Connect-" + version + "-Release-x64.zip",
		"Connect-Chrome.zip",
		"Connect-" + version + "-Release-x64.exe",
	}
	result := make([]asset, 0, len(names))
	for _, name := range names {
		var selected *asset
		for i := range release.Assets {
			a := &release.Assets[i]
			if a.Name == name {
				if selected != nil {
					return nil, "", fmt.Errorf("duplicate application asset: %s", name)
				}
				selected = a
			}
		}
		if selected == nil || !validDigest(selected.Digest) || selected.Size <= 0 || selected.Size > 250<<20 {
			return nil, "", fmt.Errorf("missing verified application asset: %s", name)
		}
		result = append(result, *selected)
	}
	return result, version, nil
}

// PrepareAppPackage downloads three assets from one release: the portable
// executable, the matching extension and the replacement uninstaller. Each
// asset is independently verified using the GitHub release SHA-256 digest.
// No existing files, user configuration or update selections are changed.
func (m *Manager) PrepareAppPackage(ctx context.Context, requested string, progress func(downloaded, total int64)) (*AppPackage, error) {
	catalog, err := m.catalog(ctx, "app", true)
	if err != nil {
		return nil, err
	}
	var release *Release
	for i := range catalog {
		if catalog[i].Version == requested {
			release = &catalog[i]
			break
		}
	}
	if release == nil {
		return nil, errors.New("application release no longer available")
	}
	assets, version, err := appPackageAssets(*release)
	if err != nil {
		return nil, err
	}
	var total, completed int64
	for _, a := range assets {
		total += a.Size
	}
	raw := make([][]byte, len(assets))
	for i, a := range assets {
		data, err := m.getWithProgress(ctx, a.URL, a.Size, func(n int64) {
			if progress != nil {
				progress(completed+n, total)
			}
		})
		if err != nil {
			return nil, err
		}
		if int64(len(data)) != a.Size || hash(data) != strings.TrimPrefix(a.Digest, "sha256:") {
			return nil, errors.New("download checksum mismatch")
		}
		raw[i] = data
		completed += a.Size
	}
	return checkedAppPackage(version, raw[0], raw[1], raw[2])
}

func checkedAppPackage(version string, portable, extension, installer []byte) (*AppPackage, error) {
	contents, err := extract(portable, []string{"Connect.exe"})
	if err != nil {
		return nil, err
	}
	if err = verifyExecutable(contents["Connect.exe"]); err != nil {
		return nil, err
	}
	if err = verifyExecutable(installer); err != nil {
		return nil, err
	}
	// The existing installer embeds the exact application bytes; use the
	// same invariant as baseline() to reject mismatched release artifacts.
	if !bytes.Contains(installer, contents["Connect.exe"]) {
		return nil, errors.New("installer and portable application do not match")
	}
	chrome, err := verifiedChromePackage(version, extension)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"Connect.exe": contents["Connect.exe"], "Uninstall.exe": installer}
	for name, data := range chrome {
		files["ChromeExtension/"+name] = data
	}
	return &AppPackage{Version: version, Files: files}, nil
}

func verifiedChromePackage(version string, data []byte) (map[string][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte)
	seen := make(map[string]bool)
	var total uint64
	for _, entry := range z.File {
		name := entry.Name
		if strings.ContainsAny(name, "\\:") || strings.HasPrefix(name, "/") ||
			path.Clean(strings.TrimSuffix(name, "/")) != strings.TrimSuffix(name, "/") ||
			name == ".." || strings.HasPrefix(name, "../") {
			return nil, errors.New("unsafe Chrome extension archive path")
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() {
			return nil, errors.New("invalid Chrome extension archive entry")
		}
		if seen[strings.ToLower(name)] {
			return nil, errors.New("duplicate Chrome extension archive entry")
		}
		seen[strings.ToLower(name)] = true
		if _, ok := map[string]bool{"manifest.json": true, "background.js": true, "popup.html": true, "popup.js": true, "style.css": true, "README.txt": true}[name]; !ok &&
			!extensionAssetPattern.MatchString(name) {
			return nil, fmt.Errorf("unexpected Chrome extension entry: %s", name)
		}
		if entry.UncompressedSize64 > 8<<20 || total+entry.UncompressedSize64 > 16<<20 {
			return nil, errors.New("Chrome extension archive exceeds size limit")
		}
		stream, err := entry.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(stream, 8<<20+1))
		stream.Close()
		if err != nil || len(b) > 8<<20 || uint64(len(b)) != entry.UncompressedSize64 {
			return nil, errors.New("invalid Chrome extension archive size")
		}
		out[name] = b
		total += uint64(len(b))
	}
	for _, required := range []string{"manifest.json", "background.js", "popup.html", "popup.js", "style.css"} {
		if len(out[required]) == 0 {
			return nil, fmt.Errorf("missing Chrome extension entry: %s", required)
		}
	}
	var manifest struct {
		Version         string `json:"version"`
		Key             string `json:"key"`
		ManifestVersion int    `json:"manifest_version"`
	}
	if err := json.Unmarshal(out["manifest.json"], &manifest); err != nil ||
		manifest.Version != version || manifest.ManifestVersion != 3 {
		return nil, errors.New("application and Chrome extension versions do not match")
	}
	key, err := base64.StdEncoding.DecodeString(manifest.Key)
	if err != nil || len(key) == 0 {
		return nil, errors.New("invalid Chrome extension identity")
	}
	sum := sha256.Sum256(key)
	id := make([]byte, 32)
	for i, b := range sum[:16] {
		id[i*2] = 'a' + b>>4
		id[i*2+1] = 'a' + b&15
	}
	if string(id) != connectExtensionID {
		return nil, errors.New("incorrect Chrome extension identity")
	}
	return out, nil
}

// Stage writes a prepared package to a new directory without replacing any
// installed file. A caller must still implement Windows apply/rollback and
// obtain an acknowledgement from Chrome before reporting a successful update.
func (p *AppPackage) Stage(root string) (string, error) {
	if p == nil || !filepath.IsAbs(root) || appVersionPattern.FindStringSubmatch(p.Version) == nil {
		return "", errors.New("invalid application staging target")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, "connect-update-")
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	for name, data := range p.Files {
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if rel, err := filepath.Rel(dir, dst); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", errors.New("invalid staged path")
		}
		if err := writeAtomic(dst, data); err != nil {
			return "", err
		}
	}
	manifest := appStageManifest{Version: p.Version, Hashes: map[string]string{}}
	for name, data := range p.Files {
		manifest.Hashes[name] = hash(data)
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	if err = writeAtomic(filepath.Join(dir, "package.json"), raw); err != nil {
		return "", err
	}
	ok = true
	return dir, nil
}
