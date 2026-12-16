package window

import (
	"strings"
	"testing"
)

func TestMessages(t *testing.T) {
	var b strings.Builder
	_ = Message{Event: EventReady, CEF: "156.0.35", Chromium: "156.0.8078.149", Sandbox: "namespace"}.Write(&b)
	if b.String() != `{"event":"ready","cef":"156.0.35","chromium":"156.0.8078.149","sandbox":"namespace"}`+"\n" {
		t.Fatalf("%q", b.String())
	}
	m, err := ParseMessage([]byte(strings.TrimSpace(b.String())))
	if err != nil || m.Sandbox != "namespace" {
		t.Errorf("%+v %v", m, err)
	}
	for _, bad := range []string{`{"event":"opened"}`, `{"event":"failed"}`, `not json`, `{"event":"unavailable","reason":""}`} {
		if _, err := ParseMessage([]byte(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if m, err := ParseMessage([]byte(`{"event":"closed","extra":1}`)); err != nil || m.Event != EventClosed {
		t.Errorf("closed: %+v %v", m, err)
	}
}
