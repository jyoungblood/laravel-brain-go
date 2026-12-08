package controlflow

import (
	"context"
	"iter"

	"go.laravel.com/httpclient"
)

type Service struct{}

func (Service) Work() string { return "service" }

type Key struct{}

func (Key) Work() string { return "key" }

type Other struct{}

func (Other) Work() string { return "other" }

type ServiceChannel chan Service
type ServiceMap map[Key]Service
type Factory func() (error, Service)
type FactoryAlias = Factory
type Items = iter.Seq[Service]
type Pairs = iter.Seq2[Key, Service]
type Box[T any] struct{ Value T }

func (b Box[T]) Pair() (error, T)        { return nil, b.Value }
func Pair[T any](value T) (error, T)     { return nil, value }
func NamedPair() (first, second Service) { return Service{}, Service{} }
func Tuple() string                      { var _, value = Pair[Service](Service{}); return value.Work() }
func TupleShort() string                 { _, value := Pair[Service](Service{}); return value.Work() }
func MethodTuple() string                { var _, value = Box[Service]{}.Pair(); return value.Work() }
func NamedTuple() string                 { var _, value = NamedPair(); return value.Work() }
func TupleParens() string                { var _, value = (NamedPair()); return value.Work() }
func TupleShortParens() string           { _, value := (NamedPair()); return value.Work() }
func FunctionParameter(factory func() (error, Service)) string {
	var _, value = factory()
	return value.Work()
}
func NamedFunctionParameter(factory Factory) string { var _, value = factory(); return value.Work() }
func FunctionLiteral() string {
	factory := func() (error, Service) { return nil, Service{} }
	var _, value = factory()
	return value.Work()
}
func BuildService() (error, Service) { return nil, Service{} }
func ConvertedFunction() string {
	factory := Factory(BuildService)
	_, value := factory()
	return value.Work()
}
func ConvertedAlias() string {
	factory := (FactoryAlias)(BuildService)
	_, value := factory()
	return value.Work()
}
func ConvertedLiteral() string {
	factory := (func() (error, Service))(BuildService)
	_, value := factory()
	return value.Work()
}
func ShadowedFactory() string {
	Factory := func() (error, Other) { return nil, Other{} }
	_, value := Factory()
	return value.Work()
}
func Sequence(values Items) string {
	for value := range values {
		return value.Work()
	}
	return "empty"
}
func SequencePair(values Pairs) string {
	for key, value := range values {
		return key.Work() + ":" + value.Work()
	}
	return "empty"
}
func RawSequence(values func(func(Service) bool)) string {
	for value := range values {
		return value.Work()
	}
	return "empty"
}
func GenericSequence[T interface{ Work() string }](values iter.Seq[T]) string {
	for value := range values {
		return value.Work()
	}
	return "empty"
}
func HTTPSequence(ctx context.Context, clients iter.Seq[*httpclient.Client]) error {
	for client := range clients {
		_, err := client.Get(ctx, "https://control.test/sequence")
		return err
	}
	return nil
}
func TypeSwitch(value any) string {
	switch typed := value.(type) {
	case Service:
		return typed.Work()
	case *Service:
		return typed.Work()
	case Other:
		return typed.Work()
	default:
		return "unknown"
	}
}
func ChannelRange(values ServiceChannel) string {
	for value := range values {
		return value.Work()
	}
	return "empty"
}
func Receive(values ServiceChannel) string { value := <-values; return value.Work() }
func SelectReceive(values <-chan Service) string {
	select {
	case value := <-values:
		return value.Work()
	default:
		return "empty"
	}
}
func MapKeys(values ServiceMap) string {
	for key := range values {
		return key.Work()
	}
	return "empty"
}
func MapValues(values ServiceMap) string {
	for _, value := range values {
		return value.Work()
	}
	return "empty"
}
func First() string  { return "first" }
func Second() string { return "second" }
func RangeAssign(values []func() string) string {
	fn := First
	for _, fn = range values {
	}
	return fn()
}
func SelectExhaustive(a, b <-chan int) string {
	fn := First
	select {
	case <-a:
		fn = Second
	case <-b:
		fn = Second
	}
	return fn()
}

// A lexical generic T must never select this unrelated declaration.
type T struct{}

func (T) Work() string { return "unrelated" }
func GenericChannel[T interface{ Work() string }](values <-chan T) string {
	value := <-values
	return value.Work()
}
func GenericTuple[T interface{ Work() string }](box Box[T]) string {
	var _, value = box.Pair()
	return value.Work()
}
func GenericSwitch[T interface{ Work() string }](input any) string {
	switch value := input.(type) {
	case T:
		return value.Work()
	}
	return "unknown"
}

func HTTPPair(client *httpclient.Client) (error, *httpclient.Client) { return nil, client }
func HTTPTuple(ctx context.Context, client *httpclient.Client) error {
	var _, selected = HTTPPair(client)
	_, err := selected.Get(ctx, "https://control.test/tuple")
	return err
}
func HTTPChannel(ctx context.Context, clients <-chan *httpclient.Client) error {
	for client := range clients {
		_, err := client.Get(ctx, "https://control.test/channel")
		return err
	}
	return nil
}
func HTTPSelect(ctx context.Context, clients <-chan *httpclient.Client) error {
	select {
	case client := <-clients:
		_, err := client.Get(ctx, "https://control.test/select")
		return err
	default:
		return nil
	}
}
func HTTPTypeSwitch(ctx context.Context, value any) error {
	switch client := value.(type) {
	case *httpclient.Client:
		_, err := client.Get(ctx, "https://control.test/switch")
		return err
	}
	return nil
}
