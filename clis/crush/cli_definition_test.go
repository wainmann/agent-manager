package crush

import (
	"testing"

	"github.com/YoanWai/agent-manager/internal/clitest"
	"github.com/YoanWai/agent-manager/internal/deps"
	"github.com/YoanWai/agent-manager/internal/testenv"
)

func TestCrushDefaults(t *testing.T) {
	cli, err := CLI()
	testenv.Must(t, err)
	clitest.WantField(t, "command", cli.Command, "crush")
	clitest.WantField(t, "label", cli.Label, "Crush")
	// The heart of Crush's logo: md-heart, in every Nerd Fonts 3.x release.
	clitest.WantField(t, "icon", cli.Icon, string(rune(0xF02D1)))
	clitest.WantField(t, "minimum_version", cli.MinimumVersion, "1.0.0")
	clitest.WantField(t, "prompt_flag", cli.PromptFlag, "")
	clitest.WantField(t, "session_id_flag", cli.SessionIDFlag, "")
	clitest.WantField(t, "resume_by_id_command", cli.ResumeByIDCommand, "crush --session {id}")
	clitest.WantField(t, "resume_picker_command", cli.ResumePickerCommand, "")
	clitest.WantField(t, "resume_picker_keys", cli.ResumePickerKeys, "")
	clitest.WantField(t, "revive_command", cli.ReviveCommand, "crush --continue")
	clitest.WantField(t, "fork_command", cli.ForkCommand, "")
	clitest.WantField(t, "fork_keys", cli.ForkKeys, "")
	clitest.WantField(t, "catalog_command", cli.CatalogCommand, "")
	clitest.WantField(t, "prompt_mode", cli.PromptMode, "send")
	clitest.WantField(t, "default_status", cli.DefaultStatus, "idle")
	clitest.WantField(t, "registration_kept", cli.RegistrationKept, true)
	clitest.WantField(t, "turn_end_outlives_revive", cli.TurnEndOutlivesRevive, true)
	clitest.WantField(t, "install", cli.Install, deps.Recipe{NPM: "@charmland/crush"})
}
