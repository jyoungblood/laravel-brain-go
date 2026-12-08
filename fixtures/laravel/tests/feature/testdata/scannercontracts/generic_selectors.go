package scannercontracts

type GenericBox[T any] struct{ Value T }

func (b GenericBox[T]) Read() T      { return b.Value }
func (b GenericBox[T]) All() []T     { return []T{b.Value} }
func GenericSliceReturnCall() string { return GenericBox[SelectorService]{}.All()[0].Run() }

type SelectorService struct{}

func (SelectorService) Run() string { return "service" }

type ServiceBox = GenericBox[SelectorService]
type EmbeddedServiceBox struct{ ServiceBox }
type DefinedService SelectorService
type DefinedBox GenericBox[SelectorService]

type GenericPair[A, B any] struct {
	First  A
	Second B
}

func (p GenericPair[X, Y]) Select() Y { return p.Second }

type PairAlias = GenericPair[int, SelectorService]

func ExplicitGeneric[T any](value T) T { return value }

func GenericParameterCall(value GenericBox[SelectorService]) string { return value.Read().Run() }
func RenamedGenericReceiverCall(value PairAlias) string             { return value.Select().Run() }
func ExplicitGenericFunctionCall() string {
	return ExplicitGeneric[SelectorService](SelectorService{}).Run()
}
func DefinedGenericFieldCall() string { return DefinedBox{}.Value.Run() }

// This package type deliberately has the same spelling as a lexical type
// parameter. Its method must never become the generic body's call target.
type T struct{}

func (T) Run() string { return "unrelated" }
func UnknownGenericCall[T interface{ Run() string }](value GenericBox[T]) string {
	return value.Read().Run()
}
func UnknownDirectGenericCall[T interface{ Run() string }](value T) string   { return value.Run() }
func UnknownSliceGenericCall[T interface{ Run() string }](value []T) string  { return value[0].Run() }
func UnknownPointerGenericCall[T interface{ Run() string }](value *T) string { return (*value).Run() }
func UnknownArrayGenericCall[T interface{ Run() string }](value [1]T) string { return value[0].Run() }
func UnknownMapGenericCall[T interface{ Run() string }](value map[string]T) string {
	return value["x"].Run()
}
func UnknownAssertionGenericCall[T interface{ Run() string }](value any) string {
	return value.(T).Run()
}
func GenericSlice[T any](value T) []T { return []T{value} }
func UnknownReturnGenericCall[T interface{ Run() string }](value T) string {
	return GenericSlice[T](value)[0].Run()
}

type FarService struct{}

func (FarService) Run() string { return "far" }

type FarLayer struct{ FarService }
type ServiceAlias = SelectorService
type AliasDepth struct {
	ServiceAlias
	FarLayer
}

func AliasDepthCall() string   { return AliasDepth{}.Run() }
func (AliasDepth) Own() string { return "own" }

type DefinedLayer AliasDepth

func DefinedEmbeddedCall() string { return DefinedLayer{}.Run() }

func GenericSelectedCall() string {
	b := GenericBox[SelectorService]{Value: SelectorService{}}
	return b.Read().Run()
}

func AliasSelectedCall() string {
	b := ServiceBox{Value: SelectorService{}}
	return b.Read().Run()
}

func EmbeddedSelectedCall() string {
	b := EmbeddedServiceBox{ServiceBox: ServiceBox{Value: SelectorService{}}}
	return b.Read().Run()
}

func GenericFieldSelectedCall() string {
	b := GenericBox[SelectorService]{Value: SelectorService{}}
	return b.Value.Run()
}
