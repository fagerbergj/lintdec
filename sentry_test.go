package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/getsentry/sentry-go"
)

type capturedEnvelope struct {
	raw   string
	event sentry.Event
}

func newTestSentryServer(t *testing.T) (dsn string, getEvents func() []capturedEnvelope, count *atomic.Int32) {
	t.Helper()
	var mu sync.Mutex
	var events []capturedEnvelope
	reqCount := &atomic.Int32{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		body, err := readRequestBody(r)
		if err != nil {
			t.Errorf("read sentry envelope body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		ev, ok := parseEnvelopeEvent(t, body)
		if ok {
			mu.Lock()
			events = append(events, capturedEnvelope{raw: string(body), event: ev})
			mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"ok"}`))
	}))
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse test server url: %v", err)
	}
	dsn = fmt.Sprintf("http://publickey@%s/1", u.Host)
	getEvents = func() []capturedEnvelope {
		mu.Lock()
		defer mu.Unlock()
		out := make([]capturedEnvelope, len(events))
		copy(out, events)
		return out
	}
	return dsn, getEvents, reqCount
}

func readRequestBody(r *http.Request) ([]byte, error) {
	defer r.Body.Close()
	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		return io.ReadAll(gz)
	}
	return io.ReadAll(r.Body)
}

func parseEnvelopeEvent(t *testing.T, raw []byte) (sentry.Event, bool) {
	t.Helper()
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	for i := 1; i+1 < len(lines); i += 2 {
		var itemHeader struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(lines[i], &itemHeader); err != nil {
			continue
		}
		if itemHeader.Type != "event" {
			continue
		}
		var ev sentry.Event
		if err := json.Unmarshal(lines[i+1], &ev); err != nil {
			t.Errorf("unmarshal sentry event payload: %v", err)
			return sentry.Event{}, false
		}
		return ev, true
	}
	return sentry.Event{}, false
}

func clearSentryEnv(t *testing.T) {
	t.Helper()
	t.Setenv("LINTDEC_SENTRY_DSN", "")
	t.Setenv("SENTRY_DSN", "")
	t.Setenv("LINTDEC_SENTRY_ENVIRONMENT", "")
	t.Cleanup(flushSentry)
}

func TestSentryDisabledWhenDSNUnset(t *testing.T) {
	clearSentryEnv(t)
	flushSentry()

	beforeGoroutines := runtime.NumGoroutine()
	if err := initSentry(); err != nil {
		t.Fatalf("initSentry with empty DSN returned error: %v", err)
	}
	if sentryEnabled.Load() {
		t.Fatal("sentryEnabled should be false when DSN is unset")
	}
	if cl := sentry.CurrentHub().Client(); cl != nil && (cl.IsEnabled() || cl.Options().Dsn != "") {
		t.Fatalf("sentry client should remain disabled when DSN is unset (enabled=%v dsn=%q)", cl.IsEnabled(), cl.Options().Dsn)
	}

	captureError(errors.New("should not be sent"))
	flushSentry()

	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > beforeGoroutines {
		t.Errorf("unset DSN spawned goroutines: before=%d after=%d", beforeGoroutines, afterGoroutines)
	}

	// CapturePanicAndFlush must leave panics untouched when disabled.
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		defer CapturePanicAndFlush()
		panic("raw panic")
	}()
	if recovered != "raw panic" {
		t.Fatalf("recovered = %v, want %q", recovered, "raw panic")
	}
}

func TestSentryInvalidDSNDisablesGracefully(t *testing.T) {
	clearSentryEnv(t)
	t.Setenv("LINTDEC_SENTRY_DSN", "://not-a-valid-dsn")

	if err := initSentry(); err == nil {
		t.Fatal("expected error for malformed DSN")
	}
	if sentryEnabled.Load() {
		t.Fatal("sentryEnabled should remain false after invalid DSN")
	}
}

func TestSentryCapturesErrorWithMetadataAndScrubbing(t *testing.T) {
	clearSentryEnv(t)
	dsn, getEvents, _ := newTestSentryServer(t)

	prevVersion := version
	version = "1.2.3"
	t.Cleanup(func() { version = prevVersion })

	t.Setenv("LINTDEC_SENTRY_DSN", dsn)
	t.Setenv("SENTRY_DSN", "http://ignored@127.0.0.1:1/9")
	t.Setenv("LINTDEC_SENTRY_ENVIRONMENT", "staging")

	if err := initSentry(); err != nil {
		t.Fatalf("initSentry: %v", err)
	}

	sentry.AddBreadcrumb(&sentry.Breadcrumb{
		Category: "http",
		Message:  "calling provider with OPENROUTER_API_KEY=sk-or-v1-breadcrumb999 and Authorization: Bearer bc-jwt-token-123",
		Data: map[string]any{
			"Authorization": "Bearer header-secret-xyz",
			"OPENAI_API_KEY": "sk-proj-bcdata12345678",
			"safe_key":      "keep-me",
		},
	})
	sentry.ConfigureScope(func(scope *sentry.Scope) {
		scope.SetTag("API_KEY", "tag-secret-val")
		scope.SetTag("provider", "openrouter")
		scope.SetTag("note", "Bearer tag-bearer-secret")
		scope.SetContext("runtime_cfg", sentry.Context{
			"ANTHROPIC_API_KEY": "sk-ant-ctxsecret123456",
			"GEMINI_API_KEY":    "AIzaSyContextSecret1234567890",
			"nested": map[string]any{
				"GITHUB_TOKEN": "ghp_1234567890abcdef123456",
				"label":        "safe-nested",
			},
		})
	})

	captureError(errors.New("request failed: Authorization: Bearer err-bearer-secret, sk-or-v1-inlinekey987654, SECRET=topsecretval, --api-key=cli-flag-secret"))
	// Canceled and nil errors must not be sent.
	captureError(nil)
	captureError(context.Canceled)
	captureError(fmt.Errorf("wrapped: %w", context.Canceled))
	flushSentry()

	events := getEvents()
	if len(events) != 1 {
		t.Fatalf("received %d events, want 1", len(events))
	}
	got := events[0]
	if got.event.Release != "lintdec@1.2.3" {
		t.Errorf("release = %q, want %q", got.event.Release, "lintdec@1.2.3")
	}
	if got.event.Environment != "staging" {
		t.Errorf("environment = %q, want %q", got.event.Environment, "staging")
	}

	secrets := []string{
		"sk-or-v1-breadcrumb999",
		"bc-jwt-token-123",
		"header-secret-xyz",
		"sk-proj-bcdata12345678",
		"tag-secret-val",
		"tag-bearer-secret",
		"sk-ant-ctxsecret123456",
		"AIzaSyContextSecret1234567890",
		"ghp_1234567890abcdef123456",
		"err-bearer-secret",
		"sk-or-v1-inlinekey987654",
		"topsecretval",
		"cli-flag-secret",
	}
	for _, secret := range secrets {
		if strings.Contains(got.raw, secret) {
			t.Errorf("sentry envelope leaked secret %q:\n%s", secret, got.raw)
		}
	}
	if !strings.Contains(got.raw, redactedPlaceholder) {
		t.Errorf("expected %s placeholder in scrubbed envelope", redactedPlaceholder)
	}
	if got.event.Tags["provider"] != "openrouter" {
		t.Errorf("non-sensitive tag altered: got %q, want %q", got.event.Tags["provider"], "openrouter")
	}
	if got.event.Tags["API_KEY"] != redactedPlaceholder {
		t.Errorf("sensitive tag API_KEY = %q, want %q", got.event.Tags["API_KEY"], redactedPlaceholder)
	}
}

func TestSentryCapturesPanicAndFallbackDSN(t *testing.T) {
	clearSentryEnv(t)
	dsn, getEvents, _ := newTestSentryServer(t)

	prevVersion := version
	version = "0.9.0"
	t.Cleanup(func() { version = prevVersion })

	// Only fallback SENTRY_DSN is set; environment defaults to "cli".
	t.Setenv("SENTRY_DSN", dsn)

	if err := initSentry(); err != nil {
		t.Fatalf("initSentry: %v", err)
	}

	panicMsg := "boom with OPENAI_API_KEY=sk-proj-panicsecret1234 and TOKEN=panic-tok-xyz"
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		defer CapturePanicAndFlush()
		panic(panicMsg)
	}()

	if recovered != panicMsg {
		t.Fatalf("CapturePanicAndFlush did not re-panic original value: got %v", recovered)
	}

	events := getEvents()
	if len(events) != 1 {
		t.Fatalf("received %d events, want 1", len(events))
	}
	got := events[0]
	if got.event.Release != "lintdec@0.9.0" {
		t.Errorf("release = %q, want %q", got.event.Release, "lintdec@0.9.0")
	}
	if got.event.Environment != "cli" {
		t.Errorf("environment = %q, want %q", got.event.Environment, "cli")
	}
	if got.event.Level != sentry.LevelFatal {
		t.Errorf("level = %q, want %q", got.event.Level, sentry.LevelFatal)
	}
	if !strings.Contains(got.event.Message, redactedPlaceholder) {
		t.Errorf("panic message = %q, expected %s", got.event.Message, redactedPlaceholder)
	}
	for _, secret := range []string{"sk-proj-panicsecret1234", "panic-tok-xyz"} {
		if strings.Contains(got.raw, secret) {
			t.Errorf("panic envelope leaked secret %q:\n%s", secret, got.raw)
		}
	}
}

func TestScrubSentryEventRequestAndNestedValues(t *testing.T) {
	ev := &sentry.Event{
		Message:     "connect https://alice:s3cr3tpass@proxy.example.com/v1 failed with AIzaSyDummyKey1234567890123456",
		Transaction: "POST https://bob:hunter2@api.example.com",
		Request: &sentry.Request{
			URL:         "https://api.example.com/v1?api_key=query-secret-val",
			QueryString: "token=qs-token-123&ok=1",
			Data:        `{"ANTHROPIC_API_KEY":"sk-ant-bodysecret12345"}`,
			Cookies:     "session=cookie-secret",
			Headers: map[string]string{
				"Authorization": "Bearer hdr-secret",
				"X-API-Key":     "x-key-secret",
				"Content-Type":  "application/json",
			},
			Env: map[string]string{
				"OPENROUTER_API_KEY": "sk-or-v1-envsecret12345",
				"PATH":               "/usr/bin",
			},
		},
		Contexts: map[string]sentry.Context{
			"credentials": {"k": "raw-cred"},
			"misc": {
				"list":    []any{"sk-proj-slicelist123456", "clean"},
				"strings": []string{"Bearer slice-bearer-tok", "ok"},
			},
		},
	}

	got := scrubSentryEvent(ev, nil)
	rawBytes, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal scrubbed event: %v", err)
	}
	raw := string(rawBytes)
	for _, secret := range []string{
		"s3cr3tpass", "AIzaSyDummyKey1234567890123456", "hunter2",
		"query-secret-val", "qs-token-123", "sk-ant-bodysecret12345",
		"cookie-secret", "hdr-secret", "x-key-secret", "sk-or-v1-envsecret12345",
		"raw-cred", "sk-proj-slicelist123456", "slice-bearer-tok",
	} {
		if strings.Contains(raw, secret) {
			t.Errorf("scrubbed event leaked %q:\n%s", secret, raw)
		}
	}
	if got.Request.Headers["Content-Type"] != "application/json" {
		t.Errorf("safe header altered: %q", got.Request.Headers["Content-Type"])
	}
	if got.Request.Env["PATH"] != "/usr/bin" {
		t.Errorf("safe env altered: %q", got.Request.Env["PATH"])
	}
}

func TestExpectedLintFindingsDoNotReportToSentry(t *testing.T) {
	clearSentryEnv(t)
	dsn, _, reqCount := newTestSentryServer(t)
	t.Setenv("LINTDEC_SENTRY_DSN", dsn)

	// 1. Direct lint report emission with findings (exit code 1).
	t.Chdir(t.TempDir())
	if err := initSentry(); err != nil {
		t.Fatalf("initSentry: %v", err)
	}
	var exitCode int
	_ = captureStdout(t, func() {
		exitCode = emitReport(
			poolResult{findings: []Finding{{Rule: "todo-no-owner", Severity: "warning", Confidence: 0.95, File: "a.go", Line: 1, Message: "missing owner"}}},
			"info",
			"json",
			1,
			newProgress(1, true),
			false,
		)
	})
	flushSentry()
	if exitCode != 1 {
		t.Fatalf("emitReport exitCode = %d, want 1", exitCode)
	}
	if reqCount.Load() != 0 {
		t.Fatalf("expected 0 Sentry requests for lint findings, got %d", reqCount.Load())
	}

	// 2. Full CLI run via runMain producing exit code 1 from a real lint finding.
	modelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		resp := map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"todo-no-owner":{"lint":true,"severity":"med","confidence":0.99,"line":1,"reason":"missing owner"}}`,
				},
			}},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer modelSrv.Close()

	sample := filepath.Join(t.TempDir(), "sample.go")
	if err := os.WriteFile(sample, []byte("package sample\n\n// TODO: fix later\nfunc f() {}\n"), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}

	_ = captureStdout(t, func() {
		exitCode = runMain([]string{
			"--rules", "todo-no-owner",
			"--base-url", modelSrv.URL,
			"--protocol", "openai",
			"--model", "test-model",
			"--api-key", "sk-test-unused123456",
			"--no-cache",
			"--quiet",
			"--out", "json",
			sample,
		})
	})
	if exitCode != 1 {
		t.Fatalf("runMain lint with findings exitCode = %d, want 1", exitCode)
	}
	if reqCount.Load() != 0 {
		t.Fatalf("expected 0 Sentry requests after runMain lint findings, got %d", reqCount.Load())
	}
}
