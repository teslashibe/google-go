package google

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	peopleapi "google.golang.org/api/people/v1"
)

// fakePeople is the People API (and Gmail's message list and metadata read)
// over one account's contacts, kept as Google keeps them: each contact has a
// CONTACT source with an etag, and may carry fields from the person's own
// Google profile, which the contact doesn't hold itself.
type fakePeople struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	n        int
	people   map[string]*peopleapi.Person
	groups   []*peopleapi.ContactGroup
	other    []*peopleapi.Person
	calls    []string                    // "METHOD path?query"
	bodies   map[string][]map[string]any // path -> request bodies
	limited  map[string]int              // path -> 429s still to answer
	stale    int                         // updates still to refuse as stale
	conflict bool                        // the next label made is made by someone else first (409)
	denied   map[string]bool             // Gmail message ids answered 401
	messages map[string]string           // Gmail message id -> its metadata JSON
}

func newFakePeople(t *testing.T) (*fakePeople, *Manager) {
	t.Helper()
	f := &fakePeople{t: t, people: map[string]*peopleapi.Person{}, bodies: map[string][]map[string]any{}, limited: map[string]int{}, messages: map[string]string{}, denied: map[string]bool{},
		groups: []*peopleapi.ContactGroup{{ResourceName: "contactGroups/myContacts", Name: "myContacts", GroupType: "SYSTEM_CONTACT_GROUP"}, {ResourceName: "contactGroups/starred", Name: "starred", GroupType: "SYSTEM_CONTACT_GROUP"}}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	m, err := NewManagerFromTokenSources(context.Background(), []AccountSource{{
		Alias: "work", Email: "owner@example.com",
		TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test-access", TokenType: "Bearer"}),
	}}, option.WithEndpoint(f.srv.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	return f, m
}

// add stores a contact: emails are the contact's own; profile are the
// person's Google profile's, which Google shows on the contact too.
func (f *fakePeople) add(name string, emails, profile []string, groups ...string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	rn := fmt.Sprintf("people/c%d", f.n)
	p := &peopleapi.Person{ResourceName: rn, Etag: "etag-1", Metadata: &peopleapi.PersonMetadata{Sources: []*peopleapi.Source{{Type: "CONTACT", Id: fmt.Sprint(f.n), Etag: "etag-1"}}}}
	if name != "" {
		p.Names = []*peopleapi.Name{{DisplayName: name, UnstructuredName: name, Metadata: &peopleapi.FieldMetadata{Primary: true, Source: &peopleapi.Source{Type: "CONTACT"}}}}
	}
	for _, e := range emails {
		p.EmailAddresses = append(p.EmailAddresses, &peopleapi.EmailAddress{Value: e, Type: "work", FormattedType: "Work", Metadata: &peopleapi.FieldMetadata{Source: &peopleapi.Source{Type: "CONTACT"}}})
	}
	for _, e := range profile {
		p.EmailAddresses = append(p.EmailAddresses, &peopleapi.EmailAddress{Value: e, Metadata: &peopleapi.FieldMetadata{Source: &peopleapi.Source{Type: "PROFILE"}}})
	}
	p.Memberships = []*peopleapi.Membership{{ContactGroupMembership: &peopleapi.ContactGroupMembership{ContactGroupResourceName: "contactGroups/myContacts"}}}
	for _, g := range groups {
		p.Memberships = append(p.Memberships, &peopleapi.Membership{ContactGroupMembership: &peopleapi.ContactGroupMembership{ContactGroupResourceName: g}})
	}
	f.people[rn] = p
	return rn
}

func (f *fakePeople) addGroup(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	rn := fmt.Sprintf("contactGroups/g%d", len(f.groups)+1)
	f.groups = append(f.groups, &peopleapi.ContactGroup{ResourceName: rn, Name: name, FormattedName: name, GroupType: "USER_CONTACT_GROUP"})
	return rn
}

func (f *fakePeople) person(rn string) *peopleapi.Person {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.people[rn]
}

func (f *fakePeople) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// writes are the calls that change something.
func (f *fakePeople) writes() []string {
	var out []string
	for _, c := range f.called() {
		if !strings.HasPrefix(c, "GET ") {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakePeople) count(prefix string) int {
	n := 0
	for _, c := range f.called() {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakePeople) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	p, q := r.URL.Path, r.URL.Query()
	f.calls = append(f.calls, r.Method+" "+p+"?"+q.Encode())
	var body map[string]any
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		if err := json.Unmarshal(b, &body); err != nil {
			f.t.Errorf("%s %s: body isn't JSON: %v", r.Method, p, err)
		}
		f.bodies[p] = append(f.bodies[p], body)
	}
	if n := f.limited[p]; n > 0 {
		f.limited[p] = n - 1
		if n%2 == 0 {
			w.WriteHeader(http.StatusForbidden) // Gmail's way
			io.WriteString(w, `{"error":{"code":403,"message":"Rate Limit Exceeded","errors":[{"reason":"rateLimitExceeded"}]}}`)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"code":429,"message":"Quota exceeded","status":"RESOURCE_EXHAUSTED"}}`)
		return
	}
	write := func(v any) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			f.t.Errorf("encode: %v", err)
		}
	}
	switch {
	case p == "/v1/people:searchContacts" && r.Method == http.MethodGet:
		query := strings.ToLower(q.Get("query"))
		res := &peopleapi.SearchResponse{}
		if query != "" {
			for _, rn := range f.sorted() {
				if matches(f.people[rn], query) {
					// Search reads the contact source only: no profile fields.
					own := *f.people[rn]
					own.EmailAddresses = nil
					for _, e := range f.people[rn].EmailAddresses {
						if contactSourced(e.Metadata) {
							own.EmailAddresses = append(own.EmailAddresses, e)
						}
					}
					res.Results = append(res.Results, &peopleapi.SearchResult{Person: &own})
				}
			}
		}
		write(res)
	case p == "/v1/people:createContact" && r.Method == http.MethodPost:
		var in peopleapi.Person
		remarshal(f.t, body, &in)
		if !inGroup(&in, "contactGroups/myContacts") {
			f.t.Errorf("a contact made outside My Contacts: %v", body)
		}
		f.n++
		in.ResourceName, in.Etag = fmt.Sprintf("people/c%d", f.n), "etag-1"
		in.Metadata = &peopleapi.PersonMetadata{Sources: []*peopleapi.Source{{Type: "CONTACT", Etag: "etag-1"}}}
		for _, n := range in.Names {
			n.DisplayName = n.UnstructuredName
		}
		f.people[in.ResourceName] = &in
		write(&in)
	case strings.HasSuffix(p, ":updateContact") && r.Method == http.MethodPatch:
		rn := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/"), ":updateContact")
		cur := f.people[rn]
		var in peopleapi.Person
		remarshal(f.t, body, &in)
		sourceEtag := ""
		if in.Metadata != nil && len(in.Metadata.Sources) > 0 {
			sourceEtag = in.Metadata.Sources[0].Etag
		}
		if f.stale > 0 || sourceEtag != cur.Metadata.Sources[0].Etag {
			if f.stale > 0 {
				f.stale--
				cur.Etag += "x" // someone else changed it
				cur.Metadata.Sources[0].Etag = cur.Etag
			}
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"code":400,"message":"Request person.etag is different than the current person.etag.","status":"FAILED_PRECONDITION","errors":[{"reason":"failedPrecondition"}]}}`)
			return
		}
		if q.Get("updatePersonFields") != "emailAddresses" {
			f.t.Errorf("updatePersonFields = %q", q.Get("updatePersonFields"))
		}
		var keep []*peopleapi.EmailAddress
		for _, e := range cur.EmailAddresses {
			if e.Metadata != nil && e.Metadata.Source != nil && e.Metadata.Source.Type == "PROFILE" {
				keep = append(keep, e)
			}
		}
		for _, e := range in.EmailAddresses {
			e.Metadata = &peopleapi.FieldMetadata{Source: &peopleapi.Source{Type: "CONTACT"}}
			keep = append(keep, e)
		}
		cur.EmailAddresses = keep
		cur.Etag += "+"
		cur.Metadata.Sources[0].Etag = cur.Etag
		write(cur)
	case strings.HasPrefix(p, "/v1/people/c") && r.Method == http.MethodGet:
		cur, ok := f.people[strings.TrimPrefix(p, "/v1/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"code":404,"message":"Requested entity was not found."}}`)
			return
		}
		write(cur)
	case p == "/v1/contactGroups" && r.Method == http.MethodGet:
		write(&peopleapi.ListContactGroupsResponse{ContactGroups: f.groups})
	case p == "/v1/contactGroups" && r.Method == http.MethodPost:
		var in peopleapi.CreateContactGroupRequest
		remarshal(f.t, body, &in)
		if f.conflict {
			f.conflict = false
			f.groups = append(f.groups, &peopleapi.ContactGroup{ResourceName: fmt.Sprintf("contactGroups/g%d", len(f.groups)+1), Name: in.ContactGroup.Name, GroupType: "USER_CONTACT_GROUP"})
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":{"code":409,"message":"Contact group with the given name already exists.","status":"ALREADY_EXISTS"}}`)
			return
		}
		g := &peopleapi.ContactGroup{ResourceName: fmt.Sprintf("contactGroups/g%d", len(f.groups)+1), Name: in.ContactGroup.Name, GroupType: "USER_CONTACT_GROUP"}
		f.groups = append(f.groups, g)
		write(g)
	case strings.HasSuffix(p, "/members:modify") && r.Method == http.MethodPost:
		group := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/"), "/members:modify")
		var in peopleapi.ModifyContactGroupMembersRequest
		remarshal(f.t, body, &in)
		for _, rn := range in.ResourceNamesToAdd {
			cur := f.people[rn]
			cur.Memberships = append(cur.Memberships, &peopleapi.Membership{ContactGroupMembership: &peopleapi.ContactGroupMembership{ContactGroupResourceName: group}})
		}
		write(&peopleapi.ModifyContactGroupMembersResponse{})
	case p == "/v1/otherContacts" && r.Method == http.MethodGet:
		res := &peopleapi.ListOtherContactsResponse{OtherContacts: f.other}
		if q.Get("pageToken") == "" {
			res.NextPageToken = "other-next"
		}
		write(res)
	case p == "/gmail/v1/users/me/messages" && r.Method == http.MethodGet:
		var ids []map[string]string
		for _, id := range slices.Sorted(mapKeys(f.messages)) {
			ids = append(ids, map[string]string{"id": id, "threadId": "t-" + id})
		}
		write(map[string]any{"messages": ids, "nextPageToken": "mail-next"})
	case strings.HasPrefix(p, "/gmail/v1/users/me/messages/") && r.Method == http.MethodGet:
		id := strings.TrimPrefix(p, "/gmail/v1/users/me/messages/")
		if f.denied[id] {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"code":401,"message":"Request had invalid authentication credentials."}}`)
			return
		}
		raw, ok := f.messages[id]
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"error":{"code":500,"message":"Backend Error"}}`)
			return
		}
		io.WriteString(w, raw)
	default:
		f.t.Errorf("fake People: unexpected %s %s", r.Method, r.URL.RequestURI())
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakePeople) sorted() []string { return slices.Sorted(mapKeys(f.people)) }

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// matches is Google's search: the start of a name, a word of it, or an email.
func matches(p *peopleapi.Person, query string) bool {
	for _, n := range p.Names {
		words := strings.Fields(strings.ToLower(n.DisplayName))
		if strings.HasPrefix(strings.Join(words, " "), strings.Join(strings.Fields(query), " ")) {
			return true
		}
		for _, w := range words {
			if strings.HasPrefix(w, query) {
				return true
			}
		}
	}
	for _, e := range p.EmailAddresses {
		if strings.HasPrefix(strings.ToLower(e.Value), query) {
			return true
		}
	}
	return false
}

func remarshal(t *testing.T, in map[string]any, out any) {
	t.Helper()
	b, _ := json.Marshal(in)
	if err := json.Unmarshal(b, out); err != nil {
		t.Fatalf("remarshal: %v", err)
	}
}

func emailsOf(p *peopleapi.Person) []string {
	var out []string
	for _, e := range p.EmailAddresses {
		out = append(out, e.Value)
	}
	return out
}

func fastWaits(t *testing.T, waits ...time.Duration) {
	t.Helper()
	old := rateLimitWaits
	rateLimitWaits = waits
	t.Cleanup(func() { rateLimitWaits = old })
}

func TestDefaultScopesIncludeContacts(t *testing.T) {
	for _, want := range ContactsScopes() {
		if !slices.Contains(DefaultGoogleScopes(), want) {
			t.Errorf("default scopes lack %s", want)
		}
	}
	if !slices.Equal(ContactsScopes(), []string{"https://www.googleapis.com/auth/contacts", "https://www.googleapis.com/auth/contacts.other.readonly"}) {
		t.Errorf("ContactsScopes() = %v", ContactsScopes())
	}
}

// A search first sends the empty query Google asks for, then the query, and
// answers each contact's name, addresses and labels by name.
func TestSearchContacts(t *testing.T) {
	f, m := newFakePeople(t)
	camp := f.addGroup("Camp")
	sarah := f.add("Sarah Lee", []string{"sarah@north.example"}, []string{"sarah.lee@home.example"}, camp)
	f.add("Sam Ortiz", []string{"sam@acme.example"}, nil)

	res, err := m.SearchContacts(context.Background(), "work", " sarah ", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("items %+v", res.Items)
	}
	got := res.Items[0]
	if got.ResourceName != sarah || got.Name != "Sarah Lee" || !slices.Equal(got.Emails, []string{"sarah@north.example"}) || !slices.Equal(got.Labels, []string{"Camp"}) {
		t.Fatalf("contact %+v", got)
	}
	calls := f.called()
	if len(calls) != 3 || !strings.Contains(calls[0], "query=&") || !strings.Contains(calls[1], "query=sarah") || !strings.Contains(calls[1], "pageSize=10") || !strings.Contains(calls[1], "readMask=names%2CemailAddresses%2Cmemberships%2Cmetadata") || !strings.HasPrefix(calls[2], "GET /v1/contactGroups") {
		t.Fatalf("calls %v", calls)
	}
	if _, err := m.SearchContacts(context.Background(), "work", "s", 99); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.called()[4], "pageSize=30") {
		t.Fatalf("limit not capped: %v", f.called()[4])
	}
	for _, bad := range []string{"", "  ", strings.Repeat("a", 201), "a\nb"} {
		if _, err := m.SearchContacts(context.Background(), "work", bad, 5); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("query %q: %v", bad, err)
		}
	}
	if _, err := m.SearchContacts(context.Background(), "personal", "sarah", 5); !errors.Is(err, ErrAccountNotFound) {
		t.Errorf("unknown account: %v", err)
	}
}

func TestGetContact(t *testing.T) {
	f, m := newFakePeople(t)
	rn := f.add("Zac Brown", []string{"zac@brown.example"}, nil)
	c, err := m.GetContact(context.Background(), "owner@example.com", rn)
	if err != nil || c.Name != "Zac Brown" || !slices.Equal(c.Emails, []string{"zac@brown.example"}) || len(c.Labels) != 0 {
		t.Fatalf("contact %+v %v", c, err)
	}
	for _, bad := range []string{"", "c1", "people/", "people/c1/x", "otherContacts/c1", "people/c1?x=1", "people/me", "people/104589"} {
		if _, err := m.GetContact(context.Background(), "work", bad); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if n := len(f.called()); n != 1 {
		t.Fatalf("a bad resource name reached Google: %v", f.called())
	}
}

// A person with no contact is made under My Contacts and the label, which is
// made the first time; the next person goes into the same label.
func TestUpsertCreatesAContact(t *testing.T) {
	f, m := newFakePeople(t)
	ctx := context.Background()
	res, err := m.UpsertContact(ctx, "work", UpsertContactRequest{Name: "  Sarah   Lee ", Emails: []string{"Sarah@North.example", "sarah@north.example"}, Label: "Camp"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != ContactCreated || !res.LabelCreated || !res.LabelAdded || res.Contact == nil || res.Contact.Name != "Sarah Lee" ||
		!slices.Equal(res.Contact.Emails, []string{"sarah@north.example"}) || !slices.Equal(res.Contact.Labels, []string{"Camp"}) || !slices.Equal(res.AddedEmails, []string{"sarah@north.example"}) {
		t.Fatalf("result %+v contact %+v", res, res.Contact)
	}
	created := f.bodies["/v1/people:createContact"][0]
	b, _ := json.Marshal(created)
	if !strings.Contains(string(b), `"unstructuredName":"Sarah Lee"`) || !strings.Contains(string(b), `"contactGroupResourceName":"contactGroups/myContacts"`) || !strings.Contains(string(b), `"contactGroupResourceName":"contactGroups/g3"`) {
		t.Fatalf("create body %s", b)
	}
	if f.count("POST /v1/contactGroups?") != 1 {
		t.Fatalf("label not made once: %v", f.called())
	}

	res, err = m.UpsertContact(ctx, "work", UpsertContactRequest{Name: "Zac", Emails: []string{"zac@brown.example"}, Label: "camp"})
	if err != nil || res.Outcome != ContactCreated || res.LabelCreated || !slices.Equal(res.Contact.Labels, []string{"Camp"}) {
		t.Fatalf("second: %+v %v", res, err)
	}
	if f.count("POST /v1/contactGroups?") != 1 {
		t.Fatalf("the label was made twice: %v", f.called())
	}
	// No label, no name: an address only.
	res, err = m.UpsertContact(ctx, "work", UpsertContactRequest{Emails: []string{"ops@acme.example"}})
	if err != nil || res.Outcome != ContactCreated || res.Contact.Name != "" || res.LabelAdded {
		t.Fatalf("bare: %+v %v", res, err)
	}
	if b, _ := json.Marshal(f.bodies["/v1/people:createContact"][2]); strings.Contains(string(b), "names") || strings.Count(string(b), "contactGroupResourceName") != 1 {
		t.Fatalf("bare create body %s", b)
	}
}

// D2: an existing contact gains only a missing address and the label. Every
// address it holds is sent back as it was, its name is never sent, and an
// address from the person's own profile isn't copied into the contact.
func TestUpsertFillsInWithoutRenamingOrRemoving(t *testing.T) {
	f, m := newFakePeople(t)
	rn := f.add("Sarah Lee", []string{"sarah@north.example", "sarah@old.example"}, []string{"sarah.lee@home.example"})
	res, err := m.UpsertContact(context.Background(), "work", UpsertContactRequest{Name: "S. Lee (North)", Emails: []string{"sarah@north.example", "slee@north.example", "sarah.lee@home.example"}, Label: "Camp"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != ContactUpdated || res.MatchedBy != "email" || !slices.Equal(res.AddedEmails, []string{"slee@north.example"}) || !res.LabelAdded || !res.LabelCreated {
		t.Fatalf("result %+v", res)
	}
	if res.Contact.Name != "Sarah Lee" || !slices.Equal(res.Contact.Labels, []string{"Camp"}) {
		t.Fatalf("contact %+v", res.Contact)
	}
	updates := f.bodies["/v1/"+rn+":updateContact"]
	if len(updates) != 1 {
		t.Fatalf("updates %v", updates)
	}
	var sent peopleapi.Person
	remarshal(t, updates[0], &sent)
	if sent.Etag != "etag-1" || len(sent.Names) != 0 || sent.Metadata == nil || len(sent.Metadata.Sources) != 1 {
		t.Fatalf("update body %+v", updates[0])
	}
	if got := emailsOf(&sent); !slices.Equal(got, []string{"sarah@north.example", "sarah@old.example", "slee@north.example"}) {
		t.Fatalf("sent addresses %v", got)
	}
	if sent.EmailAddresses[0].Type != "work" || sent.EmailAddresses[0].FormattedType != "Work" {
		t.Fatalf("an existing address was changed: %+v", sent.EmailAddresses[0])
	}
	p := f.person(rn)
	if p.Names[0].DisplayName != "Sarah Lee" || !inGroup(p, "contactGroups/g3") || len(p.EmailAddresses) != 4 {
		t.Fatalf("stored %+v", p)
	}
	for _, w := range f.writes() {
		if strings.Contains(w, "delete") || strings.Contains(w, "DELETE") {
			t.Fatalf("something was deleted: %v", w)
		}
	}

	// Again: nothing is missing, so nothing is written.
	before := len(f.writes())
	res, err = m.UpsertContact(context.Background(), "work", UpsertContactRequest{Name: "Someone Else", Emails: []string{"SLEE@north.example"}, Label: "Camp"})
	if err != nil || res.Outcome != ContactUnchanged || len(res.AddedEmails) != 0 || res.LabelAdded {
		t.Fatalf("again: %+v %v", res, err)
	}
	if len(f.writes()) != before {
		t.Fatalf("an unchanged upsert wrote: %v", f.writes()[before:])
	}
}

// With no contact holding an address, a full name finds the one contact by
// that name; one word never does, and two contacts by the name write nothing.
func TestUpsertMatchesByFullName(t *testing.T) {
	f, m := newFakePeople(t)
	ctx := context.Background()
	zac := f.add("Zac Brown", nil, nil)
	f.add("Sam", []string{"sam@one.example"}, nil)
	f.add("Chris Smith", []string{"chris@one.example"}, nil)
	f.add("chris  smith", []string{"chris@two.example"}, nil)

	res, err := m.UpsertContact(ctx, "work", UpsertContactRequest{Name: "zac brown", Emails: []string{"zac@brown.example"}})
	if err != nil || res.Outcome != ContactUpdated || res.MatchedBy != "name" || res.Contact.ResourceName != zac || !slices.Equal(res.Contact.Emails, []string{"zac@brown.example"}) {
		t.Fatalf("zac: %+v %v", res, err)
	}
	res, err = m.UpsertContact(ctx, "work", UpsertContactRequest{Name: "Sam", Emails: []string{"sam@two.example"}})
	if err != nil || res.Outcome != ContactCreated {
		t.Fatalf("one word matched: %+v %v", res, err)
	}
	before := len(f.writes())
	res, err = m.UpsertContact(ctx, "work", UpsertContactRequest{Name: "Chris Smith", Emails: []string{"chris@three.example"}, Label: "Camp"})
	if err != nil || res.Outcome != ContactAmbiguous || len(res.Candidates) != 2 || res.Contact != nil {
		t.Fatalf("two by name: %+v %v", res, err)
	}
	// Two contacts each holding one of the addresses: ambiguous too.
	res, err = m.UpsertContact(ctx, "work", UpsertContactRequest{Emails: []string{"chris@one.example", "chris@two.example"}, Label: "Camp"})
	if err != nil || res.Outcome != ContactAmbiguous || res.MatchedBy != "email" || len(res.Candidates) != 2 {
		t.Fatalf("two by email: %+v %v", res, err)
	}
	if len(f.writes()) != before {
		t.Fatalf("an ambiguous upsert wrote: %v", f.writes()[before:])
	}
}

// A contact that changed between the read and the update is read again and
// updated once more, keeping whatever the other change added.
func TestUpsertRetriesAStaleContact(t *testing.T) {
	f, m := newFakePeople(t)
	rn := f.add("Sarah Lee", []string{"sarah@north.example"}, nil)
	f.stale = 1
	res, err := m.UpsertContact(context.Background(), "work", UpsertContactRequest{Emails: []string{"sarah@north.example", "slee@north.example"}})
	if err != nil || res.Outcome != ContactUpdated {
		t.Fatalf("%+v %v", res, err)
	}
	if n := len(f.bodies["/v1/"+rn+":updateContact"]); n != 2 {
		t.Fatalf("updates: %d", n)
	}
	f.stale = 2
	if _, err := m.UpsertContact(context.Background(), "work", UpsertContactRequest{Emails: []string{"sarah@north.example", "third@north.example"}}); err == nil {
		t.Fatal("a contact stale twice was written")
	}
}

func TestUpsertRefusesBadInputBeforeGoogle(t *testing.T) {
	f, m := newFakePeople(t)
	many := make([]string, 11)
	for i := range many {
		many[i] = fmt.Sprintf("p%d@x.example", i)
	}
	for name, req := range map[string]UpsertContactRequest{
		"no emails":       {Name: "Sarah Lee"},
		"eleven emails":   {Emails: many},
		"a display name":  {Emails: []string{"Sarah Lee <secret@north.example>"}},
		"not an address":  {Emails: []string{"secret-north"}},
		"a system label":  {Emails: []string{"secret@north.example"}, Label: "My Contacts"},
		"a control char":  {Name: "Sarah\x00Lee", Emails: []string{"secret@north.example"}},
		"a long name":     {Name: strings.Repeat("n", 201), Emails: []string{"secret@north.example"}},
		"a long label":    {Emails: []string{"secret@north.example"}, Label: strings.Repeat("l", 101)},
		"a starred label": {Emails: []string{"secret@north.example"}, Label: "starred"},
	} {
		_, err := m.UpsertContact(context.Background(), "work", req)
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && (strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "Sarah")) {
			t.Errorf("%s: the error quotes the input: %v", name, err)
		}
	}
	if calls := f.called(); len(calls) != 0 {
		t.Fatalf("Google was called: %v", calls)
	}
}

func TestListOtherContacts(t *testing.T) {
	f, m := newFakePeople(t)
	f.other = []*peopleapi.Person{{ResourceName: "otherContacts/c9", Names: []*peopleapi.Name{{DisplayName: "Pat Kim"}}, EmailAddresses: []*peopleapi.EmailAddress{{Value: "pat@kim.example"}}}}
	res, err := m.ListOtherContacts(context.Background(), "work", 0, "")
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "Pat Kim" || res.Items[0].Emails[0] != "pat@kim.example" || res.NextCursor != "other-next" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := m.ListOtherContacts(context.Background(), "work", 5000, "other-next"); err != nil {
		t.Fatal(err)
	}
	calls := f.called()
	if !strings.Contains(calls[0], "pageSize=100") || !strings.Contains(calls[0], "readMask=names%2CemailAddresses") || !strings.Contains(calls[1], "pageSize=1000") || !strings.Contains(calls[1], "pageToken=other-next") {
		t.Fatalf("calls %v", calls)
	}
}

// A call Google refuses for its rate limit is tried again after a wait, up to
// the last wait; then, or when the wait would pass the call's deadline, the
// refusal is answered.
func TestContactsBackOffOnRateLimits(t *testing.T) {
	fastWaits(t, time.Millisecond, time.Millisecond)
	f, m := newFakePeople(t)
	f.add("Sarah Lee", []string{"sarah@north.example"}, nil)
	f.limited["/v1/people:searchContacts"] = 2
	if res, err := m.SearchContacts(context.Background(), "work", "sarah", 5); err != nil || len(res.Items) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if n := f.count("GET /v1/people:searchContacts"); n != 4 {
		t.Fatalf("search calls %d, want 2 refused, the warm-up, the search", n)
	}
	f.limited["/v1/people:createContact"] = 3
	_, err := m.UpsertContact(context.Background(), "work", UpsertContactRequest{Emails: []string{"new@x.example"}})
	var gerr *googleapi.Error
	if !errors.As(err, &gerr) || gerr.Code != http.StatusTooManyRequests {
		t.Fatalf("after the last wait: %v", err)
	}
	if f.count("POST /v1/people:createContact") != 3 {
		t.Fatalf("create tries: %v", f.called())
	}

	fastWaits(t, time.Hour)
	f.limited["/v1/otherContacts"] = 1
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := m.ListOtherContacts(ctx, "work", 1, ""); !errors.As(err, &gerr) || gerr.Code != http.StatusTooManyRequests || time.Since(start) > time.Second {
		t.Fatalf("a wait past the deadline was taken: %v after %v", err, time.Since(start))
	}
}

func TestRetryAfter(t *testing.T) {
	h := http.Header{}
	h.Set("Retry-After", "7")
	if got := retryAfter(&googleapi.Error{Code: 429, Header: h}, time.Second); got != 7*time.Second {
		t.Errorf("Retry-After 7: %v", got)
	}
	h.Set("Retry-After", "3600")
	if got := retryAfter(&googleapi.Error{Code: 429, Header: h}, time.Second); got != maxRetryAfter {
		t.Errorf("Retry-After 3600: %v", got)
	}
	if got := retryAfter(&googleapi.Error{Code: 429}, 2*time.Second); got != 2*time.Second {
		t.Errorf("none: %v", got)
	}
	if !rateLimited(&googleapi.Error{Code: 403, Errors: []googleapi.ErrorItem{{Reason: "userRateLimitExceeded"}}}) || rateLimited(&googleapi.Error{Code: 403}) || rateLimited(errors.New("x")) {
		t.Error("rateLimited")
	}
}

// The header read asks Gmail for the metadata format and the named headers
// only, with no snippet; a message Gmail doesn't answer is counted, not
// fatal.
func TestListMessageHeaders(t *testing.T) {
	fastWaits(t, time.Millisecond)
	f, m := newFakePeople(t)
	f.messages["m1"] = `{"id":"m1","threadId":"t1","internalDate":"1700000000000","labelIds":["SENT"],"payload":{"headers":[
		{"name":"From","value":"Owner <owner@example.com>"},{"name":"To","value":"Sarah Lee <sarah@north.example>"},
		{"name":"To","value":"zac@brown.example"},{"name":"CC","value":"\"Kim, Pat\" <pat@kim.example>"},{"name":"Date","value":"Tue, 1 Dec 2026 10:00:00 +0000"}]}}`
	f.messages["m2"] = `{"id":"m2","threadId":"t2","labelIds":["INBOX"],"payload":{"headers":[
		{"name":"From","value":"News <news@list.example>"},{"name":"List-Id","value":"<news.list.example>"},
		{"name":"List-Unsubscribe","value":"<https://list.example/u?token=secret>"},{"name":"precedence","value":"bulk"},{"name":"Auto-Submitted","value":"auto-generated"}]}}`
	f.messages["m3"] = `{"error":` // an answer that can't be read: the message is skipped
	f.limited["/gmail/v1/users/me/messages/m1"] = 1
	res, err := m.ListMessageHeaders(context.Background(), "work", "in:sent after:2025/12/01", 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || res.Skipped != 1 || res.NextCursor != "mail-next" {
		t.Fatalf("result %+v", res)
	}
	sent, news := res.Items[0], res.Items[1]
	if sent.ID != "m1" || sent.To != "Sarah Lee <sarah@north.example>, zac@brown.example" || sent.Cc != `"Kim, Pat" <pat@kim.example>` || sent.From != "Owner <owner@example.com>" ||
		!slices.Equal(sent.LabelIDs, []string{"SENT"}) || sent.InternalDate != 1700000000000 || sent.ListUnsubscribe {
		t.Fatalf("sent %+v", sent)
	}
	if news.ListID != "<news.list.example>" || !news.ListUnsubscribe || news.Precedence != "bulk" || news.AutoSubmitted != "auto-generated" {
		t.Fatalf("news %+v", news)
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "token=secret") || strings.Contains(string(b), "snippet") {
		t.Fatalf("answer %s", b)
	}
	for _, c := range f.called() {
		u, _ := url.Parse("http://x" + strings.SplitN(c, " ", 2)[1])
		q := u.Query()
		switch {
		case u.Path == "/gmail/v1/users/me/messages":
			if q.Get("q") != "in:sent after:2025/12/01" || q.Get("maxResults") != "50" {
				t.Errorf("list %s", c)
			}
		default:
			if q.Get("format") != "metadata" || !slices.Equal(q["metadataHeaders"], headerNames) || q.Get("fields") != "id,threadId,internalDate,labelIds,payload/headers" {
				t.Errorf("get %s", c)
			}
		}
	}
	if f.count("GET /gmail/v1/users/me/messages/m1") != 2 {
		t.Fatalf("m1 not tried again after its 429: %v", f.called())
	}
}

// The People client follows the account's token source: Google sees the
// account's own bearer token.
func TestContactsUseTheAccountsToken(t *testing.T) {
	var auth []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	m, err := NewManagerFromTokenSources(context.Background(), []AccountSource{
		{Alias: "a", TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "token-a", TokenType: "Bearer"})},
		{Alias: "b", TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "token-b", TokenType: "Bearer"})},
	}, option.WithEndpoint(srv.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ListOtherContacts(context.Background(), "b", 1, ""); err != nil {
		t.Fatal(err)
	}
	if len(auth) != 1 || auth[0] != "Bearer token-b" {
		t.Fatalf("auth %v", auth)
	}
}

// Without an endpoint override the People client calls Google's own host;
// with one (a test server's), it calls that.
func TestPeopleEndpoint(t *testing.T) {
	src := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "x"})
	m, err := NewManagerFromTokenSources(context.Background(), []AccountSource{{Alias: "a", TokenSource: src}})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := m.Resolve("a")
	svc, err := c.people(context.Background())
	if err != nil || svc.BasePath != "https://people.googleapis.com/" {
		t.Fatalf("default base %q %v", svc.BasePath, err)
	}
	m, _ = NewManagerFromTokenSources(context.Background(), []AccountSource{{Alias: "a", TokenSource: src}}, option.WithEndpoint("http://127.0.0.1:9/"))
	c, _ = m.Resolve("a")
	if svc, err = c.people(context.Background()); err != nil || svc.BasePath != "http://127.0.0.1:9/" {
		t.Fatalf("override base %q %v", svc.BasePath, err)
	}
}

// A namesake is the same person only when its contact holds no address yet,
// or one at the same company's domain; a namesake elsewhere, or on a
// free-mail domain, writes nothing.
func TestUpsertNamesakeElsewhereWritesNothing(t *testing.T) {
	f, m := newFakePeople(t)
	ctx := context.Background()
	f.add("Chris Smith", []string{"chris@oldco.example"}, nil)
	f.add("Dana Park", []string{"dana.park@gmail.com"}, nil)
	sarah := f.add("Sarah Lee", []string{"sarah@north.example"}, nil)
	before := len(f.writes())
	for _, req := range []UpsertContactRequest{
		{Name: "Chris Smith", Emails: []string{"chris@newco.example"}},
		{Name: "Dana Park", Emails: []string{"dpark@gmail.com"}},
	} {
		res, err := m.UpsertContact(ctx, "work", req)
		if err != nil || res.Outcome != ContactAmbiguous || res.MatchedBy != "name" || len(res.Candidates) != 1 || res.Contact != nil {
			t.Fatalf("%s: %+v %v", req.Name, res, err)
		}
	}
	if len(f.writes()) != before {
		t.Fatalf("a namesake elsewhere was written: %v", f.writes()[before:])
	}
	res, err := m.UpsertContact(ctx, "work", UpsertContactRequest{Name: "Sarah Lee", Emails: []string{"slee@north.example"}})
	if err != nil || res.Outcome != ContactUpdated || res.MatchedBy != "name" || res.Contact.ResourceName != sarah {
		t.Fatalf("same company: %+v %v", res, err)
	}
}

// An address the contact shows from the person's own profile counts as one
// it has: nothing is written.
func TestUpsertProfileAddressIsThere(t *testing.T) {
	f, m := newFakePeople(t)
	camp := f.addGroup("Camp")
	f.add("Sarah Lee", []string{"sarah@north.example"}, []string{"sarah.lee@home.example"}, camp)
	res, err := m.UpsertContact(context.Background(), "work", UpsertContactRequest{Emails: []string{"sarah@north.example", "sarah.lee@home.example"}, Label: "Camp"})
	if err != nil || res.Outcome != ContactUnchanged {
		t.Fatalf("%+v %v", res, err)
	}
	if w := f.writes(); len(w) != 0 {
		t.Fatalf("writes %v", w)
	}
}

// A label someone else made between the read and the create is used, not
// made twice.
func TestUpsertLabelMadeMeanwhile(t *testing.T) {
	f, m := newFakePeople(t)
	f.conflict = true
	res, err := m.UpsertContact(context.Background(), "work", UpsertContactRequest{Emails: []string{"pat@kim.example"}, Label: "Camp"})
	if err != nil || res.Outcome != ContactCreated || res.LabelCreated || !slices.Equal(res.Contact.Labels, []string{"Camp"}) {
		t.Fatalf("%+v %v", res, err)
	}
	if n := f.count("POST /v1/contactGroups?"); n != 1 {
		t.Fatalf("label creates %d", n)
	}
}

// Gmail's 403 rateLimitExceeded is backed off like a 429; a 401 for the
// account fails the header read instead of counting the message as skipped.
func TestListMessageHeadersRateLimitAndRefusal(t *testing.T) {
	fastWaits(t, time.Millisecond, time.Millisecond, time.Millisecond)
	f, m := newFakePeople(t)
	f.messages["m1"] = `{"id":"m1","payload":{"headers":[{"name":"From","value":"a@b.example"}]}}`
	f.limited["/gmail/v1/users/me/messages"] = 2 // a 403 rateLimitExceeded, then a 429
	res, err := m.ListMessageHeaders(context.Background(), "work", "", 10, "")
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if n := f.count("GET /gmail/v1/users/me/messages?"); n != 3 {
		t.Fatalf("list tries %d", n)
	}
	f.denied["m1"] = true
	var gerr *googleapi.Error
	if _, err := m.ListMessageHeaders(context.Background(), "work", "", 10, ""); !errors.As(err, &gerr) || gerr.Code != http.StatusUnauthorized {
		t.Fatalf("a refused account: %v", err)
	}
}
