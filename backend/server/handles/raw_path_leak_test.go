package handles_test

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestListAndGetDoNotLeakServerPaths is the regression test for local storage
// returning the absolute filesystem path (which reveals the server data layout)
// in the `path` field of list/get responses.
func TestListAndGetDoNotLeakServerPaths(t *testing.T) {
	r, _, adminToken, rootDir, _ := setupTestServer(t)
	require.NoError(t, os.WriteFile(filepath.Join(rootDir, "note.txt"), []byte("hi"), 0644))
	absRoot, err := filepath.Abs(rootDir)
	require.NoError(t, err)

	listReq := httptest.NewRequest("POST", "/api/fs/list", strings.NewReader(`{"path":"/"}`))
	listReq.Header.Set("Authorization", adminToken)
	listReq.Header.Set("Content-Type", "application/json")
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, listReq)
	require.Equal(t, 200, parseRespCode(t, wList))
	assert.NotContains(t, wList.Body.String(), absRoot, "list response must not leak the server filesystem root")

	getReq := httptest.NewRequest("POST", "/api/fs/get", strings.NewReader(`{"path":"/note.txt"}`))
	getReq.Header.Set("Authorization", adminToken)
	getReq.Header.Set("Content-Type", "application/json")
	wGet := httptest.NewRecorder()
	r.ServeHTTP(wGet, getReq)
	require.Equal(t, 200, parseRespCode(t, wGet))
	assert.NotContains(t, wGet.Body.String(), absRoot, "get response must not leak the server filesystem root")
	assert.Contains(t, wGet.Body.String(), fmt.Sprintf(`"path":"/note.txt"`), wGet.Body.String())
}
