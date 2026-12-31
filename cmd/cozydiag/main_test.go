package main

import (
	"testing"
	"time"

	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
)

func TestDevReader(t *testing.T) {
	r := d.Report{At: time.Now(), Schema: d.Schema, Reason: "manual", Events: []d.Event{{Sequence: 7}, {Sequence: 8}}}
	v, err := selectReport(r, "timeline", 7)
	if err != nil || len(v.([]d.Event)) != 1 {
		t.Fatal(v, err)
	}
	if _, err := selectReport(r, "exec", 0); err == nil {
		t.Fatal("command")
	}
}
