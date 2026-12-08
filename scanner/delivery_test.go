package scanner_test

import (
	"context"
	"fmt"
	"github.com/jyoungblood/laravel-brain-go/scanner"
	"testing"
)

func TestNativeDeliveryUsesMessageArgumentAndAllSendForms(t *testing.T) {
	cases := []struct {
		name, expression, kind, target string
		queued                         bool
	}{
		{"mail send", "mail.Send(ctx,Receipt{})", "mail", "Receipt", false},
		{"mail pointer", "mail.Send(ctx,&Receipt{})", "mail", "Receipt", false},
		{"mail new", "mail.Send(ctx,new(Receipt))", "mail", "Receipt", false},
		{"mail queue", "mail.Queue(ctx,Receipt{})", "mail", "Receipt", true},
		{"mail builder", "mail.To(users[0]).Queue(ctx,Receipt{})", "mail", "Receipt", true},
		{"typed mailer", "mailer.Send(ctx,Receipt{})", "mail", "Receipt", false},
		{"notification send", "notification.Send(ctx,Notice{},users[0])", "notification", "Notice", false},
		{"notification queue", "notification.Queue(ctx,Notice{},users[0])", "notification", "Notice", true},
		{"notification send all", "notification.SendAll(ctx,Notice{},[]User{})", "notification", "Notice", false},
		{"notification queue all", "notification.QueueAll(ctx,Notice{},[]User{})", "notification", "Notice", true},
		{"notification builder", "notification.OnQueue(\"alerts\").Queue(ctx,Notice{},users[0])", "notification", "Notice", true},
		{"typed notifier", "notifier.Send(ctx,Notice{},users[0])", "notification", "Notice", false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			s := scanFiles(t, map[string]string{"main.go": fmt.Sprintf(`package main
import("context";"go.laravel.com/mail";"go.laravel.com/notification")
type User struct{};func(*User)MailAddress()mail.Address{return mail.Address{Email:"local@example.test"}}
type Receipt struct{};func(Receipt)Build()mail.Message{return mail.Message{Text:"hello"}}
type Notice struct{};func(Notice)Messages(*User)(notification.Messages,error){return notification.Messages{Mail:Receipt{}},nil}
func Send(ctx context.Context,mailer *mail.Mailer,notifier *notification.Notifier,users []*User)error{return %s}`, test.expression)})
			target := fixtureNode(t, s, "type::example.test/app."+test.target)
			if target.Type != test.kind {
				t.Fatalf("kind=%s", target.Type)
			}
			edge := "sends"
			if test.kind == "notification" {
				edge = "notifies"
			}
			fixtureEdge(t, s, "fn::example.test/app.Send", target.ID, edge)
			user := fixtureNode(t, s, "type::example.test/app.User")
			if user.Type == "notification" {
				t.Fatal("recipient was misclassified as notification")
			}
			sender := fixtureNode(t, s, "fn::example.test/app.Send")
			rows := dataList(t, sender, "deliveries")
			if len(rows) != 1 || rows[0]["queued"] != test.queued {
				t.Fatalf("delivery facts=%v", rows)
			}
		})
	}
}

func TestNativeDeliveryDoesNotInventMailFromRenderOrDomainMethods(t *testing.T) {
	s := scanFiles(t, map[string]string{"main.go": `package main
import("context";"go.laravel.com/mail";"go.laravel.com/notification")
type Receipt struct{};func(Receipt)Build()mail.Message{return mail.Message{Text:"hello"}}
type Domain struct{};func(Domain)Send(context.Context,any){};func(Domain)Queue(context.Context,any){}
func Preview(ctx context.Context){_,_=mail.Render(ctx,Receipt{})}
func Unrelated(ctx context.Context){Domain{}.Send(ctx,Receipt{});Domain{}.Queue(ctx,Receipt{});_ = notification.Send[*int]}
func Unknown(ctx context.Context,n notification.Notification[*int]){_ = notification.Send(ctx,n,new(int))}`})
	for _, name := range []string{"Preview", "Unrelated"} {
		if len(dataList(t, fixtureNode(t, s, "fn::example.test/app."+name), "deliveries")) != 0 {
			t.Fatalf("%s invented delivery", name)
		}
	}
	if !hasDiagnostic(s, "unresolved-dispatch") {
		t.Fatal("opaque message falsely resolved")
	}
}

func TestNativeDeliveryRealCompiledFixtureGraph(t *testing.T) {
	s, err := scanner.Scan(context.Background(), "../fixtures/laravel", scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	fixtureEdge(t, s, "fn::app/delivery.SendMail", "type::app/delivery.Receipt", "sends")
	fixtureEdge(t, s, "fn::app/delivery.SendNotifications", "type::app/delivery.Notice", "notifies")
	for name, want := range map[string]int{"SendMail": 4, "SendNotifications": 6} {
		rows := dataList(t, fixtureNode(t, s, "fn::app/delivery."+name), "deliveries")
		if len(rows) != want {
			t.Fatalf("%s operations=%d want %d", name, len(rows), want)
		}
	}
	if fixtureNode(t, s, "type::app/delivery.User").Type == "notification" {
		t.Fatal("recipient became a notification")
	}
	for _, id := range []string{"view::mail.receipt", "view::text::mail.receipt"} {
		fixtureEdge(t, s, "fn::app/delivery.TemplateReceipt.Build", id, "renders")
		if fixtureNode(t, s, id).Data["exists"] != true {
			t.Fatalf("compiled template %s missing", id)
		}
	}
}
