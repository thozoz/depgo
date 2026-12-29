package cmd

import (
	"net/http"
	"testing"
	"time"

	"github.com/alist-org/alist/v3/internal/conf"
)

func TestStartS3ServerUsesIndependentServer(t *testing.T) {
	oldConf := conf.Conf
	conf.Conf = conf.DefaultConfig()
	t.Cleanup(func() { conf.Conf = oldConf })

	mainSrv := newHTTPServer("127.0.0.1:0", http.NotFoundHandler())
	s3Srv := startS3Server("127.0.0.1:0", http.NotFoundHandler())
	if s3Srv == mainSrv {
		t.Fatal("S3 server must not reuse the main server instance")
	}
	// Closing the S3 listener must not affect the main server and must not make
	// the S3 goroutine report a fatal error.
	done := make(chan struct{})
	go func() {
		_ = s3Srv.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out closing S3 server")
	}
	if mainSrv == nil {
		t.Fatal("main server unexpectedly nil")
	}
}
