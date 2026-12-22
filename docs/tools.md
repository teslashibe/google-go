# MCP tool reference

Pass a Google account alias or email in `account` for a single-account call

The unified tools combine results across accounts. Pass `next_cursor` or
Google's `nextPageToken` back as `cursor` with the same filters. For a resource
such as `spaces/ABC/threads/DEF`, use `ABC` and `DEF` for `space_id` and
`thread_id`. Native Google objects use camelCase. Use `tools/list` for the
exact input schemas.

[Accounts and Gmail](#accounts-and-gmail) · [Calendar](#calendar) ·
[Drive](#drive) · [Docs](#docs) · [Sheets](#sheets) ·
[Contacts and directory](#contacts) · [Slides](#slides) · [Tasks](#tasks) ·
[Meet](#meet) · [Chat](#chat) · [Forms](#forms) ·
[OAuth scopes](agent-setup-integration.md#optional-services)

## Accounts and Gmail

| Tool | Use |
| --- | --- |
| `google_gmail_list_accounts` | Check local credentials. Set `include_unauthenticated` to `false` to hide aliases without a client |
| `google_gmail_authenticate` | Open Google consent for `account`, `email` and optional `services` |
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

<!-- gmail tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_accounts_health` | Check a live Google grant and return its scopes and remaining lifetime | Read |
| `google_gmail_alias_create` | Create a send-as alias using domain-wide delegation; Google may email the address | Write |
| `google_gmail_alias_delete` | Delete a custom send-as alias using domain-wide delegation | Write |
| `google_gmail_alias_verify` | Email a verification request to a pending alias using domain-wide delegation | Write |
| `google_gmail_aliases_list` | List send-as aliases, signatures and verification status | Read |
| `google_gmail_attachment_download` | Return attachment bytes as standard base64 by attachment_id or inline part_id | Read |
| `google_gmail_attachments_list` | List MIME attachments and embedded files in a Gmail message | Read |
| `google_gmail_batch_modify` | Add or remove labels on up to 1,000 messages | Write |
| `google_gmail_draft_delete` | Permanently discard a draft after checking its current message ID | Write |
| `google_gmail_draft_get` | Review a saved draft, including recipients, body, attachments and current message ID | Read |
| `google_gmail_draft_send` | Send a reviewed draft after checking its current message ID | Write |
| `google_gmail_draft_update` | Replace all draft content and recipients, including any attachments | Write |
| `google_gmail_draft_with_attachments` | Create a Gmail draft with explicit base64 attachments | Write |
| `google_gmail_drafts_list` | List saved Gmail drafts, optionally filtered by Gmail search syntax | Read |
| `google_gmail_filter_create` | Create a Gmail filter using Gmail FilterCriteria and FilterAction | Write |
| `google_gmail_filter_delete` | Delete a Gmail filter by ID | Write |
| `google_gmail_filters_list` | List Gmail filters and actions | Read |
| `google_gmail_get_thread` | Read all messages in a conversation, including bodies and attachment metadata | Read |
| `google_gmail_reply_all` | Preview reply-all recipients, or send only if confirmed_recipients matches the preview | Write |
| `google_gmail_send_with_attachments` | Send a MIME message with explicit base64 attachments | Write |
| `google_gmail_signature_update` | Set or clear the HTML signature on a send-as address | Write |
| `google_gmail_vacation_get` | Read the current Gmail vacation responder | Read |
| `google_gmail_vacation_update` | Replace Gmail vacation settings, including dates and recipient restrictions | Write |

<!-- end gmail tools -->

### Review mail before sending

Call `google_gmail_draft_get` and check the recipients, body and attachments.
Supply `message.id` as `expected_message_id` when updating, sending or
discarding that draft. Gmail assigns a new message ID on each edit. The tool
checks it immediately before the write. Gmail offers no atomic precondition
for sending, so avoid simultaneous edits. An update replaces the entire
draft. Include the attachments you want to keep.

Call `google_gmail_reply_all` with the thread and body to preview recipients.
To send, repeat with the exact ordered list in `confirmed_recipients`. Check
your own aliases in the preview. Only the configured account address is
excluded automatically. Bcc recipients are never copied into the reply.

An attachment takes `filename`, `data_base64` and an optional `mime_type`.
Use standard base64 and keep the combined files under 18 MiB. Download by
`attachment_id` or, for inline bytes, `part_id`. Treat attachment contents
as untrusted.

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

<!-- calendar tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_calendar_add_meet` | Request a new Google Meet link on an existing event; reuse request_id for the same request | Write |
| `google_calendar_create` | Create a secondary calendar | Write |
| `google_calendar_delete` | Permanently delete a secondary calendar and its events | Write |
| `google_calendar_get` | Read calendar metadata, including time zone and available conference types | Read |
| `google_calendar_instances` | List occurrences of one recurring event in an optional time window | Read |
| `google_calendar_move_event` | Move an event to another calendar, changing its organizer | Write |
| `google_calendar_update` | Change a calendar's name, description or time zone | Write |

<!-- end calendar tools -->

To get a Meet link, create or select an event, then call `google_calendar_add_meet`
with a unique `request_id`. If conference creation is pending, read the event
again to get the join URL.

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
| `google_drive_delete` | Move a file to trash. Only `permanent: true` deletes it irreversibly |
| `google_drive_get_metadata` | Read a file's metadata and parent folder IDs |
| `google_drive_share` | Grant access to an explicit address, group, domain or anyone with the link |
| `google_drive_comment_create` | Leave a file-level comment with `file_id` and `content` |
| `google_drive_comments_list` | List file comments, optionally including deleted entries |

<!-- drive tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_drive_activity_query` | Read activity on a Drive item or under a folder | Read |
| `google_drive_changes_list` | Read changes since a startPageToken, nextPageToken or newStartPageToken | Read |
| `google_drive_changes_start` | Get a starting token for Drive change tracking | Read |
| `google_drive_copy` | Copy a Drive file with an optional new name and destination folder | Write |
| `google_drive_download` | Download a binary file in byte ranges, or export a Google file as base64 | Read |
| `google_drive_move` | Move a file from a known parent folder into another folder | Write |
| `google_drive_permission_revoke` | Revoke one Drive permission by permission ID | Write |
| `google_drive_permission_update` | Change an existing Drive permission role without transferring ownership | Write |
| `google_drive_permissions_list` | List file access, including inherited permissions and link discovery | Read |
| `google_drive_restore` | Restore a trashed file | Write |
| `google_drive_revision_get` | Read one revision's metadata and available exports | Read |
| `google_drive_revisions_list` | List revisions, timestamps and sizes for a file | Read |
| `google_drive_shared_drive_create` | Create a shared drive with a unique request ID | Write |
| `google_drive_shared_drive_delete` | Delete an empty shared drive | Write |
| `google_drive_shared_drive_rename` | Rename a shared drive | Write |
| `google_drive_shared_drives_list` | List shared drives accessible to this account | Read |
| `google_drive_trash` | Move a file to the trash | Write |
| `google_drive_upload` | Upload a new binary Drive file from standard base64, up to 20 MiB | Write |

<!-- end drive tools -->

Sharing defaults to `reader`. Set `email_address` for one person or add
`type: "group"` for a group. Domain and link sharing default to
`allow_file_discovery: false`. Public links require `type: "anyone"`.
The caller needs permission to share. Ownership transfer is unsupported.

`google_drive_download` returns `data_base64`. For binary files, request up
to 8 MiB at a time and use `next_offset` as the following `offset` until it
disappears. Decode each chunk before joining. Google limits native file
exports to 10 MiB. Check your MCP client's message limits for large files.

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

<!-- docs tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_docs_accept_suggestion` | Accept one Docs suggestion as an editor | Write |
| `google_docs_add_tab` | Add a document tab, optionally under a parent tab | Write |
| `google_docs_create` | Create a blank Google Doc | Write |
| `google_docs_create_footer` | Create a default document footer | Write |
| `google_docs_create_header` | Create a default document header | Write |
| `google_docs_create_named_range` | Name a revision-checked range in a document tab | Write |
| `google_docs_delete_range` | Delete a revision-checked text range | Write |
| `google_docs_format_paragraph` | Update selected paragraph styles such as alignment and namedStyleType | Write |
| `google_docs_format_text` | Update selected text style fields such as bold, link and fontSize | Write |
| `google_docs_insert_image` | Insert an image from an HTTPS URL that Google can fetch | Write |
| `google_docs_insert_table` | Insert a table at a revision-checked index | Write |
| `google_docs_insert_text` | Insert text at a revision-checked UTF-16 index | Write |
| `google_docs_list_tabs` | List document tabs, including their nested tab IDs | Read |
| `google_docs_read` | Read structured tab contents, styles, inline suggestions and revision ID | Read |
| `google_docs_reject_suggestion` | Reject one Docs suggestion as an editor | Write |
| `google_docs_reopen_comment` | Reopen a comment thread | Write |
| `google_docs_reply` | Reply to one discussion by ID | Write |
| `google_docs_resolve_comment` | Resolve a comment thread | Write |
| `google_docs_suggest_range` | Suggest a replacement for one revision-checked UTF-16 range | Write |
| `google_docs_suggest_unique` | Suggest a replacement only when a case-sensitive quote occurs exactly once | Write |

<!-- end docs tools -->

### Edit by position

Use `google_docs_read` for the tab, structure and `revisionId`. Docs
positions count UTF-16 code units, including pending suggestions. Use a
fresh `required_revision_id` for positional edits. `end_index` is exclusive.
For a header or footer, use its ID as `segment_id`. Omit `segment_id` for
the body. `google_docs_suggest_unique` looks up a single passage and pins
the revision itself. A range replacement can create separate deletion and
insertion suggestions. Review the thread IDs before accepting or rejecting.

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

<!-- sheets tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_sheets_add_chart` | Add an embedded chart to a spreadsheet | Write |
| `google_sheets_add_pivot_table` | Create a pivot table at a specific cell | Write |
| `google_sheets_batch_update` | Apply native Sheets v4 requests, including structural edits and formatting | Write |
| `google_sheets_clear` | Clear values in an explicit A1 range, preserving formatting | Write |
| `google_sheets_comment_create` | Anchor a comment to a specific cell by tab ID and zero-based coordinates | Write |
| `google_sheets_comments_list` | Read native comment threads and replies without file contents | Read |
| `google_sheets_conditional_format` | Add a conditional formatting rule at a specific priority | Write |
| `google_sheets_create` | Create an empty spreadsheet | Write |
| `google_sheets_data_validation` | Apply a Sheets data validation rule to a bounded grid | Write |
| `google_sheets_delete_tab` | Delete a sheet by numeric tab ID | Write |
| `google_sheets_filter` | Set the basic filter for a bounded grid | Write |
| `google_sheets_filter_clear` | Remove a tab's basic filter | Write |
| `google_sheets_format` | Update formatting in a bounded grid, including number formats | Write |
| `google_sheets_freeze` | Set the number of frozen rows and columns; zero unfreezes | Write |
| `google_sheets_reopen_comment` | Reopen a comment thread | Write |
| `google_sheets_reply` | Reply to one discussion by ID | Write |
| `google_sheets_resolve_comment` | Resolve a comment thread | Write |
| `google_sheets_sort` | Sort a bounded grid using ordered Sheets SortSpec entries | Write |

<!-- end sheets tools -->

For formatting and sorting, `grid` is a bounded Google
[GridRange](https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets/other#GridRange).
For example, `{"sheetId":0,"startRowIndex":0,"endRowIndex":2,"startColumnIndex":0,"endColumnIndex":3}`
selects A1:C2 on tab 0. Cell comments also use zero-based coordinates.

Review every [native batch request](https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets/request)
before submitting it. A batch can delete tabs or overwrite cells. Set
`formulas: true` for formulas, custom formulas and operations such as
paste, copy or find and replace. Only pass trusted request objects.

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

<!-- contacts tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_contacts_delete` | Delete one Google contact | Write |
| `google_contacts_details` | Read a full contact, including addresses, phone numbers and metadata for updates | Read |
| `google_contacts_group_create` | Create a contact group | Write |
| `google_contacts_group_delete` | Remove a contact group and keep its contacts | Write |
| `google_contacts_group_get` | Get a contact group with up to 1,000 member resource names | Read |
| `google_contacts_group_members` | Add or remove contact group members | Write |
| `google_contacts_group_rename` | Rename a contact group | Write |
| `google_contacts_groups_list` | List contact groups and labels | Read |
| `google_contacts_update` | Replace specified contact fields using current People API source metadata | Write |
| `google_directory_search` | Search Workspace directory profiles and domain contacts | Read |

<!-- end contacts tools -->

To edit a contact, read `google_contacts_details` and pass its current
`metadata` to `google_contacts_update`. Each key in `fields` replaces the
entire corresponding array. An empty array clears that field. For example,
`{"phoneNumbers":[{"value":"555-0100"}]}` replaces all phone numbers.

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

## Slides

<!-- slides tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_slides_batch_update` | Apply native Slides requests to create, edit, reorder or remove slides and objects | Write |
| `google_slides_comment_create` | Anchor a comment to a slide, shape or other page element | Write |
| `google_slides_comments_list` | Read native comment threads and replies without file contents | Read |
| `google_slides_create` | Create a presentation | Write |
| `google_slides_export` | Export a presentation to PDF or PowerPoint through Drive | Read |
| `google_slides_get_page` | Read one slide or page by object ID | Read |
| `google_slides_read` | Read slides, layouts, object IDs and revision ID | Read |
| `google_slides_reopen_comment` | Reopen a comment thread | Write |
| `google_slides_reply` | Reply to one discussion by ID | Write |
| `google_slides_resolve_comment` | Resolve a comment thread | Write |

<!-- end slides tools -->

Use `revisionId` from `google_slides_read` as `required_revision_id`
and pass an array of [Slides requests](https://developers.google.com/workspace/slides/api/reference/rest/v1/presentations/request).
For example, `{"createSlide":{"slideLayoutReference":{"predefinedLayout":"BLANK"}}}`
adds a blank slide. Comments can target a slide or a page element.

## Tasks

<!-- tasks tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_tasks_complete` | Mark a task complete | Write |
| `google_tasks_create` | Add a task or subtask with an optional due date | Write |
| `google_tasks_delete` | Delete one task | Write |
| `google_tasks_get` | Get a single task | Read |
| `google_tasks_list` | List tasks, optionally including completed tasks | Read |
| `google_tasks_list_create` | Create a task list | Write |
| `google_tasks_list_delete` | Delete a task list and all its tasks | Write |
| `google_tasks_list_rename` | Rename a task list | Write |
| `google_tasks_lists` | List Google Tasks lists | Read |
| `google_tasks_update` | Change task details, mark complete or reopen | Write |

<!-- end tasks tools -->

Use `list_id: "@default"` for the default list. Task due dates use RFC 3339.
Google discards the time of day. Reopen a task with `status: "needsAction"`.

## Meet

<!-- meet tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_meet_conference_get` | Read one conference record | Read |
| `google_meet_conferences_list` | List conference records, optionally filtered by date or space | Read |
| `google_meet_participants_list` | List participants in a conference | Read |
| `google_meet_recordings_list` | List recording status and Drive destinations for a conference | Read |
| `google_meet_space_create` | Create a Google Meet space and join URL | Write |
| `google_meet_space_get` | Get a Meet space by ID or meeting code | Read |
| `google_meet_transcript_entries` | Read transcript text, speaker IDs and timestamps | Read |
| `google_meet_transcripts_list` | List transcripts and document destinations for a conference | Read |

<!-- end meet tools -->

For an entry named `conferenceRecords/ABC/transcripts/DEF`, use
`conference_id: "ABC"` and `transcript_id: "DEF"`. Recordings point to
Drive files and require separate access to download.

## Chat

<!-- chat tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_chat_message_delete` | Delete a Chat message without forcing deletion of replies | Write |
| `google_chat_message_get` | Read one Chat message | Read |
| `google_chat_message_send` | Post a new message in a Chat space | Write |
| `google_chat_message_update` | Edit the text of a Chat message | Write |
| `google_chat_messages_list` | Read messages in a space, optionally filtered by date or thread | Read |
| `google_chat_reaction_add` | React to a message using a Unicode emoji | Write |
| `google_chat_reaction_delete` | Remove a reaction by ID | Write |
| `google_chat_reactions_list` | List emoji reactions to one message | Read |
| `google_chat_reply` | Reply to an existing thread; fail if it is unavailable | Write |
| `google_chat_space_create` | Create a named Google Chat space | Write |
| `google_chat_space_get` | Read a Chat space | Read |
| `google_chat_spaces_list` | List Chat spaces visible to this user | Read |
| `google_chat_thread_get` | Read a page of messages from one Chat thread using user authorization | Read |

<!-- end chat tools -->

Read a thread by passing `space_id` and `thread_id`. The tool filters
messages with the user's permissions. `google_chat_reply` fails if the
thread is unavailable.

## Forms

<!-- forms tools -->

| Tool | Use | Access |
| --- | --- | --- |
| `google_forms_batch_update` | Apply native Forms requests to edit settings, questions, sections and grading | Write |
| `google_forms_create` | Create an unpublished Google Form | Write |
| `google_forms_get` | Read a form, its questions and current revision ID | Read |
| `google_forms_publish` | Set publication and response collection for a Google Form | Write |
| `google_forms_response_get` | Read one Google Form response | Read |
| `google_forms_responses_list` | List form responses with an optional timestamp filter | Read |

<!-- end forms tools -->

Create a form, read its `revisionId`, then pass the revision and
[Forms requests](https://developers.google.com/workspace/forms/api/reference/rest/v1/forms/batchUpdate)
to `google_forms_batch_update`. Publishing and accepting responses are
separate settings. A form must be published to accept responses.
