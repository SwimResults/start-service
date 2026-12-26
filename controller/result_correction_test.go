package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Results may only be corrected by the managers of that meeting and by admins.
func TestResultCorrectionPermissions(t *testing.T) {
	callers := permissionTestRouter(t, startController)

	const start = "/start/64b000000000000000000001/result"
	for _, route := range []struct{ method, path string }{
		{http.MethodPut, start},
		{http.MethodDelete, start},
		{http.MethodPost, start + "/move"},
	} {
		for _, tt := range []struct {
			meeting, query, caller string
			want                   int
		}{
			{"OWN26", "", "anonymous", http.StatusUnauthorized},
			{"OWN26", "", "user", http.StatusForbidden},
			{"OWN26", "", "manager", reached},
			{"OTHER26", "", "manager", http.StatusForbidden},
			{"OTHER26", "?meeting=OWN26", "manager", http.StatusBadRequest},
			{"OTHER26", "", "admin", reached},
		} {
			path := "/start/meet/" + tt.meeting + route.path + tt.query
			req := httptest.NewRequest(route.method, path, nil)
			if callers[tt.caller] != "" {
				req.Header.Set("Authorization", callers[tt.caller])
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Errorf("%s %s as %s: %d, want %d", route.method, path, tt.caller, w.Code, tt.want)
			}
		}
	}
}
