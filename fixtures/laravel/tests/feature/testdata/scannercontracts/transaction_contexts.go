package scannercontracts

import (
	"context"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"time"
)

type TxExplicit struct {
	ID   int64
	Name string
}

func (TxExplicit) TableName() string { return "people" }

type TxDirect struct {
	ID   int64
	Name string
}

func (TxDirect) TableName() string { return "people" }

type TxYield struct {
	ID   int64
	Name string
}

func (TxYield) TableName() string { return "people" }

type TxCancel struct {
	ID   int64
	Name string
}

func (TxCancel) TableName() string { return "people" }

type TxDeadline struct {
	ID   int64
	Name string
}

func (TxDeadline) TableName() string { return "people" }

type TxTimeout struct {
	ID   int64
	Name string
}

func (TxTimeout) TableName() string { return "people" }

type TxDetached struct {
	ID   int64
	Name string
}

func (TxDetached) TableName() string { return "people" }

type TxMapped struct {
	ID   int64
	Name string
}

func (TxMapped) TableName() string { return "people" }

func TransactionIteratorContexts(ctx context.Context) error {
	return db.Transaction(ctx, func(txctx context.Context) error {
		var failure error
		seq := model.Query[TxExplicit]().Chunk(txctx, 10)
		yield := func(rows []TxExplicit, err error) bool { failure = err; return false }
		seq(yield)
		if failure != nil {
			return failure
		}
		model.Query[TxDirect]().Chunk(txctx, 10)(func(rows []TxDirect, err error) bool {
			if err != nil {
				failure = err
				return false
			}
			_, failure = model.Query[TxYield]().Get(txctx)
			return false
		})
		if failure != nil {
			return failure
		}
		cause, cancel := context.WithCancelCause(txctx)
		defer cancel(nil)
		if _, err := model.Query[TxCancel]().Get(cause); err != nil {
			return err
		}
		deadline, stopDeadline := context.WithDeadlineCause(txctx, time.Now().Add(time.Hour), nil)
		defer stopDeadline()
		if _, err := model.Query[TxDeadline]().Get(deadline); err != nil {
			return err
		}
		timeout, stopTimeout := context.WithTimeoutCause(txctx, time.Hour, nil)
		defer stopTimeout()
		if _, err := model.Query[TxTimeout]().Get(timeout); err != nil {
			return err
		}
		if _, err := model.Query[TxDetached]().Get(context.WithoutCancel(txctx)); err != nil {
			return err
		}
		named := db.Table("people").OrderBy("id").ChunkFunc[TxNamedMap](txctx, 10, TransactionPage)
		for _, err := range named {
			if err != nil {
				return err
			}
		}
		mapped := db.Table("people").OrderBy("id").ChunkFunc[TxMapped](txctx, 10, func(mapctx context.Context, q *db.Query) ([]TxMapped, error) {
			return model.Query[TxMapped]().Get(mapctx)
		})
		for _, err := range mapped {
			if err != nil {
				return err
			}
		}
		return nil
	})
}

type TxNamedMap struct {
	ID   int64
	Name string
}

func (TxNamedMap) TableName() string { return "people" }
func TransactionPage(ctx context.Context, q *db.Query) ([]TxNamedMap, error) {
	return model.Query[TxNamedMap]().Get(ctx)
}
