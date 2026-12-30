package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const noWindow = 0x08000000 // CREATE_NO_WINDOW

func openWindow(url string) error {
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		exe := filepath.Join(os.Getenv(env), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(exe); err == nil {
			if exec.Command(exe, "--app="+url, "--window-size=1150,760").Start() == nil {
				return nil
			}
		}
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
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
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command", script)
	cmd.Env = append(os.Environ(), "FC27_CURRENT="+current)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
	out, err := cmd.Output()
	return strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff")), err
}
