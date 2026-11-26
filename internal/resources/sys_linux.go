package resources

import (
	"math/bits"
	"runtime"
	"syscall"
	"unsafe"
)

// rlimitRSS is RLIMIT_RSS on Linux for amd64 and arm64 (not exported by the
// syscall package).
const rlimitRSS = 5

// affinity counts the CPUs in the affinity mask of the calling thread group.
func affinity() (int, error) {
	var mask [1024]uint64 // 65,536 CPUs
	_, _, errno := syscall.RawSyscall(syscall.SYS_SCHED_GETAFFINITY, 0,
		uintptr(len(mask)*8), uintptr(unsafe.Pointer(&mask[0])))
	if errno != 0 {
		return runtime.NumCPU(), nil
	}
	n := 0
	for _, w := range mask {
		n += bits.OnesCount64(w)
	}
	if n == 0 {
		return runtime.NumCPU(), nil
	}
	return n, nil
}

func rlimit(resource int) (uint64, error) {
	var r syscall.Rlimit
	if err := syscall.Getrlimit(resource, &r); err != nil {
		return Unlimited, err
	}
	return r.Cur, nil
}

// Resource identifiers used by detectMemory.
const (
	resourceAS  = syscall.RLIMIT_AS
	resourceRSS = rlimitRSS
)
