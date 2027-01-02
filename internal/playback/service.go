// Package playback composes the protocol-specific streaming adapters and
// translates the repository's device model into streaming targets. It has no
// presentation or credential responsibilities.
package playback

import (
	"context"
	"errors"

	"github.com/leonisauro/castui/internal/cast"
	"github.com/leonisauro/castui/internal/device"
	"github.com/leonisauro/castui/internal/dlna"
	"github.com/leonisauro/castui/internal/roku"
	"github.com/leonisauro/castui/internal/streaming"
)

var ErrNilService = errors.New("playback: service is nil")

// NewService registers the built-in playback adapters without opening a
// connection. The policy callback is consulted only when a DLNA session is
// explicitly opened, and nil means the conservative default (false).
func NewService(dlnaNearEndStopAsFinish func() bool) (*streaming.Service, error) {
	service := streaming.New()
	registrations := []struct {
		protocol  string
		connector streaming.Connector
	}{
		{"cast", func(ctx context.Context, target streaming.Target, endpoint streaming.Endpoint) (streaming.Session, error) {
			return cast.NewSession(ctx, cast.Device{Name: target.Name, Host: endpoint.Host, Port: endpoint.Port})
		}},
		{"roku-ecp", func(ctx context.Context, _ streaming.Target, endpoint streaming.Endpoint) (streaming.Session, error) {
			return roku.NewSessionClient(ctx, roku.NewClient(endpoint.Host, endpoint.Port))
		}},
		{dlna.Protocol, func(ctx context.Context, _ streaming.Target, endpoint streaming.Endpoint) (streaming.Session, error) {
			assumeFinish := dlnaNearEndStopAsFinish != nil && dlnaNearEndStopAsFinish()
			return dlna.NewSession(ctx, dlna.SessionConfig{
				AVTransportServiceType:       endpoint.Metadata[dlna.MetadataAVTransportServiceType],
				AVTransportControlURL:        endpoint.Metadata[dlna.MetadataAVTransportControlURL],
				ConnectionManagerServiceType: endpoint.Metadata[dlna.MetadataConnectionManagerServiceType],
				ConnectionManagerControlURL:  endpoint.Metadata[dlna.MetadataConnectionManagerControlURL],
				AssumeNearEndStopIsFinish:    assumeFinish,
			})
		}},
	}
	for _, registration := range registrations {
		if err := service.Register(registration.protocol, registration.connector); err != nil {
			return nil, err
		}
	}
	return service, nil
}

// Target returns a detached playback view of one physically identified
// device. Endpoint metadata is copied so neither side can mutate the other's
// routing snapshot.
func Target(dev device.Device) streaming.Target {
	physical := dev.Physical()
	target := streaming.Target{ID: physical.ID, Name: physical.PreferredName()}
	for _, capability := range physical.StreamingEndpoints() {
		metadata := make(map[string]string, len(capability.Metadata))
		for key, value := range capability.Metadata {
			metadata[key] = value
		}
		target.Endpoints = append(target.Endpoints, streaming.Endpoint{
			Protocol: capability.Protocol,
			Host:     capability.Endpoint.Host,
			Port:     capability.Endpoint.Port,
			Metadata: metadata,
		})
	}
	return target
}

// Open selects the first registered, advertised playback endpoint. It never
// guesses another protocol after a connector fails.
func Open(ctx context.Context, service *streaming.Service, dev device.Device) (streaming.Session, streaming.Endpoint, error) {
	if service == nil {
		return nil, streaming.Endpoint{}, ErrNilService
	}
	return service.Open(ctx, Target(dev))
}
