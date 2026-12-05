package delivery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/status"
	"github.com/YoanWai/agent-manager/internal/tmux"
)

var (
	ErrCommandRewritten = errors.New("command menu rewrote the slash command")
	ErrPrecondition     = errors.New("composer is not ready for slash command")
)

type Driver interface {
	SubmitTextContext(ctx context.Context, id, text string, drafted func() (bool, error)) (tmux.SendResult, error)
	SubmitWithOptionsContext(ctx context.Context, id, text string, opts tmux.SubmitOptions) (tmux.SendResult, error)
	DisplayAndCapture(id, format string) (string, string, error)
}

// slashSubmitCap bounds each Enter wait so two tries fit inside tmux.CommandTimeout.
const slashSubmitCap = 1500 * time.Millisecond

// ParseSlashCommand returns the leading single-segment /command token (including
// single-component paths like /tmp, because OpenCode opens its menu for any
// leading /token and supports custom commands); multi-segment paths stay prompts.
func ParseSlashCommand(prompt string) (string, bool) {
	if !strings.HasPrefix(prompt, "/") {
		return "", false
	}
	token := prompt[1:]
	if idx := strings.IndexFunc(token, unicode.IsSpace); idx >= 0 {
		token = token[:idx]
	}
	if token == "" || strings.Contains(token, "/") {
		return "", false
	}
	return "/" + token, true
}

func IsSlashCommand(prompt string) bool { _, ok := ParseSlashCommand(prompt); return ok }

func CheckPreconditions(engine *status.Engine, toolName, plain string, caretX, caretY int) error {
	if engine.TypingHold(toolName, plain) == status.Waiting {
		return fmt.Errorf("%w: session is waiting on a dialog", ErrPrecondition)
	}
	rows := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
	if !engine.HasComposerFocus(toolName, rows, caretX, caretY) {
		return fmt.Errorf("%w: composer is not focused", ErrPrecondition)
	}
	if _, hasText := engine.ComposerText(toolName, rows, caretX, caretY); hasText || status.HasDraftBeforeCaret(engine, toolName, rows, caretX, caretY) {
		return fmt.Errorf("%w: composer already has a draft", ErrPrecondition)
	}
	return nil
}

func InspectPostEnter(engine *status.Engine, toolName, wantCmd, plain string, caretX, caretY int) (bool, string, error) {
	rows := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
	if caretY < 0 || caretY >= len(rows) {
		return true, "", nil
	}
	if !engine.HasComposerFocus(toolName, rows, caretX, caretY) {
		return false, "", nil
	}
	text, hasText := engine.ComposerText(toolName, rows, caretX, caretY)
	if !hasText {
		return false, "", nil
	}
	if gotCmd, ok := ParseSlashCommand(text); !ok || gotCmd != wantCmd {
		return false, text, fmt.Errorf("%w: %s became %q", ErrCommandRewritten, wantCmd, text)
	}
	return true, text, nil
}

func Send(ctx context.Context, driver Driver, engine *status.Engine, toolName string, tool config.Tool, sessionID, text string, drafted func() (bool, error)) (tmux.SendResult, error) {
	wantCmd, isSlash := ParseSlashCommand(text)
	if !tool.SlashCommandMenu || !isSlash {
		return driver.SubmitTextContext(ctx, sessionID, text, drafted)
	}
	return driver.SubmitWithOptionsContext(ctx, sessionID, text, tmux.SubmitOptions{
		Guard: func() error {
			x, y, plain, err := capturePlain(driver, engine, toolName, sessionID)
			if err != nil {
				return err
			}
			return CheckPreconditions(engine, toolName, plain, x, y)
		},
		Drafted: func() (bool, error) {
			x, y, plain, err := capturePlain(driver, engine, toolName, sessionID)
			if err != nil {
				return false, err
			}
			stillDrafted, _, err := InspectPostEnter(engine, toolName, wantCmd, plain, x, y)
			return stillDrafted, err
		},
		MaxEnters: 2,
		SubmitCap: slashSubmitCap,
	})
}

func capturePlain(driver Driver, engine *status.Engine, toolName, sessionID string) (x, y int, plain string, err error) {
	state, rawPane, err := driver.DisplayAndCapture(sessionID, "#{cursor_x},#{cursor_y}")
	if err != nil {
		return 0, 0, "", err
	}
	if _, err := fmt.Sscanf(strings.TrimSpace(state), "%d,%d", &x, &y); err != nil {
		return 0, 0, "", fmt.Errorf("tmux reported invalid cursor %q for session %s: %w", state, sessionID, err)
	}
	return x, y, engine.Plain(toolName, rawPane), nil
}
