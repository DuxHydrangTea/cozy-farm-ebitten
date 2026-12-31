// Command cozydiag validates and selects typed fields from an offline DevTools report.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
)

func selectReport(r d.Report, section string, after uint64) (any, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	switch section {
	case "all":
		return r, nil
	case "player":
		return r.Player, nil
	case "world":
		return r.World, nil
	case "network":
		return r.Net, nil
	case "performance":
		return r.Perf, nil
	case "logs":
		return r.Recent, nil
	case "timeline":
		events := r.Events
		for len(events) > 0 && events[0].Sequence <= after {
			events = events[1:]
		}
		return events, nil
	}
	return nil, errors.New("unknown section")
}

func main() {
	section := flag.String("section", "all", "all, player, world, network, performance, timeline or logs")
	after := flag.Uint64("after", 0, "timeline sequence already read in this session")
	module := flag.String("module", "", "filter logs by event prefix, e.g. network")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: cozydiag [-section timeline -after 0] report.json")
		os.Exit(2)
	}
	b, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot read report")
		os.Exit(1)
	}
	var r d.Report
	if json.Unmarshal(b, &r) != nil {
		fmt.Fprintln(os.Stderr, "invalid JSON")
		os.Exit(1)
	}
	if *module != "" {
		if *section != "logs" {
			fmt.Fprintln(os.Stderr, "-module requires -section logs")
			os.Exit(2)
		}
		keep := r.Recent[:0]
		for _, entry := range r.Recent {
			if strings.HasPrefix(entry.Event, *module+".") {
				keep = append(keep, entry)
			}
		}
		r.Recent = keep
	}
	v, err := selectReport(r, *section, *after)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err = json.NewEncoder(os.Stdout).Encode(v); err != nil {
		os.Exit(1)
	}
}
