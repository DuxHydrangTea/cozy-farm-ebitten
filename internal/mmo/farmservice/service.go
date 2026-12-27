// Package farmservice connects the authoritative River domain to the
// repository. A server handler must supply identity from its verified session,
// never from a user-provided owner ID or raw snapshot.
package farmservice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/perf"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

const (
	internalSyncPrefix = "__server_sync:"
	maxReadSyncSteps   = 8 // one request can commit at most four days; retry to continue
)

type Service struct {
	repo  storage.FarmRepository
	clock realtime.ClockSource
}

func New(repo storage.FarmRepository, clock realtime.ClockSource) (*Service, error) {
	if repo == nil || clock == nil {
		return nil, storage.ErrInvalid
	}
	return &Service{repo: repo, clock: clock}, nil
}

func fromSnapshot(s storage.Snapshot) domain.Farm {
	return domain.Farm{SchemaVersion: s.SchemaVersion, LastSimulatedAt: s.LastSimulatedAt, Data: s.Data}
}
func withFarm(s storage.Snapshot, f domain.Farm) storage.Snapshot {
	s.SchemaVersion = f.SchemaVersion
	s.LastSimulatedAt = f.LastSimulatedAt
	s.Data = f.Data
	return s
}

// Starter creates the initial farm for server-generated identity. The auth
// handler publishes it with the account in CreateAccountAndFarm.
func (s *Service) Starter(ctx context.Context, ownerID, farmID string) (storage.Snapshot, error) {
	if ownerID == "" || farmID == "" {
		return storage.Snapshot{}, storage.ErrInvalid
	}
	f, err := domain.NewFarm(ctx, s.clock.Now().UTC())
	if err != nil {
		return storage.Snapshot{}, err
	}
	return withFarm(storage.Snapshot{OwnerID: ownerID, FarmID: farmID}, f), nil
}

type ReadResult struct {
	Snapshot   storage.Snapshot
	ServerTime time.Time
	// RemainingMinutes is zero for a usable snapshot. Nonzero with
	// ErrCatchupRequired means successful bounded commits were made; retry GET.
	RemainingMinutes int
}

// Read reconciles a farm against a pinned server observation, in separate
// atomic repository transactions. It never publishes uncommitted progress.
// Merely re-reading within an already-settled minute does not create a
// database write/revision bump. Durable commands persist exact subminutes.
func (s *Service) Read(ctx context.Context, ownerID, farmID string) (ReadResult, error) {
	defer perf.Start(ctx, perf.FarmRead)()
	observed := s.clock.Now().UTC()
	result := ReadResult{ServerTime: observed}
	for i := 0; i <= maxReadSyncSteps; i++ {
		snap, err := s.repo.GetFarm(ctx, ownerID, farmID)
		if err != nil {
			return ReadResult{}, err
		}
		if snap.OwnerID != ownerID || snap.FarmID != farmID {
			return ReadResult{}, storage.ErrForbidden
		}
		// The repository read is detached; the immutable content snapshot is
		// startup-only, but guard against future activation during preparation.
		registry := rc.Active()
		prepared, err := domain.PrepareReadSync(ctx, fromSnapshot(snap), observed, i < maxReadSyncSteps)
		if err != nil {
			return ReadResult{}, err
		}
		result.Snapshot = snap
		result.RemainingMinutes = prepared.PendingMinutes

		if result.RemainingMinutes == 0 {
			return result, nil
		}
		if i == maxReadSyncSteps {
			return result, domain.ErrCatchupRequired
		}

		// Reserve a request ID namespace client commands cannot access. Include
		// the pinned time and base revision so concurrent sync requests are
		// serialized by CAS and retrying the same step is idempotent.
		id := fmt.Sprintf("%s%d:%d", internalSyncPrefix, snap.Revision, observed.Unix())
		hash := sha256.Sum256([]byte("sync-v1:" + id))
		_, err = s.repo.Apply(ctx, ownerID, farmID, id, snap.Revision, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			if before.OwnerID != ownerID || before.FarmID != farmID {
				return storage.Snapshot{}, nil, storage.ErrForbidden
			}
			// Called only after storage's ownership, replay and CAS checks.
			// Never use a stale candidate on a different same-revision row.
			finish := perf.Start(ctx, perf.FarmSyncCompare)
			exact := sameReadSnapshot(snap, before) && rc.Active() == registry
			finish()
			if !exact {
				return storage.Snapshot{}, nil, storage.ErrStaleRevision
			}
			if err := ctx.Err(); err != nil {
				return storage.Snapshot{}, nil, err
			}
			if prepared.StageError != nil {
				return storage.Snapshot{}, nil, prepared.StageError
			}
			if !prepared.Candidate.Changed {
				return storage.Snapshot{}, nil, storage.ErrStaleRevision
			}
			return withFarm(before, prepared.Candidate.Farm), []byte(`{"synced":true}`), nil
		})
		if err != nil {
			// Another verified transaction won CAS. Read its committed snapshot
			// and replan while preserving the original observed instant.
			if errors.Is(err, storage.ErrStaleRevision) {
				continue
			}
			return ReadResult{}, err
		}
	}
	return result, domain.ErrCatchupRequired
}

// Same committed input, not merely same revision. Repository returns detached
// bytes; time.Equal compares the exact instant including subsecond precision.
func sameReadSnapshot(a, b storage.Snapshot) bool {
	return a.OwnerID == b.OwnerID && a.FarmID == b.FarmID && a.SchemaVersion == b.SchemaVersion && a.Revision == b.Revision && a.LastSimulatedAt.Equal(b.LastSimulatedAt) && bytes.Equal(a.Data, b.Data)
}

// CommandResponse is the stable transport success object stored atomically
// with the command receipt. A handler writes Receipt.Response verbatim.
type CommandResponse struct {
	Revision   int64           `json:"revision"`
	ServerTime time.Time       `json:"server_time"`
	Result     json.RawMessage `json:"result"`
}

// Command binds the authenticated owner+farm to storage.Apply. The client
// may retry the exact request ID even after later revisions; repository
// checks replay before revision/callback. Invalid command payload has no
// mutation or receipt. Internal sync request IDs cannot be spoofed.
func (s *Service) Command(ctx context.Context, ownerID, farmID, requestID string, expectedRevision int64, cmd domain.Command) (storage.Receipt, error) {
	if requestID == "" || strings.HasPrefix(requestID, internalSyncPrefix) || expectedRevision < 0 || expectedRevision == math.MaxInt64 {
		return storage.Receipt{}, storage.ErrInvalid
	}
	observed := s.clock.Now().UTC()
	prepared, err := domain.PrepareCommand(ctx, observed, expectedRevision, cmd)
	if err != nil {
		return storage.Receipt{}, err
	}
	return s.repo.Apply(ctx, ownerID, farmID, requestID, expectedRevision, prepared.Hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		if before.OwnerID != ownerID || before.FarmID != farmID {
			return storage.Snapshot{}, nil, storage.ErrForbidden
		}
		next, response, err := prepared.Mutate(fromSnapshot(before))
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		// Store the exact HTTP success envelope; retry must not recompute the
		// server_time or revision using a later observation.
		envelope, err := json.Marshal(CommandResponse{Revision: expectedRevision + 1, ServerTime: observed, Result: response})
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		return withFarm(before, next), envelope, nil
	})
}
