package controller

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/swimresults/service-core/security"
)

// reached is answered in place of the handler, which needs a database
const reached = http.StatusTeapot

// permissionTestRouter replaces the router by one with only the given routes and without their handlers. Returns the
// Authorization headers of the callers: anonymous, user, manager (of OWN26), admin.
func permissionTestRouter(t *testing.T, routes func()) map[string]string {
	t.Helper()
	gin.SetMode(gin.TestMode)

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	security.InitAuthMiddleware(&security.AuthMiddlewareConfig{
		ServiceKey:     "test-service-key",
		TokenPublicKey: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
	})

	previous := router
	t.Cleanup(func() { router = previous })
	router = gin.New()
	router.Use(security.AuthMiddleware(), func(c *gin.Context) { c.AbortWithStatus(reached) })
	routes()

	token := func(roles []string, events []string) string {
		signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"sub":          "user",
			"exp":          time.Now().Add(time.Hour).Unix(),
			"realm_access": map[string]any{"roles": roles},
			"events":       events,
		}).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + signed
	}
	return map[string]string{
		"anonymous": "",
		"user":      token([]string{}, []string{}),
		"manager":   token([]string{"manager"}, []string{"OWN26"}),
		"admin":     token([]string{"admin"}, []string{}),
	}
}

// Registrations contain personal data: no read route may be reachable without the right permission.
func TestRegistrationReadPermissions(t *testing.T) {
	callers := permissionTestRouter(t, registrationController)

	const id = "/registration/64b000000000000000000001"
	tests := []struct {
		path   string
		caller string
		want   int
	}{
		{id, "anonymous", http.StatusUnauthorized},
		{id, "user", http.StatusForbidden},
		{id, "manager", http.StatusForbidden},
		{id + "?meeting=OWN26", "manager", http.StatusForbidden},
		{id, "admin", reached},

		{"/registration/meet/OWN26", "anonymous", http.StatusUnauthorized},
		{"/registration/meet/OWN26", "user", http.StatusForbidden},
		{"/registration/meet/OWN26", "manager", reached},
		{"/registration/meet/OTHER26", "manager", http.StatusForbidden},
		{"/registration/meet/OTHER26?meeting=OWN26", "manager", http.StatusBadRequest},
		{"/registration/meet/OTHER26", "admin", reached},

		{"/registration/meet/OWN26/me", "anonymous", http.StatusUnauthorized},
		{"/registration/meet/OWN26/me", "user", http.StatusForbidden},
		{"/registration/meet/OWN26/me", "manager", reached},
		{"/registration/meet/OTHER26/me", "manager", http.StatusForbidden},
		{"/registration/meet/OTHER26/me", "admin", reached},
	}
	for _, tt := range tests {
		t.Run(tt.caller+" "+tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if auth := callers[tt.caller]; auth != "" {
				req.Header.Set("Authorization", auth)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Errorf("status %d, want %d (%s)", w.Code, tt.want, w.Body)
			}
		})
	}
}
