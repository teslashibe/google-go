package mcp

// Excluded are exported Manager methods intentionally not exposed directly
// as standalone MCP tools.
var Excluded = map[string]string{
	"Resolve":                  "internal helper for tool handlers to resolve account alias/email",
	"AuthenticateWithServices": "google_gmail_authenticate accepts opt-in service groups alongside the standard desktop flow",
	"WatchEvents":              "push-notification channel setup for servers that receive Google's webhooks; not an agent tool",
	"StopChannel":              "push-notification channel teardown for servers that receive Google's webhooks; not an agent tool",
}
