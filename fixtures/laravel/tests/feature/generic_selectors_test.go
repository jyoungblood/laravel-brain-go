package feature_test

import (
	contracts "app/tests/feature/testdata/scannercontracts"
	"testing"
)

func TestNativeGenericSelectorContracts(t *testing.T) {
	for name, invoke := range map[string]func() string{
		"generic":  contracts.GenericSelectedCall,
		"alias":    contracts.AliasSelectedCall,
		"embedded": contracts.EmbeddedSelectedCall,
		"field":    contracts.GenericFieldSelectedCall,
		"parameter": func() string {
			return contracts.GenericParameterCall(contracts.GenericBox[contracts.SelectorService]{})
		},
		"renamed":          func() string { return contracts.RenamedGenericReceiverCall(contracts.PairAlias{}) },
		"function":         contracts.ExplicitGenericFunctionCall,
		"defined":          contracts.DefinedGenericFieldCall,
		"alias depth":      contracts.AliasDepthCall,
		"defined embedded": contracts.DefinedEmbeddedCall,
		"unknown":          func() string { return contracts.UnknownGenericCall(contracts.GenericBox[contracts.SelectorService]{}) },
		"unknown direct":   func() string { return contracts.UnknownDirectGenericCall(contracts.SelectorService{}) },
		"slice result":     contracts.GenericSliceReturnCall,
		"unknown slice":    func() string { return contracts.UnknownSliceGenericCall([]contracts.SelectorService{{}}) },
		"unknown pointer":  func() string { return contracts.UnknownPointerGenericCall(&contracts.SelectorService{}) },
		"unknown array":    func() string { return contracts.UnknownArrayGenericCall([1]contracts.SelectorService{{}}) },
		"unknown map":      func() string { return contracts.UnknownMapGenericCall(map[string]contracts.SelectorService{"x": {}}) },
		"unknown assertion": func() string {
			return contracts.UnknownAssertionGenericCall[contracts.SelectorService](contracts.SelectorService{})
		},
		"unknown return": func() string { return contracts.UnknownReturnGenericCall(contracts.SelectorService{}) },
	} {
		t.Run(name, func(t *testing.T) {
			if got := invoke(); got != "service" {
				t.Fatalf("got %q", got)
			}
		})
	}
}
