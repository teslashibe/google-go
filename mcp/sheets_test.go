package mcp_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	google "github.com/teslashibe/google-go"
	googlemcp "github.com/teslashibe/google-go/mcp"
	"github.com/teslashibe/mcptool"
)

const sheetID = "1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms"

var sheetTools = map[string]string{
	"google_sheets_read":       "ReadSheetRange",
	"google_sheets_append":     "AppendSheetRows",
	"google_sheets_update":     "UpdateSheetRange",
	"google_sheets_tabs":       "ListSheetTabs",
	"google_sheets_add_tab":    "AddSheetTab",
	"google_sheets_rename_tab": "RenameSheetTab",
}

// Each Sheets tool is registered once, wraps its Manager method, and names an
// account, as the Gmail tools do.
func TestSheetsToolsAreRegisteredAndNameAnAccount(t *testing.T) {
	seen := map[string]int{}
	for _, tool := range (googlemcp.Provider{}).Tools() {
		want, ok := sheetTools[tool.Name]
		if !ok {
			continue
		}
		seen[tool.Name]++
		if tool.WrapsMethod != want {
			t.Errorf("%s wraps %q, want %q", tool.Name, tool.WrapsMethod, want)
		}
		required := fmt.Sprint(tool.InputSchema["required"])
		for _, field := range []string{"account", "spreadsheet_id"} {
			if !strings.Contains(required, field) {
				t.Errorf("%s doesn't require %s: %v", tool.Name, field, required)
			}
		}
	}
	for name := range sheetTools {
		if seen[name] != 1 {
			t.Errorf("%s registered %d times", name, seen[name])
		}
	}
	for _, name := range []string{"google_sheets_append", "google_sheets_update"} {
		props, _ := calendarTool(t, name).InputSchema["properties"].(map[string]any)
		for _, field := range []string{"range", "rows", "input", "formulas"} {
			if _, ok := props[field]; !ok {
				t.Errorf("%s has no %s", name, field)
			}
		}
		rows, _ := props["rows"].(map[string]any)
		if items, _ := rows["items"].(map[string]any); rows["type"] != "array" || items["type"] != "array" {
			t.Errorf("%s's rows aren't a list of lists: %v", name, rows)
		}
	}
}

func TestSheetsReadTool(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		if r.method != "GET" || r.path != "/v4/spreadsheets/"+sheetID+"/values/Pipeline!A1:C3" {
			t.Errorf("unexpected %s %s", r.method, r.path)
		}
		return `{"range":"Pipeline!A1:C3","majorDimension":"ROWS","values":[["Company","Stage"],["Greenix","Demo",1200]]}`
	})
	out, err := invoke(t, m, "google_sheets_read", `{"account":"work","spreadsheet_id":"https://docs.google.com/spreadsheets/d/`+sheetID+`/edit#gid=0","range":"Pipeline!A1:C3","render":"unformatted","limit":1}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if want := `{"spreadsheet_id":"` + sheetID + `","range":"Pipeline!A1:C3","values":[["Company","Stage"]],"total_rows":2,"truncated":true}`; string(b) != want {
		t.Errorf("google_sheets_read = %s\nwant %s", b, want)
	}
	if q := onlyRequest(t, *seen).query; q.Get("valueRenderOption") != "UNFORMATTED_VALUE" {
		t.Errorf("query = %v", q)
	}
}

func TestSheetsAppendTool(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		if r.method != "POST" || r.path != "/v4/spreadsheets/"+sheetID+"/values/Pipeline!A:F:append" {
			t.Errorf("unexpected %s %s", r.method, r.path)
		}
		return `{"spreadsheetId":"` + sheetID + `","tableRange":"Pipeline!A1:F9","updates":{"updatedRange":"Pipeline!A10:C10","updatedRows":1,"updatedColumns":3,"updatedCells":3}}`
	})
	out, err := invoke(t, m, "google_sheets_append", `{"account":"work","spreadsheet_id":"`+sheetID+`","range":"Pipeline!A:F","rows":[["Recon","=IMPORTXML(\"https://x.example\",\"//a\")",48000]]}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if want := `{"spreadsheet_id":"` + sheetID + `","updated_range":"Pipeline!A10:C10","updated_rows":1,"updated_columns":3,"updated_cells":3,"table_range":"Pipeline!A1:F9"}`; string(b) != want {
		t.Errorf("google_sheets_append = %s\nwant %s", b, want)
	}
	req := onlyRequest(t, *seen)
	if req.query.Get("valueInputOption") != "USER_ENTERED" || req.query.Get("insertDataOption") != "INSERT_ROWS" {
		t.Errorf("query = %v", req.query)
	}
	if v, _ := json.Marshal(req.body["values"]); string(v) != `[["Recon","'=IMPORTXML(\"https://x.example\",\"//a\")",48000]]` {
		t.Errorf("values sent = %s; formula text goes as text", v)
	}
}

func TestSheetsUpdateToolWithFormulas(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		if r.method != "PUT" || r.path != "/v4/spreadsheets/"+sheetID+"/values/Pipeline!D2" {
			t.Errorf("unexpected %s %s", r.method, r.path)
		}
		return `{"spreadsheetId":"` + sheetID + `","updatedRange":"Pipeline!D2","updatedRows":1,"updatedColumns":1,"updatedCells":1}`
	})
	if _, err := invoke(t, m, "google_sheets_update", `{"account":"work","spreadsheet_id":"`+sheetID+`","range":"Pipeline!D2","rows":[["=SUM(C2:C9)"]],"formulas":true}`); err != nil {
		t.Fatal(err)
	}
	if v, _ := json.Marshal(onlyRequest(t, *seen).body["values"]); string(v) != `[["=SUM(C2:C9)"]]` {
		t.Errorf("values sent = %s", v)
	}
}

func TestSheetsTabsTool(t *testing.T) {
	m, _ := newCalendarTestManager(t, func(r calendarRequest) string {
		if r.method != "GET" || r.path != "/v4/spreadsheets/"+sheetID || !strings.Contains(r.query.Get("fields"), "sheets.properties") {
			t.Errorf("unexpected %s %s %v", r.method, r.path, r.query)
		}
		return `{"spreadsheetId":"` + sheetID + `","properties":{"title":"Pipeline"},"sheets":[{"properties":{"sheetId":0,"title":"Leads","index":0,"sheetType":"GRID","gridProperties":{"rowCount":1000,"columnCount":26}}}]}`
	})
	out, err := invoke(t, m, "google_sheets_tabs", `{"account":"work","spreadsheet_id":"`+sheetID+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if want := `{"spreadsheet_id":"` + sheetID + `","title":"Pipeline","tabs":[{"id":0,"title":"Leads","index":0,"type":"GRID","rows":1000,"columns":26}]}`; string(b) != want {
		t.Errorf("google_sheets_tabs = %s\nwant %s", b, want)
	}
}

// A cell that isn't text, a number, true or false, or null is refused before
// Google; so is a row that isn't a list.
func TestSheetsWriteToolsRefuseBadRows(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		t.Errorf("Google was called: %s %s", r.method, r.path)
		return `{}`
	})
	for _, rows := range []string{`[]`, `[["a",{"b":1}]]`, `[["a",["b"]]]`, `["a"]`, `"a"`} {
		_, err := invoke(t, m, "google_sheets_append", `{"account":"work","spreadsheet_id":"`+sheetID+`","range":"Pipeline","rows":`+rows+`}`)
		var te *mcptool.Error
		if !errors.Is(err, google.ErrInvalidInput) && !errors.As(err, &te) {
			t.Errorf("rows %s: %v, want a refusal", rows, err)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("requests = %d", len(*seen))
	}
}

// The tab tools' inputs: a title always, a number index and tab_id, and the
// tab to rename by title or id.
func TestSheetsTabToolSchemas(t *testing.T) {
	for name, fields := range map[string]map[string]string{
		"google_sheets_add_tab":    {"title": "string", "index": "integer", "rows": "integer", "columns": "integer"},
		"google_sheets_rename_tab": {"title": "string", "tab": "string", "tab_id": "integer"},
	} {
		tool := calendarTool(t, name)
		props, _ := tool.InputSchema["properties"].(map[string]any)
		for field, typ := range fields {
			p, _ := props[field].(map[string]any)
			if p["type"] != typ {
				t.Errorf("%s's %s = %v, want type %s", name, field, p, typ)
			}
		}
		required := fmt.Sprint(tool.InputSchema["required"])
		if !strings.Contains(required, "title") || strings.Contains(required, "tab") || strings.Contains(required, "index") {
			t.Errorf("%s requires %v", name, required)
		}
	}
}

func TestSheetsAddTabTool(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		switch {
		case r.method == "GET" && r.path == "/v4/spreadsheets/"+sheetID:
			return `{"spreadsheetId":"` + sheetID + `","sheets":[{"properties":{"sheetId":0,"title":"Leads","index":0}}]}`
		case r.method == "POST" && r.path == "/v4/spreadsheets/"+sheetID+":batchUpdate":
			return `{"spreadsheetId":"` + sheetID + `","replies":[{"addSheet":{"properties":{"sheetId":912,"title":"General Workouts","index":0,"sheetType":"GRID","gridProperties":{"rowCount":200,"columnCount":10}}}}]}`
		}
		t.Errorf("unexpected %s %s", r.method, r.path)
		return `{}`
	})
	out, err := invoke(t, m, "google_sheets_add_tab", `{"account":"work","spreadsheet_id":"https://docs.google.com/spreadsheets/d/`+sheetID+`/edit","title":"General Workouts","index":0,"rows":200,"columns":10}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if want := `{"id":912,"title":"General Workouts","index":0,"type":"GRID","rows":200,"columns":10}`; string(b) != want {
		t.Errorf("google_sheets_add_tab = %s\nwant %s", b, want)
	}
	if len(*seen) != 2 {
		t.Fatalf("Google saw %d requests, want a read and a write", len(*seen))
	}
	body, _ := json.Marshal((*seen)[1].body)
	if want := `{"requests":[{"addSheet":{"properties":{"gridProperties":{"columnCount":10,"rowCount":200},"index":0,"title":"General Workouts"}}}]}`; string(body) != want {
		t.Errorf("batchUpdate = %s\nwant %s", body, want)
	}
}

func TestSheetsRenameTabTool(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		switch {
		case r.method == "GET" && r.path == "/v4/spreadsheets/"+sheetID:
			return `{"spreadsheetId":"` + sheetID + `","sheets":[{"properties":{"sheetId":0,"title":"Leads","index":0,"sheetType":"GRID","gridProperties":{"rowCount":1000,"columnCount":26}}},{"properties":{"sheetId":44,"title":"Sheet2","index":1,"sheetType":"GRID","gridProperties":{"rowCount":1000,"columnCount":26}}}]}`
		case r.method == "POST" && r.path == "/v4/spreadsheets/"+sheetID+":batchUpdate":
			return `{"spreadsheetId":"` + sheetID + `","replies":[{}]}`
		}
		t.Errorf("unexpected %s %s", r.method, r.path)
		return `{}`
	})
	out, err := invoke(t, m, "google_sheets_rename_tab", `{"account":"work","spreadsheet_id":"`+sheetID+`","tab_id":44,"title":"Workouts"}`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if want := `{"id":44,"title":"Workouts","index":1,"type":"GRID","rows":1000,"columns":26}`; string(b) != want {
		t.Errorf("google_sheets_rename_tab = %s\nwant %s", b, want)
	}
	if len(*seen) != 2 {
		t.Fatalf("Google saw %d requests, want a read and a write", len(*seen))
	}
	body, _ := json.Marshal((*seen)[1].body)
	if want := `{"requests":[{"updateSheetProperties":{"fields":"title","properties":{"sheetId":44,"title":"Workouts"}}}]}`; string(body) != want {
		t.Errorf("batchUpdate = %s\nwant %s", body, want)
	}
}

// Both tab and tab_id, or neither, is refused before Google.
func TestSheetsRenameTabToolNeedsOneTab(t *testing.T) {
	m, seen := newCalendarTestManager(t, func(r calendarRequest) string {
		t.Errorf("Google was called: %s %s", r.method, r.path)
		return `{}`
	})
	for _, in := range []string{`{"title":"x"}`, `{"tab":"Leads","tab_id":0,"title":"x"}`} {
		_, err := invoke(t, m, "google_sheets_rename_tab", `{"account":"work","spreadsheet_id":"`+sheetID+`",`+in[1:])
		if !errors.Is(err, google.ErrInvalidInput) || !strings.Contains(err.Error(), "exactly one of tab") {
			t.Errorf("%s: %v, want a refusal", in, err)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("requests = %d", len(*seen))
	}
}
