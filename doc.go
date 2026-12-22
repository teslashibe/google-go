// Package google provides a multi-account client for Gmail, Calendar, Drive,
// Docs, Sheets and Google Contacts.
//
// Use [NewManager] for desktop OAuth with local token storage. Applications
// that manage their own credentials can use [NewManagerFromTokenSources].
// Select an account by alias or email address.
//
// The mcp subpackage exposes the client through a Model Context Protocol
// tool provider. The google-go-codex-mcp command serves those tools over stdio.
package google
