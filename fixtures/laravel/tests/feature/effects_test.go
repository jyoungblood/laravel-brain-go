package feature_test

import (
	"go.laravel.com/auth"
	"go.laravel.com/cache"
	"go.laravel.com/httpclient"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/middleware"
	"go.laravel.com/web"
	"testing"
	"time"
)

type embeddedAuth struct{ auth.Authenticate }
type nestedAuth struct{ embeddedAuth }
type guestAuth struct{ auth.RedirectIfAuthenticated }

var _ web.Middleware = nestedAuth{}
var _ web.Middleware = guestAuth{}
var _ web.Middleware = middleware.ValidateSignature{}

func configuredHTTPClient() *httpclient.Client {
	client := httpclient.BaseURL("https://native.example.test/v2").Timeout(time.Second).Retry(2, 10*time.Millisecond)
	return client
}
func wrapHTTPClient(client *httpclient.Client) *httpclient.Client {
	return client.Timeout(2 * time.Second)
}

func TestNativeEffectHTTPFactoriesAndBasePath(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	outgoing := httpclienttest.New(app).PreventStrayRequests().Respond("native.example.test/*", httpclienttest.Status(200))
	response, err := wrapHTTPClient(configuredHTTPClient()).Get(app.Context(), "/orders")
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != 200 {
		t.Fatalf("status %d", response.Status)
	}
	outgoing.AssertSent(func(request *httpclienttest.Request) bool {
		return request.URL == "https://native.example.test/v2/orders" && request.Method == "GET"
	})
}
func TestNativeEffectCacheStoreBulkAndPull(t *testing.T) {
	t.Parallel()
	app := newApp(t)
	ctx := app.Context()
	store := cache.Use("memory")
	if err := store.PutMany(ctx, map[string]any{"theme": "dark", "locale": "en"}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if exists, err := store.Has(ctx, "theme"); err != nil || !exists {
		t.Fatalf("has=%v err=%v", exists, err)
	}
	value, found, err := store.Pull[string](ctx, "theme")
	if err != nil || !found || value != "dark" {
		t.Fatalf("pull %q %v %v", value, found, err)
	}
	if exists, err := store.Has(ctx, "theme"); err != nil || exists {
		t.Fatalf("pull must invalidate: %v %v", exists, err)
	}
	values, err := store.Many[string](ctx, "locale", "theme")
	if err != nil || values["locale"] != "en" || len(values) != 1 {
		t.Fatalf("remaining cache %v %v", values, err)
	}
}
