//go:build !linux

package atomicfile

import "os"

func publishExclusive(src, dst string) error {
	return os.Link(src, dst)
}
