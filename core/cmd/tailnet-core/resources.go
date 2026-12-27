package main

import (
	"runtime/debug"
	"strings"
)

const defaultMemoryLimit int64 = 512 << 20

func applyDefaultMemoryLimit(lookupEnv func(string) (string, bool), setLimit func(int64) int64, logf func(string, ...any)) bool {
	if value, ok := lookupEnv("GOMEMLIMIT"); ok && strings.TrimSpace(value) != "" {
		if logf != nil {
			logf("tailnet-core: GOMEMLIMIT is set; using the configured runtime memory limit")
		}
		return false
	}
	if setLimit == nil {
		setLimit = debug.SetMemoryLimit
	}
	previous := setLimit(defaultMemoryLimit)
	if logf != nil {
		logf("tailnet-core: GOMEMLIMIT is not set; applying default memory limit of 512 MiB (previous limit %d bytes)", previous)
	}
	return true
}
