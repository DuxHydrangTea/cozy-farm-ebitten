package farmservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/world"
)

func TestCommandModeAdmissionAfterReceiptOwnerAndCAS(t *testing.T) {
	ctx := context.Background()
	s, repo, _ := testService(t)
	l, _ := openTest(t, s, owner, farmID, "session-a")
	admissions := 0
	allowFarm := func(loc domain.CommandLocation) (CommandMode, error) {
		admissions++
		if loc != domain.LocationFarm {
			t.Fatal("wrong mode category")
		}
		return CommandMode{Farm: &l}, nil
	}
	first, err := s.CommandForMode(ctx, owner, farmID, "session-a", "mode-sow", 0, sow(), allowFarm)
	if err != nil || first.Revision != 1 || admissions != 1 {
		t.Fatal("mode command", err)
	}
	rejectAdmission := func(domain.CommandLocation) (CommandMode, error) {
		t.Fatal("admission called before owner/replay/CAS")
		return CommandMode{}, storage.ErrForbidden
	}
	replay, err := s.CommandForMode(ctx, owner, farmID, "session-b", "mode-sow", 0, sow(), rejectAdmission)
	if err != nil || !replay.Replayed || !bytes.Equal(first.Response, replay.Response) {
		t.Fatal("cross-session receipt replay", err)
	}
	if _, err = s.CommandForMode(ctx, owner, farmID, "session-b", "mode-sow", 0, water(), rejectAdmission); !errors.Is(err, storage.ErrRequestConflict) {
		t.Fatal("receipt conflict", err)
	}
	if _, err = s.CommandForMode(ctx, owner, farmID, "session-b", "new-stale", 0, water(), rejectAdmission); !errors.Is(err, storage.ErrStaleRevision) {
		t.Fatal("stale CAS", err)
	}
	if _, err = s.CommandForMode(ctx, stranger, farmID, "session-b", "mode-sow", 0, sow(), rejectAdmission); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("foreign owner", err)
	}
	newer, _ := openTest(t, s, owner, farmID, "session-a")
	if _, err = s.CommandForMode(ctx, owner, farmID, "session-a", "stale-lease", 1, water(), allowFarm); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("old lease used for new command", err)
	}
	wrongTown := func(domain.CommandLocation) (CommandMode, error) {
		return CommandMode{Town: &domain.TownCommandPose{Position: world.Vec{X: 1, Y: 1}, Facing: protocol.DirectionDown}}, nil
	}
	townCmd := domain.Command{Type: "town_trade", Payload: json.RawMessage(`{"mode":"buy","item_id":0,"quantity":1}`)}
	if _, err = s.CommandForMode(ctx, owner, farmID, "session-a", "both-modes", 1, townCmd, wrongTown); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("town action consumed active farm actor", err)
	}
	interior := domain.Command{Type: "furniture_buy", Payload: json.RawMessage(`{"decor":"rug"}`)}
	if _, err = s.CommandForMode(ctx, owner, farmID, "session-a", "disabled-interior", 1, interior, func(domain.CommandLocation) (CommandMode, error) { return CommandMode{Farm: &newer}, nil }); !errors.Is(err, storage.ErrForbidden) {
		t.Fatal("disabled interior admitted", err)
	}
	allowCurrent := func(loc domain.CommandLocation) (CommandMode, error) { return CommandMode{Farm: &newer}, nil }
	if _, err = s.CommandForMode(ctx, owner, farmID, "session-a", "mode-water", 1, water(), allowCurrent); err != nil {
		t.Fatal("current live lease could not mutate", err)
	}
	if repo.commits != 2 {
		t.Fatal("rejected/replayed command changed durable revision")
	}
}
