package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"streamanalyzer/internal/diagnostic"
	"streamanalyzer/internal/offline"
	"streamanalyzer/internal/onvifdiscovery"
	"streamanalyzer/internal/simulator"
)

// Services are supplied by the composition root. The router does not construct,
// load or shut down a service; it only maps HTTP requests onto existing services.
type Services struct {
	Offline     *offline.Manager
	Diagnostics *diagnostic.Service
	Discovery   *onvifdiscovery.Manager
	Simulators  *simulator.Suite
	History     RunHistory
}

func NewRouter(d Services) http.Handler {
	r := gin.Default()
	NewHandler(d.Offline).RegisterRoutes(r)
	RegisterDiagnosticRoutes(r, d.Diagnostics)
	RegisterONVIFDiscoveryRoutes(r, d.Discovery)
	RegisterSimulatorHistoryRoutes(r, d.History)
	registerSimulatorRoutes(r, d.Simulators)
	return r
}
