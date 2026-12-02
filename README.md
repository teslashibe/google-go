# google-go

Multi-account Google client (Gmail + Calendar + Drive + Docs + Contacts) for Go, with MCP tool exposure via [`mcptool`](https://github.com/teslashibe/mcptool).

Manage N Google accounts (personal, work, side-project, …) from a single `*Manager` instance. Every MCP tool takes an `account` parameter (alias or email) so agents can operate across all your inboxes and calendars seamlessly.

## Features

- **Multi-account** — single Manager, unlimited accounts via aliases
- **Gmail API v1** — search, read, send, reply, forward, draft, labels, archive, trash
- **Calendar API v3** — list events, create, update, delete, free/busy, RSVP
- **Drive API v3** — list/search files, read/export, create, update, delete
- **Drive comments** — add and list document-level comments on Drive files and Google Docs
- **Docs API v1** — structured, revision-safe text replacement without wholesale document conversion
- **People API v1 (Google Contacts)** — search, read, add or fill in a contact by name and email, labels, "other contacts"
- **Unified views** — cross-account inbox search and merged calendar agenda
- **OAuth2 auto-refresh** — handles token lifecycle transparently
- **MCP tools** — `mcp/` subpackage implements `mcptool.Provider` (zero-drift schemas)

## Install

Use Go 1.25.13 or newer on a currently supported patched release.

```sh
go get github.com/teslashibe/google-go
```

## Quick Start

```go
mgr, err := google.NewManager(google.DefaultConfigPath())
if err != nil {
    log.Fatal(err)
}

// Authenticate a new account (opens browser for OAuth consent)
account, err := mgr.Authenticate(ctx, "work", "you@company.com")
if err != nil {
    log.Fatal(err)
}
log.Printf("authenticated %s", account.Email)

// Search across one account
results, err := mgr.SearchEmail(ctx, "work", "in:inbox is:unread", 20, "")
if err != nil {
	log.Fatal(err)
}

// Unified agenda across all accounts
events, err := mgr.UnifiedAgenda(ctx, timeMin, timeMax, 100)
if err != nil {
	log.Fatal(err)
}
```

## MCP Usage

```go
import (
    "github.com/teslashibe/mcptool"
    google "github.com/teslashibe/google-go"
    googlemcp "github.com/teslashibe/google-go/mcp"
)

mgr, _ := google.NewManager(google.DefaultConfigPath())
for _, tool := range (googlemcp.Provider{}).Tools() {
    // register with your MCP server, passing mgr as the client
}
```

## Tool Naming

All tools are prefixed by service:

- `google_gmail_*` — email operations (search, send, labels, etc.)
- `google_calendar_*` — calendar operations (events, free/busy, RSVP, etc.)
- `google_drive_*` — drive file operations (list/read/create/update/delete)
- `google_docs_*` — structured Docs edits and comment-based change proposals
- `google_contacts_*` and `google_other_contacts_list` — Google Contacts

Calendar event fields beyond the event payload:

- `google_calendar_create_event` and `google_calendar_update_event` take
  `transparency` (`opaque` for busy, `transparent` for free), `visibility`
  (`default`, `public`, `private`) and `private_properties` (a string map set
  as the event's private extended properties). These win over the same fields
  in `event`; `private_properties` merges with any in `event`.
- A `reminders` payload with `useDefault: false` is sent as such, so the
  calendar's default reminders stay off.
- `google_calendar_events` takes `private_property` filters, each `key=value`
  as Google's `privateExtendedProperty` (an event must match all), and returns
  each event's private properties in `extendedProperties.private`.

A host program that holds and renews its own OAuth tokens builds a Manager
with `google.NewManagerFromTokenSources`, one `oauth2.TokenSource` per account,
with no config directory and nothing written to disk.

`google_docs_propose_change_comment` records a proposed replacement as a
document-level comment. It is intentionally not described as a native Google
Docs suggestion: suggestion-mode writes require Google Developer Preview
access and are not available through the stable client used by this module.

`google_docs_replace_text` directly edits a document through the Docs API.
Call `google_docs_get_metadata` first, then pass its `revision_id` as
`required_revision_id` when coordinating with other editors so the write fails
instead of applying against a stale document revision.

## Contacts

The Contacts tools work on one account's own Google Contacts through the People
API. Each takes `account`, as the Gmail tools do.

| Tool | Does |
|---|---|
| `google_contacts_search` | `account`, `query`, `limit` (1-30, default 10): contacts whose name, nickname, email, phone or organization starts with the query. Each answer is `{resource_name, name, emails, labels}`, labels being the account's own contact groups by name. |
| `google_contacts_get` | `account`, `resource_name` (`people/c…`, a contact's; never `people/me`): one contact. |
| `google_contacts_upsert` | `account`, `name`, `emails` (1-10 bare addresses), `label`: adds the person, or fills in the contact they already have. |
| `google_other_contacts_list` | `account`, `limit` (1-1000, default 100), `cursor`: the addresses Gmail saved on its own from mail the account sent or answered. |
| `google_gmail_headers` | `account`, `query`, `limit` (1-100, default 50), `cursor`: the messages a Gmail query matches by their From, To, Cc, Reply-To, Date and mailing-list headers only (Gmail's metadata format, no body or snippet), to find who an account writes to. |

`google_contacts_upsert` finds the contact holding any of the addresses, or,
when none does and `name` is a full name (two words or more), the one contact
with that name, if it holds no address yet or one at the same company's domain
(a namesake on a free-mail domain, or at another company, isn't taken for the
same person). Then:

- **No match**: a new contact with the name, the addresses and the label, under
  My Contacts (so it shows in Contacts and syncs to phones).
- **One match**: the contact gains only what it lacks, the missing addresses
  and the label. Its name is never changed, every address it holds is sent back
  as it was, and nothing is removed.
- **Several matches, or a namesake elsewhere**: nothing is written; the
  outcome is `ambiguous`, with the `candidates`.

It answers `{outcome: created|updated|unchanged|ambiguous, contact,
matched_by, added_emails, label_added, label_created, candidates}`. A label
the account doesn't have yet is made; Google's own groups (My Contacts,
Starred, …) can't be a label. A contact changed by someone else between the
read and the update is read again and updated once more. Google's contact
search is eventually consistent, so a contact made moments ago may not be
found yet: send all of a person's addresses in one upsert, and don't send the
same person again within minutes.

The Contacts calls need the `contacts` and `contacts.other.readonly` scopes
(`google.ContactsScopes()`), which the default scopes include. A Google refusal
for its rate limit (HTTP 429, or 403 `rateLimitExceeded`) is tried again after
1, 2, 4, 8 and 15 seconds (the People API counts its quota by the minute), or
Google's `Retry-After` up to 30 seconds, never past the call's deadline. The People client uses the account's own token source and
the context's `oauth2.HTTPClient`, as the other APIs do, and follows an
`option.WithEndpoint` the Manager was built with.

## Configuration

Credentials stored in `~/.google-mcp/`:

The Docs API and Contacts scopes are included in the default OAuth scopes.
Accounts authenticated before Docs or Contacts support was added may need to
be authenticated again to grant the new scopes.

```
~/.google-mcp/
├── config.json               # Account aliases and settings
├── oauth-keys.json           # Google OAuth app credentials (Desktop type)
└── accounts/
    ├── work/
    │   └── token.json        # OAuth2 refresh token
    └── personal/
        └── token.json
```

## License

MIT
