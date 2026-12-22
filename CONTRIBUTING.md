# Contributing

Contributions are welcome through GitHub issues and pull requests.

## Development

1. Fork and clone the repository.
2. Create a focused branch.
3. Make the smallest change that addresses the issue.
4. Add deterministic tests. Tests must not require Google credentials or make
   live Google API calls.
5. Run:

   ```sh
   go generate .
   go mod tidy
   go build ./...
   go vet ./...
   go test -race ./...
   ```

   `go generate .` updates the tables in `docs/tools.md` for operations in
   `WorkspaceOperations`. For new operations, also add a test input in
   `mcp/workspace_contract_test.go` and check the OpenCode permissions.
   The contract test uses the Discovery files in the downloaded Google Go
   module and intercepts requests locally.

6. For the OpenCode plugin, use Node.js 24 and run these commands in `opencode/`:

   ```sh
   npm ci --ignore-scripts
   npm run typecheck
   npm test
   ```

   The plugin uses `@opencode/plugin` for types only. Its npm overrides pin
   patched versions of development dependencies. Check them again when
   updating the SDK. New tools require confirmation by default. Add a tool
   to the read list only after checking that it cannot change account data.

7. Open a pull request describing the behavior changed and the checks run.

Never commit OAuth client secrets, access tokens, refresh tokens, user data, or
generated credential files. By contributing, you agree that your contribution
is licensed under the repository's MIT license.
