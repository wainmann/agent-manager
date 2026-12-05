//go:build android

package sysstat

import "testing"

func TestSampleDiskResolvesRootToHomeOnAndroid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	origSampler := androidDiskSampler
	t.Cleanup(func() { androidDiskSampler = origSampler })

	var sampled []string
	androidDiskSampler = func(_ *Snapshot, path string) {
		sampled = append(sampled, path)
	}

	var snap Snapshot
	sampleDisk(&snap, "/")
	sampleDisk(&snap, "")
	sampleDisk(&snap, "/custom/path")

	want := []string{home, home, "/custom/path"}
	if len(sampled) != len(want) {
		t.Fatalf("sampled %d paths (%v), want %v", len(sampled), sampled, want)
	}
	for i := range want {
		if sampled[i] != want[i] {
			t.Errorf("call %d sampled %q, want %q", i, sampled[i], want[i])
		}
	}
}
