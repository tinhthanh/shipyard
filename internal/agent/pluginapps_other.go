//go:build !darwin

package agent

import "errors"

// A plugin's app is a Mac's for now (pluginapps_darwin.go).
func launchPluginApp(id, dir string, b PluginAppBuild) (*PluginAppProcess, error) {
	return nil, errPluginAppRefused{errors.New("plugins' apps run on macOS only")}
}
