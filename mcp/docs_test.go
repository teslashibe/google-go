package mcp_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	google "github.com/teslashibe/google-go"
	docsapi "google.golang.org/api/docs/v1"
)

func TestDocsListThreads(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(calendarRequest) string {
		return `{"documentId":"doc","revisionId":"r1",
			"comments":[{"commentId":"c","plainTextQuote":"Friday","replies":[{"content":"Thanks"}]}],
			"suggestions":[{"suggestionId":"s","summaryText":"Replace Friday"}]}`
	})
	out, err := invoke(t, m, "google_docs_list_threads", `{"account":"work","document_id":"doc"}`)
	if err != nil {
		t.Fatal(err)
	}
	req := onlyRequest(t, *seen)
	if req.path != "/v1/documents/doc" || req.method != "GET" ||
		req.query.Get("commentsViewMode") != "COMMENTS_VIEW_MODE_INCLUDED" ||
		req.query.Get("suggestionsViewMode") != "SUGGESTIONS_INLINE" ||
		req.query.Get("includeTabsContent") != "true" {
		t.Fatalf("unexpected thread request: %+v", req)
	}
	fields := req.query.Get("fields")
	if !strings.Contains(fields, "plainTextQuote") || !strings.Contains(fields, "summaryText") ||
		strings.Contains(fields, "body") || strings.Contains(fields, "Html") {
		t.Fatalf("unexpected fields: %s", fields)
	}
	got := out.(google.DocumentThreads)
	if got.RevisionID != "r1" || got.Comments[0].PlainTextQuote != "Friday" ||
		got.Comments[0].Replies[0].Content != "Thanks" || got.Suggestions[0].SuggestionId != "s" {
		t.Fatalf("unexpected threads: %+v", got)
	}
}

func TestDocsWriteModes(t *testing.T) {
	for tool, mode := range map[string]string{"google_docs_suggest_text": "SUGGEST", "google_docs_replace_text": "EDIT"} {
		t.Run(tool, func(t *testing.T) {
			m, seen := newCalendarTestManager(t, func(calendarRequest) string {
				return `{"documentId":"doc","writeControl":{"requiredRevisionId":"r2"},
					"replies":[{"replaceAllText":{"occurrencesChanged":2}}],
					"commentUpdateState":"ALL_SAVED","suggestionResponses":[{"createdSuggestionIds":["s1","s2"]}]}`
			})
			out, err := invoke(t, m, tool, `{"account":"work","document_id":"doc","find":"Friday","replace":"Monday",
				"match_case":true,"tab_ids":["a"],"required_revision_id":"r1"}`)
			if err != nil {
				t.Fatal(err)
			}
			req := onlyRequest(t, *seen)
			if req.method != "POST" || req.path != "/v1/documents/doc:batchUpdate" {
				t.Fatalf("unexpected write: %+v", req)
			}
			var want map[string]any
			err = json.Unmarshal([]byte(`{"writeControl":{"writeMode":"`+mode+`","requiredRevisionId":"r1"},
				"requests":[{"replaceAllText":{"containsText":{"text":"Friday","matchCase":true},
				"replaceText":"Monday","tabsCriteria":{"tabIds":["a"]}}}]}`), &want)
			if err != nil || !reflect.DeepEqual(req.body, want) {
				t.Fatalf("write = %#v, want %#v: %v", req.body, want, err)
			}
			if mode == "SUGGEST" {
				got := out.(google.DocumentSuggestionResult)
				if !reflect.DeepEqual(got.SuggestionIDs, []string{"s1", "s2"}) {
					t.Fatalf("unexpected suggestion IDs: %v", got)
				}
				out = got.DocumentEditResult
			}
			if out != (google.DocumentEditResult{DocumentID: "doc", RevisionID: "r2", OccurrencesChanged: 2}) {
				t.Fatalf("unexpected edit: %+v", out)
			}
		})
	}
}

func TestDocsRejectMissingReplacement(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(calendarRequest) string { return `{}` })
	for _, tool := range []string{"google_docs_suggest_text", "google_docs_replace_text"} {
		if _, err := invoke(t, m, tool, `{"account":"work","document_id":"doc","find":"x"}`); !errors.Is(err, google.ErrInvalidInput) {
			t.Errorf("%s: %v", tool, err)
		}
	}
	if len(*seen) != 0 {
		t.Fatal("missing replacement reached Docs")
	}
}

const quoteDoc = `{"revisionId":"r1","tabs":[{"tabProperties":{"tabId":"parent"},
	"documentTab":{"body":{"content":[{"paragraph":{"elements":[{"startIndex":1,"endIndex":6,"textRun":{"content":"plan\n"}}]}}]}},
	"childTabs":[{"tabProperties":{"tabId":"child"},"documentTab":{"body":{"content":[{"table":{"tableRows":[{"tableCells":[{"content":[
		{"paragraph":{"elements":[{"startIndex":7,"endIndex":12,"textRun":{"content":"🚀 pl"}},
		{"startIndex":12,"endIndex":17,"textRun":{"content":"an 🚀"}},{"startIndex":17,"endIndex":18,"inlineObjectElement":{}},
		{"startIndex":18,"endIndex":22,"textRun":{"content":"now\n"}}]}}
	]}]}]}}]}}}]}]}`

func TestDocsCommentPinsRevisionAndUTF16Range(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		if r.method == "GET" {
			return quoteDoc
		}
		return `{"commentUpdateState":"ALL_SAVED","replies":[{"insertComment":{"commentThread":{"commentId":"c1"}}}]}`
	})
	out, err := invoke(t, m, "google_docs_comment_create", `{"account":"work","document_id":"doc","quote":"plan 🚀","content":"Ready?"}`)
	if err != nil {
		t.Fatal(err)
	}
	if out.(*docsapi.CommentThread).CommentId != "c1" || len(*seen) != 2 {
		t.Fatalf("result %v; requests %v", out, *seen)
	}
	read, write := (*seen)[0], (*seen)[1]
	if read.query.Get("includeTabsContent") != "true" || read.query.Get("suggestionsViewMode") != "SUGGESTIONS_INLINE" ||
		write.method != "POST" || write.path != "/v1/documents/doc:batchUpdate" {
		t.Fatalf("unexpected calls: %+v", *seen)
	}
	var want map[string]any
	err = json.Unmarshal([]byte(`{"writeControl":{"requiredRevisionId":"r1"},"requests":[{"insertComment":{
		"content":"Ready?","range":{"tabId":"child","startIndex":10,"endIndex":17}}}]}`), &want)
	if err != nil || !reflect.DeepEqual(write.body, want) {
		t.Fatalf("write = %#v, want %#v: %v", write.body, want, err)
	}
}

func TestDocsCommentRequiresUniqueMatchAndRevision(t *testing.T) {
	for _, tc := range []struct{ quote, doc, message string }{
		{"plan", quoteDoc, "more than once"},
		{"🚀now", quoteDoc, "not found"},
		{"missing", quoteDoc, "not found"},
		{"plan", `{}`, "revision ID"},
	} {
		m, seen := newCalendarTestManager(t, func(calendarRequest) string { return tc.doc })
		_, err := invoke(t, m, "google_docs_comment_create", `{"account":"work","document_id":"doc","quote":"`+tc.quote+`","content":"Check"}`)
		if err == nil || !strings.Contains(err.Error(), tc.message) || onlyRequest(t, *seen).method != "GET" {
			t.Errorf("%q: err = %v, requests = %v", tc.quote, err, *seen)
		}
	}
}

func TestDocsReviewPartialFailureNeverRetries(t *testing.T) {
	for _, tc := range []struct {
		tool, input string
		calls       int
	}{
		{"google_docs_suggest_text", `{"account":"work","document_id":"doc","find":"x","replace":""}`, 1},
		{"google_docs_comment_create", `{"account":"work","document_id":"doc","quote":"plan","tab_id":"child","content":"Check"}`, 2},
	} {
		m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
			if r.method == "GET" {
				return quoteDoc
			}
			return `{"commentUpdateState":"ALL_FAILED_UNKNOWN_REASON"}`
		})
		_, err := invoke(t, m, tc.tool, tc.input)
		if err == nil || !strings.Contains(err.Error(), "before retrying") || len(*seen) != tc.calls {
			t.Fatalf("%s: err = %v, requests = %v", tc.tool, err, *seen)
		}
	}
}
