package static

import "testing"

func TestBasePathRelativeStaticChecks(t *testing.T) {
	cases := []struct {
		basePath   string
		reqPath    string
		wantAPI    bool
		wantAssets bool
	}{
		{"", "/api/missing", true, false},
		{"", "/assets/index.js", false, true},
		{"/depgo", "/depgo/api/missing", true, false},
		{"/depgo", "/depgo/assets/index.js", false, true},
		{"/depgo", "/depgo/images/logo.svg", false, true},
		{"/depgo", "/depgo/assets", false, false},
		{"/depgo", "/depgo/api", false, false},
		{"/depgo", "/depgo/static-shell", false, false},
		{"/depgo/", "/depgo/api/missing", true, false},
	}
	for _, tc := range cases {
		if got := isAPIPath(tc.reqPath, tc.basePath); got != tc.wantAPI {
			t.Errorf("isAPIPath(%q, %q) = %v, want %v", tc.reqPath, tc.basePath, got, tc.wantAPI)
		}
		if got := isAssetPath(tc.reqPath, tc.basePath); got != tc.wantAssets {
			t.Errorf("isAssetPath(%q, %q) = %v, want %v", tc.reqPath, tc.basePath, got, tc.wantAssets)
		}
	}
}
