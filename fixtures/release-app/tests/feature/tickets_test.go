package feature_test

import (
	"fmt"
	"testing"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/tests"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
)

func TestOpeningTicketRunsRegisteredListenerAndJob(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	client.PostJSON("/api/tickets", map[string]any{"user_id": user.ID, "title": "Printer needs paper"}).
		AssertStatus(201).AssertJSONPath("title", "Printer needs paper")
	tickets, err := model.Query[models.Ticket]().With("user").Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 1 || tickets[0].User == nil || tickets[0].User.ID != user.ID {
		t.Fatalf("ticket or belongs_to relationship missing: %#v", tickets)
	}
	client.AssertDatabaseHas("ticket_audits", db.Values{"ticket_id": tickets[0].ID, "action": "opened"})
	owner, err := model.Query[models.User]().With("tickets").Find(client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(owner.Tickets) != 1 || owner.Tickets[0].ID != tickets[0].ID {
		t.Fatal("has_many relationship missing")
	}
	client.GetJSON("/api/tickets").AssertOK().AssertJSONPath("0.user.email", user.Email)
	client.GetJSON(fmt.Sprintf("/api/tickets/%d", tickets[0].ID)).AssertOK().AssertJSONPath("title", tickets[0].Title)
	client.Command("tickets:count").AssertSuccessful().AssertOutputContains("Tickets: 1")
}

func TestTicketValidationAndMissingRecord(t *testing.T) {
	client := tests.New(t)
	queued := queuetest.New(client)
	client.PostJSON("/api/tickets", map[string]any{"title": ""}).AssertUnprocessable()
	client.AssertDatabaseEmpty("tickets").AssertDatabaseEmpty("ticket_audits")
	queued.AssertNothingPushed()
	client.GetJSON("/api/tickets/99999").AssertNotFound()
	client.GetJSON("/does-not-exist").AssertNotFound()
	client.GetJSON("/up").AssertOK()
}

func TestTicketPolicyAllowsOnlyTheOwner(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	other := client.Create(factories.User)
	ticket := client.Create(factories.Ticket.For("user", owner))
	path := fmt.Sprintf("/tickets/%d", ticket.ID)
	client.PutJSON(path, nil).AssertForbidden()
	client.ActingAs(&other).PutJSON(path, nil).AssertForbidden()
	client.AssertDatabaseHas("tickets", db.Values{"id": ticket.ID, "title": "Printer needs paper"})
	client.ActingAs(&owner).PutJSON(path, nil).AssertOK().AssertJSONPath("title", "Resolved")
	client.AssertDatabaseHas("tickets", db.Values{"id": ticket.ID, "title": "Resolved"})
}

func TestRegisteredListenerQueuesTheRightTicket(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	queued := queuetest.New(client)
	client.PostJSON("/api/tickets", map[string]any{"user_id": user.ID, "title": "Queued ticket"}).AssertStatus(201)
	tickets, err := model.Query[models.Ticket]().Get(client.Context())
	if err != nil || len(tickets) != 1 {
		t.Fatalf("tickets=%v err=%v", tickets, err)
	}
	queued.AssertPushed(func(job queuetest.Job[jobs.RecordTicket]) bool { return job.Job.TicketID == tickets[0].ID })
	client.AssertDatabaseEmpty("ticket_audits")
}

func TestRecordTicketJobWritesTheAudit(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ticket := client.Create(factories.Ticket.For("user", owner))
	client.Attempt(jobs.RecordTicket{TicketID: ticket.ID}).AssertSucceeded()
	client.AssertDatabaseHas("ticket_audits", db.Values{"ticket_id": ticket.ID, "action": "opened"})
}
