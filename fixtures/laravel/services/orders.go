package services

import (
	"app/events"
	"app/models"
	"context"
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"
	"time"
)

// OrderService is stateless and safe to share between concurrent requests.
type OrderService struct{}

func (s *OrderService) Place(ctx context.Context, userID, total int64) (models.Order, error) {
	order := models.Order{UserID: userID, Total: total}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &order); err != nil {
			return err
		}
		return event.Dispatch(ctx, events.OrderPlaced{OrderID: order.ID})
	})
	return order, err
}

func (s *OrderService) Count(ctx context.Context) (int, error) {
	count, found, err := cache.Get[int](ctx, "orders:count")
	if err != nil || found {
		return count, err
	}
	count, err = model.Query[models.Order]().Count(ctx)
	if err != nil {
		return 0, err
	}
	return count, cache.Put(ctx, "orders:count", count, time.Minute)
}

// Probe demonstrates outgoing HTTP without making network requests during scans.
func (s *OrderService) Probe(ctx context.Context, url string) error {
	response, err := httpclient.Timeout(time.Second).Retry(2).Get(ctx, url)
	if err != nil {
		return err
	}
	return response.EnsureSuccessful()
}
