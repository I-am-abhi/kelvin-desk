// Kelvin Desk turns one inbox snapshot into an offline review queue.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed desk.tmpl
var views embed.FS

type Message struct {
	ID            string
	Received      time.Time
	Subject, Body string
}

type Ticket struct {
	Ticket, Status, Slot string
	VisitDate            string `json:"visit_date"`
}

type Batch struct {
	Inbox  []Message
	Export struct {
		At      time.Time `json:"exported_at"`
		Tickets []Ticket
	} `json:"open_tickets_export"`
}

type Card struct {
	IDs                                    []string
	Category, Owner, Reason, Action, Draft string
	Priority                               int
}

type Report struct {
	Cards                               []Card
	Total, Immediate, Drafts, Followups int
	AsOf                                string
}

var (
	messageID = regexp.MustCompile(`^m[0-9]{2,6}$`)
	ticketKey = regexp.MustCompile(`^SR-[0-9]{5}$`)
	// Find candidate references before validating them, so a partial ID
	// or a second, malformed reference can never become a confident match.
	reference = regexp.MustCompile(`(?i)\bsr[ \t-]*[a-z0-9_]+(?:-[a-z0-9_]+)*\b`)
)

func findTicket(text string) (string, bool) {
	key := ""
	matches := reference.FindAllString(text, -1)
	for _, match := range matches {
		digits := strings.TrimSpace(strings.TrimPrefix(match[2:], "-"))
		next := "SR-" + digits
		if !ticketKey.MatchString(next) || (key != "" && next != key) {
			return "", true
		}
		key = next
	}
	return key, len(matches) > 0
}

func build(b Batch) (Report, error) {
	r := Report{Total: len(b.Inbox), AsOf: b.Export.At.Format("02 Jan 2006 · 15:04 -07:00")}
	if b.Export.At.IsZero() || r.Total == 0 {
		return r, fmt.Errorf("missing export time or empty inbox")
	}
	tickets := make(map[string]Ticket)
	for i, t := range b.Export.Tickets {
		if !ticketKey.MatchString(t.Ticket) {
			return r, fmt.Errorf("invalid ticket key at row %d", i+1)
		}
		if _, ok := tickets[t.Ticket]; ok {
			return r, fmt.Errorf("duplicate ticket at row %d", i+1)
		}
		tickets[t.Ticket] = t
	}

	seen := make(map[string]bool)
	byTicket := make(map[string][]Message)
	blocked := make(map[string]bool)
	for i, m := range b.Inbox {
		if !messageID.MatchString(m.ID) || seen[m.ID] || m.Received.IsZero() {
			return r, fmt.Errorf("missing timestamp, invalid or duplicate message ID at row %d", i+1)
		}
		seen[m.ID] = true
		key, mentioned := findTicket(m.Subject + "\n" + m.Body)
		t, known := tickets[key]
		// Only routine lookups on a single known ticket may share a card.
		// No sender information is provided, so never merge identities.
		if c, hold := exception(m, mentioned, known); hold {
			// A safety report, cancellation or unknown request invalidates
			// routine drafts for the same ticket, even if it arrives later.
			for _, ref := range reference.FindAllString(m.Subject+"\n"+m.Body, -1) {
				if id, _ := findTicket(ref); id != "" {
					blocked[id] = true
				}
			}
			c.IDs = []string{m.ID}
			r.Cards = append(r.Cards, c)
			continue
		}
		byTicket[t.Ticket] = append(byTicket[t.Ticket], m)
	}
	for key, group := range byTicket {
		sort.Slice(group, func(i, j int) bool {
			if group[i].Received.Equal(group[j].Received) {
				return group[i].ID < group[j].ID
			}
			return group[i].Received.Before(group[j].Received)
		})
		c := lookup(tickets[key], group, b.Export.At)
		if blocked[key] {
			c = route(1, "Linked exception", "Service manager", "This ticket also appears in a non-routine request.", "Resolve the linked exception before using a status update.")
		}
		for _, m := range group {
			c.IDs = append(c.IDs, m.ID)
		}
		r.Cards = append(r.Cards, c)
		r.Followups += len(group) - 1
	}
	sort.Slice(r.Cards, func(i, j int) bool {
		a, b := r.Cards[i], r.Cards[j]
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		return a.IDs[0] < b.IDs[0]
	})
	for _, c := range r.Cards {
		if c.Priority == 0 {
			r.Immediate++
		}
		if c.Draft != "" {
			r.Drafts++
		}
	}
	return r, nil
}

// The public report contains only validated message IDs and policy labels.
// Never pass raw messages, booking times or reply text to this formatter.
func summary(out io.Writer, r Report) error {
	var rows []string
	for _, c := range r.Cards {
		mode := "Manual"
		if c.Priority == 0 {
			mode = "Immediate"
		} else if c.Draft != "" {
			mode = "Draft for review"
		}
		for _, id := range c.IDs {
			rows = append(rows, fmt.Sprintf("| %s | %s | %s | %s | %s |", id, c.IDs[0], mode, c.Category, c.Owner))
		}
	}
	sort.Strings(rows)
	_, err := fmt.Fprintf(out, `# Review decisions

%d messages produced %d cards, including %d immediate alerts and %d drafts for review. Nothing was sent.

The first message on each card is its key. Repeated keys mean a shared lookup, with a separate sender check for every message. The private report includes the recommended next action and draft text.

| Message | Card key | Decision | Reason | Owner |
| --- | --- | --- | --- | --- |
%s
`, r.Total, len(r.Cards), r.Immediate, r.Drafts, strings.Join(rows, "\n"))
	return err
}

func render(out io.Writer, r Report) error {
	t, err := template.ParseFS(views, "desk.tmpl")
	if err != nil {
		return err
	}
	return t.Execute(out, r)
}

func run(args []string) error {
	flags := flag.NewFlagSet("kelvin-desk", flag.ContinueOnError)
	short := flags.Bool("summary", false, "print a redacted Markdown decision table")
	if err := flags.Parse(args); err != nil {
		return err
	}
	args = flags.Args()
	if len(args) > 1 {
		return fmt.Errorf("usage: go run . [-summary] [path/to/client-inbox.json]")
	}
	path := "demo.json"
	if len(args) == 1 {
		path = args[0]
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read batch: %w", err)
	}
	var b Batch
	if err = json.Unmarshal(raw, &b); err != nil {
		return fmt.Errorf("invalid inbox JSON or timestamp")
	}
	r, err := build(b)
	if err != nil {
		return err
	}
	if *short {
		return summary(os.Stdout, r)
	}
	return render(os.Stdout, r)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
