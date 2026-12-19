//go:build !connect_ci_click

package main

// Remote debugging is unavailable in the distributed application.
func ciWebviewArguments() []string { return nil }
