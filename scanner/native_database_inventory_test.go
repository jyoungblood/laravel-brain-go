package scanner

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"go.laravel.com/str"
)

// Check the full public native database surface, not a self-selected list of
// examples. Execution APIs take a context/request and report an error; the small
// explicit exception list contains context/transaction management and SQL-only
// compilation. Iterator return types identify delayed execution independently.
func TestNativeDatabaseAPIInventory(t *testing.T) {
	file, _ := runtime.FuncForPC(reflect.ValueOf(str.Singular).Pointer()).FileLine(0)
	framework := filepath.Dir(filepath.Dir(file))
	nonQuery := wordSet(`From InTransaction Context Within Connection Outside Writer TrackWrites ReadFromWriter Concurrent Transaction TransactionValue TransactionWithAttempts TransactionValueWithAttempts AfterCommit Begin Commit Rollback ToSQL`)
	count, lazyCount := 0, 0
	for _, pkg := range []string{"model", "db", "schema"} {
		dir := filepath.Join(framework, pkg)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, entry.Name()), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, decl := range tree.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || !fn.Name.IsExported() {
					continue
				}
				receiver := ""
				if fn.Recv != nil {
					typ := baseType(fn.Recv.List[0].Type)
					id, ok := typ.(*ast.Ident)
					if !ok {
						continue
					}
					receiver = id.Name
					allowed := map[string]bool{"model.Builder": true, "model.UniqueRule": true, "model.ExistsRule": true, "db.DB": true, "db.Query": true, "db.SchemaBuilder": true, "db.Migrator": true}
					if !allowed[pkg+"."+receiver] {
						continue
					}
				}
				first := ""
				if fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
					first = exprText(fn.Type.Params.List[0].Type)
				}
				contextual := first == "context.Context" || (pkg == "model" && first == "Request")
				result := ""
				if fn.Type.Results != nil {
					for _, field := range fn.Type.Results.List {
						result += exprText(field.Type) + ";"
					}
				}
				deferred := strings.Contains(result, "iter.Seq2")
				expected := contextual && !nonQuery[fn.Name.Name] && (strings.Contains(result, "error") || strings.Contains(result, "*sql.Row")) && !deferred
				// A generic receiver exists only to identify an API, not to execute it.
				source := &sourceFile{pkg: "probe", imports: map[string]string{"native": "go.laravel.com/" + pkg}}
				env := newScope(nil)
				receiverName := "native"
				if receiver != "" {
					receiverName = "receiver"
					env.vars[receiverName] = binding{typ: "go.laravel.com/" + pkg + "." + receiver}
				}
				expr, err := parser.ParseExpr(receiverName + "." + fn.Name.Name + "(ctx)")
				if err != nil {
					t.Fatal(err)
				}
				call := expr.(*ast.CallExpr)
				a := &analyzer{symbols: map[string]*symbol{}}
				root, method, chain := a.callRoot(source, call, env)
				executes, lazy := a.databaseOperation(source, call, root, method, chain, env)
				if executes != expected || lazy != deferred {
					t.Errorf("%s.%s.%s declared %s: got execution=%v lazy=%v want execution=%v lazy=%v", pkg, receiver, fn.Name.Name, result, executes, lazy, expected, deferred)
				}
				count++
				if deferred {
					lazyCount++
				}
			}
		}
	}
	t.Logf("Inventoried %d public APIs, including %d iterator APIs", count, lazyCount)
	info, ok := debug.ReadBuildInfo()
	if !ok {
		t.Fatal("missing build information for framework inventory")
	}
	version := ""
	for _, dep := range info.Deps {
		if dep.Path == "go.laravel.com" {
			version = dep.Version
			break
		}
	}
	expected, known := map[string]int{"v0.2.0": 478, "v0.3.0": 480, "v0.4.0": 498}[version]
	if !known {
		t.Fatalf("review the native database inventory for go.laravel.com %q", version)
	}
	if count != expected || lazyCount != 16 {
		t.Fatalf("go.laravel.com %s: got %d APIs/%d iterator APIs, want %d/16", version, count, lazyCount, expected)
	}
}
