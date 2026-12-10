package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	accountHandlers "github.com/thec1oud/billing/internal/account/handler"
	"github.com/thec1oud/billing/internal/config"
	"github.com/thec1oud/billing/internal/infra/logger"
	invoiceHandlers "github.com/thec1oud/billing/internal/invoice/handler"
	planHandlers "github.com/thec1oud/billing/internal/plan/handler"
	ppiHandlers "github.com/thec1oud/billing/internal/ppi/handler"
	itemHandlers "github.com/thec1oud/billing/internal/purchasable_item/handler"
	subscriptionHandlers "github.com/thec1oud/billing/internal/subscription/handler"
	tariffHandlers "github.com/thec1oud/billing/internal/tariff/handler"
)

type Server struct {
	srv      *http.Server
	log      *slog.Logger
	requests *requestTracker
}

type brokerReadiness interface {
	Ready(context.Context) error
}

// NewServer wires all module route handlers onto the mux and configures the HTTP server.
func NewServer(cfg *config.Config, deps Deps) *Server {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	log := logger.ForComponent("http_server")
	mux.Handle("GET /ready", readinessHandler(
		func(ctx context.Context) error {
			if deps.Pool == nil {
				return errors.New("database pool is not configured")
			}
			return deps.Pool.Ping(ctx)
		},
		func(ctx context.Context) error {
			if deps.Broker == nil {
				return errors.New("message broker is not configured")
			}
			checker, ok := deps.Broker.(brokerReadiness)
			if !ok {
				return errors.New("message broker does not support readiness checks")
			}
			return checker.Ready(ctx)
		},
		log,
	))

	if deps.AccountService != nil {
		accountHandler := accountHandlers.NewAccountHandler(deps.AccountService)
		mux.HandleFunc("POST /api/v1/accounts", accountHandler.HandleCreate)
		mux.HandleFunc("GET /api/v1/accounts/{accountID}", accountHandler.HandleGet)
		mux.HandleFunc("POST /api/v1/accounts/{accountID}/activate", accountHandler.HandleActivate)
		mux.HandleFunc("POST /api/v1/accounts/{accountID}/suspend", accountHandler.HandleSuspend)
		mux.HandleFunc("POST /api/v1/accounts/{accountID}/reactivate", accountHandler.HandleReactivate)
		mux.HandleFunc("POST /api/v1/accounts/{accountID}/close", accountHandler.HandleClose)
		mux.HandleFunc("POST /api/v1/accounts/{accountID}/payment-methods", accountHandler.HandleAddPaymentMethod)
	}

	if deps.TariffService != nil && deps.Pool != nil {
		tariffHandler := tariffHandlers.NewTariffHandler(deps.TariffService)
		mux.HandleFunc("POST /api/v1/tariffs", tariffHandler.HandleCreateTariff)
	}

	if deps.PlanService != nil && deps.Pool != nil {
		planHandler := planHandlers.NewPlanHandler(deps.PlanService)
		mux.HandleFunc("POST /api/v1/plans", planHandler.HandleCreatePlan)
		mux.HandleFunc("GET /api/v1/plans", planHandler.HandleListPlans)
	}

	if deps.PurchasableItemService != nil {
		itemHandler := itemHandlers.NewPurchasableItemHandler(deps.PurchasableItemService)
		mux.HandleFunc("GET /api/v1/purchasable-items", itemHandler.HandleList)
	}

	if deps.InvoiceService != nil {
		invoiceHandler := invoiceHandlers.NewInvoiceHandler(deps.InvoiceService, deps.PPIService, deps.PurchasableItemService)
		if cfg.EnableDevEndpoints && deps.PurchasableItemService != nil {
			mux.HandleFunc("POST /api/v1/dev/invoices/generate", invoiceHandler.HandleGenerateDevInvoice)
		}
		if deps.PPIService != nil {
			mux.HandleFunc("POST /api/v1/invoices/{invoiceID}/pay", invoiceHandler.HandlePayInvoice)
		}
		mux.HandleFunc("GET /api/v1/invoices/{invoiceID}", invoiceHandler.HandleGetInvoice)
		mux.HandleFunc("GET /api/v1/accounts/{id}/invoices", invoiceHandler.HandleListInvoices)
	}

	// Subscription routes
	if deps.SubscriptionService != nil {
		subscriptionHandler := subscriptionHandlers.NewSubscriptionHandler(deps.SubscriptionService)
		mux.HandleFunc("POST /api/v1/subscriptions", subscriptionHandler.HandleCreateSubscription)
		mux.HandleFunc("GET /api/v1/subscriptions/{subscriptionID}", subscriptionHandler.HandleGetSubscription)
		mux.HandleFunc("GET /api/v1/accounts/{id}/subscriptions", subscriptionHandler.HandleListAccountSubscriptions)
	}

	// PPI routes
	if deps.PPIService != nil {
		ppiHandler := ppiHandlers.NewPPIHandler(deps.PPIService)
		mux.HandleFunc("POST /api/v1/payments/charge", ppiHandler.HandleAttemptPayment)
		mux.HandleFunc("POST /api/v1/webhooks/{provider}", ppiHandler.HandleWebhook)
	}

	requests := newRequestTracker()
	readHeaderTimeout := cfg.HTTPReadHeaderTimeout
	if readHeaderTimeout <= 0 {
		readHeaderTimeout = config.DefaultHTTPReadHeaderTimeout
	}
	readTimeout := cfg.HTTPReadTimeout
	if readTimeout <= 0 {
		readTimeout = config.DefaultHTTPReadTimeout
	}
	writeTimeout := cfg.HTTPWriteTimeout
	if writeTimeout <= 0 {
		writeTimeout = config.DefaultHTTPWriteTimeout
	}
	idleTimeout := cfg.HTTPIdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = config.DefaultHTTPIdleTimeout
	}

	return &Server{
		srv: &http.Server{
			Addr:              fmt.Sprintf(":%d", cfg.AppPort),
			Handler:           requests.Middleware(logger.RequestLogger(mux)),
			ReadHeaderTimeout: readHeaderTimeout,
			ReadTimeout:       readTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
		},
		log:      log,
		requests: requests,
	}
}

func readinessHandler(databaseReady, brokerReady func(context.Context) error, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := databaseReady(ctx); err != nil {
			log.Warn("Readiness check failed", slog.String("dependency", "database"), logger.Err(err))
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := brokerReady(ctx); err != nil {
			log.Warn("Readiness check failed", slog.String("dependency", "message_broker"), logger.Err(err))
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	})
}

// Start launches the HTTP server listener in a non-blocking background goroutine.
func (s *Server) Start() {
	go func() {
		s.log.Info("HTTP server listening", slog.String("addr", s.srv.Addr))
		if err := s.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("HTTP server crashed", logger.Err(err))
		}
	}()
}

// Shutdown gracefully stops the server, waiting for outstanding connection processing.
func (s *Server) Shutdown(ctx context.Context) error {
	s.log.Info("Shutting down HTTP server gracefully...")
	shutdownErr := s.srv.Shutdown(ctx)
	if shutdownErr != nil {
		closeErr := s.srv.Close()
		if err := s.requests.wait(context.Background()); err != nil {
			return errors.Join(shutdownErr, closeErr, err)
		}
		return errors.Join(shutdownErr, closeErr)
	}
	return s.requests.wait(context.Background())
}

func (s *Server) Handler() http.Handler {
	return s.srv.Handler
}
