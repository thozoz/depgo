package handles_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestShareProxyRejectsNonPreviewableFiles is the regression test for
// allow_download=false being bypassable through /sp: the proxy served the full
// bytes of any file when allow_preview was true, and preview URLs were emitted
// for archives/text as well as images and PDFs.
func TestShareProxyRejectsNonPreviewableFiles(t *testing.T) {
	r, _, adminToken, rootDir, _ := setupTestServer(t)

	require.NoError(t, os.WriteFile(filepath.Join(rootDir, "secret.zip"), []byte("ZIP-DATA-SECRET"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(rootDir, "notes.txt"), []byte("TEXT-SECRET"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(rootDir, "photo.png"), []byte("\x89PNG\r\n\x1a\n..."), 0644))

	body := `{"path":"/secret.zip","share_id":"zippreview","allow_preview":true,"allow_download":false}`
	req := httptest.NewRequest("POST", "/api/share/create", strings.NewReader(body))
	req.Header.Set("Authorization", adminToken)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 200, parseRespCode(t, w), w.Body.String())

	// The share listing/get must not advertise a preview URL for a zip.
	reqGet := httptest.NewRequest("POST", "/api/public/share/get",
		strings.NewReader(`{"share_id":"zippreview","path":"/"}`))
	reqGet.Header.Set("Content-Type", "application/json")
	wGet := httptest.NewRecorder()
	r.ServeHTTP(wGet, reqGet)
	require.Equal(t, 200, parseRespCode(t, wGet), wGet.Body.String())
	var getResp struct {
		Data struct {
			Item struct {
				PreviewURL  string `json:"preview_url"`
				DownloadURL string `json:"download_url"`
			} `json:"item"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(wGet.Body.Bytes(), &getResp))
	assert.Empty(t, getResp.Data.Item.PreviewURL, "non-previewable file must not get a preview_url")
	assert.Empty(t, getResp.Data.Item.DownloadURL, "allow_download=false must omit download_url")

	// Direct /sp access must be refused for the archive.
	reqProxy := httptest.NewRequest("GET", "/sp/zippreview?type=preview", nil)
	wProxy := httptest.NewRecorder()
	r.ServeHTTP(wProxy, reqProxy)
	assert.Equal(t, 403, parseRespCode(t, wProxy), wProxy.Body.String())
	assert.NotContains(t, wProxy.Body.String(), "ZIP-DATA-SECRET")

	// An image share still gets a preview URL and serves /sp.
	imgBody := `{"path":"/photo.png","share_id":"imgpreview","allow_preview":true,"allow_download":false}`
	reqImg := httptest.NewRequest("POST", "/api/share/create", strings.NewReader(imgBody))
	reqImg.Header.Set("Authorization", adminToken)
	reqImg.Header.Set("Content-Type", "application/json")
	wImg := httptest.NewRecorder()
	r.ServeHTTP(wImg, reqImg)
	require.Equal(t, 200, parseRespCode(t, wImg), wImg.Body.String())

	reqImgGet := httptest.NewRequest("POST", "/api/public/share/get",
		strings.NewReader(`{"share_id":"imgpreview","path":"/"}`))
	reqImgGet.Header.Set("Content-Type", "application/json")
	wImgGet := httptest.NewRecorder()
	r.ServeHTTP(wImgGet, reqImgGet)
	require.Equal(t, 200, parseRespCode(t, wImgGet), wImgGet.Body.String())
	assert.Contains(t, wImgGet.Body.String(), `"preview_url"`, "image preview must still be advertised")

	reqImgProxy := httptest.NewRequest("GET", "/sp/imgpreview?type=preview", nil)
	wImgProxy := httptest.NewRecorder()
	r.ServeHTTP(wImgProxy, reqImgProxy)
	assert.Equal(t, http.StatusOK, wImgProxy.Code, "image preview must still be served")
}
