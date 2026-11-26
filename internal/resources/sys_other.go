//go:build !linux

package resources

import "runtime"

// nvn targets Linux only; these fallbacks keep the package buildable
// elsewhere for development tools.

func affinity() (int, error) { return runtime.NumCPU(), nil }

func rlimit(int) (uint64, error) { return Unlimited, nil }

const (
	resourceAS  = 9
	resourceRSS = 5
)
