// Package mcp exposes Google Workspace tools through mcptool.
package mcp

import (
	"slices"

	"github.com/teslashibe/mcptool"
)

// Provider registers Google Workspace tools for a google.Manager.
type Provider struct{}

// Platform returns the platform key used by host registries.
func (Provider) Platform() string { return "google" }

// Tools returns all google_* MCP tools.
func (Provider) Tools() []mcptool.Tool {
	return slices.Concat(accountTools, gmailTools, calendarTools, driveTools,
		docsTools, unifiedTools, contactsTools, sheetsTools, workspaceTools)
}
