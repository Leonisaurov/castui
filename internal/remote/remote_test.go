package remote

import "testing"

func TestLegacyCoarseTransportCapsDoNotInventInstantReplay(t *testing.T) {
	caps := Caps{Transport: true}
	if caps.Supported(CmdReplay) {
		t.Fatal("legacy coarse transport capability must not claim device-specific Instant Replay")
	}
	if !caps.Supported(CmdFastForward) {
		t.Fatal("legacy transport capability lost fast-forward support")
	}
}
