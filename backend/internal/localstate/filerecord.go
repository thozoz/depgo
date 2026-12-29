package localstate

import (
	"context"
	"errors"
	stdpath "path"
	"strings"
	"time"

	"github.com/alist-org/alist/v3/internal/model"
	"github.com/alist-org/alist/v3/pkg/utils/random"
	"gorm.io/gorm"
)

// GetOrCreateFileRecord retrieves the active FileRecord for a canonical path or creates a fresh one.
func (s *Service) GetOrCreateFileRecord(ctx context.Context, relPath string, isDir bool, size int64, modTime time.Time) (*model.FileRecord, error) {
	normPath, err := s.CanonicalRelPath(relPath)
	if err != nil {
		return nil, err
	}
	if s.db == nil {
		return &model.FileRecord{
			FileID:       "fil_" + random.String(16),
			StorageID:    s.storageID,
			RelativePath: normPath,
			Revision:     1,
			Size:         size,
			ModTime:      modTime,
			IsDir:        isDir,
		}, nil
	}

	var rec model.FileRecord
	err = s.db.WithContext(ctx).
		Where("storage_id = ? AND relative_path = ? AND is_deleted = ?", s.storageID, normPath, false).
		Take(&rec).Error

	if err == nil {
		return &rec, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// Create a new lazy FileRecord
	rec = model.FileRecord{
		FileID:       "fil_" + random.String(16),
		StorageID:    s.storageID,
		RelativePath: normPath,
		Revision:     1,
		Size:         size,
		ModTime:      modTime,
		IsDir:        isDir,
		IsDeleted:    false,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := s.db.WithContext(ctx).Create(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}

// GetActiveFileRecord retrieves the active (non-deleted) FileRecord for a canonical path.
func (s *Service) GetActiveFileRecord(ctx context.Context, relPath string) (*model.FileRecord, error) {
	normPath, err := s.CanonicalRelPath(relPath)
	if err != nil {
		return nil, err
	}
	if s.db == nil {
		return nil, ErrNotFound
	}
	var rec model.FileRecord
	err = s.db.WithContext(ctx).
		Where("storage_id = ? AND relative_path = ? AND is_deleted = ?", s.storageID, normPath, false).
		Take(&rec).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &rec, nil
}

// GetCurrentRecord exposes the active FileRecord for a canonical path (used by API handlers).
func (s *Service) GetCurrentRecord(ctx context.Context, relPath string) (*model.FileRecord, error) {
	return s.GetActiveFileRecord(ctx, relPath)
}

// GetFileRecordByID retrieves a FileRecord by its unique FileID.
func (s *Service) GetFileRecordByID(ctx context.Context, fileID string) (*model.FileRecord, error) {
	if s.db == nil {
		return nil, ErrNotFound
	}
	var rec model.FileRecord
	err := s.db.WithContext(ctx).
		Where("storage_id = ? AND file_id = ?", s.storageID, fileID).
		Take(&rec).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &rec, nil
}

// sqlLikePrefix returns a LIKE pattern matching relPath or any descendant
// beneath it, escaping the LIKE metacharacters (%, _, and the escape char) so a
// directory name such as "a%b" cannot match an unrelated sibling "axxb".
func sqlLikePrefix(normPath string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	if normPath == "" {
		return `%`
	}
	return replacer.Replace(normPath) + "/%"
}

// MarkFileRecordDeleted marks the file record at relPath as deleted.
// A subsequent file created at the same path will receive a distinct new FileID.
func (s *Service) MarkFileRecordDeleted(ctx context.Context, tx *gorm.DB, relPath string) error {
	normPath, err := s.CanonicalRelPath(relPath)
	if err != nil {
		return err
	}
	database := s.db
	if tx != nil {
		database = tx
	}
	if database == nil {
		return nil
	}

	now := time.Now()
	if normPath == "" {
		return database.WithContext(ctx).Model(&model.FileRecord{}).
			Where("storage_id = ? AND is_deleted = ?", s.storageID, false).
			Updates(map[string]interface{}{
				"is_deleted": true,
				"deleted_at": now,
			}).Error
	}

	// LIKE treats %/_ as wildcards and SQLite compares it case-insensitively,
	// so it only narrows the candidates; the byte-exact prefix check below
	// decides which rows belong to the deleted path.
	prefix := normPath + "/"
	var candidates []model.FileRecord
	if err := database.WithContext(ctx).
		Where("storage_id = ? AND is_deleted = ? AND (relative_path = ? OR relative_path LIKE ? ESCAPE '\\')",
			s.storageID, false, normPath, sqlLikePrefix(normPath)).
		Find(&candidates).Error; err != nil {
		return err
	}
	ids := make([]uint, 0, len(candidates))
	for _, rec := range candidates {
		if rec.RelativePath == normPath || strings.HasPrefix(rec.RelativePath, prefix) {
			ids = append(ids, rec.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return database.WithContext(ctx).Model(&model.FileRecord{}).
		Where("id IN ?", ids).
		Updates(map[string]interface{}{
			"is_deleted": true,
			"deleted_at": now,
		}).Error
}

// UpdateFileRecordPath updates the path of a record and all descendants within a transaction,
// also updating any bound Shares so share links remain valid across renames/moves.
func (s *Service) UpdateFileRecordPath(ctx context.Context, tx *gorm.DB, oldRelPath, newRelPath string, storageMountPath string) error {
	oldNorm, err := s.CanonicalRelPath(oldRelPath)
	if err != nil {
		return err
	}
	newNorm, err := s.CanonicalRelPath(newRelPath)
	if err != nil {
		return err
	}
	database := s.db
	if tx != nil {
		database = tx
	}
	if database == nil {
		return nil
	}

	// 1. Update the direct target record
	err = database.WithContext(ctx).Model(&model.FileRecord{}).
		Where("storage_id = ? AND relative_path = ? AND is_deleted = ?", s.storageID, oldNorm, false).
		Updates(map[string]interface{}{
			"relative_path": newNorm,
			"revision":      gorm.Expr("revision + 1"),
			"updated_at":    time.Now(),
		}).Error
	if err != nil {
		return err
	}

	// 2. Update descendant records if directory. LIKE narrows the candidates
	// (and SQLite compares it case-insensitively), so an exact prefix check
	// decides which rows actually live under the moved path.
	oldPrefix := oldNorm + "/"
	var candidates []model.FileRecord
	err = database.WithContext(ctx).
		Where("storage_id = ? AND relative_path LIKE ? ESCAPE '\\' AND is_deleted = ?", s.storageID, sqlLikePrefix(oldNorm), false).
		Find(&candidates).Error
	if err != nil {
		return err
	}
	descendants := make([]model.FileRecord, 0, len(candidates))
	for _, d := range candidates {
		if strings.HasPrefix(d.RelativePath, oldPrefix) {
			descendants = append(descendants, d)
		}
	}

	for _, d := range descendants {
		suffix := strings.TrimPrefix(d.RelativePath, oldPrefix)
		updatedChildPath := stdpath.Join(newNorm, suffix)
		if err := database.WithContext(ctx).Model(&model.FileRecord{}).
			Where("id = ?", d.ID).
			Updates(map[string]interface{}{
				"relative_path": updatedChildPath,
				"revision":      gorm.Expr("revision + 1"),
				"updated_at":    time.Now(),
			}).Error; err != nil {
			return err
		}
	}

	// 3. Update Shares matching the moved path
	if storageMountPath != "" {
		mountPrefix := stdpath.Clean("/" + storageMountPath)
		if mountPrefix == "/" {
			mountPrefix = ""
		}
		oldShareRoot := stdpath.Clean(mountPrefix + "/" + oldNorm)
		newShareRoot := stdpath.Clean(mountPrefix + "/" + newNorm)

		// Direct match on Share.RootPath
		_ = database.WithContext(ctx).Model(&model.Share{}).
			Where("root_path = ?", oldShareRoot).
			Update("root_path", newShareRoot).Error

		// Descendant match on Share.RootPath. Reserve LIKE for candidate
		// narrowing and confirm the exact prefix before rewriting a share.
		sharePrefix := oldShareRoot + "/"
		var candidateShares []model.Share
		if err := database.WithContext(ctx).
			Where("root_path LIKE ? ESCAPE '\\'", sqlLikePrefix(oldShareRoot)).
			Find(&candidateShares).Error; err == nil {
			for _, sh := range candidateShares {
				if !strings.HasPrefix(sh.RootPath, sharePrefix) {
					continue
				}
				subSuffix := strings.TrimPrefix(sh.RootPath, sharePrefix)
				updatedSharePath := stdpath.Join(newShareRoot, subSuffix)
				_ = database.WithContext(ctx).Model(&model.Share{}).
					Where("id = ?", sh.ID).
					Update("root_path", updatedSharePath).Error
			}
		}
	}

	return nil
}

// TouchFileRecord increments revision and updates size/modtime for an existing active record.
func (s *Service) TouchFileRecord(ctx context.Context, tx *gorm.DB, relPath string, size int64, modTime time.Time) (*model.FileRecord, error) {
	normPath, err := s.CanonicalRelPath(relPath)
	if err != nil {
		return nil, err
	}
	database := s.db
	if tx != nil {
		database = tx
	}

	rec, err := s.GetActiveFileRecord(ctx, normPath)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return s.GetOrCreateFileRecord(ctx, normPath, false, size, modTime)
		}
		return nil, err
	}

	if database != nil {
		err = database.WithContext(ctx).Model(&model.FileRecord{}).
			Where("id = ?", rec.ID).
			Updates(map[string]interface{}{
				"revision":   rec.Revision + 1,
				"size":       size,
				"mod_time":   modTime,
				"updated_at": time.Now(),
			}).Error
		if err != nil {
			return nil, err
		}
		rec.Revision++
		rec.Size = size
		rec.ModTime = modTime
	}
	return rec, nil
}
