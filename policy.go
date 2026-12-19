package main

import (
	"regexp"
	"strings"
	"time"
)

func has(s string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(s, term) {
			return true
		}
	}
	return false
}

func route(rank int, category, owner, reason, action string) Card {
	return Card{Priority: rank, Category: category, Owner: owner, Reason: reason, Action: action}
}

var (
	identityNumber = regexp.MustCompile(`\b[0-9]{4}[ -]?[0-9]{4}[ -]?[0-9]{4}\b`)
	contactNumber  = regexp.MustCompile(`\b[0-9]{5}[ -]?[0-9]{5}\b`)
	// Reject unknown words in a would-be status request. A short allowlist
	// costs recall, but prevents drafting over many unrecognized intentions.
	statusIntent = regexp.MustCompile(`\b(status|update|when|where|kab|confirm|confirmed|scheduled|tomorrow|date|following up|third mail)\b`)
	routine      = regexp.MustCompile(`^[- .,?!:\n\t]*((a|again|any|bhaiya|take|booked|call|called|can|come|confirm|confirmed|could|date|day|disappointed|earlier|for|follow|following|fridge|from|hai|happen|he|hi|i|is|it|ka|kab|kal|leave|mail|me|mera|my|need|nobody|not|now|of|off|on|or|please|re|repair|request|scheduled|service|share|status|still|technician|tell|thanks|the|third|this|ticket|to|tomorrow|took|up|update|very|visit|wait|was|what|when|where|will|work|you|ho|hoga|aayega|kar|rahe|hain|se|batao|ac|today|between|and|has|[0-9]{1,2})\b[- .,?!:\n\t]*)+$`)
)

func exception(m Message, mentioned, known bool) (Card, bool) {
	s := strings.ToLower(m.Subject + "\n" + m.Body)
	switch {
	case has(s, "burn", "sparks", "sparking", "smoke", "electric shock", "fire", "gas leak", "safe to use"):
		return route(0, "Safety", "Safety lead", "Possible appliance hazard.", "Page the duty lead now. Use the approved safety procedure. Do not suggest a repair."), true
	case has(s, "aadhaar", "aadhar", "passport", "identity document") || identityNumber.MatchString(s):
		return route(0, "Restricted", "Privacy desk", "Possible identity document or number.", "Restrict access to the original. Follow the secure document process. Do not forward attachments."), true
	case has(s, "cash", "rude", "behaviour", "bribe"):
		return route(1, "Conduct", "Service manager", "Staff conduct or disputed charge.", "Preserve the report and investigate separately from ticket status. Verify the fee policy."), true
	case has(s, "consumer forum", "leaking", "complaint", "third visit"):
		return route(1, "Repeat repair", "Service manager", "Repeat failure or formal complaint.", "Review earlier repairs and arrange a callback. A closed record does not resolve the complaint."), true
	case has(s, "cancel"):
		return route(1, "Cancellation", "Dispatch", "Request would change a booking.", "Verify the requester and check the live job before making any change."), true
	case has(s, "refund", "money back"):
		return route(2, "Refund", "Payments", "Order and refund history unavailable.", "Check the returns ledger and payment provider before quoting an amount or date."), true
	case has(s, "invoice", "payment reminder"):
		return route(3, "Invoice", "Accounts payable", "Possible supplier correspondence.", "Verify vendor and invoice through the existing finance channel. Do not initiate payment."), true
	case has(s, "partnership", "show you how"):
		return route(3, "Sales pitch", "Office inbox", "Likely vendor outreach.", "Review outside the customer queue. Do not delete automatically."), true
	case has(s, "installation", "install "):
		return route(2, "Installation", "Bookings", "New installation enquiry.", "Check product eligibility and approved booking steps before replying."), true
	case !mentioned || !known:
		return route(2, "Verify reference", "Customer care", "No unique matching ticket.", "Check the original message. Request the complete reference if needed. Never guess a match."), true
	case !statusIntent.MatchString(s) || contactNumber.MatchString(s) || !routine.MatchString(reference.ReplaceAllString(s, " ")):
		return route(2, "Read manually", "Customer care", "Extra information or unfamiliar wording.", "Read the original privately and verify the request before replying."), true
	}
	return Card{}, false
}

func lookup(t Ticket, group []Message, at time.Time) Card {
	last := group[len(group)-1]
	age := last.Received.Sub(at)
	if group[0].Received.Before(at) || age > 12*time.Hour {
		return route(1, "Refresh data", "Dispatch", "Snapshot outside the pilot window.", "Refresh the record before using it. The pilot allows at most 12 hours at message receipt.")
	}
	switch t.Status {
	case "unassigned":
		return route(1, "Assign visit", "Dispatch", "No technician assigned.", "Find an available technician and confirm the slot before giving a date.")
	case "awaiting_part":
		return draft("Awaiting part", "The snapshot has no parts ETA.", "Your service request is waiting for a part. We don’t have a confirmed arrival date for it yet.")
	case "scheduled":
		return scheduled(t, group, at)
	default:
		return route(2, "Check status", "Customer care", "Closed or unsupported ticket state.", "Check the current record and contact the service owner.")
	}
}

func draft(category, reason, body string) Card {
	c := route(2, category, "Customer care", reason, "Verify sender and refresh the live ticket before using this draft. Check for earlier replies.")
	c.Draft = body
	return c
}

func scheduled(t Ticket, group []Message, at time.Time) Card {
	last := group[len(group)-1]
	day, err := time.Parse("2006-01-02", t.VisitDate)
	start, end, ok := strings.Cut(t.Slot, "-")
	a, e1 := time.Parse("15:04", start)
	b, e2 := time.Parse("15:04", end)
	if err != nil || !ok || e1 != nil || e2 != nil || !a.Before(b) {
		return route(1, "Check schedule", "Dispatch", "Incomplete or invalid booking window.", "Refresh the service record. Do not infer a slot.")
	}
	if t.VisitDate <= last.Received.In(at.Location()).Format("2006-01-02") {
		return route(1, "Check arrival", "Dispatch", "Visit is today or earlier. A booking is not a live ETA.", "Check with dispatch now. Review all linked messages together and confirm who is waiting.")
	}
	date := day.Format("2 Jan 2006")
	body := "Your service visit is listed for " + date + ", between " + start + " and " + end + " (local time). The technician’s exact arrival time is still unconfirmed."
	if has(strings.ToLower(last.Subject+" "+last.Body), "kab hoga", "kab aayega") {
		body = "Aapki service visit " + date + " ko " + start + " se " + end + " ke beech scheduled hai (local time). Exact arrival time abhi confirm nahi hai."
	}
	return draft("Visit window", "A future booking has a complete time window.", body)
}
