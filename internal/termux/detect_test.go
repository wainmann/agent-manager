package termux

import (
	"os"
	"path/filepath"
	"testing"
)

func stubSeams(t *testing.T, env map[string]string) {
	t.Helper()
	origGetenv, origStat := getenv, stat
	t.Cleanup(func() {
		getenv, stat = origGetenv, origStat
	})
	getenv = func(key string) string { return env[key] }
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{name: "no markers", env: nil, want: false},
		{name: "termux version env", env: map[string]string{"TERMUX_VERSION": "0.118.3"}, want: true},
		{name: "termux prefix env", env: map[string]string{"PREFIX": "/data/data/com.termux/files/usr"}, want: true},
		{name: "non-termux prefix", env: map[string]string{"PREFIX": "/usr/local"}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubSeams(t, tc.env)
			if got := Detect(); got != tc.want {
				t.Fatalf("Detect() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCacheDirResolvesSiblingCacheDirectory(t *testing.T) {
	appDir := t.TempDir()
	prefix := filepath.Join(appDir, "files", "usr")
	cache := filepath.Join(appDir, "cache")
	if err := os.MkdirAll(prefix, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	stubSeams(t, map[string]string{"TERMUX_VERSION": "0.118.3", "PREFIX": prefix})
	if got := CacheDir(); got != cache {
		t.Fatalf("CacheDir() = %q, want %q", got, cache)
	}
}

func TestTmuxSocketDirUsesPrefixVarRunWhenPresent(t *testing.T) {
	prefix := t.TempDir()
	varRun := filepath.Join(prefix, "var", "run")
	if err := os.MkdirAll(varRun, 0o700); err != nil {
		t.Fatal(err)
	}
	stubSeams(t, map[string]string{"TERMUX_VERSION": "0.118.3", "PREFIX": prefix})
	if got := TmuxSocketDir(); got != varRun {
		t.Fatalf("TmuxSocketDir() = %q, want %q", got, varRun)
	}
}

func TestTmuxSocketDirFallsBackToTempDirWithoutVarRun(t *testing.T) {
	stubSeams(t, map[string]string{"TERMUX_VERSION": "0.118.3", "PREFIX": filepath.Join(t.TempDir(), "missing")})
	if got, want := TmuxSocketDir(), os.TempDir(); got != want {
		t.Fatalf("TmuxSocketDir() = %q, want %q", got, want)
	}
}

func TestTmuxSocketDirIsEmptyOutsideTermux(t *testing.T) {
	stubSeams(t, nil)
	if got := TmuxSocketDir(); got != "" {
		t.Fatalf("TmuxSocketDir() = %q, want empty", got)
	}
}
