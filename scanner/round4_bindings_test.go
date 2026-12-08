package scanner

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestRound4CachedControlBindingsFollowBuildSelection(t *testing.T) {
	root := effectsProject(t, map[string]string{
		"types.go":          `package app;type First struct{};func(First)Work(){};type Second struct{};func(Second)Work(){}`,
		"chosen_linux.go":   `package app;type Chosen = First`,
		"chosen_darwin.go":  `package app;type Chosen = Second`,
		"broken_windows.go": `package app;func Broken(`,
		"caller.go":         `package app;func Call(values <-chan Chosen){select{case value:=<-values:value.Work();default:}}`,
	})
	cache := NewCache()
	for _, platform := range []string{"linux", "darwin", "linux"} {
		opts := Options{GOOS: platform, GOARCH: "amd64"}
		scan, err := cache.Scan(context.Background(), root, opts)
		if err != nil {
			t.Fatal(err)
		}
		assertCold(t, root, opts, scan)
		want := "First"
		if platform == "darwin" {
			want = "Second"
		}
		found := false
		for _, edge := range scan.Graph.Edges {
			if edge.Source == "fn::app.Call" && edge.Type == "calls" {
				if edge.Target == "fn::app."+want+".Work" {
					found = true
				} else if strings.HasSuffix(edge.Target, ".Work") {
					t.Fatalf("%s kept wrong receiver %s", platform, edge.Target)
				}
			}
		}
		if !found {
			t.Fatalf("%s lost selected receiver %s", platform, want)
		}
	}
}

func TestRound4ControlFlowPreservesReceiverTypes(t *testing.T) {
	scan := effectsScan(t, `package handlers
type Service struct{}
func(Service) Work(){}
type Key struct{}
func(Key) Work(){}
func First(){}
func Second(){}
func Pair()(error,Service){return nil,Service{}}
func TupleDeclaration(){var _,service=Pair();service.Work()}
func Assert(value any){switch service:=value.(type){case Service:service.Work();case *Service:service.Work()}}
func MapRange(values map[string]Service){for _,service:=range values{service.Work()}}
func ChannelRange(values <-chan Service){for service:=range values{service.Work()}}
func SelectReceive(values <-chan Service){select{case service:=<-values:service.Work();default:}}
func MapLookup(values map[string]Service){service,ok:=values["key"];if ok{service.Work()}}
func MapKeys(values map[Key]Service){for key:=range values{key.Work()}}
func RangeAssign(){fn:=First;for _,fn=range []func(){Second}{};fn()}
func SelectExhaustive(a,b <-chan int){fn:=First;select{case <-a:fn=Second;case <-b:fn=Second};fn()}
`, Options{})
	for _, fn := range []string{"TupleDeclaration", "Assert", "MapRange", "ChannelRange", "SelectReceive", "MapLookup"} {
		found := 0
		for _, edge := range scan.Graph.Edges {
			if edge.Source == "fn::app/handlers."+fn && edge.Target == "fn::app/handlers.Service.Work" && strings.Contains(edge.Type, "call") {
				found++
			}
		}
		want := 1
		if fn == "Assert" {
			want = 2
		}
		if found != want {
			t.Errorf("%s resolved %d Service.Work calls, want %d", fn, found, want)
		}
	}
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "fn::app/handlers.MapKeys" && edge.Target == "fn::app/handlers.Service.Work" {
			t.Error("map key acquired value receiver type")
		}
		if edge.Source == "fn::app/handlers.RangeAssign" && edge.Target == "fn::app/handlers.First" && edge.Type == "calls" {
			t.Error("range assignment ignored possible reassignment")
		}
		if edge.Source == "fn::app/handlers.SelectExhaustive" && edge.Target == "fn::app/handlers.First" {
			t.Error("select retained impossible unchanged branch")
		}
	}
}

func TestRound4TupleBindingsUseDeclaredFunctionSignatures(t *testing.T) {
	scan := effectsScan(t, `package handlers
type Service struct{};func(Service)Work(){}
type Factory func()(error,Service)
func Parameter(factory func()(error,Service)){var _,service=factory();service.Work()}
func NamedParameter(factory Factory){var _,service=factory();service.Work()}
func Literal(){factory:=func()(error,Service){return nil,Service{}};var _,service=factory();service.Work()}
`, Options{})
	for _, name := range []string{"Parameter", "NamedParameter", "Literal"} {
		found := false
		for _, edge := range scan.Graph.Edges {
			found = found || edge.Source == "fn::app/handlers."+name && edge.Target == "fn::app/handlers.Service.Work" && edge.Type == "calls"
		}
		if !found {
			t.Errorf("%s lost declared function result type", name)
		}
	}
}

func TestRound4ScannerMatchesCompiledControlFlow(t *testing.T) {
	source, err := os.ReadFile("../fixtures/laravel/tests/feature/testdata/controlflow/contracts.go")
	if err != nil {
		t.Fatal(err)
	}
	scan := effectsScan(t, string(source), Options{})
	for _, name := range []string{"Tuple", "TupleShort", "MethodTuple", "NamedTuple", "TupleParens", "TupleShortParens", "FunctionParameter", "NamedFunctionParameter", "FunctionLiteral", "ConvertedFunction", "ConvertedAlias", "ConvertedLiteral", "Sequence", "SequencePair", "RawSequence", "TypeSwitch", "ChannelRange", "Receive", "SelectReceive", "MapValues"} {
		found := false
		for _, edge := range scan.Graph.Edges {
			found = found || edge.Source == "fn::app/handlers."+name && edge.Target == "fn::app/handlers.Service.Work" && edge.Type == "calls"
		}
		if !found {
			t.Errorf("%s lost compiled Service.Work target", name)
		}
	}
	keyFound := false
	shadowFound := false
	for _, edge := range scan.Graph.Edges {
		if edge.Source == "fn::app/handlers.ShadowedFactory" && strings.HasSuffix(edge.Target, ".Work") {
			shadowFound = edge.Target == "fn::app/handlers.Other.Work"
			if !shadowFound {
				t.Errorf("shadowed function type guessed a conversion: %v", edge)
			}
		}
		keyFound = keyFound || edge.Source == "fn::app/handlers.MapKeys" && edge.Target == "fn::app/handlers.Key.Work"
		if strings.HasPrefix(edge.Source, "fn::app/handlers.Generic") && edge.Target == "fn::app/handlers.T.Work" {
			t.Errorf("generic variable guessed package T: %v", edge)
		}
		if edge.Source == "fn::app/handlers.TypeSwitch" && edge.Type == "calls" && edge.Target == "fn::app/handlers.T.Work" {
			t.Error("type switch acquired unrelated case")
		}
	}
	if !keyFound {
		t.Error("map key method target missing")
	}
	if !shadowFound {
		t.Error("shadowed callable lost its actual result type")
	}
	for name, path := range map[string]string{"HTTPTuple": "tuple", "HTTPChannel": "channel", "HTTPSelect": "select", "HTTPTypeSwitch": "switch", "HTTPSequence": "sequence"} {
		calls := effectsRows(t, effectNode(t, scan, name), "httpCalls")
		if len(calls) != 1 || calls[0]["url"] != "https://control.test/"+path {
			t.Errorf("%s native HTTP call=%v", name, calls)
		}
	}
}
