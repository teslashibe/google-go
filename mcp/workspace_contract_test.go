package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	google "github.com/teslashibe/google-go"
	"golang.org/x/oauth2"
)

// The pinned google.golang.org/api module ships the Discovery documents
// used to generate its Go clients. Validate actual outgoing calls against
// those documents without sending test traffic to Google.
type discoverySchema struct {
	Ref                  string `json:"$ref"`
	Properties           map[string]discoverySchema
	AdditionalProperties *discoverySchema
	Items                *discoverySchema
	Enum                 []string
	Required             bool
	Location             string
}
type discoveryMethod struct {
	ID, HTTPMethod, FlatPath, Path string
	Parameters                     map[string]discoverySchema
	Request                        *discoverySchema
	Scopes                         []string
}
type discoveryResources struct {
	Methods   map[string]discoveryMethod
	Resources map[string]discoveryResources
}
type discoveryAPI struct {
	discoveryResources
	BaseURL             string
	Schemas, Parameters map[string]discoverySchema
}
type apiRoute struct {
	*discoveryAPI
	discoveryMethod
	pattern *regexp.Regexp
}

func loadRoutes(t *testing.T) []apiRoute {
	t.Helper()
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "google.golang.org/api")
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	dir, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var routes []apiRoute
	params := regexp.MustCompile(`\{[^}]+\}`)
	for _, service := range strings.Fields("gmail/v1 drive/v3 docs/v1 sheets/v4 slides/v1 people/v1 calendar/v3 driveactivity/v2 meet/v2 tasks/v1 forms/v1 chat/v1") {
		name, _, _ := strings.Cut(service, "/")
		data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), service, name+"-api.json"))
		if err != nil {
			t.Fatal(err)
		}
		var api discoveryAPI
		if err = json.Unmarshal(data, &api); err != nil {
			t.Fatal(err)
		}
		var visit func(discoveryResources)
		visit = func(resource discoveryResources) {
			for _, method := range resource.Methods {
				path := method.FlatPath
				if path == "" {
					path = method.Path
				}
				// A1 notation includes ':' inside the {range} path parameter.
				path = strings.ReplaceAll(path, "{range}", "[^/]+")
				route := params.ReplaceAllString(path, "[^/:]+")
				re := regexp.MustCompile("^" + regexp.QuoteMeta(api.BaseURL) + route + "$")
				routes = append(routes, apiRoute{&api, method, re})
			}
			for _, child := range resource.Resources {
				visit(child)
			}
		}
		visit(api.discoveryResources)
	}
	return routes
}

func (api *discoveryAPI) checkValue(t *testing.T, path string, schema discoverySchema, v any) {
	t.Helper()
	if schema.Ref != "" {
		schema = api.Schemas[schema.Ref]
	}
	switch value := v.(type) {
	case map[string]any:
		for k, child := range value {
			prop, ok := schema.Properties[k]
			if !ok {
				if schema.AdditionalProperties == nil {
					t.Errorf("unknown field %s.%s", path, k)
					continue
				}
				prop = *schema.AdditionalProperties
			}
			api.checkValue(t, path+"."+k, prop, child)
		}
	case []any:
		if schema.Items == nil {
			t.Errorf("%s is not an array", path)
			return
		}
		for _, child := range value {
			api.checkValue(t, path+"[]", *schema.Items, child)
		}
	case string:
		if len(schema.Enum) > 0 && !slices.Contains(schema.Enum, value) {
			t.Errorf("unknown enum %s = %q", path, value)
		}
	}
}

func checkRoute(t *testing.T, routes []apiRoute, req *http.Request, body []byte) {
	t.Helper()
	path := req.URL.Scheme + "://" + req.URL.Host + req.URL.EscapedPath()
	path = strings.Replace(path, "/upload/drive/v3/", "/drive/v3/", 1)
	path = strings.ReplaceAll(path, "%3Aclear", ":clear")
	for _, route := range routes {
		if route.HTTPMethod != req.Method || !route.pattern.MatchString(path) {
			continue
		}
		scopes := append(google.DefaultGoogleScopes(), "https://www.googleapis.com/auth/tasks",
			"https://www.googleapis.com/auth/meetings.space.readonly", "https://www.googleapis.com/auth/meetings.space.created",
			"https://www.googleapis.com/auth/chat.spaces", "https://www.googleapis.com/auth/chat.messages",
			"https://www.googleapis.com/auth/directory.readonly", "https://www.googleapis.com/auth/drive.activity.readonly",
			"https://www.googleapis.com/auth/gmail.settings.basic", "https://www.googleapis.com/auth/calendar.calendars")
		if route.ID == "gmail.users.settings.sendAs.create" || route.ID == "gmail.users.settings.sendAs.verify" || route.ID == "gmail.users.settings.sendAs.delete" {
			scopes = append(scopes, "https://www.googleapis.com/auth/gmail.settings.sharing")
		}
		if !slices.ContainsFunc(route.Scopes, func(s string) bool { return slices.Contains(scopes, s) }) {
			t.Errorf("no supported scope for %s", route.ID)
		}
		q := req.URL.Query()
		for k := range q {
			_, global := route.discoveryAPI.Parameters[k]
			if _, ok := route.discoveryMethod.Parameters[k]; !ok && !global && k != "uploadType" {
				t.Errorf("unknown %s query parameter %s", route.ID, k)
			}
		}
		for k, p := range route.discoveryMethod.Parameters {
			if p.Required && p.Location == "query" && !q.Has(k) {
				t.Errorf("missing %s query parameter %s", route.ID, k)
			}
		}
		if strings.HasPrefix(req.Header.Get("Content-Type"), "multipart/") {
			if route.ID != "drive.files.create" || !strings.Contains(string(body), "file.bin") {
				t.Errorf("bad media upload to %s", route.ID)
			}
			return
		}
		if route.Request != nil {
			var v map[string]any
			if err := json.Unmarshal(body, &v); err != nil {
				t.Fatalf("expected %s body: %v", route.ID, err)
			}
			route.checkValue(t, route.ID, *route.Request, v)
		} else if len(body) > 0 {
			t.Errorf("unexpected request body for %s", route.ID)
		}
		return
	}
	t.Fatalf("no Discovery method for %s %s", req.Method, path)
}

type offlineTransport func(*http.Request) (*http.Response, error)

func (f offlineTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func exampleInput(op google.WorkspaceOperation) map[string]any {
	props := op.InputSchema["properties"].(map[string]any)
	input := map[string]any{}
	for _, key := range op.InputSchema["required"].([]any) {
		name := key.(string)
		s := props[name].(map[string]any)
		switch s["type"] {
		case "integer":
			input[name] = s["minimum"]
		case "object":
			input[name] = map[string]any{}
		case "array":
			input[name] = []string{"one"}
		case "boolean":
			input[name] = false
		default:
			input[name] = "x"
			if values, ok := s["enum"].([]any); ok {
				input[name] = values[0]
			}
		}
	}
	for k, v := range map[string]any{
		"account": "work", "spreadsheet_id": "1example_test_spreadsheet_1234567890", "to": []string{"person@example.com"}, "email": "person@example.com", "body": "Message",
		"uri": "https://example.org/example.png", "range": "Orders!A1:B3", "name": "file.bin", "quote": "hello",
		"from_parent_id": "old", "comment_id": "c", "expected_message_id": "msg", "attachment_id": "att",
		"mime_type": "application/octet-stream", "data_base64": "AQID", "limit": 2, "cursor": "next",
		"attachments": []any{map[string]any{"filename": "file.bin", "data_base64": "AQID"}},
		"settings":    map[string]any{"enableAutoReply": false}, "action": map[string]any{"addLabelIds": []string{"STARRED"}},
		"criteria": map[string]any{"from": "person@example.com"}, "add": []string{"people/c1"},
		"grid":       map[string]any{"sheetId": 0, "startRowIndex": 0, "endRowIndex": 3, "startColumnIndex": 0, "endColumnIndex": 2},
		"format":     map[string]any{"textFormat": map[string]any{"bold": true}},
		"sort_specs": []any{map[string]any{"dimensionIndex": 0, "sortOrder": "ASCENDING"}},
		"metadata":   map[string]any{"sources": []any{map[string]any{"type": "CONTACT", "etag": "current"}}},
		"summary":    "Example", "title": "Example", "tab_id": "t", "request_id": "uuid", "time_zone": "UTC",
		"due": "2027-01-02T00:00:00Z", "thread_id": "th", "send_updates": "all",
	} {
		if props[k] != nil {
			input[k] = v
		}
	}
	switch op.Name {
	case "google_drive_share":
		input["email_address"] = "recipient@example.org"
	case "google_slides_export":
		input["format"] = "pdf"
	case "google_contacts_update":
		input["fields"] = map[string]any{"phoneNumbers": []any{map[string]any{"value": "5550100"}}}
	case "google_gmail_reply_all":
		input["confirmed_recipients"] = []string{"sender@example.org"}
	case "google_sheets_batch_update":
		input["requests"] = []any{map[string]any{"addSheet": map[string]any{}}}
	case "google_slides_batch_update":
		input["requests"] = []any{map[string]any{"createSlide": map[string]any{}}}
	case "google_forms_batch_update":
		input["requests"] = []any{map[string]any{"updateFormInfo": map[string]any{"info": map[string]any{"title": "Quiz"}, "updateMask": "title"}}}
	}
	return input
}

func TestWorkspaceDiscoveryContracts(t *testing.T) {
	routes := loadRoutes(t)
	if len(routes) < 100 {
		t.Fatal("empty Discovery catalog")
	}
	ops := google.WorkspaceOperations()
	for _, name := range []string{"google_drive_share", "google_drive_get_metadata"} {
		tool := calendarTool(t, name)
		ops = append(ops, google.WorkspaceOperation{Name: name, InputSchema: tool.InputSchema, ReadOnly: name == "google_drive_get_metadata"})
	}
	for _, op := range ops {
		t.Run(op.Name, func(t *testing.T) {
			var calls, writes int
			transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				var body []byte
				if req.Body != nil {
					var err error
					body, err = io.ReadAll(req.Body)
					if err != nil {
						t.Fatal(err)
					}
					req.Body.Close()
				}
				result := `{"commentUpdateState":"ALL_SAVED","message":{"id":"msg"},"data":"AQID"}`
				if req.URL.Host == "oauth2.googleapis.com" {
					if req.URL.Path != "/tokeninfo" || req.Method != "POST" || req.URL.RawQuery != "" || string(body) != "access_token=fake" || req.Header.Get("Authorization") != "" {
						t.Fatal("unsafe token request")
					}
					result = `{"scope":"drive","expires_in":"600","access_token":"never-return"}`
				} else {
					if req.Header.Get("Authorization") != "Bearer fake" {
						t.Fatal("missing account credential")
					}
					checkRoute(t, routes, req, body)
					if req.Method != "GET" && req.URL.Path != "/v2/activity:query" {
						writes++
					}
					if strings.Contains(req.URL.Path, "/threads/") {
						result = `{"messages":[{"id":"msg","payload":{"headers":[{"name":"From","value":"sender@example.org"},{"name":"Message-ID","value":"<msg@example.org>"}]}}]}`
					}
					if req.URL.Host == "docs.googleapis.com" && req.Method == "GET" {
						result = `{"revisionId":"r","tabs":[{"tabProperties":{"tabId":"t"},"documentTab":{"body":{"content":[{"paragraph":{"elements":[{"startIndex":1,"endIndex":6,"textRun":{"content":"hello"}}]}}]}}}]}`
					}
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(result)), Request: req}, nil
			})
			ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: transport})
			m, err := google.NewManagerFromTokenSources(ctx, []google.AccountSource{{Alias: "work", Email: "me@example.org", TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "fake"})}})
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(exampleInput(op))
			if err != nil {
				t.Fatal(err)
			}
			result, err := invoke(t, m, op.Name, string(b))
			if err != nil {
				t.Fatal(err)
			}
			if calls == 0 || (op.ReadOnly && writes != 0) || (!op.ReadOnly && writes != 1) {
				t.Fatalf("requests=%d, writes=%d, read=%v", calls, writes, op.ReadOnly)
			}
			if strings.Contains(fmt.Sprint(result), "never-return") {
				t.Fatal("token field escaped health check")
			}
		})
	}
}
