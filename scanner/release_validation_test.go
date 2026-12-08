package scanner_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jyoungblood/laravel-brain-go/scanner"
)

func TestReleaseTransactionRetainsCapturedModelIdentity(t *testing.T) {
	scan, err := scanner.Scan(context.Background(), "../fixtures/release-app", scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range scan.Diagnostics {
		if diagnostic["code"] == "indirect-callable" && diagnostic["file"] == "actions/tickets.go" {
			t.Error("a captured model value is not a callable:", diagnostic["message"])
		}
	}
	found := false
	for _, edge := range scan.Graph.Edges {
		if strings.HasPrefix(edge.Source, "fn::app/actions.closure@") && edge.Target == "model::app/models.Ticket" && edge.Type == "uses-model" && edge.Label == "Create" {
			found = true
		}
	}
	if !found {
		t.Error("real transaction's model.Create lost its Ticket model edge")
	}
}

func TestReleaseCapturedModelPointerKeepsStaticType(t *testing.T) {
	scan := scanFiles(t, map[string]string{"main.go": `package app
import("context"; "go.laravel.com/db"; "go.laravel.com/model")
type Ticket struct{ID int64;Title string}
func Open(ctx context.Context) error {
 ticket:=Ticket{Title:"Paper"}
 return db.Transaction(ctx,func(tx context.Context)error{return model.Create(tx,&ticket)})
}`})
	if hasDiagnostic(scan, "indirect-callable") {
		t.Error("struct capture mislabeled callable")
	}
	found := false
	for _, node := range scan.Graph.Nodes {
		if !strings.Contains(node.ID, "closure@") {
			continue
		}
		if queries, ok := node.Data["dbQueries"].([]any); ok {
			for _, raw := range queries {
				query := raw.(map[string]any)
				if query["operation"] == "Create" && query["model"] == "example.test/app.Ticket" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Error("captured model type missing from Create query")
	}
}

func TestReleaseWorkflowGraphMatchesNativeBehavior(t *testing.T) {
	scan, err := scanner.Scan(context.Background(), "../fixtures/release-app", scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range []struct{ from, to, kind string }{
		{"route::POST::/api/tickets", "fn::app/handlers/tickets.Store", "route-to-action"},
		{"fn::app/handlers/tickets.Store", "fn::app/actions.OpenTicket", "calls"},
		{"type::app/events.TicketOpened", "fn::app/listeners.RecordTicket", "event-to-listener"},
		{"fn::app/listeners.RecordTicket", "type::app/jobs.RecordTicket", "dispatches"},
		{"type::app/jobs.RecordTicket", "fn::app/jobs.RecordTicket.Handle", "job-to-action"},
		{"model::app/models.Ticket", "model::app/models.User", "model-relationship"},
		{"model::app/models.User", "model::app/models.Ticket", "model-relationship"},
		{"fn::app/handlers/tickets.Update", "fn::app/models.UpdateTicket", "policy"},
		{"fn::app/handlers/tickets.Update", "model::app/models.Ticket", "uses-model"},
		{"fn::app/handlers/tickets.Store", "type::app/handlers/tickets.NewTicket", "validates"},
		{"fn::app/handlers/welcome.Show", "view::Welcome", "renders"},
	} {
		if !hasEdge(scan, edge.from, edge.to, edge.kind) {
			t.Errorf("missing native workflow edge: %+v", edge)
		}
	}
	reachable := scan.Graph.Reachable([]string{"route::POST::/api/tickets"}, -1)
	for _, id := range []string{"model::app/models.Ticket", "type::app/events.TicketOpened", "type::app/jobs.RecordTicket", "fn::app/jobs.RecordTicket.Handle"} {
		if !reachable[id] {
			t.Errorf("native executed target not reachable: %s", id)
		}
	}
	job := fixtureNode(t, scan, "fn::app/jobs.RecordTicket.Handle")
	queries := dataList(t, job, "dbQueries")
	if len(queries) != 1 || queries[0]["table"] != "ticket_audits" || queries[0]["operation"] != "Insert" {
		t.Fatalf("native job insert missing: %v", queries)
	}
}
