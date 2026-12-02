package google

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/oauth2"
	gmailapi "google.golang.org/api/gmail/v1"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	peopleapi "google.golang.org/api/people/v1"
)

// Google Contacts, through the People API, for one account at a time: search
// the account's contacts, read one, add a person or fill in the contact they
// already have, and list the "other contacts" Gmail saves on its own. A
// header-only Gmail read beside them finds who an account writes to without
// reading a message body.
//
// The calls need the contacts and contacts.other.readonly scopes, which the
// default consent asks for. An account consented before Contacts support
// needs to consent again to grant them.

func init() {
	// The default consent covers every API this package has tools for.
	defaultGoogleScopes = append(defaultGoogleScopes, peopleapi.ContactsScope, peopleapi.ContactsOtherReadonlyScope)
}

// ContactsScopes are the OAuth scopes the Contacts calls need: contacts, to
// read and write the account's contacts and labels, and
// contacts.other.readonly, to list its other contacts.
func ContactsScopes() []string {
	return []string{peopleapi.ContactsScope, peopleapi.ContactsOtherReadonlyScope}
}

// Contact is one person in an account's Google Contacts, by the fields this
// package reads and writes: the name, the email addresses, and the labels
// (the contact groups the account made) the contact is in.
type Contact struct {
	ResourceName string   `json:"resource_name"`
	Name         string   `json:"name,omitempty"`
	Emails       []string `json:"emails,omitempty"`
	Labels       []string `json:"labels,omitempty"`
}

// ContactsResult is a page of contacts.
type ContactsResult struct {
	Items      []Contact `json:"items"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

// UpsertContactRequest is a person to add to an account's contacts, or to
// fill in on the contact they already have.
type UpsertContactRequest struct {
	// Name is the person's name as it should read on a new contact. It never
	// changes an existing contact's name. Empty, a new contact has none.
	Name string `json:"name,omitempty"`
	// Emails are the person's addresses: 1 to 10, each a bare address.
	Emails []string `json:"emails"`
	// Label, when set, is the label the contact is put in, made if the
	// account has no label by that name.
	Label string `json:"label,omitempty"`
}

// The outcomes of an upsert.
const (
	// ContactCreated: no contact matched, and a new one was made.
	ContactCreated = "created"
	// ContactUpdated: one contact matched, and it was given a missing
	// address or the label.
	ContactUpdated = "updated"
	// ContactUnchanged: one contact matched, and it already had every
	// address and the label.
	ContactUnchanged = "unchanged"
	// ContactAmbiguous: several contacts matched, and nothing was written.
	ContactAmbiguous = "ambiguous"
)

// UpsertContactResult says what an upsert did.
type UpsertContactResult struct {
	Outcome string   `json:"outcome"`
	Contact *Contact `json:"contact,omitempty"`
	// MatchedBy is how the existing contact was found: email or name.
	MatchedBy    string   `json:"matched_by,omitempty"`
	AddedEmails  []string `json:"added_emails,omitempty"`
	LabelAdded   bool     `json:"label_added,omitempty"`
	LabelCreated bool     `json:"label_created,omitempty"`
	// Candidates are the contacts that matched an ambiguous upsert.
	Candidates []Contact `json:"candidates,omitempty"`
}

// MessageHeaders is who one message is from and to: its addressing and
// mailing-list headers, read with Gmail's metadata format. It never holds
// the message's body or snippet.
type MessageHeaders struct {
	ID           string   `json:"id"`
	ThreadID     string   `json:"thread_id"`
	InternalDate int64    `json:"internal_date,omitempty"`
	LabelIDs     []string `json:"label_ids,omitempty"`
	Date         string   `json:"date,omitempty"`
	From         string   `json:"from,omitempty"`
	To           string   `json:"to,omitempty"`
	Cc           string   `json:"cc,omitempty"`
	ReplyTo      string   `json:"reply_to,omitempty"`
	// The mailing-list and bulk-mail headers: List-Id and List-Post as
	// written, whether a List-Unsubscribe is present (its links aren't
	// returned), Precedence and Auto-Submitted.
	ListID          string `json:"list_id,omitempty"`
	ListPost        string `json:"list_post,omitempty"`
	ListUnsubscribe bool   `json:"list_unsubscribe,omitempty"`
	Precedence      string `json:"precedence,omitempty"`
	AutoSubmitted   string `json:"auto_submitted,omitempty"`
}

// MessageHeadersResult is a page of messages' headers.
type MessageHeadersResult struct {
	Items      []MessageHeaders `json:"items"`
	NextCursor string           `json:"next_cursor,omitempty"`
	// Skipped counts the page's messages Gmail didn't answer for.
	Skipped int `json:"skipped,omitempty"`
}

const (
	// contactFields are the person fields read for a contact; metadata
	// carries the contact source's etag, which an update needs.
	contactFields = "names,emailAddresses,memberships,metadata"
	// myContactsGroup is the system group a contact needs to show under
	// Contacts, and to sync to a phone.
	myContactsGroup = "contactGroups/myContacts"

	contactEmailsMax = 10
	contactNameMax   = 200
	contactLabelMax  = 100
	contactQueryMax  = 200
	// headerReaders is how many messages' headers are read at once.
	headerReaders = 4
)

// headerNames are the headers ListMessageHeaders asks Gmail for.
var headerNames = []string{"From", "To", "Cc", "Reply-To", "Date", "List-Id", "List-Post", "List-Unsubscribe", "Precedence", "Auto-Submitted"}

var (
	// contactResourceName is a contact's: people/c and digits, never
	// people/me or another profile.
	contactResourceName = regexp.MustCompile(`^people/c[0-9]{1,40}$`)
	// systemGroupNames can't be a label's name.
	systemGroupNames = []string{"mycontacts", "starred", "chatbuddies", "all", "blocked"}
	// freeMail are domains shared by people with nothing else in common: a
	// namesake there is no sign of the same person.
	freeMail = []string{"gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "live.com", "msn.com", "yahoo.com", "ymail.com",
		"icloud.com", "me.com", "mac.com", "aol.com", "proton.me", "protonmail.com", "gmx.com", "gmx.de", "mail.com", "zoho.com", "fastmail.com", "hey.com", "qq.com", "163.com"}
)

// SearchContacts finds an account's contacts by name or email address. Google
// matches the query against the start of names, nicknames, email addresses,
// phone numbers and organizations. limit is 1 to 30 (default 10).
func (m *Manager) SearchContacts(ctx context.Context, account, query string, limit int) (ContactsResult, error) {
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > contactQueryMax || hasControl(query) {
		return ContactsResult{}, ErrInvalidInput
	}
	svc, err := m.peopleFor(ctx, account)
	if err != nil {
		return ContactsResult{}, err
	}
	people, err := searchContacts(ctx, svc, query, normalizeLimit(limit, 10, 30), true)
	if err != nil {
		return ContactsResult{}, err
	}
	labels, err := labelNames(ctx, svc, people...)
	if err != nil {
		return ContactsResult{}, err
	}
	out := ContactsResult{Items: make([]Contact, 0, len(people))}
	for _, p := range people {
		out.Items = append(out.Items, toContact(p, labels))
	}
	return out, nil
}

// GetContact reads one of an account's contacts by its resource name
// (people/c…), as SearchContacts answers it.
func (m *Manager) GetContact(ctx context.Context, account, resourceName string) (Contact, error) {
	if !contactResourceName.MatchString(resourceName) {
		return Contact{}, ErrInvalidInput
	}
	svc, err := m.peopleFor(ctx, account)
	if err != nil {
		return Contact{}, err
	}
	p, err := getContact(ctx, svc, resourceName)
	if err != nil {
		return Contact{}, err
	}
	labels, err := labelNames(ctx, svc, p)
	if err != nil {
		return Contact{}, err
	}
	return toContact(p, labels), nil
}

// UpsertContact adds a person to an account's contacts, or fills in the
// contact they already have. The contact is the one holding any of the
// addresses, else the one whose name is the same full name (two words or
// more) and that holds no address yet or one at the same company's domain
// (not a free-mail one). An existing contact only gains what it lacks: the
// missing addresses and the label. Its name and every other field stay as
// they are, and nothing is removed. When several contacts match, or a namesake
// holds only addresses elsewhere, nothing is written and the outcome is
// ambiguous, with the candidates. With no match, a new contact is made with
// the name, the addresses and the label, under My Contacts.
//
// Google's contact search, which the match goes through, is eventually
// consistent: a contact made moments ago may not be found yet. Send all of a
// person's addresses in one upsert, and don't send the same person again
// within minutes (after a timeout, say).
func (m *Manager) UpsertContact(ctx context.Context, account string, req UpsertContactRequest) (UpsertContactResult, error) {
	name, emails, label, err := cleanUpsert(req)
	if err != nil {
		return UpsertContactResult{}, err
	}
	svc, err := m.peopleFor(ctx, account)
	if err != nil {
		return UpsertContactResult{}, err
	}
	matches, by, err := findContact(ctx, svc, name, emails)
	if err != nil {
		return UpsertContactResult{}, err
	}
	if len(matches) > 1 || len(matches) == 1 && by == "name" && !sameCompany(matches[0], emails) {
		labels, err := labelNames(ctx, svc, matches...)
		if err != nil {
			return UpsertContactResult{}, err
		}
		out := UpsertContactResult{Outcome: ContactAmbiguous, MatchedBy: by}
		for _, p := range matches {
			out.Candidates = append(out.Candidates, toContact(p, labels))
		}
		return out, nil
	}
	var group *peopleapi.ContactGroup
	out := UpsertContactResult{}
	if label != "" {
		if group, out.LabelCreated, err = ensureLabel(ctx, svc, label); err != nil {
			return UpsertContactResult{}, err
		}
	}
	if len(matches) == 0 {
		p, err := createContact(ctx, svc, name, emails, group)
		if err != nil {
			return UpsertContactResult{}, err
		}
		c := toContact(p, groupLabels(group))
		out.Outcome, out.Contact, out.AddedEmails, out.LabelAdded = ContactCreated, &c, emails, group != nil
		return out, nil
	}
	out.MatchedBy = by
	p, added, err := addEmails(ctx, svc, matches[0].ResourceName, emails)
	if err != nil {
		return UpsertContactResult{}, err
	}
	out.AddedEmails = added
	if group != nil && !inGroup(p, group.ResourceName) {
		if err := addToLabel(ctx, svc, group.ResourceName, p.ResourceName); err != nil {
			return UpsertContactResult{}, err
		}
		p.Memberships = append(p.Memberships, &peopleapi.Membership{ContactGroupMembership: &peopleapi.ContactGroupMembership{ContactGroupResourceName: group.ResourceName}})
		out.LabelAdded = true
	}
	labels, err := labelNames(ctx, svc, p)
	if err != nil {
		return UpsertContactResult{}, err
	}
	c := toContact(p, labels)
	out.Contact = &c
	out.Outcome = ContactUnchanged
	if len(added) > 0 || out.LabelAdded {
		out.Outcome = ContactUpdated
	}
	return out, nil
}

// ListOtherContacts lists an account's other contacts: the addresses Gmail
// saved on its own from mail the account sent or answered, each with the
// name Google has for it. limit is 1 to 1000 (default 100); cursor is the
// previous page's next_cursor.
func (m *Manager) ListOtherContacts(ctx context.Context, account string, limit int, cursor string) (ContactsResult, error) {
	svc, err := m.peopleFor(ctx, account)
	if err != nil {
		return ContactsResult{}, err
	}
	call := svc.OtherContacts.List().ReadMask("names,emailAddresses").PageSize(int64(normalizeLimit(limit, 100, 1000)))
	if cursor != "" {
		call = call.PageToken(cursor)
	}
	res, err := withBackoff(ctx, func() (*peopleapi.ListOtherContactsResponse, error) { return call.Context(ctx).Do() })
	if err != nil {
		return ContactsResult{}, err
	}
	out := ContactsResult{Items: make([]Contact, 0, len(res.OtherContacts)), NextCursor: res.NextPageToken}
	for _, p := range res.OtherContacts {
		out.Items = append(out.Items, toContact(p, nil))
	}
	return out, nil
}

// ListMessageHeaders lists the messages a Gmail query matches by their
// addressing and mailing-list headers only (MessageHeaders), never a body or
// snippet. limit is 1 to 100 (default 50); cursor is the previous page's
// next_cursor. A message Gmail doesn't answer for is counted in Skipped; a
// refusal of the account itself (HTTP 401, or 403 but for a rate limit)
// fails the call.
func (m *Manager) ListMessageHeaders(ctx context.Context, account, query string, limit int, cursor string) (MessageHeadersResult, error) {
	client, err := m.Resolve(account)
	if err != nil {
		return MessageHeadersResult{}, err
	}
	call := client.gmail.Users.Messages.List("me").MaxResults(int64(normalizeLimit(limit, 50, 100)))
	if q := strings.TrimSpace(query); q != "" {
		call = call.Q(q)
	}
	if cursor != "" {
		call = call.PageToken(cursor)
	}
	list, err := withBackoff(ctx, func() (*gmailapi.ListMessagesResponse, error) { return call.Context(ctx).Do() })
	if err != nil {
		return MessageHeadersResult{}, err
	}
	items := make([]*MessageHeaders, len(list.Messages))
	var failMu sync.Mutex
	var fail error // a refusal of the account itself, which fails the call
	var wg sync.WaitGroup
	next := make(chan int)
	for range min(headerReaders, len(list.Messages)) {
		wg.Go(func() {
			for i := range next {
				id := list.Messages[i].Id
				msg, err := withBackoff(ctx, func() (*gmailapi.Message, error) {
					return client.gmail.Users.Messages.Get("me", id).
						Format("metadata").
						MetadataHeaders(headerNames...).
						Fields("id", "threadId", "internalDate", "labelIds", "payload/headers").
						Context(ctx).
						Do()
				})
				if err == nil {
					h := toMessageHeaders(msg)
					items[i] = &h
				} else if accountRefused(err) {
					failMu.Lock()
					fail = cmp.Or(fail, err)
					failMu.Unlock()
				}
			}
		})
	}
	for i := range list.Messages {
		next <- i
	}
	close(next)
	wg.Wait()
	if err := cmp.Or(ctx.Err(), fail); err != nil {
		return MessageHeadersResult{}, err
	}
	out := MessageHeadersResult{Items: make([]MessageHeaders, 0, len(items)), NextCursor: list.NextPageToken}
	for _, h := range items {
		if h == nil {
			out.Skipped++
			continue
		}
		out.Items = append(out.Items, *h)
	}
	return out, nil
}

// peopleFor is the People API client of an account.
func (m *Manager) peopleFor(ctx context.Context, account string) (*peopleapi.Service, error) {
	client, err := m.Resolve(account)
	if err != nil {
		return nil, err
	}
	return client.people(ctx)
}

// people is the account's People API client, over the account's own token
// source and the context's oauth2.HTTPClient, as every other API here. An
// endpoint the Manager was built with (option.WithEndpoint, which sets
// Gmail's base path too, such as a test server's) applies to it as well; a
// Google host there (an mTLS or another universe's Gmail) doesn't.
func (c *Client) people(ctx context.Context) (*peopleapi.Service, error) {
	if c == nil || c.tokenSource == nil {
		return nil, ErrAccountNotAuthenticated
	}
	opts := []option.ClientOption{option.WithHTTPClient(oauth2.NewClient(ctx, c.tokenSource))}
	if c.gmail != nil {
		if u, err := url.Parse(c.gmail.BasePath); err == nil && u.Host != "" && !strings.HasPrefix(u.Hostname(), "gmail.") {
			opts = append(opts, option.WithEndpoint(c.gmail.BasePath))
		}
	}
	svc, err := peopleapi.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("new people service: %w", err)
	}
	return svc, nil
}

// searchContacts runs one search, after the empty-query request Google asks
// for first to bring its search cache up to date.
func searchContacts(ctx context.Context, svc *peopleapi.Service, query string, limit int, warm bool) ([]*peopleapi.Person, error) {
	if warm {
		if _, err := withBackoff(ctx, func() (*peopleapi.SearchResponse, error) {
			return svc.People.SearchContacts().Query("").ReadMask("names").PageSize(1).Context(ctx).Do()
		}); err != nil {
			return nil, err
		}
	}
	res, err := withBackoff(ctx, func() (*peopleapi.SearchResponse, error) {
		return svc.People.SearchContacts().Query(query).ReadMask(contactFields).PageSize(int64(limit)).Context(ctx).Do()
	})
	if err != nil {
		return nil, err
	}
	out := make([]*peopleapi.Person, 0, len(res.Results))
	for _, r := range res.Results {
		if r != nil && r.Person != nil {
			out = append(out, r.Person)
		}
	}
	return out, nil
}

func getContact(ctx context.Context, svc *peopleapi.Service, resourceName string) (*peopleapi.Person, error) {
	return withBackoff(ctx, func() (*peopleapi.Person, error) {
		return svc.People.Get(resourceName).PersonFields(contactFields).Context(ctx).Do()
	})
}

// findContact finds the contacts an upsert is for: those holding any of the
// addresses, else, for a full name, those with that name.
func findContact(ctx context.Context, svc *peopleapi.Service, name string, emails []string) ([]*peopleapi.Person, string, error) {
	var found []*peopleapi.Person
	add := func(p *peopleapi.Person) {
		if !slices.ContainsFunc(found, func(q *peopleapi.Person) bool { return q.ResourceName == p.ResourceName }) {
			found = append(found, p)
		}
	}
	for i, e := range emails {
		people, err := searchContacts(ctx, svc, e, 30, i == 0)
		if err != nil {
			return nil, "", err
		}
		for _, p := range people {
			if hasEmail(p, e) {
				add(p)
			}
		}
	}
	if len(found) > 0 || !fullName(name) {
		return found, "email", nil
	}
	people, err := searchContacts(ctx, svc, name, 30, false)
	if err != nil {
		return nil, "", err
	}
	for _, p := range people {
		if hasName(p, name) {
			add(p)
		}
	}
	return found, "name", nil
}

// createContact makes a contact under My Contacts, in group when there is one.
func createContact(ctx context.Context, svc *peopleapi.Service, name string, emails []string, group *peopleapi.ContactGroup) (*peopleapi.Person, error) {
	p := &peopleapi.Person{
		Memberships: []*peopleapi.Membership{{ContactGroupMembership: &peopleapi.ContactGroupMembership{ContactGroupResourceName: myContactsGroup}}},
	}
	if name != "" {
		p.Names = []*peopleapi.Name{{UnstructuredName: name}}
	}
	for _, e := range emails {
		p.EmailAddresses = append(p.EmailAddresses, &peopleapi.EmailAddress{Value: e})
	}
	if group != nil {
		p.Memberships = append(p.Memberships, &peopleapi.Membership{ContactGroupMembership: &peopleapi.ContactGroupMembership{ContactGroupResourceName: group.ResourceName}})
	}
	return withBackoff(ctx, func() (*peopleapi.Person, error) {
		return svc.People.CreateContact(p).PersonFields(contactFields).Context(ctx).Do()
	})
}

// addEmails gives a contact the addresses it lacks and answers it as it
// stands after, with the addresses added. The update sends back every address
// the contact holds itself, as read, and the new ones after them, so nothing
// is removed or changed; addresses that come from the person's own Google
// profile aren't the contact's to send. The contact is read again and the
// update tried once more when it changed in between (its etag).
func addEmails(ctx context.Context, svc *peopleapi.Service, resourceName string, emails []string) (*peopleapi.Person, []string, error) {
	for attempt := 0; ; attempt++ {
		p, err := getContact(ctx, svc, resourceName)
		if err != nil {
			return nil, nil, err
		}
		var missing []string
		for _, e := range emails {
			if !hasEmail(p, e) {
				missing = append(missing, e)
			}
		}
		if len(missing) == 0 {
			return p, nil, nil
		}
		var keep []*peopleapi.EmailAddress
		for _, a := range p.EmailAddresses {
			if a != nil && contactSourced(a.Metadata) {
				keep = append(keep, a)
			}
		}
		for _, e := range missing {
			keep = append(keep, &peopleapi.EmailAddress{Value: e})
		}
		update := &peopleapi.Person{ResourceName: p.ResourceName, Etag: p.Etag, Metadata: p.Metadata, EmailAddresses: keep}
		got, err := withBackoff(ctx, func() (*peopleapi.Person, error) {
			return svc.People.UpdateContact(resourceName, update).UpdatePersonFields("emailAddresses").PersonFields(contactFields).Context(ctx).Do()
		})
		if err != nil {
			if attempt == 0 && staleEtag(err) {
				continue
			}
			return nil, nil, err
		}
		return got, missing, nil
	}
}

// ensureLabel is the account's label by that name, case aside, made when it
// has none.
func ensureLabel(ctx context.Context, svc *peopleapi.Service, label string) (*peopleapi.ContactGroup, bool, error) {
	for attempt := 0; ; attempt++ {
		groups, err := listLabels(ctx, svc)
		if err != nil {
			return nil, false, err
		}
		for _, g := range groups {
			if strings.EqualFold(g.Name, label) {
				return g, false, nil
			}
		}
		g, err := withBackoff(ctx, func() (*peopleapi.ContactGroup, error) {
			return svc.ContactGroups.Create(&peopleapi.CreateContactGroupRequest{ContactGroup: &peopleapi.ContactGroup{Name: label}}).Context(ctx).Do()
		})
		var gerr *googleapi.Error
		if attempt == 0 && errors.As(err, &gerr) && gerr.Code == http.StatusConflict {
			continue // made meanwhile: read it
		}
		if err != nil {
			return nil, false, err
		}
		return g, true, nil
	}
}

// listLabels are the account's own contact groups (its labels).
func listLabels(ctx context.Context, svc *peopleapi.Service) ([]*peopleapi.ContactGroup, error) {
	var out []*peopleapi.ContactGroup
	token := ""
	for {
		call := svc.ContactGroups.List().GroupFields("name,groupType").PageSize(1000)
		if token != "" {
			call = call.PageToken(token)
		}
		res, err := withBackoff(ctx, func() (*peopleapi.ListContactGroupsResponse, error) { return call.Context(ctx).Do() })
		if err != nil {
			return nil, err
		}
		for _, g := range res.ContactGroups {
			if g != nil && g.GroupType == "USER_CONTACT_GROUP" {
				out = append(out, g)
			}
		}
		if res.NextPageToken == "" {
			return out, nil
		}
		token = res.NextPageToken
	}
}

// labelNames are the names of the account's labels by resource name, read
// only when one of the people is in a group.
func labelNames(ctx context.Context, svc *peopleapi.Service, people ...*peopleapi.Person) (map[string]string, error) {
	need := false
	for _, p := range people {
		for _, m := range p.Memberships {
			if m != nil && m.ContactGroupMembership != nil && m.ContactGroupMembership.ContactGroupResourceName != myContactsGroup {
				need = true
			}
		}
	}
	if !need {
		return nil, nil
	}
	groups, err := listLabels(ctx, svc)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(groups))
	for _, g := range groups {
		out[g.ResourceName] = g.Name
	}
	return out, nil
}

func groupLabels(g *peopleapi.ContactGroup) map[string]string {
	if g == nil {
		return nil
	}
	return map[string]string{g.ResourceName: g.Name}
}

func addToLabel(ctx context.Context, svc *peopleapi.Service, group, person string) error {
	_, err := withBackoff(ctx, func() (*peopleapi.ModifyContactGroupMembersResponse, error) {
		return svc.ContactGroups.Members.Modify(group, &peopleapi.ModifyContactGroupMembersRequest{ResourceNamesToAdd: []string{person}}).Context(ctx).Do()
	})
	return err
}

func toContact(p *peopleapi.Person, labels map[string]string) Contact {
	c := Contact{ResourceName: p.ResourceName, Name: personName(p)}
	for _, e := range p.EmailAddresses {
		if e != nil && e.Value != "" && !slices.ContainsFunc(c.Emails, func(x string) bool { return strings.EqualFold(x, e.Value) }) {
			c.Emails = append(c.Emails, e.Value)
		}
	}
	for _, m := range p.Memberships {
		if m == nil || m.ContactGroupMembership == nil {
			continue
		}
		if name, ok := labels[m.ContactGroupMembership.ContactGroupResourceName]; ok && !slices.Contains(c.Labels, name) {
			c.Labels = append(c.Labels, name)
		}
	}
	return c
}

// personName is the contact's primary name as Google shows it.
func personName(p *peopleapi.Person) string {
	var first *peopleapi.Name
	for _, n := range p.Names {
		if n == nil {
			continue
		}
		if first == nil || n.Metadata != nil && n.Metadata.Primary {
			first = n
		}
	}
	if first == nil {
		return ""
	}
	return firstNonEmpty(first.DisplayName, first.UnstructuredName, strings.TrimSpace(first.GivenName+" "+first.FamilyName))
}

func hasEmail(p *peopleapi.Person, email string) bool {
	return slices.ContainsFunc(p.EmailAddresses, func(e *peopleapi.EmailAddress) bool {
		return e != nil && strings.EqualFold(strings.TrimSpace(e.Value), email)
	})
}

func hasName(p *peopleapi.Person, name string) bool {
	want := foldName(name)
	return slices.ContainsFunc(p.Names, func(n *peopleapi.Name) bool {
		return n != nil && (foldName(n.DisplayName) == want || foldName(n.UnstructuredName) == want || foldName(n.GivenName+" "+n.FamilyName) == want)
	})
}

// sameCompany reports a namesake that may be the same person: the contact
// holds no address yet, or one at the domain of one of the addresses, when
// that isn't a free-mail domain.
func sameCompany(p *peopleapi.Person, emails []string) bool {
	if !slices.ContainsFunc(p.EmailAddresses, func(e *peopleapi.EmailAddress) bool { return e != nil && e.Value != "" }) {
		return true
	}
	for _, e := range emails {
		_, domain, _ := strings.Cut(e, "@")
		if slices.Contains(freeMail, domain) {
			continue
		}
		if slices.ContainsFunc(p.EmailAddresses, func(x *peopleapi.EmailAddress) bool {
			return x != nil && strings.HasSuffix(strings.ToLower(strings.TrimSpace(x.Value)), "@"+domain)
		}) {
			return true
		}
	}
	return false
}

func inGroup(p *peopleapi.Person, group string) bool {
	return slices.ContainsFunc(p.Memberships, func(m *peopleapi.Membership) bool {
		return m != nil && m.ContactGroupMembership != nil && m.ContactGroupMembership.ContactGroupResourceName == group
	})
}

// contactSourced reports a field the contact holds itself, not one from the
// person's Google profile or their domain's directory.
func contactSourced(md *peopleapi.FieldMetadata) bool {
	return md == nil || md.Source == nil || md.Source.Type == "" || md.Source.Type == "CONTACT"
}

// staleEtag reports an update Google refused because the contact changed
// since it was read.
func staleEtag(err error) bool {
	var gerr *googleapi.Error
	if !errors.As(err, &gerr) {
		return false
	}
	if gerr.Code == http.StatusConflict || gerr.Code == http.StatusPreconditionFailed {
		return true
	}
	if gerr.Code != http.StatusBadRequest {
		return false
	}
	for _, e := range gerr.Errors {
		if e.Reason == "failedPrecondition" {
			return true
		}
	}
	return strings.Contains(strings.ToLower(gerr.Message), "etag")
}

// cleanUpsert checks an upsert's fields: a name of printable text, 1 to 10
// bare addresses (lower-cased, each once), and a label that isn't one of
// Google's own groups. The errors never quote the values.
func cleanUpsert(req UpsertContactRequest) (name string, emails []string, label string, err error) {
	name = strings.Join(strings.Fields(req.Name), " ")
	if utf8.RuneCountInString(name) > contactNameMax || hasControl(name) {
		return "", nil, "", fmt.Errorf("%w: the name is over %d characters or holds control characters", ErrInvalidInput, contactNameMax)
	}
	if len(req.Emails) == 0 || len(req.Emails) > contactEmailsMax {
		return "", nil, "", fmt.Errorf("%w: give 1 to %d email addresses", ErrInvalidInput, contactEmailsMax)
	}
	for i, raw := range req.Emails {
		e := strings.ToLower(strings.TrimSpace(raw))
		addr, perr := mail.ParseAddress(e)
		if perr != nil || addr.Name != "" || addr.Address != e {
			return "", nil, "", fmt.Errorf("%w: emails[%d] isn't a bare email address", ErrInvalidInput, i)
		}
		if !slices.Contains(emails, e) {
			emails = append(emails, e)
		}
	}
	label = strings.TrimSpace(req.Label)
	if utf8.RuneCountInString(label) > contactLabelMax || hasControl(label) || slices.Contains(systemGroupNames, strings.ToLower(strings.ReplaceAll(label, " ", ""))) {
		return "", nil, "", fmt.Errorf("%w: the label is over %d characters, holds control characters, or names one of Google's own groups", ErrInvalidInput, contactLabelMax)
	}
	return name, emails, label, nil
}

// fullName reports a name of two words or more, the only kind an upsert
// matches a contact by: one word ("Sam") names too many people.
func fullName(name string) bool { return len(strings.Fields(name)) >= 2 }

func foldName(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func hasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }

func toMessageHeaders(msg *gmailapi.Message) MessageHeaders {
	h := map[string]string{}
	if msg.Payload != nil {
		for _, x := range msg.Payload.Headers {
			if x == nil || x.Name == "" {
				continue
			}
			k := strings.ToLower(x.Name)
			if prev, ok := h[k]; ok && (k == "to" || k == "cc") {
				h[k] = prev + ", " + x.Value
				continue
			}
			h[k] = x.Value
		}
	}
	_, unsubscribe := h["list-unsubscribe"]
	return MessageHeaders{
		ID: msg.Id, ThreadID: msg.ThreadId, InternalDate: msg.InternalDate, LabelIDs: append([]string(nil), msg.LabelIds...),
		Date: h["date"], From: h["from"], To: h["to"], Cc: h["cc"], ReplyTo: h["reply-to"],
		ListID: h["list-id"], ListPost: h["list-post"], ListUnsubscribe: unsubscribe,
		Precedence: h["precedence"], AutoSubmitted: h["auto-submitted"],
	}
}

// ---- rate limits ----

// rateLimitWaits are the waits before each new try of a call Google refused
// for its rate limit (HTTP 429, or 403 rateLimitExceeded), 30 seconds in all,
// as the People API counts its quota by the minute; a Retry-After Google
// sends is used instead, up to maxRetryAfter. A wait past the call's deadline
// isn't taken: the refusal is answered.
var rateLimitWaits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second}

const maxRetryAfter = 30 * time.Second

func withBackoff[T any](ctx context.Context, call func() (T, error)) (T, error) {
	for i := 0; ; i++ {
		v, err := call()
		if err == nil || i >= len(rateLimitWaits) || !rateLimited(err) {
			return v, err
		}
		wait := retryAfter(err, rateLimitWaits[i])
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= wait {
			return v, err
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return v, err
		case <-t.C:
		}
	}
}

// accountRefused reports Google refusing the account rather than one
// message: its token or its scopes.
func accountRefused(err error) bool {
	var gerr *googleapi.Error
	return errors.As(err, &gerr) && (gerr.Code == http.StatusUnauthorized || gerr.Code == http.StatusForbidden && !rateLimited(err))
}

func rateLimited(err error) bool {
	var gerr *googleapi.Error
	if !errors.As(err, &gerr) {
		return false
	}
	if gerr.Code == http.StatusTooManyRequests {
		return true
	}
	if gerr.Code == http.StatusForbidden {
		for _, e := range gerr.Errors {
			if e.Reason == "rateLimitExceeded" || e.Reason == "userRateLimitExceeded" {
				return true
			}
		}
	}
	return false
}

func retryAfter(err error, fallback time.Duration) time.Duration {
	var gerr *googleapi.Error
	if errors.As(err, &gerr) && gerr.Header != nil {
		if s, perr := strconv.Atoi(strings.TrimSpace(gerr.Header.Get("Retry-After"))); perr == nil && s > 0 {
			return min(time.Duration(s)*time.Second, maxRetryAfter)
		}
	}
	return fallback
}
