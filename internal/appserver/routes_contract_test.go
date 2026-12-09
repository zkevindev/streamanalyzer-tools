package appserver

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// The fixture was recorded from the pre-refactor router. Change it only when
// deliberately adding or changing the public method/path contract.
func TestRouteContract(t *testing.T) {
	cfg := &Config{}
	cfg.Server.DataDir = t.TempDir()
	server, err := newServer(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown(context.Background())
	routes := []string{}
	for _, route := range server.httpServer.Handler.(*gin.Engine).Routes() {
		routes = append(routes, route.Method+" "+route.Path)
	}
	sort.Strings(routes)
	got := strings.Join(routes, "\n") + "\n"
	want, err := os.ReadFile("testdata/http_routes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("HTTP routes changed; compare against testdata/http_routes.txt:\n%s", got)
	}
}
