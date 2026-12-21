package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSite(t *testing.T) {
	secured, err := ForTenant(nil, "demo", strings.Repeat("a", 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []http.Handler{Site(), New(nil), secured} {
		for _, path := range []string{"/", "/audit", "/site/audit.css", "/site/workspace.css", "/site/audit.mjs", "/site/audit-core.mjs", "/site/compare.mjs", "/site/agency.mjs", "/site/agency-ui.mjs", "/site/workspace.mjs", "/site/backup.mjs", "/site/workspace-ui.mjs", "/site/style.css", "/site/courier.png", "/site/manrope.woff2", "/site/fraunces.woff2"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if w.Code != 200 || w.Body.Len() == 0 {
				t.Fatal(path, w.Code)
			}
			if path == "/audit" {
				for _, policy := range []string{"connect-src 'none'", "form-action 'none'", "default-src 'none'"} {
					if !strings.Contains(w.Header().Get("Content-Security-Policy"), policy) {
						t.Fatal(policy)
					}
				}
			}
			if strings.HasSuffix(path, ".mjs") && !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
				t.Fatal(path)
			}
			if path == "/" {
				for _, want := range []string{"href=\"/audit\"", "Confirmed by lookup", "Safe to retry once", "Held for review", "2 records", "</html>"} {
					if !strings.Contains(w.Body.String(), want) {
						t.Fatal(want)
					}
				}
			}
		}
	}
}
