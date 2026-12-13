//go:build windows

package scvsdk

import (
	"fmt"
	"os"
)

// signalGroup has no process-group semantics on Windows. The best effort
// is to interrupt the owning process directly; the engine's subprocess
// children may outlive it.
func signalGroup(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("find process %d: %w", pid, err)
	}
	if err := p.Signal(os.Interrupt); err != nil {
		return fmt.Errorf("interrupt process %d: %w", pid, err)
	}
	return nil
}
