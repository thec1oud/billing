package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	accountHandlers "github.com/thec1oud/billing/internal/account/handler"
	"github.com/thec1oud/billing/internal/auth"
	"github.com/thec1oud/billing/internal/authz"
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
	srv *http.Server
	log *slog.Logger
}

// NewServer wires all module route handlers onto the mux and configures the HTTP server.
func NewServer(cfg *config.Config, deps Deps) *Server {
	mux := http.NewServeMux()
	accountAccess := authz.New(deps.Pool)

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	if deps.AccountService != nil {
		accountHandler := accountHandlers.NewAccountHandler(deps.AccountService)
		mux.HandleFunc("POST /api/v1/accounts", accountHandler.HandleCreate)
		mux.Handle("GET /api/v1/accounts/{accountID}", accountAccess.AccountPath(accountHandler.HandleGet, "accountID", authz.Read))
		mux.Handle("POST /api/v1/accounts/{accountID}/activate", accountAccess.AccountPath(accountHandler.HandleActivate, "accountID", authz.Manage))
		mux.Handle("POST /api/v1/accounts/{accountID}/suspend", accountAccess.AccountPath(accountHandler.HandleSuspend, "accountID", authz.Manage))
		mux.Handle("POST /api/v1/accounts/{accountID}/reactivate", accountAccess.AccountPath(accountHandler.HandleReactivate, "accountID", authz.Manage))
		mux.Handle("POST /api/v1/accounts/{accountID}/close", accountAccess.AccountPath(accountHandler.HandleClose, "accountID", authz.Manage))
		mux.Handle("POST /api/v1/accounts/{accountID}/payment-methods", accountAccess.AccountPath(accountHandler.HandleAddPaymentMethod, "accountID", authz.Write))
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
			mux.Handle("POST /api/v1/dev/invoices/generate", accountAccess.AccountBody(invoiceHandler.HandleGenerateDevInvoice, authz.Write))
		}
		if deps.PPIService != nil {
			mux.Handle("POST /api/v1/invoices/{invoiceID}/pay", accountAccess.InvoicePath(invoiceHandler.HandlePayInvoice, "invoiceID", authz.Write))
		}
		mux.Handle("GET /api/v1/invoices/{invoiceID}", accountAccess.InvoicePath(invoiceHandler.HandleGetInvoice, "invoiceID", authz.Read))
		mux.Handle("GET /api/v1/accounts/{id}/invoices", accountAccess.AccountPath(invoiceHandler.HandleListInvoices, "id", authz.Read))
	}

	// Subscription routes
	if deps.SubscriptionService != nil {
		subscriptionHandler := subscriptionHandlers.NewSubscriptionHandler(deps.SubscriptionService)
		mux.Handle("POST /api/v1/subscriptions", accountAccess.AccountBody(subscriptionHandler.HandleCreateSubscription, authz.Write))
		mux.Handle("GET /api/v1/subscriptions/{subscriptionID}", accountAccess.SubscriptionPath(subscriptionHandler.HandleGetSubscription, "subscriptionID", authz.Read))
		mux.Handle("GET /api/v1/accounts/{id}/subscriptions", accountAccess.AccountPath(subscriptionHandler.HandleListAccountSubscriptions, "id", authz.Read))
	}

	// PPI routes
	if deps.PPIService != nil {
		ppiHandler := ppiHandlers.NewPPIHandler(deps.PPIService)
		mux.Handle("POST /api/v1/payments/charge", accountAccess.InvoiceBody(ppiHandler.HandleAttemptPayment, authz.Write))
		mux.HandleFunc("POST /api/v1/webhooks/{provider}", ppiHandler.HandleWebhook)
	}

	protected := auth.Middleware(mux, deps.Authenticator)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" {
			mux.ServeHTTP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	})

	return &Server{
		srv: &http.Server{
			Addr:    fmt.Sprintf(":%s", cfg.AppPort),
			Handler: logger.RequestLogger(handler),
		},
		log: logger.ForComponent("http_server"),
	}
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
	return s.srv.Shutdown(ctx)
}

func (s *Server) Handler() http.Handler {
	return s.srv.Handler
}
