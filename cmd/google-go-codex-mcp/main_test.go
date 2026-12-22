package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	google "github.com/teslashibe/google-go"
	googlemcp "github.com/teslashibe/google-go/mcp"
)

func TestStdioSession(t *testing.T) {
	mgr, err := google.NewManager(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	in := strings.NewReader(`
{"jsonrpc":"2.0","id":1,"method":"initialize"}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"google_gmail_list_accounts","arguments":{}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"unknown"}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"google_docs_suggest_text","arguments":{}}}
{"jsonrpc":"2.0","id":6,"method":"ping"}
`)
	var out bytes.Buffer
	if err := serve(context.Background(), in, &out, mgr); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for id := 1; id <= 6; id++ {
		var reply struct {
			ID     int
			Result struct {
				ProtocolVersion string
				Tools           []struct {
					Name        string
					InputSchema map[string]any
				}
				Content []struct{ Text string }
				IsError bool
			}
		}
		if err := dec.Decode(&reply); err != nil || reply.ID != id {
			t.Fatalf("response %d: id=%d, error=%v", id, reply.ID, err)
		}
		got := reply.Result
		switch id {
		case 1:
			if got.ProtocolVersion != protocolVersion {
				t.Fatalf("protocol: %s", got.ProtocolVersion)
			}
		case 2:
			want := googlemcp.Provider{}.Tools()
			if len(got.Tools) != len(want) {
				t.Fatalf("got %d tools, want %d", len(got.Tools), len(want))
			}
			for i, tool := range got.Tools {
				if tool.Name != want[i].Name || tool.InputSchema["type"] != "object" {
					t.Fatalf("missing tool or input schema for %s", want[i].Name)
				}
			}
		case 3:
			if got.IsError || len(got.Content) != 1 || got.Content[0].Text != "[]" {
				t.Fatalf("expected an empty account list, got %+v", got.Content)
			}
		case 4, 5:
			if !got.IsError || len(got.Content) != 1 || got.Content[0].Text == "" {
				t.Fatalf("expected tool error for call %d", id)
			}
		}
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected output after ping: %v", err)
	}
}
