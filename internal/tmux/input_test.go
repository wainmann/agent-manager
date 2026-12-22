package tmux

import (
	"context"
	"errors"
	"github.com/YoanWai/agent-manager/internal/testenv"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSendText(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	driver := requireTmux(t)
	id := "send" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	if err := driver.Create(id, paneDir(), "cat", nil, 0, 0); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { driver.Kill(id) })

	if err := driver.SendText(id, "hello world"); err != nil {
		t.Fatalf("SendText: %v", err)
	}

	var pane string
	if !testenv.WaitFor(2*time.Second, func() bool {
		var err error
		pane, err = driver.CapturePane(id)
		if err != nil {
			t.Fatalf("CapturePane: %v", err)
		}
		return strings.Contains(pane, "hello world")
	}) {
		t.Fatalf("cat should echo the sent line, pane: %q", pane)
	}
}

// A composer that cannot be read after the Enter proves nothing about the
// submit, so the failed read is the result rather than an empty composer.
func TestSubmitTextReturnsAComposerItCouldNotRead(t *testing.T) {
	driver := requireTmux(t)
	id := "unread" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	if err := driver.Create(id, "/tmp", "cat", nil, 0, 0); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { driver.Kill(id) })

	unreadable := errors.New("composer unreadable")
	_, err := driver.SubmitTextContext(context.Background(), id, "hello world", func() (Draft, error) { return Draft{}, unreadable })
	if !errors.Is(err, unreadable) {
		t.Fatalf("SubmitTextContext = %v, want the failed composer read", err)
	}
}

// A pane that cannot be captured after the Enter could be redrawing, so the
// wait stops on the error rather than timing it out as a still pane and
// pressing Enter again.
func TestSubmitTextReturnsAPaneItCouldNotCapture(t *testing.T) {
	driver := requireTmux(t)
	id := "uncaptured" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	if err := driver.Create(id, "/tmp", "cat", nil, 0, 0); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { driver.Kill(id) })

	calls, afterKill := 0, 0
	_, err := driver.SubmitTextContext(context.Background(), id, "hello world", func() (Draft, error) {
		calls++
		switch {
		case calls == 2:
			// The first read after the Enter: the pane goes away under it.
			if err := driver.Kill(id); err != nil {
				t.Errorf("Kill: %v", err)
			}
			afterKill++
		case calls > 2:
			afterKill++
		}
		return Draft{Pane: "draft", Line: "draft"}, nil
	})
	if err == nil || errors.Is(err, ErrUnsubmitted) {
		t.Fatalf("SubmitTextContext = %v, want the failed capture", err)
	}
	if afterKill != 1 {
		t.Fatalf("the composer was read %d times after the pane went away, want the wait to stop at the first failed capture", afterKill)
	}
}

// pasteReady follows the paste-mode request, so a pane showing it has bracketed paste on.
const pasteReady = "paste-ready"

func TestSendTextKeepsEnterOutsideBracketedPaste(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	driver := requireTmux(t)
	id := "bracket" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	marker := "/tmp/am-bracket-" + id
	t.Cleanup(func() { os.Remove(marker) })

	text := "hello world"
	want := "\x1b[200~" + text + "\x1b[201~\r"
	command := "stty raw -echo; printf '\\033[?2004h" + pasteReady + "'; dd bs=1 count=" +
		strconv.Itoa(len(want)) + " of=" + ShellQuote(marker) + " 2>/dev/null"
	if err := driver.Create(id, paneDir(), command, nil, 0, 0); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { driver.Kill(id) })

	waitForPane(t, driver, id, pasteReady)
	if err := driver.SendText(id, text); err != nil {
		t.Fatalf("SendText: %v", err)
	}

	if testenv.WaitFor(2*time.Second, func() bool {
		got, err := os.ReadFile(marker)
		return err == nil && string(got) == want
	}) {
		return
	}
	got, _ := os.ReadFile(marker)
	t.Fatalf("pane input = %q, want bracketed paste followed by Enter %q", got, want)
}

// A pane too busy to read between the two writes takes the carriage return
// as part of the bracketed paste, so the Enter has to reach it as a read of
// its own, however late the pane gets around to reading.
func TestSendTextSubmitsIntoAPaneThatReadsLate(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	driver := requireTmux(t)
	id := "late" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	reads := "/tmp/am-late-" + id
	t.Cleanup(func() { os.Remove(reads) })

	// Opens on a blank line, which still has to be waited for.
	text := "\nhello world"
	// Stalls before its first read, then logs each read between pipes and
	// echoes it back so the pane shows what it took.
	command := "stty raw -echo; printf '\\033[?2004h" + pasteReady + "'; sleep 0.4; " +
		"while :; do dd bs=4096 count=1 2>/dev/null | tee -a " + ShellQuote(reads) +
		"; printf '|' >> " + ShellQuote(reads) + "; done"
	if err := driver.Create(id, paneDir(), command, nil, 0, 0); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { driver.Kill(id) })

	waitForPane(t, driver, id, pasteReady)
	if err := driver.SendText(id, text); err != nil {
		t.Fatalf("SendText: %v", err)
	}

	want := "\x1b[201~|\r"
	if testenv.WaitFor(3*time.Second, func() bool {
		got, err := os.ReadFile(reads)
		return err == nil && strings.Contains(string(got), want)
	}) {
		return
	}
	got, _ := os.ReadFile(reads)
	t.Fatalf("pane reads = %q, want the paste to end a read (%q) before the Enter", got, want)
}

// A capture that fails leaves no baseline to measure the paste against, and
// text already on screen would pass for it, so the Enter waits the window out
// rather than matching against nothing.
func TestSendTextWaitsOutTheWindowWhenTheBaselineCaptureFails(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	dir := t.TempDir()
	callLog := dir + "/calls"
	stub := dir + "/tmux"
	// Fails the first capture, then answers every later one with a pane that
	// already holds the message.
	script := "#!/bin/sh\necho \"$@\" >> " + callLog + "\n" +
		"case \"$*\" in *capture-pane*)\n" +
		"  [ \"$(grep -c capture-pane " + callLog + ")\" = 1 ] && exit 1\n" +
		"  echo 'hello world';;\nesac\nexit 0\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}

	start := time.Now()
	if err := driver.SendText("x1", "hello world"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	if elapsed := time.Since(start); elapsed < echoWait {
		t.Fatalf("Enter went out after %v, want the pane to get its full %v", elapsed, echoWait)
	}
	logged, err := os.ReadFile(callLog)
	if err != nil {
		t.Fatalf("read call log: %v", err)
	}
	if !strings.Contains(string(logged), "send-keys -t "+PaneTarget("x1")+" Enter") {
		t.Fatalf("Enter never sent, calls:\n%s", logged)
	}
}

// gemini and hermes read an Enter right after a paste as a line break in it.
func TestSubmitTextLeavesAGapBetweenThePasteAndTheEnter(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	stub := t.TempDir() + "/tmux"
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}

	var reads []time.Time
	_, err := driver.SubmitTextContext(context.Background(), "x1", "hello world", func() (Draft, error) {
		reads = append(reads, time.Now())
		if len(reads) == 1 {
			return Draft{Pane: "draft", Line: "draft"}, nil
		}
		return Draft{}, nil
	})
	if err != nil {
		t.Fatalf("SubmitTextContext: %v", err)
	}
	if len(reads) < 2 {
		t.Fatalf("the composer was read %d times, want once for the paste and once after the Enter", len(reads))
	}
	if gap := reads[1].Sub(reads[0]); gap < pasteSettle {
		t.Fatalf("the Enter followed the drawn paste within %v, want at least %v", gap, pasteSettle)
	}
}

// The baseline and the history read need the same height even when the
// last rows are blank. In particular, psmux trims an unbounded capture.
func TestRetryBaselineKeepsTheWholePane(t *testing.T) {
	driver := requireTmux(t)
	id := "rows" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	testenv.Must(t, driver.Create(id, paneDir(), "echo ready", nil, 80, 24))
	t.Cleanup(func() { driver.Kill(id) })
	waitForPane(t, driver, id, "ready")
	panes, err := driver.Panes()
	testenv.Must(t, err)
	pane, err := driver.capturePlainContext(t.Context(), PaneTarget(id))
	testenv.Must(t, err)
	if rows := strings.Count(pane, "\n"); rows != panes[id].Height || !strings.Contains(pane, "ready") {
		t.Fatalf("capture has %d rows for height %d: %q", rows, panes[id].Height, pane)
	}
}

// A line break in a full pane scrolls the top transcript row into
// history. The second Enter should still submit the same paste.
func TestRetryAfterALineBreakScrollsThePane(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	driver := requireTmux(t)
	id := "scroll" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	text := "run the tests"
	readKey := "dd bs=1 count=1 >/dev/null 2>&1; "
	command := "stty raw -echo; printf '\\033[?2004h'; i=0; while [ $i -lt 32 ]; do printf 'row %s\\r\\n' \"$i\"; i=$((i+1)); done; " +
		"printf 'ready '; dd bs=1 count=" + strconv.Itoa(len("\x1b[200~"+text+"\x1b[201~")) + " >/dev/null 2>&1; " +
		"printf '[Pasted text]'; " + readKey + "printf '\\r\\n'; " + readKey + "printf 'accepted'; exec cat"
	testenv.Must(t, driver.Create(id, paneDir(), command, nil, 60, 12))
	t.Cleanup(func() { driver.Kill(id) })
	waitForPane(t, driver, id, "ready")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := driver.SubmitTextContext(ctx, id, text, func() (Draft, error) {
		pane, err := driver.CapturePane(id)
		if strings.Contains(pane, "[Pasted text]") && !strings.Contains(pane, "accepted") {
			return Draft{Pane: pane, Line: "[Pasted text]", Marker: "ready "}, err
		}
		return Draft{}, err
	})
	testenv.Must(t, err)
	waitForPane(t, driver, id, "accepted")
}

// A turn can start after the last plain capture and before the composer
// check. Give the editor time to clear without sending another Enter.
func TestRetryWaitsForARedrawDuringTheFinalCheck(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	driver := requireTmux(t)
	id := "redraw" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	testenv.Must(t, driver.Create(id, paneDir(), "printf 'ready'; exec cat", nil, 60, 12))
	t.Cleanup(func() { driver.Kill(id) })
	waitForPane(t, driver, id, "ready")
	reads := 0
	draft, err := driver.remainingDraft(t.Context(), PaneTarget(id), func() (Draft, error) {
		reads++
		if reads == 1 {
			time.Sleep(submitWait)
			return Draft{Pane: "working\n❯ first", Line: "first", Marker: "❯"}, nil
		}
		return Draft{}, nil
	})
	if err != nil || draft.Line != "" || reads != 3 {
		t.Fatalf("draft %+v after %d reads: %v", draft, reads, err)
	}
}

// A line already just above the pane does not prove a new scroll.
// A failed history read must also stop the retry, preserving its cause.
func TestRetryRequiresANewHistoryRow(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, fault := range []string{"repeated", "unreadable"} {
		t.Run(fault, func(t *testing.T) {
			dir := t.TempDir()
			script := "#!/bin/sh\ncd " + ShellQuote(dir) + " || exit 1\nfault=" + fault + "\n" + `
case "$*" in
  *paste-buffer*) touch pasted ;;
  *send-keys*) echo Enter >> keys ;;
  *capture-pane*)
    if [ -e keys ]; then
      case "$*" in *"-S -1"*)
        if [ "$fault" = unreadable ]; then echo "history unavailable" >&2; exit 1; fi
        echo repeated ;;
      esac
      printf 'first\nsecond\n\n\n'
    elif [ -e pasted ]; then
      case "$*" in *"-S -1"*) echo "$fault" ;; esac
      printf 'repeated\nfirst\nsecond\n\n'
    else
      # psmux trims trailing blank rows without an explicit range.
      printf 'repeated\nprompt\n'
      case "$*" in *"-S 0"*) printf '\n\n' ;; esac
    fi ;;
esac
`
			testenv.Must(t, os.WriteFile(dir+"/tmux", []byte(script), 0o700))
			driver := &Driver{bin: dir + "/tmux", socket: testSocket}
			_, err := driver.SubmitTextContext(context.Background(), "x1", "first\nsecond", func() (Draft, error) {
				return Draft{Pane: "first\nsecond\n\n\n", Line: "second"}, nil
			})
			if !errors.Is(err, ErrUnsubmitted) || fault == "unreadable" && !strings.Contains(err.Error(), "history unavailable") {
				t.Fatalf("unverified scroll: %v", err)
			}
			keys, err := os.ReadFile(dir + "/keys")
			testenv.Must(t, err)
			if string(keys) != "Enter\n" {
				t.Fatalf("sent %q", keys)
			}
		})
	}
}

func TestRetryRejectsAnEditedDraftAfterAScroll(t *testing.T) {
	draft := Draft{Line: "second", Marker: "❯"}
	before := "earlier\n❯\n\nfooter\n"
	paste := "earlier\n❯ first\nsecond\nfooter\n"
	if !draft.lineBreakScrolled(before, paste, "❯ first\nsecond\n\nfooter\n", "first\nsecond") {
		t.Fatal("missed a blank row under the paste")
	}
	if draft.lineBreakScrolled(before, paste, "❯ first\n\nsecond\nfooter\n", "first\nsecond") {
		t.Fatal("a separator between the echo and a new draft read as a line break under the paste")
	}
	if draft.lineBreakScrolled(before, paste, "❯ first\nchanged\n\nfooter\n", "first\nsecond") {
		t.Fatal("a changed line read as the paste")
	}
	if draft.lineBreakScrolled("❯\n\nfooter\n", "❯ first\nsecond\nfooter\n", "second\n\nfooter\n", "first\nsecond") {
		t.Fatal("dropping the first line of the draft read as scrolling the transcript")
	}
	if draft.lineBreakScrolled("earlier\n❯\nsecond\nfooter\n", paste, "❯ first\n\nsecond\nfooter\n", "first\nsecond") {
		t.Fatal("the last line of the paste was mistaken for a footer")
	}
}

func TestRetryEchoIgnoresOnlyTerminalPadding(t *testing.T) {
	const prompt = "❯ one  two\n\n  three"
	if got := echoText("❯ one  two   \r\n\r\n  three  \r\n\r\n"); got != prompt {
		t.Fatalf("padded echo = %q, want %q", got, prompt)
	}
}

func TestRetryKeepsInteriorBlankRows(t *testing.T) {
	draft := Draft{Line: "second", Marker: "❯"}
	before := "❯\nfooter\n\n\n\n"
	pasted := "❯ first\nsecond\nfooter\n\n\n"
	if !draft.lineBreakAdded(before, pasted, "❯ first\nsecond\n\nfooter\n\n", "first\nsecond") {
		t.Fatal("missed a blank under the paste")
	}
	if draft.lineBreakAdded(before, pasted, "❯ first\n\nsecond\nfooter\n\n", "first\nsecond") {
		t.Fatal("an interior blank read as a line break under the paste")
	}
	if draft.lineBreakAdded(before, pasted, "❯ first\nsecond\n\n\nfooter\n", "first\nsecond") {
		t.Fatal("accepted more than one new blank")
	}
	if draft.lineBreakAdded("❯\nsecond\nfooter\n\n\n", pasted, "❯ first\n\nsecond\nfooter\n\n", "first\nsecond") {
		t.Fatal("the last line of the paste was mistaken for a footer")
	}
}

func TestRetryRecognizesContinuationMargins(t *testing.T) {
	if (Draft{Line: "a new draft"}).matchesPaste("", "❯", "  \r\n") {
		t.Fatal("terminal padding alone justified a retry")
	}
	const text = "first\nif ok:\n    run"
	if !(Draft{Line: "run", Marker: ">"}).matchesPaste("", "> first\n   if ok:\n       run", text) {
		t.Fatal("lost the paste's own indentation inside the composer margin")
	}
	if (Draft{Line: "run", Marker: ">"}).matchesPaste("", "> first\n   if ok:\n     run", text) {
		t.Fatal("accepted a change in indentation")
	}
	if !(Draft{Line: "second", Marker: "❯"}).matchesPaste("", "❯ first  \nsecond", "first  \nsecond") {
		t.Fatal("terminal padding hid the complete paste")
	}
	if !(Draft{Line: "second", Marker: "❯"}).matchesPaste("", "❯ first\nsecond", "first  \r\nsecond") {
		t.Fatal("a trimmed Markdown line break hid the complete paste")
	}
	if !(Draft{Line: "second", Marker: "┃"}).matchesPaste("", "┃ first\n┃\n┃ second", "first\n\nsecond") {
		t.Fatal("lost the blank line of the paste")
	}
}

func TestRetryKeepsLiteralBoxCharacters(t *testing.T) {
	for _, tc := range []struct {
		text, marker, pane, line string
		match                    bool
	}{
		{"print ─", "❯", "❯ print ─", "print ─", true},
		{"print ─", "❯", "❯ print", "print", false},
		{"first\nprint ─", "┃", "┃ first\n┃ print ─", "print ─", true},
		{"first ┃ value\nsecond", "┃", "┃ first ┃ value\n┃ second", "second", true},
		{"first\n┃ second", "┃", "┃ first\n┃ ┃ second", "┃ second", true},
		{"first\n┃ second", "┃", "┃ first\n┃ second", "second", false},
		{"┃ first\nsecond", "┃", "┃ first\n┃ second", "second", false},
		{"┃ first\nsecond", "┃", "┃ ┃ first\n┃ second", "second", true},
		{"print │", "│ ❯", "│ ❯ print ││", "print │", true},
		{"first │ value\nsecond", "│ ❯", "│ ❯ first │ value   │\n│   second   │", "second", true},
		{"a\n┃ b\n┃ c", "❯", "❯ a\n┃ b\n┃ c", "┃ c", true},
		{"a\n┃ b\n┃ c", "┃", "┃ a\n┃ b\n┃ c", "c", false},
		{"a\n┃ b\n┃ c", "┃", "┃ a\n┃ ┃ b\n┃ ┃ c", "┃ c", true},
	} {
		if got := (Draft{Line: tc.line, Marker: tc.marker}).matchesPaste("", tc.pane, tc.text); got != tc.match {
			t.Errorf("paste match of %q in %q = %v, want %v", tc.text, tc.pane, got, tc.match)
		}
	}
}

// An unmarked editor displays the literal bars. With a gutter the same
// pane can mean that the first bar was deleted from each line.
func TestRetryDistinguishesLiteralBarsFromAnEditorGutter(t *testing.T) {
	const tree = "┃ a\n┃ b\n┃ c"
	promptless := Draft{Line: "┃ c", Marker: ""}
	if !promptless.matchesPaste("", tree, tree) {
		t.Fatal("lost the literal bars in an unmarked editor")
	}
	if promptless.matchesPaste("", tree, "a\nb\nc") || promptless.matchesPaste("", "X"+tree, tree) {
		t.Fatal("accepted an edit before the first Enter")
	}
	boxed := Draft{Line: "c", Marker: "┃"}
	if boxed.matchesPaste("", tree, tree) || !boxed.matchesPaste("", tree, "a\nb\nc") {
		t.Fatal("the gutter counted as draft text")
	}
}

// The same two spaces that separate the text from the gutter in
// OpenCode sit on the row below Muse's marker. Further spaces are input.
func TestRetryUsesTheEmptyComposersMargin(t *testing.T) {
	for _, tc := range []struct{ marker, padding, next string }{
		{"  ┃", "  ", "  ┃  "},
		{"❯", "\n  ", "  "},
	} {
		prefix := tc.marker + tc.padding
		draft := Draft{Line: "first", Marker: tc.marker, Padding: tc.padding}
		if !draft.matchesPaste("", prefix+"first", "first") {
			t.Errorf("missed the paste after %q", prefix)
		}
		draft.Line = "second"
		rows := prefix + "first\n" + tc.next + " second"
		if !draft.matchesPaste("", rows, "first\n second") || draft.matchesPaste("", rows, "first\nsecond") {
			t.Errorf("lost indentation after %q", tc.next)
		}
		draft.Line = "first"
		for _, added := range []string{" ", "X", "X\n" + tc.next} {
			if draft.matchesPaste("", prefix+added+"first", "first") {
				t.Errorf("accepted %q before the paste after %q", added, prefix)
			}
		}
	}
}

func TestRetryAcceptsBlankLinesAfterAStandaloneMarker(t *testing.T) {
	d := Draft{Line: "second", Marker: "❯", Padding: "\n  "}
	if !d.matchesPaste("❯", "❯\n\n  second", "\nsecond") {
		t.Fatal("lost the blank first row when tmux trimmed its margin")
	}
	if d.matchesPaste("❯", "❯\n  second", "\nsecond") || d.matchesPaste("❯", "\n  second", "\nsecond") {
		t.Fatal("accepted a paste missing its blank row or its marker")
	}
}

func TestRetryRequiresTheEndOfThePaste(t *testing.T) {
	const text = "first\nsecond"
	const paste = "❯ " + text
	d := Draft{Pane: paste + "\n❯\n────\nstatus", Marker: "❯", Line: "second"}
	d.Footer = d.EmptyFooter(2)
	// An older copy in the transcript counts, even as the status changes.
	frame := paste + "\n" + paste
	if !d.matchesPaste(d.Pane, frame+"\n────\nnew status\nhelp", text) {
		t.Fatal("a change below the editor hid the paste")
	}
	for _, extra := range []string{"second", "\nsecond", "sec", paste, "────"} {
		if d.matchesPaste(d.Pane, frame+"\n"+extra+"\n────\nstatus", text) {
			t.Errorf("accepted a paste extended by %q", extra)
		}
	}
	d.Pane += "\n────" // a status bar with a rule on each side
	d.Footer = d.EmptyFooter(2)
	if !d.matchesPaste(d.Pane, frame+"\n────\nother status\n────", text) ||
		d.matchesPaste(d.Pane, frame+"\n────\n────\nother status\n────", text) {
		t.Fatal("did not distinguish a repeated border from an extra draft row")
	}
	d = Draft{Line: "[Pasted text #1 +6 lines]", Marker: "❯"}
	if d.matchesPaste("❯", "❯ "+d.Line+"\nsecond", text) {
		t.Fatal("accepted text below a paste label")
	}
}

func TestRetryNeedsAFreshPasteLabel(t *testing.T) {
	for _, label := range []string{"[Pasted text #1 +6 lines]", "[paste #1 +12 lines]", "[Pasted Text: 22 lines]", "[Pasted Content 1309 chars]"} {
		draft := Draft{Line: label}
		if !draft.matchesPaste("", label, "first") || draft.matchesPaste(label, label, "first") {
			t.Errorf("wrong retry decision for %q", label)
		}
	}
	for _, edit := range []string{"[TODO]", "[1, 2]", "X[Pasted text]", "📄 #1"} {
		if (Draft{Line: edit}).matchesPaste("", edit, "first") {
			t.Errorf("unexpected label %q", edit)
		}
	}
	if !(Draft{Line: "📄 #1", Marker: "╰─"}).matchesPaste("", "╭── 📄 #1 ───╮\n╰─ 📄 #1", "first") {
		t.Fatal("missed a paste with its preview")
	}
}

// The extra read only decides whether a retry is safe. Losing that
// capture must not strand a paste that a single Enter would submit.
func TestSubmitTextStillPressesEnterWithoutARetrySnapshot(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, fault := range []string{"exit 1", "exec sleep 10"} {
		t.Run(fault, func(t *testing.T) {
			dir := t.TempDir()
			stub := dir + "/tmux"
			calls := dir + "/calls"
			// Fail or stall only the retry snapshot, after the baseline and echo.
			script := "#!/bin/sh\necho \"$@\" >> " + ShellQuote(calls) + "\n" +
				"case \"$*\" in *capture-pane*) [ \"$(grep -c capture-pane " + ShellQuote(calls) + ")\" = 3 ] && " + fault + ";; esac\nexit 0\n"
			testenv.Must(t, os.WriteFile(stub, []byte(script), 0o700))
			driver := &Driver{bin: stub, socket: testSocket}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			reads := 0
			result, err := driver.SubmitTextContext(ctx, "x1", "message", func() (Draft, error) {
				reads++
				if reads == 1 {
					return Draft{Pane: "draft", Line: "draft"}, nil
				}
				return Draft{}, nil
			})
			if err != nil || result.Phase != SendPhaseSubmitted {
				t.Fatalf("submit with a failed retry snapshot = %+v, %v", result, err)
			}
		})
	}
}

// A shorter draft can match a half-drawn paste. An edit can also leave
// both ends of a fully drawn paste intact.
func TestRetryNeedsMoreThanTheMessageOpening(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	for _, tc := range []struct {
		name, text, drawn, after string
		slow                     bool
	}{
		{"first line", "first\nsecond", "first\n\n\n", "first\n\n\n", true},
		{"partial first line", "first command and more", "first\n\n\n", "first\n\n\n", true},
		{"early snapshot", "first command and more", "first\n\n\n", "first\n\n\n", false},
		{"interior blank", "first\nsecond", "first\nsecond\n\n", "first\n\nsecond\n", false},
		{"space edited before Enter", "first second", "firstsecond\n\n\n", "firstsecond\n\n\n", false},
		{"new character", "first second", "first secondX\n\n\n", "first secondX\n\n\n", false},
		{"prefix", "first second", "Xfirst second\n\n\n", "Xfirst second\n\n\n", false},
		{"edited label", "first second", "[Pasted text]X\n\n\n", "[Pasted text]X\n\n\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			fault := ""
			if tc.slow {
				fault = "case \"$*\" in *\"-S -1\"*) exec sleep 10 ;; esac"
			}
			script := "#!/bin/sh\ncd " + ShellQuote(dir) + " || exit 1\n" + `
case "$*" in
  *paste-buffer*) touch pasted ;;
  *send-keys*) echo Enter >> keys ;;
  *capture-pane*)
    ` + fault + `
    if [ -e keys ]; then printf "%s" ` + ShellQuote(tc.after) + `
    elif [ -e pasted ]; then printf "%s" ` + ShellQuote(tc.drawn) + `
    else printf 'prompt\n\n\n'; fi ;;
esac
`
			testenv.Must(t, os.WriteFile(dir+"/tmux", []byte(script), 0o700))
			driver := &Driver{bin: dir + "/tmux", socket: testSocket}
			_, err := driver.SubmitTextContext(t.Context(), "x1", tc.text, func() (Draft, error) {
				line, _, _ := strings.Cut(tc.after, "\n")
				return Draft{Pane: tc.after, Line: line}, nil
			})
			if !errors.Is(err, ErrUnsubmitted) || tc.slow && !strings.Contains(err.Error(), "retry snapshot") {
				t.Fatalf("unexpected submit result: %v", err)
			}
			keys, err := os.ReadFile(dir + "/keys")
			testenv.Must(t, err)
			if string(keys) != "Enter\n" {
				t.Fatalf("sent %q", keys)
			}
		})
	}
}

func TestRetryRecognizesAWrappedPaste(t *testing.T) {
	for _, tc := range []struct {
		marker, pane, line string
		match              bool
	}{
		{"┃", "┃ first\n┃ second", "second", true},
		{"❯", "❯ first\n   second", "second", true},
		{"❯", "❯ first  second", "first  second", false},
		{"❯", "❯ Xfirst\nsecond", "second", false},
		{"❯", "❯\u00a0first\nsecond", "second", true},
		{"❯", "❯  first\nsecond", "second", false},
		{"> ", ">  first\nsecond", "second", false},
		{"", "X\n\n[Pasted text]", "[Pasted text]", false},
		{"┃", "┃ Xfirst\n┃ second", "second", false},
		{"┃", "┃ X\n┃ [Pasted text]", "[Pasted text]", false},
		{"", "X\n[Pasted text]", "[Pasted text]", false},
		{"│ ❯", "│ ❯ first  │\n│   sec  │", "│   sec", false},
		{"▌", "▌ fir\n▌ st\n▌ second", "second", true},
		{"┃", "┃ first\n┃", "┃", false},
		{"❯", "❯ [Pasted text #1 +2 lines]", "[Pasted text #1 +2 lines]", true},
	} {
		if got := (Draft{Line: tc.line, Marker: tc.marker}).matchesPaste("", tc.pane, "first\nsecond"); got != tc.match {
			t.Errorf("paste match in %q = %v, want %v", tc.pane, got, tc.match)
		}
	}
}

// If the pane never drew the paste there is no evidence for a retry,
// even when the composer starts reporting text.
func TestSubmitTextNeedsAVisiblePasteToRetry(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	dir := t.TempDir()
	stub := dir + "/tmux"
	log := dir + "/calls"
	script := "#!/bin/sh\necho \"$@\" >> " + ShellQuote(log) + "\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	driver := &Driver{bin: stub, socket: testSocket}
	_, err := driver.SubmitTextContext(context.Background(), "x1", "hello world", func() (Draft, error) {
		return Draft{Pane: "draft", Line: "draft"}, nil
	})
	if !errors.Is(err, ErrUnsubmitted) {
		t.Fatalf("SubmitTextContext = %v, want an unconfirmed submit", err)
	}
	calls, err := os.ReadFile(log)
	testenv.Must(t, err)
	if got := strings.Count(string(calls), "send-keys -t "+PaneTarget("x1")+" Enter"); got != 1 {
		t.Fatalf("sent Enter %d times, want one", got)
	}
}

// psmux can report the caret on a row the tool is painting for one frame.
func TestSubmitTextTakesNoSingleEmptyReadForASubmit(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	stub := t.TempDir() + "/tmux"
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}

	reads := 0
	_, err := driver.SubmitTextContext(context.Background(), "x1", "hello world", func() (Draft, error) {
		reads++
		if reads == 2 {
			return Draft{}, nil
		}
		return Draft{Pane: "draft", Line: "draft"}, nil
	})
	if !errors.Is(err, ErrUnsubmitted) {
		t.Fatalf("SubmitTextContext = %v, want a composer that read empty once and then held the paste to stay unsubmitted", err)
	}
}

// A clipboard paste forwarded into a focused pane must arrive inside the
// pane's bracketed-paste markers with no Enter after it, so agent composers
// keep multi-line text instead of submitting on the first newline.
func TestPasteDeliversWithoutSubmitting(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	driver := requireTmux(t)
	id := "paste" + strings.ReplaceAll(time.Now().Format("150405.000000"), ".", "")
	marker := "/tmp/am-paste-nosubmit-" + id
	t.Cleanup(func() { os.Remove(marker) })

	text := "first line\nsecond line\n"
	// -r keeps the buffer's own linefeeds, so the pane reads the paste exactly
	// as it was written. A carriage return here would arrive as a typed Enter
	// inside the markers, which an agent's paste detection can take as a submit.
	want := "\x1b[200~first line\nsecond line\n\x1b[201~"
	command := "stty raw -echo; printf '\\033[?2004h" + pasteReady + "'; dd bs=1 count=" +
		strconv.Itoa(len(want)+1) + " of=" + ShellQuote(marker) + " 2>/dev/null"
	if err := driver.Create(id, paneDir(), command, nil, 0, 0); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { driver.Kill(id) })

	waitForPane(t, driver, id, pasteReady)
	if err := driver.Paste(id, text); err != nil {
		t.Fatalf("Paste: %v", err)
	}

	testenv.WaitFor(2*time.Second, func() bool {
		got, err := os.ReadFile(marker)
		return err == nil && string(got) == want
	})
	if got, _ := os.ReadFile(marker); string(got) != want {
		t.Fatalf("pane input = %q, want bracketed paste %q", got, want)
	}
	// dd is still waiting for one more byte; a stray Enter would land now.
	time.Sleep(300 * time.Millisecond)
	if got, _ := os.ReadFile(marker); string(got) != want {
		t.Fatalf("pane received extra input after the paste: %q", got)
	}
}

// tmux keeps paste buffers per server, where the manager and every agent's MCP
// process paste side by side.
func TestPasteBufferNamesDifferAcrossProcesses(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	dir := t.TempDir()
	callLog := dir + "/calls"
	stub := dir + "/tmux"
	script := "#!/bin/sh\n" +
		"while [ $# -gt 0 ] && [ \"$1\" != load-buffer ]; do shift; done\n" +
		"if [ \"$1\" = load-buffer ]; then echo \"$3\" >> " + ShellQuote(callLog) + "; fi\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	driver := &Driver{bin: stub, socket: testSocket}
	for range 2 {
		if err := <-startOtherProcess(t, driver, "paste", "x1"); err != nil {
			t.Fatalf("other process: %v", err)
		}
	}
	loaded := map[string]bool{}
	for _, name := range readCalls(t, callLog) {
		if loaded[name] {
			t.Fatalf("two pastes loaded buffer %s", name)
		}
		loaded[name] = true
	}
	if len(loaded) < 2 {
		t.Fatalf("loaded buffers = %v, want at least two", loaded)
	}
}

// A human send and an automatic delivery to one pane each paste and then
// press Enter. Interleaved, the second paste lands before the first Enter and
// both texts submit as one prompt.
func TestSendTextHoldsASecondSendToThePaneUntilTheFirstSubmits(t *testing.T) {
	testenv.SkipPOSIXShell(t)
	dir := t.TempDir()
	callLog := dir + "/calls"
	held := dir + "/held"
	release := dir + "/release"
	stub := dir + "/tmux"
	// The first paste blocks inside its send until the test releases it.
	script := "#!/bin/sh\necho \"$*\" >> " + callLog + "\n" +
		"case \"$*\" in *paste-buffer*)\n" +
		"  [ -e " + held + " ] && exit 0\n" +
		"  : > " + held + "\n" +
		"  while [ ! -e " + release + " ]; do sleep 0.01; done;;\nesac\nexit 0\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatalf("stub: %v", err)
	}
	unblock := func() { _ = os.WriteFile(release, nil, 0o600) }
	t.Cleanup(unblock)
	automatic := &Driver{bin: stub, socket: testSocket}
	human := &Driver{bin: stub, socket: testSocket}

	automaticDone := make(chan error, 1)
	go func() {
		_, err := automatic.SendTextContext(context.Background(), "x1", "automatic delivery")
		automaticDone <- err
	}()
	if !testenv.WaitFor(2*time.Second, func() bool {
		_, err := os.Stat(held)
		return err == nil
	}) {
		t.Fatal("the automatic paste never started")
	}
	humanDone := make(chan error, 1)
	go func() {
		_, err := human.SendTextResult("x1", "human quick send")
		humanDone <- err
	}()
	// Long enough for a send that does not wait to reach the pane.
	for deadline := time.Now().Add(300 * time.Millisecond); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if logged, _ := os.ReadFile(callLog); strings.Count(string(logged), "load-buffer") > 1 {
			break
		}
	}
	unblock()
	if err := <-automaticDone; err != nil {
		t.Fatalf("automatic send: %v", err)
	}
	if err := <-humanDone; err != nil {
		t.Fatalf("human send: %v", err)
	}

	logged, err := os.ReadFile(callLog)
	if err != nil {
		t.Fatalf("read call log: %v", err)
	}
	calls := strings.Split(string(logged), "\n")
	firstEnter := slices.IndexFunc(calls, func(call string) bool { return strings.HasSuffix(call, " Enter") })
	if firstEnter < 0 {
		t.Fatalf("no Enter sent, calls:\n%s", logged)
	}
	if loads := strings.Count(strings.Join(calls[:firstEnter], "\n"), "load-buffer"); loads != 1 {
		t.Fatalf("%d pastes reached the pane before the first Enter, calls:\n%s", loads, logged)
	}
}
