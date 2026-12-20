// Package save implements a private Go save and an explicit, read-only Odin importer.
package save

import (
	"errors"
	"fmt"
	"math"
)

var (
	ErrInvalid   = errors.New("invalid Cozy Farm snapshot")
	ErrVersion   = errors.New("unsupported Cozy Farm version")
	ErrProtected = errors.New("existing Go save cannot be replaced safely")
	ErrBusy      = errors.New("Go profile writer is busy")
)

const maxBytes = 128 * 1024

var itemNames = [...]string{"None", "Wheat_Seed", "Berry_Seed", "Melon_Seed", "Pumpkin_Seed", "Wheat", "Berry", "Melon", "Pumpkin", "Egg", "Milk", "Wool", "Duck_Egg", "Honey", "Fertilizer", "Bread", "Cheese", "Wool_Cake", "Snow_Turnip_Seed", "Sunflower_Seed", "Moon_Plum_Seed", "Snow_Turnip", "Sunflower", "Moon_Plum", "Berry_Tart", "Sunflower_Crunch", "Moon_Preserve"}

type Plot struct {
	Crop       int     `json:"crop"`
	Growth     float64 `json:"growth"`
	Fertilized bool    `json:"fertilized"`
}
type Animal struct {
	Kind     int     `json:"kind"`
	Feed     float64 `json:"feed"`
	Progress float64 `json:"progress"`
}
type Quest struct {
	Status    int `json:"status"`
	Item      int `json:"item"`
	Qty       int `json:"qty"`
	Reward    int `json:"reward"`
	OfferDay  int `json:"offer_day"`
	Deadline  int `json:"deadline"`
	ClosedDay int `json:"closed_day"`
}
type Snapshot struct {
	SourceVersion                                           int
	Day, Level, Coins, Slot, OrderClaimDay, MarketSupplyDay int
	Clock                                                   float64
	Player                                                  [2]float64
	Area                                                    int
	Inv, Stash                                              [27]int
	Plots                                                   [36]Plot
	Animals                                                 [20]Animal
	Quests                                                  [2][2]Quest
	FieldCells                                              [36]int
}

func between(x, l, h int) bool  { return x >= l && x <= h }
func real(x, l, h float64) bool { return !math.IsNaN(x) && x >= l && x <= h }
func bad(s string) error        { return fmt.Errorf("%w: %s", ErrInvalid, s) }
func (s Snapshot) Validate() error {
	if !between(s.Day, 1, 1_000_000) || !between(s.Level, 0, 4) || !between(s.Coins, 0, 1_000_000_000) || !between(s.Slot, 0, 8) || !between(s.OrderClaimDay, 0, s.Day) || !between(s.MarketSupplyDay, 0, s.Day) || !real(s.Clock, 0, 600) || !real(s.Player[0], 0, 1600) || !real(s.Player[1], 0, 1000) || !between(s.Area, 0, 1) {
		return bad("farm header")
	}
	for i, n := range s.Inv {
		if !between(n, 0, 999) || !between(s.Stash[i], 0, 999) {
			return bad("item capacity")
		}
	}
	if s.Inv[0] != 0 || s.Stash[0] != 0 {
		return bad("None inventory slot")
	}
	cap := [...]int{6, 12, 20, 28, 36}[s.Level]
	cols := [...]int{22, 23, 24, 25, 26, 27, 54, 55, 56}
	rows := [...]int{27, 28, 29, 40}
	// farm_plot_grid.odin: 37 columns by 16 rows; zero means preserve that slot's legacy coordinates.
	var used [37 * 16]bool
	for i, p := range s.Plots {
		if !between(p.Crop, 0, 7) || !real(p.Growth, 0, 1) || (p.Crop == 0 && (p.Growth != 0 || p.Fertilized)) || (i >= cap && p.Crop != 0) || (p.Crop >= 5 && s.Level < p.Crop-3) {
			return bad("plot")
		}
		id := s.FieldCells[i] - 1
		if s.FieldCells[i] == 0 {
			id = (rows[i/9]-26)*37 + cols[i%9] - 21
		}
		if id < 0 || id >= len(used) || used[id] {
			return bad("field layout")
		}
		used[id] = true
	}
	var counts [6]int
	times := [...]float64{0, 64, 76, 92, 108, 85}
	for _, a := range s.Animals {
		if !between(a.Kind, 0, 5) || !real(a.Progress, 0, 1) {
			return bad("animal")
		}
		if a.Kind == 0 {
			if a.Feed != 0 || a.Progress != 0 {
				return bad("empty animal slot")
			}
			continue
		}
		counts[a.Kind]++
		if s.Level < a.Kind-1 || !real(a.Feed, 0, times[a.Kind]) || counts[a.Kind] > min(2+s.Level, 5) {
			return bad("animal level, feed or count")
		}
	}
	for _, board := range s.Quests {
		for _, q := range board {
			if q.Status == 0 {
				if q != (Quest{}) {
					return bad("empty quest")
				}
				continue
			}
			if !between(q.OfferDay, 1, s.Day) || !between(q.Qty, 1, 10) || !(between(q.Item, 5, 13) || between(q.Item, 15, 17)) || !between(q.Reward, q.Qty, q.Qty*5000) {
				return bad("quest quote")
			}
			if q.Status == 1 {
				if q.ClosedDay != 0 || q.Deadline != 0 {
					return bad("offered quest")
				}
				continue
			}
			if q.Deadline != q.OfferDay+1 {
				return bad("quest deadline")
			}
			switch q.Status {
			case 2:
				if q.ClosedDay != 0 {
					return bad("active quest")
				}
			case 3:
				if !between(q.ClosedDay, q.OfferDay, min(q.Deadline, s.Day)) {
					return bad("completed quest")
				}
			case 4:
				if !between(q.ClosedDay, q.Deadline+1, s.Day) {
					return bad("expired quest")
				}
			default:
				return bad("quest status")
			}
		}
	}
	return nil
}
