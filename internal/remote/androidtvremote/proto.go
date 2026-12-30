// Package androidtvremote implements Android TV Remote Protocol v2
// (the protocol used by the Google TV app): mDNS discovery of
// _androidtvremote2._tcp, TLS pairing on port 6467, and a mutually
// authenticated TLS remote-control channel on port 6466 carrying
// varint-length-delimited protobuf messages.
//
// Evidence base:
//   - polo.proto (Google TV pairing protocol, google-tv-pairing-protocol)
//   - remotemessage.proto (androidtvremote2 / louis49 androidtv-remote)
//   - tronikos/androidtvremote2 pairing.py, remote.py, androidtv_remote.py
//
// This package implements only the message subset used by CastUI and keeps
// the wire encoding explicit (no protoc dependency). Unknown fields are
// skipped on decode; malformed frames fail closed.
package androidtvremote

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf16"
)

// ---- minimal protobuf wire codec ------------------------------------------

type protoBuf struct{ b []byte }

func (p *protoBuf) varint(v uint64) {
	var tmp [10]byte
	n := binary.PutUvarint(tmp[:], v)
	p.b = append(p.b, tmp[:n]...)
}

func (p *protoBuf) tag(field int, wire int) {
	p.varint(uint64(field)<<3 | uint64(wire))
}

func (p *protoBuf) uint32Field(field int, v uint32) {
	p.tag(field, 0)
	p.varint(uint64(v))
}

func (p *protoBuf) boolField(field int, v bool) {
	if v {
		p.uint32Field(field, 1)
	}
}

func (p *protoBuf) bytesField(field int, v []byte) {
	p.tag(field, 2)
	p.varint(uint64(len(v)))
	p.b = append(p.b, v...)
}

func (p *protoBuf) stringField(field int, v string) {
	p.bytesField(field, []byte(v))
}

func (p *protoBuf) messageField(field int, msg protoBuf) {
	p.bytesField(field, msg.b)
}

type protoField struct {
	num  int
	wire int
	u    uint64
	data []byte
}

type protoReader struct {
	b []byte
}

var errTruncated = errors.New("androidtvremote: truncated protobuf")

func (r *protoReader) next() (protoField, bool, error) {
	if len(r.b) == 0 {
		return protoField{}, false, nil
	}
	tag, n := binary.Uvarint(r.b)
	if n <= 0 {
		return protoField{}, false, errTruncated
	}
	r.b = r.b[n:]
	f := protoField{num: int(tag >> 3), wire: int(tag & 7)}
	switch f.wire {
	case 0:
		v, m := binary.Uvarint(r.b)
		if m <= 0 {
			return protoField{}, false, errTruncated
		}
		r.b = r.b[m:]
		f.u = v
	case 1:
		if len(r.b) < 8 {
			return protoField{}, false, errTruncated
		}
		r.b = r.b[8:]
	case 2:
		l, m := binary.Uvarint(r.b)
		if m <= 0 {
			return protoField{}, false, errTruncated
		}
		r.b = r.b[m:]
		if l > uint64(len(r.b)) {
			return protoField{}, false, errTruncated
		}
		f.data = r.b[:int(l)]
		r.b = r.b[int(l):]
	case 5:
		if len(r.b) < 4 {
			return protoField{}, false, errTruncated
		}
		r.b = r.b[4:]
	default:
		return protoField{}, false, fmt.Errorf("androidtvremote: unsupported wire type %d", f.wire)
	}
	return f, true, nil
}

// ---- Polo pairing messages (proto2, polo.proto) ---------------------------

const (
	poloStatusOK    = 200
	poloStatusError = 400
)

type poloOptionsEncoding struct {
	typ          uint32
	symbolLength uint32
}

type poloMessage struct {
	protocolVersion uint32
	status          uint32

	hasPairingRequest   bool
	pairingRequest      poloPairingRequest
	hasPairingRequestAk bool
	pairingRequestAck   poloPairingRequestAck

	hasOptions        bool
	options           poloOptions
	hasConfiguration  bool
	configuration     poloConfiguration
	hasConfigurationA bool
	hasSecret         bool
	secret            []byte
	hasSecretAck      bool
	secretAck         []byte
}

type poloPairingRequest struct {
	serviceName string
	clientName  string
}

type poloPairingRequestAck struct {
	serverName string
}

type poloOptions struct {
	inputEncodings []poloOptionsEncoding
	preferredRole  uint32
	hasRole        bool
}

type poloConfiguration struct {
	encoding   poloOptionsEncoding
	clientRole uint32
}

func encodePoloEncoding(enc poloOptionsEncoding) protoBuf {
	var p protoBuf
	p.uint32Field(1, enc.typ)
	p.uint32Field(2, enc.symbolLength)
	return p
}

func decodePoloEncoding(b []byte) (poloOptionsEncoding, error) {
	var enc poloOptionsEncoding
	r := protoReader{b: b}
	for {
		f, ok, err := r.next()
		if err != nil {
			return enc, err
		}
		if !ok {
			return enc, nil
		}
		switch {
		case f.num == 1 && f.wire == 0:
			enc.typ = uint32(f.u)
		case f.num == 2 && f.wire == 0:
			enc.symbolLength = uint32(f.u)
		}
	}
}

func (m poloMessage) encode() []byte {
	var p protoBuf
	if m.protocolVersion == 0 {
		p.uint32Field(1, 2)
	} else {
		p.uint32Field(1, m.protocolVersion)
	}
	status := m.status
	if status == 0 {
		status = poloStatusOK
	}
	p.uint32Field(2, status)
	if m.hasPairingRequest {
		var q protoBuf
		q.stringField(1, m.pairingRequest.serviceName)
		if m.pairingRequest.clientName != "" {
			q.stringField(2, m.pairingRequest.clientName)
		}
		p.messageField(10, q)
	}
	if m.hasPairingRequestAk {
		var q protoBuf
		if m.pairingRequestAck.serverName != "" {
			q.stringField(1, m.pairingRequestAck.serverName)
		}
		p.messageField(11, q)
	}
	if m.hasOptions {
		var q protoBuf
		for _, enc := range m.options.inputEncodings {
			q.messageField(1, encodePoloEncoding(enc))
		}
		if m.options.hasRole {
			q.uint32Field(3, m.options.preferredRole)
		}
		p.messageField(20, q)
	}
	if m.hasConfiguration {
		var q protoBuf
		q.messageField(1, encodePoloEncoding(m.configuration.encoding))
		q.uint32Field(2, m.configuration.clientRole)
		p.messageField(30, q)
	}
	if m.hasConfigurationA {
		p.messageField(31, protoBuf{})
	}
	if m.hasSecret {
		var q protoBuf
		q.bytesField(1, m.secret)
		p.messageField(40, q)
	}
	if m.hasSecretAck {
		var q protoBuf
		q.bytesField(1, m.secretAck)
		p.messageField(41, q)
	}
	return p.b
}

func decodePolo(b []byte) (poloMessage, error) {
	var m poloMessage
	r := protoReader{b: b}
	for {
		f, ok, err := r.next()
		if err != nil {
			return m, err
		}
		if !ok {
			return m, nil
		}
		switch f.num {
		case 1:
			if f.wire == 0 {
				m.protocolVersion = uint32(f.u)
			}
		case 2:
			if f.wire == 0 {
				m.status = uint32(f.u)
			}
		case 10:
			if f.wire == 2 {
				m.hasPairingRequest = true
				rr := protoReader{b: f.data}
				for {
					g, ok2, err2 := rr.next()
					if err2 != nil {
						return m, err2
					}
					if !ok2 {
						break
					}
					switch {
					case g.num == 1 && g.wire == 2:
						m.pairingRequest.serviceName = string(g.data)
					case g.num == 2 && g.wire == 2:
						m.pairingRequest.clientName = string(g.data)
					}
				}
			}
		case 11:
			if f.wire == 2 {
				m.hasPairingRequestAk = true
				rr := protoReader{b: f.data}
				for {
					g, ok2, err2 := rr.next()
					if err2 != nil {
						return m, err2
					}
					if !ok2 {
						break
					}
					if g.num == 1 && g.wire == 2 {
						m.pairingRequestAck.serverName = string(g.data)
					}
				}
			}
		case 20:
			if f.wire == 2 {
				m.hasOptions = true
				rr := protoReader{b: f.data}
				for {
					g, ok2, err2 := rr.next()
					if err2 != nil {
						return m, err2
					}
					if !ok2 {
						break
					}
					if g.num == 1 && g.wire == 2 {
						enc, e := decodePoloEncoding(g.data)
						if e != nil {
							return m, e
						}
						m.options.inputEncodings = append(m.options.inputEncodings, enc)
					} else if g.num == 3 && g.wire == 0 {
						m.options.hasRole = true
						m.options.preferredRole = uint32(g.u)
					}
				}
			}
		case 30:
			if f.wire == 2 {
				m.hasConfiguration = true
				rr := protoReader{b: f.data}
				for {
					g, ok2, err2 := rr.next()
					if err2 != nil {
						return m, err2
					}
					if !ok2 {
						break
					}
					if g.num == 1 && g.wire == 2 {
						enc, e := decodePoloEncoding(g.data)
						if e != nil {
							return m, e
						}
						m.configuration.encoding = enc
					} else if g.num == 2 && g.wire == 0 {
						m.configuration.clientRole = uint32(g.u)
					}
				}
			}
		case 31:
			m.hasConfigurationA = true
		case 40:
			if f.wire == 2 {
				m.hasSecret = true
				rr := protoReader{b: f.data}
				for {
					g, ok2, err2 := rr.next()
					if err2 != nil {
						return m, err2
					}
					if !ok2 {
						break
					}
					if g.num == 1 && g.wire == 2 {
						m.secret = append([]byte(nil), g.data...)
					}
				}
			}
		case 41:
			if f.wire == 2 {
				m.hasSecretAck = true
				rr := protoReader{b: f.data}
				for {
					g, ok2, err2 := rr.next()
					if err2 != nil {
						return m, err2
					}
					if !ok2 {
						break
					}
					if g.num == 1 && g.wire == 2 {
						m.secretAck = append([]byte(nil), g.data...)
					}
				}
			}
		}
	}
}

// ---- Remote control messages (proto3, remotemessage.proto) ----------------

// Feature bits from remotemessage.proto / androidtvremote2 remote.py.
const (
	featurePing    = 1 << 0
	featureKey     = 1 << 1
	featureIME     = 1 << 2
	featureVoice   = 1 << 3
	featurePower   = 1 << 5
	featureVolume  = 1 << 6
	featureAppLink = 1 << 9

	clientFeaturesDefault = featurePing | featureKey | featureIME | featurePower | featureVolume | featureAppLink
)

const (
	directionUnknown   = 0
	directionStartLong = 1
	directionEndLong   = 2
	directionShort     = 3
)

type remoteDeviceInfo struct {
	model      string
	vendor     string
	zero1      uint32
	zero2      string
	packageNam string
	appVersion string
}

type remoteMessage struct {
	hasConfigure  bool
	configure     remoteConfigure
	hasSetActive  bool
	setActive     int32
	hasError      bool
	errorValue    bool
	hasPingReq    bool
	pingReq       remotePingRequest
	hasPingResp   bool
	pingResp      int32
	hasKeyInject  bool
	keyCode       int32
	direction     int32
	hasImeKey     bool
	imeAppCounter int32
	imeAppPackage string
	imeFieldCtr   int32
	hasImeShow    bool
	imeShowField  int32
	hasImeBatch   bool
	imeBatchCtr   int32
	imeFieldBatch int32
	imeBatchText  string
	hasStart      bool
	started       bool
	hasVolume     bool
	volumeMax     uint32
	volumeLevel   uint32
	volumeMuted   bool
	hasAppLaunch  bool
	appLink       string
}

type remoteConfigure struct {
	code1      int32
	deviceInfo remoteDeviceInfo
}

type remotePingRequest struct {
	val1 int32
	val2 int32
}

func encodeRemoteConfigure(code1 int32) []byte {
	var info protoBuf
	info.uint32Field(3, 1)
	info.stringField(4, "1")
	info.stringField(5, "atvremote")
	info.stringField(6, "1.0.0")
	var p protoBuf
	p.uint32Field(1, uint32(code1))
	p.messageField(2, info)
	var m protoBuf
	m.messageField(1, p)
	return m.b
}

func encodeRemoteSetActive(active int32) []byte {
	var p protoBuf
	p.uint32Field(1, uint32(active))
	var m protoBuf
	m.messageField(2, p)
	return m.b
}

func encodePingResponse(val1 int32) []byte {
	var q protoBuf
	q.uint32Field(1, uint32(val1))
	var m protoBuf
	m.messageField(9, q)
	return m.b
}

func encodeKeyInject(keyCode int32, direction int32) []byte {
	var q protoBuf
	q.uint32Field(1, uint32(keyCode))
	q.uint32Field(2, uint32(direction))
	var m protoBuf
	m.messageField(10, q)
	return m.b
}

// utf16Len is the length of s in UTF-16 code units (RemoteImeObject offsets).
func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

func encodeBatchEdit(imeCounter, fieldCounter int32, text string) []byte {
	var status protoBuf
	// RemoteImeObject start/end offsets are UTF-16 code-unit offsets, not
	// byte lengths: "café" is 4 units, an astral rune is 2. Using len(text)
	// misplaces the selection end for any non-ASCII input.
	n := utf16Len(text)
	status.uint32Field(1, uint32(n))
	status.uint32Field(2, uint32(n))
	status.stringField(3, text)
	var editInfo protoBuf
	editInfo.uint32Field(1, 1)
	editInfo.messageField(2, status)
	var batch protoBuf
	batch.uint32Field(1, uint32(imeCounter))
	batch.uint32Field(2, uint32(fieldCounter))
	batch.messageField(3, editInfo)
	var m protoBuf
	m.messageField(21, batch)
	return m.b
}

func encodeAppLaunch(appLink string) []byte {
	var q protoBuf
	q.stringField(1, appLink)
	var m protoBuf
	m.messageField(90, q)
	return m.b
}

func decodeRemoteMessage(b []byte) (remoteMessage, error) {
	var m remoteMessage
	r := protoReader{b: b}
	for {
		f, ok, err := r.next()
		if err != nil {
			return m, err
		}
		if !ok {
			return m, nil
		}
		switch f.num {
		case 1: // RemoteConfigure
			if f.wire != 2 {
				continue
			}
			m.hasConfigure = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				switch {
				case g.num == 1 && g.wire == 0:
					m.configure.code1 = int32(g.u)
				case g.num == 2 && g.wire == 2:
					m.configure.deviceInfo = decodeDeviceInfo(g.data)
				}
			}
		case 2: // RemoteSetActive
			if f.wire != 2 {
				continue
			}
			m.hasSetActive = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				if g.num == 1 && g.wire == 0 {
					m.setActive = int32(g.u)
				}
			}
		case 3: // RemoteError
			if f.wire != 2 {
				continue
			}
			m.hasError = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				if g.num == 1 && g.wire == 0 {
					m.errorValue = g.u != 0
				}
			}
		case 10: // RemoteKeyInject
			if f.wire != 2 {
				continue
			}
			m.hasKeyInject = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				switch {
				case g.num == 1 && g.wire == 0:
					m.keyCode = int32(g.u)
				case g.num == 2 && g.wire == 0:
					m.direction = int32(g.u)
				}
			}
		case 8: // RemotePingRequest
			if f.wire != 2 {
				continue
			}
			m.hasPingReq = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				switch {
				case g.num == 1 && g.wire == 0:
					m.pingReq.val1 = int32(g.u)
				case g.num == 2 && g.wire == 0:
					m.pingReq.val2 = int32(g.u)
				}
			}
		case 9: // RemotePingResponse
			if f.wire != 2 {
				continue
			}
			m.hasPingResp = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				if g.num == 1 && g.wire == 0 {
					m.pingResp = int32(g.u)
				}
			}
		case 20: // RemoteImeKeyInject
			if f.wire != 2 {
				continue
			}
			m.hasImeKey = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				switch {
				case g.num == 1 && g.wire == 2:
					appCounter, appPkg := decodeImeAppInfo(g.data)
					m.imeAppCounter, m.imeAppPackage = appCounter, appPkg
				case g.num == 2 && g.wire == 2:
					m.imeFieldCtr = decodeTextFieldCounter(g.data)
				}
			}
		case 21: // RemoteImeBatchEdit
			if f.wire != 2 {
				continue
			}
			m.hasImeBatch = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				switch {
				case g.num == 1 && g.wire == 0:
					m.imeBatchCtr = int32(g.u)
				case g.num == 2 && g.wire == 0:
					m.imeFieldBatch = int32(g.u)
				case g.num == 3 && g.wire == 2:
					m.imeBatchText = decodeImeEditText(g.data)
				}
			}
		case 22: // RemoteImeShowRequest
			if f.wire != 2 {
				continue
			}
			m.hasImeShow = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				if g.num == 2 && g.wire == 2 {
					m.imeShowField = decodeTextFieldCounter(g.data)
				}
			}
		case 40: // RemoteStart
			if f.wire != 2 {
				continue
			}
			m.hasStart = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				if g.num == 1 && g.wire == 0 {
					m.started = g.u != 0
				}
			}
		case 50: // RemoteSetVolumeLevel
			if f.wire != 2 {
				continue
			}
			m.hasVolume = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				switch {
				case g.num == 6 && g.wire == 0:
					m.volumeMax = uint32(g.u)
				case g.num == 7 && g.wire == 0:
					m.volumeLevel = uint32(g.u)
				case g.num == 8 && g.wire == 0:
					m.volumeMuted = g.u != 0
				}
			}
		case 90: // RemoteAppLinkLaunchRequest
			if f.wire != 2 {
				continue
			}
			m.hasAppLaunch = true
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil {
					return m, err2
				}
				if !ok2 {
					break
				}
				if g.num == 1 && g.wire == 2 {
					m.appLink = string(g.data)
				}
			}
		}
	}
}

// decodeImeEditText extracts the replacement text from RemoteEditInfo
// (field 1 insert, field 2 RemoteImeObject with field 3 value).
func decodeImeEditText(b []byte) string {
	var out string
	r := protoReader{b: b}
	for {
		f, ok, err := r.next()
		if err != nil || !ok {
			return out
		}
		if f.num == 2 && f.wire == 2 {
			rr := protoReader{b: f.data}
			for {
				g, ok2, err2 := rr.next()
				if err2 != nil || !ok2 {
					break
				}
				if g.num == 3 && g.wire == 2 {
					out = string(g.data)
				}
			}
		}
	}
}

func decodeDeviceInfo(b []byte) remoteDeviceInfo {
	var info remoteDeviceInfo
	r := protoReader{b: b}
	for {
		f, ok, err := r.next()
		if err != nil || !ok {
			return info
		}
		if f.wire == 2 {
			switch f.num {
			case 1:
				info.model = string(f.data)
			case 2:
				info.vendor = string(f.data)
			}
		}
	}
}

func decodeImeAppInfo(b []byte) (int32, string) {
	var counter int32
	var pkg string
	r := protoReader{b: b}
	for {
		f, ok, err := r.next()
		if err != nil || !ok {
			return counter, pkg
		}
		if f.wire == 0 && f.num == 1 {
			counter = int32(f.u)
		} else if f.wire == 2 && f.num == 12 {
			pkg = string(f.data)
		}
	}
}

func decodeTextFieldCounter(b []byte) int32 {
	var counter int32
	r := protoReader{b: b}
	for {
		f, ok, err := r.next()
		if err != nil || !ok {
			return counter
		}
		if f.wire == 0 && f.num == 1 {
			counter = int32(f.u)
		}
	}
}

// ---- length-delimited framing (varint length prefix) ----------------------

const maxFrameSize = 1 << 20

func writeFrame(w io.Writer, payload []byte) error {
	var hdr [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(hdr[:], uint64(len(payload)))
	frame := make([]byte, n+len(payload))
	copy(frame, hdr[:n])
	copy(frame[n:], payload)
	_, err := w.Write(frame)
	return err
}

func readFrame(r io.ByteReader, br io.Reader) ([]byte, error) {
	length, err := binary.ReadUvarint(r)
	if err != nil {
		return nil, err
	}
	if length == 0 || length > maxFrameSize {
		return nil, fmt.Errorf("androidtvremote: invalid frame length %d", length)
	}
	buf := make([]byte, int(length))
	if _, err := io.ReadFull(br, buf); err != nil {
		return nil, err
	}
	return buf, nil
}
