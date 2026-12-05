package execution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/delivery"
	"github.com/YoanWai/agent-manager/internal/launch"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/store"
	"github.com/YoanWai/agent-manager/internal/tmux"
)

func TestOpenCodeDeliveryFocusGateRefusalRetryAndCursorErrors(t *testing.T) {
	cfg, _ := config.Default()
	engine, _ := status.NewEngine(cfg)
	st, _ := store.Open(t.TempDir() + "/s.db")
	t.Cleanup(func() { st.Close() })
	_ = st.CreateSession(store.Session{ID: "oc", Name: "oc", Tool: "opencode", Cwd: t.TempDir(), Status: status.Idle, PendingInputs: []string{"/compact", launch.DeferredRenameDirective}})
	_, _ = st.Enqueue(store.InboxMessage{SessionID: "oc", Body: "hi", Fingerprint: "hi"}, store.DefaultInboxLimits)
	r := New(Dependencies{Store: st, Engine: engine}, OptionsFromConfig(cfg))
	cx, cy, sent := 10, 1, []string(nil)
	retPhase, retErr := tmux.SendPhaseNotStarted, delivery.ErrPrecondition
	r.cursorFn = func(string) (int, int, error) { return cx, cy, nil }
	r.deliverFn = func(_ context.Context, _ delivery.Driver, _ *status.Engine, _ string, _ config.Tool, _, text string, _ func() (bool, error)) (tmux.SendResult, error) {
		sent = append(sent, text)
		return tmux.SendResult{Phase: retPhase}, retErr
	}
	empty, modal, rewritten := "  ┃\n  ┃\n  ╹▀▀▀▀", "  Select session\n  Search: \n  ┃\n  ╹▀▀▀▀", "  ┃  /automation \n  ┃\n  ╹▀▀▀▀"
	sess, _ := st.Get("oc")
	ok1, e1 := r.maybeSendPendingInputWhenReady(sess, modal, status.Idle, true)
	ok2, e2 := r.maybeDeliverInbox(sess, modal, status.Idle, true)
	cx, cy = 5, 0
	okRef, eRef := r.maybeSendPendingInputWhenReady(sess, empty, status.Idle, true)
	afterRef, _ := st.Get("oc")
	retPhase, retErr = tmux.SendPhaseSubmitted, delivery.ErrCommandRewritten
	ok3, e3 := r.maybeSendPendingInputWhenReady(afterRef, empty, status.Idle, true)
	sess, _ = st.Get("oc")
	ok4, e4 := r.maybeSendPendingInputWhenReady(sess, rewritten, status.Idle, true)
	retErr = nil
	ok5, e5 := r.maybeSendPendingInputWhenReady(sess, empty, status.Idle, true)
	if ok1 || e1 != nil || ok2 || e2 != nil || okRef || eRef != nil || afterRef.PendingInputClaimed || !slices.Equal(afterRef.PendingInputs, []string{"/compact", launch.DeferredRenameDirective}) || ok3 || !errors.Is(e3, delivery.ErrCommandRewritten) || ok4 || e4 != nil || !ok5 || e5 != nil || len(sent) != 3 || sent[2] != launch.DeferredRenameDirective {
		t.Fatalf("got=(%v,%v %v,%v ref=%v,%v claimed=%v %v,%v %v,%v %v,%v) sent=%q", ok1, e1, ok2, e2, okRef, eRef, afterRef.PendingInputClaimed, ok3, e3, ok4, e4, ok5, e5, sent)
	}

	dir := t.TempDir()
	path, body := filepath.Join(dir, tmux.Binary), "#!/bin/sh\ncase \"$*\" in\n  *-V*) echo 'tmux 3.4'; exit 0 ;;\n  *has-session*am_alive*) exit 0 ;;\n  *) exit 1 ;;\nesac\n"
	if runtime.GOOS == "windows" {
		path, body = path+".cmd", "@echo off\r\necho %* | findstr /C:\"-V\" >nul && (echo psmux 3.4.0 & exit /b 0)\r\necho %* | findstr /C:\"has-session\" | findstr /C:\"am_alive\" >nul && exit /b 0\r\nexit /b 1\r\n"
	}
	_ = os.WriteFile(path, []byte(body), 0o700)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	r.tmux, _ = tmux.NewWithSocket("amtest_readcomposer")
	r.cursorFn = nil
	if alive, err := r.readComposer(store.Session{ID: "alive", Name: "alive", Tool: "opencode"}, empty); err == nil || alive.missing {
		t.Fatalf("alive=(%+v,%v)", alive, err)
	}
	if gone, err := r.readComposer(store.Session{ID: "gone", Name: "gone", Tool: "opencode"}, empty); err != nil || !gone.missing {
		t.Fatalf("gone=(%+v,%v)", gone, err)
	}
}
