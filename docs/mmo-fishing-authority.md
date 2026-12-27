# MMO fishing authority foundation (not exposed)

This source-only adapter uses the existing V12 River fishing rules and
private live runtime. It does **not** register a generic command or open a
socket. Before enabling any fishing route, integrate the following contracts.

## Runtime, motion and storage

* Trusted HTTP/WS edge strictly validates an explicit intent and binds the
  authenticated owner/farm/session, never coordinates, facing, species, result,
  amount, RNG, time, tick, elapsed delta, revision of a runtime or generation
  supplied by the client. A user may choose an existing accessibility mode.
  Introduce is confirmed and only available at the authored town pond stance.
  The committed candidate must use the current server-owned town/farm pose and
  facing from the movement service, with real sole and cast ray checks. A
  generic client command using a stale persisted position is not sufficient.
* Serialize all writes and fishing registry operations under the same
  authoritative per-farm/session mode gate. Freeze movement during a cast or
  cancel the runtime before accepting any movement (including facing changes,
  portal travel, logout, disconnect or lease replacement). Cancel on any
  other successful revision change; there is no speculative rebase of a live
  attempt. Reject input from previous generation and ignore duplicate sequence.
* Introduce: use FishingFingerprint and StageFishingTownIntroduce with a
  live TownCommandPose under the account mode gate. Claim/release use
  StageFishingAction on the actual private farm inside storage.Apply.
  The generic introduction path rejects, and generic cast/claim/release
  reject a persisted TownVisit/interior. The detached introduction writer
  only produces the
  candidate, never grants an externally visible success. Only publish after
  snapshot and full immutable receipt commit together; retries must use
  stored receipt bytes, not rerun seed generation/claim. No route accepts
  arbitrary candidate bytes. A failed transaction has no output.
* Cast start: storage.Apply (canonical user intent + expected revision, distinct
  action fingerprint) creates a StageFishingStart candidate (actual private
  farm) or StageFishingTownStart candidate (rods at real authoritative town
  stance), and a private inactive FishingRuntime. Persist the consumed cast serial and its receipt
  first. Activate only from a verified exact committed candidate, under the
  farm lock; discard runtime on failure, ambiguity, stale CAS or replay. A
  replay must not construct another attempt or resurrect an old one.
* Advance only from the trusted server scheduler, one 60Hz step or 3 fixed
  substeps per healthy 20Hz outer tick. Never advance from a client packet,
  fill missed steps in a burst, or accept a client timestamp. Tick receives
  server UTC; stage elapsed server economy time in the single private State
  with ApplyRealtimeLive. Cancel when backlog requires more than one minute
  or the observed clock regresses. Input only updates latest held state, with
  at most one down-edge interpretation per scheduler step. Start is a fresh
  edge; release/repress required for hook and each timed reel. Existing
  timeout and accessibility mode rules remain. Rate-limit start/cancel actions independently of hold-state input; never allow repeated network casts to bypass the user action cadence. The runtime owns its State
  exclusively; all methods must be invoked under the same lock.
* Land returns a private candidate and hides Pending until committed under
  exact start revision. Reserve a separate server-only receipt namespace and
  fingerprint for landing; commit candidate (including settled cursor and
  pending/cooldown) under owner/revision CAS. ConfirmLand only after known
  committed bytes, otherwise destroy runtime and read actual durable state.
  Do not attach a previously authorized candidate to another farm or accept
  a rolled-back start as a live attempt. Transport should enforce a bounded
  registry, cap in-flight input, and cancel on expiry. RAM loss cancels
  unlanded cast but never rewinds the committed serial. A landed pending fish
  survives reconnect. The only grant is the exact pending cast claim; bag-full
  leaves it intact, explicit release consumes no inventory, and V12 fish
  remain one physical unit with authoritative prices in trading.
* Explicit town helpers reuse projectTown from the validated private gate:
  intro restores the exact private Player and nil TownVisit inside the
  staged writer before encoding. Start restores/encodes the consumed serial
  then reprojects the same State pointer so the private fishing binding
  survives. At each UTC cursor advance while a town cast is live, restore
  the exact private gate before ApplyRealtimeLive, then reproject only for
  the fishing tick; normal private farm catch-up and terrain/resource rules
  therefore see the real farm, not a temporary town coordinate or preferred
  return tile. Check exact projected pose/visit each tick. Land restores
  before encoding and never publishes a town snapshot. Any failed restore,
  reproject, invalid clock or invalid route cancels the attempt; caller
  discards runtime and recovers last committed serial/pending as applicable.
  No room lock across SQL; the transport must own the account/farm mode
  gate and cancel on live town lease changes. Already-landed claim/release
  are location-independent in River, and operate on the private committed
  farm even while an authenticated avatar stands in town.
  This source is deliberately not a replacement for movement, room
  ownership or transport integration.

## Read projection / RNG gate

Current server GET /farm emits the whole persisted snapshot. This includes
`fishing.seed` (nonzero uint64), which, together with castSerial and weather,
allows prediction of the deterministic `fishingWord` wait/species stream.
Before any online rod is introduced, return a **read projection** with only
this private seed replaced by an agreed innocuous nonzero placeholder (or
use a dedicated client DTO decoder that omits it); never change the actual
server snapshot or permit client upload/reimport. No seed in auth/receipt/
WS/logs. Validate the client's read-only V12 renderer still accepts the
projection and renders identical fields, animals and pending actual catch.
Do not reveal species before committed land. The existing offline hash/roll
is deterministic, not a cryptographic PRF; production secrecy against a
sophisticated seed-inference attacker may require a versioned server-secret
PRF, keeping server-only deterministic replay and existing weight/eligibility
rules. This adapter does not alter offline RNG or schema.

Other predictive state in the snapshot: top-level `Seed` (uint32 weather),
`farmEconomy.playerStall.Seed` (uint32 stall roll, derived from weather seed
at creation), `farmEconomy.residentOrders.RotationSeed` (uint64 offer
rotation, derived from weather seed at creation). They are not credentials,
and may be intentionally forecastable gameplay; audit their public projection
and server-owned timing before online market/order launch. Do not blindly
remove them or alter actual durable randomness; crop/animal rendering and
offline outcomes must remain stable.

## QA boundaries

Unit tests use synthetic server-created snapshots and actual authored pond
stance, not a personal save or network. Verify introduced rod/seed, durable
serial consumption, wrong-facing rejection, held input, stale generation,
packet flood cannot advance clock, timed Standard/Easy gameplay, pending
hidden until exact commit, V12 one-unit claim, bag-full and duplicate claim,
explicit release, clock regression and reconnect. Real storage/HTTP/WS CAS,
lost response, cross-farm/session isolation, seed projection redaction and
native UI remain mandatory acceptance gates; this patch does not claim them.

Town bridge tests additionally cover the real authored pond reached through
a valid private gate (including a noncentral exact position), same private
runtime binding across a UTC minute crossing, exact committed bytes/revision,
unchanged non-fishing JSON fields versus ordinary private-farm Sync, canceled
misplaced transient pose, direct generic rejection of saved town modes,
and continued actual farm-side cast support.
