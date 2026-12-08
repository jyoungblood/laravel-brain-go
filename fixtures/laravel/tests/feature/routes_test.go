package feature_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"app/bootstrap"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type routeContract struct {
	Method  string `json:"method"`
	URI     string `json:"uri"`
	Name    string `json:"name"`
	Handler string `json:"handler"`
}

// This independent runtime oracle checks the saved source-scanner route
// contract against routes actually registered by the pinned framework.
func TestRuntimeRouteCatalogueMatchesScannerContract(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
	opts := bootstrap.Options()
	opts.Env = config.NewEnv(map[string]string{
		"APP_ENV": "testing", "APP_BASE_PATH": root,
		"APP_KEY":           "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"OTEL_SDK_DISABLED": "true",
	})
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	var got []routeContract
	for _, route := range app.Routes() {
		if !strings.HasPrefix(route.Handler, "app/") {
			continue
		}
		for _, method := range route.Methods {
			if method == "HEAD" {
				continue
			} // GET's implicit HEAD is tested by the framework.
			got = append(got, routeContract{method, route.URI, route.Name, route.Handler})
		}
	}
	sort.Slice(got, func(i, j int) bool { return got[i].Method+got[i].URI < got[j].Method+got[j].URI })
	raw, err := os.ReadFile(filepath.Join(root, "expected-routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want []routeContract
	if err = json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("runtime route catalogue mismatch:\n got %#v\nwant %#v", got, want)
	}
}
