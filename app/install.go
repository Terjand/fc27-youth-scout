package main

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed app.ico
var icon []byte

// exeVersion asks a copy of this program for its version. Antivirus programs can
// hold a new file for a while the first time it runs, so this is patient.
func exeVersion(path string) (string, error) {
	cmd := exec.Command(path, "-version")
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return "", err
	}
	timer := time.AfterFunc(60*time.Second, func() { cmd.Process.Kill() })
	defer timer.Stop()
	err := cmd.Wait()
	return strings.TrimSpace(out.String()), err
}

func rename(from, to string) (err error) {
	for try := 0; try < 20; try++ {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond) // often just being scanned
	}
	return err
}

// replaceExe puts program b at exe, which may be running, after checking that it
// starts and is the wanted version. The returned function undoes it.
func replaceExe(b []byte, exe, want string) (func(), error) {
	tmp, err := os.CreateTemp(filepath.Dir(exe), "fc27-update-*.exe")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	_, err = tmp.Write(b)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	if err != nil {
		return nil, err
	}
	if got, err := exeVersion(tmp.Name()); err != nil || got != want {
		return nil, fmt.Errorf("the new version doesn't start on this computer: %q, %v", got, err)
	}
	old := ""
	if _, err := os.Stat(exe); err == nil {
		// Windows can't overwrite a running program, but it can rename it.
		old = fmt.Sprintf("%s.old-%d", exe, os.Getpid())
		if err := rename(exe, old); err != nil {
			return nil, err
		}
	}
	undo := func() {
		os.Remove(exe)
		if old != "" {
			rename(old, exe)
		}
	}
	if err := rename(tmp.Name(), exe); err != nil {
		undo()
		return nil, err
	}
	return undo, nil
}

// install copies this program to its permanent place, unless an equal or newer
// version is there already. It returns that place, or "" when already running from it.
func install() (string, error) {
	target := installPath()
	self, err := os.Executable()
	if target == "" || err != nil {
		return "", err
	}
	have, haveErr := os.Stat(target)
	if me, err := os.Stat(self); err == nil && haveErr == nil && os.SameFile(me, have) {
		return "", nil
	}
	if haveErr == nil {
		if v, err := exeVersion(target); err == nil && versionRE.MatchString(v) && !newer(version, v) {
			return target, nil
		}
	}
	b, err := os.ReadFile(self)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if _, err := replaceExe(b, target, version); err != nil {
		return "", err
	}
	ico := filepath.Join(filepath.Dir(target), "app.ico")
	os.WriteFile(ico, icon, 0o644)
	if haveErr != nil { // first time only, so deleted shortcuts stay deleted
		if err := createShortcuts(target, ico); err != nil {
			logf("shortcuts: %v", err)
		}
	}
	return target, nil
}

// cleanUp deletes earlier versions and unfinished updates, waiting a little for them to exit.
func cleanUp(exe string) {
	dir, base := filepath.Split(exe)
	for try := 0; try < 20; try++ {
		entries, _ := os.ReadDir(dir)
		left := false
		for _, e := range entries {
			n := e.Name()
			stale := strings.HasPrefix(n, base+".old-") || strings.HasPrefix(n, "fc27-update-") && strings.HasSuffix(n, ".exe")
			if stale && os.Remove(filepath.Join(dir, n)) != nil {
				left = true
			}
		}
		if !left {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// logf notes what the installer and updater did, to help find problems.
func logf(format string, args ...any) {
	p, err := configPath()
	if err != nil || os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	p = filepath.Join(filepath.Dir(p), "update.log")
	if info, err := os.Stat(p); err == nil && info.Size() > 100_000 {
		os.Remove(p)
	}
	if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(f, "%s %s %s\n", time.Now().Format(time.DateTime), version, fmt.Sprintf(format, args...))
		f.Close()
	}
}
