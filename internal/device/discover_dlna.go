package device

import (
	"context"

	"github.com/leonisauro/castui/internal/dlna"
)

type dlnaDiscoverySource struct {
	discover func(context.Context) ([]dlna.Device, error)
}

func (s dlnaDiscoverySource) Name() string { return "dlna-ssdp" }

func (s dlnaDiscoverySource) Discover(ctx context.Context) ([]PhysicalDevice, error) {
	discover := s.discover
	if discover == nil {
		discover = dlna.Discover
	}
	devices, err := discover(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PhysicalDevice, 0, len(devices))
	for _, discovered := range devices {
		out = append(out, FromDLNA(discovered).Physical())
	}
	return out, nil
}
