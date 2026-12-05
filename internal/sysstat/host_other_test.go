//go:build !linux || android

package sysstat

import "testing"

func disableHostSampling(*testing.T) {}
