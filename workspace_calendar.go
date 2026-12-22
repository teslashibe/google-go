package google

import (
	"net/url"
	"strings"
	"time"
)

const calendarHost = "https://www.googleapis.com"
const calendarsPath = "/calendar/v3/calendars"

func (w *workspaceCall) calendarPath() string { return calendarsPath + "/" + w.str("calendar_id") }
func (w *workspaceCall) eventPath() string    { return w.calendarPath() + "/events/" + w.str("event_id") }

func calendarOperations() []operation {
	cal, event := id("calendar_id"), id("event_id")
	updates := optional(choice("send_updates", "all", "externalOnly", "none"))
	summary := text("summary", "Calendar display name")
	description := optional(text("description", "Calendar description"))
	zone := optional(text("time_zone", "IANA time zone"))
	save := func(w *workspaceCall) (any, error) {
		body := w.fields("summary", "description")
		if s := w.str("time_zone"); s != "" {
			body["timeZone"] = s
		}
		if len(body) == 0 {
			return nil, ErrInvalidInput
		}
		method, path := "POST", calendarsPath
		if w.str("calendar_id") != "" {
			method, path = "PATCH", w.calendarPath()
		}
		return w.request(method, calendarHost, path, nil, body)
	}
	return []operation{
		readOp("calendar_instances", "List occurrences of one recurring event in an optional time window",
			paged(cal, event, optional(text("start", "RFC 3339 lower bound")), optional(text("end", "RFC 3339 upper bound")), optional(flag("include_deleted", "Include cancelled instances"))), func(w *workspaceCall) (any, error) {
				q := w.page("maxResults")
				for k, param := range map[string]string{"start": "timeMin", "end": "timeMax"} {
					if s := w.str(k); s != "" {
						if _, err := time.Parse(time.RFC3339, s); err != nil {
							return nil, ErrInvalidInput
						}
						q.Set(param, s)
					}
				}
				if w.input["include_deleted"] == true {
					q.Set("showDeleted", "true")
				}
				return w.request("GET", calendarHost, w.eventPath()+"/instances", q, nil)
			}),
		writeOp("calendar_move_event", "Move an event to another calendar, changing its organizer", []argument{cal, event, id("destination_id"), updates}, func(w *workspaceCall) (any, error) {
			q := url.Values{"destination": {w.str("destination_id")}}
			if v := w.str("send_updates"); v != "" {
				q.Set("sendUpdates", v)
			}
			return w.request("POST", calendarHost, w.eventPath()+"/move", q, nil)
		}),
		writeOp("calendar_add_meet", "Request a new Google Meet link on an existing event; reuse request_id for the same request", []argument{cal, event, id("request_id"), updates}, func(w *workspaceCall) (any, error) {
			q := url.Values{"conferenceDataVersion": {"1"}}
			if v := w.str("send_updates"); v != "" {
				q.Set("sendUpdates", v)
			}
			create := object{"requestId": w.str("request_id"), "conferenceSolutionKey": object{"type": "hangoutsMeet"}}
			return w.request("PATCH", calendarHost, w.eventPath(), q, object{"conferenceData": object{"createRequest": create}})
		}),
		readOp("calendar_get", "Read calendar metadata, including time zone and available conference types", []argument{cal}, func(w *workspaceCall) (any, error) {
			return w.request("GET", calendarHost, w.calendarPath(), nil, nil)
		}),
		writeOp("calendar_create", "Create a secondary calendar", []argument{summary, description, zone}, save),
		writeOp("calendar_update", "Change a calendar's name, description or time zone", []argument{cal, optional(summary), description, zone}, save),
		writeOp("calendar_delete", "Permanently delete a secondary calendar and its events", []argument{cal}, func(w *workspaceCall) (any, error) {
			if strings.EqualFold(w.str("calendar_id"), "primary") || strings.EqualFold(w.str("calendar_id"), w.client.email) {
				return nil, ErrInvalidInput
			}
			return w.request("DELETE", calendarHost, w.calendarPath(), nil, nil)
		}),
	}
}

const tasksHost = "https://tasks.googleapis.com"
const listsPath = "/tasks/v1/users/@me/lists"

func (w *workspaceCall) tasksPath() string { return "/tasks/v1/lists/" + w.str("list_id") + "/tasks" }
func (w *workspaceCall) taskPath() string  { return w.tasksPath() + "/" + w.str("task_id") }
func taskOperations() []operation {
	list, task := id("list_id"), id("task_id")
	title := text("title", "Display title")
	notes := optional(text("notes", "Task details"))
	due := optional(text("due", "RFC 3339 timestamp; Google Tasks stores the date only"))
	save := func(w *workspaceCall) (any, error) {
		b := w.fields("title", "notes", "due", "status")
		if len(b) == 0 {
			return nil, ErrInvalidInput
		}
		if s := w.str("due"); s != "" {
			if _, err := time.Parse(time.RFC3339, s); err != nil {
				return nil, ErrInvalidInput
			}
		}
		if w.str("task_id") != "" {
			return w.request("PATCH", tasksHost, w.taskPath(), nil, b)
		}
		q := url.Values{}
		if parent := w.str("parent_id"); parent != "" {
			q.Set("parent", parent)
		}
		return w.request("POST", tasksHost, w.tasksPath(), q, b)
	}
	return []operation{
		readOp("tasks_lists", "List Google Tasks lists", paged(), func(w *workspaceCall) (any, error) {
			return w.request("GET", tasksHost, listsPath, w.page("maxResults"), nil)
		}),
		writeOp("tasks_list_create", "Create a task list", []argument{title}, func(w *workspaceCall) (any, error) {
			return w.request("POST", tasksHost, listsPath, nil, w.fields("title"))
		}),
		writeOp("tasks_list_rename", "Rename a task list", []argument{list, title}, func(w *workspaceCall) (any, error) {
			return w.request("PATCH", tasksHost, listsPath+"/"+w.str("list_id"), nil, w.fields("title"))
		}),
		writeOp("tasks_list_delete", "Delete a task list and all its tasks", []argument{list}, func(w *workspaceCall) (any, error) {
			return w.request("DELETE", tasksHost, listsPath+"/"+w.str("list_id"), nil, nil)
		}),
		readOp("tasks_list", "List tasks, optionally including completed tasks", paged(list, optional(flag("include_completed", "Include completed and hidden tasks"))), func(w *workspaceCall) (any, error) {
			q := w.page("maxResults")
			q.Set("showCompleted", "false")
			if w.input["include_completed"] == true {
				q.Set("showCompleted", "true")
				q.Set("showHidden", "true")
			}
			return w.request("GET", tasksHost, w.tasksPath(), q, nil)
		}),
		readOp("tasks_get", "Get a single task", []argument{list, task}, func(w *workspaceCall) (any, error) { return w.request("GET", tasksHost, w.taskPath(), nil, nil) }),
		writeOp("tasks_create", "Add a task or subtask with an optional due date", []argument{list, title, notes, due, optional(id("parent_id"))}, save),
		writeOp("tasks_update", "Change task details, mark complete or reopen", []argument{list, task, optional(title), notes, due, optional(choice("status", "needsAction", "completed"))}, save),
		writeOp("tasks_complete", "Mark a task complete", []argument{list, task}, func(w *workspaceCall) (any, error) {
			return w.request("PATCH", tasksHost, w.taskPath(), nil, object{"status": "completed"})
		}),
		writeOp("tasks_delete", "Delete one task", []argument{list, task}, func(w *workspaceCall) (any, error) { return w.request("DELETE", tasksHost, w.taskPath(), nil, nil) }),
	}
}
