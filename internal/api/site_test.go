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
		for _, path := range []string{"/", "/site/style.css", "/site/courier.png", "/site/manrope.woff2", "/site/fraunces.woff2"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if w.Code != 200 || w.Body.Len() == 0 {
				t.Fatal(path, w.Code)
			}
			if path == "/" {
				for _, want := range []string{"Confirmed by lookup", "Safe to retry once", "Held for review", "2 records", "</html>"} {
					if !strings.Contains(w.Body.String(), want) {
						t.Fatal(want)
					}
				}
			}
		}
	}
}
