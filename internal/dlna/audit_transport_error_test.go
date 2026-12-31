package dlna

import (
	"context"
	"encoding/xml"
	"github.com/leonisauro/castui/internal/streaming"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuditDLNATransportErrorIsNotNaturalFinish(t *testing.T) {
	transportState := "PLAYING"
	transportStatus := "OK"
	currentURI := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := strings.Trim(strings.Trim(r.Header.Get("SOAPACTION"), `"`), " ")
		action = action[strings.LastIndex(action, "#")+1:]
		switch action {
		case "GetProtocolInfo":
			writeSOAPResponse(w, action, `<Sink>http-get:*:video/mp4:*</Sink>`)
		case "SetAVTransportURI":
			var request testSOAPEnvelope
			body, _ := io.ReadAll(r.Body)
			if err := xml.Unmarshal(body, &request); err != nil {
				t.Errorf("decode SetAVTransportURI: %v", err)
			}
			currentURI = request.Body.Action.CurrentURI
			writeSOAPResponse(w, action, "")
		case "GetTransportInfo":
			writeSOAPResponse(w, action, `<CurrentTransportState>`+transportState+`</CurrentTransportState><CurrentTransportStatus>`+transportStatus+`</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>`)
		case "GetPositionInfo":
			writeSOAPResponse(w, action, `<TrackDuration>00:00:10.000</TrackDuration><RelTime>00:00:10.000</RelTime>`)
		case "GetMediaInfo":
			writeSOAPResponse(w, action, `<CurrentURI>`+xmlEscape(currentURI)+`</CurrentURI>`)
		default:
			writeSOAPResponse(w, action, "")
		}
	}))
	defer server.Close()
	s, err := NewSession(context.Background(), SessionConfig{
		AVTransportControlURL: server.URL + "/avtransport", ConnectionManagerControlURL: server.URL + "/connectionmanager",
		Client: server.Client(), PollInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Load(context.Background(), streaming.Media{URL: "http://127.0.0.1/owned.mp4", MIME: "video/mp4", Duration: 10 * time.Second, LoadGeneration: 73}); err != nil {
		t.Fatal(err)
	}
	state, err := s.Status(context.Background())
	if err != nil || state.PlayerState != "PLAYING" {
		t.Fatalf("playing sample=%+v err=%v", state, err)
	}
	transportState = "STOPPED"
	transportStatus = "ERROR_OCCURRED"
	state, err = s.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("transport ERROR_OCCURRED, normalized IdleReason=%s generation=%d", state.IdleReason, state.LoadGeneration)
	if state.IdleReason == "FINISHED" {
		t.Fatal("DLNA transport error mislabeled natural finish")
	}
}
