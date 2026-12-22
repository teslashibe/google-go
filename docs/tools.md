# MCP tool reference

Pass a Google account alias or email in `account` for a single-account call

The unified tools combine results across accounts. For paginated responses,
pass `next_cursor` back as `cursor` with the same filters. Use `tools/list`
on your installed server for the exact input schemas.

## Accounts and Gmail

| Tool | Use |
| --- | --- |
| `google_gmail_list_accounts` | Check local credentials. Set `include_unauthenticated` to see aliases without a client |
| `google_gmail_authenticate` | Open Google consent in a browser for `account` and `email` |
| `google_gmail_search` | Search one mailbox with a Gmail `query` |
| `google_gmail_headers` | Read From, To, Cc, Reply-To, Date and mailing-list headers without bodies or snippets. Default 50 messages, maximum 100 |
| `google_gmail_read` | Get the body and headers of a `message_id` |
| `google_gmail_list_threads` | List conversations, optionally filtered by `query` |
| `google_gmail_unified_inbox` | List unread inbox messages across accounts |
| `google_gmail_unified_search` | Run a Gmail `query` across accounts |
| `google_gmail_draft` | Save a draft, optionally in an existing thread |
| `google_gmail_send` | Send a new message |
| `google_gmail_reply` | Send a reply to a `thread_id` |
| `google_gmail_forward` | Forward a `message_id` to the recipients in `to` |
| `google_gmail_list_labels` | Get label names and IDs |
| `google_gmail_create_label` | Create a label by `name` |
| `google_gmail_delete_label` | Delete a label by `label_id` |
| `google_gmail_modify_labels` | Add or remove labels on a message |
| `google_gmail_archive` | Remove the inbox label |
| `google_gmail_trash` | Move a message to the trash |
| `google_gmail_mark_read` | Remove the unread label |

## Calendar

| Tool | Use |
| --- | --- |
| `google_calendar_list` | List calendars and your access role |
| `google_calendar_events` | Find events in a time window |
| `google_calendar_get_event` | Read one event by `event_id` |
| `google_calendar_free_busy` | Look up busy intervals for one or more calendars |
| `google_calendar_unified_agenda` | Merge events across accounts |
| `google_calendar_create_event` | Create an event from an `event` object |
| `google_calendar_update_event` | Patch an existing event by `event_id` |
| `google_calendar_delete_event` | Delete an event by `event_id` |
| `google_calendar_rsvp` | Set `response` to `accepted`, `declined` or `tentative` |

When creating or updating an event, top-level `transparency` (`opaque` for
busy or `transparent` for free) and `visibility` (`default`, `public` or
`private`) take precedence over the fields in `event`. `private_properties`
merges into `extendedProperties.private` and wins on duplicate keys.
Set `reminders.useDefault` to `false` to disable calendar defaults.
To filter events by private properties, pass `private_property` entries
as `key=value` strings. All filters must match.

## Drive

| Tool | Use |
| --- | --- |
| `google_drive_list` | List files in one account using Drive query syntax |
| `google_drive_unified_search` | Search across accounts |
| `google_drive_read` | Fetch a file or export a Google file with `export_mime`. Default 512 KiB, maximum 1 MiB |
| `google_drive_create` | Create a file, optionally with `content`, `parents` or `as_google_doc` |
| `google_drive_update` | Rename a file or replace its content |
| `google_drive_delete` | Permanently delete a file by `file_id` |
| `google_drive_comment_create` | Leave a file-level comment with `file_id` and `content` |
| `google_drive_comments_list` | List file comments, optionally including deleted entries |

## Docs

Pass `document_id` from `docs.google.com/document/d/DOCUMENT_ID/edit`.
Google's [Docs API](https://developers.google.com/workspace/docs/api/how-tos/suggestions)
supports comments and suggestions with the `documents`, `drive` or
`drive.file` scope. `drive.file` covers only files the app can access.
Commenters can suggest changes. Editors can accept or reject them in Docs.

| Tool | Use |
| --- | --- |
| `google_docs_get_metadata` | Get the title, document ID and current revision ID when available |
| `google_docs_list_threads` | Read native comment and suggestion threads, including replies, quotes and summaries |
| `google_docs_comment_create` | Attach `content` to an exact, case-sensitive `quote` in a body paragraph or table cell |
| `google_docs_suggest_text` | Propose a replacement in Suggesting mode |
| `google_docs_replace_text` | Apply a replacement immediately |
| `google_docs_propose_change_comment` | Describe a proposed replacement and optional `note` in a file-level comment |

### Comment on a passage

Example arguments for `google_docs_comment_create`:

```json
{
  "account": "work",
  "document_id": "DOCUMENT_ID",
  "quote": "Orders ship within five working days",
  "content": "Does this include international orders?"
}
```

The quote must match exactly once. Add `tab_id` to narrow the search, or
include more of the sentence. The tool looks across nested tabs and text
formatting runs. It checks the revision before posting so another editor's
changes cannot shift the anchor. Google normally returns revision IDs to
editors only. If Docs omits the revision, use `google_drive_comment_create`
for a file-level comment. The limit for an anchored comment is 2,048 UTF-8 bytes.

### Suggest a replacement

Example arguments for `google_docs_suggest_text`:

```json
{
  "account": "work",
  "document_id": "DOCUMENT_ID",
  "find": "five working days",
  "replace": "five business days",
  "match_case": true,
  "required_revision_id": "REVISION_ID"
}
```

Both replacement tools affect every literal match across all tabs unless
you specify `tab_ids`. Matching ignores case by default. Use an explicit
empty `replace` string for deletion. `required_revision_id` is optional.
When supplied, use a fresh `revision_id` from the same account.

The suggestion tool returns `suggestion_ids` when Google creates threads.
If Google cannot confirm a thread was saved, inspect the document and
list its threads before retrying. A document update can succeed even if
the associated thread fails to save.

## Sheets

Pass a spreadsheet ID or URL as `spreadsheet_id`.

| Tool | Use |
| --- | --- |
| `google_sheets_tabs` | Read the title, URL and tab list. The tab `id` is its `gid` |
| `google_sheets_add_tab` | Add a `title` at a zero-based `index`. Omitting the index or specifying one past the last tab appends it. Defaults to 1,000 rows and 26 columns |
| `google_sheets_rename_tab` | Give the new `title` and exactly one of the current `tab` name or `tab_id` |
| `google_sheets_read` | Read an A1 `range` as `formatted`, `unformatted` or `formula` values |
| `google_sheets_append` | Insert whole rows after the first table in the range. Cells beside the inserted rows move down too |
| `google_sheets_update` | Write rows starting at the top-left cell of the range |

Tab names must be unique ignoring case and contain 1 to 100 characters
after trimming. Renaming a tab can change its capitalization. If someone
else takes the name during a write, Google returns an error.

A read returns `range`, `values`, `total_rows` and `truncated`. Google
omits trailing empty rows and cells. The default `limit` is 500 rows,
with a maximum of 5,000. The client fetches the requested range before
applying that limit. Use a bounded range like `Pipeline!A1:F50` for a large
sheet. If a bare range like `Q4` is also a tab name, the tab takes priority.

Write `rows` as a list of lists. Cells can contain strings, numbers,
booleans or `null` to leave a cell unchanged. Use `""` to clear a cell.
Each call accepts 1 to 1,000 rows and up to 10,000 cells, each at most
50,000 characters.

The default `input` is `user_entered`. Sheets parses dates, numbers and
percentages as if you typed them. The client escapes formula-like text,
including phone numbers with a leading plus. Use `raw` to store values
as supplied. Set `formulas: true` only with `user_entered` and trusted
input. A formula such as `IMPORTXML` can send data to an external URL.

## Contacts

| Tool | Use |
| --- | --- |
| `google_contacts_search` | Match the prefix of a name, nickname, email, phone number or organization. Default 10 results, maximum 30 |
| `google_contacts_get` | Get a contact by `resource_name`, such as `people/c123` |
| `google_contacts_upsert` | Supply 1 to 10 bare addresses in `emails`, an optional `name` and a `label` |
| `google_other_contacts_list` | List addresses Gmail saved automatically. Default 100 results, maximum 1,000 |

An upsert first looks for an existing address. If none matches, a full name
can identify a contact with no email or an address at the same company
domain. A shared free-mail domain is insufficient. Ambiguous matches
return `candidates` without writing. A single match keeps the existing
name and addresses and gains missing addresses and the label. Otherwise
the tool creates a contact in My Contacts.

The response reports `outcome` (`created`, `updated`, `unchanged` or
`ambiguous`), `contact`, `matched_by`, `added_emails`, `label_added`,
`label_created` and `candidates` as applicable. The tool creates missing
labels and refuses system groups such as Starred. It retries one concurrent
edit after reading the contact again. Google may take several minutes to
index a new contact. Include all known addresses in one call.

The People and Sheets clients retry rate limits after 1, 2, 4, 8 and
15 seconds, or follow `Retry-After` for up to 30 seconds within the call
deadline. Both use the account's token source and respect a custom
`oauth2.HTTPClient` or `option.WithEndpoint` supplied by the host.
