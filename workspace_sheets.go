package google

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

func sheetOperations() []operation {
	book := id("spreadsheet_id")
	tab := number("sheet_id", "Numeric tab ID (gid), including zero", 0, 2147483647)
	row := number("row", "Zero-based row", 0, 9999999)
	column := number("column", "Zero-based column", 0, 18277)
	grid := record("grid", "Sheets GridRange with sheetId and explicit start/end row and column indices")
	formulas := optional(flag("formulas", "Allow formula values and custom formulas in native requests"))
	ops := []operation{
		writeOp("sheets_create", "Create an empty spreadsheet", []argument{text("title", "Spreadsheet title")}, func(w *workspaceCall) (any, error) {
			return w.request("POST", sheetAPI.host, sheetAPI.root, nil, object{"properties": w.fields("title")})
		}),
		writeOp("sheets_clear", "Clear values in an explicit A1 range, preserving formatting", []argument{book, text("range", "A1 range including tab name, such as Orders!A2:D5")}, func(w *workspaceCall) (any, error) {
			r, err := cleanSheetRange(w.str("range"))
			if err != nil || !strings.Contains(r, "!") || strings.ContainsAny(r, "/\\") {
				return nil, ErrInvalidInput
			}
			return w.request("POST", sheetAPI.host, sheetAPI.path(w)+"/values/"+url.PathEscape(r)+":clear", nil, object{})
		}),
		writeOp("sheets_delete_tab", "Delete a sheet by numeric tab ID", []argument{book, tab}, func(w *workspaceCall) (any, error) {
			return sheetAPI.batch(w, false, object{"deleteSheet": object{"sheetId": w.input["sheet_id"]}})
		}),
		writeOp("sheets_format", "Update formatting in a bounded grid, including number formats", []argument{book, grid, record("format", "Sheets CellFormat fields to apply")}, func(w *workspaceCall) (any, error) {
			format := w.input["format"].(object)
			if len(format) == 0 {
				return nil, ErrInvalidInput
			}
			var mask []string
			for k := range format {
				if k == "" || strings.ContainsAny(k, ".*(),") {
					return nil, ErrInvalidInput
				}
				mask = append(mask, "userEnteredFormat."+k)
			}
			slices.Sort(mask)
			return gridBatch(w, "repeatCell", object{"cell": object{"userEnteredFormat": format}, "fields": strings.Join(mask, ",")})
		}),
		writeOp("sheets_sort", "Sort a bounded grid using ordered Sheets SortSpec entries", []argument{book, grid, array("sort_specs", "object", "SortSpec objects with dimensionIndex and sortOrder")}, func(w *workspaceCall) (any, error) {
			return gridBatch(w, "sortRange", object{"sortSpecs": w.list("sort_specs")})
		}),
		writeOp("sheets_filter", "Set the basic filter for a bounded grid", []argument{book, grid, optional(array("filter_specs", "object", "Sheets FilterSpec objects")), formulas}, func(w *workspaceCall) (any, error) {
			if !validGrid(w.input["grid"].(object)) {
				return nil, ErrInvalidInput
			}
			f := object{"range": w.input["grid"]}
			if v := w.list("filter_specs"); v != nil {
				f["filterSpecs"] = v
			}
			return sheetRequest(w, "setBasicFilter", object{"filter": f})
		}),
		writeOp("sheets_filter_clear", "Remove a tab's basic filter", []argument{book, tab}, func(w *workspaceCall) (any, error) {
			return sheetAPI.batch(w, false, object{"clearBasicFilter": object{"sheetId": w.input["sheet_id"]}})
		}),
		writeOp("sheets_freeze", "Set the number of frozen rows and columns; zero unfreezes", []argument{book, tab, number("rows", "Rows to freeze", 0, 9999999), number("columns", "Columns to freeze", 0, 18277)}, func(w *workspaceCall) (any, error) {
			grid := object{"frozenRowCount": w.input["rows"], "frozenColumnCount": w.input["columns"]}
			return sheetAPI.batch(w, false, object{"updateSheetProperties": object{
				"properties": object{"sheetId": w.input["sheet_id"], "gridProperties": grid},
				"fields":     "gridProperties.frozenRowCount,gridProperties.frozenColumnCount",
			}})
		}),
		writeOp("sheets_data_validation", "Apply a Sheets data validation rule to a bounded grid", []argument{book, grid, record("rule", "Sheets DataValidationRule"), formulas}, func(w *workspaceCall) (any, error) {
			return gridBatch(w, "setDataValidation", w.fields("rule"))
		}),
		writeOp("sheets_conditional_format", "Add a conditional formatting rule at a specific priority", []argument{book, record("rule", "ConditionalFormatRule including ranges"), number("index", "Zero-based priority", 0, 10000), formulas}, func(w *workspaceCall) (any, error) {
			return sheetRequest(w, "addConditionalFormatRule", w.fields("rule", "index"))
		}),
		writeOp("sheets_add_chart", "Add an embedded chart to a spreadsheet", []argument{book, record("chart", "Sheets EmbeddedChart with spec and position")}, func(w *workspaceCall) (any, error) {
			return sheetRequest(w, "addChart", w.fields("chart"))
		}),
		writeOp("sheets_add_pivot_table", "Create a pivot table at a specific cell", []argument{book, tab, row, column, record("pivot", "Sheets PivotTable with source, rows and values"), formulas}, func(w *workspaceCall) (any, error) {
			cell := object{"pivotTable": w.input["pivot"]}
			return sheetRequest(w, "updateCells", object{"start": w.coordinate(), "rows": []any{object{"values": []any{cell}}}, "fields": "pivotTable"})
		}),
		writeOp("sheets_comment_create", "Anchor a comment to a specific cell by tab ID and zero-based coordinates", []argument{book, tab, row, column, commentArg}, func(w *workspaceCall) (any, error) {
			if len(w.str("content")) > 2048 {
				return nil, ErrInvalidInput
			}
			return sheetAPI.batch(w, false, object{"insertComment": object{"coordinate": w.coordinate(), "content": w.str("content")}})
		}),
		writeOp("sheets_batch_update", "Apply native Sheets v4 requests, including structural edits and formatting",
			[]argument{book, array("requests", "object", "Sheets v4 Request objects; one operation per item"), formulas}, func(w *workspaceCall) (any, error) {
				if err := checkSheetFormulas(w, w.list("requests")); err != nil {
					return nil, err
				}
				return sheetAPI.rawBatch(w)
			}),
	}
	return append(ops, sheetAPI.discussionOps("sheets")...)
}

func (w *workspaceCall) coordinate() object {
	return object{"sheetId": w.input["sheet_id"], "rowIndex": w.input["row"], "columnIndex": w.input["column"]}
}
func validGrid(g object) bool {
	for _, k := range []string{"sheetId", "startRowIndex", "endRowIndex", "startColumnIndex", "endColumnIndex"} {
		if !number(k, "", 0, 2147483647).valid(g[k]) {
			return false
		}
	}
	return g["startRowIndex"].(float64) < g["endRowIndex"].(float64) && g["startColumnIndex"].(float64) < g["endColumnIndex"].(float64)
}
func gridBatch(w *workspaceCall, name string, b object) (any, error) {
	if !validGrid(w.input["grid"].(object)) {
		return nil, fmt.Errorf("%w: expected a bounded GridRange", ErrInvalidInput)
	}
	b["range"] = w.input["grid"]
	return sheetRequest(w, name, b)
}
func sheetRequest(w *workspaceCall, name string, b object) (any, error) {
	req := object{name: b}
	if err := checkSheetFormulas(w, req); err != nil {
		return nil, err
	}
	return sheetAPI.batch(w, false, req)
}

// Native cell values have an explicit formulaValue. Some other requests
// interpret arbitrary input or copy existing formulas, so require opt-in too.
func checkSheetFormulas(w *workspaceCall, v any) error {
	if w.input["formulas"] == true {
		return nil
	}
	switch value := v.(type) {
	case object:
		for k, child := range value {
			// Protobuf JSON readers also accept the original snake_case field names.
			switch strings.ToLower(strings.ReplaceAll(k, "_", "")) {
			case "formulavalue", "formula", "pastedata", "findreplace", "autofill", "copypaste", "cutpaste", "texttocolumns":
				return fmt.Errorf("%w: %s requires formulas=true", ErrInvalidInput, k)
			case "type", "userenteredvalue":
				if s, ok := child.(string); ok && (s == "CUSTOM_FORMULA" || strings.HasPrefix(strings.TrimSpace(s), "=")) {
					return fmt.Errorf("%w: formulas require formulas=true", ErrInvalidInput)
				}
			}
			if err := checkSheetFormulas(w, child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range value {
			if err := checkSheetFormulas(w, child); err != nil {
				return err
			}
		}
	}
	return nil
}
