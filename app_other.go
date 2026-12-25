//go:build !windows

package main

import (
	"fmt"
	"os"
)

func newCollector() Collector            { return &demo{} }
func alreadyRunning() bool               { return false }
func openBrowser(string)                 {}
func runTray(*Hub, Config, string, bool) { select {} }
func fatal(msg string)                   { fmt.Fprintln(os.Stderr, msg); os.Exit(1) }
