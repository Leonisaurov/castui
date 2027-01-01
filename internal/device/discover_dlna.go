package device

import (
	"context"

	"github.com/leonisauro/castui/internal/dlna"
)

type dlnaDiscoverySource struct {
	discover         func(context.Context) ([]dlna.Device, error)
	discoverCoverage func(context.Context) ([]dlna.Device, bool, error)
}

func (s dlnaDiscoverySource) Name() string { return "dlna-ssdp" }

func (s dlnaDiscoverySource) Discover(ctx context.Context) ([]PhysicalDevice, error) {
	discover := s.discover
	if discover == nil {
		if s.discoverCoverage == nil {
			discover = dlna.Discover
		}
	}
	var devices []dlna.Device
	var err error
	if discover != nil {
		devices, err = discover(ctx)
	} else {
		devices, _, err = s.discoverCoverage(ctx)
	}
	if err != nil {
		return nil, err
	}
	return dlnaPhysical(devices), nil
}

func (s dlnaDiscoverySource) DiscoverWithCoverage(ctx context.Context) ([]PhysicalDevice, bool, error) {
	var devices []dlna.Device
	var complete bool
	var err error
	if s.discoverCoverage != nil {
		devices, complete, err = s.discoverCoverage(ctx)
	} else if s.discover != nil {
		devices, err = s.discover(ctx)
		complete = false // legacy injected callbacks cannot prove nested coverage
	} else {
		devices, complete, err = dlna.DiscoverWithCompleteness(ctx)
	}
	if err != nil {
		return nil, false, err
	}
	return dlnaPhysical(devices), complete && ctx.Err() == nil, nil
}

func dlnaPhysical(devices []dlna.Device) []PhysicalDevice {
	out := make([]PhysicalDevice, 0, len(devices))
	for _, discovered := range devices {
		out = append(out, FromDLNA(discovered).Physical())
	}
	return out
}
