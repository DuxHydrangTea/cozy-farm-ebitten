package farmservice

import (
	"context"
	"errors"
	"testing"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// An actual pending timed tool intent must not be retired by indoor entry,
// even before checking the native doorstep. Only cancellation/impact can
// consume the pending generation; this fixture never edits actor internals.
func TestIndoorEntryPendingCadenceDenied(t *testing.T) {
	ctx := context.Background()
	s, repo, _ := testCadence(t, nil)
	l, p := openTest(t, s, owner, farmID, "session-a")
	req := toolReq(921, p.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
	armed := armTest(t, s, l, req)
	if _, _, err := s.EnterIndoorAtDoor(ctx, l, p.Revision); !errors.Is(err, ErrActionBusy) {
		t.Fatal("pending timed action failed to block indoor entry", err)
	}
	status, err := s.StatusAction(ctx, l.owner, l.farm, l.session, l, req)
	if err != nil || status.Ack == nil || status.Ack.Phase != protocol.ActionArmed || status.Ack.Generation != armed.Generation {
		t.Fatal("entry retired pending tool", err)
	}
	if repo.commits != 0 {
		t.Fatal("entry changed durable farm")
	}
	if _, err = s.CancelAction(ctx, l.owner, l.farm, l.session, l, req); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.EnterIndoorAtDoor(ctx, l, p.Revision); !errors.Is(err, domain.ErrInvalidAction) {
		t.Fatal("remote farm pose admitted after cancel", err)
	}
}
