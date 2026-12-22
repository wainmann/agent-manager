package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// SendText delivers text into the session's pane and presses Enter, so the
// agent inside receives it as a user message.
func (d *Driver) SendText(id, text string) error {
	_, err := d.SendTextResult(id, text)
	return err
}

// SendTextResult has SendText's default deadline while preserving which
// transport phase began. Callers that own retry policy use the phase to avoid
// resending text that may already have reached the pane.
func (d *Driver) SendTextResult(id, text string) (SendResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), CommandTimeout)
	defer cancel()
	return d.SendTextContext(ctx, id, text)
}

type SendPhase uint8

const (
	SendPhaseNotStarted SendPhase = iota
	SendPhaseLoadStarted
	SendPhaseLoaded
	SendPhasePasteStarted
	SendPhasePasted
	SendPhaseSubmitStarted
	SendPhaseSubmitted
)

type SendResult struct {
	Phase SendPhase
}

func (result SendResult) PasteMayHaveStarted() bool {
	return result.Phase >= SendPhasePasteStarted
}

func (d *Driver) SendTextContext(ctx context.Context, id, text string) (SendResult, error) {
	return d.SubmitTextContext(ctx, id, text, nil)
}

// ErrUnsubmitted means the paste reached the pane but its submission
// could not be confirmed. The composer may already hold another draft.
var ErrUnsubmitted = errors.New("could not confirm submission of the pasted text")

// Draft pairs the plain pane with a line of draft text from the same
// capture, without the tool's prompt marker. An empty Line means no draft.
type Draft struct {
	Pane    string
	Line    string
	Marker  string // The actual prompt prefix. An unmarked editor reports "".
	Padding string // Space from the marker to the empty caret, if measured.
	Footer  EditorFooter
}

// EditorFooter marks the end of the editor. A status bar can have
// the same horizontal rule both above and below it.
type EditorFooter struct {
	first string
	count int
}

// SubmitTextContext is SendTextContext for a caller that can read the
// session's composer. It must start empty.
// A tool may collapse a paste into a label or swallow the first Enter,
// so a filled composer counts as an echo and an empty one as a submit.
// An unreadable composer proves neither.
func (d *Driver) SubmitTextContext(ctx context.Context, id, text string, drafted func() (Draft, error)) (SendResult, error) {
	target := PaneTarget(id)
	release, err := enterPaneSendGate(ctx, d.socket, target)
	if err != nil {
		return SendResult{}, err
	}
	defer release()
	return d.pasteAndEnterContext(ctx, id, text, drafted)
}

// A human send from the effect lane and the poller's automatic delivery can
// reach one pane at once. Interleaved, the second paste lands before the
// first Enter and both texts submit as one prompt, so each pane takes one
// whole send at a time while other panes do not wait. The gates are keyed by
// socket and pane, so every Driver in the process shares them, and each
// holds a lock file too for a send from another process, such as
// `agent-manager type` beside a host's manager.
var paneSendGates = struct {
	sync.Mutex
	gates map[string]*paneSendGate
}{gates: map[string]*paneSendGate{}}

type paneSendGate struct {
	slot  chan struct{}
	users int
}

func enterPaneSendGate(ctx context.Context, socket, target string) (release func(), err error) {
	key := socket + "\x00" + target
	paneSendGates.Lock()
	gate := paneSendGates.gates[key]
	if gate == nil {
		gate = &paneSendGate{slot: make(chan struct{}, 1)}
		paneSendGates.gates[key] = gate
	}
	gate.users++
	paneSendGates.Unlock()
	leave := func() {
		paneSendGates.Lock()
		if gate.users--; gate.users == 0 {
			delete(paneSendGates.gates, key)
		}
		paneSendGates.Unlock()
	}
	select {
	case gate.slot <- struct{}{}:
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
	unlock, err := lockPaneSend(ctx, socket, target)
	if err != nil {
		<-gate.slot
		leave()
		return nil, err
	}
	return func() { unlock(); <-gate.slot; leave() }, nil
}

// SendKeys delivers exact tmux key names to a session. Keeping each key as
// its own argv entry avoids routing agent-supplied input through a shell.
func (d *Driver) SendKeys(id string, keys ...string) error {
	args := []string{"send-keys", "-t", PaneTarget(id), "--"}
	_, err := d.run(append(args, keys...)...)
	return err
}

// Paste delivers text into the session's pane without submitting it. The
// focus path uses this for clipboard pastes: sending the bytes as raw
// keystrokes would turn every newline into an Enter press and submit the
// agent's prompt mid-paste.
func (d *Driver) Paste(id, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), CommandTimeout)
	defer cancel()
	return d.PasteContext(ctx, id, text)
}

func (d *Driver) PasteContext(ctx context.Context, id, text string) error {
	_, err := d.pasteContext(ctx, id, text)
	return err
}

var pasteSeq atomic.Uint64

// Only a pane that never echoes what it reads waits out echoWait; an agent
// redraws a paste in tens of milliseconds, even mid-launch.
const (
	echoWait = time.Second
	echoPoll = 25 * time.Millisecond
)

// gemini and hermes read an Enter within 40 and 50 ms of a paste as a line break in it.
const pasteSettle = 100 * time.Millisecond

func pause(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// An agent clears its composer within a frame of reading the Enter; one that
// still holds the paste after a second of a still pane dropped it, and gets
// it again. A pane that keeps redrawing is still taking the Enter, so it is
// waited on up to submitCap before the next one.
const (
	submitWait  = time.Second
	submitCap   = 5 * time.Second
	submitTries = 3
)

// pasteAndEnter holds the Enter until the pane has drawn the paste. Both
// writes reach one pty, and a pane too busy to read between them takes the
// carriage return as part of the bracketed paste rather than as a submit,
// stranding the message in the composer.
func (d *Driver) pasteAndEnterContext(ctx context.Context, id, text string, drafted func() (Draft, error)) (SendResult, error) {
	target := PaneTarget(id)
	before, captureErr := d.capturePlainContext(ctx, target)
	if err := ctx.Err(); err != nil {
		return SendResult{}, err
	}
	result, err := d.pasteContext(ctx, id, text)
	if err != nil {
		return result, err
	}
	var pasted, echo string
	var echoOnly bool
	if captureErr != nil {
		// Without a baseline, text already on screen reads as the new paste,
		// so the pane gets the whole window to draw it rather than a match.
		err = pause(ctx, echoWait)
	} else if echo, err = d.awaitPasteEchoContext(ctx, target, before, text, drafted); err == nil {
		// Use the existing settle time for the optional snapshot. Adding
		// a wait here gives an attached user longer to replace the paste.
		enterAt := time.Now().Add(pasteSettle)
		if drafted != nil {
			pasted, captureErr = d.retrySnapshot(ctx, target, enterAt)
			if captureErr != nil {
				pasted, echoOnly = echo, true
			}
		}
		err = pause(ctx, time.Until(enterAt))
	}
	if err != nil {
		return result, err
	}
	_, err = d.runContextStarted(ctx, func() { result.Phase = SendPhaseSubmitStarted }, "send-keys", "-t", target, "Enter")
	if err != nil {
		return result, err
	}
	result.Phase = SendPhaseSubmitted
	if drafted == nil {
		return result, nil
	}
	// Only retries need the extra capture. A single Enter can still succeed.
	if err := d.confirmSubmit(ctx, target, text, before, pasted, echoOnly, drafted); err != nil {
		return result, errors.Join(err, captureErr)
	}
	return result, nil
}

// An echo can be the first few characters of a paste. Give the composer
// another frame to wrap or collapse it without delaying the first Enter.
func (d *Driver) retrySnapshot(ctx context.Context, target string, enterAt time.Time) (string, error) {
	if deadline, ok := ctx.Deadline(); ok && deadline.Sub(enterAt) <= submitWait {
		return "", nil
	}
	ctx, cancel := context.WithDeadline(ctx, enterAt)
	defer cancel()
	if err := pause(ctx, echoPoll); err != nil {
		return "", fmt.Errorf("retry snapshot: %w", err)
	}
	// Include the row just above the pane so the retry can distinguish
	// a fresh scroll from an identical line already in history.
	pane, err := d.runContext(ctx, "capture-pane", "-p", "-S", "-1", "-t", target)
	if err != nil {
		return "", fmt.Errorf("retry snapshot: %w", err)
	}
	return pane, nil
}

// Retry only while the pane still shows the paste as it was drawn
// before the first Enter. Occupancy alone cannot identify the paste.
func (d *Driver) confirmSubmit(ctx context.Context, target, text, before, pasted string, echoOnly bool, drafted func() (Draft, error)) error {
	// If the extra capture failed, only an exact match
	// with a visible echo can justify a retry. No scroll can be proved.
	var history string
	if echoOnly {
		pasted, before = echoText(pasted), echoText(before)
	} else {
		switch strings.Count(pasted, "\n") - strings.Count(before, "\n") {
		case 1:
			history, pasted, _ = strings.Cut(pasted, "\n")
		case 0: // no history yet
		default:
			pasted = "" // no reliable frame after a resize
		}
	}
	if echoText(pasted) == echoText(before) {
		pasted = ""
	}
	for try := 1; ; try++ {
		draft, err := d.remainingDraft(ctx, target, drafted)
		if err != nil || draft.Line == "" {
			return err
		}
		if try == submitTries || pasted == "" {
			return ErrUnsubmitted
		}
		current := draft.Pane
		unchanged := echoText(current) == echoText(pasted)
		if unchanged && !draft.matchesPaste(before, pasted, text) {
			return ErrUnsubmitted
		}
		if !unchanged && !echoOnly && try == 1 {
			unchanged = draft.lineBreakAdded(before, pasted, current, text)
		}
		if !unchanged {
			changed := fmt.Errorf("%w: the pane changed after Enter", ErrUnsubmitted)
			if echoOnly || try != 1 || !draft.lineBreakScrolled(before, pasted, current, text) {
				return changed
			}
			// An identical earlier history row could hide a deleted line.
			first, _, _ := strings.Cut(pasted, "\n")
			if first == history {
				return changed
			}
			expanded, err := d.runContext(ctx, "capture-pane", "-p", "-S", "-1", "-t", target)
			if err != nil {
				return errors.Join(changed, err)
			}
			if expanded != first+"\n"+current {
				return changed
			}
		}
		if _, err := d.runContext(ctx, "send-keys", "-t", target, "Enter"); err != nil {
			return err
		}
	}
}

// An early echo can be just the start of the message. Require both the
// draft line and the full paste, including any wrapped rows. A collapsed
// paste can instead supply a label that was not there before.
func (d Draft) matchesPaste(before, pasted, text string) bool {
	text = echoText(text)
	if strings.TrimSpace(text) == "" {
		return false
	}
	line := strings.TrimSpace(d.Line)
	switch {
	case pasteLabel.MatchString(line):
		text = line
	case pasteCard.MatchString(line) && strings.Count(pasted, line) >= strings.Count(before, line)+2:
		// Oh My Pi shows the number on both the preview and the label.
		text = line
	case !strings.Contains(text, line):
		// A continuation row can still have the left side of Grok's box.
		if !strings.HasPrefix(strings.TrimSpace(d.Marker), "│") || !strings.Contains(text, strings.TrimSpace(strings.TrimPrefix(line, "│"))) {
			return false
		}
	}
	base := strings.Split(echoText(before), "\n")
	rows := strings.Split(echoText(pasted), "\n")
	old, _ := d.pasteCount(base, text, base)
	n, tail := d.pasteCount(rows, text, base)
	// Only check below the last match. Earlier copies may belong
	// to the transcript. An extra copy of the footer is an edit too.
	return n == old+1 && d.footer(tail) == d.Footer
}

// EmptyFooter takes the first visible row under the empty editor.
// Later status rows can change as the draft fills.
func (d Draft) EmptyFooter(markerRow int) EditorFooter {
	if markerRow < 0 {
		return EditorFooter{}
	}
	rows := strings.Split(echoText(d.Pane), "\n")
	if strings.HasPrefix(d.Padding, "\n") {
		markerRow++
	}
	if markerRow >= len(rows) {
		return EditorFooter{}
	}
	return d.footer(rows[markerRow+1:])
}

func (d Draft) footer(rows []string) EditorFooter {
	var f EditorFooter
	for _, row := range rows {
		if row == "" || (row == d.Marker && strings.TrimSpace(row) == "┃") {
			continue
		}
		if f.first == "" {
			f.first = row
		}
		if row == f.first {
			f.count++
		}
	}
	return f
}

var (
	pasteLabel = regexp.MustCompile(`(?i)^\[paste(d)?\b[^\[\]\r\n]*\]$`)
	pasteCard  = regexp.MustCompile(`^(📄|\x{F15C}|txt) #[1-9][0-9]*$`)
)

// Use the marker from the composer check. The same row can be "┃ a"
// in pi and just "a" in an editor that draws a gutter on every line.
func (d Draft) pasteCount(rows []string, text string, before []string) (int, []string) {
	marker := d.Marker
	edge, rest, _ := strings.Cut(strings.TrimLeft(marker, " \t"), " ")
	switch edge {
	case "┃", "│", "▌":
		marker = rest
	default:
		edge = ""
	}
	padding, below := strings.CutPrefix(d.Padding, "\n")
	margin := -1
	if below {
		marker, margin = padding, len(padding)
	} else if padding != "" {
		margin = 0 // stripped along with the gutter below
	}
	var block, tail []string
	n := 0
	for i, row := range rows {
		if edge == "┃" && padding != "" {
			// A blank gutter row can lose all its trailing spaces.
			if row == d.Marker {
				row = ""
			} else if body, ok := strings.CutPrefix(row, d.Marker+padding); ok {
				row = body
			} else {
				block = block[:0]
				continue
			}
		} else if edge != "" {
			row = strings.TrimSpace(row)
			if !strings.HasPrefix(row, edge) {
				block = block[:0]
				continue
			}
			if edge == "│" {
				row = strings.TrimRight(strings.TrimSuffix(row, "│"), " ")
			}
			row = strings.TrimPrefix(strings.TrimPrefix(row, edge), " ")
		}
		block = append(block, row)
		size := pasteRows(block, text, marker, margin)
		if size == 0 {
			continue
		}
		if below {
			if i < size || rows[i-size] != d.Marker {
				continue
			}
		} else if marker == "" {
			// A longer draft can end with the entire paste.
			// Refuse a new row immediately above it.
			above := i - size
			for above >= 0 {
				if r := strings.TrimSpace(rows[above]); r != "" && r != edge {
					break
				}
				above--
			}
			if above >= 0 && !slices.Contains(before, rows[above]) {
				continue
			}
		}
		n++
		tail = rows[i+1:]
	}
	return n, tail
}

// pasteRows returns the number of rows the paste occupies at the end
// of the pane, or zero. A continuation margin must be consistent after
// accounting for the paste's own indentation. Within a row all spaces
// matter. Only a row break can stand for a space or split a word.
func pasteRows(rows []string, text, marker string, margin int) int {
	allowSpace := marker != "" && strings.TrimRight(marker, " \t\u00a0") == marker
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		// If the first line is empty tmux can trim the margin too.
		if text == "" && row == strings.TrimRight(marker, " \t\u00a0") {
			return len(rows) - i
		}
		if start, ok := strings.CutSuffix(row, text); ok {
			// Some prompt rules include the separator. Others stop
			// at the marker. Never absorb a second space as decoration.
			if start == marker || allowSpace && (start == marker+" " || start == marker+"\u00a0") {
				return len(rows) - i
			}
		}
		body := strings.TrimLeft(row, " ")
		head, ok := strings.CutSuffix(text, body)
		if !ok || head == "" {
			return 0
		}
		indent := len(row) - len(body)
		unpadded := strings.TrimRight(head, " ")
		if prefix, ok := strings.CutSuffix(unpadded, "\n"); ok {
			text = prefix
			indent -= len(head) - len(unpadded)
		} else if body == "" {
			return 0
		} else {
			text = strings.TrimSuffix(head, " ")
		}
		if body != "" {
			if indent < 0 || margin >= 0 && margin != indent {
				return 0
			}
			margin = indent
		}
	}
	return 0
}

// A styled capture can keep background padding that a plain capture
// drops. psmux can also omit trailing blank rows. Keep every other row
// boundary and space, including indentation and blank lines in a draft.
func echoText(pane string) string {
	rows := strings.Split(pane, "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " \r")
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n")
}

// A line break in a full pane scrolls one transcript row off the top.
// Only allow a row seen before the paste, and the new blank directly
// under the last row the paste changed. A matching tail alone could be
// a draft with its first line deleted.
func (d Draft) lineBreakScrolled(before, pasted, current, text string) bool {
	base := strings.Split(before, "\n")
	old := strings.Split(pasted, "\n")
	now := strings.Split(current, "\n")
	if len(base) != len(old) || len(now) != len(old) || !slices.Contains(base, old[0]) {
		return false
	}
	last := len(old) - 1
	for last > 0 && base[last] == old[last] {
		last--
	}
	d.Footer = EditorFooter{} // the comparison below already excludes the footer
	return last > 0 && strings.TrimSpace(now[last]) == "" &&
		slices.Equal(old[1:last+1], now[:last]) && slices.Equal(old[last+1:], now[last+1:]) &&
		d.matchesPaste(before, strings.Join(old[1:last+1], "\n"), text)
}

// With room below the composer, Enter can move its footer down a row.
// The paste may already have moved that footer, so find it from the end.
// A blank between two lines of the paste is an edit.
func (d Draft) lineBreakAdded(before, pasted, current, text string) bool {
	base := strings.Split(echoText(before), "\n")
	old := strings.Split(echoText(pasted), "\n")
	now := strings.Split(echoText(current), "\n")
	if len(now) != len(old)+1 {
		return false
	}
	at := len(old)
	for i := len(base); i > 0 && at > 0 && base[i-1] == old[at-1]; i-- {
		at--
	}
	// A line shared by the message and the old footer is ambiguous.
	d.Footer = EditorFooter{} // check only the rows before the common suffix
	return at > 0 && now[at] == "" && slices.Equal(old[:at], now[:at]) && slices.Equal(old[at:], now[at+1:]) &&
		d.matchesPaste(before, strings.Join(old[:at], "\n"), text)
}

// remainingDraft waits for the composer to empty and returns a line
// of draft text if it stays filled. Each redraw restarts the wait. An
// agent that took the Enter can draw its turn starting before
// it clears the composer, and an Enter pressed then lands on the empty
// prompt that follows. A pane it cannot capture could be redrawing, so its
// error is returned rather than taken for a still pane.
func (d *Driver) remainingDraft(ctx context.Context, target string, drafted func() (Draft, error)) (Draft, error) {
	now := time.Now()
	deadline, last := now.Add(submitWait), now.Add(submitCap)
	pane, err := d.capturePlainContext(ctx, target)
	if err != nil {
		return Draft{}, err
	}
	// psmux reports the caret on the row a tool is still painting, which can
	// read as an empty composer for one frame, so an empty read must hold
	// for a second poll.
	emptied := false
	for {
		typed, err := drafted()
		if err != nil {
			return Draft{}, err
		}
		if typed.Line == "" && emptied {
			return Draft{}, nil
		}
		emptied = typed.Line == ""
		now = time.Now()
		if !emptied && (now.After(deadline) || now.After(last)) {
			// The last composer read must agree with the full-height pane
			// we just saw. Do not add a round trip before the next Enter.
			if echoText(typed.Pane) == echoText(pane) {
				typed.Pane = pane
				return typed, nil
			}
			if now.After(last) {
				return Draft{}, fmt.Errorf("%w: the pane changed during the draft check", ErrUnsubmitted)
			}
			deadline = now.Add(submitWait)
		}
		timer := time.NewTimer(echoPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Draft{}, ctx.Err()
		case <-timer.C:
		}
		next, err := d.capturePlainContext(ctx, target)
		if err != nil {
			return Draft{}, err
		}
		if next != pane {
			pane, deadline = next, time.Now().Add(submitWait)
		}
	}
}

// A pane that draws the paste some other way, as a collapsed placeholder or
// not at all, is released at the cap and submits the way it did before,
// unless the caller can see its composer fill. A composer read that fails
// here only costs the early release; confirmSubmit is what reports it.
func (d *Driver) awaitPasteEchoContext(ctx context.Context, target, before, text string, drafted func() (Draft, error)) (string, error) {
	opening := MessageOpening(text)
	if opening == "" {
		return "", nil
	}
	was := strings.Count(before, opening)
	deadline := time.Now().Add(echoWait)
	for {
		if pane, err := d.capturePlainContext(ctx, target); err == nil && strings.Count(pane, opening) > was {
			return pane, nil
		} else if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if drafted != nil {
			if draft, err := drafted(); err == nil && draft.Line != "" {
				return draft.Pane, nil
			}
		}
		if time.Now().After(deadline) {
			return "", nil
		}
		timer := time.NewTimer(echoPoll)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return "", ctx.Err()
		case <-timer.C:
		}
	}
}

// MessageOpening is the slice of a message to look for in a pane: its first
// line with anything on it, cut short because a composer wraps a long line
// and would split any longer match. A message that opens on a blank line
// still has to be waited for, so the blank lines are skipped rather than
// answered with nothing to match.
func MessageOpening(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if runes := []rune(line); len(runes) > 16 {
			line = strings.TrimSpace(string(runes[:16]))
		}
		return line
	}
	return ""
}

// paste loads text into a tmux buffer and pastes it into the session's pane.
// tmux send-keys silently stops around 1024 bytes; load-buffer does not.
func (d *Driver) pasteContext(ctx context.Context, id, text string) (SendResult, error) {
	target := PaneTarget(id)
	result := SendResult{}
	file, err := os.CreateTemp("", "am-paste-*")
	if err != nil {
		return result, fmt.Errorf("paste temp file: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if _, err := file.WriteString(text); err != nil {
		file.Close()
		return result, fmt.Errorf("paste temp write: %w", err)
	}
	if err := file.Close(); err != nil {
		return result, fmt.Errorf("paste temp close: %w", err)
	}
	// tmux buffers are server-wide, and every agent's MCP process pastes too.
	// psmux keeps them per session server, so each step goes to this one's.
	buf := fmt.Sprintf("am_paste_%d_%d", os.Getpid(), pasteSeq.Add(1))
	if _, err := d.runInContext(ctx, func() { result.Phase = SendPhaseLoadStarted }, id, "load-buffer", "-b", buf, path); err != nil {
		return result, err
	}
	result.Phase = SendPhaseLoaded
	// Preserve bracketed-paste boundaries when the pane application requests
	// them. Codex uses paste-burst detection without these markers and can
	// consume the immediately following Enter as part of the paste, leaving
	// the prompt in its composer instead of submitting it.
	//
	// -r keeps the buffer's own linefeeds instead of rewriting them to
	// carriage returns. Inside the markers both are payload, but an agent's
	// paste detection reads a CR as a typed Enter: without -r, pasting into
	// a working session can submit partway through and leave the rest to
	// queue as follow-up prompts. tmux 3.1, the oldest supported, has -r.
	if _, err := d.runInContext(ctx, func() { result.Phase = SendPhasePasteStarted }, id, "paste-buffer", "-p", "-r", "-d", "-b", buf, "-t", target); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		_, _ = d.runInContext(cleanupCtx, nil, id, "delete-buffer", "-b", buf)
		cancel()
		return result, err
	}
	result.Phase = SendPhasePasted
	return result, nil
}

// SendRaw runs one pre-assembled tmux command line. The focus path builds
// send-keys commands from fixed tokens and hex codes, so whitespace
// splitting is exact; nothing quoted ever rides through here.
func (d *Driver) SendRaw(command string) error {
	ctx, cancel := context.WithTimeout(context.Background(), CommandTimeout)
	defer cancel()
	return d.SendRawContext(ctx, command)
}

func (d *Driver) SendRawContext(ctx context.Context, command string) error {
	_, err := d.runContext(ctx, strings.Fields(command)...)
	return err
}
