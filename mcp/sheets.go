package mcp

import (
	"context"

	google "github.com/teslashibe/google-go"
	"github.com/teslashibe/mcptool"
)

// The Google Sheets tools. Every one names an account, as the Gmail tools do.

type sheetsTabsInput struct {
	Account       string `json:"account" jsonschema:"description=account alias or email,required"`
	SpreadsheetID string `json:"spreadsheet_id" jsonschema:"description=the spreadsheet's id or its docs.google.com/spreadsheets/d/ URL,required"`
}

type sheetsReadInput struct {
	Account       string `json:"account" jsonschema:"description=account alias or email,required"`
	SpreadsheetID string `json:"spreadsheet_id" jsonschema:"description=the spreadsheet's id or its docs.google.com/spreadsheets/d/ URL,required"`
	Range         string `json:"range" jsonschema:"description=A1 range such as Pipeline!A1:F50 or Pipeline!A:F; a tab's name reads all of it,required"`
	Render        string `json:"render,omitempty" jsonschema:"description=formatted (as Sheets shows them) or unformatted (plain numbers) or formula (formulas as written),enum=formatted,enum=unformatted,enum=formula,default=formatted"`
	Limit         int    `json:"limit,omitempty" jsonschema:"description=max rows answered,minimum=1,maximum=5000,default=500"`
}

type sheetsWriteInput struct {
	Account       string  `json:"account" jsonschema:"description=account alias or email,required"`
	SpreadsheetID string  `json:"spreadsheet_id" jsonschema:"description=the spreadsheet's id or its docs.google.com/spreadsheets/d/ URL,required"`
	Range         string  `json:"range" jsonschema:"description=A1 range; append adds the rows after the table it finds (Pipeline or Pipeline!A:F) and update starts at its top-left cell,required"`
	Rows          [][]any `json:"rows" jsonschema:"description=rows of cell values (text or number or true/false; null leaves a cell as it is and an empty string empties it); 1 to 1000 rows and 10000 cells,required"`
	Input         string  `json:"input,omitempty" jsonschema:"description=user_entered parses values as a person typing them (numbers and dates and percentages); raw stores them exactly as given,enum=user_entered,enum=raw,default=user_entered"`
	Formulas      bool    `json:"formulas,omitempty" jsonschema:"description=write text starting with = (or + or - or @) as a formula; off it is written as text"`
}

type sheetsAddTabInput struct {
	Account       string `json:"account" jsonschema:"description=account alias or email,required"`
	SpreadsheetID string `json:"spreadsheet_id" jsonschema:"description=the spreadsheet's id or its docs.google.com/spreadsheets/d/ URL,required"`
	Title         string `json:"title" jsonschema:"description=the new tab's name: 1 to 100 characters and not another tab's (ignoring case),required"`
	Index         *int64 `json:"index,omitempty" jsonschema:"description=0-based position among the tabs; left out or past the last tab it goes last,minimum=0"`
	Rows          int64  `json:"rows,omitempty" jsonschema:"description=rows in the tab's grid,minimum=1,default=1000"`
	Columns       int64  `json:"columns,omitempty" jsonschema:"description=columns in the tab's grid,minimum=1,default=26"`
}

type sheetsRenameTabInput struct {
	Account       string `json:"account" jsonschema:"description=account alias or email,required"`
	SpreadsheetID string `json:"spreadsheet_id" jsonschema:"description=the spreadsheet's id or its docs.google.com/spreadsheets/d/ URL,required"`
	Tab           string `json:"tab,omitempty" jsonschema:"description=the tab's current title; give this or tab_id but not both"`
	TabID         *int64 `json:"tab_id,omitempty" jsonschema:"description=the tab's id (its gid as google_sheets_tabs answers it); give this or tab but not both"`
	Title         string `json:"title" jsonschema:"description=the tab's new name: 1 to 100 characters and not another tab's (ignoring case),required"`
}

func sheetsAddTab(ctx context.Context, m *google.Manager, in sheetsAddTabInput) (any, error) {
	return m.AddSheetTab(ctx, in.Account, in.SpreadsheetID, google.SheetTabAdd{Title: in.Title, Index: in.Index, Rows: in.Rows, Columns: in.Columns})
}

func sheetsRenameTab(ctx context.Context, m *google.Manager, in sheetsRenameTabInput) (any, error) {
	return m.RenameSheetTab(ctx, in.Account, in.SpreadsheetID, google.SheetTabRename{Tab: in.Tab, TabID: in.TabID, Title: in.Title})
}

func sheetsTabs(ctx context.Context, m *google.Manager, in sheetsTabsInput) (any, error) {
	return m.ListSheetTabs(ctx, in.Account, in.SpreadsheetID)
}

func sheetsRead(ctx context.Context, m *google.Manager, in sheetsReadInput) (any, error) {
	return m.ReadSheetRange(ctx, in.Account, in.SpreadsheetID, google.SheetReadRequest{Range: in.Range, Render: in.Render, Limit: in.Limit})
}

func sheetsAppend(ctx context.Context, m *google.Manager, in sheetsWriteInput) (any, error) {
	return m.AppendSheetRows(ctx, in.Account, in.SpreadsheetID, sheetWrite(in))
}

func sheetsUpdate(ctx context.Context, m *google.Manager, in sheetsWriteInput) (any, error) {
	return m.UpdateSheetRange(ctx, in.Account, in.SpreadsheetID, sheetWrite(in))
}

func sheetWrite(in sheetsWriteInput) google.SheetWriteRequest {
	return google.SheetWriteRequest{Range: in.Range, Rows: in.Rows, Input: in.Input, Formulas: in.Formulas}
}

var sheetsTools = []mcptool.Tool{
	mcptool.Define[*google.Manager, sheetsTabsInput](
		"google_sheets_tabs",
		"List a Google Sheets spreadsheet's title and its tabs, with each tab's id and size",
		"ListSheetTabs",
		sheetsTabs,
	),
	mcptool.Define[*google.Manager, sheetsAddTabInput](
		"google_sheets_add_tab",
		"Add a tab to an existing Google Sheets spreadsheet, last or at an index, and answer it with its id",
		"AddSheetTab",
		sheetsAddTab,
	),
	mcptool.Define[*google.Manager, sheetsRenameTabInput](
		"google_sheets_rename_tab",
		"Rename a tab of a Google Sheets spreadsheet, found by its current title (tab) or its id (tab_id)",
		"RenameSheetTab",
		sheetsRenameTab,
	),
	mcptool.Define[*google.Manager, sheetsReadInput](
		"google_sheets_read",
		"Read a range of a Google Sheet in A1 notation (e.g. Pipeline!A1:F50) as rows of cell values",
		"ReadSheetRange",
		sheetsRead,
	),
	mcptool.Define[*google.Manager, sheetsWriteInput](
		"google_sheets_append",
		"Append rows after the table in a Google Sheet range; text starting with = stays text unless formulas is true",
		"AppendSheetRows",
		sheetsAppend,
	),
	mcptool.Define[*google.Manager, sheetsWriteInput](
		"google_sheets_update",
		"Write rows into a Google Sheet range from its top-left cell; text starting with = stays text unless formulas is true",
		"UpdateSheetRange",
		sheetsUpdate,
	),
}

func init() {
	// Provider.Tools lists the unified tools last; these follow them.
	unifiedTools = append(unifiedTools, sheetsTools...)
}
