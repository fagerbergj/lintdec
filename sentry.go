package main

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/getsentry/sentry-go"
)

const (
	defaultSentryEnvironment = "cli"
	sentryFlushTimeout       = 2 * time.Second
	redactedPlaceholder      = "[REDACTED]"
)

var sentryEnabled atomic.Bool

type scrubPattern struct {
	re   *regexp.Regexp
	repl string
}

var sensitiveKeySubstrings = []string{
	"authorization",
	"api_key",
	"apikey",
	"api-key",
	"token",
	"secret",
	"password",
	"passwd",
	"credential",
	"cookie",
	"private_key",
	"private-key",
}

var secretPatterns = []scrubPattern{
	{regexp.MustCompile(`(?i)(\b(?:authorization|proxy-authorization)\b["']?\s*[:=]\s*["']?)(?:(?:bearer|basic)\s+)?[^\s,"'&;}\]]+`), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9\-._~+/]+=*`), "${1} " + redactedPlaceholder},
	{regexp.MustCompile(`(?i)(\bx-api-key\b["']?\s*[:=]\s*["']?)[^\s,"'&;}\]]+`), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`(?i)(\b[A-Z0-9_.-]*(?:API[_-]?KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL)[A-Z0-9_.-]*\b["']?\s*[:=]\s*["']?)([^\s,"'&;}\]]+)`), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`(?i)(--api-key(?:=|\s+))([^\s"']+)`), "${1}" + redactedPlaceholder},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{8,}\b`), redactedPlaceholder},
	{regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{16,}\b`), redactedPlaceholder},
	{regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{16,})\b`), redactedPlaceholder},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), redactedPlaceholder},
	{regexp.MustCompile(`(https?://)([^:@/\s]+):([^@/\s]+)@`), "${1}" + redactedPlaceholder + ":" + redactedPlaceholder + "@"},
}

func sentryDSN() string {
	if dsn := strings.TrimSpace(os.Getenv("LINTDEC_SENTRY_DSN")); dsn != "" {
		return dsn
	}
	return strings.TrimSpace(os.Getenv("SENTRY_DSN"))
}

func sentryEnvironment() string {
	if env := strings.TrimSpace(os.Getenv("LINTDEC_SENTRY_ENVIRONMENT")); env != "" {
		return env
	}
	return defaultSentryEnvironment
}

func sentryRelease() string {
	v := strings.TrimSpace(version)
	if v == "" {
		v = "dev"
	}
	return "lintdec@" + v
}

// initSentry enables opt-in Sentry/GlitchTip reporting only when a DSN is configured.
// When unset, it returns immediately without invoking sentry.Init or spawning goroutines.
func initSentry() error {
	dsn := sentryDSN()
	if dsn == "" {
		sentryEnabled.Store(false)
		return nil
	}
	err := sentry.Init(sentry.ClientOptions{
		Dsn:                  dsn,
		Environment:          sentryEnvironment(),
		Release:              sentryRelease(),
		AttachStacktrace:     true,
		EnableTracing:        false,
		DisableClientReports: true,
		BeforeSend:           scrubSentryEvent,
	})
	if err != nil {
		sentryEnabled.Store(false)
		return err
	}
	sentryEnabled.Store(true)
	return nil
}

// flushSentry drains queued events and closes the active client to stop transport goroutines.
func flushSentry() {
	if !sentryEnabled.Swap(false) {
		return
	}
	hub := sentry.CurrentHub()
	hub.Flush(sentryFlushTimeout)
	if cl := hub.Client(); cl != nil {
		cl.Close()
		hub.BindClient(nil)
	}
	if scope := hub.Scope(); scope != nil {
		scope.Clear()
	}
}

// CapturePanicAndFlush reports a recovered panic to Sentry, flushes, and re-panics.
func CapturePanicAndFlush() {
	if !sentryEnabled.Load() {
		return
	}
	r := recover()
	if r == nil {
		return
	}
	sentry.CurrentHub().Recover(r)
	flushSentry()
	panic(r)
}

// captureError reports an unexpected internal error when Sentry is enabled.
func captureError(err error) {
	if err == nil || !sentryEnabled.Load() || errors.Is(err, context.Canceled) {
		return
	}
	sentry.CaptureException(err)
}

func scrubSentryEvent(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	if event == nil {
		return nil
	}
	event.Message = scrubString(event.Message)
	event.Transaction = scrubString(event.Transaction)
	for i := range event.Exception {
		event.Exception[i].Type = scrubString(event.Exception[i].Type)
		event.Exception[i].Value = scrubString(event.Exception[i].Value)
	}
	scrubStringMap(event.Tags)
	for name, ctxMap := range event.Contexts {
		if isSensitiveKey(name) {
			event.Contexts[name] = sentry.Context{"value": redactedPlaceholder}
			continue
		}
		scrubAnyMap(ctxMap)
	}
	for _, bc := range event.Breadcrumbs {
		if bc == nil {
			continue
		}
		bc.Message = scrubString(bc.Message)
		scrubAnyMap(bc.Data)
	}
	scrubRequest(event.Request)
	return event
}

func scrubRequest(req *sentry.Request) {
	if req == nil {
		return
	}
	req.URL = scrubString(req.URL)
	req.QueryString = scrubString(req.QueryString)
	req.Data = scrubString(req.Data)
	if req.Cookies != "" {
		req.Cookies = redactedPlaceholder
	}
	scrubStringMap(req.Headers)
	scrubStringMap(req.Env)
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	for _, sub := range sensitiveKeySubstrings {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}

func scrubString(s string) string {
	if s == "" {
		return s
	}
	out := s
	for _, p := range secretPatterns {
		out = p.re.ReplaceAllString(out, p.repl)
	}
	return out
}

func scrubStringMap(m map[string]string) {
	for k, v := range m {
		if isSensitiveKey(k) {
			m[k] = redactedPlaceholder
		} else {
			m[k] = scrubString(v)
		}
	}
}

func scrubAnyMap(m map[string]any) {
	for k, v := range m {
		if isSensitiveKey(k) {
			m[k] = redactedPlaceholder
		} else {
			m[k] = scrubValue(v)
		}
	}
}

func scrubValue(v any) any {
	switch val := v.(type) {
	case string:
		return scrubString(val)
	case map[string]any:
		scrubAnyMap(val)
		return val
	case map[string]string:
		scrubStringMap(val)
		return val
	case []any:
		for i, elem := range val {
			val[i] = scrubValue(elem)
		}
		return val
	case []string:
		for i, elem := range val {
			val[i] = scrubString(elem)
		}
		return val
	default:
		return v
	}
}
