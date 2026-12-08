package feature_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"app/bootstrap"
	"app/events"
	"app/jobs"
	"app/models"
	"app/services"

	"go.laravel.com/broadcasttest"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/eventtest"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
)

// Construct Env from scratch: tests must never inherit personal credentials or
// database settings from the developer's process or an application's .env.
func newApp(t *testing.T) *laraveltest.Client {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
	options := bootstrap.Options()
	options.Env = config.NewEnv(map[string]string{
		"APP_ENV": "testing", "APP_DEBUG": "false", "APP_BASE_PATH": root,
		"APP_KEY":      "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"DATABASE_URL": "sqlite::memory:", "CACHE_STORE": "memory",
		"SESSION_DRIVER": "memory", "QUEUE_CONNECTION": "sync",
		"BROADCAST_CONNECTION": "discard", "MAIL_MAILER": "log",
		"OTEL_SDK_DISABLED": "true", "INERTIA_SSR": "false",
	})
	return laraveltest.New(t, options, laraveltest.RefreshDatabase)
}

func createUser(t *testing.T, app *laraveltest.Client, name string) models.User {
	t.Helper()
	user := models.User{Name: name, Email: name + "@example.test", Password: "unused"}
	if err := model.Create(app.Context(), &user); err != nil {
		t.Fatal(err)
	}
	return user
}

func createOrder(t *testing.T, app *laraveltest.Client, user models.User) models.Order {
	t.Helper()
	order, err := services.From(app.Context()).Orders.Place(app.Context(), user.ID, 2500)
	if err != nil {
		t.Fatal(err)
	}
	return order
}

func TestWelcomeAndHealth(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	app.Get("/").AssertOK().AssertSee("Brain Go fixture")
	app.Get("/up").AssertOK()
}

func TestCreatingOrderRunsTransactionEventListenerAndJob(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	user := createUser(t, app, "alice")
	app.PostJSON("/api/orders", map[string]any{"user_id": user.ID, "total": 2500}).AssertStatus(201).AssertJSONPath("total", 2500)
	app.AssertDatabaseHas("orders", db.Values{"user_id": user.ID, "total": 2500})
	app.AssertDatabaseCount("receipts", 1)
}

func TestInvalidInputDoesNotCreateAnOrder(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	app.PostJSON("/api/orders", map[string]any{"total": -1}).AssertUnprocessable()
	app.AssertDatabaseEmpty("orders").AssertDatabaseEmpty("receipts")
}

func TestModelRelationshipsLoadBothDirections(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	user := createUser(t, app, "alice")
	order := createOrder(t, app, user)
	got, err := model.Query[models.Order]().With("user").Find(app.Context(), order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.User == nil || got.User.Name != user.Name {
		t.Fatalf("missing belongs_to: %#v", got.User)
	}
	owner, err := model.Query[models.User]().With("orders").Find(app.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(owner.Orders) != 1 || owner.Orders[0].ID != order.ID {
		t.Fatalf("missing has_many: %#v", owner.Orders)
	}
	app.Get("/orders").AssertOK().AssertJSONPath("0.user.name", "alice")
	app.Get(fmt.Sprintf("/orders/%d", order.ID)).AssertOK().AssertJSONPath("id", order.ID)
	app.GetJSON("/orders/99999").AssertNotFound()
}

func TestPolicyDeniesGuestsAndOtherOwners(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	alice := createUser(t, app, "alice")
	bob := createUser(t, app, "bob")
	order := createOrder(t, app, alice)
	path := fmt.Sprintf("/orders/%d", order.ID)
	app.PutJSON(path, nil).AssertForbidden()
	app.ActingAs(&bob).PutJSON(path, nil).AssertForbidden()
	app.ActingAs(&alice).PutJSON(path, nil).AssertOK()
}

func TestEventAndQueueFakesObserveRealRegistrations(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	user := createUser(t, app, "alice")
	queued := queuetest.New(app, queuetest.Only(jobs.SendReceipt{}))
	order := createOrder(t, app, user)
	queued.AssertPushed(func(job queuetest.Job[jobs.SendReceipt]) bool { return job.Job.OrderID == order.ID })
	app.AssertDatabaseEmpty("receipts")
}

func TestRollbackDiscardsRowsAndDeferredEvents(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	user := createUser(t, app, "alice")
	dispatched := eventtest.New(app, eventtest.Only(events.OrderPlaced{}))
	abort := errors.New("abort transaction")
	err := db.Transaction(app.Context(), func(ctx context.Context) error {
		order := models.Order{UserID: user.ID, Total: 123}
		if err := model.Create(ctx, &order); err != nil {
			return err
		}
		if err := event.Dispatch(ctx, events.OrderPlaced{OrderID: order.ID}); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatalf("got %v, want abort", err)
	}
	dispatched.AssertNothingDispatched()
	app.AssertDatabaseEmpty("orders").AssertDatabaseEmpty("receipts")
}

func TestBroadcastHasPrivateChannelAliasAndPayload(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	user := createUser(t, app, "alice")
	broadcasts := broadcasttest.New(app)
	order := createOrder(t, app, user)
	broadcasts.AssertBroadcasted(func(e events.OrderPlaced, b broadcasttest.Broadcast) bool {
		return e.OrderID == order.ID && b.Name == "order.placed" && len(b.Channels) == 1 && b.Channels[0].String() == fmt.Sprintf("private-orders.%d", order.ID)
	})
}

func TestCacheAndCommandUseSharedService(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	user := createUser(t, app, "alice")
	createOrder(t, app, user)
	app.Get("/orders/count").AssertOK().AssertJSONPath("count", 1)
	count, found, err := cache.Get[int](app.Context(), "orders:count")
	if err != nil || !found || count != 1 {
		t.Fatalf("cache count=%d found=%v err=%v", count, found, err)
	}
	app.Command("orders:count").AssertSuccessful().AssertErrorOutputContains("Orders: 1")
	app.Command("schedule:list").AssertSuccessful().AssertOutputContains("orders:count")
}

func TestCacheExpiresAgainstFrameworkClock(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	if err := cache.Put(app.Context(), "short", 42, time.Minute); err != nil {
		t.Fatal(err)
	}
	app.Travel(2 * time.Minute)
	_, found, err := cache.Get[int](app.Context(), "short")
	if err != nil || found {
		t.Fatalf("expired key found=%v err=%v", found, err)
	}
}

func TestHTTPClientUsesFakeTransport(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	outgoing := httpclienttest.New(app).PreventStrayRequests().Respond("example.test/health", httpclienttest.Status(200))
	if err := services.From(app.Context()).Orders.Probe(app.Context(), "https://example.test/health"); err != nil {
		t.Fatal(err)
	}
	outgoing.AssertSent(func(request *httpclienttest.Request) bool {
		return request.URL == "https://example.test/health" && request.Method == "GET"
	})
}

func TestInertiaPageUsesRealProtocol(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	app.WithHeader("X-Inertia", "true").Get("/orders/page").AssertOK().AssertInertia("Orders/Index")
}

func TestIndependentApplicationsDoNotShareDatabaseOrCache(t *testing.T) {
	t.Parallel()
	first, second := newApp(t), newApp(t)
	createUser(t, first, "alice")
	if err := cache.Put(first.Context(), "private", "value", time.Minute); err != nil {
		t.Fatal(err)
	}
	second.AssertDatabaseEmpty("users")
	_, found, err := cache.Get[string](second.Context(), "private")
	if err != nil || found {
		t.Fatalf("leaked cache found=%v err=%v", found, err)
	}
}

func TestNativeModelHookRejectsNonHTTPInvalidWrites(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	user := createUser(t, app, "alice")
	_, err := services.From(app.Context()).Orders.Place(app.Context(), user.ID, -1)
	if err == nil {
		t.Fatal("model hook accepted negative total")
	}
	app.AssertDatabaseEmpty("orders").AssertDatabaseEmpty("receipts")
}

func TestTypedModelObserverRunsFromRegisteredListener(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	user := createUser(t, app, "alice")
	id, found, err := cache.Get[int64](app.Context(), "users:last-created")
	if err != nil || !found || id != user.ID {
		t.Fatalf("observer id=%d found=%v err=%v", id, found, err)
	}
}

func TestNativeJobChainsAndBatchesUseRealQueueContracts(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	queued := queuetest.New(app)
	if err := services.DispatchReceiptChain(app.Context(), 42); err != nil {
		t.Fatal(err)
	}
	queued.AssertChained[jobs.SendReceipt](jobs.ArchiveOrder{})
	if err := services.DispatchReceiptBatch(app.Context(), 42); err != nil {
		t.Fatal(err)
	}
	queued.AssertBatchCount(1)
}
