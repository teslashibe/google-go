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
