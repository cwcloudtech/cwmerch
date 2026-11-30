package main

import (
	"testing"

	"cwmerch-api/internal/wooemail"
)

func TestInvoiceNotice(t *testing.T) {
	got := invoiceNotice(wooemail.InvoiceNotice{Number: "BC-2", OrderID: 6, To: "ada@x.test", Bcc: "admin@x.test", Sent: true,
		Mail: wooemail.InvoiceMail{PurchaseOrder: true, Replaces: "BC-1"}})
	if got != "[INVOICE] :envelope: purchase order BC-2 for order #6 emailed (cancels and replaces BC-1) to ada@x.test (bcc admin@x.test)" {
		t.Fatal(got)
	}
	got = invoiceNotice(wooemail.InvoiceNotice{Number: "F-1", OrderID: 3, To: "a@x.test", Mail: wooemail.InvoiceMail{Resend: true}})
	if got != "[INVOICE] :envelope: invoice F-1 for order #3 NOT emailed again to a@x.test" {
		t.Fatal(got)
	}
}
