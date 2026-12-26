package server

import (
	"os"
	"strings"
)

// inContainer reports whether the process is PID 1 or runs inside a container
// runtime where exiting and relying on the restart policy is the safe way to
// restart after a pending restore.
func inContainer() bool {
	if os.Getpid() == 1 {
		return true
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	if _, err := os.Stat("/run/.containerenv"); err == nil {
		return true
	}
	if b, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		s := string(b)
		if strings.Contains(s, "docker") || strings.Contains(s, "kubepods") || strings.Contains(s, "containerd") || strings.Contains(s, "lxc") {
			return true
		}
	}
	return false
}
