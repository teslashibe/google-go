// Command genreference refreshes the operation rows in docs/tools.md.
package main

import (
	"fmt"
	"os"
	"strings"

	google "github.com/teslashibe/google-go"
)

func main() {
	const file = "docs/tools.md"
	data, err := os.ReadFile(file)
	if err != nil {
		panic(err)
	}
	doc := string(data)
	rows := map[string][]string{}
	for _, op := range google.WorkspaceOperations() {
		service, _, _ := strings.Cut(strings.TrimPrefix(op.Name, "google_"), "_")
		switch service {
		case "accounts":
			service = "gmail"
		case "directory":
			service = "contacts"
		}
		access := "Write"
		if op.ReadOnly {
			access = "Read"
		}
		rows[service] = append(rows[service], fmt.Sprintf("| `%s` | %s | %s |", op.Name, op.Description, access))
	}
	for service, lines := range rows {
		start := "<!-- " + service + " tools -->"
		end := "<!-- end " + service + " tools -->"
		before, rest, ok := strings.Cut(doc, start)
		_, after, closed := strings.Cut(rest, end)
		if !ok || !closed {
			panic("missing reference markers for " + service)
		}
		doc = before + start + "\n\n| Tool | Use | Access |\n| --- | --- | --- |\n" + strings.Join(lines, "\n") + "\n\n" + end + after
	}
	if err = os.WriteFile(file, []byte(doc), 0644); err != nil {
		panic(err)
	}
}
