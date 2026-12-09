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
	if got != routeFixtureLF(string(want)) {
		t.Fatalf("HTTP routes changed; compare against testdata/http_routes.txt:\n%s", got)
	}
}

// Git can check out text fixtures as CRLF on Windows. Only normalize that
// pair; method, path, order, blank lines and the terminal newline still matter.
func routeFixtureLF(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

func TestRouteFixtureEOL(t *testing.T) {
	const want = "GET /\nPOST /sample\n"
	if routeFixtureLF("GET /\r\nPOST /sample\r\n") != want || routeFixtureLF(want) != want {
		t.Fatal("valid route line endings changed the contract")
	}
	for _, different := range []string{"GET /changed\r\nPOST /sample\r\n", "GET /\rPOST /sample\r", "GET /\r\nPOST /sample", "GET /\r\n\r\nPOST /sample\r\n"} {
		if routeFixtureLF(different) == want {
			t.Fatalf("accepted non-EOL change: %q", different)
		}
	}
}
