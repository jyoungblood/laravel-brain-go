// Package delivery exercises Laravel's typed mail and notification APIs.
package delivery

import (
	"context"

	"go.laravel.com/mail"
	"go.laravel.com/notification"
)

type User struct{ Email string }

func (u *User) MailAddress() mail.Address { return mail.Address{Email: u.Email} }

type Receipt struct{}

func (Receipt) Build() mail.Message {
	return mail.Message{To: []mail.Address{{Email: "local@example.test"}}, Subject: "Receipt", Text: "Payment received."}
}

type TemplateReceipt struct{}

func (TemplateReceipt) Build() mail.Message {
	return mail.Message{To: []mail.Address{{Email: "local@example.test"}}, Subject: "Receipt", View: "mail.receipt", TextView: "mail.receipt"}
}

type Notice struct{}

func (Notice) Messages(*User) (notification.Messages, error) {
	return notification.Messages{Mail: mail.Message{Subject: "Notice", Text: "An update is available."}}, nil
}

func SendMail(ctx context.Context, mailer *mail.Mailer) error {
	if err := mail.Send(ctx, Receipt{}); err != nil {
		return err
	}
	if err := mail.Queue(ctx, Receipt{}); err != nil {
		return err
	}
	if err := mailer.Send(ctx, Receipt{}); err != nil {
		return err
	}
	return mail.Use("log").Queue(ctx, Receipt{})
}

func SendNotifications(ctx context.Context, notifier *notification.Notifier, users []User) error {
	if len(users) == 0 {
		return nil
	}
	if err := notification.Send(ctx, Notice{}, &users[0]); err != nil {
		return err
	}
	if err := notification.Queue(ctx, Notice{}, &users[0]); err != nil {
		return err
	}
	if err := notification.SendAll(ctx, Notice{}, users); err != nil {
		return err
	}
	if err := notification.QueueAll(ctx, Notice{}, users); err != nil {
		return err
	}
	if err := notifier.Send(ctx, Notice{}, &users[0]); err != nil {
		return err
	}
	return notification.OnQueue("alerts").Queue(ctx, Notice{}, &users[0])
}
