package google

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/oauth2"
	"google.golang.org/api/option"
	sheetsapi "google.golang.org/api/sheets/v4"
)

// Google Sheets, for one account at a time: list a spreadsheet's tabs, read a
// range, append rows after a table, and write a range.
//
// The calls need the spreadsheets scope, or drive, which the Sheets API takes
// too; the default consent asks for both.
//
// Writes are parsed as a person typing them (numbers, dates and percentages
// become numbers) unless the input is raw. Text that would start a formula
// (=, @, or + or - other than a number such as -12, -$500 or +3%, their
// full-width forms too, after any spaces or invisible characters) is written
// as text unless the call asks for formulas, so a value copied from a message
// or a page never runs as a formula; IMPORTXML or IMAGE, for one, would send
// the sheet's cells to the address it names.
//
// A range that is a tab's bare name and also reads as a cell (Q4, FY2026) is
// sent quoted, so Sheets takes the tab rather than that cell of the first tab.

func init() {
	// The default consent covers every API this package has tools for.
	defaultGoogleScopes = append(defaultGoogleScopes, sheetsapi.SpreadsheetsScope)
}

// SheetsScopes are the OAuth scopes the Sheets calls need: spreadsheets, to
// read and write the account's spreadsheets.
func SheetsScopes() []string {
	return []string{sheetsapi.SpreadsheetsScope}
}

const (
	// sheetRangeMax bounds an A1 range's length, in characters.
	sheetRangeMax = 500
	// sheetReadDefault and sheetReadMax bound the rows a read answers.
	sheetReadDefault = 500
	sheetReadMax     = 5000
	// sheetWriteRowsMax and sheetWriteCellsMax bound one write.
	sheetWriteRowsMax  = 1000
	sheetWriteCellsMax = 10000
	// sheetCellMax is Google's own limit on a cell's text, in characters.
	sheetCellMax = 50000
)

// Input modes of a write.
const (
	// SheetInputUserEntered parses each value as a person typing it into
	// Sheets: numbers, dates and percentages become numbers. The default.
	SheetInputUserEntered = "user_entered"
	// SheetInputRaw stores each value exactly as given: text stays text.
	SheetInputRaw = "raw"
)

// Render modes of a read.
const (
	// SheetRenderFormatted reads values as Sheets shows them ("$1,200.00",
	// "12/3/2026"). The default.
	SheetRenderFormatted = "formatted"
	// SheetRenderUnformatted reads numbers unformatted (1200), dates as
	// Sheets shows them.
	SheetRenderUnformatted = "unformatted"
	// SheetRenderFormula reads each formula as written (=SUM(B2:B9)).
	SheetRenderFormula = "formula"
)

var (
	// spreadsheetIDPattern is a spreadsheet's id, as in its URL.
	spreadsheetIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{10,128}$`)
	// signedNumber is signed text a person types as a number: the sign, a
	// currency symbol before or after, digits with any locale's separators
	// (1,200.50, 1.234,56, 12:30), an exponent, a percent. A space may stand
	// beside the sign or the currency, never between digits (+1 555 0100 is
	// a phone number, which Sheets would read as a broken formula).
	signedNumber = regexp.MustCompile(`^[+-]\p{Zs}?\p{Sc}?\p{Zs}?[0-9.,:'’]*[0-9][0-9.,:'’]*([eE][+-]?[0-9]+)?(\p{Zs}?\p{Sc}|%)?$`)
	// cellLike is a bare range Sheets reads as cells: A1, FY2026, A1:C9,
	// A:C or 2:9.
	cellLike = regexp.MustCompile(`^([A-Za-z]{1,3}[0-9]+(:[A-Za-z]{1,3}[0-9]*)?|[A-Za-z]{1,3}:[A-Za-z]{1,3}|[0-9]+:[0-9]+)$`)
)

// Spreadsheet is a spreadsheet's title and its tabs.
type Spreadsheet struct {
	SpreadsheetID string     `json:"spreadsheet_id"`
	Title         string     `json:"title"`
	URL           string     `json:"url,omitempty"`
	Tabs          []SheetTab `json:"tabs"`
}

// SheetTab is one tab (sheet) of a spreadsheet. ID is its gid, as in the
// spreadsheet's URL; Rows and Columns its grid's size.
type SheetTab struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Index   int64  `json:"index"`
	Type    string `json:"type,omitempty"`
	Rows    int64  `json:"rows,omitempty"`
	Columns int64  `json:"columns,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`
}

// SheetReadRequest is a range to read.
type SheetReadRequest struct {
	// Range is in A1 notation: "Pipeline!A1:F50", "Pipeline!A:F", or a tab's
	// name for all of it.
	Range string `json:"range"`
	// Render is SheetRenderFormatted (default), SheetRenderUnformatted or
	// SheetRenderFormula.
	Render string `json:"render,omitempty"`
	// Limit is the most rows answered: 1 to 5000, default 500.
	Limit int `json:"limit,omitempty"`
}

// SheetValues is a range's values, row by row. Range is the range Google
// read, which ends at the last row and column holding a value; TotalRows is
// how many rows that is, and Truncated says Values holds only the first
// Limit of them.
type SheetValues struct {
	SpreadsheetID string  `json:"spreadsheet_id"`
	Range         string  `json:"range"`
	Values        [][]any `json:"values"`
	TotalRows     int     `json:"total_rows"`
	Truncated     bool    `json:"truncated,omitempty"`
}

// SheetWriteRequest is rows of values to append or write.
type SheetWriteRequest struct {
	// Range is in A1 notation. An append adds the rows after the table the
	// range finds ("Pipeline" or "Pipeline!A:F"); a write starts at the
	// range's top-left cell.
	Range string `json:"range"`
	// Rows are the values, row by row: text, numbers, true or false, or null
	// to leave a cell as it is ("" empties it). 1 to 1000 rows and 10,000
	// cells.
	Rows [][]any `json:"rows"`
	// Input is SheetInputUserEntered (default) or SheetInputRaw.
	Input string `json:"input,omitempty"`
	// Formulas writes text starting with = (or +, - or @) as a formula. Off,
	// such text is written as text. User-entered input only.
	Formulas bool `json:"formulas,omitempty"`
}

// SheetWriteResult is what a write changed. TableRange, for an append, is
// the table the rows went after.
type SheetWriteResult struct {
	SpreadsheetID  string `json:"spreadsheet_id"`
	UpdatedRange   string `json:"updated_range"`
	UpdatedRows    int64  `json:"updated_rows"`
	UpdatedColumns int64  `json:"updated_columns"`
	UpdatedCells   int64  `json:"updated_cells"`
	TableRange     string `json:"table_range,omitempty"`
}

// ListSheetTabs reads a spreadsheet's title and its tabs. spreadsheetID is the
// spreadsheet's id or its docs.google.com URL.
func (m *Manager) ListSheetTabs(ctx context.Context, account, spreadsheetID string) (Spreadsheet, error) {
	id, err := cleanSpreadsheetID(spreadsheetID)
	if err != nil {
		return Spreadsheet{}, err
	}
	svc, err := m.sheetsFor(ctx, account)
	if err != nil {
		return Spreadsheet{}, err
	}
	res, err := withBackoff(ctx, func() (*sheetsapi.Spreadsheet, error) {
		return svc.Spreadsheets.Get(id).
			Fields("spreadsheetId,spreadsheetUrl,properties.title,sheets.properties(sheetId,title,index,sheetType,hidden,gridProperties(rowCount,columnCount))").
			Context(ctx).Do()
	})
	if err != nil {
		return Spreadsheet{}, err
	}
	out := Spreadsheet{SpreadsheetID: res.SpreadsheetId, URL: res.SpreadsheetUrl, Tabs: []SheetTab{}}
	if out.SpreadsheetID == "" {
		out.SpreadsheetID = id
	}
	if res.Properties != nil {
		out.Title = res.Properties.Title
	}
	for _, s := range res.Sheets {
		if s == nil || s.Properties == nil {
			continue
		}
		p := s.Properties
		tab := SheetTab{ID: p.SheetId, Title: p.Title, Index: p.Index, Type: p.SheetType, Hidden: p.Hidden}
		if p.GridProperties != nil {
			tab.Rows, tab.Columns = p.GridProperties.RowCount, p.GridProperties.ColumnCount
		}
		out.Tabs = append(out.Tabs, tab)
	}
	return out, nil
}

// ReadSheetRange reads a range's values, row by row, up to req.Limit rows.
func (m *Manager) ReadSheetRange(ctx context.Context, account, spreadsheetID string, req SheetReadRequest) (SheetValues, error) {
	id, err := cleanSpreadsheetID(spreadsheetID)
	if err != nil {
		return SheetValues{}, err
	}
	rng, err := cleanSheetRange(req.Range)
	if err != nil {
		return SheetValues{}, err
	}
	var render string
	switch strings.TrimSpace(req.Render) {
	case "", SheetRenderFormatted:
		render = "FORMATTED_VALUE"
	case SheetRenderUnformatted:
		render = "UNFORMATTED_VALUE"
	case SheetRenderFormula:
		render = "FORMULA"
	default:
		return SheetValues{}, fmt.Errorf("%w: render is %s, %s or %s", ErrInvalidInput, SheetRenderFormatted, SheetRenderUnformatted, SheetRenderFormula)
	}
	limit := normalizeLimit(req.Limit, sheetReadDefault, sheetReadMax)
	svc, err := m.sheetsFor(ctx, account)
	if err != nil {
		return SheetValues{}, err
	}
	if rng, err = tabRange(ctx, svc, id, rng); err != nil {
		return SheetValues{}, err
	}
	res, err := withBackoff(ctx, func() (*sheetsapi.ValueRange, error) {
		call := svc.Spreadsheets.Values.Get(id, rng).MajorDimension("ROWS").ValueRenderOption(render)
		if render != "FORMATTED_VALUE" {
			// Dates as Sheets shows them, not as serial numbers.
			call = call.DateTimeRenderOption("FORMATTED_STRING")
		}
		return call.Context(ctx).Do()
	})
	if err != nil {
		return SheetValues{}, err
	}
	out := SheetValues{SpreadsheetID: id, Range: res.Range, Values: [][]any{}, TotalRows: len(res.Values)}
	for _, row := range res.Values {
		if len(out.Values) == limit {
			out.Truncated = true
			break
		}
		if row == nil {
			row = []any{}
		}
		out.Values = append(out.Values, row)
	}
	return out, nil
}

// AppendSheetRows adds rows after the table req.Range finds: Google looks for
// the table in the range and writes the rows below its last row, inserting
// whole new rows so nothing below the table is overwritten (cells beside the
// new rows move down with them).
func (m *Manager) AppendSheetRows(ctx context.Context, account, spreadsheetID string, req SheetWriteRequest) (SheetWriteResult, error) {
	id, rng, input, rows, err := cleanSheetWrite(spreadsheetID, req)
	if err != nil {
		return SheetWriteResult{}, err
	}
	svc, err := m.sheetsFor(ctx, account)
	if err != nil {
		return SheetWriteResult{}, err
	}
	if rng, err = tabRange(ctx, svc, id, rng); err != nil {
		return SheetWriteResult{}, err
	}
	res, err := withBackoff(ctx, func() (*sheetsapi.AppendValuesResponse, error) {
		return svc.Spreadsheets.Values.Append(id, rng, &sheetsapi.ValueRange{MajorDimension: "ROWS", Values: rows}).
			ValueInputOption(input).InsertDataOption("INSERT_ROWS").Context(ctx).Do()
	})
	if err != nil {
		return SheetWriteResult{}, err
	}
	out := SheetWriteResult{SpreadsheetID: id, TableRange: res.TableRange}
	if u := res.Updates; u != nil {
		out.UpdatedRange, out.UpdatedRows, out.UpdatedColumns, out.UpdatedCells = u.UpdatedRange, u.UpdatedRows, u.UpdatedColumns, u.UpdatedCells
	}
	return out, nil
}

// UpdateSheetRange writes rows into req.Range, starting at its top-left cell:
// each value replaces the cell's, and a null leaves the cell as it is.
func (m *Manager) UpdateSheetRange(ctx context.Context, account, spreadsheetID string, req SheetWriteRequest) (SheetWriteResult, error) {
	id, rng, input, rows, err := cleanSheetWrite(spreadsheetID, req)
	if err != nil {
		return SheetWriteResult{}, err
	}
	svc, err := m.sheetsFor(ctx, account)
	if err != nil {
		return SheetWriteResult{}, err
	}
	if rng, err = tabRange(ctx, svc, id, rng); err != nil {
		return SheetWriteResult{}, err
	}
	res, err := withBackoff(ctx, func() (*sheetsapi.UpdateValuesResponse, error) {
		return svc.Spreadsheets.Values.Update(id, rng, &sheetsapi.ValueRange{MajorDimension: "ROWS", Values: rows}).
			ValueInputOption(input).Context(ctx).Do()
	})
	if err != nil {
		return SheetWriteResult{}, err
	}
	return SheetWriteResult{SpreadsheetID: id, UpdatedRange: res.UpdatedRange, UpdatedRows: res.UpdatedRows,
		UpdatedColumns: res.UpdatedColumns, UpdatedCells: res.UpdatedCells}, nil
}

// sheetsFor is the Sheets API client of an account.
func (m *Manager) sheetsFor(ctx context.Context, account string) (*sheetsapi.Service, error) {
	client, err := m.Resolve(account)
	if err != nil {
		return nil, err
	}
	return client.sheets(ctx)
}

// sheets is the account's Sheets API client, over the account's own token
// source and the context's oauth2.HTTPClient, as every other API here. An
// endpoint the Manager was built with (option.WithEndpoint, which sets
// Gmail's base path too, such as a test server's) applies to it as well; a
// Google host there (an mTLS or another universe's Gmail) doesn't.
func (c *Client) sheets(ctx context.Context) (*sheetsapi.Service, error) {
	if c == nil || c.tokenSource == nil {
		return nil, ErrAccountNotAuthenticated
	}
	opts := []option.ClientOption{option.WithHTTPClient(oauth2.NewClient(ctx, c.tokenSource))}
	if c.gmail != nil {
		if u, err := url.Parse(c.gmail.BasePath); err == nil && u.Host != "" && !strings.HasPrefix(u.Hostname(), "gmail.") {
			opts = append(opts, option.WithEndpoint(c.gmail.BasePath))
		}
	}
	svc, err := sheetsapi.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("new sheets service: %w", err)
	}
	return svc, nil
}

// cleanSpreadsheetID is a spreadsheet's id, from the id itself or its
// docs.google.com/spreadsheets/d/<id> URL.
func cleanSpreadsheetID(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if u, err := url.Parse(s); err == nil && u.Scheme == "https" && u.Host == "docs.google.com" {
		// /spreadsheets/d/<id>/edit, or /spreadsheets/u/1/d/<id>/edit for a
		// browser's second account.
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) > 0 && parts[0] == "spreadsheets" {
			for i := 1; i+1 < len(parts); i++ {
				if parts[i] == "d" {
					s = parts[i+1]
					break
				}
			}
		}
	}
	if !spreadsheetIDPattern.MatchString(s) {
		return "", fmt.Errorf("%w: spreadsheet_id is a spreadsheet's id or its docs.google.com/spreadsheets/d/ URL", ErrInvalidInput)
	}
	return s, nil
}

func cleanSheetRange(raw string) (string, error) {
	rng := strings.TrimSpace(raw)
	if strings.Trim(rng, ".") == "" || utf8.RuneCountInString(rng) > sheetRangeMax || hasControl(rng) {
		return "", fmt.Errorf("%w: range is an A1 range such as Pipeline!A1:F50 or a tab's name, up to %d characters", ErrInvalidInput, sheetRangeMax)
	}
	return rng, nil
}

// tabRange is the range to send: a bare range that reads as cells (Q4,
// FY2026) but is the name of one of the spreadsheet's tabs is that tab,
// quoted, as Sheets would otherwise read that cell of the first tab. Any other
// range goes as it is, a named range too.
func tabRange(ctx context.Context, svc *sheetsapi.Service, id, rng string) (string, error) {
	if !cellLike.MatchString(rng) {
		return rng, nil
	}
	res, err := withBackoff(ctx, func() (*sheetsapi.Spreadsheet, error) {
		return svc.Spreadsheets.Get(id).Fields("sheets.properties.title").Context(ctx).Do()
	})
	if err != nil {
		return "", err
	}
	for _, s := range res.Sheets {
		if s != nil && s.Properties != nil && strings.EqualFold(s.Properties.Title, rng) {
			return "'" + strings.ReplaceAll(s.Properties.Title, "'", "''") + "'", nil
		}
	}
	return rng, nil
}

// cleanSheetWrite checks a write and gives the spreadsheet's id, the range,
// Google's value input option and the rows to send: in user-entered input
// without formulas, text that would start a formula carries the apostrophe
// that keeps it text.
func cleanSheetWrite(spreadsheetID string, req SheetWriteRequest) (id, rng, input string, rows [][]any, err error) {
	if id, err = cleanSpreadsheetID(spreadsheetID); err != nil {
		return "", "", "", nil, err
	}
	if rng, err = cleanSheetRange(req.Range); err != nil {
		return "", "", "", nil, err
	}
	switch strings.TrimSpace(req.Input) {
	case "", SheetInputUserEntered:
		input = "USER_ENTERED"
	case SheetInputRaw:
		if req.Formulas {
			return "", "", "", nil, fmt.Errorf("%w: formulas needs input %s; raw input stores text as written", ErrInvalidInput, SheetInputUserEntered)
		}
		input = "RAW"
	default:
		return "", "", "", nil, fmt.Errorf("%w: input is %s or %s", ErrInvalidInput, SheetInputUserEntered, SheetInputRaw)
	}
	if len(req.Rows) == 0 || len(req.Rows) > sheetWriteRowsMax {
		return "", "", "", nil, fmt.Errorf("%w: rows holds 1 to %d rows", ErrInvalidInput, sheetWriteRowsMax)
	}
	cells := 0
	rows = make([][]any, 0, len(req.Rows))
	for r, row := range req.Rows {
		if len(row) == 0 {
			return "", "", "", nil, fmt.Errorf("%w: rows[%d] is empty; give at least one value (\"\" for an empty cell)", ErrInvalidInput, r)
		}
		if cells += len(row); cells > sheetWriteCellsMax {
			return "", "", "", nil, fmt.Errorf("%w: rows hold over %d cells; write fewer at a time", ErrInvalidInput, sheetWriteCellsMax)
		}
		out := make([]any, len(row))
		for c, v := range row {
			switch x := v.(type) {
			case nil, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
				out[c] = x
			case float32:
				if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
					return "", "", "", nil, fmt.Errorf("%w: rows[%d][%d] isn't a finite number", ErrInvalidInput, r, c)
				}
				out[c] = x
			case float64:
				if math.IsNaN(x) || math.IsInf(x, 0) {
					return "", "", "", nil, fmt.Errorf("%w: rows[%d][%d] isn't a finite number", ErrInvalidInput, r, c)
				}
				out[c] = x
			case string:
				if input == "USER_ENTERED" && !req.Formulas && startsFormula(x) {
					x = "'" + x
				}
				if utf8.RuneCountInString(x) > sheetCellMax {
					return "", "", "", nil, fmt.Errorf("%w: rows[%d][%d] is over %d characters", ErrInvalidInput, r, c, sheetCellMax)
				}
				out[c] = x
			default:
				return "", "", "", nil, fmt.Errorf("%w: rows[%d][%d] isn't text, a number, true or false, or null", ErrInvalidInput, r, c)
			}
		}
		rows = append(rows, out)
	}
	return id, rng, input, rows, nil
}

// startsFormula reports text Sheets could read as a formula when typed: past
// any spaces, control or invisible characters, its first is =, @, their
// full-width forms or full-width + or -, or + or - that doesn't start a
// number (signedNumber). Taking too much for a formula costs nothing: the
// apostrophe only keeps the text as text.
func startsFormula(s string) bool {
	t := strings.TrimLeftFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
	r, _ := utf8.DecodeRuneInString(t)
	switch r {
	case '=', '@', '＝', '＠', '＋', '－':
		return true
	case '+', '-':
		return !signedNumber.MatchString(strings.TrimRightFunc(t, unicode.IsSpace))
	}
	return false
}
