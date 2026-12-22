package google

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

const peopleHost = "https://people.googleapis.com"
const groupsPath = "/v1/contactGroups"
const personFields = "names,emailAddresses,phoneNumbers,organizations,addresses,biographies,birthdays,urls,memberships,metadata"

func (w *workspaceCall) personPath() string { return "/v1/people/" + w.str("person_id") }
func (w *workspaceCall) groupPath() string  { return groupsPath + "/" + w.str("group_id") }

func peopleOperations() []operation {
	person, group := id("person_id"), id("group_id")
	name := text("name", "Group display name")
	return []operation{
		readOp("contacts_details", "Read a full contact, including addresses, phone numbers and metadata for updates", []argument{person}, func(w *workspaceCall) (any, error) {
			return w.request("GET", peopleHost, w.personPath(), url.Values{"personFields": {personFields}, "sources": {"READ_SOURCE_TYPE_CONTACT"}}, nil)
		}),
		writeOp("contacts_update", "Replace specified contact fields using current People API source metadata", []argument{person, record("metadata", "metadata from google_contacts_details, including sources and etag"), record("fields", "Person fields to replace, e.g. phoneNumbers, organizations, addresses")}, func(w *workspaceCall) (any, error) {
			metadata := w.input["metadata"].(object)
			sources, _ := metadata["sources"].([]any)
			var source object
			for _, v := range sources {
				if s, ok := v.(object); ok && s["type"] == "CONTACT" {
					source = s
					break
				}
			}
			etag, _ := source["etag"].(string)
			if etag == "" {
				return nil, fmt.Errorf("%w: missing contact source etag", ErrInvalidInput)
			}
			fields := w.input["fields"].(object)
			keys := slices.Sorted(maps.Keys(fields))
			if len(keys) == 0 {
				return nil, ErrInvalidInput
			}
			for _, k := range keys {
				if _, ok := fields[k].([]any); !ok || k == "metadata" || !slices.Contains(strings.Split(personFields, ","), k) {
					return nil, ErrInvalidInput
				}
			}
			fields["metadata"] = object{"sources": []object{source}}
			q := url.Values{"updatePersonFields": {strings.Join(keys, ",")}, "personFields": {personFields}}
			return w.request("PATCH", peopleHost, w.personPath()+":updateContact", q, fields)
		}),
		writeOp("contacts_delete", "Delete one Google contact", []argument{person}, func(w *workspaceCall) (any, error) {
			return w.request("DELETE", peopleHost, w.personPath()+":deleteContact", nil, nil)
		}),
		readOp("contacts_groups_list", "List contact groups and labels", paged(), func(w *workspaceCall) (any, error) {
			return w.request("GET", peopleHost, groupsPath, w.page("pageSize"), nil)
		}),
		readOp("contacts_group_get", "Get a contact group with up to 1,000 member resource names", []argument{group}, func(w *workspaceCall) (any, error) {
			return w.request("GET", peopleHost, w.groupPath(), url.Values{"maxMembers": {"1000"}}, nil)
		}),
		writeOp("contacts_group_create", "Create a contact group", []argument{name}, func(w *workspaceCall) (any, error) {
			return w.request("POST", peopleHost, groupsPath, nil, object{"contactGroup": w.fields("name")})
		}),
		writeOp("contacts_group_rename", "Rename a contact group", []argument{group, name, text("etag", "Current group etag")}, func(w *workspaceCall) (any, error) {
			g := w.fields("name", "etag")
			g["resourceName"] = "contactGroups/" + w.str("group_id")
			return w.request("PUT", peopleHost, w.groupPath(), nil, object{"contactGroup": g, "updateGroupFields": "name"})
		}),
		writeOp("contacts_group_delete", "Remove a contact group and keep its contacts", []argument{group}, func(w *workspaceCall) (any, error) {
			return w.request("DELETE", peopleHost, w.groupPath(), url.Values{"deleteContacts": {"false"}}, nil)
		}),
		writeOp("contacts_group_members", "Add or remove contact group members", []argument{group, optional(array("add", "string", "Resource names such as people/c123")), optional(array("remove", "string", "Resource names such as people/c456"))}, func(w *workspaceCall) (any, error) {
			b := object{}
			for key, param := range map[string]string{"add": "resourceNamesToAdd", "remove": "resourceNamesToRemove"} {
				if members := w.list(key); len(members) > 0 {
					for _, member := range members {
						s, ok := strings.CutPrefix(member.(string), "people/")
						if !ok || !person.valid(s) {
							return nil, ErrInvalidInput
						}
					}
					b[param] = members
				}
			}
			if len(b) == 0 || len(w.list("add"))+len(w.list("remove")) > 1000 {
				return nil, ErrInvalidInput
			}
			return w.request("POST", peopleHost, w.groupPath()+"/members:modify", nil, b)
		}),
		readOp("directory_search", "Search Workspace directory profiles and domain contacts", paged(text("query", "Name or address prefix")), func(w *workspaceCall) (any, error) {
			q := w.page("pageSize")
			q.Set("query", w.str("query"))
			q.Set("readMask", "names,emailAddresses,phoneNumbers,organizations")
			q["sources"] = []string{"DIRECTORY_SOURCE_TYPE_DOMAIN_PROFILE", "DIRECTORY_SOURCE_TYPE_DOMAIN_CONTACT"}
			return w.request("GET", peopleHost, "/v1/people:searchDirectoryPeople", q, nil)
		}),
	}
}
