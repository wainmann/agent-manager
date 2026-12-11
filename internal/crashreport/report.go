package crashreport

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/YoanWai/agent-manager/internal/config"
	"github.com/YoanWai/agent-manager/internal/update"
	"github.com/getsentry/sentry-go"
)

const Setting = "crash_reports"
const DefaultDSN = "https://972393581bfd9e3297a38bb4847b9371@o4512463736930304.ingest.de.sentry.io/4512582378389584"

// Reporter initializes a private SDK client only after an opted-in panic.
type Reporter struct {
	release    string
	preference func() (bool, error)
	once       sync.Once
	transport  sentry.Transport
}

func New(release string, preference func() (bool, error)) *Reporter {
	return &Reporter{release: release, preference: preference}
}

func (reporter *Reporter) enabled() (bool, error) {
	if value, set := os.LookupEnv("AGENT_MANAGER_CRASH_REPORTS"); set {
		return value == "1" || value == "true", nil
	}
	return reporter.preference()
}

func (reporter *Reporter) Repanic() {
	if value := recover(); value != nil {
		reporter.Capture()
		panic(value)
	}
}

func (reporter *Reporter) Capture() {
	reporter.once.Do(func() {
		enabled, err := reporter.enabled()
		if err != nil {
			fmt.Fprintln(os.Stderr, "agent-manager: could not read crash reporting preference")
			return
		}
		if !enabled {
			return
		}
		dsn := os.Getenv("AGENT_MANAGER_SENTRY_DSN")
		if dsn == "" {
			dsn = DefaultDSN
		}
		client, err := sentry.NewClient(sentry.ClientOptions{
			Dsn: dsn, Release: reporter.release, Environment: reporter.environment(),
			AttachStacktrace: true, MaxBreadcrumbs: -1,
			EnableTracing: false, Transport: reporter.transport,
			DisableClientReports: true, DisableTelemetryBuffer: true,
			Integrations: func([]sentry.Integration) []sentry.Integration { return nil },
			BeforeSend:   reporter.scrub,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "agent-manager: could not initialize crash reporting")
			return
		}
		defer client.Close()
		hub := sentry.NewHub(client, sentry.NewScope())
		// Arbitrary panic values can contain prompts, tokens, paths or session names.
		hub.Recover(errors.New("panic"))
		hub.Flush(2 * time.Second)
	})
}

var appFunction = regexp.MustCompile(`^(main|github\.com/YoanWai/agent-manager/internal/[a-z/]+)\.[A-Za-z0-9_.*()]+$`)

func (reporter *Reporter) environment() string {
	if update.IsRelease(reporter.release) {
		return "release"
	}
	return "dev"
}

func (reporter *Reporter) scrub(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	cfg, err := config.Default()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-manager: could not load crash reporting redactions")
		return nil
	}
	names := cfg.ToolNames()
	for index, name := range names {
		names[index] = strings.ReplaceAll(regexp.QuoteMeta(name), "-", "[-_ ]?")
	}
	cliNames := regexp.MustCompile("(?i)" + strings.Join(names, "|"))
	release := reporter.release
	clean := &sentry.Event{
		EventID: event.EventID, Timestamp: event.Timestamp,
		Level: sentry.LevelFatal, Platform: "go", Release: release, Environment: reporter.environment(),
		Tags:     map[string]string{"release": release, "os": runtime.GOOS, "arch": runtime.GOARCH},
		Contexts: map[string]sentry.Context{"os": {"name": runtime.GOOS}, "device": {"arch": runtime.GOARCH}},
	}
	exception := sentry.Exception{Type: "panic", Value: "redacted"}
	frames := []sentry.Frame{}
	for _, original := range event.Exception {
		if original.Stacktrace == nil {
			continue
		}
		for _, frame := range original.Stacktrace.Frames {
			function := frame.Module + "." + frame.Function
			if appFunction.MatchString(function) {
				frames = append(frames, sentry.Frame{Function: cliNames.ReplaceAllString(function, "<CLI>"), Lineno: frame.Lineno, InApp: true})
			}
		}
	}
	exception.Stacktrace = &sentry.Stacktrace{Frames: frames}
	clean.Exception = []sentry.Exception{exception}
	return clean
}
