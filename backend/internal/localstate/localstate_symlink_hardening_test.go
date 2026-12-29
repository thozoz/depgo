package localstate_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/alist-org/alist/v3/internal/localstate"
	"github.com/alist-org/alist/v3/internal/model"
	"github.com/alist-org/alist/v3/internal/stream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupEnvWithMkdirPerm(t *testing.T, perm os.FileMode) (*localstate.Service, string, *gorm.DB) {
	t.Helper()
	baseDir := t.TempDir()
	rootDir := filepath.Join(baseDir, "root")
	stateDir := filepath.Join(baseDir, "state")
	require.NoError(t, os.MkdirAll(rootDir, 0o755))
	require.NoError(t, os.MkdirAll(stateDir, 0o755))
	db := setupTestDB(t)
	svc, err := localstate.New(localstate.Config{
		StorageID: 1,
		RootPath:  rootDir,
		StatePath: stateDir,
		DB:        db,
		MkdirPerm: perm,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	return svc, rootDir, db
}

func putTestFile(t *testing.T, svc *localstate.Service, rootDir, name string, content []byte) {
	t.Helper()
	parent := &model.Object{Path: rootDir, IsFolder: true}
	s := &stream.FileStream{
		Obj:    &model.Object{Name: name, Size: int64(len(content)), Modified: time.Now()},
		Reader: bytes.NewReader(content),
	}
	require.NoError(t, svc.SafePut(context.Background(), parent, s, nil))
}

func TestRestoreFromTrashRejectsSymlinkParentAndUsesMkdirPerm(t *testing.T) {
	svc, rootDir, _ := setupEnvWithMkdirPerm(t, 0o700)
	ctx := context.Background()
	putTestFile(t, svc, rootDir, "secret.txt", []byte("secret"))
	item, err := svc.MoveToTrash(ctx, "secret.txt")
	require.NoError(t, err)

	outside := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(rootDir, "linkdir")))

	_, err = svc.RestoreFromTrash(ctx, item.TrashID, "/linkdir/nested/secret.txt")
	require.Error(t, err)
	assert.True(t, errors.Is(err, localstate.ErrSymlinkForbidden), "expected symlink rejection, got %v", err)
	_, statErr := os.Stat(filepath.Join(outside, "nested"))
	assert.True(t, os.IsNotExist(statErr), "directories must not be created outside the root through a symlink")

	restored, err := svc.RestoreFromTrash(ctx, item.TrashID, "/created/deep/secret.txt")
	require.NoError(t, err)
	require.NotNil(t, restored)
	data, err := os.ReadFile(filepath.Join(rootDir, "created", "deep", "secret.txt"))
	require.NoError(t, err)
	assert.Equal(t, []byte("secret"), data)
	fi, err := os.Stat(filepath.Join(rootDir, "created"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), fi.Mode().Perm(), "configured mkdir_perm must be honored")
}

func TestSaveTextRejectsSymlinkTargetAndParent(t *testing.T) {
	svc, rootDir, _ := setupEnvWithMkdirPerm(t, 0o755)
	ctx := context.Background()
	outside := t.TempDir()
	secretFile := filepath.Join(outside, "secret.txt")
	require.NoError(t, os.WriteFile(secretFile, []byte("outside-original"), 0o600))
	require.NoError(t, os.Symlink(secretFile, filepath.Join(rootDir, "link.txt")))
	require.NoError(t, os.Symlink(outside, filepath.Join(rootDir, "linkdir")))

	_, err := svc.SaveText(ctx, "link.txt", []byte("overwritten"), 0)
	require.Error(t, err)
	assert.True(t, errors.Is(err, localstate.ErrSymlinkForbidden))
	data, err := os.ReadFile(secretFile)
	require.NoError(t, err)
	assert.Equal(t, "outside-original", string(data))

	_, err = svc.SaveText(ctx, "linkdir/new.txt", []byte("created"), 0)
	require.Error(t, err)
	assert.True(t, errors.Is(err, localstate.ErrSymlinkForbidden))
	_, statErr := os.Stat(filepath.Join(outside, "new.txt"))
	assert.True(t, os.IsNotExist(statErr))

	rev, err := svc.SaveText(ctx, "normal.txt", []byte("ok"), 0)
	require.NoError(t, err)
	assert.Equal(t, int64(1), rev)
}

func TestRestoreVersionRejectsSymlinkTarget(t *testing.T) {
	svc, rootDir, _ := setupEnvWithMkdirPerm(t, 0o755)
	ctx := context.Background()
	putTestFile(t, svc, rootDir, "file.txt", []byte("v1"))
	putTestFile(t, svc, rootDir, "file.txt", []byte("v2"))

	var rec *model.FileRecord
	rec, err := svc.GetActiveFileRecord(ctx, "/file.txt")
	require.NoError(t, err)
	versions, err := svc.ListFileVersions(ctx, rec.FileID)
	require.NoError(t, err)
	require.Len(t, versions, 1)

	outside := filepath.Join(t.TempDir(), "outside.txt")
	require.NoError(t, os.WriteFile(outside, []byte("outside-original"), 0o600))
	require.NoError(t, os.Remove(filepath.Join(rootDir, "file.txt")))
	require.NoError(t, os.Symlink(outside, filepath.Join(rootDir, "file.txt")))

	_, err = svc.RestoreVersion(ctx, rec.FileID, versions[0].VersionID, 0)
	require.Error(t, err)
	assert.True(t, errors.Is(err, localstate.ErrSymlinkForbidden))
	data, err := os.ReadFile(outside)
	require.NoError(t, err)
	assert.Equal(t, "outside-original", string(data))

	_, err = svc.OpenVersionBlob(&model.FileVersion{BlobLocation: outside})
	require.Error(t, err)
	assert.True(t, errors.Is(err, localstate.ErrPathEscapesRoot))
}
