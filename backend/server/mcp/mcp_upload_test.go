package mcp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alist-org/alist/v3/internal/conf"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withMCPConfig(t *testing.T, mutate func(c *conf.Config)) {
	t.Helper()
	oldConf := conf.Conf
	cfg := conf.DefaultConfig()
	if mutate != nil {
		mutate(cfg)
	}
	conf.Conf = cfg
	t.Cleanup(func() { conf.Conf = oldConf })
}

func TestOpenLocalUploadFileRequiresUploadRoot(t *testing.T) {
	withMCPConfig(t, func(c *conf.Config) { c.MCP.UploadRoot = "" })
	_, _, err := openLocalUploadFile("/etc/passwd")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "disabled")
}

func TestOpenLocalUploadFileConfinesPathsAndRejectsSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "ok.txt"), []byte("hello"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape.txt")))
	require.NoError(t, os.Symlink(filepath.Join(root, "ok.txt"), filepath.Join(root, "inside-link.txt")))

	withMCPConfig(t, func(c *conf.Config) { c.MCP.UploadRoot = root })

	// Relative and absolute paths inside the root work.
	for _, p := range []string{"ok.txt", filepath.Join(root, "ok.txt")} {
		f, info, err := openLocalUploadFile(p)
		require.NoError(t, err)
		buf, err := io.ReadAll(f)
		require.NoError(t, err)
		_ = f.Close()
		assert.Equal(t, "hello", string(buf))
		assert.Equal(t, int64(5), info.Size())
	}

	// Traversal and arbitrary absolute paths are refused.
	for _, p := range []string{
		"../" + filepath.Base(outside) + "/secret.txt",
		filepath.Join(outside, "secret.txt"),
		"/etc/passwd",
		".",
	} {
		_, _, err := openLocalUploadFile(p)
		require.Error(t, err, "path %q must be rejected", p)
	}

	// Symlinks (both escaping and internal) are refused.
	for _, p := range []string{"escape.txt", "inside-link.txt"} {
		_, _, err := openLocalUploadFile(p)
		require.Error(t, err, "symlink %q must be rejected", p)
		assert.Contains(t, err.Error(), "symbolic links")
	}
}

func TestUploadViaHTTPForwardsCallerToken(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "data.txt"), []byte("payload"), 0o600))

	var gotAuth, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.Header.Get("File-Path")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	withMCPConfig(t, func(c *conf.Config) {
		c.SiteURL = srv.URL
		c.MCP.UploadRoot = root
	})

	ctx := context.WithValue(context.Background(), rawTokenKey, "caller-jwt")
	res, err := uploadViaHTTP(ctx, "/dest/data.txt", "data.txt")
	require.NoError(t, err)
	assert.False(t, res.IsError)
	assert.Equal(t, "caller-jwt", gotAuth)
	assert.Equal(t, url.PathEscape("/dest/data.txt"), gotPath)
	assert.Equal(t, "payload", gotBody)

}

func TestUploadViaHTTPWithoutCallerTokenIsRejected(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "data.txt"), []byte("payload"), 0o600))
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	withMCPConfig(t, func(c *conf.Config) {
		c.SiteURL = srv.URL
		c.MCP.UploadRoot = root
	})

	res, err := uploadViaHTTP(context.Background(), "/dest/data.txt", "data.txt")
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.True(t, res.IsError)
	var msg strings.Builder
	for _, c := range res.Content {
		if tc, ok := mcp.AsTextContent(c); ok {
			msg.WriteString(tc.Text)
		}
	}
	assert.Contains(t, msg.String(), "caller credential")
	assert.Equal(t, 0, requests)
}
