package main

import (
	"bytes"
	"testing"
)

func TestPracticeRejectsEveryNonLanguageOptionWithoutOpeningGraphics(t *testing.T) {
	for _, args := range [][]string{{"--practice", "--play"}, {"--practice", "--demo"}, {"--practice", "--recovery"}, {"--practice", "--assets=."}, {"--practice", "--data-root=."}, {"--practice", "--smoke"}, {"--practice", "--capture=x.png"}, {"--practice", "--self-test"}, {"--practice", "--import-save=cozy.json"}, {"--practice", "--lang=other"}, {"--practice", "--version"}} {
		var out bytes.Buffer
		if e := run(args, &out, &out); e == nil {
			t.Fatalf("ambiguous practice startup accepted %v", args)
		}
	}
}
