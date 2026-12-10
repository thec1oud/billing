package main

import (
	"context"
	"errors"
	"fmt"
)

func shutdownResources(
	ctx context.Context,
	stopHTTP func(context.Context) error,
	cancelWorkers context.CancelFunc,
	stopWorkers []func(),
	closeBroker func() error,
	closeDependencies func() error,
) error {
	var shutdownErrors []error
	if stopHTTP != nil {
		if err := stopHTTP(ctx); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("stop HTTP server: %w", err))
		}
	}
	if cancelWorkers != nil {
		cancelWorkers()
	}
	for _, stopWorker := range stopWorkers {
		if stopWorker != nil {
			stopWorker()
		}
	}
	if closeBroker != nil {
		if err := closeBroker(); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("close message broker: %w", err))
		}
	}
	if closeDependencies != nil {
		if err := closeDependencies(); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("close dependencies: %w", err))
		}
	}
	return errors.Join(shutdownErrors...)
}
