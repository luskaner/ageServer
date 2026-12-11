package executor

import (
	"io"
	osexec "os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/luskaner/ageServer/common/executor/exec"
)

// fakeAgentExec intercepts the command StartAgent builds for the agent before
// anything is launched, and records the arguments it was given. It answers
// success, which is all the caller expects of a detached agent that has just
// been started.
func fakeAgentExec(t *testing.T) (args func() []string) {
	t.Helper()
	got := []string{}
	previous := exec.SetExecCustomExecutableFn(
		func(_ string, _, _, _, _ bool, _, _ io.Writer, arg ...string) (error, *osexec.Cmd) {
			got = append([]string(nil), arg...)
			return nil, &osexec.Cmd{}
		},
	)
	t.Cleanup(func() { exec.SetExecCustomExecutableFn(previous) })
	return func() []string { return got }
}

// StartAgent used to annul the log root whenever the base data path was empty,
// which is the case by default (no isolation): the agent was then started
// without --logRoot, initialized no file log and left no trace of a run. A log
// root the user asked for has to reach the agent's command line even when there
// is no base data path to go with it.
func TestStartAgentKeepsTheLogRootWithoutABaseDataPath(t *testing.T) {
	args := fakeAgentExec(t)
	logRoot := t.TempDir()

	StartAgent("age2", false, false, false, "", false, "", "", "", logRoot, nil, nil)

	if !slices.Contains(args(), "--logRoot="+logRoot) {
		t.Fatalf("the agent command %v does not contain --logRoot=%s, so the agent would run without a log", args(), logRoot)
	}
}

// Both empty is the "nothing to log with" case: neither flag may be invented,
// because an empty value is not a path.
func TestStartAgentWithoutLogRootOrBaseDataPathPassesNeither(t *testing.T) {
	args := fakeAgentExec(t)

	StartAgent("age2", false, false, false, "", false, "", "", "", "", nil, nil)

	got := args()
	if bad := hasAnyPrefix(got, "--logRoot"); bad != "" {
		t.Errorf("the agent command %v contains %q with an empty log root", got, bad)
	}
	if bad := hasAnyPrefix(got, "--baseDataPath"); bad != "" {
		t.Errorf("the agent command %v contains %q with an empty base data path", got, bad)
	}
}

func hasAnyPrefix(args []string, prefixes ...string) string {
	for _, arg := range args {
		for _, prefix := range prefixes {
			if strings.HasPrefix(arg, prefix) {
				return arg
			}
		}
	}
	return ""
}

// With both paths the agent gets both, which is the case that already worked
// and must keep working.
func TestStartAgentWithLogRootAndBaseDataPathPassesBoth(t *testing.T) {
	args := fakeAgentExec(t)
	logRoot := t.TempDir()
	basePath := t.TempDir()

	StartAgent("age2", false, false, false, "", false, "", "", basePath, logRoot, nil, nil)

	got := args()
	if !slices.Contains(got, "--logRoot="+logRoot) {
		t.Errorf("the agent command %v does not contain --logRoot=%s", got, logRoot)
	}
	if !slices.Contains(got, "--baseDataPath="+basePath) {
		t.Errorf("the agent command %v does not contain --baseDataPath=%s", got, basePath)
	}
}
