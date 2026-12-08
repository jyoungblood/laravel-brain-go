package scannercontracts

import (
	"context"
	"fmt"
	"go.laravel.com/event"
)

type Round7Contract interface{ Value() string }
type Round7Alias = Round7Contract
type Round7Embedded interface{ Round7Alias }
type Round7Named string

func (value Round7Named) Value() string { return string(value) }

type Round7Base struct{}

func (Round7Base) Value() string { return "promoted" }

type Round7Promoted struct{ Round7Base }
type Round7Wrong struct{}

func (Round7Wrong) Value(int) string                   { return "wrong" }
func Round7InvokeAlias(value Round7Alias) string       { return value.Value() }
func Round7InvokeEmbedded(value Round7Embedded) string { return value.Value() }
func Round7AliasListener(_ context.Context, value Round7Alias) error {
	return fmt.Errorf("received %s", value.Value())
}
func Round7EmbeddedListener(_ context.Context, value Round7Embedded) error {
	return fmt.Errorf("received %s", value.Value())
}
func Round7Listeners() []event.Listener {
	return []event.Listener{event.Listen(Round7AliasListener), event.Listen(Round7EmbeddedListener)}
}
func Round7DispatchInterfaces(ctx context.Context) error {
	if err := event.Dispatch(ctx, Round7Named("named")); err != nil {
		return err
	}
	if err := event.Dispatch(ctx, Round7Promoted{}); err != nil {
		return err
	}
	return event.Dispatch(ctx, Round7Wrong{})
}
