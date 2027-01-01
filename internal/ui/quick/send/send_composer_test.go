package send

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/tmux"

	"github.com/YoanWai/agent-manager/internal/testenv"
)

// claudeStandIn replays Claude Code 2.1.332 frames: an empty composer, a
// paste collapsed into a placeholder, and that placeholder with the caret at
// its start. submit is the Enter after a paste that submits it, 0 for none.
func claudeStandIn(t *testing.T, submit int) config.Tool {
	t.Helper()
	defaults, err := config.Default()
	testenv.Must(t, err)
	frames, err := filepath.Abs(filepath.Join("..", "..", "..", "execution", "testdata", "claude", "2.1.332"))
	testenv.Must(t, err)
	tool := defaults.Tools["claude"]
	return config.Tool{
		Command:          fmt.Sprintf("sh %s %s statusline %d", tmux.ShellQuote(filepath.Join(frames, "fake-claude.sh")), tmux.ShellQuote(frames), submit),
		DefaultStatus:    tool.DefaultStatus,
		ActivityCutoff:   tool.ActivityCutoff,
		InputPrefix:      tool.InputPrefix,
		ChromeLine:       tool.ChromeLine,
		InputPlaceholder: tool.InputPlaceholder,
		Rules:            tool.Rules,
	}
}

func composerDriver(t *testing.T) *tmux.Driver {
	t.Helper()
	testenv.SkipPOSIXShell(t)
	if _, err := exec.LookPath(tmux.Binary); err != nil {
		t.Skip(tmux.Binary + " not installed")
	}
	driver, err := tmux.NewWithSocket(fmt.Sprintf("amqsend%d", os.Getpid()))
	testenv.Must(t, err)
	return driver
}

var paneSeq int

// composerPane starts command in a pane and waits until marker is drawn.
func composerPane(t *testing.T, driver *tmux.Driver, command, marker string) string {
	t.Helper()
	paneSeq++
	id := fmt.Sprintf("q%d_%d", os.Getpid(), paneSeq)
	testenv.Must(t, driver.Create(id, t.TempDir(), command, nil, 200, 50))
	t.Cleanup(func() { driver.Kill(id) })
	waitPane(t, driver, id, func(pane string) bool { return strings.Contains(pane, marker) })
	return id
}

func waitPane(t *testing.T, driver *tmux.Driver, id string, done func(string) bool) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		pane, err := driver.CapturePane(id)
		if err == nil && done(pane) {
			return pane
		}
		if time.Now().After(deadline) {
			t.Fatalf("pane %s never reached the expected frame: %v\n%s", id, err, pane)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func composerEngine(t *testing.T) *status.Engine {
	t.Helper()
	cfg, err := config.Default()
	testenv.Must(t, err)
	engine, err := status.NewEngine(cfg)
	testenv.Must(t, err)
	return engine
}

func holdsDraft(t *testing.T, driver *tmux.Driver, id string) bool {
	t.Helper()
	pane, _, caretY, err := driver.CaretFrame(id)
	testenv.Must(t, err)
	return status.ComposerHoldsDraft(composerEngine(t), "claude", pane, caretY)
}

func longPrompt() string {
	return strings.TrimSpace(strings.Repeat("collapsed paste receipt ", 52))
}

func runComposerSend(t *testing.T, driver *tmux.Driver, pane, text string) (SendResult, time.Duration) {
	t.Helper()
	start := time.Now()
	sent, err := SubmitPrompt(driver, composerEngine(t), "claude", pane, text)
	return SendResult{SendErr: err, Outcome: outcomeOf(sent, err)}, time.Since(start)
}

func outcomeOf(sent tmux.SendResult, err error) SendOutcome {
	if err == nil {
		return SendConfirmed
	}
	if sent.PasteMayHaveStarted() {
		return SendUncertain
	}
	return SendRefused
}

// A collapsed paste never shows its opening text, so without the composer
// read the send waits out the echo timeout. With it, the placeholder counts
// as receipt and the submit is confirmed.
func TestQuickSendConfirmsACollapsedPasteWithoutTheEchoTimeout(t *testing.T) {
	driver := composerDriver(t)
	tool := claudeStandIn(t, 1)
	pane := composerPane(t, driver, tool.Command, "❯")
	res, took := runComposerSend(t, driver, pane, longPrompt())
	if res.SendErr != nil || res.Outcome != SendConfirmed {
		t.Fatalf("collapsed paste = %+v", res)
	}
	if took > 900*time.Millisecond {
		t.Fatalf("collapsed paste took %v, the echo timeout was waited out", took)
	}
	if holdsDraft(t, driver, pane) {
		t.Fatal("a confirmed prompt is still in the composer")
	}
	t.Logf("collapsed paste confirmed in %v", took)
}

// The stand-in submits on the second Enter, as a swallowed first Enter
// leaves it. The composer check presses Enter again.
func TestQuickSendPressesEnterAgainOnASwallowedEnter(t *testing.T) {
	driver := composerDriver(t)
	tool := claudeStandIn(t, 2)
	pane := composerPane(t, driver, tool.Command, "❯")
	res, _ := runComposerSend(t, driver, pane, "rebase on main\nthen run the suite")
	if res.SendErr != nil || res.Outcome != SendConfirmed {
		t.Fatalf("swallowed Enter = %+v", res)
	}
	if holdsDraft(t, driver, pane) {
		t.Fatal("the paste stayed in the composer")
	}
}

// A paste no Enter submits reached the prompt, so it is uncertain, stays in
// the composer, and is not pasted again.
func TestQuickSendReportsAPasteNoEnterSubmittedAsUncertain(t *testing.T) {
	driver := composerDriver(t)
	tool := claudeStandIn(t, 0)
	pane := composerPane(t, driver, tool.Command, "❯")
	res, _ := runComposerSend(t, driver, pane, "rebase on main\nthen run the suite")
	if !errors.Is(res.SendErr, tmux.ErrUnsubmitted) || res.Outcome != SendUncertain {
		t.Fatalf("stranded paste = %+v", res)
	}
	if !holdsDraft(t, driver, pane) {
		t.Fatal("fixture no longer reproduces the hazard: the paste must stay")
	}
}

// Text a person left in the composer is respected: the prompt is refused
// before anything is pasted, so the bar gets it back.
func TestQuickSendRefusesAComposerHoldingADraft(t *testing.T) {
	driver := composerDriver(t)
	tool := claudeStandIn(t, 0)
	pane := composerPane(t, driver, tool.Command, "❯")
	testenv.Must(t, driver.Paste(pane, "half written"))
	waitPane(t, driver, pane, func(string) bool { return holdsDraft(t, driver, pane) })
	before, err := driver.CapturePane(pane)
	testenv.Must(t, err)
	res, _ := runComposerSend(t, driver, pane, "new prompt")
	if !errors.Is(res.SendErr, tmux.ErrComposerDrafted) || res.Outcome != SendRefused {
		t.Fatalf("drafted composer = %+v", res)
	}
	after, err := driver.CapturePane(pane)
	testenv.Must(t, err)
	if before != after {
		t.Fatalf("a refused prompt changed the pane:\n%s\n---\n%s", before, after)
	}
}

// A composer that cannot be read is an error, never an empty composer.
func TestQuickSendReturnsAComposerItCouldNotRead(t *testing.T) {
	driver := composerDriver(t)
	tool := claudeStandIn(t, 1)
	pane := composerPane(t, driver, tool.Command, "❯")
	testenv.Must(t, driver.Kill(pane))
	res, _ := runComposerSend(t, driver, pane, "hello")
	if res.SendErr == nil || res.Outcome != SendRefused || errors.Is(res.SendErr, tmux.ErrComposerDrafted) {
		t.Fatalf("vanished pane = %+v", res)
	}
}

// A pane with no composer marker keeps the plain send: the composer reads
// as holding no draft, so nothing is refused and the submit check sees an
// empty composer.
func TestQuickSendToAPaneWithoutAComposer(t *testing.T) {
	driver := composerDriver(t)
	for range 2 {
		pane := composerPane(t, driver, "cat", "")
		res, _ := runComposerSend(t, driver, pane, "plain line")
		if res.SendErr != nil {
			t.Fatalf("cat pane = %+v", res)
		}
		waitPane(t, driver, pane, func(p string) bool { return strings.Contains(p, "plain line") })
	}
}

// RunSend classifies the composer-aware default: a drafted composer is a
// refusal the bar gets back, a stranded paste is uncertain, and a confirmed
// submit is recorded on the row. SendText stays nil, so RunSend takes its
// default composer-aware path.
func TestRunSendClassifiesComposerAwareDelivery(t *testing.T) {
	driver := composerDriver(t)
	for _, tc := range []struct {
		name    string
		submit  int
		draft   bool
		want    SendOutcome
		wantErr error
	}{
		{name: "confirmed", submit: 1, want: SendConfirmed},
		{name: "human draft", submit: 1, draft: true, want: SendRefused, wantErr: tmux.ErrComposerDrafted},
		{name: "stranded paste", submit: 0, want: SendUncertain, wantErr: tmux.ErrUnsubmitted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := claudeStandIn(t, tc.submit)
			pane := composerPane(t, driver, tool.Command, "❯")
			if tc.draft {
				testenv.Must(t, driver.Paste(pane, "half written"))
				waitPane(t, driver, pane, func(string) bool { return holdsDraft(t, driver, pane) })
			}
			st, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
			testenv.Must(t, err)
			t.Cleanup(func() { st.Close() })
			captured := store.Session{ID: pane, Name: "one", Tool: "claude", Cwd: t.TempDir(), CreatedAt: time.Now(), Status: status.Idle, TmuxSocket: "amtest"}
			testenv.Must(t, st.CreateSession(captured))
			captured, err = st.Get(pane)
			testenv.Must(t, err)
			testenv.Must(t, st.SetAcked(pane, true))
			services := sendServices(t, st)
			services.Driver = driver
			services.Engine = composerEngine(t)
			res, err := RunSend(services, SendRequest{Session: captured, Text: "rebase on main\nthen run the suite"})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if res.Outcome != tc.want || (tc.wantErr != nil && !errors.Is(res.SendErr, tc.wantErr)) {
				t.Fatalf("outcome = %+v, want %v / %v", res, tc.want, tc.wantErr)
			}
			stored, err := st.Get(pane)
			testenv.Must(t, err)
			if recorded := !stored.Acked; recorded != (tc.want == SendConfirmed) {
				t.Fatalf("recorded = %t for outcome %v", recorded, tc.want)
			}
		})
	}
}

// Without an engine the composer cannot be read, so the prompt is refused
// before the pane rather than sent unchecked.
func TestSubmitPromptWithoutAnEngineRefuses(t *testing.T) {
	sent, err := SubmitPrompt(nil, nil, "claude", "none", "hello")
	if err == nil || sent.PasteMayHaveStarted() {
		t.Fatalf("no engine = (%+v, %v)", sent, err)
	}
}
