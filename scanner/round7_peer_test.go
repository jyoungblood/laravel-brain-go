package scanner_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

func TestRound7InterfaceSignaturesRespectGoTypeAliases(t *testing.T) {
	for _, item := range []struct{ name, requirement, implementation string }{
		{"declared-alias", "Alias", "string"},
		{"nested-alias", "[]Alias", "[]string"},
		{"builtin-alias", "byte", "uint8"},
		{"pointer-alias", "*Alias", "*string"},
		{"map-alias", "map[Alias][]byte", "map[string][]uint8"},
		{"channel-alias", "<-chan Alias", "<-chan string"},
		{"function-alias", "func(Alias)byte", "func(string)uint8"},
		{"anonymous-struct-alias", "struct{Value Alias}", "struct{Value string}"},
		{"anonymous-interface-alias", "interface{Read()Alias}", "interface{Read()string}"},
	} {
		t.Run(item.name, func(t *testing.T) {
			source := `package app
type Alias=string
type Contract interface {Work(` + item.requirement + `)}
type Impl struct{}
func(Impl)Work(` + item.implementation + `){}
var _ Contract = Impl{}
func Invoke(value Contract){value.Work(nilValue())}
func nilValue() ` + item.requirement + ` {var value ` + item.requirement + `; return value}
`
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, "main.go", source, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := new(types.Config).Check("example.test/app", set, []*ast.File{file}, nil); err != nil {
				t.Fatal("native type identity oracle:", err)
			}
			scan := scanFiles(t, map[string]string{"main.go": source})
			if !hasEdge(scan, "fn::example.test/app.Invoke", "fn::example.test/app.Impl.Work", "possible-call") {
				t.Fatal("valid native alias signature omitted from interface targets")
			}
		})
	}
}

func TestRound7InterfaceSignatureAliasesDoNotFlattenDefinedTypes(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
 type Named string
 type Alias=Named
 type Contract interface{Work(Alias)}
 type Right struct{};func(*Right)Work(Named){}
 type Wrong struct{};func(Wrong)Work(string){}
 func Invoke(value Contract,argument Alias){value.Work(argument)}
 `})
	if !hasEdge(scan, "fn::example.test/app.Invoke", "fn::example.test/app.Right.Work", "possible-call") {
		t.Fatal("pointer implementation of named alias missing")
	}
	if hasEdge(scan, "fn::example.test/app.Invoke", "fn::example.test/app.Wrong.Work", "") {
		t.Fatal("defined type flattened to string")
	}
}
