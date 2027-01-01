package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const noWindow = 0x08000000 // CREATE_NO_WINDOW

func openWindow(url string, win window) error {
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		exe := filepath.Join(os.Getenv(env), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(exe); err == nil {
			args := []string{"--app=" + url, fmt.Sprintf("--window-size=%d,%d", win.Width, win.Height)}
			if win.Max {
				args = append(args, "--start-maximized")
			}
			if exec.Command(exe, args...).Start() == nil {
				return nil
			}
		}
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func installPath() string {
	base := os.Getenv("LocalAppData")
	if !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "Programs", "FC27YouthScout", "FC27 Youth Scout.exe")
}

func powershell(script string, env ...string) ([]byte, error) {
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command", script)
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
	return cmd.Output()
}

func createShortcuts(exe, icon string) error {
	const script = `$ErrorActionPreference='Stop'
$w=New-Object -ComObject WScript.Shell
foreach($f in 'Desktop','Programs'){
$s=$w.CreateShortcut((Join-Path ([Environment]::GetFolderPath($f)) 'FC 27 Youth Scout.lnk'))
$s.TargetPath=$env:FC27_EXE
$s.WorkingDirectory=Split-Path $env:FC27_EXE
$s.IconLocation=$env:FC27_ICON
$s.Save()}`
	_, err := powershell(script, "FC27_EXE="+exe, "FC27_ICON="+icon)
	return err
}

// pickFolder shows the Windows folder dialog. An empty result means cancelled.
func pickFolder(current string) (string, error) {
	const script = `[Console]::OutputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
$o=New-Object System.Windows.Forms.Form -Property @{TopMost=$true;ShowInTaskbar=$false}
$d=New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description='Choose the folder with your FC 27 career saves'
$d.SelectedPath=$env:FC27_CURRENT
if($d.ShowDialog($o) -eq 'OK'){[Console]::Write($d.SelectedPath)}`
	out, err := powershell(script, "FC27_CURRENT="+current)
	return strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff")), err
}
