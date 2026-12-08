# Add and rename Google Sheets tabs in google-go

Scopes two new Sheets tools, add a tab and rename a tab, as Manager methods and MCP tools, 2026-12-07, settings confirmed under the standing rule, not filed

## Summary and proposed settings

Two tab tools for google-go, so agents add and rename tabs in an existing spreadsheet

google-go gets `google_sheets_add_tab` and `google_sheets_rename_tab`, backed by `Manager.AddSheetTab` and `Manager.RenameSheetTab`, so an agent can make a new tab in an existing spreadsheet and name it without a direct API call. When it's done, the local Codex and Claude Google MCP on Brendan's Mac serves both tools after its hourly updater picks up main.

| Setting | Proposed | Reason |
|---|---|---|
| Root name | `google-go-sheets-tabs-20261207` | Slug plus launch day |
| Owner | `teslashibe` | Brendan's GitHub login |
| Runner | camp (`capybara-0`) | The org's runner pod |
| Board | `engineering` | Engineering work |
| Harness | `claude` | No other harness is needed |
| Profile | `brendan@evaeverywhere.ai` | Re-checked at launch, 2026-12-08 00:40 UTC: brendan@evaeverywhere.ai 1 job, week 10%; brendan-smore 2 jobs, week 72%; agent-1@trifetch.ai 2 jobs, week 85%; trifetch login ended; both cate seats rate limited at 00:13 UTC. The draft's pick, agent-1@trifetch.ai, picked up a second job |
| Fallback | `brendan-smore` | Next in the same order: 2 jobs, lower weekly use than agent-1@trifetch.ai |
| Model | `claude-opus-5-5` | Bounded change in one repo |
| Effort | medium | One repo, one PR, clear acceptance |
| Ultracode | off | Same reason |
| Allowed tools | `Read,Glob,Grep,Edit,Write,Bash,Agent,Task,Skill,TaskOutput` | `allowed_tools` from the org config |
| MCP servers | None | Every check is a Go test against a fake Sheets server |
| Repos and workspace | `teslashibe/google-go`, `/data/workspaces/google-go-sheets-tabs-20261207` | One repo |
| Delivery stage | Merged through the release helper (`deliver.mjs check --merge`), which covers `google-go` with its Go lane | google-go is a library: merged on main is live for its users |
| Host-level steps | One, after merge, by Brendan's supervising session: run the Mac's updater (`launchctl kickstart -k gui/$UID/com.local.google-go-codex.update`) and confirm the local MCP lists both tools | The local MCP is built on the Mac from main by `~/.local/share/google-go-codex/update.py` |

Settings confirmed by Brendan (standing ship-unattended rule, 2026-11-04) on 2026-12-07

## Why

- On 2026-12-07 Brendan asked for a new "General Workouts" tab in his training spreadsheet. google-go had no tool to add a tab, so the first attempt made a separate spreadsheet with `google_drive_create`, which he didn't want. The tab was then made with a direct `spreadsheets.batchUpdate` call outside google-go.
- The Sheets tools on main (#45, `f2ceab6`) cover listing tabs, reading, appending and writing. Nothing creates or renames a tab, so any agent asked to "add a sheet" either makes the wrong file or calls the API by hand.

## What exists

| Piece | Where | State |
|---|---|---|
| Sheets Manager methods | `sheets.go`: `ListSheetTabs`, `ReadSheetRange`, `AppendSheetRows`, `UpdateSheetRange`, helpers `cleanSpreadsheetID`, `sheetsFor`, `withBackoff` | On main at `f2ceab6` |
| Sheets MCP tools | `mcp/sheets.go`: `google_sheets_tabs`, `_read`, `_append`, `_update` in `sheetsTools`, appended to `unifiedTools` | On main |
| Tests | `sheets_test.go` (fake Sheets server), `mcp/sheets_test.go` (tool name to method map, invoke checks) | On main |
| Docs | `README.md` Sheets table (lines 155 to 191) | On main |
| Scope | `spreadsheets`, already in the default consent | No new consent needed |
| Release helper | `google-go` lane in `k8s-control/manifests/capybara-runner/delivery/config.json`: gofmt, vet, build, `go test -race`, govulncheck | Live |
| Local MCP | `~/.local/share/google-go-codex/update.py` (launchd, hourly) builds main into `releases/<sha>`, checks `tools/list`, flips `current`; served at `127.0.0.1:18764` | At `f2ceab6`, 47 tools |

## Goal

Both tools merged, tested, documented and served by the Mac's local MCP

An agent can call `google_sheets_add_tab` to make a tab in an existing spreadsheet and `google_sheets_rename_tab` to rename one, both answering the tab as `google_sheets_tabs` describes it. Done when the PR is merged through the release helper, `go test ./...` passes, the README lists both tools, and the Mac's local MCP lists 49 tools including both.

## Decomposed tickets

### Epic: Add and rename Google Sheets tabs (teslashibe/google-go#46)

One issue, one PR

Tracks the two tab tools. Done when issue 1 is merged and its acceptance criteria are confirmed.

### 1. Sheets tab tools: add a tab and rename a tab (#47)

#### Goal

The two Manager methods and their MCP tools

Add `Manager.AddSheetTab` and `Manager.RenameSheetTab` and their MCP tools, with tests and README rows.

#### User stories

- As an agent working for Brendan, I want to add a tab to an existing spreadsheet, so that a new log goes beside his other tabs instead of in a new file.
- As an agent, I want to rename a tab, so that I can fix a tab's name without asking him to do it by hand.

#### Acceptance criteria

- [ ] `google_sheets_add_tab` takes `account`, `spreadsheet_id` (id or URL), `title` (required), and optional `index` (0-based position; default last), `rows` and `columns` (default Google's, 1000 by 26). It sends one `spreadsheets.batchUpdate` with an `addSheet` request and answers the new tab as `{id, title, index, type, rows, columns, hidden}`.
- [ ] `google_sheets_rename_tab` takes `account`, `spreadsheet_id`, exactly one of `tab` (current title) or `tab_id` (the gid), and `title` (new). It sends one `updateSheetProperties` with `fields: title` and answers the renamed tab in the same shape.
- [ ] A title that is empty, only spaces, over 100 characters, or already used by another tab (compared case-insensitively, as Sheets does) is refused before any write, with a message naming the problem. A `tab` that matches no tab is refused, naming the spreadsheet's tabs.
- [ ] `mcp/sheets_test.go` maps both tool names to their methods; `sheets_test.go` checks each request body against the fake server, the refusals, and a spreadsheet URL as the id.
- [ ] `go test ./...` and the release helper's Go lane pass.
- [ ] `README.md` lists both tools in the Sheets table, with their inputs and answers.

#### File tree and naming

```
google-go/
├── sheets.go          (changed: AddSheetTab, RenameSheetTab, SheetTabAdd and SheetTabRename request types)
├── sheets_test.go     (changed)
├── mcp/sheets.go      (changed: sheetsAddTabInput, sheetsRenameTabInput, two Define entries)
├── mcp/sheets_test.go (changed)
└── README.md          (changed: two rows in the Sheets table)
```

Tool names follow `google_sheets_<verb>_<noun>`. Method names follow the existing `<Verb>Sheet<Noun>`. No other root owns these files.

#### Tech spec

- Both methods resolve the id with `cleanSpreadsheetID`, get the service with `sheetsFor`, and wrap calls in `withBackoff`, as the existing methods do.
- Add tab: read the tab titles first (the `ListSheetTabs` field mask), refuse a used title, then `Spreadsheets.BatchUpdate` with `AddSheetRequest{Properties: {Title, Index, GridProperties}}`. Answer from `Replies[0].AddSheet.Properties`. `index` past the end goes last, as Sheets does.
- Rename tab: find the tab by title or gid from the same read, refuse a used new title, then `UpdateSheetPropertiesRequest{Properties: {SheetId, Title}, Fields: "title"}`, and answer the tab with its new title.
- No new scope: `spreadsheets` is already requested.
- Risk: a race where another writer adds the same title between the read and the write. Sheets refuses the batch with a 400 and the method returns that error; no retry.

## Ship order

| Step | Issue | Depends on | Can run beside | Ships via |
|---|---|---|---|---|
| 1 | #47 Sheets tab tools: add a tab and rename a tab | none | | PR by google-go-sheets-tabs-20261207 |

After step 1 merges, Brendan's supervising session runs the Mac's updater, the one host-level step in the settings table

## Decisions

| # | Question | Suggestion | Reason |
|---|---|---|---|
| D1 | Add a delete-tab tool too? | No | Deleting a tab loses its data with no undo in the API; an agent shouldn't have it without a separate ask |
| D2 | Identify the tab to rename by title, gid, or both? | Both, exactly one per call | Titles are what people say; gids are what `google_sheets_tabs` answers and survive renames |
| D3 | Write a header row when adding a tab? | No, use `google_sheets_update` after | Keeps one tool per job; writes already guard formulas |
| D4 | Where to file the epic? | `teslashibe/google-go` | The code and docs live there |

## Out of scope

- Deleting, hiding, moving, copying or colouring tabs.
- Creating new spreadsheets (`google_drive_create` with the spreadsheet MIME type already does it).
- Any change to auth, scopes, the Gmail, Calendar, Docs, Drive or Contacts tools, or `.github/workflows/`.
