package crashreport

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/getsentry/sentry-go"
)

type memoryTransport struct {
	options sentry.ClientOptions
	events  []*sentry.Event
	flush   time.Duration
	flushed bool
}

func (transport *memoryTransport) Configure(options sentry.ClientOptions) {
	transport.options = options
}
func (transport *memoryTransport) SendEvent(event *sentry.Event) {
	transport.events = append(transport.events, event)
}
func (transport *memoryTransport) Flush(timeout time.Duration) bool {
	transport.flushed = true
	transport.flush = timeout
	return true
}
func (transport *memoryTransport) FlushWithContext(ctx context.Context) bool {
	deadline, set := ctx.Deadline()
	transport.flushed = set
	transport.flush = time.Until(deadline)
	return true
}
func (transport *memoryTransport) Close() {}

func TestConsent(t *testing.T) {
	for _, test := range []struct {
		name, env       string
		config, enabled bool
	}{
		{name: "default"}, {name: "config", config: true, enabled: true},
		{name: "one", env: "1", enabled: true}, {name: "true", env: "true", enabled: true},
		{name: "zero", env: "0", config: true}, {name: "false", env: "false", config: true},
		{name: "invalid", env: "yes", config: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("AGENT_MANAGER_SENTRY_DSN", "")
			t.Setenv("AGENT_MANAGER_CRASH_REPORTS", test.env)
			if test.env == "" {
				if err := os.Unsetenv("AGENT_MANAGER_CRASH_REPORTS"); err != nil {
					t.Fatal(err)
				}
			}
			reads := 0
			reporter := New("1.2.3", func() (bool, error) { reads++; return test.config, nil })
			transport := &memoryTransport{}
			reporter.transport = transport
			if len(transport.events) != 0 || transport.options.Dsn != "" {
				t.Fatal("initialized before a panic")
			}
			reporter.Capture()
			reporter.Capture()
			want := 0
			if test.enabled {
				want = 1
			}
			if len(transport.events) != want {
				t.Fatalf("events = %d, want %d", len(transport.events), want)
			}
			if !test.enabled && transport.options.Dsn != "" {
				t.Fatal("disabled reporter initialized SDK")
			}
			if test.enabled && (transport.options.Dsn != DefaultDSN || (!transport.flushed || transport.flush > 2*time.Second)) {
				t.Fatal("DSN or flush timeout differs")
			}
			if test.env != "" && reads != 0 {
				t.Fatal("environment override read config")
			}
		})
	}
}

func TestDSNOverrideAndRepanic(t *testing.T) {
	t.Setenv("AGENT_MANAGER_CRASH_REPORTS", "true")
	t.Setenv("AGENT_MANAGER_SENTRY_DSN", "https://public@example.invalid/42")
	reporter := New("1.2.3", func() (bool, error) { return false, errors.New("must not read") })
	transport := &memoryTransport{}
	reporter.transport = transport
	original := errors.New("private panic")
	func() {
		defer func() {
			if recover() != original {
				t.Error("panic identity changed")
			}
		}()
		defer reporter.Repanic()
		panic(original)
	}()
	reporter.Capture()
	if len(transport.events) != 1 || transport.options.Dsn != "https://public@example.invalid/42" {
		t.Fatal("panic was not captured exactly once with override")
	}
	if transport.options.EnableTracing || transport.options.MaxBreadcrumbs != -1 {
		t.Fatal("unexpected data collection")
	}
	if len(transport.events[0].Exception[0].Stacktrace.Frames) == 0 {
		t.Fatal("panic stack missing")
	}
}

func TestScrubAllowlist(t *testing.T) {
	reporter := New("1.2.3", nil)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	work, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Join([]string{home, work, hostname, "/Users/alice/private", "/home/alice/private", `C:\Users\alice\private`, "session-private", "socket-private", "%42", "window-private", "--token=secret", "alice@example.invalid", "sk-private-token"}, " ")
	event := &sentry.Event{
		Message: secret, ServerName: secret, Release: secret, Environment: secret, Transaction: secret,
		User: sentry.User{Email: secret, IPAddress: secret}, Request: &sentry.Request{URL: secret},
		Contexts:    map[string]sentry.Context{"device": {"name": secret}, "runtime": {"secret": secret}},
		Tags:        map[string]string{"secret": secret},
		Breadcrumbs: []*sentry.Breadcrumb{{Message: secret, Data: map[string]any{"secret": secret}}},
		Modules:     map[string]string{secret: secret}, Attachments: []*sentry.Attachment{{Filename: secret}},
		Exception: []sentry.Exception{{Type: secret, Value: secret, Stacktrace: &sentry.Stacktrace{Frames: []sentry.Frame{
			{Function: secret, Module: secret, Filename: secret, AbsPath: secret, Vars: map[string]any{"secret": secret}},
			{Module: "github.com/YoanWai/agent-manager/internal/ui", Function: "(*Model).Update", Lineno: 42, Filename: secret, AbsPath: secret, Vars: map[string]any{"secret": secret}, ContextLine: secret},
		}}}},
	}
	clean := reporter.scrub(event, nil)
	payload, err := json.Marshal(clean)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{home, work, hostname, "alice", "session-private", "socket-private", "%42", "window-private", "--token", "sk-private-token", "secret"} {
		if strings.Contains(string(payload), private) {
			t.Errorf("payload leaks %q", private)
		}
	}
	if len(clean.Exception[0].Stacktrace.Frames) != 1 || clean.Exception[0].Stacktrace.Frames[0].Lineno != 42 {
		t.Fatal("safe program location lost")
	}
	if len(clean.Tags) != 3 || len(clean.Contexts) != 2 {
		t.Fatal("unexpected metadata")
	}
}

func TestBuildEnvironment(t *testing.T) {
	t.Setenv("AGENT_MANAGER_CRASH_REPORTS", "1")
	t.Setenv("AGENT_MANAGER_SENTRY_DSN", "https://public@example.invalid/42")
	t.Setenv("SENTRY_ENVIRONMENT", "private-environment")
	for _, test := range []struct{ version, environment string }{
		{"1.2.3", "release"}, {"nightly-abcdef01", "release"},
		{"dev", "dev"}, {"1.2.3-2-gabcdef01-dirty", "dev"},
	} {
		t.Run(test.version, func(t *testing.T) {
			reporter := New(test.version, nil)
			transport := &memoryTransport{}
			reporter.transport = transport
			reporter.Capture()
			if len(transport.events) != 1 {
				t.Fatal("panic event missing")
			}
			event := transport.events[0]
			if transport.options.Environment != test.environment || event.Environment != test.environment {
				t.Fatalf("environment = %q / %q, want %q", transport.options.Environment, event.Environment, test.environment)
			}
			if transport.options.Release != test.version || event.Release != test.version {
				t.Fatal("application version changed")
			}
		})
	}
}

func TestAgentNamesAreOmitted(t *testing.T) {
	cfg, err := config.Default()
	if err != nil {
		t.Fatal(err)
	}
	private := append(cfg.AgentToolNames(), "private-agent-name", "private-session-name")
	secret := strings.Join(private, " ")
	reporter := New("1.2.3", nil)
	event := &sentry.Event{
		Message: secret, Transaction: secret,
		Tags:        map[string]string{"agent": secret},
		Contexts:    map[string]sentry.Context{"session": {"name": secret}},
		Breadcrumbs: []*sentry.Breadcrumb{{Message: secret}},
		Exception: []sentry.Exception{{Type: secret, Value: secret, Stacktrace: &sentry.Stacktrace{Frames: []sentry.Frame{
			{Function: secret, Module: secret, Filename: secret, AbsPath: secret, Vars: map[string]any{"agent": secret}},
		}}}},
	}
	for _, name := range cfg.AgentToolNames() {
		event.Exception[0].Stacktrace.Frames = append(event.Exception[0].Stacktrace.Frames,
			sentry.Frame{Module: "main", Function: strings.ReplaceAll(name, "-", "") + "Session", Lineno: 42})
	}
	clean := reporter.scrub(event, nil)
	if len(clean.Exception[0].Stacktrace.Frames) != len(cfg.AgentToolNames()) {
		t.Fatal("safe stack locations lost")
	}
	payload, err := json.Marshal(clean)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range private {
		if strings.Contains(string(payload), name) {
			t.Errorf("payload leaks agent or session name %q", name)
		}
	}
}
