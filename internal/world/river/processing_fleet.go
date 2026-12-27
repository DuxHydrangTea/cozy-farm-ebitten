package river

import "slices"

// ProcessingFleetTotals counts placed machines, not purchased building stock.
// Ready jobs still occupy the owning machine's queue until collected.
type ProcessingFleetTotals struct {
	Placed, Working, Waiting, Ready, Free int
}

// ProcessingStationView describes precisely one placed timed station. An empty
// StationID means no job has been committed here yet; the Foot is still a
// useful display location, never a transaction authorization by itself.
type ProcessingStationView struct {
	Kind                          Kind
	Foot                          Cell
	StationID                     string
	Working, Waiting, Ready, Free int
}

type ProcessingFleetView struct {
	Mill, Windmill ProcessingFleetTotals
	Stations       []ProcessingStationView
}

// ProcessingFleet is a detached, read-only projection of all placed timed
// processing stations. It does not allocate station IDs, start jobs, touch
// stock or interfere with the legacy hourly, instant or town-kitchen lanes.
func (s *State) ProcessingFleet() ProcessingFleetView {
	var fleet ProcessingFleetView
	if s == nil {
		return fleet
	}
	for _, o := range s.Objects {
		if !o.timedProcessingStation() {
			continue
		}
		view := ProcessingStationView{Kind: o.Kind, Foot: o.Foot, Free: ProcessingQueueCapacity}
		if q := o.Processing; q != nil {
			view.StationID = q.StationID
			view.Free = max(0, ProcessingQueueCapacity-len(q.Jobs))
			for _, job := range q.Jobs {
				switch job.Phase(s.Minutes) {
				case ProcessingWorking:
					view.Working++
				case ProcessingWaiting:
					view.Waiting++
				case ProcessingReady:
					view.Ready++
				}
			}
		}
		totals := &fleet.Mill
		if o.Kind == Windmill {
			totals = &fleet.Windmill
		}
		totals.Placed++
		totals.Working += view.Working
		totals.Waiting += view.Waiting
		totals.Ready += view.Ready
		totals.Free += view.Free
		fleet.Stations = append(fleet.Stations, view)
	}
	// Object indices change on reclaim; order the display by kind and map
	// location instead. No callers retain an index-derived identity.
	slices.SortFunc(fleet.Stations, func(a, b ProcessingStationView) int {
		if a.Kind != b.Kind {
			return int(a.Kind) - int(b.Kind)
		}
		if a.Foot.Row != b.Foot.Row {
			return a.Foot.Row - b.Foot.Row
		}
		return a.Foot.Col - b.Foot.Col
	})
	return fleet
}
