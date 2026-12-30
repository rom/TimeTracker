package domain

import (
	"testing"
	"time"
)

// What a fee has to be before it is stored.
func TestAFeeIsCheckedBeforeItIsStored(t *testing.T) {
	valid := Fee{
		CustomerID: 1, ChargedOn: "2026-03-01",
		Description: "Retainer", AmountMinor: 50000, Currency: "SEK",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("a well-formed fee was refused: %v", err)
	}

	for _, c := range []struct {
		name string
		fee  Fee
	}{
		{"no scope", Fee{ChargedOn: "2026-03-01", AmountMinor: 1, Currency: "SEK"}},
		{"both scopes", Fee{
			CustomerID: 1, ProjectID: 2, ChargedOn: "2026-03-01",
			AmountMinor: 1, Currency: "SEK",
		}},
		{"no day", Fee{CustomerID: 1, AmountMinor: 1, Currency: "SEK"}},
		{"a day that is not one", Fee{
			CustomerID: 1, ChargedOn: "March", AmountMinor: 1, Currency: "SEK",
		}},
		// Zero is a mistake or a note, and a note belongs in the description
		// of something that is actually charged.
		{"nothing charged", Fee{CustomerID: 1, ChargedOn: "2026-03-01", Currency: "SEK"}},
		{"no currency", Fee{CustomerID: 1, ChargedOn: "2026-03-01", AmountMinor: 1}},
		{"a description nobody will read", Fee{
			CustomerID: 1, ChargedOn: "2026-03-01", AmountMinor: 1, Currency: "SEK",
			Description: string(make([]byte, 201)),
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := c.fee.Validate(); err == nil {
				t.Error("accepted")
			}
		})
	}

	// A credit is a fee the other way round and is allowed on purpose:
	// refusing one would mean the only way to correct an over-charge is to
	// delete the record of it.
	credit := valid
	credit.AmountMinor = -50000
	if err := credit.Validate(); err != nil {
		t.Errorf("a credit was refused: %v", err)
	}
}

func TestAFeeSaysWhereItIsChargedAndWhetherItWentOut(t *testing.T) {
	customers := Fee{CustomerID: 1, CustomerName: "Acme"}
	if got := customers.Scope(); got != "Acme" {
		t.Errorf("a customer's fee is charged to %q, want Acme", got)
	}

	// A project's fee names the project: the customer is the heading it sits
	// under, and repeating it places nothing.
	projects := Fee{ProjectID: 2, CustomerName: "Acme", ProjectName: "Migration"}
	if got := projects.Scope(); got != "Migration" {
		t.Errorf("a project's fee is charged to %q, want Migration", got)
	}

	if customers.Billed() {
		t.Error("a fee with no run on it reads as billed")
	}
	customers.BillingRunID = 7
	if !customers.Billed() {
		t.Error("a fee on run 7 does not read as billed")
	}
	_ = time.Now
}
