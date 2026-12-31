package logger

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRequestLoggerPropagatesIncomingRequestID(t *testing.T) {
	var logs bytes.Buffer
	originalLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(originalLogger)
	})

	const requestID = "incoming-request-id"
	handler := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := RequestID(r.Context()); got != requestID {
			t.Errorf("RequestID() = %q, want %q", got, requestID)
		}
		FromContext(r.Context(), ForComponent("test")).Info("handler log")
		w.WriteHeader(http.StatusAccepted)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-ID", requestID)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if got := rec.Header().Get("X-Request-ID"); got != requestID {
		t.Errorf("response X-Request-ID = %q, want %q", got, requestID)
	}
	if rec.Code != http.StatusAccepted {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusAccepted)
	}
	if got := strings.Count(logs.String(), `"request_id":"`+requestID+`"`); got != 2 {
		t.Errorf("request ID appeared in %d log entries, want 2; logs: %s", got, logs.String())
	}
}

func TestRequestLoggerGeneratesRequestID(t *testing.T) {
	var requestID string
	handler := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID = RequestID(r.Context())
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if _, err := uuid.Parse(requestID); err != nil {
		t.Fatalf("generated request ID %q is not a UUID: %v", requestID, err)
	}
	if got := rec.Header().Get("X-Request-ID"); got != requestID {
		t.Errorf("response X-Request-ID = %q, want %q", got, requestID)
	}
}

type deadlineResponseWriter struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *deadlineResponseWriter) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func TestResponseWriterInterceptorUnwrapsResponseController(t *testing.T) {
	recorder := &deadlineResponseWriter{ResponseRecorder: httptest.NewRecorder()}
	interceptor := &responseWriterInterceptor{ResponseWriter: recorder}
	deadline := time.Now()

	if err := http.NewResponseController(interceptor).SetWriteDeadline(deadline); err != nil {
		t.Fatalf("SetWriteDeadline() error = %v", err)
	}
	if !recorder.deadline.Equal(deadline) {
		t.Errorf("underlying writer deadline = %v, want %v", recorder.deadline, deadline)
	}
}

func TestRequestIDIsAvailableToJSONLogs(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	FromContext(WithRequestID(t.Context(), "request-123"), log).Info("test")

	var entry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &entry); err != nil {
		t.Fatalf("unmarshal log entry: %v", err)
	}
	if entry["request_id"] != "request-123" {
		t.Errorf("request_id = %v, want request-123", entry["request_id"])
	}
}
