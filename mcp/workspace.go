package mcp

import (
	"context"
	"encoding/json"

	google "github.com/teslashibe/google-go"
	"github.com/teslashibe/mcptool"
)

var workspaceTools = func() []mcptool.Tool {
	var tools []mcptool.Tool
	for _, op := range google.WorkspaceOperations() {
		access := "write"
		if op.ReadOnly {
			access = "read"
		}
		tools = append(tools, mcptool.Tool{
			Name: op.Name, Description: op.Description, InputSchema: op.InputSchema,
			WrapsMethod: "RunWorkspace", Tags: []string{access},
			Invoke: func(ctx context.Context, client any, raw json.RawMessage) (any, error) {
				manager, ok := client.(*google.Manager)
				if !ok || manager == nil {
					return nil, mcptool.ErrWrongClientType
				}
				var args map[string]any
				if err := json.Unmarshal(raw, &args); err != nil {
					return nil, google.ErrInvalidInput
				}
				return manager.RunWorkspace(ctx, op.Name, args)
			},
		})
	}
	return tools
}()
