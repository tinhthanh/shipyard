package agent

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cosscom/shipyard/internal/hooks"
)

// Set once, before any agent runs: loops of agents that have stopped may
// still read them.
func init() {
	pluginAppAnywhere, pluginAppQuitWait, pluginAppBackoff = true, 200*time.Millisecond, 20*time.Millisecond
}

// fakeApp is a plugin's app as the agent sees one: two pipes and an end.
type fakeApp struct {
	id    string
	build PluginAppBuild
	out   *io.PipeWriter
	done  chan struct{}
	once  sync.Once
	mu    sync.Mutex
	lines []string
	killed bool
}

func (f *fakeApp) end() {
	f.once.Do(func() {
		f.out.Close()
		close(f.done)
	})
}

func (f *fakeApp) say(line string) { io.WriteString(f.out, line+"\n") }

func (f *fakeApp) heard(what string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Contains(strings.Join(f.lines, "\n"), what)
}

func (f *fakeApp) running() bool {
	select {
	case <-f.done:
		return false
	default:
		return true
	}
}

// fakeApps opens them.
type fakeApps struct {
	mu   sync.Mutex
	apps []*fakeApp
	err  error
	// deaf: they do not quit when their stdin ends.
	deaf bool
}

func (s *fakeApps) launch(id, dir string, b PluginAppBuild) (*PluginAppProcess, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	f := &fakeApp{id: id, build: b, out: outW, done: make(chan struct{})}
	deaf := s.deaf
	s.apps = append(s.apps, f)
	go func() {
		in := bufio.NewScanner(inR)
		for in.Scan() {
			f.mu.Lock()
			f.lines = append(f.lines, in.Text())
			f.mu.Unlock()
		}
		if !deaf {
			f.end()
		}
	}()
	return &PluginAppProcess{In: inW, Out: outR, Done: f.done, Kill: func() {
		f.mu.Lock()
		f.killed = true
		f.mu.Unlock()
		f.end()
	}}, nil
}

func (s *fakeApps) opened() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.apps)
}

func (s *fakeApps) last() *fakeApp {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.apps) == 0 {
		return nil
	}
	return s.apps[len(s.apps)-1]
}

type appsRig struct {
	*fakeApps
	agent  *runningAgent
	token  string
	plugin string
}

func newAppsRig(t *testing.T, before func(dir string)) *appsRig {
	t.Helper()
	dir := t.TempDir()
	r := &appsRig{fakeApps: &fakeApps{}, plugin: filepath.Join(dir, "user", "plugins", "acme")}
	if before != nil {
		before(r.plugin)
	}
	r.agent = startAgentConfig(t, dir, &fakeNetworks{}, func(c *Config) { c.LaunchPluginApp = r.launch })
	r.token = uiToken(t, r.agent)
	return r
}

func appPlugin(t *testing.T, dir, sha string) {
	t.Helper()
	write(t, filepath.Join(dir, hooks.PluginManifest), fmt.Sprintf(
		`{"name":"Acme","version":"1.0.0","app":{"name":"Acme Pet","macos":{"path":"Acme Pet.app","sha256":%q},"events":["agent.waiting","hooks.*"]}}`, sha))
}

func (r *appsRig) call(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, "http://"+r.agent.ui+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+r.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (r *appsRig) status(t *testing.T) PluginAppStatus {
	t.Helper()
	code, body := r.call(t, "GET", "/v1/plugins/acme/app", "")
	if code != 200 {
		t.Fatalf("status: %d %s", code, body)
	}
	var st PluginAppStatus
	json.Unmarshal([]byte(body), &st)
	return st
}

func (r *appsRig) enable(t *testing.T) {
	t.Helper()
	h, err := hooks.PluginHash(r.plugin)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := r.call(t, "POST", "/v1/plugins/acme/enable", `{"hash":"`+h+`"}`); code != 200 {
		t.Fatalf("enable: %d %s", code, body)
	}
}

func (r *appsRig) isState(t *testing.T, want string) {
	t.Helper()
	eventually(t, "state "+want, func() bool { return r.status(t).State == want })
}

func TestAPluginsAppOpensWithTheAgentAndClosesWithIt(t *testing.T) {
	r := newAppsRig(t, func(dir string) { appPlugin(t, dir, "aa"); allowPlugin(t, dir) })
	r.isState(t, PluginAppRunning)
	if st := r.status(t); st.Name != "Acme Pet" || !st.Auto {
		t.Fatalf("status: %+v", st)
	}
	app := r.last()
	if app.id != "acme" || app.build.Path != "Acme Pet.app" {
		t.Fatalf("opened %+v", app.build)
	}
	r.agent.stop()
	eventually(t, "the app to close with the agent", func() bool { return !app.running() })
}

func TestAPluginsAppFollowsItsPlugin(t *testing.T) {
	r := newAppsRig(t, func(dir string) { appPlugin(t, dir, "aa") })
	// Not allowed: it is not opened, and cannot be.
	if code, body := r.call(t, "PUT", "/v1/plugins/acme/app", `{"running":true}`); code != 409 || !strings.Contains(body, "plugin_off") {
		t.Fatalf("opening the app of a plugin that is off: %d %s", code, body)
	}
	if r.opened() != 0 {
		t.Fatal("the app of a plugin nobody allowed was opened")
	}
	r.enable(t)
	r.isState(t, PluginAppRunning)

	// Another app in its place: off with the plugin until that is allowed.
	first := r.last()
	appPlugin(t, r.plugin, "bb")
	r.call(t, "GET", "/v1/plugins", "")
	eventually(t, "the old app to close", func() bool { return !first.running() })
	if r.opened() != 1 {
		t.Fatal("an app nobody allowed was opened")
	}
	r.enable(t)
	eventually(t, "the new app", func() bool { return r.opened() == 2 && r.last().build.SHA256 == "bb" })
	r.isState(t, PluginAppRunning)

	if code, body := r.call(t, "POST", "/v1/plugins/acme/disable", ""); code != 200 {
		t.Fatalf("disable: %d %s", code, body)
	}
	eventually(t, "the app to close with its plugin", func() bool { return !r.last().running() })
	// Turned on again at once, it opens again.
	r.enable(t)
	eventually(t, "it to open again", func() bool { return r.opened() == 3 })
	r.isState(t, PluginAppRunning)

	os.RemoveAll(r.plugin)
	r.call(t, "GET", "/v1/plugins", "")
	eventually(t, "the app to close when its folder goes", func() bool { return !r.last().running() })
}

func TestAPluginsAppThePersonQuitStaysClosed(t *testing.T) {
	r := newAppsRig(t, func(dir string) { appPlugin(t, dir, "aa"); allowPlugin(t, dir) })
	r.isState(t, PluginAppRunning)
	r.last().say(`{"type":"quit"}`)
	r.last().end()
	r.isState(t, PluginAppOff)
	r.call(t, "GET", "/v1/plugins", "")
	time.Sleep(150 * time.Millisecond)
	if r.opened() != 1 {
		t.Fatal("it was opened again")
	}
	// Until asked for.
	if code, body := r.call(t, "PUT", "/v1/plugins/acme/app", `{"running":true}`); code != 200 || !strings.Contains(body, `"running"`) {
		t.Fatalf("open: %d %s", code, body)
	}
	if code, body := r.call(t, "PUT", "/v1/plugins/acme/app", `{"running":false}`); code != 200 || !strings.Contains(body, `"off"`) {
		t.Fatalf("quit: %d %s", code, body)
	}
}

func TestAPluginsAppThatCrashesIsOpenedAgainThenGivenUp(t *testing.T) {
	r := newAppsRig(t, func(dir string) { appPlugin(t, dir, "aa"); allowPlugin(t, dir) })
	for n := 1; n <= 3; n++ {
		eventually(t, fmt.Sprintf("opening %d", n), func() bool { return r.opened() == n && r.status(t).State == PluginAppRunning })
		r.last().end()
	}
	r.isState(t, PluginAppFailed)
	time.Sleep(150 * time.Millisecond)
	if r.opened() != 3 || r.status(t).Error == "" {
		t.Fatalf("opened %d times, %+v", r.opened(), r.status(t))
	}
	r.call(t, "PUT", "/v1/plugins/acme/app", `{"running":true}`)
	r.isState(t, PluginAppRunning)
}

func TestAPluginsAppThatIsRefusedIsNotTriedAgain(t *testing.T) {
	r := newAppsRig(t, func(dir string) { appPlugin(t, dir, "aa") })
	r.fakeApps.mu.Lock()
	r.err = errPluginAppRefused{errors.New("not the app it was allowed with")}
	r.fakeApps.mu.Unlock()
	r.enable(t)
	r.isState(t, PluginAppFailed)
	if st := r.status(t); !strings.Contains(st.Error, "allowed with") {
		t.Fatalf("status: %+v", st)
	}
}

func TestAPluginsAppCanStayClosedWhenShipyardStarts(t *testing.T) {
	r := newAppsRig(t, func(dir string) {
		appPlugin(t, dir, "aa")
		allowPlugin(t, dir)
		write(t, filepath.Join(dir, "..", "..", "..", "plugin-apps.json"), `{"off":["acme"]}`)
	})
	r.call(t, "GET", "/v1/plugins", "")
	time.Sleep(100 * time.Millisecond)
	if st := r.status(t); r.opened() != 0 || st.Auto || st.State != PluginAppOff {
		t.Fatalf("opened %d, %+v", r.opened(), st)
	}
	if code, body := r.call(t, "PUT", "/v1/plugins/acme/app", `{"auto":true}`); code != 200 || !strings.Contains(body, `"auto":true`) {
		t.Fatalf("auto: %d %s", code, body)
	}
}

func TestAPluginsAppHearsItsEventsAndIsHeard(t *testing.T) {
	r := newAppsRig(t, func(dir string) { appPlugin(t, dir, "aa"); allowPlugin(t, dir) })
	r.isState(t, PluginAppRunning)
	app := r.last()

	// An event it asked for, and not the others.
	eventually(t, "an event", func() bool {
		r.call(t, "PUT", "/v1/hooks", `{"hooks":[]}`)
		return app.heard(`"type":"hooks.changed"`)
	})
	if app.heard("plugin.app") || app.heard("laptop.started") {
		t.Fatalf("it heard what it did not ask for: %v", app.lines)
	}

	// Its plugin's word.
	if code, body := r.call(t, "POST", "/v1/plugins/acme/app/message", `{"data":{"trick":"purr"}}`); code != 204 {
		t.Fatalf("message: %d %s", code, body)
	}
	eventually(t, "the plugin's message", func() bool { return app.heard(`{"data":{"trick":"purr"},"type":"plugin.message"}`) })

	// And what it says becomes an event; noise does not.
	req, _ := http.NewRequest("GET", "http://"+r.agent.ui+"/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+r.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got := make(chan string, 1)
	go func() {
		in := bufio.NewScanner(resp.Body)
		for in.Scan() {
			if strings.Contains(in.Text(), EventPluginAppMessage) {
				got <- in.Text()
				return
			}
		}
	}()
	deadline := time.After(5 * time.Second)
	for {
		app.say("hello from a log line")
		app.say(`{"type":"petted","data":{"times":2}}`)
		select {
		case line := <-got:
			if !strings.Contains(line, `"message":"petted"`) || !strings.Contains(line, `"times":2`) || !strings.Contains(line, `"plugin":"acme"`) {
				t.Fatalf("event: %s", line)
			}
			return
		case <-time.After(100 * time.Millisecond):
		case <-deadline:
			t.Fatal("what the app said never became an event")
		}
	}
}

func TestAPluginsAppThatDoesNotQuitIsEnded(t *testing.T) {
	r := newAppsRig(t, func(dir string) { appPlugin(t, dir, "aa") })
	r.fakeApps.mu.Lock()
	r.deaf = true
	r.fakeApps.mu.Unlock()
	r.enable(t)
	r.isState(t, PluginAppRunning)
	r.call(t, "PUT", "/v1/plugins/acme/app", `{"running":false}`)
	app := r.last()
	app.mu.Lock()
	defer app.mu.Unlock()
	if !app.killed || app.running() {
		t.Fatal("it is still there")
	}
}

func TestAPluginWithoutAnAppSaysSo(t *testing.T) {
	r := newAppsRig(t, func(dir string) {
		write(t, filepath.Join(dir, hooks.PluginManifest), `{"name":"Acme","version":"1.0.0"}`)
	})
	if st := r.status(t); st.State != PluginAppNone {
		t.Fatalf("status: %+v", st)
	}
	if code, _ := r.call(t, "PUT", "/v1/plugins/acme/app", `{"running":true}`); code != 409 {
		t.Fatalf("opening none: %d", code)
	}
	if code, _ := r.call(t, "GET", "/v1/plugins/other/app", ""); code != 404 {
		t.Fatalf("a plugin that is not there: %d", code)
	}
}

func TestAPluginAppIsCheckedAgainstItsManifest(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Pet.app", "Contents", "MacOS", "Pet"), "the app")
	exe := "Contents/MacOS/Pet"
	if err := checkPluginAppFile(dir, PluginAppBuild{Path: "Pet.app", SHA256: sum("the app")}, exe); err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{"", "abc", sum("another")} {
		var refused errPluginAppRefused
		if err := checkPluginAppFile(dir, PluginAppBuild{Path: "Pet.app", SHA256: sha}, exe); !errors.As(err, &refused) {
			t.Errorf("sha256 %q: %v", sha, err)
		}
	}
	for _, p := range []string{"", "/Applications/Pet.app", "../Pet.app", "a/../../Pet.app", "Pet", `..\Pet.app`} {
		if pluginAppPath(p) == nil {
			t.Errorf("path %q was taken", p)
		}
	}
	if err := pluginAppPath("build/Mac Pet.app"); err != nil {
		t.Error(err)
	}
}
