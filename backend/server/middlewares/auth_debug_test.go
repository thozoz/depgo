package middlewares

import (
	"bytes"
	"strings"
	"testing"

	"github.com/alist-org/alist/v3/internal/model"
	log "github.com/sirupsen/logrus"
)

func TestDebugAuthUserDoesNotLeakCredentialFields(t *testing.T) {
	oldOut := log.StandardLogger().Out
	oldLevel := log.GetLevel()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	log.SetLevel(log.DebugLevel)
	defer func() {
		log.SetOutput(oldOut)
		log.SetLevel(oldLevel)
	}()

	user := &model.User{
		ID:        42,
		Username:  "alice",
		PwdHash:   "hash-secret-value",
		Salt:      "salt-secret-value",
		OtpSecret: "otp-secret-value",
	}
	debugAuthUser("use login token", user)
	out := buf.String()
	for _, secret := range []string{"hash-secret-value", "salt-secret-value", "otp-secret-value"} {
		if strings.Contains(out, secret) {
			t.Fatalf("debug auth log leaked %q:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "id=42") || !strings.Contains(out, "username=alice") {
		t.Fatalf("expected safe user identifiers, got %q", out)
	}
}
