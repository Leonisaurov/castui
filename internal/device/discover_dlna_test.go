package device

import (
	"context"
	"testing"

	"github.com/leonisauro/castui/internal/dlna"
)

func TestDLNADiscoverySourcePreservesPlaybackDescriptors(t *testing.T) {
	source := dlnaDiscoverySource{discover: func(context.Context) ([]dlna.Device, error) {
		return []dlna.Device{{
			UDN:                          "uuid:renderer-001",
			Name:                         "Living Room",
			Manufacturer:                 "Example",
			Model:                        "Renderer X",
			Host:                         "192.0.2.10",
			Port:                         1400,
			Location:                     "http://192.0.2.10:1400/description.xml",
			AVTransportServiceType:       "urn:schemas-upnp-org:service:AVTransport:2",
			AVTransportControlURL:        "http://192.0.2.10:1400/avtransport",
			ConnectionManagerServiceType: "urn:schemas-upnp-org:service:ConnectionManager:3",
			ConnectionManagerControlURL:  "http://192.0.2.10:1400/connectionmanager",
		}}, nil
	}}
	devices, err := source.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if source.Name() != "dlna-ssdp" || len(devices) != 1 {
		t.Fatalf("source=%q devices=%d", source.Name(), len(devices))
	}
	physical := devices[0]
	if physical.ID == "" || physical.IdentityKind != IdentityPersistent {
		t.Fatalf("DLNA identity = %+v", physical)
	}
	if len(physical.StreamingEndpoints()) != 1 {
		t.Fatalf("streaming endpoints = %+v", physical.Capabilities)
	}
	endpoint := physical.StreamingEndpoints()[0]
	if endpoint.Protocol != dlna.Protocol || endpoint.Endpoint.Host != "192.0.2.10" || endpoint.Endpoint.Port != 1400 {
		t.Fatalf("endpoint = %+v", endpoint)
	}
	if endpoint.Verified {
		t.Fatal("SSDP/XML discovery alone must not mark the renderer verified")
	}
	if endpoint.Metadata["avtransport_control_url"] != "http://192.0.2.10:1400/avtransport" ||
		endpoint.Metadata["connection_manager_control_url"] != "http://192.0.2.10:1400/connectionmanager" {
		t.Fatalf("DLNA service descriptors lost: %+v", endpoint.Metadata)
	}
	if endpoint.Metadata[dlna.MetadataAVTransportServiceType] != "urn:schemas-upnp-org:service:AVTransport:2" ||
		endpoint.Metadata[dlna.MetadataConnectionManagerServiceType] != "urn:schemas-upnp-org:service:ConnectionManager:3" {
		t.Fatalf("DLNA service versions lost: %+v", endpoint.Metadata)
	}

	legacy := physicalToLegacy(physical, source.Name())
	if legacy.Kind != KindDLNA || legacy.Physical().ID != physical.ID || legacy.ProtocolLabel() != dlna.Protocol {
		t.Fatalf("legacy discovery projection lost DLNA: %+v", legacy)
	}
	legacyEndpoint := legacy.Physical().StreamingEndpoints()[0]
	if legacyEndpoint.Metadata["avtransport_control_url"] != endpoint.Metadata["avtransport_control_url"] {
		t.Fatalf("legacy projection lost control URL: %+v", legacyEndpoint.Metadata)
	}
}

func TestDefaultDiscoverySourcesIncludeDLNA(t *testing.T) {
	for _, source := range discoverySources() {
		if source.Name() == "dlna-ssdp" {
			return
		}
	}
	t.Fatal("default discovery sources do not include DLNA")
}
