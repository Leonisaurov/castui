package cast

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestMessageRoundtrip(t *testing.T) {
	cases := []message{
		{
			protocolVersion: castV2_1_0,
			sourceID:        senderID,
			destinationID:   receiverID,
			namespace:       nsConnection,
			payloadType:     payloadTypeString,
			payloadUTF8:     `{"type":"CONNECT"}`,
		},
		{
			protocolVersion: castV2_1_0,
			sourceID:        "a",
			destinationID:   "b",
			namespace:       nsMedia,
			payloadType:     payloadTypeBinary,
			payloadBinary:   []byte{0, 1, 2, 255},
		},
		{ // empty payload/strings are legal
			protocolVersion: castV2_1_0,
			payloadType:     payloadTypeString,
		},
	}
	for i, in := range cases {
		var buf bytes.Buffer
		if err := writeFrame(&buf, &in); err != nil {
			t.Fatalf("case %d: writeFrame: %v", i, err)
		}
		out, err := readFrame(&buf)
		if err != nil {
			t.Fatalf("case %d: readFrame: %v", i, err)
		}
		if out.protocolVersion != in.protocolVersion ||
			out.sourceID != in.sourceID ||
			out.destinationID != in.destinationID ||
			out.namespace != in.namespace ||
			out.payloadType != in.payloadType ||
			out.payloadUTF8 != in.payloadUTF8 ||
			!bytes.Equal(out.payloadBinary, in.payloadBinary) {
			t.Fatalf("case %d: roundtrip mismatch: got %+v want %+v", i, out, in)
		}
	}
}

func TestMessageUnmarshalSkipsUnknownFields(t *testing.T) {
	in := &message{
		protocolVersion: castV2_1_0,
		sourceID:        "s",
		destinationID:   "d",
		namespace:       nsReceiver,
		payloadType:     payloadTypeString,
		payloadUTF8:     "hola",
	}
	b := in.marshal()
	b = appendVarintField(b, 9, 42)             // unknown varint
	b = appendStringField(b, 10, "unknown")     // unknown length-delimited
	b = append(b, 0x0d, 1, 2, 3, 4)             // field 1, wire type 5 (fixed32)
	b = append(b, 0x11, 1, 2, 3, 4, 5, 6, 7, 8) // field 2, wire type 1 (fixed64)

	var out message
	if err := out.unmarshal(b); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if out.sourceID != "s" || out.destinationID != "d" || out.payloadUTF8 != "hola" {
		t.Fatalf("known fields lost: %+v", out)
	}
}

func TestMessageUnmarshalErrors(t *testing.T) {
	cases := [][]byte{
		{0x0a, 0x05, 'a'}, // length 5 but only one byte
		{0x08},            // varint field with no value
		{0x0f},            // wire type 7 is invalid
		{0x09, 1, 2, 3},   // fixed64 truncated
		{0x0d, 1, 2},      // fixed32 truncated
		{0x80},            // truncated key varint
	}
	for i, b := range cases {
		var m message
		if err := m.unmarshal(b); err == nil {
			t.Fatalf("case %d: expected an error for % x", i, b)
		}
	}
}

func TestReadFrameRejectsOversized(t *testing.T) {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], maxMessageSize+1)
	_, err := readFrame(bytes.NewReader(hdr[:]))
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("want an 'exceeds' error, got %v", err)
	}
}

func TestReadFrameTruncated(t *testing.T) {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], 10)
	_, err := readFrame(bytes.NewReader(append(hdr[:], 'a', 'b')))
	if err == nil {
		t.Fatal("want an error for a truncated frame")
	}
}

func TestWriteFrameLengthPrefix(t *testing.T) {
	m := &message{payloadType: payloadTypeString, payloadUTF8: "abc"}
	var buf bytes.Buffer
	if err := writeFrame(&buf, m); err != nil {
		t.Fatal(err)
	}
	body := m.marshal()
	if got := binary.BigEndian.Uint32(buf.Bytes()[:4]); int(got) != len(body) {
		t.Fatalf("prefix = %d, want %d", got, len(body))
	}
	if !bytes.Equal(buf.Bytes()[4:], body) {
		t.Fatal("body does not match marshal()")
	}
}
