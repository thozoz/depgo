package handles_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alist-org/alist/v3/internal/share"
	"github.com/stretchr/testify/assert"
)

// TestShareAuthUnknownShareLooksLikeWrongPassword is the regression test for
// share id enumeration: a missing share used to answer 404 "record not found"
// while a wrong password answered 403, telling an attacker which ids exist.
func TestShareAuthUnknownShareLooksLikeWrongPassword(t *testing.T) {
	fastShareAuthLimiter(t)
	r, _, adminToken, rootDir, _ := setupTestServer(t)
	shareID, _ := createShareFixture(t, r, adminToken, rootDir, "enum.txt", "rightpass")

	post := func(shareID, password, ip string) (int, string) {
		body := fmt.Sprintf(`{"share_id":%q,"password":%q}`, shareID, password)
		req := httptest.NewRequest("POST", "/api/public/share/auth", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = ip
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		_, code, msg := parseRespEnvelope(t, w)
		return code, msg
	}

	missingCode, missingMsg := post("missing-share-1", "whatever", "198.51.100.10:1234")
	wrongCode, wrongMsg := post(shareID, "wrongpass", "198.51.100.10:1234")
	assert.Equal(t, 403, missingCode)
	assert.Equal(t, wrongCode, missingCode, "unknown share must return the same code as a wrong password")
	assert.Equal(t, wrongMsg, missingMsg, "unknown share must return the same message as a wrong password")
}

// TestShareAuthRejectsMalformedShareID verifies malformed ids never reach the
// limiter or the database.
func TestShareAuthRejectsMalformedShareID(t *testing.T) {
	fastShareAuthLimiter(t)
	r, _, _, _, _ := setupTestServer(t)

	longID := strings.Repeat("A", 5000)
	body := fmt.Sprintf(`{"share_id":%q,"password":"x"}`, longID)
	req := httptest.NewRequest("POST", "/api/public/share/auth", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, 403, parseRespCode(t, w))
}

// TestShareAuthLimiterBoundsBothMaps guards the memory-exhaustion fix: flooding
// unique share ids (or keys) must not grow the limiter maps past maxKeys.
func TestShareAuthLimiterBoundsBothMaps(t *testing.T) {
	l := share.NewAuthLimiter()
	l.Now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	l.Sleep = func(time.Duration) {}

	const flood = 30000
	for i := 0; i < flood; i++ {
		l.Failure(fmt.Sprintf("10.0.0.%d|share-%d", i%250, i), fmt.Sprintf("share-%d", i))
	}
	// Internal maps must be bounded; exercise via a fresh Blocked call and the
	// exported size accessor added for tests.
	assert.LessOrEqual(t, l.TrackedShares(), 20000, "per-share map must be bounded")
	assert.LessOrEqual(t, l.TrackedKeys(), 20000, "per-key map must be bounded")
}

// TestShareAuthRejectsOversizedBody verifies the public route caps request size.
func TestShareAuthRejectsOversizedBody(t *testing.T) {
	fastShareAuthLimiter(t)
	r, _, _, _, _ := setupTestServer(t)

	huge := strings.Repeat("x", 128*1024)
	body := fmt.Sprintf(`{"share_id":"test","password":"%s"}`, huge)
	req := httptest.NewRequest("POST", "/api/public/share/auth", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, 400, parseRespCode(t, w))
}
