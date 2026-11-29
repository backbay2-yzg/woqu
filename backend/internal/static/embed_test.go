package static

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSPAHandlerRoutingAndAPIExclusion(t *testing.T) {
	h := SPAHandler()

	// /api/* and /uploads/* must return 404 (not index.html)
	for _, p := range []string{"/api/v1/unknown", "/uploads/missing.png"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %s, got %d", p, rec.Code)
		}
	}

	// Client SPA route falls back to 200 (index.html or fallback notice)
	req := httptest.NewRequest(http.MethodGet, "/p/some-page-id", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for SPA route, got %d", rec.Code)
	}
}
