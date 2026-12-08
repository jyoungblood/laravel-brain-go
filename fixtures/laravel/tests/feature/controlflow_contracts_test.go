package feature_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/tests/feature/testdata/controlflow"
	"go.laravel.com/httpclient"
)

func TestRound4CompiledControlFlowContracts(t *testing.T) {
	channel := func() controlflow.ServiceChannel {
		ch := make(controlflow.ServiceChannel, 1)
		ch <- controlflow.Service{}
		close(ch)
		return ch
	}
	checks := map[string]func() string{
		"converted function": controlflow.ConvertedFunction, "converted alias": controlflow.ConvertedAlias, "converted literal": controlflow.ConvertedLiteral,
		"parenthesized tuple": controlflow.TupleParens, "parenthesized short tuple": controlflow.TupleShortParens,
		"function parameter": func() string {
			return controlflow.FunctionParameter(func() (error, controlflow.Service) { return nil, controlflow.Service{} })
		},
		"named function parameter": func() string {
			return controlflow.NamedFunctionParameter(func() (error, controlflow.Service) { return nil, controlflow.Service{} })
		},
		"function literal": controlflow.FunctionLiteral,
		"sequence": func() string {
			return controlflow.Sequence(func(yield func(controlflow.Service) bool) { yield(controlflow.Service{}) })
		},
		"raw sequence": func() string {
			return controlflow.RawSequence(func(yield func(controlflow.Service) bool) { yield(controlflow.Service{}) })
		},
		"generic sequence": func() string {
			return controlflow.GenericSequence(func(yield func(controlflow.Service) bool) { yield(controlflow.Service{}) })
		},
		"tuple": controlflow.Tuple, "short tuple": controlflow.TupleShort, "method tuple": controlflow.MethodTuple, "named tuple": controlflow.NamedTuple,
		"switch value":    func() string { return controlflow.TypeSwitch(controlflow.Service{}) },
		"switch pointer":  func() string { return controlflow.TypeSwitch(&controlflow.Service{}) },
		"channel range":   func() string { return controlflow.ChannelRange(channel()) },
		"receive":         func() string { return controlflow.Receive(channel()) },
		"select":          func() string { return controlflow.SelectReceive(channel()) },
		"map value":       func() string { return controlflow.MapValues(controlflow.ServiceMap{{}: {}}) },
		"generic channel": func() string { return controlflow.GenericChannel(channel()) },
		"generic tuple":   func() string { return controlflow.GenericTuple(controlflow.Box[controlflow.Service]{}) },
		"generic switch":  func() string { return controlflow.GenericSwitch[controlflow.Service](controlflow.Service{}) },
	}
	for name, run := range checks {
		t.Run(name, func(t *testing.T) {
			if got := run(); got != "service" {
				t.Fatalf("result=%s", got)
			}
		})
	}
	if got := controlflow.MapKeys(controlflow.ServiceMap{{}: {}}); got != "key" {
		t.Fatal(got)
	}
	if got := controlflow.SequencePair(func(yield func(controlflow.Key, controlflow.Service) bool) {
		yield(controlflow.Key{}, controlflow.Service{})
	}); got != "key:service" {
		t.Fatal(got)
	}
	if got := controlflow.RangeAssign([]func() string{controlflow.Second}); got != "second" {
		t.Fatal(got)
	}
	if got := controlflow.RangeAssign(nil); got != "first" {
		t.Fatal(got)
	}
	ready := make(chan int, 1)
	ready <- 1
	if got := controlflow.SelectExhaustive(ready, nil); got != "second" {
		t.Fatal(got)
	}
	if got := controlflow.TypeSwitch(controlflow.Other{}); got != "other" {
		t.Fatal(got)
	}
	if got := controlflow.ShadowedFactory(); got != "other" {
		t.Fatal(got)
	}
	if got := controlflow.TypeSwitch(17); got != "unknown" {
		t.Fatal(got)
	}
}

type controlTransport func(*http.Request) (*http.Response, error)

func (f controlTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRound4NativeHTTPThroughControlFlow(t *testing.T) {
	for _, shape := range []string{"tuple", "channel", "select", "switch", "sequence"} {
		t.Run(shape, func(t *testing.T) {
			calls := []string{}
			client := httpclient.New(httpclient.Options{}).Transport(controlTransport(func(r *http.Request) (*http.Response, error) {
				calls = append(calls, r.URL.String())
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok")), Request: r}, nil
			}))
			clients := make(chan *httpclient.Client, 1)
			clients <- client
			close(clients)
			ctx := context.Background()
			var err error
			switch shape {
			case "tuple":
				err = controlflow.HTTPTuple(ctx, client)
			case "channel":
				err = controlflow.HTTPChannel(ctx, clients)
			case "select":
				err = controlflow.HTTPSelect(ctx, clients)
			case "switch":
				err = controlflow.HTTPTypeSwitch(ctx, client)
			case "sequence":
				err = controlflow.HTTPSequence(ctx, func(yield func(*httpclient.Client) bool) { yield(client) })
			}
			if err != nil || len(calls) != 1 || calls[0] != "https://control.test/"+shape {
				t.Fatalf("calls=%v err=%v", calls, err)
			}
		})
	}
}
