//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

func openWindow(url string) error { return exec.Command("xdg-open", url).Start() }

func pickFolder(string) (string, error) {
	return "", errors.New("the folder dialog is only available on Windows; type the path instead")
}
