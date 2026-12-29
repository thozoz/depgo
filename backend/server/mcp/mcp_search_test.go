package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/alist-org/alist/v3/internal/db"
	"github.com/alist-org/alist/v3/internal/model"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleFsSearchRequiresMCPAccess(t *testing.T) {
	setupSessionDB(t)
	withMCPConfig(t, nil)

	role := model.Role{ID: 9101, Name: "no-mcp", PermissionScopes: []model.PermissionEntry{{Path: "/", Permission: 1}}}
	require.NoError(t, db.CreateRole(&role))
	user := &model.User{ID: 9101, Username: "search-user", BasePath: "/", Role: model.Roles{int(role.ID)}}

	req := mcp.CallToolRequest{}
	req.Params.Name = "fs_search"
	req.Params.Arguments = map[string]any{"path": "/", "keywords": "secret"}

	res, err := handleFsSearch(context.Background(), user, req)
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.True(t, res.IsError)
	var msg strings.Builder
	for _, c := range res.Content {
		if tc, ok := mcp.AsTextContent(c); ok {
			msg.WriteString(tc.Text)
		}
	}
	assert.Contains(t, msg.String(), "MCP access not permitted")
}
