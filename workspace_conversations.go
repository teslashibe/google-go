package google

import (
	"net/url"
)

const meetHost = "https://meet.googleapis.com"
const chatHost = "https://chat.googleapis.com"
const meetingRecords = "/v2/conferenceRecords"
const spaces = "/v1/spaces"

func (w *workspaceCall) meetingPath() string { return meetingRecords + "/" + w.str("conference_id") }
func (w *workspaceCall) spacePath() string   { return spaces + "/" + w.str("space_id") }
func (w *workspaceCall) messagePath() string {
	return w.spacePath() + "/messages/" + w.str("message_id")
}
func (w *workspaceCall) filteredPage() url.Values {
	q := w.page("pageSize")
	if s := w.str("filter"); s != "" {
		q.Set("filter", s)
	}
	return q
}
func meetOperations() []operation {
	conference := id("conference_id")
	return []operation{
		writeOp("meet_space_create", "Create a Google Meet space and join URL", nil, func(w *workspaceCall) (any, error) {
			return w.request("POST", meetHost, "/v2/spaces", nil, object{})
		}),
		readOp("meet_space_get", "Get a Meet space by ID or meeting code", []argument{id("space_id")}, func(w *workspaceCall) (any, error) {
			return w.request("GET", meetHost, "/v2/spaces/"+w.str("space_id"), nil, nil)
		}),
		readOp("meet_conferences_list", "List conference records, optionally filtered by date or space", paged(optional(text("filter", "Meet conferenceRecords filter"))), func(w *workspaceCall) (any, error) {
			return w.request("GET", meetHost, meetingRecords, w.filteredPage(), nil)
		}),
		readOp("meet_conference_get", "Read one conference record", []argument{conference}, func(w *workspaceCall) (any, error) {
			return w.request("GET", meetHost, w.meetingPath(), nil, nil)
		}),
		readOp("meet_participants_list", "List participants in a conference", paged(conference, optional(text("filter", "Meet participants filter"))), func(w *workspaceCall) (any, error) {
			return w.request("GET", meetHost, w.meetingPath()+"/participants", w.filteredPage(), nil)
		}),
		readOp("meet_recordings_list", "List recording status and Drive destinations for a conference", paged(conference), func(w *workspaceCall) (any, error) {
			return w.request("GET", meetHost, w.meetingPath()+"/recordings", w.page("pageSize"), nil)
		}),
		readOp("meet_transcripts_list", "List transcripts and document destinations for a conference", paged(conference), func(w *workspaceCall) (any, error) {
			return w.request("GET", meetHost, w.meetingPath()+"/transcripts", w.page("pageSize"), nil)
		}),
		readOp("meet_transcript_entries", "Read transcript text, speaker IDs and timestamps", paged(conference, id("transcript_id")), func(w *workspaceCall) (any, error) {
			return w.request("GET", meetHost, w.meetingPath()+"/transcripts/"+w.str("transcript_id")+"/entries", w.page("pageSize"), nil)
		}),
	}
}

func chatOperations() []operation {
	space, message, thread := id("space_id"), id("message_id"), id("thread_id")
	content := text("text", "Plain text message")
	requestID := optional(id("request_id"))
	send := func(w *workspaceCall) (any, error) {
		q := url.Values{}
		if s := w.str("request_id"); s != "" {
			q.Set("requestId", s)
		}
		b := w.fields("text")
		if t := w.str("thread_id"); t != "" {
			b["thread"] = object{"name": "spaces/" + w.str("space_id") + "/threads/" + t}
			q.Set("messageReplyOption", "REPLY_MESSAGE_OR_FAIL")
		}
		return w.request("POST", chatHost, w.spacePath()+"/messages", q, b)
	}
	return []operation{
		readOp("chat_spaces_list", "List Chat spaces visible to this user", paged(optional(text("filter", "Chat space type filter"))), func(w *workspaceCall) (any, error) {
			return w.request("GET", chatHost, spaces, w.filteredPage(), nil)
		}),
		readOp("chat_space_get", "Read a Chat space", []argument{space}, func(w *workspaceCall) (any, error) {
			return w.request("GET", chatHost, w.spacePath(), nil, nil)
		}),
		writeOp("chat_space_create", "Create a named Google Chat space", []argument{text("display_name", "Space display name")}, func(w *workspaceCall) (any, error) {
			return w.request("POST", chatHost, spaces, nil, object{"spaceType": "SPACE", "displayName": w.str("display_name")})
		}),
		readOp("chat_messages_list", "Read messages in a space, optionally filtered by date or thread", paged(space, optional(text("filter", "Chat message date or thread filter"))), func(w *workspaceCall) (any, error) {
			return w.request("GET", chatHost, w.spacePath()+"/messages", w.filteredPage(), nil)
		}),
		readOp("chat_thread_get", "Read a page of messages from one Chat thread using user authorization", paged(space, thread), func(w *workspaceCall) (any, error) {
			q := w.page("pageSize")
			q.Set("filter", "thread.name = spaces/"+w.str("space_id")+"/threads/"+w.str("thread_id"))
			return w.request("GET", chatHost, w.spacePath()+"/messages", q, nil)
		}),
		readOp("chat_message_get", "Read one Chat message", []argument{space, message}, func(w *workspaceCall) (any, error) {
			return w.request("GET", chatHost, w.messagePath(), nil, nil)
		}),
		writeOp("chat_message_send", "Post a new message in a Chat space", []argument{space, content, requestID}, send),
		writeOp("chat_reply", "Reply to an existing thread; fail if it is unavailable", []argument{space, thread, content, requestID}, send),
		writeOp("chat_message_update", "Edit the text of a Chat message", []argument{space, message, content}, func(w *workspaceCall) (any, error) {
			return w.request("PATCH", chatHost, w.messagePath(), url.Values{"updateMask": {"text"}}, w.fields("text"))
		}),
		writeOp("chat_message_delete", "Delete a Chat message without forcing deletion of replies", []argument{space, message}, func(w *workspaceCall) (any, error) {
			return w.request("DELETE", chatHost, w.messagePath(), nil, nil)
		}),
		readOp("chat_reactions_list", "List emoji reactions to one message", paged(space, message), func(w *workspaceCall) (any, error) {
			return w.request("GET", chatHost, w.messagePath()+"/reactions", w.page("pageSize"), nil)
		}),
		writeOp("chat_reaction_add", "React to a message using a Unicode emoji", []argument{space, message, text("emoji", "Unicode emoji")}, func(w *workspaceCall) (any, error) {
			return w.request("POST", chatHost, w.messagePath()+"/reactions", nil, object{"emoji": object{"unicode": w.str("emoji")}})
		}),
		writeOp("chat_reaction_delete", "Remove a reaction by ID", []argument{space, message, id("reaction_id")}, func(w *workspaceCall) (any, error) {
			return w.request("DELETE", chatHost, w.messagePath()+"/reactions/"+w.str("reaction_id"), nil, nil)
		}),
	}
}
