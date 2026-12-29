package localstate

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alist-org/alist/v3/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLikeWildcardDoesNotCorruptSiblingRecords is the regression test for
// deleting/moving a path containing SQL LIKE metacharacters (% and _): the old
// code embedded the raw name in a LIKE pattern, so "a%b" matched "axxb" and
// marked or moved unrelated records and shares.
func TestLikeWildcardDoesNotCorruptSiblingRecords(t *testing.T) {
	svc, root, _ := newTestServiceWithDB(t)
	ctx := context.Background()

	// Create sibling directories/files and records for both.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "a%b"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "axxb"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "a%b", "inner.txt"), []byte("A"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "axxb", "keep.txt"), []byte("K"), 0o644))

	sibling, err := svc.GetOrCreateFileRecord(ctx, "axxb/keep.txt", false, 1, time.Now())
	require.NoError(t, err)
	target, err := svc.GetOrCreateFileRecord(ctx, "a%b/inner.txt", false, 1, time.Now())
	require.NoError(t, err)

	// Deleting a%b must not mark axxb/keep.txt deleted.
	require.NoError(t, svc.MarkFileRecordDeleted(ctx, nil, "a%b"))
	want, err := svc.GetFileRecordByID(ctx, sibling.FileID)
	require.NoError(t, err)
	assert.False(t, want.IsDeleted, "unrelated sibling record must stay active")
	got, err := svc.GetFileRecordByID(ctx, target.FileID)
	require.NoError(t, err)
	assert.True(t, got.IsDeleted, "the deleted record itself must be marked deleted")

	// Moving a%b must not rewrite axxb/keep.txt.
	require.NoError(t, svc.UpdateFileRecordPath(ctx, nil, "a%b", "moved", "/"))
	kept, err := svc.GetFileRecordByID(ctx, sibling.FileID)
	require.NoError(t, err)
	assert.Equal(t, "axxb/keep.txt", kept.RelativePath, "unrelated sibling path must not be rewritten")
}

// TestShareRootLikePrefixIsEscaped guards the share-path branch of
// UpdateFileRecordPath.
func TestShareRootLikePrefixIsEscaped(t *testing.T) {
	assert.Equal(t, `a\%b/%`, sqlLikePrefix("a%b"))
	assert.Equal(t, `a\_b/%`, sqlLikePrefix("a_b"))
	assert.Equal(t, `a\\b/%`, sqlLikePrefix(`a\b`))
	assert.NotContains(t, sqlLikePrefix("a%b")+"/", "axxb/")
}

var _ = model.FileRecord{}
