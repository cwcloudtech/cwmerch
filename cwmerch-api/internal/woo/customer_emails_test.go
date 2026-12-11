package woo

import (
	"context"
	"testing"
)

func TestCustomerEmailsMuted(t *testing.T) {
	ctx := context.Background()
	if CustomerEmailsMuted(ctx) {
		t.Fatal("muted by default")
	}
	if !CustomerEmailsMuted(context.WithoutCancel(WithoutCustomerEmails(ctx))) {
		t.Fatal("the mark must survive WithoutCancel (emails are sent detached)")
	}
}
