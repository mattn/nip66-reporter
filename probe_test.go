package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFetchInfo(t *testing.T) {
	infoRetryDelay = time.Millisecond
	const good = `{"name":"Test Relay","supported_nips":[1,11]}`
	tests := []struct {
		name      string
		responses []string // the last one repeats
		want      string
		requests  int
	}{
		{"first attempt", []string{good}, "Test Relay", 1},
		{"after an HTML error", []string{"<html>502</html>", good}, "Test Relay", 2},
		{"after a JSON error", []string{`{"error":"bad gateway"}`, "", good}, "Test Relay", 3},
		{"never", []string{"<html>502</html>"}, "", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(tt.responses[min(n, len(tt.responses)-1)]))
				n++
			}))
			defer srv.Close()

			info := fetchInfo(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http"), time.Second)
			got := ""
			if info != nil {
				got = info.Name
			}
			if got != tt.want || n != tt.requests {
				t.Errorf("got %q after %d requests, want %q after %d", got, n, tt.want, tt.requests)
			}
		})
	}
}
