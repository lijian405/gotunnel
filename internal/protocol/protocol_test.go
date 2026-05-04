package protocol

import (
	"bytes"
	"testing"
)

func TestWriteReadRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	payload := []byte(`{"token":"x","client_id":"c","tunnels":[]}`)
	if err := WriteFrame(&buf, MsgRegister, payload); err != nil {
		t.Fatal(err)
	}
	mt, got, err := ReadFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if mt != MsgRegister {
		t.Fatalf("type %02x", mt)
	}
	if string(got) != string(payload) {
		t.Fatalf("payload %s", got)
	}
}

func TestPingEmptyPayload(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteFrame(&buf, MsgPing, nil); err != nil {
		t.Fatal(err)
	}
	mt, got, err := ReadFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if mt != MsgPing || len(got) != 0 {
		t.Fatalf("got type=%02x len=%d", mt, len(got))
	}
}
