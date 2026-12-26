package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cosscom/shipyard/internal/hooks"
	"github.com/cosscom/shipyard/internal/statefile"
)

// A plugin can bring an app: a desktop program of its own that runs beside
// Shipyard on this computer (a pet, a menu bar item). Its manifest names it
// under "app", with what the app hears about. The agent keeps it: it opens
// with the agent, again after a crash and after an update, and closes when
// its plugin is turned off, changed or removed.
//
//	plugin allowed, agent started    opened, unless its switch is off
//	the person quits the app         left closed until the agent next starts,
//	                                 or berth.app.open()
//	it ends any other way            opened again; given up after three
//	                                 failures in a row
//	plugin off, changed or gone      closed
//
// The two talk in JSON objects, one a line, over the app's stdin and stdout.
// The app gets every event its manifest asks for, as `berth events --json`
// prints it, and what its plugin sends ({"type":"plugin.message"}). It says
// {"type":"quit"} when the person quits it, and anything else it says is
// published as plugin.app.message. When its stdin ends, it quits.

const (
	// pluginAppFailures is how many times in a row an app may end by itself
	// before it is left closed, and pluginAppHealthy how long it has to stay
	// up for those before to be forgotten.
	pluginAppFailures = 3
	pluginAppHealthy  = time.Minute
	pluginAppEvery    = 30 * time.Second
	// pluginAppLine bounds one line, either way.
	pluginAppLine = 64 << 10
	// pluginAppRate is how many lines a second an app may have published.
	pluginAppRate = 20
)

// How long an app may take to quit once its stdin ends, and how long to wait
// before opening one again, times the failures so far. Tests shorten them.
var (
	pluginAppQuitWait = 5 * time.Second
	pluginAppBackoff  = 2 * time.Second
)

// PluginAppManifest is "app" in a plugin's berth-plugin.json.
type PluginAppManifest struct {
	Name string `json:"name"`
	// MacOS is the app for a Mac. There is no other platform yet.
	MacOS *PluginAppBuild `json:"macos,omitempty"`
	// Events are the types the app hears, as a hook's "on" names them.
	Events []string `json:"events,omitempty"`
}

// PluginAppBuild is an app in the plugin's folder.
type PluginAppBuild struct {
	// Path is the .app bundle.
	Path string `json:"path"`
	// SHA256 is of the bundle's main executable. The executable's signature
	// covers the rest of the bundle, so the two together pin all of it to
	// the manifest the person allowed.
	SHA256 string `json:"sha256"`
}

// The states of a plugin's app.
const (
	PluginAppNone        = "none"        // the plugin has no app
	PluginAppUnsupported = "unsupported" // none for this computer
	PluginAppOff         = "off"
	PluginAppStarting    = "starting"
	PluginAppRunning     = "running"
	PluginAppFailed      = "failed"
)

// PluginAppStatus is GET /v1/plugins/{id}/app.
type PluginAppStatus struct {
	Plugin string `json:"plugin"`
	Name   string `json:"name,omitempty"`
	State  string `json:"state"`
	// Auto: it opens with Shipyard.
	Auto  bool   `json:"auto"`
	Error string `json:"error,omitempty"`
}

// PluginAppLauncher opens a plugin's app: launchPluginApp, or a test's.
type PluginAppLauncher func(id, dir string, b PluginAppBuild) (*PluginAppProcess, error)

// PluginAppProcess is an app that was opened.
type PluginAppProcess struct {
	In   io.WriteCloser
	Out  io.Reader
	Done <-chan struct{}
	// Kill ends one that did not quit when In closed.
	Kill func()
}

// errPluginAppRefused marks an app that will not open however often it is tried.
type errPluginAppRefused struct{ error }

type pluginApps struct {
	once sync.Once
	mu   sync.Mutex
	wake chan struct{}
	path string
	apps map[string]*pluginApp
}

// pluginApp is the app of a plugin that is on.
type pluginApp struct {
	id, dir string
	spec    PluginAppManifest
	// want: it should be running.
	want bool
	// gone: its plugin is off, and this one is only closing. One turned on
	// again meanwhile starts over.
	gone    bool
	opening bool
	run     *pluginAppRun
	fails   int
	retryAt time.Time
	err     string
	failed  bool
}

type pluginAppRun struct {
	spec    PluginAppManifest
	proc    *PluginAppProcess
	send    chan []byte
	started time.Time
	// quit: the person quit it. closing: the agent did.
	quit, closing bool
}

func (a *Agent) pluginAppState() *pluginApps {
	s := &a.pluginApps
	s.once.Do(func() {
		s.wake = make(chan struct{}, 1)
		s.path = filepath.Join(a.cfg.Dir, "plugin-apps.json")
		s.apps = map[string]*pluginApp{}
	})
	return s
}

// wakePluginApps has the loop look now: a plugin was turned on or off, or
// its files changed.
func (a *Agent) wakePluginApps() {
	select {
	case a.pluginAppState().wake <- struct{}{}:
	default:
	}
}

// keepPluginApps opens and closes plugins' apps until ctx ends, which closes
// them all.
func (a *Agent) keepPluginApps(ctx context.Context) {
	s := a.pluginAppState()
	go a.feedPluginApps(ctx)
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, p := range s.apps {
			p.close()
		}
	}()
	for {
		a.sweepPluginApps(ctx)
		timer := time.NewTimer(a.nextPluginAppTry())
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.wake:
			timer.Stop()
		}
	}
}

// nextPluginAppTry is how long until the loop has something to do by itself.
func (a *Agent) nextPluginAppTry() time.Duration {
	s := a.pluginAppState()
	s.mu.Lock()
	defer s.mu.Unlock()
	next := pluginAppEvery
	for _, p := range s.apps {
		if p.want && p.run == nil && !p.failed {
			next = min(next, max(time.Until(p.retryAt), 10*time.Millisecond))
		}
	}
	return next
}

// sweepPluginApps brings the apps in line with the plugins that are on.
func (a *Agent) sweepPluginApps(ctx context.Context) {
	s := a.pluginAppState()
	on := map[string]PluginAppManifest{}
	manifests, _ := filepath.Glob(filepath.Join(a.pluginsDir(), "*", hooks.PluginManifest))
	for _, m := range manifests {
		dir := filepath.Dir(m)
		b, state, err := hooks.AllowedPluginManifest(dir)
		if err != nil || !state.Enabled {
			continue
		}
		if spec, ok := pluginAppOf(b); ok && spec.here() != nil {
			on[filepath.Base(dir)] = spec
		}
	}
	var open []*pluginApp
	s.mu.Lock()
	for id, p := range s.apps {
		if _, ok := on[id]; !ok {
			p.want, p.gone = false, true
			p.close()
			if p.run == nil && !p.opening {
				delete(s.apps, id)
			}
		}
	}
	off := s.readOff()
	for id, spec := range on {
		p := s.apps[id]
		if p == nil {
			p = &pluginApp{id: id, dir: filepath.Join(a.pluginsDir(), id), want: !slices.Contains(off, id)}
			s.apps[id] = p
		} else if p.gone {
			p.gone, p.want = false, p.want || !slices.Contains(off, id)
			p.fails, p.failed, p.err, p.retryAt = 0, false, "", time.Time{}
		}
		if !p.spec.same(spec) {
			p.spec, p.fails, p.failed, p.err, p.retryAt = spec, 0, false, "", time.Time{}
		}
		if p.run != nil && !p.run.spec.same(spec) {
			p.close() // opened again once it has gone
		}
		if p.want && p.run == nil && !p.failed && !time.Now().Before(p.retryAt) {
			p.opening = true
			open = append(open, p)
		}
	}
	s.mu.Unlock()
	for _, p := range open {
		a.openPluginApp(ctx, p)
	}
}

// openPluginApp opens p's app. Only the loop calls it, so there is never
// more than one of a plugin.
func (a *Agent) openPluginApp(ctx context.Context, p *pluginApp) {
	s := a.pluginAppState()
	launch := a.cfg.LaunchPluginApp
	if launch == nil {
		launch = launchPluginApp
	}
	s.mu.Lock()
	spec := p.spec
	s.mu.Unlock()
	proc, err := launch(p.id, p.dir, *spec.here())
	s.mu.Lock()
	p.opening = false
	if err != nil {
		p.err = err.Error()
		var refused errPluginAppRefused
		p.failure(time.Now(), errors.As(err, &refused))
		s.mu.Unlock()
		a.cfg.Log.Printf("plugin %s: its app did not open: %v", p.id, err)
		a.publish(Event{Type: EventPluginAppChanged, Data: map[string]any{"plugin": p.id}})
		return
	}
	run := &pluginAppRun{spec: spec, proc: proc, send: make(chan []byte, 64), started: time.Now()}
	p.run, p.err = run, ""
	// It may have been turned off, or the agent stopped, while it opened.
	if !p.want || ctx.Err() != nil {
		p.close()
	}
	s.mu.Unlock()
	a.cfg.Log.Printf("plugin %s: opened its app", p.id)
	a.publish(Event{Type: EventPluginAppChanged, Data: map[string]any{"plugin": p.id}})

	go func() {
		for {
			select {
			case line := <-run.send:
				if _, err := proc.In.Write(line); err != nil {
					// It reads nothing any more, or is gone.
					s.mu.Lock()
					run.close()
					s.mu.Unlock()
					return
				}
			case <-proc.Done:
				return
			}
		}
	}()
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		a.hearPluginApp(p.id, run)
	}()
	go func() {
		<-proc.Done
		// What it said last counts: that is where "quit" is.
		select {
		case <-heard:
		case <-time.After(time.Second):
		}
		s.mu.Lock()
		proc.In.Close()
		p.run = nil
		switch {
		case run.quit:
			p.want = false
		case !run.closing:
			if time.Since(run.started) > pluginAppHealthy {
				p.fails = 0
			}
			p.err = "it stopped by itself"
			p.failure(time.Now(), false)
		}
		s.mu.Unlock()
		a.cfg.Log.Printf("plugin %s: its app closed", p.id)
		a.publish(Event{Type: EventPluginAppChanged, Data: map[string]any{"plugin": p.id}})
		a.wakePluginApps()
	}()
}

// failure notes that the app did not stay up. Held under the lock.
func (p *pluginApp) failure(now time.Time, final bool) {
	p.fails++
	p.failed = final || p.fails >= pluginAppFailures
	p.retryAt = now.Add(pluginAppBackoff * time.Duration(p.fails))
}

// close asks the app to quit. Held under the lock.
func (p *pluginApp) close() {
	if p.run != nil {
		p.run.close()
	}
}

func (r *pluginAppRun) close() {
	if r.closing {
		return
	}
	r.closing = true
	r.proc.In.Close()
	go func() {
		select {
		case <-r.proc.Done:
		case <-time.After(pluginAppQuitWait):
			r.proc.Kill()
		}
	}()
}

// hearPluginApp reads what an app says until it ends.
func (a *Agent) hearPluginApp(id string, run *pluginAppRun) {
	s := a.pluginAppState()
	in := bufio.NewScanner(run.proc.Out)
	in.Buffer(make([]byte, 0, 4096), pluginAppLine)
	var second time.Time
	said := 0
	for in.Scan() {
		var m struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		// An app may print other things: only its objects count.
		if json.Unmarshal(in.Bytes(), &m) != nil || m.Type == "" {
			continue
		}
		if m.Type == "quit" {
			s.mu.Lock()
			run.quit = true
			s.mu.Unlock()
			continue
		}
		if now := time.Now(); now.Sub(second) >= time.Second {
			second, said = now, 0
		}
		if said++; said > pluginAppRate {
			continue
		}
		data := map[string]any{"plugin": id, "message": m.Type}
		if len(m.Data) > 0 {
			data["data"] = m.Data
		}
		a.publish(Event{Type: EventPluginAppMessage, Data: data})
	}
	// A line too long ends the reading. Nobody would empty the pipe then.
	if in.Err() != nil {
		s.mu.Lock()
		run.close()
		s.mu.Unlock()
	}
}

// feedPluginApps hands each event to the apps that asked for it.
func (a *Agent) feedPluginApps(ctx context.Context) {
	cur := a.bus.SubscribeFrom(-1).Named("plugin apps")
	defer cur.Close()
	s := a.pluginAppState()
	for {
		e, err := cur.Next(ctx)
		if err != nil {
			return
		}
		// Never what apps themselves say, or two could set each other off.
		if strings.HasPrefix(e.Type, "plugin.app.") {
			continue
		}
		var line []byte
		s.mu.Lock()
		for _, p := range s.apps {
			if p.run == nil || !p.spec.hears(e) {
				continue
			}
			if line == nil {
				b, err := json.Marshal(e)
				if err != nil || len(b) >= pluginAppLine {
					break
				}
				line = append(b, '\n')
			}
			p.run.post(line)
		}
		s.mu.Unlock()
	}
}

// post queues a line for the app. One that is behind misses it.
func (r *pluginAppRun) post(line []byte) bool {
	if r.closing {
		return false
	}
	select {
	case r.send <- line:
		return true
	default:
		return false
	}
}

func (m PluginAppManifest) hears(e Event) bool {
	return slices.ContainsFunc(m.Events, func(on string) bool { return hooks.Matches(hooks.Hook{On: on, Run: "-"}, e) })
}

func (m PluginAppManifest) same(o PluginAppManifest) bool {
	a, _ := json.Marshal(m)
	b, _ := json.Marshal(o)
	return bytes.Equal(a, b)
}

// here is the app for this computer, or nil.
func (m PluginAppManifest) here() *PluginAppBuild {
	if runtime.GOOS == "darwin" || pluginAppAnywhere {
		return m.MacOS
	}
	return nil
}

// pluginAppAnywhere has tests treat every computer as a Mac.
var pluginAppAnywhere bool

// pluginAppOf is the app a plugin's manifest names, if it names one.
func pluginAppOf(manifest []byte) (PluginAppManifest, bool) {
	var doc struct {
		App *PluginAppManifest `json:"app"`
	}
	if json.Unmarshal(manifest, &doc) != nil || doc.App == nil {
		return PluginAppManifest{}, false
	}
	return *doc.App, true
}

var pluginAppSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

// checkPluginAppFile checks an app's main executable, exe within the bundle,
// against the manifest. It is read from inside the plugin's folder only.
func checkPluginAppFile(dir string, b PluginAppBuild, exe string) error {
	if !pluginAppSHA.MatchString(b.SHA256) {
		return errPluginAppRefused{errors.New("its manifest needs the sha256 of the app's main executable, in hex")}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(path.Join(b.Path, exe)))
	if err != nil {
		return errPluginAppRefused{fmt.Errorf("%s is not in the plugin's folder, or not whole", b.Path)}
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != b.SHA256 {
		return errPluginAppRefused{fmt.Errorf("%s is not the app the plugin was allowed with", b.Path)}
	}
	return nil
}

// pluginAppPath checks that an app's path is a .app inside the plugin's folder.
func pluginAppPath(p string) error {
	if p == "" || path.IsAbs(p) || strings.Contains(p, `\`) || slices.Contains(strings.Split(p, "/"), "..") || path.Ext(path.Clean(p)) != ".app" {
		return errPluginAppRefused{errors.New("its manifest needs the path of a .app inside the plugin's folder")}
	}
	return nil
}

// plugin-apps.json holds the plugins whose app does not open with Shipyard.
type pluginAppsDoc struct {
	Off []string `json:"off"`
}

// readOff is held under the lock.
func (s *pluginApps) readOff() []string {
	var doc pluginAppsDoc
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &doc)
	}
	return doc.Off
}

func (s *pluginApps) setAuto(id string, auto bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	off := slices.DeleteFunc(s.readOff(), func(o string) bool { return o == id })
	if !auto {
		off = append(off, id)
	}
	b, err := json.MarshalIndent(pluginAppsDoc{Off: off}, "", "  ")
	if err != nil {
		return err
	}
	return statefile.Write(s.path, append(b, '\n'))
}

// pluginAppStatus is the state of a plugin's app. on is whether the plugin is.
func (a *Agent) pluginAppStatus(id string) (st PluginAppStatus, on bool, err error) {
	b, state, err := hooks.AllowedPluginManifest(filepath.Join(a.pluginsDir(), id))
	if err != nil {
		return st, false, err
	}
	st = PluginAppStatus{Plugin: id, State: PluginAppNone}
	spec, ok := pluginAppOf(b)
	if !ok {
		return st, state.Enabled, nil
	}
	s := a.pluginAppState()
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Name, st.Auto = spec.Name, !slices.Contains(s.readOff(), id)
	if spec.here() == nil {
		st.State = PluginAppUnsupported
		return st, state.Enabled, nil
	}
	st.State = PluginAppOff
	if p := s.apps[id]; p != nil {
		switch {
		case p.run != nil && !p.run.closing:
			st.State = PluginAppRunning
		case p.want && p.failed:
			st.State, st.Error = PluginAppFailed, p.err
		case p.want:
			st.State = PluginAppStarting
		}
	}
	return st, state.Enabled, nil
}

// pluginAppRoutes are a plugin's app on this computer. pluginToolRoutes adds them.
func (a *Agent) pluginAppRoutes(mux *http.ServeMux) {
	// known answers for a plugin that is not there, or has no app here to
	// act on, and is then false.
	known := func(w http.ResponseWriter, r *http.Request, act bool) (PluginAppStatus, bool) {
		id := r.PathValue("id")
		if strings.ContainsAny(id, `/\`) || strings.HasPrefix(id, ".") {
			writeError(w, http.StatusNotFound, "no such plugin")
			return PluginAppStatus{}, false
		}
		st, on, err := a.pluginAppStatus(id)
		switch {
		case err != nil:
			writeError(w, http.StatusNotFound, "no such plugin")
			return st, false
		case act && st.State == PluginAppNone:
			writeCoded(w, http.StatusConflict, id+" has no app", "app_none")
			return st, false
		case act && st.State == PluginAppUnsupported:
			writeCoded(w, http.StatusConflict, id+" has no app for this computer", "app_unsupported")
			return st, false
		case act && !on:
			writeCoded(w, http.StatusConflict, id+" is off; turn it on first", "plugin_off")
			return st, false
		}
		return st, true
	}
	mux.HandleFunc("GET /v1/plugins/{id}/app", func(w http.ResponseWriter, r *http.Request) {
		if st, ok := known(w, r, false); ok {
			writeJSON(w, http.StatusOK, st)
		}
	})
	// {"running"} opens or quits it now; {"auto"} is whether it opens with
	// Shipyard.
	mux.HandleFunc("PUT /v1/plugins/{id}/app", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Running *bool `json:"running"`
			Auto    *bool `json:"auto"`
		}
		if !decodeBody(w, r, &req) {
			return
		}
		if req.Running == nil && req.Auto == nil {
			writeError(w, http.StatusBadRequest, "send running or auto")
			return
		}
		st, ok := known(w, r, true)
		if !ok {
			return
		}
		if req.Auto != nil {
			if err := a.pluginAppState().setAuto(st.Plugin, *req.Auto); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		if req.Running != nil {
			a.runPluginApp(r.Context(), st.Plugin, *req.Running)
		}
		if st, ok = known(w, r, false); ok {
			writeJSON(w, http.StatusOK, st)
		}
	})
	// The plugin's own word to its app: {"type":"plugin.message","data":…}
	// on the app's stdin.
	mux.HandleFunc("POST /v1/plugins/{id}/app/message", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Data json.RawMessage `json:"data"`
		}
		if !decodeBody(w, r, &req) {
			return
		}
		st, ok := known(w, r, true)
		if !ok {
			return
		}
		line, err := json.Marshal(map[string]any{"type": "plugin.message", "data": req.Data})
		if err != nil || len(line) >= pluginAppLine {
			writeError(w, http.StatusBadRequest, "a message is JSON of at most 64 KB")
			return
		}
		s := a.pluginAppState()
		s.mu.Lock()
		p := s.apps[st.Plugin]
		sent := p != nil && p.run != nil && p.run.post(append(line, '\n'))
		s.mu.Unlock()
		if !sent {
			writeCoded(w, http.StatusConflict, st.Plugin+"'s app is not running", "app_off")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// runPluginApp opens or quits an app, and waits a moment for it to have.
func (a *Agent) runPluginApp(ctx context.Context, id string, run bool) {
	s := a.pluginAppState()
	s.mu.Lock()
	p := s.apps[id]
	if p == nil { // allowed a moment ago: the loop has not seen it yet
		p = &pluginApp{id: id, dir: filepath.Join(a.pluginsDir(), id)}
		s.apps[id] = p
	}
	p.want = run
	if run {
		p.fails, p.failed, p.err, p.retryAt = 0, false, "", time.Time{}
	} else {
		p.close()
	}
	s.mu.Unlock()
	a.wakePluginApps()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		s.mu.Lock()
		done := p.run == nil && !p.opening
		if run {
			done = p.failed || !p.want || p.run != nil && !p.run.closing
		}
		s.mu.Unlock()
		if done {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(50 * time.Millisecond):
		}
	}
}
