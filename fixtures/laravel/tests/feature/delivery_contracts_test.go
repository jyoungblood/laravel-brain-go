package feature_test

import (
	"testing"

	"app/delivery"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/notification"
	"go.laravel.com/notificationtest"
)

func TestNativeDeliveryAPIContracts(t *testing.T) {
	app := newApp(t)
	emails := mailtest.New(app)
	if err := delivery.SendMail(app.Context(), mail.Use("log")); err != nil {
		t.Fatal(err)
	}
	emails.AssertSentTimes[delivery.Receipt](2)
	emails.AssertQueuedTimes[delivery.Receipt](2)
	notifications := notificationtest.New(app)
	user := delivery.User{Email: "recipient@example.test"}
	if err := delivery.SendNotifications(app.Context(), notification.OnQueue("alerts"), []delivery.User{user}); err != nil {
		t.Fatal(err)
	}
	notifications.AssertSentTimes[delivery.Notice](6)
	notifications.AssertSentTo[delivery.Notice](&user)
}

func TestNativeMailHTMLAndTextTemplateContracts(t *testing.T) {
	app := newApp(t)
	emails := mailtest.New(app)
	if err := mail.Send(app.Context(), delivery.TemplateReceipt{}); err != nil {
		t.Fatal(err)
	}
	sent := emails.Sent[delivery.TemplateReceipt]()
	if len(sent) != 1 || sent[0].HTML != "<b>Payment received.</b>\n" || sent[0].Text != "Payment received (plain text)." {
		t.Fatalf("rendered templates: %+v", sent)
	}
}
