# Authentication and MCP integration

Choose the account store that fits your application

## Desktop OAuth

`google.NewManager("")` loads `~/.google-mcp/config.json`. The stdio
server accepts `-config /path/to/config.json` to use a different directory.
The manager creates an empty config on first use.

```text
~/.google-mcp/
├── oauth-keys.json             # Desktop OAuth client downloaded from Google
├── config.json                 # Account aliases, email addresses and default account
└── accounts/
    ├── work/token.json
    └── personal/token.json
```

`Manager.Authenticate` opens your browser and starts a temporary loopback
callback. Sign in with the address you assigned to the alias. The manager
stores tokens locally and saves refreshed credentials. Keep these files out
of source control, chat, logs and support requests.

`google.DefaultGoogleScopes()` returns the requested scopes. The table omits
the common `https://www.googleapis.com/auth/` prefix.

| Service | Default scopes |
| --- | --- |
| Gmail | `gmail.modify`, `gmail.send` |
| Calendar | `calendar.events`, `calendar.readonly` |
| Drive | `drive` |
| Docs | `documents` |
| Sheets | `spreadsheets` |
| People | `contacts`, `contacts.other.readonly` |

Use `google_accounts_health` to check a single live grant. It submits
the current access token to Google's token information endpoint over HTTPS
and returns only its status, scopes and remaining lifetime. If you see
`invalid_grant`, authenticate the affected alias again. For an
insufficient scope error, check the existing grant and the APIs enabled in
your Cloud project. The full `drive` scope also works for Docs and Sheets.
Older grants may lack the People API scopes. A Workspace administrator can
restrict app access, and each file still has its own permissions.

## Optional services

Enable the corresponding APIs in the Cloud project that issued the OAuth
client. Then supply the service groups you need when signing in. For example,
call `google_gmail_authenticate` with:

```json
{
  "account": "work",
  "email": "me@example.com",
  "services": ["tasks", "meet", "chat"]
}
```

Each sign-in requests the defaults plus the groups you specify for that
account. Include every optional group you want to keep. Installing the
plugin alone leaves current grants unchanged.

| Group | Additional scopes |
| --- | --- |
| `tasks` | `tasks` |
| `meet` | `meetings.space.readonly`, `meetings.space.created` |
| `chat` | `chat.spaces`, `chat.messages` |
| `directory` | `directory.readonly` |
| `activity` | `drive.activity.readonly` |
| `gmail_settings` | `gmail.settings.basic` |
| `calendar_management` | `calendar.calendars` |

The full `drive` scope covers Slides and Forms, including form responses.
Enable both APIs separately. Calendar can add a Meet link to an event with
`calendar.events`. Reading Meet conference records requires the Meet API.

Google restricts creating, verifying and deleting Gmail send-as aliases
to service accounts with domain-wide delegation and `gmail.settings.sharing`.
Use an administrator-approved token source for those calls. Desktop sign-in
does not request that scope. Editing another alias's signature may also
require delegation.

## Applications that manage OAuth

Use `google.NewManagerFromTokenSources(ctx, accounts)` with one
`google.AccountSource` per account. The host supplies an `oauth2.TokenSource`
for each user, chooses scopes and handles storage. The manager keeps this
configuration in memory. `NewManagerFromInlineToken` accepts a single token
and a path to an OAuth client file.

For an embedded MCP server, import `github.com/teslashibe/google-go/mcp`.
`mcp.Provider{}.Tools()` returns the same catalog as the stdio command. Each
tool has a `Name`, `Description`, `InputSchema` and `Invoke` function. Check
the caller's permissions before calling `tool.Invoke(ctx, mgr, rawArguments)`.
Use a separate manager for each user's accounts. Unified tools search
across accounts in that manager.

For example, to read the first page of task lists from Go, call
`mgr.RunWorkspace(ctx, "google_tasks_lists", map[string]any{"account": "work"})`.
`google.WorkspaceOperations()` lists the operations available through this
method. Other tools wrap the service-specific Go methods. Batch operations
accept native Google requests and should be treated as writes even when a
request looks harmless. The host controls the account's token source and
must supply only trusted HTTP clients and endpoint overrides.

## Shared mode

OpenCode uses the local binary at `~/go/bin/google-go-codex-mcp` by default.
If several clients already share a compatible service at
`http://127.0.0.1:18764/mcp`, use this plugin entry instead:

```json
{
  "package": "/absolute/path/to/google-go/opencode",
  "options": { "transport": "shared" }
}
```

Shared mode requires an existing service. The plugin reads its bearer token
from `~/.local/share/google-go-codex/http-token`. Use a regular file owned
by the current user with mode `0600`. The service URL is fixed to loopback.
Keep the token out of OpenCode configuration. An explicit MCP entry named
`google-go` takes precedence over the plugin's server configuration.
