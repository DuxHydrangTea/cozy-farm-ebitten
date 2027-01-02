# OPT-MMO — hợp đồng WS v3: ACK, delta và khôi phục giao dịch

**Trạng thái:** đề xuất để Dot-On review/chốt, chỉ tài liệu; chưa bật giao thức,
chưa sửa runtime/schema. Đối chiếu Wave 1 #129 head `4d7d678`, tree
`fa4fd7dd`, với `plan-optimize-mmo.md` (Phase 3.2–3.3). Không phụ thuộc
Storage V2 hoặc P1.3 RebindRevision chưa được duyệt.

## 1. Mục tiêu và phạm vi

- Giảm vòng ARM → RELEASE → poll STATUS → GET farm cho 6 timed tools
  `sow, water, harvest, hoe, clear, strike_surface`. ACK phản hồi khi server
  đã xử lý operation; commit event ngay khi kết quả bền vững được xác nhận,
  thay polling thành công bằng event. Không bắt đầu/release cùng một lúc
  trước ACK, không tự gửi lại ARM/RELEASE bất định, không đổi charge rule.
- Peer cũ và server cũ vẫn dùng v1/v2 + đúng 4 HTTP endpoint hiện hành.
  Keep 20 Hz input / 10 Hz pose, freshness/neutral/lease/cooldown/authority
  hiện hành; không ghép tối ưu idle pose 2 Hz, auth_bind, hold-to-chain,
  checkpoint storage, town AOI/delta, schema V2 vào thay đổi này.
- Giữ việc đọc, parse, diff, I/O ngoài Update/Draw; Ebitengine chỉ cài
  snapshot đã xác minh rồi dựng FX. Không gọi DB từ movement tick/Draw.
- Đo trên bản desktop cùng build, config, fixture, bằng phím thật và
  backend trace. Số p95 16,97 ms của #129 là **reject**, không phải
  harvest thành công; gzip (P1) không phải delta. Mục tiêu <1 KB/harvest
  thông thường, không phải bảo đảm khi catch-up đổi hàng nghìn ô.

## 2. Negotiation và sở hữu kết nối

Bổ sung opt-in subprotocol `cozyfarm.farm.v3` chỉ trên `/farm/ws`.
Server rollout mặc định OFF, client cũng OFF; sử dụng cờ dev riêng. Khi OFF
không advertise v3. Client v3 kiểm tra exact subprotocol do server chọn,
không suy ra capability từ JSON. Nếu trước khi mở lease/chưa gửi lệnh mà
server không hỗ trợ v3, mở lại đường v2/v1 được hỗ trợ theo chính sách cũ;
nếu đã chọn v3 mà envelope sai, đóng fail-closed, không tự downgrade và
không tự mất UUID. Cùng một socket chỉ một version. V3 tiếp tục nhận
`farm_pose_v2` đúng schema private self, tick/seq/gate không đổi.

Server sở hữu `Principal{AccountID,FarmID,SessionID}` + exact
`MovementLease` + socket generation. Không nhận player/farm/owner,
pose, charge, số lượng, time hoặc server revision mới từ client như authority.
Generation echo và base hash chỉ dùng correlation. Giữ revalidate auth của
account gate cả khi nhận command và tại impact; periodic auth, permission
và mode/fishing gate giữ nguyên. Token expire/revoke/logout/refresh:
phase này đóng/reconnect, không auth_bind; HTTP status owner-scoped lấy
receipt dưới token/lease mới, không đem lệnh sang owner khác. No broadcast.

## 3. Wire DTO đề xuất (JSON strict, không float64 round-trip)

### 3.1 Client → Server

Movement frame v2 giữ nguyên; frame action riêng một union discriminator.
Các số tick/seq/generation/revision dùng integer Go có range chính xác,
không đổi kiểu hoặc serialize qua float64. `op_seq` tăng uint64 riêng
trong live socket (không dùng seq movement, không persist, không là ID
kinh tế). Mỗi operation mới một seq, mỗi intent giữ nguyên UUID/hash/type/
payload/base_revision cho đến terminal. Một tracker pending/account.
Ví dụ một tile harvest, hash minh họa:

```json
{
  "type": "tool_action_v3",
  "op_seq": 13,
  "generation": 918273645,
  "op": "arm",
  "request": {
    "request_id": "00000000-0000-4000-8000-000000000013",
    "expected_revision": 30,
    "type": "harvest",
    "payload": {"row": 61, "col": 24}
  },
  "base_view_hash": "sha256:...64 hex..."
}
```

`op = arm | release | status | cancel`. Validate request qua cùng
`DecodeToolAction`/canonical `PrepareToolIntent`; `base_view_hash`
chỉ dùng lựa chọn delta (phần 4), không tham gia domain intent hash; nếu không
có valid installed full view thì omit (server receipt-only). Echo từ ARM
được giữ immutable trong mọi operation cùng UUID. Server không từ chối
một action hợp lệ chỉ vì client không đủ base view, nhưng CAS/reach vẫn
được quyết định độc lập. Client có thể gửi status cùng UUID với op_seq mới.
Duplicate op_seq không tự thực thi lại; malformed/regressing/conflicting
seq đóng stream, reconcile exact UUID. Durable replay dựa owner/farm/UUID/
request hash/base rev như HTTP, không dựa op_seq.

### 3.2 Server → Client, phản hồi operation

Reliable events có `event_seq` tăng từ 1 trong socket v3 hiện tại, không
dùng để thay thế revision hoặc receipt. Avatar pose không tiêu thụ event_seq.
Mỗi phản hồi operation mang exact `op_seq`, `request_id`, `generation`,
`expected_revision`, và body union; server không echo owner từ payload.

**ACK** chỉ cho cùng state machine hiện hành, không là commit:

```json
{
  "type": "farm_action_ack_v3",
  "event_seq": 11, "op_seq": 13,
  "generation": 918273645,
  "ack_generation": 918273645,
  "request_id": "00000000-0000-4000-8000-000000000013",
  "expected_revision": 30,
  "phase": "armed",
  "server_time": "2026-12-30T05:30:00Z",
  "expires_at": "2026-12-30T05:30:10Z"
}
```

`armed`: expiry bắt buộc; không impact_at. `scheduled`: expiry,
impact_at bắt buộc, do server chọn bằng monotonic clock/cadence rules.
`cancelled` hoặc `not_pending`: không timestamps impact/expiry;
giữ riêng semantics generation hiện hành (not_pending generation của
ACK nội bộ là 0, outer live generation vẫn dùng correlation; thiết kế
DTO có trường bắt buộc `ack_generation` để không vô tình xem absence là tombstone).
ACK revision là expected_revision, không xác nhận durable snapshot.
Cùng lease, not_pending có thể đi trước ARM đến muộn: cancel canonical hoặc
invalidation exact old lease và GET trước unlock, theo P1.1.

**Reject xác định** chỉ cho original ARM đã có proof #125 sau owner/receipt/
CAS và current lease lock, không matching pending UUID; error code allowlist
`INVALID_ACTION, BAG_FULL, ACTION_BUSY, ACTION_COOLDOWN`. Tái sử dụng
digest `FarmArmRejectionProof(request,generation,code)` làm correlation
field; cooldown retry_at là UTC từ server, local hint bounded, không mở
gameplay gate. Ví dụ:

```json
{
  "type":"farm_action_reject_v3",
  "event_seq":13,"op_seq":14,
  "generation":918273645,
  "request_id":"00000000-0000-4000-8000-000000000014",
  "expected_revision":31,
  "code":"ACTION_COOLDOWN",
  "retry_at":"2026-12-30T05:30:00.521Z",
  "proof":"...exact FarmArmRejectionProof..."
}
```

Với 3 code không cooldown, omit retry_at; proof phải match original
ARM liveness và op ticket, không mở theo generic code. Error khác, mất
kết quả, wrong lease, timeout, generic unavailable, stale revision,
conflict, rate limit: `farm_action_unknown_v3`
hoặc close stream, giữ tracker và query status/read. Unknown event
phải có outer event_seq/generation, request_id, expected_revision, code
sanitized; op_seq bắt buộc nếu phản hồi operation, omit nếu async worker.
Không có proof, receipt hoặc patch. Không đổi error chung thành reject.
Không phát success/FX từ ACK/reject. Lỗi ngay tại transport trước dispatch
vẫn xử lý an toàn nếu không thể chứng minh chính xác.

### 3.3 Commit event, wire union

Commit không còn phụ thuộc client poll STATUS. Sau confirmed SQL commit,
event `farm_action_committed_v3` có receipt độc lập và optional delta
(hoặc `patch_mode: "receipt_only"` với lý do enum). Replayed receipt chỉ
có receipt-only trừ khi có proof post-image độc lập (ngoài phase đầu).
Commit async không có op_seq bắt buộc; nó correlate đến original UUID
cùng live lease bằng identity đã xác thực + `request_hash` canonical
domain intent (không dùng hash này như credential; client/server chia sẻ
pure canonical hash helper byte-identical với `PrepareToolIntent` hiện có,
test golden giữ hash/receipt cũ). JSON base64 là **exact
bytes của storage.Receipt.Response**, không re-marshal receipt: giữ exact
hash/base/committed rev, kiểm với validator six-tool hiện có và surface
receipt witness. Nếu không có receipt đã xác nhận, không tạo event commit.

```json
{
  "type": "farm_action_committed_v3",
  "event_seq": 12,
  "generation": 918273645,
  "farm_id": "same-authenticated-farm-id",
  "request_id": "00000000-0000-4000-8000-000000000013",
  "request_hash": "sha256:...canonical intent...",
  "base_revision": 30,
  "revision": 31,
  "schema_version": 12,
  "projection_version": 1,
  "content_digest": "...registry version...",
  "server_time": "2026-12-30T05:30:00.255Z",
  "last_simulated_at": "2026-12-30T05:30:00Z",
  "receipt_b64": "...exact receipt bytes...",
  "patch_mode": "delta_v1",
  "base_view_hash": "sha256:...before projection...",
  "result_view_hash": "sha256:...after projection...",
  "patch": {
    "ops": [
      {"op":"set","path":["Fields","12224","Planted"],"value":false},
      {"op":"set","path":["Harvest"],"value":1421},
      {"op":"set","path":["total_xp"],"value":74}
    ]
  }
}
```

**Ví dụ chỉ minh họa hình thức**, không phải post-image đủ của harvest:
actual `Fields` key, plot fields, inventory/bag, water, clock, player,
XP và các thay đổi thực tế phải trích từ before/after; không được dùng 3
dòng mẫu làm danh sách hardcode. `last_simulated_at` là cursor thực sau
commit, không phải timestamp hiển thị. `server_time`/revision phải tương
thích receipt, metadata sau commit. `retry_at` optional chỉ khi repository
trả chính xác cooldown deadline UTC đã commit cùng receipt; hiện
`storage.Receipt` không chứa deadline, không lấy timestamp client hoặc
đoán từ elapsed. Khi không có proof deadline, vẫn dựa server pose/gate &
cooldown; không tăng tốc bằng cách skip gate. Không bổ sung nó giả ở v3.0.

`patch_mode: "receipt_only"`: thiếu patch và hashes, lý do enum
`replay | no_base | base_mismatch | oversized | unsupported_schema |
projection_failed | budget | authority_refresh_required`. Có receipt
valid => tracker Reading, GET authoritative (gzip/FarmOnly đã có);
không re-execute. Worker error/rollback/commit ACK lost không dùng
receipt_only nếu không có durable receipt, phải unknown/reconcile.

## 4. Hợp đồng patch đầy đủ, không suy từ Result

### 4.1 Nguồn dữ liệu và redaction

Capture immutable exact `storage.Snapshot before` và `candidate after`
từ **cùng callback ApplyWithCooldown** trong `commitDueAction`. Chỉ phát
sau `err==nil && !rec.Replayed` với owner/farm/base→revision hợp lệ,
`e.publish` thành công; nếu publish revoke geometry thì receipt-only/close.
Không lấy before từ actor cache, view mới từ GET sau commit, hoặc
`domain.Result{Affected,ItemID,Quantity}`. Lý do thực tế:
`ExecuteToolImpact` thực hiện `CommitFarmPose`, resource respawn, realtime
catch-up, tool impact và encode; mọi thay đổi không nằm trong tool result.
Commit error dù có candidate phải unknown; receipt lookup sau reconnect
giải quyết SQL thành công nhưng mất response. Không lưu delta làm receipt,
không bắt buộc DB migration. Diff có thể tính sau khi rời farm/account
lock trên immutable buffers, không kéo thêm thời gian lock checkpoint.

**Bắt buộc project trước diff**: chạy đúng `projectFarmSnapshot` hiện tại
trên cả 2 ảnh before/after, cùng projection_version/content registry.
Fishing seed bí mật phải vẫn là placeholder 1 và không rò giá trị/transition
thật qua delta/hash/log. Không gửi raw BYTEA `FarmFingerprint.Digest`,
không gửi hash của toàn durable private snapshot; hash được tính trên
*visible projected* canonical JSON mà đúng chủ farm đã được phép đọc.
Không dùng server-side raw validator token như hash public. Nếu projection
từ chối field/case alias thì receipt-only + verify read/close, không fallback
gửi raw state. Token/credential/receipt account khác tuyệt đối không vào
event.

### 4.2 Delta v1 lossless structural JSON

Chọn **một format replayable** trước micro-opt: canonical JSON của
projected snapshot, hash SHA256. Cả server/client dùng cùng codec Go
độc lập, pinned version: strict UTF-8, duplicate/case-alias detection,
object keys sorted theo UTF-8 bytes, arrays giữ thứ tự, canonical JSON
string escaping (Go JSON), **giữ numeric token nguyên văn bằng json.Number/
raw span**, không decode float64; chỉ chấp nhận cú pháp JSON số hợp lệ
của codec đã pin, không normalize token thành float64; reject NaN,
overflow/invalid range ở typed validation. Omitted/null/empty phân biệt.
Canonicalization là định dạng mới nội bộ v3 chứ không đổi JSON HTTP/v12.
Base là canonical raw snapshot nhận từ server và đã được cài/validate,
không serialize lại `preview.s` đã có local cosmetic/player movement.
Client giữ canonical bytes trong immutable loaded-view scope. Mọi
snapshot HTTP mới regenerate hash, invalidate khi auth/scene/content
registry/loaded state thay thế. Không cần gửi raw digest, không nhận
client-provided patch. Typed V12 decoder và cursor/ValidateLoaded giữ nguyên.

Patch là tập operations có path là chuỗi exact JSON key segments (không
JSON Pointer string escaping), cho phép duy nhất:
- `set(path,value)`: thay hoặc thêm nguyên JSON value của một key trong
  object (không tạo ancestor tự động); absent ≠ null.
- `remove(path)`: xóa key đang tồn tại khỏi object.
- `splice(path,start,delete_count,old_length,items[])`: thay đoạn của
  **một array hiện hữu**, chỉ số base, check old_length/giới hạn, giữ order.
  Một splice per array giai đoạn đầu: prefix/suffix-equal, thay middle;
  nếu lớn thì receipt-only. Không định danh Objects bằng sprite/footprint
  hoặc suy object ID, array order thực là authority. Bag/Stock/Hotbar
  tương tự; array nested có thể thay nguyên value nếu cần.

Diff object key recursive trên 2 projected tree, set/remove key missing/
changed; arrays splice hoặc set nguyên array, scalars set. Path depth ≤32,
ops ≤4,096; không empty/root path, duplicate hoặc ancestor/descendant
overlap, array indices không được dùng như string key, engine chỉ xử lý
`splice` với exact array parent. Sort ops deterministically (lexical path,
op enum), reject unknown op/path/field theo schema version đã pin,
case alias, oversized values, invalid type, overlaps, integer overflow.
Patch reconstruction tạo immutable detached candidate; check SHA256
canonical result **phải giống** server hash. Unknown schema/version,
schema migration, registry/projection mismatch => receipt-only/read.
Không áp patch vào mutable live State hoặc ghi DB từ client.

**Coverage bắt buộc toàn serialized V12**, không định nghĩa DTO crop-only.
Inventory thực nằm trong economy, seedPocket, Stock, quickSlots;
`SelectedCrop` và `DebugGrowth` là transient, không truyền giả.
Các root keys như Version, Player, Objects, Fields, Stock, Coins, Wood,
Harvest, Can, Level, NextAnimal, Minutes, Phase, Remaining, Seed,
total_xp, unitEconomy/livestockLifecycle/realtime* flags/cursor/rules,
toolUpgrades, resourceNodes, woodDrops/nextWoodId, nextPenId, Hives,
forestry, Warehouse, Silo, farming economy (bag, shipping, orders,
processing/market), communityGarden, Interior, townVisit, Fishing
projected, collectionJournal, ID counters ... phải được so sánh từ ảnh
thực với **đúng case JSON tags** trong `river.State` hiện tại; danh sách
ở đây là audit checklist, không dùng làm allowlist hand-written thiếu.
Generate schema manifest từ serialized type, test roundtrip trên every
root/nested section và unknown keys. Cursor/metadata/receipt/deadline
nằm ngoài snapshot nếu authoritative. Khi catch-up đổi hives/animals/
weather/ship payout/warehouse/forest/collection đồng thời, patch chứa
tất cả hoặc fallback; không phát partial patch từ changed tool target.
V12 version/rules migration fallback, không dùng this patch để migrate.

### 4.3 Tối ưu allocation mà không làm yếu safety

MVP ưu tiên correctness: reconstruct canonical view, strict parse và
`decodeMMOFarm`/ValidateLoaded trên background worker, không block Draw;
server diff/verify cũng ngoài lock. Sau đối chứng mới chuyển canonical
scanner/span/COW chunks hoặc typed dirty set, vẫn kiểm against full
projection oracle. Render invalidation dựa exact before/after fields keys/
geometry (objects/terrain/pen/surface resources), không dựa command kind
hay revision đơn thuần; XP/receipt cosmetic once, giữ visual caches hợp
lệ, không giữ mutable arrays giữa state snapshots. Nếu cache validity
không chứng minh, dùng full install. Hết budget: receipt-only + gzip.
Không hứa patch <1ms khi full validation chưa được đo.

## 5. Lifecycle, delivery, race và apply

- Server reader chỉ parse/check envelope, monotonic op_seq, rate limit,
  enqueue bounded worker job; không SQL inline ở read loop/tick.
  One account/farm gate như HTTP, dùng **cùng** rate bucket 8/sec burst12
  (không tạo loophole bằng hai transport), revalidate persisted auth,
  owner/mode/lease chính xác trước operation/impact. Stop/Move giữ ưu tiên
  input, no local prediction authority; request chạy sau Stop accepted
  có thể đến trễ, server LockTool kiểm actual pos/revision lúc admit.
- Một client writer: movement mailbox/latest seq riêng, action ordered
  FIFO có tối đa một operation inflight; physical release queued chỉ khi
  ARM của chính lease thành công; tap/cancel/release/timeout giữ tracker
  semantics cũ. Không gửi một operation trên HTTP và WS cùng lúc. HTTP
  fallback chỉ trước dispatch hoặc status sau ambiguity/reconnect.
- Một server writer/socket: latest-only pose buffer 1 (thay pose cũ
  được); reliable FIFO count≤16, total≤256 KiB, mỗi JSON event ≤128 KiB,
  receipt decoded ≤64 KiB, patch JSON ≤64 KiB. Client move message vẫn
  ≤256B, action request ≤4KiB inner + bounded envelope ≤6KiB; text only,
  read limit per negotiated version và per-discriminator, compression
  disabled v3 initial, strict decode/one object. Bound queue bytes global,
  worker max canonical snapshot 16 MiB; initial global two diff workers
  và max64 MiB retained before+after buffers, no unbounded tasks; nếu
  không thể reserve budget thì receipt-only. Release gates trước enqueue
  hoặc socket write. Writer fair (max 4 reliable events liên tiếp rồi nếu
  có pose gửi pose). Write deadline như cũ; queue đầy hoặc peer không đọc
  => close fail-closed, không silently drop commit, immutable receipt
  bền vững lại truy vấn qua owner status. Client reliable inbox tương
  tự; overflow/gap đóng, không bỏ qua trái phép để tiếp tục.
- `runToolWorker` nhận ActionCompletion only after account/farm locks
  released; route by authenticated farm+generation+owner+session and
  exact current socket pointer, revalidate token; capture v3 capability
  tại ARM nhưng resolve receiver lần cuối ở dispatch. Không fan-out qua
  room hoặc gửi nhầm replacement socket. Nếu mất socket/lease sau commit:
  receipt vẫn durable; không gửi delta khác generation; status replay.
- Event sequence strict ordered per socket, duplicate byte-identical có
  thể ignore đã-consumed; same sequence khác bytes/gap/reordered =>
  protocol fault -> reconnect/status. Pose tick/ACK/generation checks
  hiện hành giữ riêng. Commit có thể đến trước RELEASE ACK bởi workers:
  client chấp nhận final event chỉ khi exact UUID+intent hash+generation,
  có receipt đã verify, đang armed/releasing/scheduled/reconciling hoặc
  pending original; invalidate op callback serial, không regress phase
  bởi ACK đến sau. Nếu một commit arrives sau explicit cancel/replace
  và không đủ scope thì status/read, không resurrect intent. Receipt
  replay from HTTP on reconnect retains byte-exact result and same ID.
- **Apply on Update atomically** after background validation: check owner/
  account/farm, session epoch, exact socket/generation, registry/projection
  version, outstanding intent, immutable base snapshot identity/hash,
  `loaded.Farm.Revision == base_revision`, `revision == base+1`, and
  acknowledged/observed floor ≤ result_revision. If pose/checkpoint/read
  already newer, don't install old delta: receipt floor retained, full read
  at least revision. If current validated snapshot already includes receipt,
  ConfirmRead only with verified owner/current floor, never reapply patch
  or duplicate visual. Need check no partial state/install during other
  mutation or mode transition. Validate detached candidate with existing
  actual projection rules, cursor, version, no forged economy, exact
  result hash; set `g.loaded.Farm` metadata+Snapshot and preview only after
  complete success. Update with exact before/after render invalidation,
  then ConfirmRead/commitCadenceFeel once for exact receipt ID+rev.
  Receipt floor is authoritative even if delta missing; malformed/digest
  mismatch keeps prior snapshot, uses fresh full GET (do not conditional
  reuse uncertain token). Existing conditional view token invalidated on
  install; new token only issued by proven server path. No local produce.
- Movement may have newer private pose/rev before delta arrives. Do not
  promote private predicted feet to authoritative pose or use delta to
  open StoppedWitness/action gate. Keep current #119 checkpoint
  presentation/neutral/freshness, rebind prediction only under existing
  verified pair; P1.3 is separate. Delta's Player is durable checkpoint/
  committed pose, current movement DTO remains authoritative for reach.

## 6. Tests and acceptance matrix

1. Codec unit/property: random valid V12 states, deterministic result
   `apply(diff(project(before),project(after)),project(before)) ==
   project(after)` under canonical hash, every tool, catch-up 0/1/720min/
   >max fallback, omitted/zero/null, max uint64 IDs, Fields upsert/delete,
   Objects add/remove/reorder/herd, bag stack split/slot removal/full,
   water charge/hoe targets, XP/trees/wood/resource respawn with required
   route, hive, warehouse/silo, market/order/dawn shipment payout, processing,
   forestry, registry/schema migration/unknown keys/duplicate/case aliases,
   fishing seed projection unchanged. Patch size overflow and time/memory
   budget -> receipt-only, no partial patch. Compare full authoritative
   projected snapshot after every successful action; not merely receipt.
2. PG real transaction tests: successful UUID once, duplicate/replay
   byte-exact, conflicting payload/base, cross-owner/farm/token, stale
   revision, busy/cooldown, invalid ARM proof, cancel-before-ARM tombstone,
   cancel-before/after-impact, worker claim race; failed DB commit no delta,
   ambiguous commit after DB success -> status replay once, crash/restart
   retains receipt. Test candidate after `CommitFarmPose` respawns geometry
   and route; geometry failure fail closed. 300 rejects same lease no
   tombstone (P1.1 preserved).
3. Real authenticated WS/TCP 2 farms + PG, 50/100 clients: old server/
   old client, v2/v3 simultaneous, wrong/malformed negotiation, event
   before release ACK, late duplicate ACK/commit, wrong generation/scope,
   loss during ARM/release/status/impact/receipt dispatch, client/worker
   disconnect/queue full, drop/duplicate/reorder (fault proxy), verify
   no private data leaks. Slow farm A commit/queue must not change B pose
   tick/cadence; flood rate shares HTTP and WS. Restart/re-login/refreshed
   token status replay, exact old socket cannot cancel new generation.
4. Native Windows actual game: valid harvest/crop sow/water charge/cancel,
   repeated illegal click then WASD, first frame after delta install,
   checkpoint while held movement, stop for E/F, no double VFX/XP,
   reconnect/retry status; same fixture actual hardware and all renderer
   regressions/pano parity. Test V1/v2 default unchanged. Compare full
   successful action click→ready and p95/p99 frame/1% low, not reject
   number as harvest latency. Per-action network bytes include payload,
   ACK, release, commit, HTTP fallback/gzip and WS/TLS overhead; p50/p95
   + fallback rate separately, report both ordinary state and 1-minute/
   12h catch-up. Measure server commit→event, diff CPU/alloc, held farm lock
   p95, client decode/validate off-thread CPU, Update install spike, GC.
5. Exact tree CI Windows + race + native gameplay + adversarial timing;
   before/after same branch/test config, no private fixtures in repo.
   Protocol rollout dev-only default OFF, explicit canary two clients,
   then 50/100 mix; rollback disable v3 and allow HTTP status/full GET,
   no DB migration or lost receipts. No stable 60 FPS or <1KB claim without
   these measurements and target-device evidence.

## 7. Chia lane triển khai khi Dot-On duyệt

- V3-A protocol+negotiation, strict encoder/decoder & golden/differential
  tests; no mutation. V3-B transport reliable queues, shared rate/admission/
  auth and worker completion routing, real TCP tests.
- V3-C server projected before/after capture/codec/oracle and PG proofs;
  no renderer. V3-D client tracker/apply worker + receipt validation
  and existing fallback, delta disabled until C oracle passes.
- V3-E desktop presentation, cache dirty chunks and native A/B,
  after validated atomic install API. Dot-On integrates gates and rollout;
  independent reviewer for receipt/auth/privacy.
- Deliver ACK/receipt-only first under negotiated OFF/default, then
  delta codec with forced full fallback, enable only when parity/bench
  pass. Buffer/hold-to-chain later; auth_bind and prediction rebind separate.

Project skill reference: `.agents/skills/ebitengine-game/references/networking.md`
(private authorized view before serialization, baseline+resync, bounded queues,
one writer, no blocking Update, idempotent completion) and save-systems
(defensive validate, exact durable state, crash-safe persistence).
