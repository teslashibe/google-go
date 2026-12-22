// Package google provides a multi-account client for Google Workspace.
// [WorkspaceOperations] lists the named operations available through
// [Manager.RunWorkspace] alongside the service-specific Go methods.
//
// Use [NewManager] for desktop OAuth with local token storage. Applications
// that manage their own credentials can use [NewManagerFromTokenSources].
// Select an account by alias or email address.
//
// The mcp subpackage exposes the client through a Model Context Protocol
// tool provider. The google-go-codex-mcp command serves those tools over stdio.
package google
