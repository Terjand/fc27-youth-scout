//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

func openWindow(url string, _ window) error { return exec.Command("xdg-open", url).Start() }

func installPath() string { return "" } // runs from wherever it is

func createShortcuts(_, _ string) error { return nil }

func pickFolder(string) (string, error) {
	return "", errors.New("the folder dialog is only available on Windows; type the path instead")
}
