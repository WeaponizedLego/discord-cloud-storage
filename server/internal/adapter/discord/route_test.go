package discord

import "testing"

func TestRouteKey(t *testing.T) {
	t.Parallel()
	tests := []struct{ method, path, want string }{
		{"GET", "/channels/123/messages/456", "GET /channels/123/messages/:id"},
		{"DELETE", "/channels/123/messages/789", "DELETE /channels/123/messages/:id"},
		{"POST", "/guilds/42/channels", "POST /guilds/42/channels"},
		{"GET", "/channels/1/messages?limit=100", "GET /channels/1/messages"},
		{"GET", "/users/@me", "GET /users/@me"},
	}
	for _, tt := range tests {
		if got := routeKey(tt.method, tt.path); got != tt.want {
			t.Errorf("routeKey(%s %s) = %q, want %q", tt.method, tt.path, got, tt.want)
		}
	}
}
