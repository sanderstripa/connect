package core

import "io/fs"

// Config describes presentation and capabilities, independently of installation code.
type Config struct {
	Icon                 []byte `json:"-"`
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	DisplayName          string `json:"displayName,omitempty"`
	Version              string `json:"version"`
	VersionSuffix        string `json:"versionSuffix,omitempty"`
	Path                 string `json:"path"`
	SystemTheme          string `json:"systemTheme,omitempty"`
	Chrome               bool   `json:"chrome"`
	Guided               bool   `json:"guided,omitempty"`
	GuidedUninstall      bool   `json:"guidedUninstall,omitempty"`
	WipeOnUninstall      bool   `json:"wipeOnUninstall,omitempty"`
	ShowVersion          bool   `json:"showVersion,omitempty"`
	ProgressDetail       bool   `json:"progressDetail,omitempty"`
	Stylesheet           string `json:"stylesheet,omitempty"`
	PostInstall          string `json:"postInstall,omitempty"`
	WebviewUserData      string `json:"webviewUserData,omitempty"`
	ChromiumDistribution string `json:"chromiumDistribution,omitempty"`
	Ribbon               fs.FS  `json:"-"`
	RibbonBounds         []int  `json:"ribbonBounds,omitempty"`
}
type Options struct {
	Desktop   bool   `json:"desktop"`
	StartMenu bool   `json:"startMenu"`
	Chrome    bool   `json:"chrome"`
	Path      string `json:"path"`
	Language  string `json:"language"`
	Theme     string `json:"theme"`
}
type Progress struct {
	Percent       int    `json:"progress"`
	Stage         string `json:"stage"`
	Indeterminate bool   `json:"indeterminate"`
}
type Adapter interface {
	Install(Options) error
	Remove() error
	Open() error
	Action(string, []byte) (any, error)
	Progress() Progress
}
