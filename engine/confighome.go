package engine

import (
	"os"
	"path/filepath"
)

// userConfigDir resolves the platform configuration root while honoring an
// explicitly exported XDG_CONFIG_HOME. The Go standard library ignores XDG on
// darwin and windows, which silently defeats test isolation that sets
// XDG_CONFIG_HOME and pushes callers on those platforms onto the real user
// profile. Honoring the variable when the caller set it keeps hermetic tests
// hermetic everywhere without changing default production locations.
func userConfigDir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return dir, nil
	}
	return os.UserConfigDir()
}

// userCacheDir mirrors userConfigDir for XDG_CACHE_HOME.
func userCacheDir() (string, error) {
	if dir := os.Getenv("XDG_CACHE_HOME"); filepath.IsAbs(dir) {
		return dir, nil
	}
	return os.UserCacheDir()
}
