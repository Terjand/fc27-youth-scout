package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Set at build time with -ldflags "-X main.version=v1.2.3". "dev" never updates.
var (
	version    = "dev"
	updateBase = "https://github.com/Terjand/fc27-youth-scout/releases"
)

const (
	assetName   = "FC27-Youth-Scout.exe"
	maxDownload = 64 << 20
	envAddr     = "FC27_HANDOVER_ADDR"
	envToken    = "FC27_HANDOVER_TOKEN"
)

type release struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

var versionRE = regexp.MustCompile(`^v(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)

func newer(latest, current string) bool {
	l, c := versionRE.FindStringSubmatch(latest), versionRE.FindStringSubmatch(current)
	if l == nil || c == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		a, _ := strconv.Atoi(l[i])
		b, _ := strconv.Atoi(c[i])
		if a != b {
			return a > b
		}
	}
	return false
}

func fetch(url string, timeout time.Duration, limit int64) ([]byte, error) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("download is too large")
	}
	return b, err
}

// update installs a newer release over exe. It returns the new version, or ""
// if there is nothing to do, and a function that puts the old version back.
func update(exe string) (string, func(), error) {
	b, err := fetch(updateBase+"/latest/download/version.json", 10*time.Second, 1<<16)
	if err != nil {
		return "", nil, nil // offline or no release: not worth telling the user
	}
	var r release
	if json.Unmarshal(b, &r) != nil || !newer(r.Version, version) {
		return "", nil, nil
	}
	b, err = fetch(updateBase+"/download/"+r.Version+"/"+assetName, 5*time.Minute, maxDownload)
	if err != nil {
		return "", nil, err
	}
	if sum := sha256.Sum256(b); !strings.EqualFold(hex.EncodeToString(sum[:]), r.SHA256) {
		return "", nil, errors.New("the download is damaged")
	}

	tmp, err := os.CreateTemp(filepath.Dir(exe), "fc27-update-*.exe")
	if err != nil {
		return "", nil, err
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
		return "", nil, err
	}
	// Make sure the new version starts here before replacing this one.
	probe := exec.Command(tmp.Name(), "-version")
	timer := time.AfterFunc(20*time.Second, func() {
		if probe.Process != nil {
			probe.Process.Kill()
		}
	})
	out, err := probe.Output()
	timer.Stop()
	if err != nil || strings.TrimSpace(string(out)) != r.Version {
		return "", nil, errors.New("the new version doesn't start on this computer")
	}

	// Windows can't overwrite a running program, but it can rename it.
	old := fmt.Sprintf("%s.old-%d", exe, os.Getpid())
	if err := os.Rename(exe, old); err != nil {
		return "", nil, err
	}
	if err := os.Rename(tmp.Name(), exe); err != nil {
		os.Rename(old, exe)
		return "", nil, err
	}
	return r.Version, func() {
		os.Remove(exe)
		os.Rename(old, exe)
	}, nil
}

// autoUpdate updates in the background, then hands the open window to the new version.
func (a *app) autoUpdate() {
	if version == "dev" {
		return
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return
	}
	removeOld(exe)
	v, rollback, err := update(exe)
	if err == nil && v != "" {
		cmd := exec.Command(exe, "-no-open")
		cmd.Env = append(os.Environ(), envAddr+"="+a.host, envToken+"="+a.token)
		if err = cmd.Start(); err == nil {
			os.Exit(0) // frees the port; the new version is waiting for it
		}
		rollback()
	}
	if err != nil {
		a.mu.Lock()
		a.notice = "Couldn't install the latest update (" + err.Error() + "). You can download it from GitHub."
		a.mu.Unlock()
		a.poll()
	}
}

// removeOld deletes earlier versions, waiting a little for them to exit.
func removeOld(exe string) {
	dir, base := filepath.Split(exe)
	for try := 0; try < 10; try++ {
		entries, _ := os.ReadDir(dir)
		left := false
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), base+".old-") && os.Remove(filepath.Join(dir, e.Name())) != nil {
				left = true
			}
		}
		if !left {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
