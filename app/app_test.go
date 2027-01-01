package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            bool
	}{{"v1.0.1", "v1.0.0", true}, {"v1.10.0", "v1.9.9", true}, {"v1.0.0", "v1.0.0", false},
		{"v1.0.0", "v2.0.0", false}, {"v2.0.0", "dev", false}, {"../x", "v1.0.0", false}} {
		if newer(c.latest, c.current) != c.want {
			t.Errorf("newer(%q, %q) != %v", c.latest, c.current, c.want)
		}
	}
}

func TestPollWaitsForSettledFiles(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings")
	os.Mkdir(settings, 0o755)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(settings, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("CmMgrC1", "a")
	write("Settings1", "a")
	a := &app{folder: dir, clients: map[chan string]bool{}}
	a.poll()
	if a.folder != settings || len(a.ready) != 0 {
		t.Fatalf("after one poll: folder %q, ready %v", a.folder, a.ready)
	}
	a.poll()
	if len(a.ready) != 1 {
		t.Fatalf("settled save not listed: %v", a.ready)
	}
	write("CmMgrC1", "longer")
	a.poll()
	if a.ready["CmMgrC1"].Size != 1 {
		t.Fatal("a save still being written was announced")
	}
	a.poll()
	if a.ready["CmMgrC1"].Size != 6 {
		t.Fatal("the rewritten save was not picked up")
	}
}

// Runs the real program, on this OS, through a complete self-update.
func TestSelfUpdate(t *testing.T) {
	dir := t.TempDir()
	var body []byte
	sum := ""
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/version.json", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(release{"v1.1.0", sum})
	})
	mux.HandleFunc("/download/v1.1.0/"+assetName, func(w http.ResponseWriter, r *http.Request) { w.Write(body) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	build := func(name, v string) string {
		out := filepath.Join(dir, name)
		cmd := exec.Command("go", "build", "-o", out, "-ldflags", "-X main.version="+v+" -X main.updateBase="+srv.URL, ".")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, b)
		}
		return out
	}
	var err error
	if body, err = os.ReadFile(build("new.exe", "v1.1.0")); err != nil {
		t.Fatal(err)
	}
	good := sha256.Sum256(body)

	for _, c := range []struct{ name, sum, want string }{
		{"damaged download is refused", strings.Repeat("0", 64), "v1.0.0"},
		{"good download is installed", hex.EncodeToString(good[:]), "v1.1.0"},
	} {
		sum = c.sum
		install := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "-"))
		os.Mkdir(install, 0o755)
		exe := filepath.Join(install, "FC27 Youth Scout.exe")
		if err := os.Rename(build("old.exe", "v1.0.0"), exe); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-no-open")
		cfg := t.TempDir()
		cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+cfg, "APPDATA="+cfg, "LOCALAPPDATA="+cfg)
		stdout, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		url := strings.Replace(strings.TrimSpace(line), "/?", "/events?", 1)

		var st state
		done := false
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end) && !done; time.Sleep(200 * time.Millisecond) {
			resp, err := http.Get(url)
			if err != nil {
				continue // between the two versions
			}
			s, _ := bufio.NewReader(resp.Body).ReadString('\n')
			resp.Body.Close()
			json.Unmarshal([]byte(strings.TrimPrefix(s, "data: ")), &st)
			done = st.Version == c.want && (c.want == "v1.1.0" || st.Notice != "")
		}
		if !done {
			t.Errorf("%s: got version %q, notice %q", c.name, st.Version, st.Notice)
		}
		out, _ := exec.Command(exe, "-version").Output()
		if strings.TrimSpace(string(out)) != c.want {
			t.Errorf("%s: installed version is %q", c.name, out)
		}
		left := -1
		for i := 0; i < 40 && left != 1; i++ { // the old copy is cleaned up
			e, _ := os.ReadDir(install)
			left = len(e)
			time.Sleep(200 * time.Millisecond)
		}
		if left != 1 {
			t.Errorf("%s: %d files left in the folder", c.name, left)
		}
		http.Post(strings.Replace(url, "/events?", "/quit?", 1), "", nil)
		cmd.Wait()
		time.Sleep(500 * time.Millisecond) // let Windows release the file
	}
}
