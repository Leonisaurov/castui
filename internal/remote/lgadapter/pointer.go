package lgadapter

import (
	"context"
	"errors"
)

// Pointer control is deliberately isolated from the SSAP request session.
//
// LG webOS navigation/pointer input does not use the ordinary SSAP
// request/response socket: it uses a separate pointer/networkinput WebSocket
// whose URI, handshake and permission grant (CONTROL_MOUSE_AND_KEYBOARD) vary
// by webOS version, and whose connect/button frames are community-documented
// rather than specified in the project evidence base. Shipping a guessed
// transport would violate the "no fabricated protocol details" rule, so the
// adapter exposes no pointer capability yet: Caps omits Navigation/TextInput
// and Send returns ErrUnsupported for pointer commands.
//
// This interface is the seam a future verified pointer transport implements
// (keyed by the same device/pairing session). It is intentionally not wired
// to any Session or advertised in remote.Caps.

// ErrPointerUnavailable is returned by a placeholder PointerControl whose
// transport is not implemented or whose access was not granted.
var ErrPointerUnavailable = errors.New("lg-ssap: control de puntero no disponible (socket networkinput no implementado/verificado)")

// PointerAction is one pointer/navigation event.
type PointerAction string

const (
	PointerMove       PointerAction = "move"
	PointerClick      PointerAction = "click"
	PointerScroll     PointerAction = "scroll"
	PointerButtonDown PointerAction = "button_down"
	PointerButtonUp   PointerAction = "button_up"
)

// PointerControl is the separate transport contract for pointer/navigation
// input. Implementations own their own connection and lifecycle; the SSAP
// session never opens or depends on it.
type PointerControl interface {
	Connect(ctx context.Context) error
	Move(ctx context.Context, dx, dy int) error
	Click(ctx context.Context) error
	Button(ctx context.Context, action PointerAction, name string) error
	Close() error
}

// UnimplementedPointer is the explicit placeholder: every operation fails
// with ErrPointerUnavailable rather than fabricating a pointer transport.
type UnimplementedPointer struct{}

func (UnimplementedPointer) Connect(context.Context) error { return ErrPointerUnavailable }
func (UnimplementedPointer) Move(context.Context, int, int) error {
	return ErrPointerUnavailable
}
func (UnimplementedPointer) Click(context.Context) error { return ErrPointerUnavailable }
func (UnimplementedPointer) Button(context.Context, PointerAction, string) error {
	return ErrPointerUnavailable
}
func (UnimplementedPointer) Close() error { return nil }

var _ PointerControl = UnimplementedPointer{}
