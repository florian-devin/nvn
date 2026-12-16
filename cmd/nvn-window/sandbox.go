package main

import (
	"strings"

	"github.com/florian-devin/nvn/internal/window"
)

// Sandbox modes reported in the "ready" message and with -v.
const (
	SandboxNamespace = window.SandboxNamespace
	SandboxOff       = window.SandboxOff
)

// sysctls are the kernel settings that forbid unprivileged user
// namespaces, with the value that forbids them.
var sysctls = []struct{ path, off, reason string }{
	{"/proc/sys/user/max_user_namespaces", "0", "user namespaces disabled"},
	{"/proc/sys/kernel/unprivileged_userns_clone", "0", "user namespaces disabled"},
	// Ubuntu 24.04 and later: namespaces are created but without the
	// capabilities the sandbox needs, unless an AppArmor profile allows it.
	{"/proc/sys/kernel/apparmor_restrict_unprivileged_userns", "1", "user namespaces restricted by AppArmor"},
}

// DetectSandbox chooses the renderer sandbox (REQ-CLI-019): Chromium's
// namespace sandbox when the kernel allows unprivileged user namespaces,
// else none, with the reason. read is os.ReadFile in production; probe,
// when not nil, creates a user namespace in a child process, which also
// catches what no sysctl shows (a container's seccomp profile).
func DetectSandbox(read func(string) ([]byte, error), probe func() bool) (mode, reason string) {
	for _, s := range sysctls {
		b, err := read(s.path)
		if err != nil {
			continue // absent: the kernel has no such restriction
		}
		if strings.TrimSpace(string(b)) == s.off {
			return SandboxOff, s.reason
		}
	}
	if probe != nil && !probe() {
		return SandboxOff, "user namespaces unavailable"
	}
	return SandboxNamespace, ""
}
