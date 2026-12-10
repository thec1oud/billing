package main

import (
	"context"
	"runtime"
	"sync"
	"testing"
)

func TestShutdownStopsWorkersBeforeClosingDependencies(t *testing.T) {
	workerCtx, cancel := context.WithCancel(context.Background())
	workerDone := make(chan struct{})
	started := make(chan struct{})
	var mu sync.Mutex
	poolClosed := false
	queriesAfterClose := false
	queries := 0

	go func() {
		defer close(workerDone)
		for {
			select {
			case <-workerCtx.Done():
				return
			default:
			}

			mu.Lock()
			if poolClosed {
				queriesAfterClose = true
			}
			queries++
			mu.Unlock()
			select {
			case <-started:
			default:
				close(started)
			}
			runtime.Gosched()
		}
	}()
	<-started

	var events []string
	err := shutdownResources(
		context.Background(),
		func(context.Context) error {
			events = append(events, "http")
			return nil
		},
		func() {
			events = append(events, "cancel")
			cancel()
		},
		[]func(){func() {
			<-workerDone
			events = append(events, "workers")
		}},
		func() error {
			events = append(events, "broker")
			return nil
		},
		func() error {
			mu.Lock()
			poolClosed = true
			mu.Unlock()
			events = append(events, "dependencies")
			return nil
		},
	)
	if err != nil {
		t.Fatalf("shutdownResources() error = %v", err)
	}

	want := []string{"http", "cancel", "workers", "broker", "dependencies"}
	if len(events) != len(want) {
		t.Fatalf("shutdown events = %v, want %v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("shutdown events = %v, want %v", events, want)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if queriesAfterClose {
		t.Fatal("worker ran a query after dependencies were closed")
	}
	if queries == 0 {
		t.Fatal("expected worker to run before shutdown")
	}
}
