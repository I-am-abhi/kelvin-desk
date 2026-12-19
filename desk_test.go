package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixture(bodies ...string) Batch {
	var b Batch
	b.Export.At = time.Date(2026, 4, 6, 7, 0, 0, 0, time.FixedZone("IST", 19800))
	b.Export.Tickets = []Ticket{{Ticket: "SR-81234", Status: "scheduled", VisitDate: "2026-04-07", Slot: "10:00-12:00"}}
	for i, body := range bodies {
		b.Inbox = append(b.Inbox, Message{ID: "m10" + string(rune('1'+i)), Received: b.Export.At.Add(time.Duration(i+1) * time.Hour), Body: body})
	}
	return b
}

func review(t *testing.T, b Batch) Report {
	t.Helper()
	r, err := build(b)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExceptionsBlockEveryLinkedDraft(t *testing.T) {
	for _, tc := range []struct{ body, category string }{
		{"Smoke coming from SR-81234", "Safety"},
		{"Passport attached SR-81234", "Restricted"},
		{"Cancel SR-81234", "Cancellation"},
		{"SR-81234 or SR-81235 status?", "Verify reference"},
		{"SR-81234 refund?", "Refund"},
		{"SR-81234 reschedule please", "Read manually"},
	} {
		t.Run(tc.category, func(t *testing.T) {
			b := fixture("Status SR-81234", tc.body, "Any update sr 81234?")
			r := review(t, b)
			if r.Drafts != 0 || len(r.Cards) != 2 || r.Followups != 1 {
				t.Fatalf("unexpected grouping %+v", r)
			}
			categories := map[string]bool{}
			for _, c := range r.Cards {
				categories[c.Category] = true
			}
			if !categories[tc.category] || !categories["Linked exception"] {
				t.Fatalf("unsafe decision %+v", r)
			}
			b.Inbox[0], b.Inbox[2] = b.Inbox[2], b.Inbox[0]
			if !reflect.DeepEqual(r, review(t, b)) {
				t.Fatal("decision depends on input order")
			}
		})
	}
}

func TestOnlySingleKnownReferenceCanDraft(t *testing.T) {
	for _, s := range []string{"SR-8123", "SR-81234X", "SR-81234-23", "SR-812340", "SR-99999", "SR--81234", "SR-81234 SR-22", "SR-81234 00000 00000", "SR-81234 delete my data", ""} {
		if review(t, fixture("Status "+s)).Drafts != 0 {
			t.Errorf("draft for %q", s)
		}
	}
	b := fixture("When is SR-81234 scheduled?", "status sr 81234?", "sr81234 kab hoga")
	r := review(t, b)
	if len(r.Cards) != 1 || r.Drafts != 1 || len(r.Cards[0].IDs) != 3 || !strings.Contains(r.Cards[0].Draft, "7 Apr 2026 ko 10:00 se 12:00") {
		t.Fatalf("bad lookup %+v", r)
	}
}

func TestSnapshotAndWindowMustBeUsable(t *testing.T) {
	for name, change := range map[string]func(*Batch){
		"same day":      func(b *Batch) { b.Export.Tickets[0].VisitDate = "2026-04-06" },
		"bad date":      func(b *Batch) { b.Export.Tickets[0].VisitDate = "2026-04-31" },
		"bad time":      func(b *Batch) { b.Export.Tickets[0].Slot = "29:00-31:00" },
		"reversed":      func(b *Batch) { b.Export.Tickets[0].Slot = "16:00-10:00" },
		"closed":        func(b *Batch) { b.Export.Tickets[0].Status = "closed" },
		"unassigned":    func(b *Batch) { b.Export.Tickets[0].Status = "unassigned" },
		"old":           func(b *Batch) { b.Inbox[1].Received = b.Export.At.Add(13 * time.Hour) },
		"future export": func(b *Batch) { b.Inbox[0].Received = b.Export.At.Add(-time.Minute) },
		"local midnight": func(b *Batch) {
			b.Export.At = b.Export.At.Add(12 * time.Hour)
			b.Inbox[0].Received = b.Export.At.Add(time.Hour)
			b.Inbox[1].Received = b.Export.At.Add(6 * time.Hour).UTC()
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := fixture("Status SR-81234", "SR-81234 update?")
			change(&b)
			if review(t, b).Drafts != 0 {
				t.Fatal("unsafe draft")
			}
		})
	}
}

func TestRejectAmbiguousRows(t *testing.T) {
	b := fixture("Hi", "Hi")
	b.Inbox[1].ID = b.Inbox[0].ID
	if _, err := build(b); err == nil {
		t.Fatal("duplicate message accepted")
	}
	b = fixture("Hi")
	b.Export.Tickets = append(b.Export.Tickets, b.Export.Tickets[0])
	if _, err := build(b); err == nil {
		t.Fatal("duplicate ticket accepted")
	}
}

func TestOutputBoundary(t *testing.T) {
	b := fixture("Status SR-81234", "Passport <script>SECRET</script> 1111 2222 3333")
	b.Inbox[1].Subject = "PRIVATE SUBJECT"
	r := review(t, b)
	var html, table bytes.Buffer
	if err := render(&html, r); err != nil {
		t.Fatal(err)
	}
	if err := summary(&table, r); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"SECRET", "PRIVATE SUBJECT", "1111", "SR-81234"} {
		if strings.Contains(html.String()+table.String(), s) {
			t.Errorf("found private value %s", s)
		}
	}
	if strings.Contains(table.String(), "10:00") || !strings.Contains(html.String(), "10:00") || r.Immediate != 1 || r.Drafts != 1 {
		t.Fatal("unexpected redaction or routing")
	}
}
