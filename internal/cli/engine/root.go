package enginecli

// root.go holds the core command set, the exit-code table, and the shared
// plumbing every subcommand uses: exit-code mapping, JSON emission, and
// human diagnostics.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/projanvil/scv/internal/cli"
)

// Exit codes. 0 is success — including degraded-but-done and skipped
// runs; every other code is a failure. Typed errors map as follows:
//
//	0   success
//	1   generic failure (CLONE_FAILED, PULL_FAILED, ANALYZER_FAILED,
//	    DOCGEN_FAILED, FINALIZE_FAILED, query/store errors, I/O errors)
//	2   usage error (bad flags or arguments; cobra's own failures)
//	3   VERSION_INCOMPATIBLE  — run refused by the version handshake
//	4   WORKFLOW_NOT_CANCELLABLE — `jobs cancel` on an ended job
//	5   WORKFLOW_LOCKED        — run refused by the per-analysis-dir lock
//	6   NOT_FOUND              — unknown job id or repos entry
//	7   NAME_EXISTS            — repo clone/link name collision
//	8   PATH_NOT_FOUND         — missing run source / repo link path
//	9   ENV_INCOMPLETE         — blocking gate items at checking
//	10  CANCELLED              — the run ended cancelled
const (
	exitOK                  = 0
	exitError               = 1
	exitUsage               = 2
	exitVersionIncompatible = 3
	exitNotCancellable      = 4
	exitWorkflowLocked      = 5
	exitNotFound            = 6
	exitNameExists          = 7
	exitPathNotFound        = 8
	exitEnvIncomplete       = 9
	exitCancelled           = 10
)

// Engine identity and the perceive contract range it supports (spec
// section 12). contractMin/contractMax are compared by major version
// only: additive minor evolution never breaks the handshake.
const (
	contractMin = "1.0"
	contractMax = "1.x"
)

// VersionJSON renders the documented `scv --version` output: one JSON
// object with the engine version and the supported perceive contract
// range. The version comes from the main package's link-time variable,
// stamped by pack.sh with -X main.engineVersion=<ver>.
func VersionJSON(engineVersion string) string {
	return fmt.Sprintf(`{"engine":%q,"contract_min":%q,"contract_max":%q}`,
		engineVersion, contractMin, contractMax)
}

// opts is the shared flag state, set by Commands before flag parsing.
var opts *cli.Options

// codedError couples an error message with the process exit code, so a
// RunE failure maps straight onto the documented exit-code table.
type codedError struct {
	code int
	msg  string
}

func (e *codedError) Error() string { return e.msg }

// ExitCode reports the code carried by a codedError.
func ExitCode(err error) (int, bool) {
	var ee *codedError
	if errors.As(err, &ee) {
		return ee.code, true
	}
	return 0, false
}

// fail builds the error a RunE returns on failure.
func fail(code int, format string, args ...any) error {
	return &codedError{code: code, msg: fmt.Sprintf(format, args...)}
}

// diagf prints one human diagnostic line to stderr unless --quiet.
func diagf(format string, args ...any) {
	if !opts.Quiet {
		fmt.Fprintf(os.Stderr, format+"\n", args...)
	}
}

// emitJSON prints v as one compact JSON value on stdout.
func emitJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fail(exitError, "render JSON output: %v", err)
	}
	fmt.Println(string(data))
	return nil
}

// Commands returns the core command set. The scv root command owns the
// persistent flags; this package only reads the shared Options value.
func Commands(o *cli.Options) []*cobra.Command {
	opts = o
	return []*cobra.Command{
		newEnvCmd(),
		newRunCmd(),
		newRepoCmd(),
		newJobsCmd(),
		newQueryCmd(),
	}
}
