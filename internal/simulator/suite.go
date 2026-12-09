// Package simulator owns the set of local protocol simulators used by one
// application instance. Subpackages implement the individual protocols.
package simulator

import (
	"streamanalyzer/internal/simulator/gb28181"
	"streamanalyzer/internal/simulator/hlsorigin"
	"streamanalyzer/internal/simulator/mediasource"
	"streamanalyzer/internal/simulator/onvif"
	"streamanalyzer/internal/simulator/pusher"
	"streamanalyzer/internal/simulator/sipphone"
	"streamanalyzer/internal/simulator/whep"
)

// Suite's zero value is ready to run. Do not copy it after first use.
type Suite struct {
	Pusher     pusher.Manager
	WHEP       whep.Manager
	RTMP       mediasource.RTMPManager
	RTSP       mediasource.RTSPManager
	Media      mediasource.Manager
	GBDevice   gb28181.Manager
	GBPlatform gb28181.PlatformManager
	ONVIF      onvif.Manager
	HLS        hlsorigin.Manager
	SIP        sipphone.Manager
}

// Close stops consumers before their sources and returns any pusher drain error.
// Never leave other protocols running because a single manager failed to stop.
func (s *Suite) Close() error {
	err := s.Pusher.Close()
	s.WHEP.Close()
	s.RTMP.Close()
	s.RTSP.Close()
	s.Media.Close()
	s.HLS.Close()
	s.SIP.Close()
	s.ONVIF.Close()
	s.GBDevice.Close()
	s.GBPlatform.Close()
	return err
}
