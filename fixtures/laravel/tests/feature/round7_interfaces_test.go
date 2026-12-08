package feature

import (
	contracts "app/tests/feature/testdata/scannercontracts"
	"context"
	"go.laravel.com/event"
	"testing"
)

func TestRound7NativeInterfaceListenersAndCalls(t *testing.T) {
	for _, value := range []contracts.Round7Embedded{contracts.Round7Named("named"), contracts.Round7Promoted{}} {
		if got := contracts.Round7InvokeAlias(value); got != value.Value() {
			t.Fatal("alias dispatch changed")
		}
		if got := contracts.Round7InvokeEmbedded(value); got != value.Value() {
			t.Fatal("embedded interface dispatch changed")
		}
		for _, listener := range contracts.Round7Listeners() {
			dispatcher := event.New([]event.Listener{listener})
			if err := dispatcher.Dispatch(context.Background(), value); err == nil || err.Error() != "received "+value.Value() {
				t.Fatalf("native listener did not receive %T: %v", value, err)
			}
			if err := dispatcher.Dispatch(context.Background(), contracts.Round7Wrong{}); err != nil {
				t.Fatalf("wrong method signature received event: %v", err)
			}
		}
	}
}
