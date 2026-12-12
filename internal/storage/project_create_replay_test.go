package storage

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/future-props-lab/visual-workshop/internal/project"
)

func TestCreateWaiterCannotPrepareAnotherCanvas(t *testing.T) {
	store := fixture(t)
	service := project.Service{Repository: store}
	input := project.CreateInput{Title: "New", Kind: "canvas"}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Hold the first create after preparation, before the business transaction.
	ready, release := make(chan struct{}), make(chan struct{})
	var first project.Project
	var createErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		var once sync.Once
		first, createErr = service.Create(ctx, "owner", "same", input, func(ctx context.Context) error {
			once.Do(func() {
				close(ready)
				select {
				case <-release:
				case <-ctx.Done():
				}
			})
			return ctx.Err()
		})
	}()
	select {
	case <-ready:
	case <-done:
		t.Fatal("creation failed before preparing the canvas", createErr)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	wait, stop := context.WithTimeout(ctx, 150*time.Millisecond)
	got, err := service.Create(wait, "owner", "same", input, context.Context.Err)
	stop()
	if !errors.Is(err, context.DeadlineExceeded) || got.ID != "" {
		t.Errorf("waiting retry: %v %v", got, err)
	}
	other, err := service.Create(ctx, "owner", "other", input, context.Context.Err)
	close(release)
	<-done
	if err != nil || createErr != nil || first.ID == "" || other.ID == "" || other.ID == first.ID {
		t.Fatal("independent creates", err, createErr)
	}
	retry, err := service.Create(ctx, "owner", "same", input, context.Context.Err)
	if err != nil || retry.ID != first.ID {
		t.Fatal("replay after cancellation", err)
	}
	var total, doneCount int
	if err := store.db.QueryRow(`SELECT count(*), count(*) FILTER (WHERE state='delivered') FROM visual_canvas_reference_mutations`).Scan(&total, &doneCount); err != nil || total != 2 || doneCount != 2 {
		t.Fatalf("canvas rows=%d delivered=%d err=%v", total, doneCount, err)
	}
}
