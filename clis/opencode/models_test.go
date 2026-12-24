package opencode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/catalog"
	"github.com/YoanWai/agent-manager/internal/clitest"
)

const settledVar = "OPENCODE_SETTLED"

var fakes = map[string]func() error{
	"opencode": func() error { return clitest.PrintRecorded(os.Stdout, "models.txt") },
	"opencode-unavailable": func() error {
		if err := clitest.PrintRecorded(os.Stderr, "models_unavailable.txt"); err != nil {
			return err
		}
		os.Exit(1)
		return nil
	},
	"opencode-settling": func() error {
		// Unavailable until the file settledVar names exists, which the
		// first ask leaves behind: the server settles between two asks.
		settled := os.Getenv(settledVar)
		if _, err := os.Stat(settled); err != nil {
			if err := os.WriteFile(settled, nil, 0o644); err != nil {
				return err
			}
			if err := clitest.PrintRecorded(os.Stderr, "models_unavailable.txt"); err != nil {
				return err
			}
			os.Exit(1)
		}
		return clitest.PrintRecorded(os.Stdout, "models.txt")
	},
}

func TestReaderTakesEveryValueFromTheCLI(t *testing.T) {
	clitest.WantModels(t, readModels, "opencode", catalog.Catalog{Models: []catalog.Model{
		{ID: "opencode/beam-free"},
		{ID: "opencode/big-pickle"},
		{ID: "opencode/deepseek-v4.1-flash-free"},
		{ID: "opencode/glm-5.3-flash-free"},
		{ID: "opencode/longcat-2.5-preview-free"},
		{ID: "opencode/mimo-v2.6-flash-free"},
		{ID: "opencode/minimax-m3.1-flash-free"},
		{ID: "opencode/nemotron-3-ultra-free"},
		{ID: "opencode/nemotron-3.5-lightning-free"},
		{ID: "opencode/nemotron-3.5-super-vl-free"},
	}})
}

// opencode's server can answer the first ask before its plugins settle; the
// reader asks again, and gives up on the error after a few.
func TestOpencodeIsAskedAgainWhileItsServerSettles(t *testing.T) {
	t.Setenv(settledVar, filepath.Join(t.TempDir(), "settled"))
	cat, err := clitest.Models(t, readModels, "opencode-settling")
	if err != nil || len(cat.Models) != 10 {
		t.Fatalf("Fetch = %d models, %v; want the list from the second ask", len(cat.Models), err)
	}
}

func TestAReaderThatFailsSaysWhy(t *testing.T) {
	if _, err := clitest.Models(t, readModels, "opencode-unavailable"); err == nil || !strings.Contains(err.Error(), "Location plugins did not finish activating") {
		t.Fatalf("unavailable opencode err = %v", err)
	}
}
