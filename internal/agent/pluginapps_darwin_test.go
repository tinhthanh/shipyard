package agent

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A bundle that was changed, or that nobody signed, is refused before
// anything opens. (Opening one needs a screen: BERTH_TEST_APP below.)
func TestAChangedAppIsNotOpened(t *testing.T) {
	dir := t.TempDir()
	bundle := filepath.Join(dir, "Pet.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "Pet")
	write(t, filepath.Join(bundle, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>test.acme.pet</string><key>CFBundleExecutable</key><string>Pet</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>`)
	write(t, filepath.Join(bundle, "Contents", "Resources", "face.txt"), "a cat")
	b, err := os.ReadFile("/usr/bin/true")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--sign", "-", bundle).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v: %s", err, out)
	}
	b, _ = os.ReadFile(exe)
	write(t, filepath.Join(bundle, "Contents", "Resources", "face.txt"), "not a cat")
	var refused errPluginAppRefused
	if _, err := launchPluginApp("acme", dir, PluginAppBuild{Path: "Pet.app", SHA256: sum(string(b))}); !errors.As(err, &refused) {
		t.Fatalf("a bundle changed after it was signed: %v", err)
	}
}

// With BERTH_TEST_APP, a folder with a signed Probe.app that repeats its
// stdin as {"type":"heard"} lines and quits when it ends.
func TestOpeningARealApp(t *testing.T) {
	dir := os.Getenv("BERTH_TEST_APP")
	if dir == "" {
		t.Skip("BERTH_TEST_APP is not set")
	}
	b, err := os.ReadFile(filepath.Join(dir, "Probe.app", "Contents", "MacOS", "Probe"))
	if err != nil {
		t.Fatal(err)
	}
	for _, how := range []string{"ends with its stdin", "is ended"} {
		p, err := launchPluginApp("acme", dir, PluginAppBuild{Path: "Probe.app", SHA256: sum(string(b))})
		if err != nil {
			t.Fatal(err)
		}
		said := make(chan string, 16)
		go func() {
			defer close(said)
			for in := bufio.NewScanner(p.Out); in.Scan(); {
				said <- in.Text()
			}
		}()
		if how == "ends with its stdin" {
			t.Log(<-said)
			p.In.Write([]byte("one\n"))
			if got := <-said; got != "got one" {
				t.Fatalf("it said %q", got)
			}
			p.In.Close()
		} else {
			<-said
			p.Kill()
		}
		select {
		case <-p.Done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: it is still open", how)
		}
		for range said {
		}
	}
}
