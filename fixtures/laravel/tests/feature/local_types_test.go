package feature_test

import (
	contracts "app/tests/feature/testdata/scannercontracts"
	"testing"
)

func TestNativeLocalTypeResolution(t *testing.T) {
	for name, item := range map[string]struct {
		call func() string
		want string
	}{
		"import_alias":  {contracts.LocalAliasShadowsImport, "other"},
		"builtin_alias": {contracts.LocalAliasShadowsBuiltin, "other"},
		"shadow":        {contracts.LocalTypeShadowsPackage, "local"},
		"alias":         {contracts.LocalAliasUsesDeclaredType, "other"},
		"embedding":     {contracts.LocalDefinedTypePromotesEmbeddedMethod, "other"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := item.call(); got != item.want {
				t.Fatalf("got %q want %q", got, item.want)
			}
		})
	}
}
