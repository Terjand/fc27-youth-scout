// FC 27 Youth Scout: watches a career save folder and shows scouted players.
// Saves are only ever read. The server listens on this computer only.
package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed ui.html
var page []byte

const (
	pollEvery = 2 * time.Second
	exitAfter = 60 * time.Second // with no window connected
)

type save struct {
	Name  string `json:"name"`
	MTime int64  `json:"mtime"`
	Size  int64  `json:"size"`
}

type state struct {
	Folder string `json:"folder"`
	Saves  []save `json:"saves"`
	Error  string `json:"error"`

	Version string `json:"version"`
	Notice  string `json:"notice"`

	Updating progress `json:"updating"`
	Window   window   `json:"window"`
}

// progress is what the update screen shows. An empty phase means it is done.
type progress struct {
	Phase   string `json:"phase"`
	Percent int    `json:"percent"`
}

type window struct {
	Width  int  `json:"width"`
	Height int  `json:"height"`
	Max    bool `json:"max"`
}

type config struct {
	Folder string `json:"folder"`
	Window window `json:"window"`
}

type app struct {
	mu       sync.Mutex
	folder   string
	pending  map[string]save // as seen on the previous poll
	ready    map[string]save // unchanged for one full poll, so safe to read
	view     state           // folder and saves from the last poll
	current  string          // last state sent, as JSON
	clients  map[chan string]bool
	lastSeen time.Time
	token    string
	host     string
	notice   string // shown under the list of saves
	updating progress
	window   window
}

func scan(folder string) (string, map[string]save, error) {
	found := map[string]save{}
	if folder == "" {
		return folder, found, nil
	}
	read := func(dir string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(strings.ToLower(e.Name()), "cmmgrc") {
				continue
			}
			if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
				found[e.Name()] = save{e.Name(), info.ModTime().UnixMilli(), info.Size()}
			}
		}
		return nil
	}
	if err := read(folder); err != nil {
		return folder, found, err
	}
	if len(found) == 0 { // the game folder was chosen instead of its settings folder
		sub := filepath.Join(folder, "settings")
		if read(sub) == nil && len(found) > 0 {
			return sub, found, nil
		}
	}
	return folder, found, nil
}

func (a *app) poll() {
	a.mu.Lock()
	want := a.folder
	a.mu.Unlock()
	dir, found, err := scan(want)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.folder != want { // folder changed while scanning
		return
	}
	if dir != want {
		a.folder = dir
	}
	st := state{Folder: a.folder, Saves: []save{}}
	if err != nil {
		st.Error = "Can't open this folder. Check that it still exists."
	}
	ready := map[string]save{}
	for name, s := range found {
		if a.pending[name] == s {
			ready[name] = s
		} else if old, ok := a.ready[name]; ok {
			ready[name] = old // being rewritten: keep the old entry until it settles
		}
	}
	a.pending, a.ready = found, ready
	for _, s := range ready {
		st.Saves = append(st.Saves, s)
	}
	sort.Slice(st.Saves, func(i, j int) bool { return st.Saves[i].Name > st.Saves[j].Name })
	a.view = st
	a.publish()
}

// publish sends the state to every window if it changed. a.mu must be held.
func (a *app) publish() {
	st := a.view
	st.Version, st.Notice, st.Updating, st.Window = version, a.notice, a.updating, a.window
	b, _ := json.Marshal(st)
	if string(b) != a.current {
		a.current = string(b)
		for c := range a.clients {
			select {
			case <-c: // drop an unread older state
			default:
			}
			c <- a.current
		}
	}
}

func (a *app) setFolder(dir string) error {
	dir = os.ExpandEnv(strings.Trim(strings.TrimSpace(dir), `"`))
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
		return errors.New("That folder doesn't exist.")
	}
	a.mu.Lock()
	a.folder, a.pending, a.ready = filepath.Clean(dir), nil, nil
	a.mu.Unlock()
	a.poll() // first look
	a.poll() // files already there count as settled
	a.mu.Lock()
	dir = a.folder
	a.mu.Unlock()
	return saveConfig(func(c *config) { c.Folder = dir })
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "FC27YouthScout", "config.json"), err
}

var configMu sync.Mutex

func loadConfig() config {
	c := config{}
	if p, err := configPath(); err == nil {
		if b, err := os.ReadFile(p); err == nil {
			json.Unmarshal(b, &c)
		}
	}
	if c.Window.Width < 300 || c.Window.Height < 200 {
		c.Window = window{Width: 1150, Height: 760}
	}
	return c
}

func saveConfig(change func(*config)) error {
	configMu.Lock()
	defer configMu.Unlock()
	c := loadConfig()
	change(&c)
	p, err := configPath()
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p), 0o755)
	}
	if err == nil {
		b, _ := json.Marshal(c)
		if err = os.WriteFile(p+".new", b, 0o644); err == nil {
			err = os.Rename(p+".new", p)
		}
	}
	if err != nil {
		return errors.New("The folder is open, but the app couldn't remember it for next time.")
	}
	return nil
}

func startFolder(cfg config) string {
	if cfg.Folder != "" {
		return cfg.Folder
	}
	home, _ := os.UserHomeDir()
	for _, base := range []string{os.Getenv("LOCALAPPDATA"), filepath.Join(home, "Documents"), filepath.Join(os.Getenv("OneDrive"), "Documents")} {
		if !filepath.IsAbs(base) {
			continue
		}
		dirs, _ := filepath.Glob(filepath.Join(base, "EA SPORTS FC 27*"))
		for _, d := range dirs {
			if dir, found, _ := scan(d); len(found) > 0 {
				return dir
			}
		}
	}
	return ""
}

func (a *app) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Host != a.host || r.URL.Query().Get("t") != a.token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h(w, r)
	}
}

func (a *app) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	c := make(chan string, 1)
	a.mu.Lock()
	a.clients[c] = true
	c <- a.current
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.clients, c)
		a.lastSeen = time.Now()
		a.mu.Unlock()
	}()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		var err error
		select {
		case <-r.Context().Done():
			return
		case s := <-c:
			_, err = fmt.Fprintf(w, "data: %s\n\n", s)
		case <-tick.C:
			_, err = fmt.Fprint(w, ": ping\n\n")
		}
		if err != nil {
			return
		}
		w.(http.Flusher).Flush()
	}
}

func (a *app) readSave(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	a.mu.Lock()
	_, ok := a.ready[name] // only files we listed ourselves
	folder := a.folder
	a.mu.Unlock()
	if !ok {
		http.Error(w, "That save is no longer there.", http.StatusNotFound)
		return
	}
	b, err := os.ReadFile(filepath.Join(folder, name))
	if err != nil {
		http.Error(w, "The file is in use or can't be opened.", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(b)
}

func (a *app) changeFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	dir := r.FormValue("path")
	if r.FormValue("browse") != "" {
		a.mu.Lock()
		current := a.folder
		a.mu.Unlock()
		var err error
		if dir, err = pickFolder(current); err != nil {
			http.Error(w, "The folder window couldn't open. Paste the path instead.", http.StatusInternalServerError)
			return
		}
		if dir == "" {
			return
		}
	}
	if err := a.setFolder(dir); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
	}
}

func (a *app) saveWindow(w http.ResponseWriter, r *http.Request) {
	width, err1 := strconv.Atoi(r.FormValue("width"))
	height, err2 := strconv.Atoi(r.FormValue("height"))
	if r.Method != http.MethodPost || err1 != nil || err2 != nil || width < 300 || height < 200 || width > 20000 || height > 20000 {
		http.Error(w, "bad size", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	if a.window.Max = r.FormValue("max") == "1"; !a.window.Max { // keep the size to restore to
		a.window.Width, a.window.Height = width, height
	}
	win := a.window
	a.mu.Unlock()
	saveConfig(func(c *config) { c.Window = win })
}

// afterUpdate tidies up, and moves copies from before there was an installer
// to their permanent place.
func (a *app) afterUpdate() {
	if target, err := install(); err != nil {
		logf("install after update failed: %v", err)
	} else if target != "" {
		a.setNotice("The app is now installed. From now on, open it from the desktop or the Start menu. You can delete the file you downloaded.")
	}
	if exe, err := os.Executable(); err == nil {
		cleanUp(exe)
	}
}

// listen opens a new local port, or takes over the one passed on by the version
// that just updated itself, so its open window keeps working.
func listen() (net.Listener, string, error) {
	addr, token := os.Getenv(envAddr), os.Getenv(envToken)
	os.Unsetenv(envAddr)
	os.Unsetenv(envToken)
	if addr != "" && token != "" {
		var ln net.Listener
		var err error
		for try := 0; try < 100; try++ {
			if ln, err = net.Listen("tcp", addr); err == nil {
				return ln, token, nil
			}
			time.Sleep(100 * time.Millisecond)
		}
		return nil, "", err
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return nil, "", err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	return ln, hex.EncodeToString(secret), err
}

func main() {
	noOpen := flag.Bool("no-open", false, "print the address instead of opening a window")
	noUpdate := flag.Bool("no-update", false, "don't look for a newer version")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	released := versionRE.MatchString(version)
	handover := os.Getenv(envAddr) != ""
	if released && !*noOpen && !handover {
		target, err := install()
		if err != nil {
			logf("install failed, running from here: %v", err)
		} else if target != "" && exec.Command(target, flag.Args()...).Start() == nil {
			return
		}
	}
	ln, token, err := listen()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cfg := loadConfig()
	a := &app{folder: startFolder(cfg), clients: map[chan string]bool{}, lastSeen: time.Now(),
		token: token, host: ln.Addr().String(), window: cfg.Window}
	checking := released && !*noUpdate && !handover
	if checking {
		a.updating.Phase = "checking"
	}
	a.poll()
	a.poll()

	mux := http.NewServeMux()
	mux.HandleFunc("/", a.guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	}))
	mux.HandleFunc("/events", a.guard(a.events))
	mux.HandleFunc("/save", a.guard(a.readSave))
	mux.HandleFunc("/folder", a.guard(a.changeFolder))

	mux.HandleFunc("/window", a.guard(a.saveWindow))
	mux.HandleFunc("/quit", a.guard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			os.Exit(0)
		}
	}))

	go func() {
		for range time.Tick(pollEvery) {
			a.poll()
			a.mu.Lock()
			idle := len(a.clients) == 0 && time.Since(a.lastSeen) > exitAfter
			a.mu.Unlock()
			if idle {
				os.Exit(0)
			}
		}
	}()

	url := "http://" + a.host + "/?t=" + a.token
	if *noOpen {
		fmt.Println(url)
	} else if err := openWindow(url, a.window); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if checking {
		go a.autoUpdate()
	} else if handover && released {
		go a.afterUpdate()
	}
	fmt.Fprintln(os.Stderr, http.Serve(ln, mux))
}
