package handles

import (
	"path/filepath"
	"testing"

	"github.com/alist-org/alist/v3/internal/conf"
	"github.com/alist-org/alist/v3/internal/db"
	"github.com/alist-org/alist/v3/internal/model"
	"github.com/alist-org/alist/v3/internal/op"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestFilterRelatedAccessibleHonorsChildMeta(t *testing.T) {
	oldConf := conf.Conf
	conf.Conf = conf.DefaultConfig()
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "related.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	db.Init(database)
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close(); conf.Conf = oldConf })

	role := model.Role{ID: 951, Name: "reader", PermissionScopes: []model.PermissionEntry{{Path: "/", Permission: 0xFFFE}}}
	if err := db.CreateRole(&role); err != nil {
		t.Fatal(err)
	}
	// Hide secret siblings in the parent directory while allowing the rest.
	if err := op.CreateMeta(&model.Meta{
		Path: "/related-scope",
		Hide: `^report-secret.*`,
		HSub: true,
	}); err != nil {
		t.Fatal(err)
	}

	user := &model.User{ID: 951, Username: "reader", BasePath: "/", Role: model.Roles{int(role.ID)}}
	objs := []model.Obj{
		&model.Object{Name: "report-public.txt"},
		&model.Object{Name: "report-secret.pdf"},
		&model.Object{Name: "report-notes.md"},
	}
	matched := filterRelated(objs, &model.Object{Name: "report.txt"})
	if len(matched) != 3 {
		t.Fatalf("expected all three siblings to match prefix, got %d", len(matched))
	}
	got := filterRelatedAccessible(user, "/related-scope", matched)
	names := make([]string, 0, len(got))
	for _, o := range got {
		names = append(names, o.GetName())
	}
	if len(names) != 2 || names[0] != "report-public.txt" || names[1] != "report-notes.md" {
		t.Fatalf("hidden sibling must be filtered from related results, got %v", names)
	}
}
