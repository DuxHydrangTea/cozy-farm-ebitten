package protocol

import (
	"strings"
	"testing"
)

func TestIndoorTransitionStrictDecoder(t *testing.T) {
	for _, raw := range []string{`{}`, `{"expected_revision":null}`, `{"expected_revision":-1}`, `{"expected_revision":9223372036854775807}`, `{"expected_revision":1.2}`, `{"expected_revision":"1"}`, `{"expected_revision":0,"expected_revision":1}`, `{"expected_revision":0,"x":1}`, `{"expected_revision":0,"room_id":"fake"}`, `{"expected_revision":0} {}`, strings.Repeat(" ", MaxCommandBodyBytes+1)} {
		if _, err := DecodeIndoorTransition(strings.NewReader(raw)); err == nil {
			t.Fatal("accepted malformed/unsupported transition")
		}
	}
	for _, raw := range []string{`{"expected_revision":0}`, `{"expected_revision":9223372036854775806}`} {
		if _, err := DecodeIndoorTransition(strings.NewReader(raw)); err != nil {
			t.Fatal("valid transition rejected", err)
		}
	}
}
