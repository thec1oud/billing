package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rabbitmq/amqp091-go"

	accountrepo "github.com/thec1oud/billing/internal/account/repository"
	accountsvc "github.com/thec1oud/billing/internal/account/service"
	accountstatemachine "github.com/thec1oud/billing/internal/account/statemachine"
	"github.com/thec1oud/billing/internal/auth"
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
	eventmodel "github.com/thec1oud/billing/internal/shared/eventstore/model"
	eventrepo "github.com/thec1oud/billing/internal/shared/eventstore/repository"
	eventsvc "github.com/thec1oud/billing/internal/shared/eventstore/service"
	"github.com/thec1oud/billing/internal/shared/money"
	"github.com/thec1oud/billing/internal/shared/statemachine/engine"
	"github.com/thec1oud/billing/internal/shared/statemachine/loader"
	smModel "github.com/thec1oud/billing/internal/shared/statemachine/model"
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

func run() error {
	ctx := context.Background()
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	authCtx, stopAuth := context.WithCancel(ctx)
	defer stopAuth()
	authenticator, err := auth.NewOIDCVerifier(authCtx, cfg.AuthJWKSURL, cfg.AuthIssuer, cfg.AuthAudience)
	if err != nil {
		return fmt.Errorf("authentication: %w", err)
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
	defer func() {
		if deps.Rabbit != nil {
			_ = deps.Rabbit.Close()
		}
		if deps.Redis != nil {
			_ = deps.Redis.Close()
		}
		if deps.Pool != nil {
			deps.Pool.Close()
		}
		if deps.DB != nil {
			_ = deps.DB.Close(ctx)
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
	eventRepo := eventrepo.NewPostgresEventStore(deps.Pool)
	eventSvc := eventsvc.NewService(eventRepo)
	smEngine := engine.NewEngine(
		deps.Pool,
		smRepository,
		smRegistry,
		engine.WithEventStore(eventSvc),
		engine.WithScripting(scripting.NewPool(0, 0)),
	)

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
		definitionID, err := loader.Publish(ctx, deps.Pool, smRepository, smRegistry, definition.spec)
		if err != nil {
			return fmt.Errorf("failed to bootstrap %s state machine: %w", definition.name, err)
		}
		if err := smEngine.ValidateDefinition(ctx, definitionID); err != nil {
			return fmt.Errorf("failed to validate %s state machine for engine: %w", definition.name, err)
		}
	}

	smPublisher := outbox.NewPublisher(
		deps.Pool,
		smRepository,
		smRegistry,
		outbox.Config{},
		logger.ForComponent("statemachine_outbox"),
	)
	smPublisher.Start(sigCtx)
	defer smPublisher.Stop()

	smScheduler := scheduler.NewPoller(
		smEngine,
		smRepository,
		scheduler.Config{},
		logger.ForComponent("statemachine_scheduler"),
	)
	smScheduler.Start(sigCtx)
	defer smScheduler.Stop()

	// 8. Initialize Messaging Broker Topology
	rabbitBroker, err := messaging.NewRabbitBroker(deps.Rabbit, messaging.WithDialer(func() (*amqp091.Connection, error) {
		return storage.DialRabbitMQ(cfg)
	}))
	if err != nil {
		return fmt.Errorf("messaging broker: %w", err)
	}
	if err := rabbitBroker.InitTopology(ctx); err != nil {
		return fmt.Errorf("broker topology init: %w", err)
	}
	defer func() { _ = rabbitBroker.Close() }()

	//  Initialize Payment Attempt Repository & Service
	paymentAttemptRepo := attemptRepo.NewPostgresRepository(deps.Pool)
	paymentAttemptSvc := attemptSvc.NewService(paymentAttemptRepo)

	//  Initialize PPI Webhook Repository & Service
	ppiRepo := repository.NewPostgresRepository()
	ppiService := service.NewService(
		deps.Pool,
		ppiRepo,
		paymentAttemptSvc,
		func(
			ctx context.Context,
			tx ppi.DBTX,
			payload ppi.ProviderWebhookPayload,
			actionName string,
			params json.RawMessage,
		) error {
			attempt, err := paymentAttemptSvc.GetAttemptByInternalTxID(ctx, tx, payload.InternalTxID)
			if err != nil {
				return fmt.Errorf("get payment attempt for webhook outbox: %w", err)
			}
			instance, err := smRepository.GetInstanceBySubject(
				ctx,
				tx,
				string(eventmodel.AggregateInvoice),
				strconv.FormatInt(attempt.InvoiceID, 10),
				smModel.MachineType(statemachine.InvoiceMachineType),
			)
			if err != nil {
				return fmt.Errorf("get invoice state machine instance for webhook outbox: %w", err)
			}
			return smRepository.InsertOutboxRow(ctx, tx, instance.InstanceID, nil, nil, actionName, params)
		},
	)
	if cfg.EnableDevEndpoints {
		ppiService.RegisterAdapter(fake.NewFakeAdapter(cfg.FakeWebhookSecret))
	}

	publishWebhookAction := worker.NewPublishWebhookAction(rabbitBroker)
	if err := smRegistry.RegisterAction(publishWebhookAction); err != nil {
		return fmt.Errorf("register publish webhook action: %w", err)
	}

	// Initialize other domain services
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
	srv := api.NewServer(cfg, api.Deps{
		Authenticator:          authenticator,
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
	srv.Start()

	// Set up component logger for the main process
	log := logger.ForComponent("main")
	log.Info("All background services wired successfully. Application layer online.", slog.String("port", cfg.AppPort))

	<-sigCtx.Done()
	log.Info("Shutting down billing service gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("HTTP Server Shutdown error", logger.Err(err))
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
