package agentsession

import (
	"fmt"
	"os"
	"testing"

	"github.com/YoanWai/agent-manager/internal/testenv"
)

func TestMain(m *testing.M) {
	// A copy of this binary run by TestOpencodeListErrorExitStatus exits inside
	// the test, before it could remove a home of its own. It inherits this one's.
	if os.Getenv("AM_TEST_OPENCODE_DIAGNOSTIC") != "" {
		os.Exit(m.Run())
	}
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	removeHome, err := testenv.IsolateAgentHome()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer removeHome()
	return m.Run()
}
