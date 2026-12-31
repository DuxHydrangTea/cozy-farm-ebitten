//go:build !js

package desktop

import (
	"reflect"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOSceneViewIsolation(t *testing.T) {
	s := r.New()
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() {
		t.Fatal("enter fixture")
	}
	at := s.InteriorPosition()
	if !s.LeaveInterior() {
		t.Fatal("leave fixture")
	}
	indoor := protocol.IndoorPose{RoomID: r.MMOIndoorRoomID, Generation: 1, X: at.X, Y: at.Y}
	arrival := rc.Active().Town.Portal.TownArrival
	pos := r.At(arrival[0], arrival[1]).Center()
	frame := client.TownFrame{Generation: 1, Self: protocol.TownPeer{PublicActorID: "self", X: pos.X, Y: pos.Y}}
	p := &riverGame{s: s}
	v := mmoWorldView{preview: p}
	camera := p.cameraPixels()
	var town riverMMOTown
	func() {
		defer func() {
			if recover() != "draw panic" {
				t.Fatal("expected draw panic")
			}
		}()
		outer := v.borrowScene()
		defer outer.release()
		state, ok := projectTown(s, frame, outer)
		if !ok || !state.InTown() {
			t.Fatal("missing town")
		}
		oracle := &riverGame{s: state}
		view := riverRenderView{state: state, town: &town}
		p.withRenderView(view, func() {
			if p.s != s || p.renderTown() != &town || p.mmoTown != nil || p.cameraPixels() != oracle.cameraPixels() {
				t.Fatal("town camera or authority")
			}
			p.penPathCache.owner = s
			v.withMMOMapPose(p, client.FarmPose{X: pos.X + 1, Y: pos.Y}, time.Unix(123, 0), func() {
				p.penSceneGeometry()
				if p.penPathCache.owner != p.renderState() {
					t.Fatal("map geometry")
				}
				if p.s != s || p.renderState().InTown() || p.renderState().Player.X != pos.X+1 {
					t.Fatal("map authority or pose")
				}
			})
			if p.penPathCache.owner != s || p.renderView != view || !state.InTown() || state.Player != pos || !outer.busy {
				t.Fatal("nested view clobbered town")
			}
			panic("draw panic")
		})
	}()
	if p.renderView != (riverRenderView{}) || p.cameraPixels() != camera || p.frame != 0 || !reflect.DeepEqual(v.sceneScratch, &mmoSceneScratch{}) {
		t.Fatal("projection retained after panic")
	}
	n := testing.AllocsPerRun(50, func() {
		scratch := v.borrowScene()
		defer scratch.release()
		state, ok := projectIndoor(s, indoor, scratch)
		if !ok || state.Interior == s.Interior {
			t.Fatal("shared interior")
		}
		p.withRenderView(riverRenderView{state: state}, func() {
			if p.s != s || s.InInterior() || !p.renderState().InInterior() || p.renderState().InteriorPosition() != at {
				t.Fatal("indoor pose or authority")
			}
		})
	})
	if n != 0 || !reflect.DeepEqual(v.sceneScratch, &mmoSceneScratch{}) {
		t.Fatal("scratch reuse", n)
	}
}
