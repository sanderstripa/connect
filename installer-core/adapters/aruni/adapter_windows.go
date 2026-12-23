//go:build windows

package aruni

import (
	"connect-installer.local/core/core"
	"connect-installer.local/core/products"
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"

	"golang.org/x/sys/windows/registry"
)

//go:embed payload.zip ribbon.png
var assets embed.FS

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\AruniChromium`
const productKey = `Software\AruniChromium`

func (a *Adapter) AfterRemoval() error {
	return core.CleanupUninstaller(a.dir, uninstallerName)
}

type Adapter struct {
	dir         string
	progress    atomic.Int32
	stage       atomic.Value
	installed   bool
	updateStage string
}

func (a *Adapter) setProgress(percent int, stage string) {
	a.progress.Store(int32(percent))
	a.stage.Store(stage)
}

func previousInstallDir() string {
	if k, e := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE); e == nil {
		if p, _, e := k.GetStringValue("InstallLocation"); e == nil && p != "" {
			k.Close()
			return p
		}
		k.Close()
	}
	if k, e := registry.OpenKey(registry.CURRENT_USER, productKey, registry.QUERY_VALUE); e == nil {
		if p, _, e := k.GetStringValue("InstallDir"); e == nil && p != "" {
			k.Close()
			return p
		}
		k.Close()
	}
	return ""
}

func New() *Adapter {
	local := localAppData()
	return &Adapter{dir: resolveInstallDir(local, previousInstallDir())}
}

func (a *Adapter) Config() core.Config {
	return products.Configure("aruni", a.dir, assets)
}
func aruniDisplayName() string {
	if name := products.Configure("aruni", "", nil).DisplayName; name != "" {
		return name
	}
	return displayName
}
func (a *Adapter) Progress() core.Progress {
	stage, _ := a.stage.Load().(string)
	return core.Progress{Percent: int(a.progress.Load()), Stage: stage}
}
func (a *Adapter) Action(string, []byte) (any, error) { return nil, fmt.Errorf("unknown action") }
func (a *Adapter) Open() error {
	if !a.installed {
		return fmt.Errorf("installation not complete")
	}
	return exec.Command("explorer.exe", filepath.Join(a.dir, executableName)).Start()
}

func setReg(path string, values map[string]string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for n, v := range values {
		if err = k.SetStringValue(n, v); err != nil {
			return err
		}
	}
	return nil
}

func (a *Adapter) Install(o core.Options) error {
	a.setProgress(0, "prepare")
	dir, err := core.ValidateDir(o.Path)
	if err != nil {
		return err
	}
	if isProfilePath(dir, localAppData()) {
		return fmt.Errorf("the browser profile cannot be used as an installation folder")
	}
	if _, e := os.Stat(filepath.Join(a.dir, executableName)); e == nil && !strings.EqualFold(dir, a.dir) {
		return fmt.Errorf("update the existing installation at %s", a.dir)
	}
	if entries, e := os.ReadDir(dir); e == nil && len(entries) > 0 {
		if _, e := os.Stat(filepath.Join(dir, executableName)); e != nil {
			return fmt.Errorf("choose an empty folder or existing Aruni Preview installation")
		}
	}
	if err = core.CheckClosed(filepath.Join(dir, executableName)); err != nil {
		return err
	}
	if err = core.CheckClosed(filepath.Join(a.dir, executableName)); err != nil {
		return err
	}
	raw, err := assets.ReadFile("payload.zip")
	if err != nil {
		return err
	}
	if err = verifyRuntime(raw, a.updateStage); err != nil {
		return err
	}
	a.setProgress(15, "verify")
	progress := func(p int) { a.setProgress(p, "copy") }
	if a.updateStage == "" {
		err = core.Unpack(raw, dir, payloadProduct, executableName, progress)
	} else {
		err = core.ApplyPrepared(a.updateStage, dir, payloadProduct, executableName, progress)
	}
	if err != nil {
		return err
	}
	a.setProgress(80, "sandbox")
	if err = core.PowerShell(`& icacls.exe ` + core.QuotePS(dir) + ` /grant '*S-1-15-2-1:(OI)(CI)(RX)' '*S-1-15-2-2:(OI)(CI)(RX)' | Out-Null; if($LASTEXITCODE -ne 0){throw 'icacls failed'}`); err != nil {
		return fmt.Errorf("grant sandbox read access: %w", err)
	}
	a.setProgress(86, "migrate")
	if err = migrateLegacyProfiles(localAppData()); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if _, err = core.OwnedPath(dir, uninstallerName); err != nil {
		return err
	}
	if err = core.AtomicWrite(filepath.Join(dir, uninstallerName), data); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, "Uninstall AruniChromium.exe"))
	if err = setReg(productKey, map[string]string{"InstallDir": dir}); err != nil {
		return err
	}
	exe := filepath.Join(dir, executableName)
	icon := filepath.Join(dir, "ui", "aruni-icon.ico")
	if a.updateStage == "" {
		_ = removeLegacyShortcuts()
		if err = a.shortcuts(dir, exe, icon, o.Desktop, o.StartMenu); err != nil {
			return err
		}
	}
	if err = setReg(uninstallKey, map[string]string{
		"DisplayName":     aruniDisplayName(),
		"DisplayVersion":  products.Version("aruni"),
		"Publisher":       "Aruni",
		"InstallLocation": dir,
		"DisplayIcon":     exe,
		"UninstallString": `"` + filepath.Join(dir, uninstallerName) + `" --uninstall`,
	}); err != nil {
		return err
	}
	for _, item := range []struct {
		key    string
		values map[string]string
	}{
		{`Software\Classes\AruniChromium.Url`, map[string]string{"": "Aruni Preview Web Link", "URL Protocol": ""}},
		{`Software\Classes\AruniChromium.Url\DefaultIcon`, map[string]string{"": exe + ",0"}},
		{`Software\Classes\AruniChromium.Url\shell\open\command`, map[string]string{"": `"` + exe + `" "%1"`}},
		{`Software\AruniChromium\Capabilities`, map[string]string{"ApplicationName": "Aruni Preview", "ApplicationDescription": "Aruni browser", "ApplicationIcon": exe + ",0"}},
		{`Software\AruniChromium\Capabilities\URLAssociations`, map[string]string{"http": "AruniChromium.Url", "https": "AruniChromium.Url"}},
		{`Software\RegisteredApplications`, map[string]string{"AruniChromium": `Software\AruniChromium\Capabilities`}},
	} {
		if err = setReg(item.key, item.values); err != nil {
			return err
		}
	}
	a.setProgress(94, "register")
	a.dir = dir
	a.installed = true
	a.setProgress(100, "done")
	return nil
}

func (a *Adapter) shortcuts(dir, exe, icon string, desktop, menu bool) error {
	script := `$w=New-Object -ComObject WScript.Shell;`
	uninstaller := filepath.Join(dir, uninstallerName)
	for _, s := range []struct {
		enabled            bool
		path, target, args string
	}{
		{desktop, `[Environment]::GetFolderPath('Desktop')+ '\Aruni Preview.lnk'`, exe, ""},
		{menu, `[Environment]::GetFolderPath('Programs')+ '\Aruni Preview\Aruni Preview.lnk'`, exe, ""},
		{menu, `[Environment]::GetFolderPath('Programs')+ '\Aruni Preview\Uninstall.lnk'`, uninstaller, "--uninstall"},
	} {
		if s.enabled {
			script += `$p=` + s.path + `;[IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($p))|Out-Null;$l=$w.CreateShortcut($p);$l.TargetPath=` + core.QuotePS(s.target) + `;$l.Arguments=` + core.QuotePS(s.args) + `;$l.WorkingDirectory=` + core.QuotePS(dir) + `;$l.IconLocation=` + core.QuotePS(icon+",0") + `;$l.Save();`
		} else if strings.Contains(s.path, "Uninstall.lnk") {
			continue
		} else {
			script += `$p=` + s.path + `;if(Test-Path -LiteralPath $p){Remove-Item -LiteralPath $p};`
		}
	}
	if !menu {
		script += `$folder=[Environment]::GetFolderPath('Programs')+ '\Aruni Preview';if(Test-Path -LiteralPath $folder){$u=Join-Path $folder 'Uninstall.lnk';if(Test-Path -LiteralPath $u){Remove-Item -LiteralPath $u};if(@(Get-ChildItem -LiteralPath $folder -Force).Count -eq 0){Remove-Item -LiteralPath $folder}};`
	}
	return core.PowerShell(script)
}

func removeLegacyShortcuts() error {
	script := `$names=@('AruniChromium','Soulu','Sonect','Aruni');foreach($name in $names){$desk=[Environment]::GetFolderPath('Desktop')+'\'+$name+'.lnk';if(Test-Path -LiteralPath $desk){Remove-Item -LiteralPath $desk};$folder=[Environment]::GetFolderPath('Programs')+'\'+$name;if(Test-Path -LiteralPath $folder){Remove-Item -LiteralPath $folder -Recurse -Force}};`
	return core.PowerShell(script)
}

func (a *Adapter) Remove() error {
	dir, err := core.ValidateDir(a.dir)
	if err != nil {
		return err
	}
	if isProfilePath(dir, localAppData()) {
		return fmt.Errorf("the browser profile cannot be used as an installation folder")
	}
	if err = core.CheckClosed(filepath.Join(dir, executableName)); err != nil {
		return err
	}
	a.setProgress(20, "remove")
	if err := core.RemoveOwned(dir, payloadProduct, executableName); err != nil {
		return err
	}
	a.setProgress(70, "shortcuts")
	_ = os.Remove(filepath.Join(dir, "Uninstall AruniChromium.exe"))
	if err = a.shortcuts(dir, filepath.Join(dir, executableName), filepath.Join(dir, "ui", "aruni-icon.ico"), false, false); err != nil {
		return err
	}
	_ = removeLegacyShortcuts()
	script := `foreach($p in @('HKCU:\Software\Classes\AruniChromium.Url','HKCU:\Software\AruniChromium\Capabilities','HKCU:\` + uninstallKey + `')){if(Test-Path -LiteralPath $p){Remove-Item -LiteralPath $p -Recurse}};Remove-ItemProperty -LiteralPath 'HKCU:\Software\RegisteredApplications' -Name 'AruniChromium' -ErrorAction SilentlyContinue;Remove-ItemProperty -LiteralPath 'HKCU:\Software\AruniChromium' -Name 'InstallDir' -ErrorAction SilentlyContinue;`
	if err := core.PowerShell(script); err != nil {
		return err
	}
	a.setProgress(100, "done")
	return nil
}
