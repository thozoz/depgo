package server

import (
	"net/http/httptest"
	"testing"

	"github.com/alist-org/alist/v3/internal/conf"
	"github.com/gin-gonic/gin"
)

// TestTrustedProxyHeadersAreIgnoredByDefault is the regression test for the
// rate-limit bypass through spoofed X-Forwarded-For: Gin trusts every proxy by
// default, so any client could pick its own apparent IP per request. With the
// default (empty) trusted-proxy list, ClientIP must come from the connection.
func TestTrustedProxyHeadersAreIgnoredByDefault(t *testing.T) {
	old := conf.Conf
	conf.Conf = conf.DefaultConfig()
	t.Cleanup(func() { conf.Conf = old })

	gin.SetMode(gin.TestMode)
	r := gin.New()
	if err := ConfigureTrustedProxies(r); err != nil {
		t.Fatal(err)
	}
	r.GET("/ip", func(c *gin.Context) { c.String(200, c.ClientIP()) })

	req := httptest.NewRequest("GET", "/ip", nil)
	req.RemoteAddr = "198.51.100.10:1234"
	req.Header.Set("X-Forwarded-For", "10.0.0.99")
	req.Header.Set("X-Real-IP", "10.0.0.99")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Body.String(); got != "198.51.100.10" {
		t.Fatalf("spoofed forwarding header changed ClientIP to %q", got)
	}
}

// TestTrustedProxyHeaderHonouredWhenConfigured proves operators behind a
// reverse proxy can still opt in explicitly.
func TestTrustedProxyHeaderHonouredWhenConfigured(t *testing.T) {
	old := conf.Conf
	conf.Conf = conf.DefaultConfig()
	conf.Conf.Scheme.TrustedProxies = []string{"127.0.0.1"}
	t.Cleanup(func() { conf.Conf = old })

	gin.SetMode(gin.TestMode)
	r := gin.New()
	if err := ConfigureTrustedProxies(r); err != nil {
		t.Fatal(err)
	}
	r.GET("/ip", func(c *gin.Context) { c.String(200, c.ClientIP()) })

	req := httptest.NewRequest("GET", "/ip", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if got := w.Body.String(); got != "203.0.113.7" {
		t.Fatalf("trusted proxy header was not honoured, got %q", got)
	}
}
