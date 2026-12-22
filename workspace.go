package google

//go:generate go run ./internal/genreference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// WorkspaceOperation describes a named operation accepted by RunWorkspace.
// ReadOnly is a permission hint. The server running the operation controls access.
type WorkspaceOperation struct {
	Name, Description string
	InputSchema       map[string]any
	ReadOnly          bool
}

type object = map[string]any
type argument struct {
	name     string
	schema   object
	optional bool
}

func text(name, description string) argument {
	return argument{name: name, schema: object{"type": "string", "description": description}}
}

func id(name string) argument {
	a := text(name, "Bare "+strings.ReplaceAll(name, "_", " ")+" without a resource path")
	a.schema["pattern"] = `^[a-zA-Z0-9_@.+~=-]+$`
	if name == "spreadsheet_id" {
		delete(a.schema, "pattern")
		a.schema["description"] = "Spreadsheet ID or Google Sheets URL"
	}
	return a
}
func optional(a argument) argument { a.optional = true; return a }

func choice(name string, values ...string) argument {
	return argument{name: name, schema: object{"type": "string", "enum": values}}
}
func number(name, desc string, min, max int) argument {
	return argument{name: name, schema: object{"type": "integer", "description": desc, "minimum": min, "maximum": max}}
}
func flag(name, desc string) argument {
	return argument{name: name, schema: object{"type": "boolean", "description": desc}}
}
func record(name, desc string) argument {
	return argument{name: name, schema: object{"type": "object", "description": desc}}
}
func array(name, kind, desc string) argument {
	return argument{name: name, schema: object{"type": "array", "items": object{"type": kind}, "minItems": 1, "maxItems": 1000, "description": desc}}
}
func paged(args ...argument) []argument {
	return append(args, optional(number("limit", "Maximum results per page", 1, 100)), optional(text("cursor", "Page token from the previous response")))
}

type operation struct {
	name, desc string
	read       bool
	args       []argument
	run        func(*workspaceCall) (any, error)
}

func readOp(name, desc string, args []argument, run func(*workspaceCall) (any, error)) operation {
	return operation{"google_" + name, desc, true, args, run}
}
func writeOp(name, desc string, args []argument, run func(*workspaceCall) (any, error)) operation {
	return operation{"google_" + name, desc, false, args, run}
}

var operations = func() map[string]operation {
	out := map[string]operation{}
	for _, op := range slices.Concat(accountOperations(), mailOperations(), fileOperations(), documentOperations(), sheetOperations(),
		slideOperations(), calendarOperations(), peopleOperations(), taskOperations(), meetOperations(), chatOperations(), formOperations()) {
		if _, exists := out[op.name]; exists {
			panic("duplicate Workspace operation: " + op.name)
		}
		op.args = append([]argument{text("account", "Account alias or email")}, op.args...)
		out[op.name] = op
	}
	return out
}()

// WorkspaceOperations lists the extension catalog in name order.
func WorkspaceOperations() []WorkspaceOperation {
	out := make([]WorkspaceOperation, 0, len(operations))
	for _, name := range slices.Sorted(maps.Keys(operations)) {
		op := operations[name]
		props := object{}
		var required []string
		for _, a := range op.args {
			props[a.name] = a.schema
			if !a.optional {
				required = append(required, a.name)
			}
		}
		schema := object{"type": "object", "properties": props, "required": required, "additionalProperties": false}
		// Keep returned schemas independent of runtime validation and other hosts.
		b, _ := json.Marshal(schema)
		var copy object
		_ = json.Unmarshal(b, &copy)
		out = append(out, WorkspaceOperation{name, op.desc, copy, op.read})
	}
	return out
}

func (a argument) valid(v any) bool {
	switch a.schema["type"] {
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "integer":
		n, ok := v.(float64)
		return ok && n >= float64(a.schema["minimum"].(int)) && n <= float64(a.schema["maximum"].(int)) && n == float64(int64(n))
	case "array":
		items, ok := v.([]any)
		if !ok || len(items) < 1 || len(items) > 1000 {
			return false
		}
		item := argument{schema: a.schema["items"].(object)}
		for _, x := range items {
			if !item.valid(x) {
				return false
			}
		}
		return true
	case "object":
		_, ok := v.(object)
		return ok
	case "string":
		s, ok := v.(string)
		if !ok {
			return false
		}
		if a.schema["pattern"] != nil {
			if s == "" || s == "." || s == ".." {
				return false
			}
			for _, r := range s {
				if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_@.+~=-", r)) {
					return false
				}
			}
		}
		if values, ok := a.schema["enum"].([]string); ok {
			return slices.Contains(values, s)
		}
		if a.name == "email" {
			addr, err := mail.ParseAddress(s)
			return err == nil && addr.Address == s
		}
		return strings.TrimSpace(s) != "" || a.name == "replace" || a.name == "signature"
	}
	return false
}

type workspaceCall struct {
	ctx    context.Context
	client *Client
	input  object
}

// RunWorkspace validates and runs a catalog operation. The caller cannot
// supply an HTTP method, destination, credentials or arbitrary query parameters.
func (m *Manager) RunWorkspace(ctx context.Context, name string, input map[string]any) (any, error) {
	op, ok := operations[name]
	if !ok {
		return nil, fmt.Errorf("%w: unknown Workspace operation", ErrInvalidInput)
	}
	// Normalize typed Go slices and numbers just like JSON supplied by an MCP host.
	b, err := json.Marshal(input)
	var args object
	if err != nil || json.Unmarshal(b, &args) != nil {
		return nil, ErrInvalidInput
	}
	known := 0
	for _, a := range op.args {
		v, exists := args[a.name]
		if !exists && a.optional {
			continue
		}
		if !a.valid(v) {
			return nil, fmt.Errorf("%w: missing or invalid %s", ErrInvalidInput, a.name)
		}
		known++
	}
	if known != len(args) {
		return nil, fmt.Errorf("%w: unexpected argument for %s", ErrInvalidInput, name)
	}
	if s, ok := args["spreadsheet_id"].(string); ok {
		args["spreadsheet_id"], err = cleanSpreadsheetID(s)
		if err != nil {
			return nil, err
		}
	}
	c, err := m.Resolve(args["account"].(string))
	if err != nil {
		if name == "google_accounts_health" && errors.Is(err, ErrAccountNotAuthenticated) {
			return object{"authenticated": false, "reauthorize": true}, nil
		}
		return nil, err
	}
	if c.httpClient == nil {
		return nil, ErrAccountNotAuthenticated
	}
	ctx, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	return op.run(&workspaceCall{ctx, c, args})
}

func (w *workspaceCall) str(k string) string { s, _ := w.input[k].(string); return s }
func (w *workspaceCall) list(k string) []any { v, _ := w.input[k].([]any); return v }
func (w *workspaceCall) fields(keys ...string) object {
	out := object{}
	for _, k := range keys {
		if v, ok := w.input[k]; ok {
			out[k] = v
		}
	}
	return out
}
func (w *workspaceCall) page(sizeKey string) url.Values {
	q := url.Values{}
	if v := w.input["limit"]; v != nil {
		q.Set(sizeKey, fmt.Sprint(v))
	}
	if t := w.str("cursor"); t != "" {
		q.Set("pageToken", t)
	}
	return q
}

// All destinations are constants. Tests and embedded clients can supply a
// trusted endpoint through option.WithEndpoint when constructing the manager.
func (w *workspaceCall) endpoint(base, path string) string {
	if w.client.endpoint != "" {
		base = w.client.endpoint
	}
	return base + path
}

func (w *workspaceCall) request(method, base, path string, q url.Values, body object) (object, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	target := w.endpoint(base, path)
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(w.ctx, method, target, r)
	if err != nil {
		return nil, ErrInvalidInput
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return executeJSON(w.client.httpClient, req)
}

func executeJSON(client *http.Client, req *http.Request) (object, error) {
	// Never forward an OAuth transport to a redirect destination.
	local := *client
	local.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := local.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		var refresh *oauth2.RetrieveError
		if errors.As(err, &refresh) && refresh.ErrorCode == "invalid_grant" {
			return nil, fmt.Errorf("google: reauthorize this account (invalid_grant)")
		}
		return nil, fmt.Errorf("google: request failed; check connectivity and credentials before retrying")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, workspaceHTTPError(res)
	}
	const maxResponse = 48 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return nil, fmt.Errorf("google: unreadable or oversized response; check the resource before retrying")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return object{"ok": true}, nil
	}
	var result object
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&result); err != nil || result == nil || dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("google: malformed response; check the resource before retrying")
	}
	return result, nil
}

func workspaceHTTPError(res *http.Response) error {
	// Raw provider errors can include request data. Only return known codes.
	var status struct {
		Error struct {
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&status)
	help := "check the resource ID and request fields"
	switch res.StatusCode {
	case 401:
		help = "reauthorize this account"
	case 403:
		help = "check the account's scopes, API enablement and resource permissions"
	case 409, 412:
		help = "refresh the resource before retrying"
	case 429:
		help = "rate limited; try again later"
	}
	for _, d := range status.Error.Details {
		switch d.Reason {
		case "SERVICE_DISABLED":
			help = "enable the API in the Google Cloud project"
		case "ACCESS_TOKEN_SCOPE_INSUFFICIENT":
			help = "reauthorize with the required scope"
		}
	}
	return fmt.Errorf("google: HTTP %d: %s", res.StatusCode, help)
}

var optionalScopes = map[string][]string{
	"tasks": {"tasks"}, "meet": {"meetings.space.readonly", "meetings.space.created"},
	"chat": {"chat.spaces", "chat.messages"}, "directory": {"directory.readonly"},
	"activity": {"drive.activity.readonly"}, "gmail_settings": {"gmail.settings.basic"},
	"calendar_management": {"calendar.calendars"},
}

func serviceScopes(services []string) ([]string, error) {
	scopes := DefaultGoogleScopes()
	for _, s := range services {
		group, ok := optionalScopes[s]
		if !ok {
			return nil, fmt.Errorf("%w: unknown service group", ErrInvalidInput)
		}
		for _, name := range group {
			scope := "https://www.googleapis.com/auth/" + name
			if !slices.Contains(scopes, scope) {
				scopes = append(scopes, scope)
			}
		}
	}
	return scopes, nil
}

func accountOperations() []operation {
	return []operation{readOp("accounts_health", "Check a live Google grant and return its scopes and remaining lifetime", nil, accountHealth)}
}

func accountHealth(w *workspaceCall) (any, error) {
	token, err := w.client.tokenSource.Token()
	if err != nil || !token.Valid() {
		var refresh *oauth2.RetrieveError
		if err == nil || errors.As(err, &refresh) && refresh.ErrorCode == "invalid_grant" {
			return object{"authenticated": false, "reauthorize": true}, nil
		}
		return nil, fmt.Errorf("google: token refresh failed; could not verify this account")
	}
	// Keep tokens out of URLs, errors, logs and results.
	form := url.Values{"access_token": {token.AccessToken}}
	req, err := http.NewRequestWithContext(w.ctx, "POST", w.endpoint("https://oauth2.googleapis.com", "/tokeninfo"), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, ErrInvalidInput
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := *w.client.httpClient
	if t, ok := client.Transport.(*oauth2.Transport); ok {
		client.Transport = t.Base
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: token verification unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode == 400 || res.StatusCode == 401 {
		return object{"authenticated": false, "reauthorize": true}, nil
	}
	if res.StatusCode != 200 {
		return nil, workspaceHTTPError(res)
	}
	var info struct {
		Scope   string      `json:"scope"`
		Expires json.Number `json:"expires_in"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&info) != nil || info.Scope == "" {
		return nil, fmt.Errorf("google: incomplete token verification response")
	}
	return object{"authenticated": true, "scopes": strings.Fields(info.Scope), "expires_in": info.Expires}, nil
}
