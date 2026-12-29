package handles_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alist-org/alist/v3/internal/conf"
	"github.com/alist-org/alist/v3/internal/db"
	"github.com/alist-org/alist/v3/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoginThrottleIgnoresSpoofedForwardedFor is the regression test for the
// rate-limit bypass: Gin trusted every proxy by default, so a client could pick
// a fresh X-Forwarded-For value per batch and reset the per-IP login counter.
func TestLoginThrottleIgnoresSpoofedForwardedFor(t *testing.T) {
	r, _, _, _, _ := setupTestServer(t)
	seedTestRole(t)

	user := &model.User{ID: 610, Username: "xff-burst", Role: model.Roles{testRoleID}, BasePath: "/", Authn: "[]"}
	user.SetPassword("xff-password")
	require.NoError(t, db.CreateUser(user))

	attempt := func(forwardedFor string) int {
		body := fmt.Sprintf(`{"username":"xff-burst","password":"wrong-%s"}`, forwardedFor)
		req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", forwardedFor)
		req.RemoteAddr = "203.0.113.201:1234"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		_, code, _ := parseRespEnvelope(t, w)
		return code
	}

	for i := 0; i < 5; i++ {
		assert.NotEqual(t, 429, attempt(fmt.Sprintf("10.9.9.%d", i)))
	}
	// Rotating the header must not grant a fresh budget beyond the threshold.
	assert.Equal(t, 429, attempt("10.9.9.99"),
		"spoofed X-Forwarded-For must not bypass the login throttle")
}

// TestTrustedProxyHeaderHonoredOnlyForConfiguredProxy verifies the configuration
// semantics of the trusted proxy list.
func TestTrustedProxyHeaderHonoredOnlyForConfiguredProxy(t *testing.T) {
	oldConf := conf.Conf
	t.Cleanup(func() { conf.Conf = oldConf })
	conf.Conf = conf.DefaultConfig()

	assert.False(t, conf.IsTrustedProxy("198.51.100.7:5555"), "no proxies are trusted by default")
	assert.False(t, conf.IsTrustedProxy("not-an-ip"))

	conf.Conf.Scheme.TrustedProxies = []string{"10.0.0.0/8", "192.0.2.10"}
	assert.True(t, conf.IsTrustedProxy("10.1.2.3:443"))
	assert.True(t, conf.IsTrustedProxy("192.0.2.10"))
	assert.False(t, conf.IsTrustedProxy("192.0.2.11:443"))
}

// TestGetApiUrlIgnoresForwardedHostFromUntrustedPeer is the regression test for
// share URLs pointing at an attacker-controlled host supplied in
// X-Forwarded-Host by a direct client.
func TestGetApiUrlIgnoresForwardedHostFromUntrustedPeer(t *testing.T) {
	r, _, adminToken, rootDir, _ := setupTestServer(t)
	require.NoError(t, os.WriteFile(filepath.Join(rootDir, "demo.txt"), []byte("demo"), 0644))

	body := `{"path":"/demo.txt","share_id":"hostspoof1"}`
	req := httptest.NewRequest("POST", "/api/share/create", strings.NewReader(body))
	req.Header.Set("Authorization", adminToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.RemoteAddr = "203.0.113.50:1234"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 200, parseRespCode(t, w), w.Body.String())
	assert.NotContains(t, w.Body.String(), "evil.example",
		"X-Forwarded-Host from an untrusted peer must not influence generated URLs")
}
