//go:build connect_ci_click

package main

import (
	"os"
	"strconv"
)

// Compiled only into the isolated Windows GUI acceptance fixture. WebView2's
// loader replaces its environment variable, so set the Wails option directly.
func ciWebviewArguments() []string {
	port, err := strconv.Atoi(os.Getenv("CONNECT_CI_WEBVIEW_PORT"))
	if err != nil || port < 1024 || port > 65535 {
		panic("invalid CI WebView debugging port")
	}
	return []string{"--remote-debugging-address=127.0.0.1", "--remote-debugging-port=" + strconv.Itoa(port)}
}
