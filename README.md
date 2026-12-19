# Kelvin Desk

A small offline review queue for an appliance service team. It flags urgent messages, groups repeat lookups and drafts a narrow set of service updates. No email is sent and no ticket is changed.

[Monday pilot note](CLIENT.md) · [Decisions for all 24 messages](RESULTS.md)

## Try it

Use Go 1.22 or newer from the repository root. The standard library is the only dependency.

```sh
go run . > review.html
```

Open **review.html** locally. Select **Immediate** for the safety case, **Repeat lookups** to see why the related requests did not get a draft, then **Drafts** for a parts update. The five demo messages are invented. All cards remain readable without JavaScript.

## Run the private batch

Keep the supplied JSON outside this repository. Replace the path below if necessary. The HTML includes visit windows and belongs in private storage.

```sh
go run . "$HOME/Downloads/client-inbox.json" > review.html
go run . -summary "$HOME/Downloads/client-inbox.json" > decisions.md
diff -u RESULTS.md decisions.md
```

A matching run produces no diff. The summary exposes only validated message IDs, grouping and policy labels. The 24 messages yield 21 cards. Seven drafts cover eight messages. Two alerts require immediate handling and the other twelve cards need manual checks.

## Where the boundary sits

- **Read** the export and inbox once. Reject duplicate keys, missing timestamps and invalid identifiers. The export timestamp supplies the local time offset.
- **Route exceptions first.** A hazard, sensitive document, cancellation or unfamiliar request suppresses routine drafts for every recognized ticket it mentions, regardless of input order. A partial or ambiguous reference never selects a booking.
- **Group lookups, not people.** A shared ticket saves a lookup. It proves nothing about sender identity. The first message by time identifies the card. Review every original before using a draft.
- **Draft only from bounded facts.** A future visit needs a valid date and interval. A pending part gets no ETA. The snapshot must predate or match every grouped message and be at most 12 hours old at the last message. This pilot threshold makes historical replay reproducible. It does not establish freshness when someone opens the report.
- **Render locally.** No model, third-party scripts, telemetry, mail credentials or network requests. The browser filters a static report. It does not persist decisions, notify a duty lead or inspect attachments.

The narrow vocabulary covers some English and Hinglish requests. It can miss risks or misread negation. Keep the original inbox monitored. For example, an unfamiliar hazard may fall back to ordinary review. The next change would be a read-only booking refresh at review time.

## Verify

```sh
go test ./...
go vet ./...
```

Tests cover linked exceptions, reordered messages, ambiguous IDs, invalid slots, local midnight, stale snapshots and disclosure boundaries. The rules live in [policy.go](policy.go), grouping and output in [main.go](main.go), and the standalone browser view in [desk.tmpl](desk.tmpl).

Built with OpenAI Codex for a coding exercise. The original input is intentionally excluded.
