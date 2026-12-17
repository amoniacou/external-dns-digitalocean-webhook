package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"sigs.k8s.io/external-dns/endpoint"
	"sigs.k8s.io/external-dns/plan"
)

// mockProvider implements provider.Provider for testing
type mockProvider struct {
	records      []*endpoint.Endpoint
	domainFilter endpoint.DomainFilter
	applyErr     error
	adjustErr    error
}

func (m *mockProvider) Records(ctx context.Context) ([]*endpoint.Endpoint, error) {
	return m.records, nil
}

func (m *mockProvider) ApplyChanges(ctx context.Context, changes *plan.Changes) error {
	return m.applyErr
}

func (m *mockProvider) AdjustEndpoints(endpoints []*endpoint.Endpoint) ([]*endpoint.Endpoint, error) {
	if m.adjustErr != nil {
		return nil, m.adjustErr
	}
	return endpoints, nil
}

func (m *mockProvider) GetDomainFilter() endpoint.DomainFilterInterface {
	return &m.domainFilter
}

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	assert.Equal(t, "127.0.0.1", cfg.Host)
	assert.Equal(t, 8888, cfg.Port)
	assert.Equal(t, "0.0.0.0", cfg.HealthHost)
	assert.Equal(t, 8080, cfg.HealthPort)
	assert.Equal(t, 30*time.Second, cfg.ReadTimeout)
	assert.Equal(t, 30*time.Second, cfg.WriteTimeout)
}

type unencodableFilter struct{}

func (unencodableFilter) Match(string) bool { return true }

func (unencodableFilter) MarshalJSON() ([]byte, error) {
	return nil, errors.New("cannot encode filter")
}

type unencodableFilterProvider struct {
	mockProvider
}

func (p *unencodableFilterProvider) GetDomainFilter() endpoint.DomainFilterInterface {
	return unencodableFilter{}
}

func captureLogs(t *testing.T) *logtest.Hook {
	t.Helper()
	hook := logtest.NewGlobal()
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(make(log.LevelHooks)) })
	return hook
}

func errorMessages(hook *logtest.Hook) []string {
	var messages []string
	for _, entry := range hook.AllEntries() {
		if entry.Level <= log.ErrorLevel {
			messages = append(messages, entry.Message)
		}
	}
	return messages
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := l.Addr().(*net.TCPAddr).Port
	require.NoError(t, l.Close())
	return port
}

func localConfig(webhookPort, healthPort int) *Config {
	return &Config{
		Host:         "127.0.0.1",
		Port:         webhookPort,
		HealthHost:   "127.0.0.1",
		HealthPort:   healthPort,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
	}
}

func startInBackground(t *testing.T, srv *Server) (<-chan error, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()
	return done, cancel
}

func waitForStart(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("Start did not return in time")
		return nil
	}
}

func TestStart_ServesBothListenersUntilContextIsCancelled(t *testing.T) {
	webhookPort, healthPort := freePort(t), freePort(t)
	filter := endpoint.NewDomainFilter([]string{"example.com"})
	srv := New(&mockProvider{domainFilter: *filter}, localConfig(webhookPort, healthPort))

	done, cancel := startInBackground(t, srv)

	healthURL := fmt.Sprintf("http://127.0.0.1:%d", healthPort)
	webhookURL := fmt.Sprintf("http://127.0.0.1:%d", webhookPort)

	require.Eventually(t, func() bool {
		resp, err := http.Get(healthURL + "/healthz")
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}, 5*time.Second, 10*time.Millisecond)

	resp, err := http.Get(webhookURL + "/")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, mediaTypeVersion, resp.Header.Get(contentTypeHeader))

	resp, err = http.Get(healthURL + "/records")
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)

	select {
	case err := <-done:
		t.Fatalf("Start returned before the context was cancelled: %v", err)
	default:
	}

	cancel()
	require.NoError(t, waitForStart(t, done))

	_, err = net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", healthPort))
	assert.Error(t, err)
	_, err = net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", webhookPort))
	assert.Error(t, err)
}

type blockingRecordsProvider struct {
	mockProvider
	entered chan struct{}
	release chan struct{}
}

func (p *blockingRecordsProvider) Records(ctx context.Context) ([]*endpoint.Endpoint, error) {
	close(p.entered)
	<-p.release
	return p.mockProvider.Records(ctx)
}

func TestStart_DrainsInFlightRequestsBeforeReturning(t *testing.T) {
	webhookPort, healthPort := freePort(t), freePort(t)
	provider := &blockingRecordsProvider{
		mockProvider: mockProvider{records: []*endpoint.Endpoint{
			endpoint.NewEndpoint("drain.example.com", endpoint.RecordTypeA, "1.2.3.4"),
		}},
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	hook := captureLogs(t)
	done, cancel := startInBackground(t, New(provider, localConfig(webhookPort, healthPort)))

	healthURL := fmt.Sprintf("http://127.0.0.1:%d/healthz", healthPort)
	require.Eventually(t, func() bool {
		resp, err := http.Get(healthURL)
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}, 5*time.Second, 10*time.Millisecond)

	type result struct {
		status  int
		records []*endpoint.Endpoint
		err     error
	}
	results := make(chan result, 1)
	go func() {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/records", webhookPort))
		if err != nil {
			results <- result{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		var records []*endpoint.Endpoint
		err = json.NewDecoder(resp.Body).Decode(&records)
		results <- result{status: resp.StatusCode, records: records, err: err}
	}()

	<-provider.entered
	cancel()

	require.Never(t, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, 1500*time.Millisecond, 10*time.Millisecond, "Start returned while a request was still in flight")

	close(provider.release)

	got := <-results
	require.NoError(t, got.err)
	assert.Equal(t, http.StatusOK, got.status)
	require.Len(t, got.records, 1)
	assert.Equal(t, "drain.example.com", got.records[0].DNSName)

	require.NoError(t, waitForStart(t, done))
	assert.Empty(t, errorMessages(hook))
}

func TestStart_FailsWhenWebhookPortIsTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = taken.Close() })
	webhookPort := taken.Addr().(*net.TCPAddr).Port

	srv := New(&mockProvider{}, localConfig(webhookPort, freePort(t)))
	done, _ := startInBackground(t, srv)

	err = waitForStart(t, done)

	assert.ErrorContains(t, err, fmt.Sprintf("failed to listen on 127.0.0.1:%d", webhookPort))
}

func TestStart_FailsWhenHealthPortIsTakenAndReleasesWebhookPort(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = taken.Close() })
	healthPort := taken.Addr().(*net.TCPAddr).Port
	webhookPort := freePort(t)

	srv := New(&mockProvider{}, localConfig(webhookPort, healthPort))
	done, _ := startInBackground(t, srv)

	err = waitForStart(t, done)

	assert.ErrorContains(t, err, fmt.Sprintf("failed to listen on 127.0.0.1:%d", healthPort))
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", webhookPort))
	require.NoError(t, err, "webhook port must be released when the health listener fails")
	_ = l.Close()
}

func TestNewServer(t *testing.T) {
	provider := &mockProvider{}

	// With nil config
	srv := New(provider, nil)
	assert.NotNil(t, srv)
	assert.Equal(t, 8888, srv.config.Port)

	// With custom config
	cfg := &Config{Host: "127.0.0.1", Port: 9999}
	srv = New(provider, cfg)
	assert.Equal(t, 9999, srv.config.Port)
}

func TestHealthHandler(t *testing.T) {
	provider := &mockProvider{}
	srv := New(provider, nil)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rr := httptest.NewRecorder()

	srv.healthHandler(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "OK", rr.Body.String())
}

func TestNegotiateHandler(t *testing.T) {
	filter := endpoint.NewDomainFilter([]string{"example.com"})
	provider := &mockProvider{
		domainFilter: *filter,
	}
	srv := New(provider, nil)
	hook := captureLogs(t)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	srv.negotiateHandler(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, mediaTypeVersion, rr.Header().Get(contentTypeHeader))
	assert.Empty(t, errorMessages(hook))
}

func TestNegotiateHandler_FailsWhenDomainFilterCannotBeEncoded(t *testing.T) {
	srv := New(&unencodableFilterProvider{}, nil)
	hook := captureLogs(t)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()

	srv.negotiateHandler(rr, req)

	assert.Equal(t, http.StatusInternalServerError, rr.Code)
	assert.Equal(t, []string{"Failed to encode domain filter"}, errorMessages(hook))
}

func TestRecordsHandler_Get(t *testing.T) {
	records := []*endpoint.Endpoint{
		endpoint.NewEndpoint("test.example.com", endpoint.RecordTypeA, "1.2.3.4"),
	}
	provider := &mockProvider{records: records}
	srv := New(provider, nil)
	hook := captureLogs(t)

	req := httptest.NewRequest(http.MethodGet, "/records", nil)
	rr := httptest.NewRecorder()

	srv.recordsHandler(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, mediaTypeVersion, rr.Header().Get(contentTypeHeader))

	var result []*endpoint.Endpoint
	err := json.NewDecoder(rr.Body).Decode(&result)
	require.NoError(t, err)
	assert.Len(t, result, 1)
	assert.Equal(t, "test.example.com", result[0].DNSName)
	assert.Empty(t, errorMessages(hook))
}

func TestRecordsHandler_Post(t *testing.T) {
	provider := &mockProvider{}
	srv := New(provider, nil)

	changes := plan.Changes{
		Create: []*endpoint.Endpoint{
			endpoint.NewEndpoint("new.example.com", endpoint.RecordTypeA, "1.2.3.4"),
		},
	}

	body, err := json.Marshal(changes)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/records", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	srv.recordsHandler(rr, req)

	assert.Equal(t, http.StatusNoContent, rr.Code)
}

type mockSoftError struct{}

func (e *mockSoftError) Error() string   { return "soft error" }
func (e *mockSoftError) SoftError() bool { return true }

func TestRecordsHandler_SoftError(t *testing.T) {
	provider := &mockProvider{
		applyErr: &mockSoftError{},
	}
	srv := New(provider, nil)

	changes := plan.Changes{}
	body, _ := json.Marshal(changes)

	req := httptest.NewRequest(http.MethodPost, "/records", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	srv.recordsHandler(rr, req)

	// Should return 200 OK for soft errors
	assert.Equal(t, http.StatusOK, rr.Code)
}

type mockNonSoftError struct{}

func (e *mockNonSoftError) Error() string   { return "not soft" }
func (e *mockNonSoftError) SoftError() bool { return false }

func TestRecordsHandler_ApplyFailure(t *testing.T) {
	tests := []struct {
		name     string
		applyErr error
	}{
		{name: "plain error", applyErr: errors.New("boom")},
		{name: "error that reports itself as not soft", applyErr: &mockNonSoftError{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := New(&mockProvider{applyErr: tt.applyErr}, nil)
			body, err := json.Marshal(plan.Changes{})
			require.NoError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/records", bytes.NewReader(body))
			rr := httptest.NewRecorder()

			srv.recordsHandler(rr, req)

			assert.Equal(t, http.StatusInternalServerError, rr.Code)
		})
	}
}

func TestRecordsHandler_MethodNotAllowed(t *testing.T) {
	provider := &mockProvider{}
	srv := New(provider, nil)

	req := httptest.NewRequest(http.MethodPut, "/records", nil)
	rr := httptest.NewRecorder()

	srv.recordsHandler(rr, req)

	assert.Equal(t, http.StatusMethodNotAllowed, rr.Code)
}

func TestRecordsHandler_InvalidBody(t *testing.T) {
	provider := &mockProvider{}
	srv := New(provider, nil)

	req := httptest.NewRequest(http.MethodPost, "/records", bytes.NewReader([]byte("invalid json")))
	rr := httptest.NewRecorder()

	srv.recordsHandler(rr, req)

	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestAdjustEndpointsHandler(t *testing.T) {
	provider := &mockProvider{}
	srv := New(provider, nil)

	endpoints := []*endpoint.Endpoint{
		endpoint.NewEndpoint("test.example.com", endpoint.RecordTypeA, "1.2.3.4"),
	}

	body, err := json.Marshal(endpoints)
	require.NoError(t, err)
	hook := captureLogs(t)

	req := httptest.NewRequest(http.MethodPost, "/adjustendpoints", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	srv.adjustEndpointsHandler(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, mediaTypeVersion, rr.Header().Get(contentTypeHeader))

	var result []*endpoint.Endpoint
	err = json.NewDecoder(rr.Body).Decode(&result)
	require.NoError(t, err)
	assert.Len(t, result, 1)
	assert.Empty(t, errorMessages(hook))
}

func TestAdjustEndpointsHandler_MethodNotAllowed(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			srv := New(&mockProvider{}, nil)

			req := httptest.NewRequest(method, "/adjustendpoints", bytes.NewReader([]byte("[]")))
			rr := httptest.NewRecorder()

			srv.adjustEndpointsHandler(rr, req)

			assert.Equal(t, http.StatusMethodNotAllowed, rr.Code)
		})
	}
}

func TestAdjustEndpointsHandler_InvalidBody(t *testing.T) {
	provider := &mockProvider{}
	srv := New(provider, nil)

	req := httptest.NewRequest(http.MethodPost, "/adjustendpoints", bytes.NewReader([]byte("invalid")))
	rr := httptest.NewRecorder()

	srv.adjustEndpointsHandler(rr, req)

	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestWebhookMuxRouting(t *testing.T) {
	filter := endpoint.NewDomainFilter([]string{"example.com"})
	provider := &mockProvider{domainFilter: *filter}
	mux := New(provider, nil).buildWebhookMux()

	cases := []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/", http.StatusOK},
		{http.MethodGet, "/records", http.StatusOK},
		{http.MethodPost, "/adjustendpoints", http.StatusBadRequest},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		assert.Equal(t, tc.status, rr.Code, "%s %s", tc.method, tc.path)
	}

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	assert.Equal(t, mediaTypeVersion, rr.Header().Get(contentTypeHeader))
}

func TestHealthMuxRouting(t *testing.T) {
	provider := &mockProvider{}
	mux := New(provider, nil).buildHealthMux()

	cases := []struct {
		path   string
		status int
	}{
		{"/healthz", http.StatusOK},
		{"/metrics", http.StatusOK},
		{"/records", http.StatusNotFound},
		{"/adjustendpoints", http.StatusNotFound},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		assert.Equal(t, tc.status, rr.Code, "GET %s", tc.path)
	}
}

func TestLoggingMiddleware(t *testing.T) {
	provider := &mockProvider{}
	srv := New(provider, nil)

	handler := srv.loggingMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestResponseWriter(t *testing.T) {
	rr := httptest.NewRecorder()
	rw := &responseWriter{ResponseWriter: rr, statusCode: http.StatusOK}

	rw.WriteHeader(http.StatusNotFound)

	assert.Equal(t, http.StatusNotFound, rw.statusCode)
	assert.Equal(t, http.StatusNotFound, rr.Code)
}
