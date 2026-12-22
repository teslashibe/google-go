import assert from "node:assert/strict"
import { chmod, mkdir, mkdtemp, rm, writeFile } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join } from "node:path"
import test from "node:test"
import plugin from "../index.ts"

async function load(options = {}, existing) {
  const servers = new Map(existing ? [["google-go", existing]] : [])
  let evaluate
  await plugin.setup({
    options,
    mcp: { transform: (apply) => apply(servers) },
    permission: {
      hook(name, callback) {
        assert.equal(name, "evaluate")
        evaluate = callback
      },
    },
  })
  assert.equal(servers.size, 1)
  return {
    server: servers.get("google-go"),
    effect(action, effect = "allow") {
      const event = { action, effect }
      evaluate(event)
      return event.effect
    },
  }
}

test("stdio uses the Go adapter with a fixed working directory", async () => {
  const { server } = await load()
  assert.equal(plugin.id, "google-go")
  assert.equal(server.type, "local")
  assert.deepEqual(server.command, [join(server.cwd, "go", "bin", "google-go-codex-mcp")])
  assert.equal(server.protocol, "legacy")
  assert.ok(server.timeout.execution > 180_000)
})

test("an explicit server, including a disabled one, wins", async () => {
  const existing = { type: "local", command: ["custom"], disabled: true }
  assert.equal((await load({}, existing)).server, existing)
})

test("shared mode sends the private service token only to loopback", async (t) => {
  const home = await mkdtemp(join(tmpdir(), "google-go-plugin-"))
  const original = process.env.HOME
  process.env.HOME = home
  t.after(async () => {
    if (original === undefined) delete process.env.HOME
    else process.env.HOME = original
    await rm(home, { recursive: true, force: true })
  })
  const dir = join(home, ".local", "share", "google-go-codex")
  const path = join(dir, "http-token")
  const options = { transport: "shared", url: "https://example.invalid" }
  await mkdir(dir, { recursive: true })
  const disabled = { type: "remote", url: "https://example.invalid", disabled: true }
  assert.equal((await load(options, disabled)).server, disabled)
  await assert.rejects(load(options), /http-token/)
  await writeFile(path, "test-only\n", { mode: 0o600 })
  const { server } = await load(options)
  assert.equal(server.type, "remote")
  assert.equal(server.url, "http://127.0.0.1:18764/mcp")
  assert.equal(server.oauth, false)
  assert.equal(server.headers.Authorization, "Bearer test-only")
  assert.equal(server.timeout.execution, 130_000)
  await chmod(path, 0o644)
  await assert.rejects(load(options), /private/)
  await chmod(path, 0o600)
  await writeFile(path, "invalid\nheader")
  await assert.rejects(load(options), /invalid/i)
})

test("reads preserve local policy; writes, authentication and new tools ask", async () => {
  const { effect } = await load()
  for (const name of ["gmail_list_accounts", "calendar_events", "drive_read", "docs_get_metadata",
    "docs_list_threads", "sheets_tabs", "contacts_search", "other_contacts_list", "accounts_health",
    "drive_permissions_list", "gmail_attachment_download", "slides_read", "tasks_list", "meet_transcript_entries",
    "chat_thread_get", "forms_get", "directory_search"]) {
    assert.equal(effect(`google-go_google_${name}`), "allow")
    assert.equal(effect(`google-go_google_${name}`, "ask"), "ask")
  }
  for (const name of ["gmail_send", "gmail_draft", "gmail_authenticate", "calendar_rsvp", "drive_delete",
    "drive_comment_create", "docs_replace_text", "docs_comment_create", "docs_suggest_text",
    "sheets_add_tab", "contacts_upsert", "drive_share", "drive_restore", "gmail_draft_send",
    "gmail_reply_all", "gmail_alias_create", "docs_accept_suggestion", "chat_reply", "tasks_complete",
    "sheets_batch_update", "slides_batch_update", "forms_publish", "meet_space_create", "future_tool"]) {
    assert.equal(effect(`google-go_google_${name}`), "ask")
    assert.equal(effect(`google-go_google_${name}`, "deny"), "deny")
  }
  assert.equal(effect("another_google_gmail_send"), "allow")
})
