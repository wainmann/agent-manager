//go:build !darwin && !android

package sysstat

func sampleDisk(snap *Snapshot, diskPath string) {
	sampleDiskFallback(snap, diskPath)
}
