# MMO desktop lifecycle

The four phases below cover the desktop MMO client. Each phase uses scripted regression checks alongside the real TCP tests.

0. Pin observable outcomes with replay tests. Use a manual clock for recovery deadlines, explicit worker completion and per-tick held/pressed/released actions. Check player state, duplicate suppression, inventory, crops, XP, position, coins and revision.
1. Separate the shell by lifetime. Reset session credentials and world view on logout. Preserve exact account/farm recovery records and revision floors across login. Retire leases before dropping their owners.
2. Dispatch one typed worker completion on Update. Preserve foreground preemption, Stop ACK deferral, cancellation cleanup and recovery observation after application.
3. Track one original request, scope and optional movement-bound intent per owner. Distinguish uncertain delivery from a confirmed receipt with a failed read. Never reissue a known commit.

Keep the wire protocol, simulation, saves, input mappings and gameplay timing unchanged. The local ebitengine-game and input-systems rules used here keep game transitions on Update and distinguish held movement from a single press. Draw never consumes an input edge. Finish with uncached Go tests, vet and an isolated Windows MMO launch.

## Where to change behavior

- `mmo_shell_native.go` groups the shell by lifetime using embedded Go components. Prefer a receiver on the component when a method needs only its own state. Keep cross-component orchestration on the shell.
- `mmo_dispatch_native.go` owns the single buffered handoff. New results implement `applyMMO` and return an observation for recovery. Results carrying a lease also implement `discardMMO` for cancellation. A background view may be preempted before poll and drains separately. It cannot carry a lease.
- `mmo_command_tracker_native.go` owns per-account, per-farm Farm and Town POST identity. The UI retry request is a detached copy. Indoor furniture, fishing and tool cadence keep their own protocol-specific recovery. All use the same acknowledgement floor. Observed revisions are tracked independently.

## Command transitions

| Event | New phase | What survives |
| --- | --- | --- |
| Initial authorized send | Submitted | Exact request, origin scope and optional bound intent |
| Ambiguous outcome or cancellation | Uncertain | Original identity across logout |
| Matching retry | Reconciling | Original UUID and scope, no fresh movement authority |
| Receipt | Synchronizing | Minimum revision only |
| Definitive rejection with a failed read | Synchronizing | Existing owner floors |
| Definitive rejection without a failed read | Completed | No command entry |
| Verified snapshot meeting the floor while synchronizing | Completed | No command entry |

A successful read alone never clears an uncertain POST. The tracker removes completed entries. It does not persist a transaction history.

## Regression checks

Run `go test -count=1 ./internal/desktop -run '^TestMMO'` for the MMO suite. The focused subset `-run '^TestMMO(Replay|Dispatch|CommandTracker|CommandLate|CommandRejectedThenFailedRead)'` covers scripted input, recovery deadlines, cancellation, owner separation, receipt transitions and a rejected command followed by a failed refresh. Replay tests feed the same movement and command handlers used on Update. The real TCP tests still exercise actual transport and timing.
