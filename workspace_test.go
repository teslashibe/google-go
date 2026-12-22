package google

import (
	"errors"
	"slices"
	"testing"

	"golang.org/x/oauth2"
)

func TestServiceScopesOptIn(t *testing.T) {
	before := DefaultGoogleScopes()
	for name, scopes := range optionalScopes {
		got, err := serviceScopes([]string{name, name})
		if err != nil || len(got) != len(before)+len(scopes) {
			t.Fatalf("%s: %v, %v", name, got, err)
		}
		for _, s := range scopes {
			scope := "https://www.googleapis.com/auth/" + s
			if slices.Contains(before, scope) || !slices.Contains(got, scope) {
				t.Errorf("%s: wrong scope %s", name, scope)
			}
		}
	}
	got, err := serviceScopes(nil)
	if err != nil || !slices.Equal(before, got) || !slices.Equal(before, DefaultGoogleScopes()) {
		t.Fatal("default scope changes")
	}
	if _, err := serviceScopes([]string{"gmail.settings.sharing"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("accepted arbitrary scope")
	}
}

type expiredGrant struct{}

func (expiredGrant) Token() (*oauth2.Token, error) {
	return nil, &oauth2.RetrieveError{ErrorCode: "invalid_grant", Body: []byte("sensitive data")}
}

func TestHealthDistinguishesStoredAndLiveCredentials(t *testing.T) {
	m, err := NewManagerFromTokenSources(t.Context(), []AccountSource{{Alias: "test", TokenSource: expiredGrant{}}})
	if err != nil {
		t.Fatal(err)
	}
	if !m.ListAccounts()[0].Authenticated {
		t.Fatal("missing local credential")
	}
	result, err := m.RunWorkspace(t.Context(), "google_accounts_health", object{"account": "test"})
	if err != nil {
		t.Fatal(err)
	}
	state := result.(object)
	if state["authenticated"] != false || state["reauthorize"] != true || len(state) != 2 {
		t.Fatal("bad health response")
	}
}
