import { closeSync, constants, fstatSync, openSync, readFileSync } from "node:fs"
import { homedir } from "node:os"
import { join } from "node:path"
import type { Mcp, Plugin } from "@opencode/plugin"

const id = "google-go"
const prefix = `${id}_`

// The adapter supplies the schemas. Only known reads can run without a prompt.
const reads = new Set([
  "google_gmail_list_accounts", "google_gmail_search", "google_gmail_read",
  "google_gmail_list_threads", "google_gmail_list_labels", "google_gmail_headers",
  "google_gmail_unified_inbox", "google_gmail_unified_search",
  "google_calendar_list", "google_calendar_events", "google_calendar_get_event",
  "google_calendar_free_busy", "google_calendar_unified_agenda",
  "google_drive_list", "google_drive_read", "google_drive_comments_list",
  "google_drive_unified_search", "google_docs_get_metadata", "google_docs_list_threads",
  "google_contacts_search", "google_contacts_get", "google_other_contacts_list",
  "google_sheets_tabs", "google_sheets_read",
])

function serviceToken(): string {
  const path = join(homedir(), ".local", "share", "google-go-codex", "http-token")
  const file = openSync(path, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK)
  try {
    const stat = fstatSync(file)
    if (!stat.isFile() || stat.size > 4096 || stat.uid !== process.getuid?.() || (stat.mode & 0o077) !== 0) {
      throw new Error("google-go: http-token must be a private file owned by the current user")
    }
    const token = readFileSync(file, "utf8").trim()
    if (!/^[A-Za-z0-9._~+/-]+=*$/.test(token)) throw new Error("google-go: invalid http-token")
    return token
  } finally {
    closeSync(file)
  }
}

function serverConfig(transport: unknown): Mcp.ServerConfig {
  // google-go implements the 2025-03-26 initialize handshake.
  const protocol = "legacy"
  if (transport === "shared") {
    // The service serializes refreshes across clients. Never take its URL from a project.
    return {
      protocol,
      timeout: { execution: 130_000 },
      type: "remote",
      url: "http://127.0.0.1:18764/mcp",
      oauth: false,
      headers: { Authorization: `Bearer ${serviceToken()}` },
    }
  }
  if (transport !== undefined && transport !== "stdio") {
    throw new Error("google-go: transport must be stdio or shared")
  }
  return {
    protocol,
    // The desktop OAuth callback can take up to three minutes.
    timeout: { execution: 190_000 },
    type: "local",
    command: [join(homedir(), "go", "bin", "google-go-codex-mcp")],
    cwd: homedir(),
  }
}

export default {
  id,
  async setup(ctx) {
    await ctx.permission.hook("evaluate", (event) => {
      if (event.effect !== "allow" || !event.action.startsWith(prefix)) return
      if (!reads.has(event.action.slice(prefix.length))) event.effect = "ask"
    })
    await ctx.mcp.transform((editor) => {
      if (!editor.get(id)) editor.set(id, serverConfig(ctx.options.transport))
    })
  },
} satisfies Plugin.Plugin
