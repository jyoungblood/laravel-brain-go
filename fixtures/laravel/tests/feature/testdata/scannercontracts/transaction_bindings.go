package scannercontracts

import (
	"context"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// TransactionBindings is shared by the source scanner and native runtime tests.
// Each result observes the actual context value after ordinary Go assignments.
func TransactionBindings(ctx context.Context, choose bool) (map[string]bool, error) {
	observed := map[string]bool{}
	err := db.Transaction(ctx, func(txctx context.Context) error {
		first, second := txctx, ctx
		first, second = second, first
		observed["swap_inside"] = BindingSwapInside(second)
		observed["swap_outside"] = BindingSwapOutside(first)
		current := txctx
		{
			current = ctx
		}
		observed["after_block"] = BindingAfterBlock(current)
		current = txctx
		{
			current := ctx
			observed["shadow_inside"] = BindingShadowInside(current)
		}
		observed["after_shadow"] = BindingAfterShadow(current)
		{
			var current context.Context
			observed["zero_inside"] = BindingZeroInside(current)
		}
		observed["after_zero"] = BindingAfterZero(current)
		current = txctx
		if choose {
			current = ctx
		}
		observed["after_branch"] = BindingAfterBranch(current)
		var selected context.Context
		if choose {
			selected = txctx
		} else {
			selected = txctx
		}
		observed["after_same"] = BindingAfterSame(selected)
		func() { observed["immediate"] = BindingImmediate(txctx) }()
		func(passed context.Context) { observed["parameter"] = BindingParameter(passed) }(txctx)
		call := func() { observed["stored_original"] = BindingStoredOriginal(txctx) }
		saved := call
		call = func() { observed["stored_replacement"] = BindingStoredReplacement(txctx) }
		_ = call
		saved()
		observed["parentheses"] = BindingParentheses((txctx))
		current = txctx
		func() {
			if choose {
				current = ctx
				return
			}
		}()
		observed["conditional_closure"] = BindingConditionalClosure(current)
		current = txctx
		func() { current = ctx }()
		observed["after_closure"] = BindingAfterClosure(current)
		current = txctx
		ch := make(chan int, 1)
		if choose {
			ch <- 1
		}
		observed["inside_select"] = false
		select {
		case <-ch:
			observed["inside_select"] = BindingInsideSelect(current)
			current = ctx
		default:
			current = ctx
		}
		observed["after_select"] = BindingAfterSelect(current)
		current = txctx
		var value any = "string"
		if choose {
			value = 1
		}
		observed["inside_type"] = false
		switch value.(type) {
		case int:
			observed["inside_type"] = BindingInsideType(current)
			current = ctx
		default:
			current = ctx
		}
		observed["after_type"] = BindingAfterType(current)
		if choose {
			if _, err := db.From(txctx).Exec(txctx, "INSERT INTO binding_people (id) VALUES (1)"); err != nil {
				return err
			}
		}
		current = txctx
		var queryErr error
		seq := model.Query[BindingIteratorRow]().Chunk(txctx, 10)
		seq(func(rows []BindingIteratorRow, err error) bool { queryErr = err; current = ctx; return false })
		if queryErr != nil {
			return queryErr
		}
		observed["after_yield"] = BindingAfterYield(current)
		return nil
	})
	if err == nil {
		tx, beginErr := db.From(ctx).Begin(ctx)
		if beginErr != nil {
			return observed, beginErr
		}
		func() { defer tx.Rollback(ctx) }()
		observed["deferred_closure"] = BindingDeferredClosure(tx.Context(ctx))
	}
	return observed, err
}
func BindingSwapInside(ctx context.Context) bool   { return ctx != nil && db.InTransaction(ctx) }
func BindingSwapOutside(ctx context.Context) bool  { return ctx != nil && db.InTransaction(ctx) }
func BindingAfterBlock(ctx context.Context) bool   { return ctx != nil && db.InTransaction(ctx) }
func BindingShadowInside(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }
func BindingAfterShadow(ctx context.Context) bool  { return ctx != nil && db.InTransaction(ctx) }
func BindingZeroInside(ctx context.Context) bool   { return ctx != nil && db.InTransaction(ctx) }
func BindingAfterZero(ctx context.Context) bool    { return ctx != nil && db.InTransaction(ctx) }
func BindingAfterBranch(ctx context.Context) bool  { return ctx != nil && db.InTransaction(ctx) }
func BindingAfterSame(ctx context.Context) bool    { return ctx != nil && db.InTransaction(ctx) }

func BindingImmediate(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingParameter(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingStoredOriginal(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingStoredReplacement(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingAfterClosure(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingInsideSelect(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingAfterSelect(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingInsideType(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingAfterType(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

func BindingParentheses(ctx context.Context) bool        { return ctx != nil && db.InTransaction(ctx) }
func BindingConditionalClosure(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }

// InTransaction retains the identity after rollback; a query proves the
// transaction lifetime has actually ended.
func BindingDeferredClosure(ctx context.Context) bool {
	_, err := db.From(ctx).Exec(ctx, "SELECT 1")
	return err == nil
}

type BindingIteratorRow struct{ ID int64 }

func (BindingIteratorRow) TableName() string     { return "binding_people" }
func BindingAfterYield(ctx context.Context) bool { return ctx != nil && db.InTransaction(ctx) }
