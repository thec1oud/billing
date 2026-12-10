package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rabbitmq/amqp091-go"

	accountrepo "github.com/thec1oud/billing/internal/account/repository"
	accountsvc "github.com/thec1oud/billing/internal/account/service"
	accountstatemachine "github.com/thec1oud/billing/internal/account/statemachine"
	"github.com/thec1oud/billing/internal/config"
	"github.com/thec1oud/billing/internal/database"
	"github.com/thec1oud/billing/internal/infra"
	"github.com/thec1oud/billing/internal/infra/api"
	"github.com/thec1oud/billing/internal/infra/logger"
	"github.com/thec1oud/billing/internal/infra/messaging"
	"github.com/thec1oud/billing/internal/infra/storage"
	invoiceRepo "github.com/thec1oud/billing/internal/invoice/repository"
	invoicesvc "github.com/thec1oud/billing/internal/invoice/service"
	"github.com/thec1oud/billing/internal/invoice/statemachine"
	attemptRepo "github.com/thec1oud/billing/internal/payment_attempt/repository"
	attemptSvc "github.com/thec1oud/billing/internal/payment_attempt/service"
	planmodel "github.com/thec1oud/billing/internal/plan/model"
	planrepo "github.com/thec1oud/billing/internal/plan/repository"
	planservice "github.com/thec1oud/billing/internal/plan/service"
	"github.com/thec1oud/billing/internal/ppi"
	"github.com/thec1oud/billing/internal/ppi/adapters/fake"
	"github.com/thec1oud/billing/internal/ppi/repository"
	"github.com/thec1oud/billing/internal/ppi/service"
	"github.com/thec1oud/billing/internal/ppi/worker"
	itemmodel "github.com/thec1oud/billing/internal/purchasable_item/model"
	itemrepo "github.com/thec1oud/billing/internal/purchasable_item/repository"
	itemservice "github.com/thec1oud/billing/internal/purchasable_item/service"
	eventrepo "github.com/thec1oud/billing/internal/shared/eventstore/repository"
	eventsvc "github.com/thec1oud/billing/internal/shared/eventstore/service"
	"github.com/thec1oud/billing/internal/shared/money"
	"github.com/thec1oud/billing/internal/shared/statemachine/engine"
	"github.com/thec1oud/billing/internal/shared/statemachine/loader"
	"github.com/thec1oud/billing/internal/shared/statemachine/outbox"
	"github.com/thec1oud/billing/internal/shared/statemachine/registry"
	smRepo "github.com/thec1oud/billing/internal/shared/statemachine/repository"
	"github.com/thec1oud/billing/internal/shared/statemachine/scheduler"
	"github.com/thec1oud/billing/internal/shared/statemachine/scripting"
	subscriptionrepo "github.com/thec1oud/billing/internal/subscription/repository"
	subscriptionsvc "github.com/thec1oud/billing/internal/subscription/service"
	subscriptionstatemachine "github.com/thec1oud/billing/internal/subscription/statemachine"
	tariffmodel "github.com/thec1oud/billing/internal/tariff/model"
	tariffrepo "github.com/thec1oud/billing/internal/tariff/repository"
	tariffservice "github.com/thec1oud/billing/internal/tariff/service"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "FATAL ERROR: %v\n", err)
		os.Exit(1)
	}
}

func run() (runErr error) {
	ctx := context.Background()
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	logClosers, err := logger.InitGlobalLogger(cfg)
	if err != nil {
		return fmt.Errorf("logger: %w", err)
	}
	defer func() {
		for _, c := range logClosers {
			_ = c.Close()
		}
	}()

	deps, err := infra.InitDependencies(ctx, cfg)
	if err != nil {
		return fmt.Errorf("infrastructure: %w", err)
	}

	var srv *api.Server
	var rabbitBroker *messaging.RabbitBroker
	var cancelWorkers context.CancelFunc
	var stopWorkers []func()
	var shutdownOnce sync.Once
	var shutdownErr error
	shutdown := func(shutdownCtx context.Context) error {
		shutdownOnce.Do(func() {
			var stopHTTP func(context.Context) error
			if srv != nil {
				stopHTTP = srv.Shutdown
			}
			var closeBroker func() error
			if rabbitBroker != nil {
				closeBroker = rabbitBroker.Close
			}
			shutdownErr = shutdownResources(
				shutdownCtx,
				stopHTTP,
				cancelWorkers,
				stopWorkers,
				closeBroker,
				func() error { return deps.Close(context.Background()) },
			)
		})
		return shutdownErr
	}
	defer func() {
		if err := shutdown(context.Background()); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("shutdown: %w", err))
		}
	}()

	if err := database.RunMigrations(deps.DB); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}

	//  Block process until SIGINT/SIGTERM for background contexts
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	//  Wire the state machine engine's background workers.
	smRegistry := registry.New()
	smRepository := smRepo.NewPostgresRepository(deps.Pool)
	smEngine := engine.NewEngine(deps.Pool, smRepository, smRegistry, engine.WithScripting(scripting.NewPool(0, 0)))

	// Register invoice state machine actions & publish definition spec
	invoiceRepository := invoiceRepo.NewPostgresRepository(deps.Pool)
	statemachine.RegisterStateMachineActions(smRegistry, invoiceRepository)
	accountRepo := accountrepo.New(deps.Pool)
	accountstatemachine.RegisterStateMachineActions(smRegistry, accountRepo)
	subscriptionRepo := subscriptionrepo.New(deps.Pool)
	subscriptionstatemachine.RegisterStateMachineActions(smRegistry, subscriptionRepo)
	for _, definition := range []struct {
		name string
		spec loader.DefinitionSpec
	}{
		{name: "invoice", spec: statemachine.BuildInvoiceDefinitionSpec()},
		{name: "account", spec: accountstatemachine.BuildAccountDefinitionSpec()},
		{name: "subscription", spec: subscriptionstatemachine.BuildSubscriptionDefinitionSpec()},
	} {
		if _, err := loader.Publish(ctx, deps.Pool, smRepository, smRegistry, definition.spec); err != nil {
			return fmt.Errorf("failed to bootstrap %s state machine: %w", definition.name, err)
		}
	}

	// 8. Initialize Messaging Broker Topology
	rabbitBroker, err = messaging.NewRabbitBroker(deps.Rabbit, messaging.WithDialer(func() (*amqp091.Connection, error) {
		return storage.DialRabbitMQ(cfg)
	}))
	if err != nil {
		return fmt.Errorf("messaging broker: %w", err)
	}
	deps.Rabbit = nil
	if err := rabbitBroker.InitTopology(ctx); err != nil {
		return fmt.Errorf("broker topology init: %w", err)
	}

	//  Initialize Payment Attempt Repository & Service
	paymentAttemptRepo := attemptRepo.NewPostgresRepository(deps.Pool)
	paymentAttemptSvc := attemptSvc.NewService(paymentAttemptRepo)

	//  Initialize PPI Webhook Repository & Service
	ppiRepo := repository.NewPostgresRepository()
	ppiService := service.NewService(
		deps.Pool,
		ppiRepo,
		paymentAttemptSvc,
		func(ctx context.Context, tx ppi.DBTX, actionName string, params json.RawMessage) error {
			return smRepository.InsertOutboxRow(ctx, tx, uuid.New(), nil, nil, actionName, params)
		},
	)
	if cfg.EnableDevEndpoints {
		ppiService.RegisterAdapter(fake.NewFakeAdapter())
	}

	publishWebhookAction := worker.NewPublishWebhookAction(rabbitBroker)
	if err := smRegistry.RegisterAction(publishWebhookAction); err != nil {
		return fmt.Errorf("register publish webhook action: %w", err)
	}

	// Initialize other domain services
	eventRepo := eventrepo.NewPostgresEventStore(deps.Pool)
	eventSvc := eventsvc.NewService(eventRepo)

	accountSvc := accountsvc.NewWithEvents(accountRepo, eventSvc, smEngine)

	itemRepo := itemrepo.NewPostgresRepository(deps.Pool)
	itemSvc := itemservice.NewService(itemRepo)

	planRepo := planrepo.NewPostgresRepository(deps.Pool)
	planSvc := planservice.NewService(planRepo, itemRepo)

	tariffRepo := tariffrepo.NewPostgresRepository(deps.Pool)
	tariffSvc := tariffservice.NewService(tariffRepo)

	subscriptionSvc := subscriptionsvc.New(subscriptionRepo, accountRepo, planRepo, tariffRepo, smEngine, eventSvc)

	invoiceSvc := invoicesvc.NewService(deps.Pool, eventSvc, ppiService, invoiceRepository, smEngine)

	// Configure & Start HTTP Server
	srv = api.NewServer(cfg, api.Deps{
		Pool:                   deps.Pool,
		AccountService:         accountSvc,
		PlanService:            planSvc,
		TariffService:          tariffSvc,
		PurchasableItemService: itemSvc,
		SubscriptionService:    subscriptionSvc,
		InvoiceService:         invoiceSvc,
		PPIService:             ppiService,
		Broker:                 rabbitBroker,
	})

	workerCtx, workerCancel := context.WithCancel(context.Background())
	cancelWorkers = workerCancel
	smPublisher := outbox.NewPublisher(deps.Pool, smRepository, smRegistry, outbox.Config{})
	smScheduler := scheduler.NewPoller(smEngine, smRepository, scheduler.Config{})
	smPublisher.Start(workerCtx)
	smScheduler.Start(workerCtx)
	stopWorkers = []func(){smScheduler.Stop, smPublisher.Stop}

	srv.Start()

	// Set up component logger for the main process
	log := logger.ForComponent("main")
	log.Info("All background services wired successfully. Application layer online.", slog.Int("port", cfg.AppPort))

	<-sigCtx.Done()
	log.Info("Shutting down billing service gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	err = shutdown(shutdownCtx)
	cancel()
	if err != nil {
		log.Error("Billing service shutdown failed", logger.Err(err))
		return err
	}
	log.Info("Billing service stopped successfully.")
	return nil
}

func SeedCatalog(
	ctx context.Context,
	pool *pgxpool.Pool,
	planSvc *planservice.Service,
	tariffSvc *tariffservice.Service,
	itemSvc *itemservice.Service,
) error {
	log := logger.ForComponent("seeder")

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	amt, _ := money.New(1000, "ETB") // 10.00 ETB per unit

	t, err := tariffSvc.CreateTariff(
		ctx,
		"STANDARD_USAGE_V1",
		"Standard Usage Pricing",
		"Standard per-unit pricing",
		tariffmodel.TariffTypeFlatFee,
		tariffmodel.TierStrategy(""),
		tariffmodel.QuantityUnit(""),
		amt,
		nil,
		nil,
	)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique constraint") {
			log.Info("Catalog already seeded")
			return nil
		}
		return fmt.Errorf("create tariff: %w", err)
	}

	p, err := planSvc.CreatePlan(ctx, planmodel.Plan{
		PlanCode:              "USAGE_PLAN_A",
		LegacyPricePolicyCode: planmodel.LegacyPolicyKeepForever,
	})
	if err != nil {
		return fmt.Errorf("create plan: %w", err)
	}

	_, err = planSvc.CreatePlanDuration(ctx, planmodel.PlanDuration{
		PlanID:   p.ID,
		TariffID: t.ID,
		Duration: 30 * 24 * time.Hour,
	})
	if err != nil {
		return fmt.Errorf("create plan duration: %w", err)
	}

	_, err = itemSvc.Create(ctx, itemmodel.PurchasableItem{
		ItemCode:     "API_REQUEST",
		ItemTypeCode: itemmodel.ItemTypePlan,
		Name:         "API Requests",
		PlanID:       &p.ID,
		IsActive:     true,
	})
	if err != nil {
		return fmt.Errorf("create item: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit seed tx: %w", err)
	}

	log.Info("Successfully seeded DB with reference catalog (tariffs, plans, items).")
	return nil
}
