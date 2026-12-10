package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/thec1oud/billing/internal/config"
	invoiceservice "github.com/thec1oud/billing/internal/invoice/service"
	ppiservice "github.com/thec1oud/billing/internal/ppi/service"
	itemservice "github.com/thec1oud/billing/internal/purchasable_item/service"
)

func TestDevelopmentRoutesUnavailableWhenDisabled(t *testing.T) {
	ppi := ppiservice.NewService(nil, nil, nil, nil)
	server := NewServer(&config.Config{AppPort: 0}, Deps{
		InvoiceService:         &invoiceservice.Service{},
		PPIService:             ppi,
		PurchasableItemService: itemservice.NewService(nil),
	})

	for _, path := range []string{
		"/api/v1/dev/invoices/generate",
		"/api/v1/webhooks/fake",
	} {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, path, nil)
			response := httptest.NewRecorder()
			server.Handler().ServeHTTP(response, request)
			if response.Code != http.StatusNotFound {
				t.Fatalf("POST %s returned %d, want %d", path, response.Code, http.StatusNotFound)
			}
		})
	}

	if _, registered := ppi.GetAdapter("fake"); registered {
		t.Fatal("fake adapter should not be registered by default")
	}

	readyRequest := httptest.NewRequest(http.MethodGet, "/ready", nil)
	readyResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(readyResponse, readyRequest)
	if readyResponse.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /ready returned %d, want %d", readyResponse.Code, http.StatusServiceUnavailable)
	}
	if server.srv.ReadHeaderTimeout != config.DefaultHTTPReadHeaderTimeout ||
		server.srv.ReadTimeout != config.DefaultHTTPReadTimeout ||
		server.srv.WriteTimeout != config.DefaultHTTPWriteTimeout ||
		server.srv.IdleTimeout != config.DefaultHTTPIdleTimeout {
		t.Fatal("HTTP server did not apply default timeouts")
	}
}

func TestReadinessHandlerChecksBothDependencies(t *testing.T) {
	var databaseChecked, brokerChecked bool
	handler := readinessHandler(
		func(context.Context) error {
			databaseChecked = true
			return nil
		},
		func(context.Context) error {
			brokerChecked = true
			return nil
		},
		slog.Default(),
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ready", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("readiness status = %d, want %d", response.Code, http.StatusOK)
	}
	if !databaseChecked || !brokerChecked {
		t.Fatalf("readiness checks: database=%t broker=%t; want both true", databaseChecked, brokerChecked)
	}
}

func TestShutdownWaitsForActiveRequestsAfterTimeout(t *testing.T) {
	tracker := newRequestTracker()
	entered := make(chan struct{})
	finished := make(chan struct{})
	handler := tracker.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(finished)
	}))
	httpServer := &http.Server{Handler: handler}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = httpServer.Serve(listener)
	}()

	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		_, _ = http.Get("http://" + listener.Addr().String())
	}()
	<-entered

	shutdownCtx, cancel := context.WithCancel(context.Background())
	cancel()
	server := &Server{srv: httpServer, log: slog.Default(), requests: tracker}
	err = server.Shutdown(shutdownCtx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Shutdown() error = %v, want context cancellation", err)
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("Shutdown() returned before the active request finished")
	}
	<-requestDone
}
