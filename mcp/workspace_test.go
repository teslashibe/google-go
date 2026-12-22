package mcp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	google "github.com/teslashibe/google-go"
	googlemcp "github.com/teslashibe/google-go/mcp"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

func TestWorkspacePermissions(t *testing.T) {
	src, err := os.ReadFile("../opencode/index.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(src), "const reads = new Set([")
	if !ok {
		t.Fatal("missing OpenCode read policy")
	}
	block, _, _ := strings.Cut(after, "])")
	reads := map[string]bool{}
	for _, name := range regexp.MustCompile(`google_\w+`).FindAllString(block, -1) {
		reads[name] = true
	}
	for _, op := range google.WorkspaceOperations() {
		if reads[op.Name] != op.ReadOnly {
			t.Errorf("incorrect plugin policy for %s", op.Name)
		}
	}
	for _, tool := range (googlemcp.Provider{}).Tools() {
		delete(reads, tool.Name)
	}
	if len(reads) != 0 {
		t.Fatalf("unknown tools allowed by plugin: %v", reads)
	}
}

func TestWorkspaceRejectsUnsafeInputLocally(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(calendarRequest) string { return `{}` })
	for _, op := range google.WorkspaceOperations() {
		args := exampleInput(op)
		for _, k := range op.InputSchema["required"].([]any) {
			key := k.(string)
			v := args[key]
			delete(args, key)
			if _, err := m.RunWorkspace(t.Context(), op.Name, args); !errors.Is(err, google.ErrInvalidInput) {
				t.Errorf("%s missing %s: %v", op.Name, key, err)
			}
			args[key] = v
		}
		args["url"] = "https://example.invalid"
		if _, err := m.RunWorkspace(t.Context(), op.Name, args); !errors.Is(err, google.ErrInvalidInput) {
			t.Errorf("unexpected field accepted by %s", op.Name)
		}
	}
	for _, tc := range []struct{ name, args string }{
		{"drive_trash", `"file_id":"../folder"`},
		{"drive_permissions_list", `"file_id":"abc?alt=media"`},
		{"drive_permission_update", `"file_id":"f","permission_id":"p","role":"owner"`},
		{"drive_upload", `"name":"x","mime_type":"text/plain","data_base64":"!"`},
		{"gmail_attachment_download", `"message_id":"m","attachment_id":"a","part_id":"b"`},
		{"gmail_send_with_attachments", `"to":["a@example.com"],"subject":"x","body":"text","attachments":[{"filename":"x\r\nBcc: b","data_base64":"YQ=="}]`},
		{"docs_reply", `"document_id":"d","suggestion_id":"s","comment_id":"c","content":"reply"`},
		{"docs_delete_range", `"document_id":"d","required_revision_id":"r","start_index":3,"end_index":2`},
		{"sheets_batch_update", `"spreadsheet_id":"1example_test_spreadsheet_1234567890","requests":[{"updateCells":{"rows":[{"values":[{"userEnteredValue":{"formulaValue":"=1+1"}}]}]}}]`},
		{"sheets_format", `"spreadsheet_id":"1example_test_spreadsheet_1234567890","grid":{},"format":{"textFormat":{"bold":true}}`},
		{"forms_publish", `"form_id":"f","published":false,"accepting_responses":true`},
		{"contacts_update", `"person_id":"p","metadata":{},"fields":{"addresses":[]}`},
		{"calendar_delete", `"calendar_id":"primary"`},
		{"chat_message_delete", `"space_id":"s","message_id":"m/../other"`},
	} {
		if _, err := invoke(t, m, "google_"+tc.name, `{"account":"work",`+tc.args+`}`); !errors.Is(err, google.ErrInvalidInput) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if len(*seen) != 0 {
		t.Fatalf("%d invalid requests reached Google", len(*seen))
	}
}

func TestDriveDeleteRequiresPermanentOptIn(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(calendarRequest) string { return `{"id":"f"}` })
	for _, tc := range []struct {
		name, extra, method string
		trash               any
	}{
		{"delete", "", "PATCH", true}, {"restore", "", "PATCH", false}, {"delete", `,"permanent":true`, "DELETE", nil},
	} {
		if _, err := invoke(t, m, "google_drive_"+tc.name, `{"account":"work","file_id":"f"`+tc.extra+`}`); err != nil {
			t.Fatal(err)
		}
		r := (*seen)[len(*seen)-1]
		if r.method != tc.method || r.body["trashed"] != tc.trash || r.query.Get("supportsAllDrives") != "true" {
			t.Fatalf("unexpected Drive request: %+v", r)
		}
	}
}

func TestDraftAndRecipientChecks(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		if strings.Contains(r.path, "drafts") {
			return `{"message":{"id":"new"}}`
		}
		return `{"messages":[{"id":"latest","payload":{"headers":[
			{"name":"Message-ID","value":"<id@example.com>"},
			{"name":"From","value":"Jane <jane@example.org>"},
			{"name":"Reply-To","value":"team@example.org"},
			{"name":"To","value":"reader@example.com, bob@example.org"},
			{"name":"CC","value":"Bob@example.org, team@example.org"},
			{"name":"Bcc","value":"hidden@example.org"}]}}]}`
	})
	for _, op := range []string{"send", "delete"} {
		_, err := invoke(t, m, "google_gmail_draft_"+op, `{"account":"work","draft_id":"d","expected_message_id":"old"}`)
		if err == nil || !strings.Contains(err.Error(), "draft changed") {
			t.Fatal(err)
		}
	}
	args := `{"account":"work","thread_id":"t","body":"Hello"`
	out, err := invoke(t, m, "google_gmail_reply_all", args+`}`)
	if err != nil {
		t.Fatal(err)
	}
	preview := out.(map[string]any)
	if preview["sent"] != false || !slices.Equal(preview["recipients"].([]string), []string{"team@example.org", "bob@example.org"}) {
		t.Fatal(preview)
	}
	if _, err = invoke(t, m, "google_gmail_reply_all", args+`,"confirmed_recipients":["wrong@example.org"]}`); err == nil {
		t.Fatal("mismatched recipients accepted")
	}
	for _, r := range *seen {
		if r.method != "GET" {
			t.Fatal("unexpected write during preview")
		}
	}
	if _, err = invoke(t, m, "google_gmail_reply_all", args+`,"confirmed_recipients":["team@example.org","bob@example.org"]}`); err != nil {
		t.Fatal(err)
	}
	r := (*seen)[len(*seen)-1]
	raw, err := base64.RawURLEncoding.DecodeString(r.body["raw"].(string))
	if err != nil || r.body["threadId"] != "t" || !bytes.Contains(raw, []byte("In-Reply-To: <id@example.com>")) || bytes.Contains(raw, []byte("hidden@")) {
		t.Fatal("incorrect reply headers")
	}
}

func TestGmailMIMEAndDownloads(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		if strings.Contains(r.path, "/attachments/") {
			return `{"data":"-_8="}`
		}
		if r.method == "GET" {
			return `{"payload":{"parts":[{"parts":[{"filename":"file.bin","partId":"1.2","body":{"data":"-_8=","size":2}}]}]}}`
		}
		return `{"id":"draft"}`
	})
	for _, selector := range []string{`"attachment_id":"a"`, `"part_id":"1.2"`} {
		result, err := invoke(t, m, "google_gmail_attachment_download", `{"account":"work","message_id":"m",`+selector+`}`)
		if err != nil || result.(map[string]any)["data_base64"] != "+/8=" {
			t.Fatal(result, err)
		}
	}
	_, err := invoke(t, m, "google_gmail_draft_with_attachments", `{"account":"work","to":["a@example.org"],"subject":"Content-Type: test","body":"Body","attachments":[{"filename":"file.bin","data_base64":"+/8="}]}`)
	if err != nil {
		t.Fatal(err)
	}
	msg := (*seen)[2].body["message"].(map[string]any)
	raw, err := base64.RawURLEncoding.DecodeString(msg["raw"].(string))
	if err != nil {
		t.Fatal(err)
	}
	email, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(email.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/mixed" || email.Header.Get("Subject") != "Content-Type: test" {
		t.Fatal(kind, err)
	}
	reader := multipart.NewReader(email.Body, params["boundary"])
	if _, err = reader.NextPart(); err != nil {
		t.Fatal(err)
	}
	file, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, file))
	if err != nil || file.FileName() != "file.bin" || !bytes.Equal(data, []byte{251, 255}) {
		t.Fatal(data, err)
	}
}

func TestSuggestionPinsUniqueQuoteAndDoesNotRetry(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		if r.method == "GET" {
			return `{"revisionId":"r","tabs":[{"tabProperties":{"tabId":"t"},"documentTab":{"body":{"content":[{"paragraph":{"elements":[{"startIndex":1,"endIndex":9,"textRun":{"content":"🌻 hello"}}]}}]}}}]}`
		}
		return `{"commentUpdateState":"ALL_FAILED_UNKNOWN_REASON"}`
	})
	_, err := invoke(t, m, "google_docs_suggest_unique", `{"account":"work","document_id":"d","quote":"hello","replace":"goodbye"}`)
	if err == nil || !strings.Contains(err.Error(), "before retrying") || len(*seen) != 2 {
		t.Fatalf("expected one read and one unconfirmed write: %v", err)
	}
	b := (*seen)[1].body
	control := b["writeControl"].(map[string]any)
	if control["requiredRevisionId"] != "r" || control["writeMode"] != "SUGGEST" {
		t.Fatal(control)
	}
	raw, _ := json.Marshal(b["requests"])
	if string(raw) != `[{"deleteContentRange":{"range":{"endIndex":9,"startIndex":4,"tabId":"t"}}},{"insertText":{"location":{"index":4,"tabId":"t"},"text":"goodbye"}}]` {
		t.Fatal(string(raw))
	}
}

func TestThreadActionsAndPartialSaves(t *testing.T) {
	for _, service := range []string{"docs", "sheets", "slides"} {
		key := map[string]string{"docs": "document_id", "sheets": "spreadsheet_id", "slides": "presentation_id"}[service]
		m, seen := newCalendarTestManager(t, func(calendarRequest) string { return `{}` })
		_, err := invoke(t, m, "google_"+service+"_resolve_comment", fmt.Sprintf(`{"account":"work","%s":"1example_test_spreadsheet_1234567890","comment_id":"c"}`, key))
		if err == nil || !strings.Contains(err.Error(), "unconfirmed") {
			t.Fatal(err)
		}
		r := onlyRequest(t, *seen)
		b, _ := json.Marshal(r.body["requests"])
		if string(b) != `[{"addCommentReply":{"commentId":"c","post":{"commentAction":"RESOLVE"}}}]` {
			t.Fatal(string(b))
		}
	}
}

func TestWorkspaceMediaAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/drive/v3/files/good":
			if r.Header.Get("Range") != "bytes=3-5" {
				t.Error("missing range")
			}
			w.Header().Set("Content-Range", "bytes 3-5/10")
			w.WriteHeader(206)
			_, _ = io.WriteString(w, "abc")
		case "/drive/v3/files/wrong":
			_, _ = io.WriteString(w, "ignored offset")
		case "/drive/v3/files/redirect":
			http.Redirect(w, r, "/forbidden", 302)
		case "/forbidden":
			t.Error("followed redirect")
		default:
			w.WriteHeader(403)
			_, _ = io.WriteString(w, `{"error":{"message":"private-data","details":[{"reason":"SERVICE_DISABLED"}]}}`)
		}
	}))
	defer srv.Close()
	m, err := google.NewManagerFromTokenSources(context.Background(), []google.AccountSource{{Alias: "work", TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "fake"})}}, option.WithEndpoint(srv.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"good", "wrong", "redirect", "denied"} {
		result, err := invoke(t, m, "google_drive_download", `{"account":"work","file_id":"`+name+`","offset":3,"length":3}`)
		if name == "good" {
			if err != nil {
				t.Fatal(err)
			}
			b := result.(map[string]any)
			if b["next_offset"] != int64(6) || b["data_base64"] != "YWJj" {
				t.Fatal(b)
			}
		} else if err == nil || strings.Contains(err.Error(), "private-data") || name == "denied" && !strings.Contains(err.Error(), "enable the API") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
