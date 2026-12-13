//go:build !windows

package scvsdk

import "syscall"

// signalGroup terminates the job owner's process group. The engine leads
// its own group (SetProcessGroup) and records that pgid in job.json.
func signalGroup(pid int) error {
	return syscall.Kill(-pid, syscall.SIGTERM)
}
