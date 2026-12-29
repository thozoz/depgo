package handles_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alist-org/alist/v3/internal/db"
	"github.com/alist-org/alist/v3/internal/model"
	"github.com/alist-org/alist/v3/internal/op"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMoveRequiresWritePermissionOnDestination is the regression test for FsMove
// authorizing only the source directory: a user with read on / and write/move on
// /inbox could move files into /vault where they only have read permission.
func TestMoveRequiresWritePermissionOnDestination(t *testing.T) {
	r, _, _, rootDir, _ := setupTestServer(t)

	const roleID = 160
	require.NoError(t, db.CreateRole(&model.Role{
		ID:   roleID,
		Name: "inbox-writer",
		PermissionScopes: []model.PermissionEntry{
			{Path: "/", Permission: 0x1},                    // read only at root
			{Path: "/inbox", Permission: 0x1 | 1<<3 | 1<<5}, // read, write, move
		},
	}))
	op.ClearRoleCache()
	t.Cleanup(op.ClearRoleCache)

	require.NoError(t, os.MkdirAll(filepath.Join(rootDir, "inbox"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(rootDir, "vault"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(rootDir, "inbox", "payload.txt"), []byte("PAYLOAD"), 0644))

	user := &model.User{
		ID: 810, Username: "inboxuser", Role: model.Roles{roleID},
		BasePath: "/", Authn: "[]",
	}
	user.SetPassword("inbox-password")
	require.NoError(t, db.CreateUser(user))
	token := loginUser(t, r, "inboxuser", "inbox-password")

	body := `{"src_dir":"/inbox","dst_dir":"/vault","names":["payload.txt"]}`
	req := httptest.NewRequest("POST", "/api/fs/move", strings.NewReader(body))
	req.Header.Set("Authorization", token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, 403, parseRespCode(t, w), "move into read-only destination must be denied: %s", w.Body.String())
	_, err := os.Stat(filepath.Join(rootDir, "inbox", "payload.txt"))
	assert.NoError(t, err, "source file must remain in place")
	_, err = os.Stat(filepath.Join(rootDir, "vault", "payload.txt"))
	assert.True(t, os.IsNotExist(err), "file must not appear in the read-only destination")
}

// TestMoveWithinWritableScopeStillWorks proves the destination check does not
// break the legitimate case.
func TestMoveWithinWritableScopeStillWorks(t *testing.T) {
	r, _, _, rootDir, _ := setupTestServer(t)

	const roleID = 161
	require.NoError(t, db.CreateRole(&model.Role{
		ID:   roleID,
		Name: "inbox-writer-ok",
		PermissionScopes: []model.PermissionEntry{
			{Path: "/inbox", Permission: 0x1 | 1<<3 | 1<<5},
		},
	}))
	op.ClearRoleCache()
	t.Cleanup(op.ClearRoleCache)

	require.NoError(t, os.MkdirAll(filepath.Join(rootDir, "inbox", "sub"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(rootDir, "inbox", "payload.txt"), []byte("PAYLOAD"), 0644))

	user := &model.User{
		ID: 811, Username: "inboxuser2", Role: model.Roles{roleID},
		BasePath: "/inbox", Authn: "[]",
	}
	user.SetPassword("inbox-password2")
	require.NoError(t, db.CreateUser(user))
	token := loginUser(t, r, "inboxuser2", "inbox-password2")

	body := fmt.Sprintf(`{"src_dir":"/","dst_dir":"/sub","names":["payload.txt"]}`)
	req := httptest.NewRequest("POST", "/api/fs/move", strings.NewReader(body))
	req.Header.Set("Authorization", token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 200, parseRespCode(t, w), w.Body.String())

	_, err := os.Stat(filepath.Join(rootDir, "inbox", "sub", "payload.txt"))
	assert.NoError(t, err, "file should have moved into the writable subdirectory")
}
