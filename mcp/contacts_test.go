package mcp_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	google "github.com/teslashibe/google-go"
	googlemcp "github.com/teslashibe/google-go/mcp"
	"github.com/teslashibe/mcptool"
)

var contactTools = map[string]string{
	"google_contacts_search":     "SearchContacts",
	"google_contacts_get":        "GetContact",
	"google_contacts_upsert":     "UpsertContact",
	"google_other_contacts_list": "ListOtherContacts",
	"google_gmail_headers":       "ListMessageHeaders",
}

// Each Contacts tool is registered once, wraps its Manager method, and names
// an account, as the Gmail tools do.
func TestContactsToolsAreRegisteredAndNameAnAccount(t *testing.T) {
	seen := map[string]int{}
	for _, tool := range (googlemcp.Provider{}).Tools() {
		want, ok := contactTools[tool.Name]
		if !ok {
			continue
		}
		seen[tool.Name]++
		if tool.WrapsMethod != want {
			t.Errorf("%s wraps %q, want %q", tool.Name, tool.WrapsMethod, want)
		}
		if !strings.Contains(fmt.Sprint(tool.InputSchema["required"]), "account") {
			t.Errorf("%s doesn't require account: %v", tool.Name, tool.InputSchema["required"])
		}
	}
	for name := range contactTools {
		if seen[name] != 1 {
			t.Errorf("%s registered %d times", name, seen[name])
		}
	}
	upsert := calendarTool(t, "google_contacts_upsert")
	props, _ := upsert.InputSchema["properties"].(map[string]any)
	for _, field := range []string{"account", "name", "emails", "label"} {
		if _, ok := props[field]; !ok {
			t.Errorf("google_contacts_upsert has no %s", field)
		}
	}
}

// The upsert tool adds the person through the People API: searches for the
// address and the name, then a new contact under My Contacts and the label.
func TestContactsUpsertTool(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		switch {
		case r.path == "/v1/people:searchContacts":
			return `{}`
		case r.path == "/v1/contactGroups" && r.method == "GET":
			return `{"contactGroups":[{"resourceName":"contactGroups/g7","name":"Camp","groupType":"USER_CONTACT_GROUP"}]}`
		case r.path == "/v1/people:createContact":
			return `{"resourceName":"people/c1","names":[{"displayName":"Sarah Lee"}],"emailAddresses":[{"value":"sarah@north.example"}],
				"memberships":[{"contactGroupMembership":{"contactGroupResourceName":"contactGroups/myContacts"}},{"contactGroupMembership":{"contactGroupResourceName":"contactGroups/g7"}}]}`
		}
		t.Errorf("unexpected %s %s", r.method, r.path)
		return `{}`
	})
	out, err := invoke(t, m, "google_contacts_upsert", `{"account":"work","name":"Sarah Lee","emails":["sarah@north.example"],"label":"Camp"}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	var res struct {
		Outcome string `json:"outcome"`
		Contact struct {
			ResourceName string   `json:"resource_name"`
			Labels       []string `json:"labels"`
		} `json:"contact"`
	}
	if err := json.Unmarshal(b, &res); err != nil || res.Outcome != "created" || res.Contact.ResourceName != "people/c1" || !slices.Equal(res.Contact.Labels, []string{"Camp"}) {
		t.Fatalf("answer %s", b)
	}
	var paths []string
	for _, r := range *seen {
		paths = append(paths, r.method+" "+r.path)
	}
	// The warm-up, the address, then the full name; no match, so a new contact.
	if !slices.Equal(paths, []string{"GET /v1/people:searchContacts", "GET /v1/people:searchContacts", "GET /v1/people:searchContacts", "GET /v1/contactGroups", "POST /v1/people:createContact"}) {
		t.Fatalf("calls %v", paths)
	}

	// Bad input is refused before Google is called, without quoting it.
	before := len(*seen)
	for _, in := range []string{`{"account":"work"}`, `{"account":"work","emails":["Sarah <secret@north.example>"]}`, `{"account":"work","emails":"secret@north.example"}`} {
		_, err := invoke(t, m, "google_contacts_upsert", in)
		var te *mcptool.Error
		if err == nil || !errors.Is(err, google.ErrInvalidInput) && !errors.As(err, &te) {
			t.Errorf("%s: %v", in, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret@") {
			t.Errorf("%s: the error quotes the address: %v", in, err)
		}
	}
	if len(*seen) != before {
		t.Fatalf("bad input reached Google: %v", (*seen)[before:])
	}
}

// The header tool reads messages in Gmail's metadata format only.
func TestGmailHeadersTool(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		if r.path == "/gmail/v1/users/me/messages" {
			return `{"messages":[{"id":"m1"}]}`
		}
		return `{"id":"m1","threadId":"t1","labelIds":["SENT"],"payload":{"headers":[{"name":"To","value":"Sarah Lee <sarah@north.example>"}]}}`
	})
	out, err := invoke(t, m, "google_gmail_headers", `{"account":"work","query":"in:sent","limit":10}`)
	if err != nil {
		t.Fatal(err)
	}
	res, ok := out.(google.MessageHeadersResult)
	if !ok || len(res.Items) != 1 || res.Items[0].To != "Sarah Lee <sarah@north.example>" {
		t.Fatalf("answer %#v", out)
	}
	if len(*seen) != 2 || (*seen)[1].query.Get("format") != "metadata" || (*seen)[0].query.Get("q") != "in:sent" || (*seen)[0].query.Get("maxResults") != "10" {
		t.Fatalf("calls %+v", *seen)
	}
}

func TestContactsSearchAndOtherContactsTools(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		switch r.path {
		case "/v1/people:searchContacts":
			if r.query.Get("query") == "" {
				return `{}`
			}
			return `{"results":[{"person":{"resourceName":"people/c2","names":[{"displayName":"Zac Brown"}],"emailAddresses":[{"value":"zac@brown.example"}]}}]}`
		case "/v1/people/c2":
			return `{"resourceName":"people/c2","names":[{"displayName":"Zac Brown"}]}`
		case "/v1/otherContacts":
			return `{"otherContacts":[{"resourceName":"otherContacts/c3","emailAddresses":[{"value":"pat@kim.example"}]}],"nextPageToken":"n2"}`
		}
		t.Errorf("unexpected %s %s", r.method, r.path)
		return `{}`
	})
	out, err := invoke(t, m, "google_contacts_search", `{"account":"work","query":"zac"}`)
	if res, ok := out.(google.ContactsResult); err != nil || !ok || len(res.Items) != 1 || res.Items[0].Name != "Zac Brown" {
		t.Fatalf("search %#v %v", out, err)
	}
	out, err = invoke(t, m, "google_contacts_get", `{"account":"work","resource_name":"people/c2"}`)
	if c, ok := out.(google.Contact); err != nil || !ok || c.Name != "Zac Brown" {
		t.Fatalf("get %#v %v", out, err)
	}
	out, err = invoke(t, m, "google_other_contacts_list", `{"account":"work","limit":5,"cursor":"n1"}`)
	if res, ok := out.(google.ContactsResult); err != nil || !ok || len(res.Items) != 1 || res.NextCursor != "n2" {
		t.Fatalf("other %#v %v", out, err)
	}
	last := (*seen)[len(*seen)-1]
	if last.query.Get("pageSize") != "5" || last.query.Get("pageToken") != "n1" {
		t.Fatalf("other query %v", last.query)
	}
}
