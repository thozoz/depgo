package bootstrap

import (
	"bytes"
	"strings"
	"testing"

	"github.com/alist-org/alist/v3/internal/conf"
	log "github.com/sirupsen/logrus"
)

func captureDebugLog(t *testing.T, fn func()) string {
	t.Helper()
	oldOut := log.StandardLogger().Out
	oldLevel := log.GetLevel()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	log.SetLevel(log.DebugLevel)
	defer func() {
		log.SetOutput(oldOut)
		log.SetLevel(oldLevel)
	}()
	fn()
	return buf.String()
}

func TestDebugLogConfigDoesNotLeakSecrets(t *testing.T) {
	oldConf := conf.Conf
	conf.Conf = conf.DefaultConfig()
	t.Cleanup(func() { conf.Conf = oldConf })
	conf.Conf.JwtSecret = "super-secret-jwt-value"
	conf.Conf.Database.Password = "super-secret-db-password"
	conf.Conf.Database.DSN = "postgres://user:super-secret-dsn@db/app"
	conf.Conf.Meilisearch.APIKey = "super-secret-meili-key"

	out := captureDebugLog(t, debugLogConfig)
	for _, secret := range []string{
		"super-secret-jwt-value",
		"super-secret-db-password",
		"super-secret-dsn",
		"super-secret-meili-key",
	} {
		if strings.Contains(out, secret) {
			t.Fatalf("debug config log leaked %q:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "config:") {
		t.Fatalf("expected config summary in debug log, got %q", out)
	}
}
