package scanner

import "testing"

func TestHTTPConstructorsCaptureArgumentValues(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";"net/http";h "go.laravel.com/httpclient")
func Builder(ctx context.Context){base:="https://first.test";client:=h.BaseURL(base);base="https://second.test";_=base;client.Get(ctx,"/captured")}
func Request(ctx context.Context){endpoint:="https://first.test/captured";request,_:=http.NewRequest("GET",endpoint,nil);endpoint="https://second.test/wrong";_=endpoint;http.DefaultClient.Do(request)}
`, Options{})
	for _, fn := range []string{"Builder", "Request"} {
		calls := effectsRows(t, effectNode(t, scan, fn), "httpCalls")
		if len(calls) != 1 || calls[0]["url"] != "https://first.test/captured" {
			t.Errorf("%s captured call=%v", fn, calls)
		}
	}
}

func TestHTTPFieldConstructorsCaptureArgumentValues(t *testing.T) {
	scan := effectsScan(t, `package handlers
import("context";h "go.laravel.com/httpclient")
type Handler struct{client *h.Client}
func(handler *Handler) Field(ctx context.Context){base:="https://first.test";handler.client=h.BaseURL(base);base="https://second.test";handler.client.Get(ctx,"/captured");handler.client=h.BaseURL(base);base="https://third.test";_=base;handler.client.Get(ctx,"/replaced")}
func(handler *Handler) Conditional(ctx context.Context,flag bool){base:="https://first.test";handler.client=h.BaseURL(base);if flag{handler.client=h.BaseURL("https://conditional.test")};base="https://second.test";_=base;handler.client.Get(ctx,"/unknown")}
`, Options{})
	calls := effectsRows(t, effectNode(t, scan, "Handler.Field"), "httpCalls")
	if len(calls) != 2 || calls[0]["url"] != "https://first.test/captured" || calls[1]["url"] != "https://second.test/replaced" {
		t.Fatalf("field constructors lost assignment-time values: %v", calls)
	}
	calls = effectsRows(t, effectNode(t, scan, "Handler.Conditional"), "httpCalls")
	if len(calls) != 1 || calls[0]["host"] != "" {
		t.Fatalf("conditional field mutation acquired a definite host: %v", calls)
	}
}
