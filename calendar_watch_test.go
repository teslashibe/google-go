package google

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"
)

func TestCalendarAccessRoleAndWatchChannels(t *testing.T) {
	var watchBody, stopBody map[string]any
	m := newHTTPTestManager(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/users/me/calendarList":
			writeJSON(t, w, `{"items":[
				{"id":"me@example.com","summary":"Personal","primary":true,"accessRole":"owner"},
				{"id":"team@example.com","summary":"Team","accessRole":"reader"}]}`)
		case "/calendars/me@example.com/events/watch":
			if r.Method != http.MethodPost {
				t.Errorf("watch method = %s, want POST", r.Method)
			}
			b, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(b, &watchBody); err != nil {
				t.Fatal(err)
			}
			writeJSON(t, w, `{"kind":"api#channel","id":"chan-1","resourceId":"res-1","expiration":"1893456000000"}`)
		case "/channels/stop":
			if r.Method != http.MethodPost {
				t.Errorf("stop method = %s, want POST", r.Method)
			}
			b, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(b, &stopBody); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	ctx := context.Background()

	cals, err := m.ListCalendars(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cals) != 2 || cals[0].Summary != "Personal" || cals[0].AccessRole != "owner" || !cals[0].CanWrite() ||
		cals[1].AccessRole != "reader" || cals[1].CanWrite() {
		t.Fatalf("calendars = %+v", cals)
	}

	ch, err := m.WatchEvents(ctx, "", "me@example.com", "chan-1", "https://api.example.com/hook", "tok", 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if ch.ID != "chan-1" || ch.ResourceID != "res-1" || !ch.Expiration.Equal(time.UnixMilli(1893456000000).UTC()) || ch.Token != "tok" {
		t.Errorf("channel = %+v", ch)
	}
	if watchBody["id"] != "chan-1" || watchBody["type"] != "web_hook" || watchBody["address"] != "https://api.example.com/hook" || watchBody["token"] != "tok" {
		t.Errorf("watch body = %v", watchBody)
	}
	if params, _ := watchBody["params"].(map[string]any); params["ttl"] != "604800" {
		t.Errorf("watch params = %v", watchBody["params"])
	}

	if err := m.StopChannel(ctx, "", "chan-1", "res-1"); err != nil {
		t.Fatal(err)
	}
	if stopBody["id"] != "chan-1" || stopBody["resourceId"] != "res-1" {
		t.Errorf("stop body = %v", stopBody)
	}

	if _, err := m.WatchEvents(ctx, "", "", "chan-2", "https://x", "", 0); err == nil {
		t.Error("watch with no calendar: want an error")
	}
	if err := m.StopChannel(ctx, "", "chan-1", ""); err == nil {
		t.Error("stop with no resource: want an error")
	}
}
