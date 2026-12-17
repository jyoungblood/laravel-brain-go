package scanner_test

import "testing"

func TestFrameworkFallbackMethods(t *testing.T) {
	for _, version := range []string{"v0.2.0", "v0.3.0", "v0.4.0"} {
		s := scanFiles(t, map[string]string{
			"go.mod": "module example.test/app\nrequire (\n go.laravel.com " + version + "\n)\n",
			"routes.go": `package app
import "go.laravel.com/routing"
func Routes(r *routing.Router){ r.Fallback(missing); r.Any("/all", handler) }`,
		})
		counts := map[string]int{}
		for _, route := range findKind(s, "route") {
			uri := route.Data["uri"].(string)
			counts[uri]++
			if uri == "/{fallback...}" && version != "v0.2.0" && (route.Data["method"] != "GET" || route.Data["implicitHead"] != true || route.Data["acceptsAnyMethod"] == true) {
				t.Fatal(version, route)
			}
		}
		want := 1
		if version == "v0.2.0" {
			want = 6
		}
		if counts["/{fallback...}"] != want || counts["/all"] != 6 {
			t.Fatal(version, counts)
		}
	}
}

func TestFrameworkPrecognitionAndOptionalGuards(t *testing.T) {
	s := scanFiles(t, map[string]string{"routes.go": `package app
import ("go.laravel.com/routing"; a "go.laravel.com/auth")
func Routes(r *routing.Router){
    r.Middleware(a.Via(token).OrSession()).Post("/private", handler).Precognitive()
    r.Precognitive().Middleware(a.Via(token).Optional().OrSession()).Post("/public", handler)
}`})
	for uri, want := range map[string]string{"/private": "authed", "/public": "public"} {
		n := fixtureNode(t, s, "route::POST::"+uri)
		if n.Data["security"].(map[string]any)["exposure"] != want {
			t.Fatal(n)
		}
	}
}

func TestFrameworkUniqueJobs(t *testing.T) {
	s := scanFiles(t, map[string]string{"jobs/export.go": `package jobs
import ("context";"go.laravel.com/queue";"time")
type Export struct{}
func (Export) Handle(context.Context) error {return nil}
func (Export) JobOptions() queue.Options {return queue.Options{UniqueFor:2*time.Minute,Unique:false}}
type Upload struct{}
func (Upload) Handle(context.Context) error {return nil}
func (Upload) JobOptions() queue.Options {return queue.Options{Unique:true}}
type Report struct{}
func (Report) Handle(context.Context) error {return nil}
func (Report) JobOptions() queue.Options {return queue.Options{UniqueFor:ttl()}}`})
	for name, want := range map[string]any{"Export": true, "Upload": true, "Report": nil} {
		job := fixtureNode(t, s, "type::example.test/app/jobs."+name).Data["job"].(map[string]any)
		if job["unique"] != want || name == "Export" && job["uniqueFor"] != float64(120) {
			t.Fatal(name, job)
		}
	}
}

func TestFrameworkRelationshipOperations(t *testing.T) {
	s := scanFiles(t, map[string]string{"store.go": `package app
import m "go.laravel.com/model"
type Embedded struct { m.Model; ID int64 }
type Post struct { ID int64 }
func Load(p *Post){
    m.LoadQuery(ctx,p,"tags",filter)
    m.LoadWhere(ctx,p,"tags",filter)
    m.AttachTo(ctx,p,"tags",1)
    m.DetachFrom(ctx,p,"tags",1)
    m.AttachMissing(ctx,p,tag)
    m.Query[Post]().WithRequiredWhere("tags",filter)
}`})
	fixtureNode(t, s, "model::example.test/app.Embedded")
	q := dataList(t, fixtureNode(t, s, "fn::example.test/app.Load"), "dbQueries")
	if len(q) != 5 {
		t.Fatal(q)
	}
	for _, row := range q {
		if row["model"] != "example.test/app.Post" {
			t.Fatal(row)
		}
	}
}

func TestFrameworkValidationBagRename(t *testing.T) {
	s := scanFiles(t, map[string]string{"handlers.go": `package app
import("go.laravel.com/web";v "go.laravel.com/validation";r "go.laravel.com/validation/rule")
type Form struct { Title string }
func(f *Form)Rules()v.Rules{return v.For(f,r.Field(&f.Title,r.Required))}
func Before(request *web.Request){var f Form; request.ValidateInInto("edit",&f)}
func After(request *web.Request){var f Form; request.ValidateIntoBag("edit",&f)}`})
	for _, fn := range []string{"Before", "After"} {
		fixtureEdge(t, s, "fn::example.test/app."+fn, "type::example.test/app.Form", "validates")
	}
}

func TestFrameworkNestedPackagesAndListenerChecks(t *testing.T) {
	s := scanFiles(t, map[string]string{"app.go": `package app
import ("go.laravel.com"; "go.laravel.com/event"; "context")
type Parent struct{}
type Child struct{}
func (Parent) Register(r *laravel.Registrar)error{r.Packages(&Child{});return nil}
func (*Child) Register(r *laravel.Registrar)error{return nil}
type Created struct{}
func Check(ctx context.Context)bool{return event.HasListeners[Created](ctx)}
func Send(ctx context.Context){event.Dispatch(ctx,Created{})}`})
	fixtureEdge(t, s, "type::example.test/app.Parent", "type::example.test/app.Child", "registers-provider")
	fixtureEdge(t, s, "fn::example.test/app.Send", "type::example.test/app.Created", "dispatches")
	if hasEdge(s, "fn::example.test/app.Check", "type::example.test/app.Created", "dispatches") {
		t.Fatal("listener lookup dispatched an event")
	}
}
