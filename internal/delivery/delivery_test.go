package delivery

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/tmux"
)

type fakeCap struct {
	state, pane string
	err         error
}

type fakeDriver struct {
	caps          []fakeCap
	idx           int
	plain, enters int
}

func (f *fakeDriver) DisplayAndCapture(string, string) (string, string, error) {
	c := f.caps[min(f.idx, len(f.caps)-1)]
	f.idx++
	return c.state, c.pane, c.err
}

func (f *fakeDriver) SubmitTextContext(context.Context, string, string, func() (bool, error)) (tmux.SendResult, error) {
	f.plain++
	return tmux.SendResult{Phase: tmux.SendPhaseSubmitted}, nil
}

func (f *fakeDriver) SubmitWithOptionsContext(_ context.Context, _, _ string, opts tmux.SubmitOptions) (tmux.SendResult, error) {
	if opts.Guard != nil {
		if err := opts.Guard(); err != nil {
			return tmux.SendResult{}, err
		}
	}
	res := tmux.SendResult{Phase: tmux.SendPhaseSubmitted}
	for try := 1; ; try++ {
		f.enters++
		drafted, err := opts.Drafted()
		if err != nil || !drafted {
			return res, err
		}
		if try >= opts.MaxEnters {
			return res, tmux.ErrUnsubmitted
		}
	}
}

func TestParseAndSendSlashDelivery(t *testing.T) {
	for _, s := range []string{"/init", "/land-pr now", "/review\nauth", "/tmp explain this directory"} {
		if cmd, ok := ParseSlashCommand(s); !ok || cmd != strings.Fields(s)[0] || !IsSlashCommand(s) {
			t.Fatalf("%q => (%q, %v)", s, cmd, ok)
		}
	}
	for _, s := range []string{"/tmp/foo.txt", "/", "//host", " /init"} {
		if IsSlashCommand(s) {
			t.Fatalf("%q parsed as slash command", s)
		}
	}
	cfg, _ := config.Default()
	eng, _ := status.NewEngine(cfg)
	tool := cfg.Tools["opencode"]
	empty := fakeCap{state: "5,1", pane: "  ┃\n  ┃\n  ┃  Build\n  ╹▀▀▀▀"}
	capErr := errors.New("pane gone")
	for _, tc := range []struct {
		name, text  string
		caps        []fakeCap
		wantErr     error
		errSub      string
		plain, ents int
		pasted      bool
	}{
		{"plain", "/tmp/foo.txt", nil, nil, "", 1, 0, true},
		{"working_clear", "/new", []fakeCap{{state: "5,1", pane: empty.pane + "\n   ■■■⬝⬝ esc interrupt"}, empty}, nil, "", 0, 1, true},
		{"modal_after_first", "/sessions", []fakeCap{{state: "6,1", pane: "   ┃\n   ┃  Ask anything… \"x\""}, {state: "8,1", pane: "  Sessions\n  Search:\n  ┃  Build"}}, nil, "", 0, 1, true},
		{"second_enter_bar", "/review", []fakeCap{empty, {state: "10,1", pane: "  ┃  /review explain ┃\n  ┃  auth\n  ┃  Build"}, empty}, nil, "", 0, 2, true},
		{"offpane_then_clear", "/init", []fakeCap{empty, {state: "5,9", pane: "  ┃\n  ┃  /init"}, empty}, nil, "", 0, 2, true},
		{"menu_ignored_unsubmitted", "/compact", []fakeCap{empty, {state: "13,2", pane: "  ┃ /automation run ┃\n  ┃\n  ┃  /compact\n  ┃  Build"}}, tmux.ErrUnsubmitted, "", 0, 2, true},
		{"rewritten", "/compact", []fakeCap{empty, {state: "17,1", pane: "  ┃\n  ┃  /automation \n  ┃  Build"}}, ErrCommandRewritten, "", 0, 1, true},
		{"refuse_dialog", "/init", []fakeCap{{state: "5,1", pane: "  ┃\n  ┃  △ Permission required\n  ┃  enter confirm"}}, ErrPrecondition, "", 0, 0, false},
		{"refuse_unfocused", "/init", []fakeCap{{state: "5,1", pane: "  Select\n  Search:\n  ┃  Build"}}, ErrPrecondition, "", 0, 0, false},
		{"refuse_draft_below", "/init", []fakeCap{{state: "5,1", pane: "  ┃\n  ┃\n  ┃  below\n  ┃  Build\n  ╹▀▀▀▀"}}, ErrPrecondition, "", 0, 0, false},
		{"capture_err", "/init", []fakeCap{{err: capErr}}, capErr, "", 0, 0, false},
		{"bad_cursor", "/init", []fakeCap{{state: "x,y", pane: empty.pane}}, nil, "invalid cursor", 0, 0, false},
	} {
		drv := &fakeDriver{caps: tc.caps}
		res, err := Send(context.Background(), drv, eng, "opencode", tool, "s1", tc.text, nil)
		badErr := (tc.wantErr != nil && !errors.Is(err, tc.wantErr)) || (tc.errSub != "" && (err == nil || !strings.Contains(err.Error(), tc.errSub))) || (tc.wantErr == nil && tc.errSub == "" && err != nil)
		if badErr || res.PasteMayHaveStarted() != tc.pasted || drv.plain != tc.plain || drv.enters != tc.ents {
			t.Errorf("%s: got (%+v, %v) plain=%d enters=%d", tc.name, res, err, drv.plain, drv.enters)
		}
	}
}
