package main

import (
	"bytes"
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

// fetch downloads url, reporting progress in percent if the size is known.
func fetch(url string, timeout time.Duration, limit int64, progress func(int)) ([]byte, error) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	var b bytes.Buffer
	last := -1
	for {
		n, err := io.CopyN(&b, resp.Body, 64<<10)
		if int64(b.Len()) > limit {
			return nil, errors.New("download is too large")
		}
		if resp.ContentLength > 0 && n > 0 && progress != nil {
			if p := int(int64(b.Len()) * 100 / resp.ContentLength); p != last {
				last = p
				progress(p)
			}
		}
		if err == io.EOF {
			return b.Bytes(), nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// update installs a newer release over exe. It returns the new version, or ""
// if there is nothing to do, and a function that puts the old version back.
func (a *app) update(exe string) (string, func(), error) {
	b, err := fetch(updateBase+"/latest/download/version.json", 6*time.Second, 1<<16, nil)
	if err != nil {
		logf("check failed: %v", err) // usually offline: not worth telling the user
		return "", nil, nil
	}
	var r release
	if err := json.Unmarshal(b, &r); err != nil || !newer(r.Version, version) {
		logf("checked: latest is %q", r.Version)
		return "", nil, nil
	}
	logf("downloading %s", r.Version)
	a.setPhase("downloading", 0)
	b, err = fetch(updateBase+"/download/"+r.Version+"/"+assetName, 5*time.Minute, maxDownload,
		func(p int) { a.setPhase("downloading", p) })
	if err != nil {
		return "", nil, err
	}
	if sum := sha256.Sum256(b); !strings.EqualFold(hex.EncodeToString(sum[:]), r.SHA256) {
		return "", nil, errors.New("the download is damaged")
	}
	a.setPhase("installing", 100)
	undo, err := replaceExe(b, exe, r.Version)
	return r.Version, undo, err
}

func (a *app) setPhase(phase string, percent int) {
	a.mu.Lock()
	a.updating = progress{phase, percent}
	a.publish()
	a.mu.Unlock()
}

func (a *app) setNotice(s string) {
	a.mu.Lock()
	a.notice = s
	a.publish()
	a.mu.Unlock()
}

// autoUpdate runs while the window shows the update screen. After an update it
// hands the open window to the new version.
func (a *app) autoUpdate() {
	defer a.setPhase("", 0)
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		logf("can't find own path: %v", err)
		return
	}
	v, undo, err := a.update(exe)
	if err == nil && v != "" {
		cmd := exec.Command(exe, "-no-open")
		cmd.Env = append(os.Environ(), envAddr+"="+a.host, envToken+"="+a.token)
		if err = cmd.Start(); err == nil {
			logf("installed %s, handing over", v)
			os.Exit(0) // frees the port; the new version is waiting for it
		}
		undo()
	}
	if err != nil {
		logf("update failed: %v", err)
		a.setNotice("The latest update couldn't be installed. The app will try again next time.")
	}
	cleanUp(exe)
}
