package mcp

import (
	"context"

	google "github.com/teslashibe/google-go"
	"github.com/teslashibe/mcptool"
)

// The Google Contacts tools, and the header-only Gmail read an address book
// is built from. Every one names an account, as the Gmail tools do.

type contactsSearchInput struct {
	Account string `json:"account" jsonschema:"description=account alias or email,required"`
	Query   string `json:"query" jsonschema:"description=a name or email address or the start of one; Google matches the start of names and nicknames and emails and phones and organizations,required"`
	Limit   int    `json:"limit,omitempty" jsonschema:"description=max contacts,minimum=1,maximum=30,default=10"`
}

type contactsGetInput struct {
	Account      string `json:"account" jsonschema:"description=account alias or email,required"`
	ResourceName string `json:"resource_name" jsonschema:"description=the contact's resource name (people/c...) as google_contacts_search answers it,required"`
}

type contactsUpsertInput struct {
	Account string   `json:"account" jsonschema:"description=account alias or email,required"`
	Name    string   `json:"name,omitempty" jsonschema:"description=the person's name for a new contact; an existing contact's name is never changed"`
	Emails  []string `json:"emails" jsonschema:"description=the person's bare email addresses (1 to 10); a contact holding any of them is the one filled in,required"`
	Label   string   `json:"label,omitempty" jsonschema:"description=a label (contact group) to put the contact in; made when the account has none by that name"`
}

type otherContactsListInput struct {
	Account string `json:"account" jsonschema:"description=account alias or email,required"`
	Limit   int    `json:"limit,omitempty" jsonschema:"description=contacts per page,minimum=1,maximum=1000,default=100"`
	Cursor  string `json:"cursor,omitempty" jsonschema:"description=opaque next_cursor from prior call"`
}

type gmailHeadersInput struct {
	Account string `json:"account" jsonschema:"description=account alias or email,required"`
	Query   string `json:"query,omitempty" jsonschema:"description=raw Gmail query syntax (e.g. in:sent after:2025/12/01)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"description=messages per page,minimum=1,maximum=100,default=50"`
	Cursor  string `json:"cursor,omitempty" jsonschema:"description=opaque next_cursor from prior call"`
}

func contactsSearch(ctx context.Context, m *google.Manager, in contactsSearchInput) (any, error) {
	return m.SearchContacts(ctx, in.Account, in.Query, in.Limit)
}

func contactsGet(ctx context.Context, m *google.Manager, in contactsGetInput) (any, error) {
	return m.GetContact(ctx, in.Account, in.ResourceName)
}

func contactsUpsert(ctx context.Context, m *google.Manager, in contactsUpsertInput) (any, error) {
	return m.UpsertContact(ctx, in.Account, google.UpsertContactRequest{Name: in.Name, Emails: in.Emails, Label: in.Label})
}

func otherContactsList(ctx context.Context, m *google.Manager, in otherContactsListInput) (any, error) {
	return m.ListOtherContacts(ctx, in.Account, in.Limit, in.Cursor)
}

func gmailHeaders(ctx context.Context, m *google.Manager, in gmailHeadersInput) (any, error) {
	return m.ListMessageHeaders(ctx, in.Account, in.Query, in.Limit, in.Cursor)
}

var contactsTools = []mcptool.Tool{
	mcptool.Define[*google.Manager, contactsSearchInput](
		"google_contacts_search",
		"Search one account's Google Contacts by name or email: each match's resource name, name, emails and labels",
		"SearchContacts",
		contactsSearch,
	),
	mcptool.Define[*google.Manager, contactsGetInput](
		"google_contacts_get",
		"Read one Google contact by resource name: name, emails and labels",
		"GetContact",
		contactsGet,
	),
	mcptool.Define[*google.Manager, contactsUpsertInput](
		"google_contacts_upsert",
		"Add a person to Google Contacts, or give their contact a missing email or label; never renames or removes",
		"UpsertContact",
		contactsUpsert,
	),
	mcptool.Define[*google.Manager, otherContactsListInput](
		"google_other_contacts_list",
		"List one account's other contacts: addresses Gmail saved on its own from mail sent or answered",
		"ListOtherContacts",
		otherContactsList,
	),
	mcptool.Define[*google.Manager, gmailHeadersInput](
		"google_gmail_headers",
		"List the messages a Gmail query matches by From, To, Cc and list headers only: never a body or snippet",
		"ListMessageHeaders",
		gmailHeaders,
	),
}

func init() {
	// Provider.Tools lists the unified tools last; these follow them.
	unifiedTools = append(unifiedTools, contactsTools...)
}
