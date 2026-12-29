package mcp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	stdpath "path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/alist-org/alist/v3/internal/conf"
	"github.com/alist-org/alist/v3/internal/fs"
	"github.com/alist-org/alist/v3/internal/model"
	"github.com/alist-org/alist/v3/internal/stream"
	"github.com/alist-org/alist/v3/pkg/utils"
	"github.com/alist-org/alist/v3/server/common"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

func registerUploadTools(s *mcpserver.MCPServer) {
	s.AddTool(mcp.NewTool("fs_upload",
		mcp.WithDescription("Upload a local file to alist. Automatically uses direct internal upload (local deployment) or HTTP API upload (remote deployment)."),
		mcp.WithString("path", mcp.Required(), mcp.Description("Destination path in alist including filename")),
		mcp.WithString("local_path", mcp.Required(), mcp.Description("Absolute local file path to upload")),
	), toolHandlerWithAuth(handleFsUpload))
}

func handleFsUpload(ctx context.Context, user *model.User, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	pathStr, err := req.RequireString("path")
	if err != nil {
		return toolError("path is required")
	}
	localPath, err := req.RequireString("local_path")
	if err != nil {
		return toolError("local_path is required")
	}

	reqPath, err := user.JoinPath(pathStr)
	if err != nil {
		return wrapError(err)
	}
	dir := stdpath.Dir(reqPath)

	if err := checkManage(user, dir, common.PermWrite); err != nil {
		return toolError(err.Error())
	}

	if strings.Contains(conf.Conf.SiteURL, "://") {
		return uploadViaHTTP(ctx, reqPath, localPath)
	}
	return uploadDirectly(ctx, user, reqPath, localPath)
}

// openLocalUploadFile opens local_path confined to the configured
// mcp.upload_root. Absolute paths must resolve inside that root; relative paths
// are resolved against it. Every path component is checked to reject symlinks,
// and only regular files are accepted. When no root is configured local-path
// uploads are refused.
func openLocalUploadFile(localPath string) (*os.File, os.FileInfo, error) {
	rootDir := strings.TrimSpace(conf.Conf.MCP.UploadRoot)
	if rootDir == "" {
		return nil, nil, fmt.Errorf("local_path uploads are disabled: configure mcp.upload_root")
	}
	rootAbs, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid mcp upload root: %w", err)
	}
	target := localPath
	if !filepath.IsAbs(target) {
		target = filepath.Join(rootAbs, target)
	}
	target = filepath.Clean(target)
	rel, err := filepath.Rel(rootAbs, target)
	if err != nil || rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, nil, fmt.Errorf("local_path must be inside the configured mcp upload root")
	}

	root, err := os.OpenRoot(rootAbs)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open mcp upload root: %w", err)
	}
	defer root.Close()

	cur := ""
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		fi, err := root.Lstat(cur)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to access local file: %w", err)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, nil, fmt.Errorf("local_path must not contain symbolic links")
		}
	}

	file, err := root.Open(rel)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open local file: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, fmt.Errorf("failed to stat local file: %w", err)
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, fmt.Errorf("local_path must be a regular file")
	}
	return file, info, nil
}

func uploadDirectly(ctx context.Context, user *model.User, reqPath, localPath string) (*mcp.CallToolResult, error) {
	file, info, err := openLocalUploadFile(localPath)
	if err != nil {
		return toolError(err.Error())
	}
	defer file.Close()

	dir := stdpath.Dir(reqPath)
	name := stdpath.Base(reqPath)

	fileStream := &stream.FileStream{
		Ctx: ctx,
		Obj: &model.Object{
			Name:     name,
			Size:     info.Size(),
			Modified: time.Now(),
			IsFolder: false,
		},
		Reader:  io.NopCloser(file),
		Closers: utils.EmptyClosers(),
	}

	ctx = context.WithValue(ctx, "user", user)
	if err := fs.PutDirectly(ctx, dir, fileStream); err != nil {
		return wrapError(err)
	}
	return textResult("uploaded successfully")
}

func uploadViaHTTP(ctx context.Context, reqPath, localPath string) (*mcp.CallToolResult, error) {
	token, ok := callerToken(ctx)
	if !ok {
		return toolError("HTTP upload requires a caller credential")
	}
	file, info, err := openLocalUploadFile(localPath)
	if err != nil {
		return toolError(err.Error())
	}
	defer file.Close()

	name := stdpath.Base(reqPath)
	apiURL := fmt.Sprintf("%s/api/fs/put", conf.Conf.SiteURL)

	httpReq, err := http.NewRequest(http.MethodPut, apiURL, file)
	if err != nil {
		return toolErrorf("failed to create request: %s", err.Error())
	}

	httpReq.Header.Set("File-Path", url.PathEscape(reqPath))
	httpReq.Header.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	httpReq.Header.Set("Content-Type", utils.GetMimeType(name))
	// Forward the caller's own credential. Never use the site admin token:
	// that would let a non-admin MCP caller act as admin on the remote site.
	httpReq.Header.Set("Authorization", token)
	httpReq.ContentLength = info.Size()

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return toolErrorf("upload request failed: %s", err.Error())
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return toolErrorf("upload failed (HTTP %d): %s", resp.StatusCode, string(body))
	}
	return textResult("uploaded successfully")
}
