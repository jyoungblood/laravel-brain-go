package feature_test

import (
	"context"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"testing"
)

func TestManualTransactionContextsCommitAndRollback(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	ctx := app.Context()
	tx, err := db.From(ctx).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	txctx := tx.Context(ctx)
	if !db.InTransaction(txctx) {
		t.Fatal("bound context did not identify active transaction")
	}
	if err := db.Table("users").Insert(txctx, db.Values{"name": "rolled-back", "email": "rollback@example.test", "password": "unused"}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	app.AssertDatabaseMissing("users", db.Values{"email": "rollback@example.test"})
	committed, err := db.From(ctx).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer committed.Rollback(ctx)
	if err := db.Table("users").Insert(committed.Context(ctx), db.Values{"name": "committed", "email": "commit@example.test", "password": "unused"}); err != nil {
		t.Fatal(err)
	}
	if err := committed.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	app.AssertDatabaseHas("users", db.Values{"email": "commit@example.test"})
}

type immediateFixtureEvent struct{}

func (immediateFixtureEvent) AtDispatch() bool { return true }

type deferredFixtureEvent struct{}

func TestEventAtDispatchRunsBeforeCommitWhileDefaultWaits(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	immediate, deferred := 0, 0
	dispatcher := event.New([]event.Listener{
		event.Listen(func(context.Context, immediateFixtureEvent) error { immediate++; return nil }),
		event.Listen(func(context.Context, deferredFixtureEvent) error { deferred++; return nil }),
	})
	err := db.Transaction(app.Context(), func(tx context.Context) error {
		if err := dispatcher.Dispatch(tx, immediateFixtureEvent{}); err != nil {
			return err
		}
		if err := dispatcher.Dispatch(tx, deferredFixtureEvent{}); err != nil {
			return err
		}
		if immediate != 1 || deferred != 0 {
			t.Fatalf("before commit immediate=%d deferred=%d", immediate, deferred)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if immediate != 1 || deferred != 1 {
		t.Fatalf("after commit immediate=%d deferred=%d", immediate, deferred)
	}
}
