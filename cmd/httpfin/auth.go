package main

import (
	"crypto/subtle"
	"net/http"
)

// dashboardAuth protects the inspector surface when both credentials are
// configured. Health remains public so container and orchestrator probes do
// not need to know dashboard credentials.
func dashboardAuth(next http.Handler, username, password string) http.Handler {
	if username == "" && password == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok || !constantTimeEqual(user, username) || !constantTimeEqual(pass, password) {
			w.Header().Set("WWW-Authenticate", `Basic realm="httpfin"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func constantTimeEqual(left, right string) bool {
	if len(left) != len(right) {
		// Compare fixed-size zero-padded values even when lengths differ.
		leftBytes := []byte(left)
		rightBytes := []byte(right)
		max := len(leftBytes)
		if len(rightBytes) > max {
			max = len(rightBytes)
		}
		bufLeft := make([]byte, max)
		bufRight := make([]byte, max)
		copy(bufLeft, leftBytes)
		copy(bufRight, rightBytes)
		return subtle.ConstantTimeCompare(bufLeft, bufRight) == 1 && len(left) == len(right)
	}
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}
