# google-go

Use several Google Workspace accounts from one Go client, a local MCP server or the OpenCode plugin

[![CI](https://github.com/teslashibe/google-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/teslashibe/google-go/actions/workflows/ci.yml)
[![Go reference](https://pkg.go.dev/badge/github.com/teslashibe/google-go.svg)](https://pkg.go.dev/github.com/teslashibe/google-go)
[![MIT license](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Choose an account by alias or email address. You can search mail and Drive
across accounts, see a combined agenda, or limit a request to one account.
The Go client and the [197 MCP tools](docs/tools.md) share the same account store.
In OpenCode, 74 reads follow your existing policy. The other 123 tools ask
for confirmation unless your policy already blocks them.

| Service | What you can do |
| --- | --- |
| [Gmail](docs/tools.md#accounts-and-gmail) | Search conversations, download attachments, review drafts, reply to everyone and manage filters |
| [Calendar](docs/tools.md#calendar) | Check availability, manage calendars and recurring events, RSVP and request Meet links |
| [Drive](docs/tools.md#drive) | Share and move files, transfer binary content, track changes, check revisions and read activity |
| [Docs](docs/tools.md#docs) | Edit structured content, suggest changes, reply to comments and accept or reject suggestions |
| [Sheets](docs/tools.md#sheets) | Manage tabs, write and format cells, add charts, build pivot tables and comment on cells |
| [Contacts](docs/tools.md#contacts) | Manage contacts and groups or search the Workspace directory |
| [Slides](docs/tools.md#slides) | Create and edit presentations, comment on slides and export PDF or PowerPoint files |
| [Tasks](docs/tools.md#tasks) | Organize task lists, set due dates and complete tasks |
| [Meet](docs/tools.md#meet) | Create meeting spaces and find participants, recordings and transcript entries |
| [Chat](docs/tools.md#chat) | Find spaces, read threads, post replies and react to messages |
| [Forms](docs/tools.md#forms) | Create unpublished forms, edit questions, publish and read responses |

**Upgrading from v0.9.0:** `google_drive_delete` now moves files to trash.
For irreversible deletion, pass `permanent: true`. The Go method
`DeleteDriveFile` still deletes permanently. Public links require an explicit
`type: "anyone"` in `google_drive_share`.

## Get started

Use Go **1.26.12 or later**. The commands below target the `main` branch.
For a tagged version, see the [release notes](https://github.com/teslashibe/google-go/releases).

1. In [Google Cloud](https://console.cloud.google.com/apis/library), enable the
   APIs you plan to use. Contacts and directory search use the People API.
   Drive Activity, Slides, Forms and the other services each have their own API.
2. Configure the OAuth consent screen. If the app is in testing, add your
   Google account as a test user.
3. Create a [Desktop app OAuth client](https://console.cloud.google.com/auth/clients).
   Download its JSON file and save it as `~/.google-mcp/oauth-keys.json`.
   Keep the directory private (`0700`) and the file readable only by you (`0600`).

The desktop flow requests the [default scopes](docs/agent-setup-integration.md)
for Gmail, Calendar, Drive, Docs, Sheets and People. Add
[optional services](docs/agent-setup-integration.md#optional-services) at sign-in.
If your application already manages OAuth, use `NewManagerFromTokenSources`
and skip the local setup.

### OpenCode

Install the adapter and keep the checkout in a stable location:

```sh
git clone https://github.com/teslashibe/google-go.git
cd google-go
GOBIN="$HOME/go/bin" go install ./cmd/google-go-codex-mcp
```

Add the absolute path to `opencode/` to the `plugins` array in
`~/.config/opencode/opencode.json`. Keep any existing entries.

```json
{
  "$schema": "https://opencode.ai/config.json",
  "plugins": ["/absolute/path/to/google-go/opencode"]
}
```

OpenCode V2 reloads the configuration when you save it. Run `opencode plugin list`
and `opencode mcp list` to verify that `google-go` is connected. Then try:

> Authenticate my Google account me@example.com as work, then list its Gmail labels

Choose the matching account in the browser. The [plugin](opencode/) asks
before signing in, writing data or calling an unfamiliar tool. Reads follow
your existing policy. See [shared mode](docs/agent-setup-integration.md#shared-mode)
if you already run a local Google-go service.

### Other MCP clients

Use the same binary as a local stdio server. Replace the example path with
the full path to the executable. Your client controls approvals.

```json
{
  "mcpServers": {
    "google-go": {
      "command": "/absolute/path/to/go/bin/google-go-codex-mcp"
    }
  }
}
```

Call `google_gmail_authenticate` with `account` and `email` for each new
account. `google_gmail_list_accounts` reports locally configured credentials.
To check that Google still accepts them, call `google_accounts_health` with
the account alias. It returns the live grant's scopes and remaining lifetime.

### Go

From your application's Go module, run:

```sh
go get github.com/teslashibe/google-go@main
```

Once you've signed in as `work`, this program counts unread messages on the
first page of your inbox. For a Go-only setup, call `mgr.Authenticate(ctx,
"work", "me@example.com")` once before the search.

```go
package main

import (
    "context"
    "fmt"
    "log"

    google "github.com/teslashibe/google-go"
)

func main() {
    ctx := context.Background()
    mgr, err := google.NewManager(google.DefaultConfigPath())
    if err != nil {
        log.Fatal(err)
    }
    page, err := mgr.SearchEmail(ctx, "work", "in:inbox is:unread", 20, "")
    if err != nil {
        log.Fatal(err)
    }
    fmt.Printf("Unread messages on this page: %d\n", len(page.Items))
}
```

## Review a Google Doc

Google's [comments and suggestions API](https://developers.google.com/workspace/docs/api/how-tos/suggestions)
is generally available. You can use it with ordinary file permissions and a
supported OAuth scope. Developer Preview enrollment is unnecessary.

| Tool | Effect |
| --- | --- |
| `google_docs_list_threads` | Reads comments, quoted text, suggestions and replies |
| `google_docs_comment_create` | Anchors a comment to one exact quote and checks the revision before posting |
| `google_docs_suggest_text` | Proposes every matching replacement for an editor to accept or reject |
| `google_docs_suggest_unique` | Proposes a change only if a passage appears exactly once |
| `google_docs_suggest_range` | Proposes a change at a specific range in a known revision |
| `google_docs_reply` | Replies to a comment or suggestion |
| `google_docs_resolve_comment` | Resolves a comment thread |
| `google_docs_accept_suggestion` / `google_docs_reject_suggestion` | Reviews a specific suggestion |
| `google_docs_replace_text` | Changes every match immediately |

Use `tab_ids` to limit replacements to particular tabs. To guard against
concurrent edits, pass the `revision_id` from `google_docs_get_metadata`
as `required_revision_id`. See the [review examples and permission limits](docs/tools.md#docs).

## Sheets

Use `google_sheets_create` to start a spreadsheet. For an existing one,
pass `account` and `spreadsheet_id` (an ID or spreadsheet URL).

| Tool | Inputs and result |
| --- | --- |
| `google_sheets_tabs` | Returns the spreadsheet title, URL and tabs |
| `google_sheets_add_tab` | Takes `title` and optional `index`, `rows`, `columns`. Returns the new tab |
| `google_sheets_rename_tab` | Takes `title` and either `tab` or `tab_id`. Returns the renamed tab |
| `google_sheets_read` | Takes an A1 `range` and returns rows with a truncation flag |
| `google_sheets_append` | Takes `range` and `rows`. Returns the table and written ranges |
| `google_sheets_update` | Takes `range` and `rows`. Writes from the top-left cell and returns the written range |

Tab results include `id`, `title`, `index`, `type`, `rows`, `columns` and
`hidden`. See the [Sheets reference](docs/tools.md#sheets) for limits and formula handling.

## Contributing

[Development and tests](CONTRIBUTING.md) · [Support](SUPPORT.md) ·
[Report a security issue privately](SECURITY.md) · [MIT license](LICENSE)
