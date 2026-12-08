package feature

import (
	contracts "app/tests/feature/testdata/scannercontracts"
	"testing"
)

func TestRound7NativeCallableValueSemantics(t *testing.T) {
	for _, test := range []struct {
		name string
		call func() string
		want string
	}{
		{"literal var", contracts.Round7LiteralVar, "first"},
		{"parenthesized literal", contracts.Round7ParenthesizedLiteral, "second"},
		{"parenthesized immediate", contracts.Round7ParenthesizedImmediate, "second"},
		{"pointer write", contracts.Round7PointerCall, "second"},
		{"pointer dereference", contracts.Round7PointerDereference, "second"},
		{"copied value", contracts.Round7CopiedBeforePointerWrite, "first"},
		{"future closure", contracts.Round7FutureParenthesizedClosure, "second"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.call(); got != test.want {
				t.Fatalf("got%s want%s", got, test.want)
			}
		})
	}
}
