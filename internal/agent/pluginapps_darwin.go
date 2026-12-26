package agent

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// launchPluginApp opens a plugin's app the way the Dock does, through
// open(1), rather than as the agent's child: macOS then asks for, and
// remembers, permissions (Accessibility, say) under the app's own name and
// not the agent's. Its stdin and stdout are two named pipes.
func launchPluginApp(id, dir string, b PluginAppBuild) (*PluginAppProcess, error) {
	if err := pluginAppPath(b.Path); err != nil {
		return nil, err
	}
	bundle := filepath.Join(dir, filepath.FromSlash(b.Path))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", "CFBundleExecutable", "raw", "-o", "-", filepath.Join(bundle, "Contents", "Info.plist")).Output()
	name := strings.TrimSpace(string(out))
	if err != nil || name == "" || strings.Contains(name, "/") {
		return nil, errPluginAppRefused{fmt.Errorf("%s is not in the plugin's folder, or not whole", b.Path)}
	}
	if err := checkPluginAppFile(dir, b, path.Join("Contents", "MacOS", name)); err != nil {
		return nil, err
	}
	if err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", bundle).Run(); err != nil {
		return nil, errPluginAppRefused{fmt.Errorf("%s was changed after it was signed, or never was", b.Path)}
	}

	pipes, err := os.MkdirTemp("", "berth-app-")
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*PluginAppProcess, error) {
		os.RemoveAll(pipes)
		return nil, err
	}
	in, err := pluginAppPipe(filepath.Join(pipes, "in"))
	if err != nil {
		return fail(err)
	}
	from, err := pluginAppPipe(filepath.Join(pipes, "out"))
	if err != nil {
		in.Close()
		return fail(err)
	}
	// The argument is how to find this very one, should it not quit.
	mark := "--berth-app=" + strings.ToLower(rand.Text())
	// -n: one already open would not get the pipes. -W: open lasts as long
	// as the app does.
	cmd := exec.Command("/usr/bin/open", "-g", "-n", "-W", "--stdin", in.Name(), "--stdout", from.Name(), "--env", "BERTH_PLUGIN_APP="+id, bundle, "--args", mark)
	var said strings.Builder
	cmd.Stderr = &said
	if err := cmd.Start(); err != nil {
		in.Close()
		from.Close()
		return fail(err)
	}
	done := make(chan struct{})
	var exit error
	go func() {
		exit = cmd.Wait()
		// The agent holds both ends of the pipe, so the app's going does
		// not end the reading: this does, once what it said is read.
		from.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		os.RemoveAll(pipes)
		close(done)
	}()
	// open fails at once when there is nothing to open or no screen to
	// open it on.
	select {
	case <-done:
		if exit != nil {
			in.Close()
			from.Close()
			msg := strings.TrimSpace(said.String())
			if msg == "" {
				msg = exit.Error()
			}
			return nil, errors.New(msg)
		}
	case <-time.After(500 * time.Millisecond):
	}
	return &PluginAppProcess{In: pluginAppWriter{in}, Out: from, Done: done, Kill: func() { killPluginApp(mark) }}, nil
}

// pluginAppPipe makes a named pipe and opens it both ways, which does not
// wait for the app to open its end.
func pluginAppPipe(name string) (*os.File, error) {
	if err := syscall.Mkfifo(name, 0o600); err != nil {
		return nil, err
	}
	// Not os.OpenFile, which on a Mac does not wait for a pipe's data but
	// fails to read it (golang.org/issue/24164). What that is about, the
	// other end closing, does not come up: this holds both.
	fd, err := syscall.Open(name, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}

// pluginAppWriter gives up on an app that reads nothing.
type pluginAppWriter struct{ *os.File }

func (w pluginAppWriter) Write(b []byte) (int, error) {
	w.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return w.File.Write(b)
}

func killPluginApp(mark string) {
	out, err := exec.Command("/bin/ps", "-axww", "-o", "pid=,args=").Output()
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		pid, args, _ := strings.Cut(strings.TrimSpace(line), " ")
		// open(1) has the mark in its arguments too, and ends with the app.
		if !strings.HasSuffix(args, " "+mark) || strings.HasPrefix(strings.TrimSpace(args), "/usr/bin/open ") {
			continue
		}
		if n, err := strconv.Atoi(pid); err == nil {
			syscall.Kill(n, syscall.SIGKILL)
		}
	}
}
