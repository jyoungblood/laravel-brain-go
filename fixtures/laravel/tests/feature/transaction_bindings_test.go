package feature_test

import (
	contracts "app/tests/feature/testdata/scannercontracts"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"reflect"
	"testing"
)

func TestNativeTransactionBindingSemantics(t *testing.T) {
	app := newApp(t)
	connection, err := db.Open(db.Config{URL: "sqlite::memory:"}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := connection.Context(app.Context())
	if _, err := connection.Exec(ctx, "CREATE TABLE binding_people (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	for _, choose := range []bool{false, true} {
		observed, err := contracts.TransactionBindings(ctx, choose)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{"swap_inside": true, "swap_outside": false, "after_block": false, "shadow_inside": false, "after_shadow": true, "zero_inside": false, "after_zero": true, "after_branch": !choose, "after_same": true}
		for name, value := range map[string]bool{"after_yield": !choose, "parentheses": true, "conditional_closure": !choose, "deferred_closure": false, "immediate": true, "parameter": true, "stored_original": true, "after_closure": false, "inside_select": choose, "after_select": false, "inside_type": choose, "after_type": false} {
			want[name] = value
		}
		if !reflect.DeepEqual(observed, want) {
			t.Fatalf("choose=%v observed=%v want=%v", choose, observed, want)
		}
	}
}
