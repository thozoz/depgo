package bootstrap

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alist-org/alist/v3/cmd/flags"
	"github.com/alist-org/alist/v3/internal/conf"
)

// TestInitConfigUsesPrivatePermissions is the regression test for config.json
// and the data/temp directories being created world-readable (0644/0755), even
// though config.json carries the JWT secret and DB credentials.
func TestInitConfigUsesPrivatePermissions(t *testing.T) {
	oldConf := conf.Conf
	oldData := flags.DataDir
	t.Cleanup(func() {
		conf.Conf = oldConf
		flags.DataDir = oldData
	})
	base := t.TempDir()
	flags.DataDir = filepath.Join(base, "data")
	conf.Conf = conf.DefaultConfig()
	conf.Conf.TempDir = filepath.Join(flags.DataDir, "temp")

	InitConfig()

	info, err := os.Stat(flags.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("data dir mode = %o, want 700", info.Mode().Perm())
	}
	for _, p := range []string{
		filepath.Join(flags.DataDir, "config.json"),
		conf.Conf.TempDir,
	} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		want := os.FileMode(0o600)
		if info.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Fatalf("%s mode = %o, want %o", p, info.Mode().Perm(), want)
		}
	}
}
