package desktop

import (
	"errors"
	"math"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/save"
)

func TestFarmProfileR25ReadOnlySummary(t *testing.T) {
	s := farm.New()
	p := summarizeProfile(s)
	if p.day != 1 || p.season != 0 || p.seasonDay != 1 || p.level != 0 || p.planted != 0 || p.ripe != 0 || p.free != 6 || p.capacity != 6 || p.locked != 30 ||
		p.animalCapacity != 2 || p.animalOpen != 2 || p.species[farm.Chicken].open != 2 || p.species[farm.Duck].capacity != 0 || p.species[farm.Duck].unlock != 1 {
		t.Fatalf("R25 starter: %+v", p)
	}
	s.Day, s.Level = 9, 2
	s.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	s.Plots[1] = farm.Plot{Crop: farm.CropBerry, Growth: .5}
	s.Animals[0] = farm.Animal{Kind: farm.Chicken, Progress: 1}
	s.Animals[1] = farm.Animal{Kind: farm.Duck}
	s.Animals[2] = farm.Animal{Kind: farm.Cow, Progress: .3, Feed: 60}
	s.Inv[farm.WheatSeed], s.Inv[farm.Berry], s.Inv[farm.Egg] = 0, farm.InventoryLimit, 12
	original := s
	p = summarizeProfile(s)
	if s != original || p.day != 9 || p.season != 1 || p.seasonDay != 2 || p.level != 2 || p.planted != 2 || p.ripe != 1 || p.free != 18 || p.capacity != 20 || p.locked != 16 ||
		p.housed != 3 || p.hungry != 1 || p.animalCapacity != 12 || p.animalOpen != 9 ||
		p.species[farm.Chicken].ready != 1 || p.species[farm.Duck].hungry != 1 || p.species[farm.Cow].fed != 1 || p.species[farm.Cow].open != 3 ||
		p.distinct != 2 || p.full != 1 {
		t.Fatalf("R25 mixed: %+v", p)
	}
	s.Level = 4
	s.Animals = [20]farm.Animal{}
	for idx, kind := range []int{farm.Chicken, farm.Duck, farm.Cow, farm.Sheep} {
		for n := range 5 {
			s.Animals[idx*5+n] = farm.Animal{Kind: kind}
		}
	}
	s.Animals[10].Progress = .999
	s.Animals[11].Progress = .9999
	p = summarizeProfile(s)
	if p.housed != 20 || p.animalOpen != 0 || p.species[farm.Bee].capacity != 5 || p.species[farm.Bee].open != 0 || p.species[farm.Cow].fed != 1 ||
		p.species[farm.Cow].hungry != 4 || p.capacity != 36 || p.locked != 0 {
		t.Fatalf("R25 terminal cap: %+v", p)
	}
}

func profileStep(t *testing.T, g *Game, i input) {
	t.Helper()
	i.slot = -1
	if e := g.step(i); e != nil {
		t.Fatal(e)
	}
}
func profileClick(t *testing.T, g *Game, r box) {
	t.Helper()
	x, y := r.x+r.w/2, r.y+r.h/2
	profileStep(t, g, input{click: true, mouseHold: true, mx: x, my: y})
	profileStep(t, g, input{release: true, mx: x, my: y})
}

func TestFarmProfileF10MousePadSwitchFreshReviewOnly(t *testing.T) {
	s := farm.New()
	s.BarCustom = true
	s.BarLayout = [9]int{0, 1, 2, 3, 4, 1, 2, 3, 4}
	s.RosterRevision = 43
	target := farm.New()
	target.Day, target.Coins = 16, 300
	var id string
	var created bool
	uses, reads, writes := 0, 0, 0
	g := &Game{w: 840, h: 600, menu: paused, state: s, opt: Options{
		ProfileID: save.DefaultFarmID,
		Save:      func(farm.State) error { writes++; return errors.New("unexpected save") },
		ListFarms: func() ([]save.FarmProfile, error) {
			reads++
			return []save.FarmProfile{{ID: save.DefaultFarmID}, {ID: "orchard"}}, nil
		},
		SelectFarm: func(name string, create bool, cur farm.State) (farm.State, error) {
			uses++
			id, created = name, create
			if cur != s {
				t.Fatal("current changed in profile panel")
			}
			return target, nil
		},
	}}
	profileStep(t, g, input{openProfile: true})
	if g.menu != profilePanel || reads != 0 || uses != 0 || g.profile.origin != paused {
		t.Fatal("F10 must not scan or switch")
	}
	p := profileFrame(g.w)
	g.profile.painted = true
	profileClick(t, g, profileButtonAt(p, 2, 3))
	if !g.profile.picker || reads != 1 || uses != 0 {
		t.Fatal("catalog click did not stay advisory")
	}
	g.profile.painted = true
	profileClick(t, g, profileRowAt(p, 1))
	profileClick(t, g, profileButtonAt(p, 1, 3))
	if !g.profile.review || g.profile.focus != profileCancel || g.profile.pending != "orchard" || uses != 0 || g.state != s {
		t.Fatal("first click did not merely review")
	}
	g.profile.painted = true
	profileStep(t, g, input{planNext: true, padHeld: true})
	profileStep(t, g, input{ok: true, confirm: true, padHeld: true})
	if uses != 0 {
		t.Fatal("held confirm opened a profile")
	}
	profileStep(t, g, input{})
	profileStep(t, g, input{ok: true, padHeld: true})
	if uses != 1 || writes != 0 || id != "orchard" || created || g.state.Day != 16 || g.state.Coins != 300 || !g.state.BarCustom || g.state.BarLayout != s.BarLayout ||
		g.state.RosterRevision != 44 || g.opt.ProfileID != "orchard" || g.menu != profilePanel || g.profile.picker || g.health.armed {
		t.Fatalf("did not replace once, preserve options and clear farm-local reviews: %+v %+v", g.profile, g.state)
	}
	profileStep(t, g, input{back: true})
	if g.menu != paused {
		t.Fatal("F10 did not return to Pause")
	}
}

func TestFarmProfileDirtyAndTypingFocusCannotSwitch(t *testing.T) {
	s := farm.New()
	s.Coins = 43
	uses := 0
	g := &Game{w: 840, h: 600, vi: true, menu: playing, state: s, opt: Options{
		ListFarms: func() ([]save.FarmProfile, error) {
			return []save.FarmProfile{{ID: save.DefaultFarmID}, {ID: "orchard"}}, nil
		},
		SelectFarm: func(id string, create bool, cur farm.State) (farm.State, error) {
			uses++
			if id != "orchard" || !create || cur != s {
				t.Fatal(id, create, cur)
			}
			return farm.State{}, save.ErrFarmDirty
		},
	}}
	profileStep(t, g, input{openProfile: true})
	g.profile.painted = true
	g.profile.focus = profileBrowse
	profileStep(t, g, input{ok: true})
	g.profile.painted = true
	profileStep(t, g, input{profileText: "orchard"})
	profileStep(t, g, input{profileText: "../"})
	profileStep(t, g, input{nav: true})
	profileStep(t, g, input{ok: true})
	if g.profile.review || uses != 0 || !g.profile.badEntry {
		t.Fatal("invalid text silently fell back to a valid prefix")
	}
	profileStep(t, g, input{erase: true})
	profileStep(t, g, input{nav: true})
	profileStep(t, g, input{ok: true})
	if !g.profile.review || !g.profile.create {
		t.Fatal("corrected explicit name did not review create")
	}
	g.profile.painted = true
	profileStep(t, g, input{})
	commit := profileButtonAt(profileFrame(g.w), 1, 2)
	profileStep(t, g, input{click: true, mouseHold: true, mx: commit.x + 5, my: commit.y + 5})
	g.profileClear() // actual focus or layout change between pointer edges
	g.profile.painted = true
	profileStep(t, g, input{release: true, mx: commit.x + 5, my: commit.y + 5})
	if uses != 0 || g.state != s || g.profile.review {
		t.Fatal("focus loss permitted stale confirmation")
	}
	g.profile.focus = profileCreate
	profileStep(t, g, input{ok: true})
	g.profile.painted = true
	profileStep(t, g, input{})
	profileClick(t, g, commit)
	if uses != 1 || g.state != s || g.profile.id != save.DefaultFarmID || !strings.Contains(g.profile.message, "chưa lưu") {
		t.Fatalf("failed selection moved active progress or omitted advice: %+v", g.profile)
	}
}

func TestFarmProfileDemoAndHealthReturnNoFilesystem(t *testing.T) {
	listed, loaded, health := 0, 0, 0
	g := &Game{w: 960, h: 600, menu: playing, state: farm.New(), opt: Options{
		Demo:          true,
		InspectHealth: func() (save.BackupReview, error) { health++; return save.BackupReview{}, nil },
		ListFarms:     func() ([]save.FarmProfile, error) { listed++; return nil, nil },
		SelectFarm:    func(string, bool, farm.State) (farm.State, error) { loaded++; return farm.State{}, nil },
	}}
	profileStep(t, g, input{openProfile: true})
	g.profile.painted = true
	g.profile.focus = profileBrowse
	profileStep(t, g, input{ok: true})
	if g.profile.picker || listed != 0 || loaded != 0 {
		t.Fatal("Demo managed profiles")
	}
	profileStep(t, g, input{openHealth: true})
	if g.menu != healthPanel || g.health.origin != profilePanel || health != 0 {
		t.Fatal("Demo read health data")
	}
	profileStep(t, g, input{back: true})
	if g.menu != profilePanel {
		t.Fatal("Save Health did not return to the originating Farm Profile")
	}
	profileStep(t, g, input{openProfile: true})
	if g.menu != playing {
		t.Fatal("F10 did not close")
	}
}

func TestFarmProfileCompactContrastAllRoles(t *testing.T) {
	linear := func(x uint8) float64 {
		v := float64(x) / 255
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	lum := func(c rgb) float64 { return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B) }
	for _, width := range []int{840, 960} {
		for _, vi := range []bool{true, false} {
			g := Game{w: width, h: 600, vi: vi}
			if g.profileButtonTitle(profileBrowse) == "" || g.profileButtonTitle(profileCommit) == "" {
				t.Fatal("missing localized controls")
			}
			for _, high := range []bool{false, true} {
				g.highContrast = high
				c := profilePalette(g.highContrast)
				for _, background := range []rgb{c.paper, c.tile} {
					for _, fg := range []rgb{c.text, c.accent, c.disabled} {
						a, b := lum(fg), lum(background)
						if ratio := (max(a, b) + .05) / (min(a, b) + .05); ratio < 4.5 {
							t.Fatalf("%d vi=%v high=%v ratio=%0.2f foreground=%v background=%v", width, vi, high, ratio, fg, background)
						}
					}
				}
			}
		}
	}
}

func TestFarmProfilePauseMouseRoute(t *testing.T) {
	g := &Game{w: 840, h: 600, menu: playing, state: farm.New(), opt: Options{Demo: true}}
	profileStep(t, g, input{pause: true})
	if g.menu != paused {
		t.Fatal("pause did not open")
	}
	profileClick(t, g, g.pauseHitBox(8))
	if g.menu != profilePanel || g.profile.origin != paused {
		t.Fatal("compact Pause mouse entry did not open Farm Profile")
	}
	profileStep(t, g, input{back: true})
	if g.menu != paused {
		t.Fatal("Farm Profile must return to Pause")
	}
}
