# Kế hoạch Tối ưu & Nâng cấp Trải nghiệm Cozy Farm MMO (`plan-optimize-mmo.md`)

> **Đối tượng đọc tài liệu này**: Các AI Coding Agent và kỹ sư phát triển nhánh `main-mmo` của `cozy-farm-golang`.
> **Mục tiêu cốt lõi**: Thoát khỏi các bẫy phòng thủ quá mức, các nút thắt hiệu năng `O(snapshot_size)` và các rào cản UX cứng nhắc của giai đoạn prototype M1/M2/M3; biến Cozy Farm MMO thành một game nông trại **mượt ở 60 FPS ổn định, phản hồi đầu vào tức thì (`<20 ms`), thân thiện với người chơi trên cả những nông trại lớn (>5.600 ô ruộng, >1.100 vật thể)**, trong khi **giữ nguyên tính toàn vẹn Server-Authoritative**.

---

## 0. Ràng buộc Bắt buộc cho AI Agent (Đọc kỹ trước khi sửa bất kỳ dòng code nào)

Mọi AI agent thực thi kế hoạch này **PHẢI** tuân thủ tuyệt đối các quy tắc từ `AGENTS.md` và `DESIGN_ENV.md`:

1. **Ranh giới dự án & dữ liệu người dùng**:
   - Đây là bản port Go/Ebitengine độc lập. **TUYỆT ĐỐI KHÔNG** sửa mã nguồn bản Odin gốc, không ghi đè file `cozy_farm.exe` đang dùng của chủ dự án ở thư mục gốc khi chưa được phép, không tự đọc/khám phá file save cá nhân offline của người dùng, không đưa sprite bản quyền riêng hoặc thông tin nhạy cảm vào Git, và không tự thêm Git remote.
   - **KHÔNG** chạy `go test` mang tính ghi/xoá lên cơ sở dữ liệu PostgreSQL thật của người chơi (`cozyfarm_mmo_dev`). Các test tích hợp Postgres phải dùng DB/schema tạm thời tách biệt (`COZYFARM_MMO_TEST_DSN`) hoặc transaction rollback không phá dữ liệu.
2. **Kiến trúc tách lớp**:
   - Giữ `internal/farm` và `internal/world/river` **thuần deterministic**, hoàn toàn độc lập với Ebitengine rendering, đọc phím/chuột, mạng HTTP/WS và SQL I/O.
   - Mọi quy tắc di chuyển mới (đi 8 hướng, lách góc `MoveWithDetour`, `Shift` chạy nhanh) phải viết một lần ở tầng `internal/world/river` để cả `internal/mmo/prediction` (client) và `internal/mmo/farmservice` (server) gọi chung 1 hàm toán học duy nhất.
3. **Quy tắc Môi trường 2D (`DESIGN_ENV.md`)**:
   - Nếu đụng tới tilemap, terrain, y-sort hoặc đặt vật thể: phải đọc `DESIGN_ENV.md` trước, không đoán ID/tọa độ tile, giữ origin ở chân vật thể cho y-sort, collision chỉ bao phần gốc, filter pixel-art là `nearest`.
4. **Tra cứu & Ghi nhận Project-Local Skills (`.agents/skills/`)**:
   - Trước khi code và khi nghiệm thu từng Phase, agent **PHẢI** đọc `SKILL.md` tương ứng trong `.agents/skills/` và ghi lại quy tắc cụ thể đã áp dụng vào báo cáo hoàn thành:
     - `.agents/skills/performance-optimization/SKILL.md`: Quy trình *budget (`16.67 ms` @ 60 FPS) → đo VSync-off → tách thời gian chờ mạng khỏi thời gian CPU/GPU → sửa nút thắt lớn nhất → triệt tiêu cấp phát mỗi frame → đo lại ≥3 lần*.
     - `.agents/skills/ebitengine-game/SKILL.md`: Hợp đồng `Update()` (60 TPS cố định, đọc input edge 1 lần/tick) vs `Draw()` (chỉ vẽ, không thay đổi state/consume input), tái sử dụng buffer/offscreen, chạy `scripts/check_ebitengine.py`.
     - `.agents/skills/input-systems/SKILL.md`: Tách `Actions` theo ý định (`intent`) khỏi phím vật lý, phân biệt `edge` vs `held`, radial deadzone, và **Action Buffer (`0.12–0.15s`)** cho thao tác bấm sớm.
     - `.agents/skills/camera-systems/SKILL.md`: Làm mượt độc lập tốc độ khung hình bằng `1 - exp(-rate * dt)` (hoặc bộ lọc thông thấp bậc hai có bước thời gian cố định), và **clamp khung nhìn hiển thị thực tế (view bounds trừ vùng HUD che khuất)** thay vì clamp tâm camera.
     - `.agents/skills/game-feel/SKILL.md` & `.agents/skills/game-ui-ux/SKILL.md`: Tách phản hồi dự đoán (pose vung/gồng) khỏi phản hồi xác nhận (hạt thu hoạch, âm thanh trúng đích), khử nhân bản khi replay/resync; quản lý màn hình dạng ngăn xếp (`modal stack`), không để phím `Esc` thoát thẳng phiên chơi không cảnh báo.
5. **Kiểm thử bản build Windows thực tế**:
   - Mọi Phase khi kết thúc phải build `cmd/cozyfarm` ra một thư mục cô lập trong `%TEMP%` và chạy kiểm tra entry point thực tế (`--river-content-check`, `--river-check`). Không bao giờ mô tả test giả lập phím hay ảnh chụp màn hình là đã test tay cầm vật lý.
6. **Môi trường Shell trên Windows**:
   - Nếu chạy trên Windows PowerShell 5.1, không dùng toán tử `&&` hay tiện ích POSIX (`grep`, `rm -rf`, `head`); dùng `;` kèm kiểm tra `$LASTEXITCODE` và cmdlet PowerShell.

---

## 1. Bức tranh Hiện trạng & Ngân sách Mục tiêu (Baseline vs Target Budgets)

Các số liệu baseline dưới đây được đo thực nghiệm trên một nông trại lớn thực tế ở nhánh `main-mmo` (**5.624 ô ruộng**, trong đó 5.619 ô có cây, **1.185 vật thể**, kích thước snapshot JSON **`636.849 bytes (~637 KB)`**, độ phân giải `1280×720`, loopback `127.0.0.1`):

| Chỉ số đo lường | Hiện trạng (`main-mmo`) | Mục tiêu sau tối ưu | Nguyên nhân gốc rễ hiện tại |
| :--- | :--- | :--- | :--- |
| **Thời gian khóa nhân vật cho 1 nhát thu hoạch hợp lệ** | **`376 ms`** (RAM DB) / **`480–650 ms`** (Postgres) | **`≤ 150–180 ms`** (khớp nhịp vung 8 tick = `133 ms`, nối chuỗi liên hoàn không nghỉ) | Ngủ mù `≥250 ms` chờ HTTP `/status` + tải lại full `637 KB` `GET /farm` + `GET /me` sau mỗi nhát |
| **Thời gian đơ cứng khi click nhầm ô xa `>64px` / ô trống / hồi chiêu** | **`1.100 – 1.300 ms`** (liệt di chuyển & công cụ) | **`0 ms`** (từ chối mềm tại chỗ, đi tiếp ngay lập tức) | Client không pre-check, đẩy lỗi `4xx` vào `CadenceUnresolved` ngủ 1s + gọi `/status` + `/cancel` + tải lại `637 KB` |
| **Độ trễ từ lúc bấm `WASD` tới lúc gói đi lên dây mạng** | **`0 – 50 ms`** (mất hẳn phím nhấp `<50 ms`) | **`< 1 ms`** (gửi ngay ở sườn phím, giới hạn tốc độ 20 Hz) | `FarmSocket.writeLoop` ngủ trên `time.Ticker(50ms)` không có kênh đánh thức `wakeup` |
| **Client-side prediction khi giữ `WASD` đi đường dài `>28s`** | **Tắt ngầm vĩnh viễn** cho tới khi buông hết phím (tụt về lag 100 ms / 10 Hz) | **Hoạt động liên tục 100% thời gian** | Checkpoint 28s tăng `Revision` → `Predictor.Reset()` đặt `needNeutral = true` đòi buông vật lý mọi phím |
| **Nhấp nháy gợi ý `E`/`F` & trượt phím tương tác khi đứng yên** | Xảy ra mỗi **500 ms** (`1.3%` ở localhost, **`15–30%`** trên mạng RTT 40–80 ms) | **`0%`** (ổn định tuyệt đối khi đứng yên) | Idle keepalive `Stop` mỗi 500 ms tự tăng `seq`, làm `pose.AckSeq < sent` → `StoppedWitness() == false` |
| **Băng thông tải về cho 100 nhát thu hoạch liên tiếp** | **`~63,7 MB`** (`100 × 637 KB` JSON thô) | **`~25 – 35 KB`** (`100 × ~280 B` WS delta, giảm **~2.000 lần**) | Không có WS push receipt/delta, không bật `gzip` trên HTTP snapshot |
| **Dữ liệu Postgres đọc/ghi cho mỗi lần tra cứu receipt hoặc checkpoint vị trí** | Đọc/ghi **`637 KB` TOAST** mỗi lần | **`< 1 KB`** (tra bảng receipt trước; tách lưu vị trí nhẹ) | `SELECT snapshot ... FOR UPDATE` chạy trước khi kiểm tra `farm_command_receipts`; checkpoint ghi đè cả cục JSON |
| **Spike `Draw()` ngay frame sau khi đồng bộ snapshot** | **`14,37 ms`** (gấp 5× bình thường `2,85 ms`, sát ngưỡng rớt 60 FPS) | **`≤ 3,5 ms`** (không còn spike) | `installMMOSnapshot` xoá trắng `penPathCache`, `hiveBees`, `animalHeadings` dù bố cục chuồng không đổi |
| **Cấp phát bộ nhớ (GC allocations) mỗi frame khi đứng yên** | **`26,0 KB/frame` · `272 allocs/frame`** (~16.300 allocs/s) + copy nhiều lần mảng `grid` **`204,8 KB`** | **`< 2 KB/frame` · `< 25 allocs/frame`**, **`0`** lần copy mảng `204,8 KB` | `State` nhúng trực tiếp `grid [25600]int` truyền theo giá trị; tạo slice + closure mỗi frame trong `drawFarmSceneCropQueue` |
| **Phiên chơi liên tục > 15 phút** | **Bị cưỡng bức ngắt WebSocket**, hiện màn hình kết nối lại + tải lại `637 KB` | **Chơi xuyên suốt nhiều giờ không ngắt kết nối** | `AccessTTL = 15m`, client không chủ động refresh sớm, server đóng thẳng WS khi token cũ hết hạn |

---

## 2. Mười Bẫy & Sai lầm Kỹ thuật Cũ Phải Thoát Khỏi (Anti-Patterns to Eliminate)

AI agent khi sửa code **TUYỆT ĐỐI KHÔNG** duy trì hoặc tái tạo 10 mô thức cũ sau đây:

1. **Bẫy 1 — "Mọi lỗi HTTP công cụ đều coi là trạng thái bất định (`CadenceUnresolved`)"**:
   - *Sai lầm cũ*: Khi `/arm` trả về `400 INVALID_ACTION`, `409 BAG_FULL`, hay `409 ACTION_COOLDOWN`, client chắc chắn biết server **chưa hề tạo giao dịch**, nhưng `finishCadence` lại đưa vào `t.Fail()`, phạt người chơi đứng im 1 giây, rồi bắn thêm `/status` + `/cancel` + `GET /farm`. Tệ hơn, mỗi cú `/cancel` không có lệnh treo lại **đốt mất 1 trong 256 slot tombstone không bao giờ thu hồi** của phiên kết nối (`ErrActionLeaseExhausted`)!
   - *Nguyên tắc mới*: Tách bạch **Lỗi Từ chối Xác định (`Deterministic Rejection`: 400, 403, 409 cooldown/bag/invalid)** với **Lỗi Mạng Bất định (`Transport Ambiguity`: timeout, EOF, 502/503)**. Lỗi từ chối xác định trên `/arm` phải giải phóng nhân vật ngay trong cùng tick (`0 ms` phạt), chỉ hiện thông báo nhẹ trên HUD, không gọi `/cancel`, không reload snapshot.
2. **Bẫy 2 — "Huỷ gồng công cụ (`Cancel`) cũng bắt tải lại toàn bộ nông trại 637 KB"**:
   - *Sai lầm cũ*: Trong `internal/mmo/client/cadence.go`, khi nhận `ActionCancelled` hoặc `ActionNotPending` với `ack.Revision == baseRevision`, hàm `Accept` vẫn trả `read = true`, ép tải lại 637 KB dù trạng thái server không đổi 1 byte nào.
   - *Nguyên tắc mới*: Nếu kết quả là `cancelled` / `not_pending` và `ack.Revision == g.lastRevision`, chỉ dọn trạng thái `Tracker` về `Idle` tại chỗ (`read = false`).
3. **Bẫy 3 — "Dùng HTTP Request/Response rời rạc + Polling ngủ mù cho hành động thời gian thực 133 ms"**:
   - *Sai lầm cũ*: Đã mở sẵn kết nối persistent WebSocket (`FarmSocket` trên `TCP_NODELAY`), nhưng mỗi cú vung cuốc `67–133 ms` lại mở vòng lặp HTTP rời rạc, mỗi request chạy lại 6 câu SQL xác thực, rồi client ngủ `max(250ms, impact+100ms)` mới hỏi `/status`.
   - *Nguyên tắc mới*: **Kiến trúc Single Persistent Game-Socket trên vỏ WebSocket**. Sau khi đăng nhập và tải snapshot ban đầu (có nén `gzip`), toàn bộ luồng thời gian thực trên nông trại (di chuyển, `arm`/`release`/`cancel`, nhận `ack` + `delta`) chạy song công trực tiếp trên `FarmSocket`. Giữ các route HTTP `/api/v1/farm/action/*` làm đường dự phòng (fallback/recovery) để tương thích ngược 100% với bộ test M2 hiện có.
4. **Bẫy 4 — "Đồng bộ sau thao tác bằng cách tải lại toàn bộ thế giới"**:
   - *Sai lầm cũ*: Thu hoạch 1 củ cà rốt → tải lại 5.624 ô đất + 1.185 vật thể (`637 KB`) + chạy BFS 25.600 ô.
   - *Nguyên tắc mới*: Server tính sẵn **Delta gói nhỏ (~200–400 bytes)** ngay lúc commit trong `commitDueAction` và đẩy qua `FarmSocket`. Client áp delta lên bản sao `r.State` hiện tại, kiểm chứng `revision == prev + 1`, đánh dấu bẩn đúng 1 soil chunk `32×32` cần vẽ lại. Chỉ tải lại snapshot đầy đủ khi phát hiện hổng chuỗi `revision`.
5. **Bẫy 5 — "Đòi người chơi buông tay khỏi bàn phím (`needNeutral`) sau các sự kiện hệ thống định kỳ"**:
   - *Sai lầm cũ*: Mốc lưu vị trí ngầm mỗi 28s hoặc đồng bộ phút UTC làm tăng `Revision`, khiến `Predictor` gọi `Reset()` và khoá dự đoán cho tới khi `PhysicalNeutral == true`. Người chơi đang giữ phím đi thẳng tự nhiên thấy nhân vật khựng và trễ 100 ms.
   - *Nguyên tắc mới*: `needNeutral` chỉ được phép bật khi **đổi phiên/mất kết nối/dịch chuyển tức thời qua cổng (portal/login)** hoặc khi người chơi vừa thoát khỏi một modal UI chặn phím. Nếu cùng `Generation`, cùng `Session`, không đổi hình học va chạm quanh chân nhân vật, `Predictor` phải **rebind mượt (`RebindRevision`)** mà không ngắt mạch bước chân đang giữ.
6. **Bẫy 6 — "Nhồi chung Heartbeat giữ kết nối với Bộ đếm Sequence di chuyển"**:
   - *Sai lầm cũ*: Lặp lại gói `MoveRequest{Direction: "stop", Seq: sent+1}` mỗi 500 ms để giữ kết nối sống, vô tình tự phá điều kiện `pose.AckSeq == sent` của `StoppedWitness()`.
   - *Nguyên tắc mới*: Khi `sentDirection == DirectionStop` và `pose.AckSeq >= stopAckFloor`, **dừng gửi thêm `MoveRequest` mang `seq` mới**. Việc giữ sống lease 30s đã có ping/pong hoặc gói `heartbeat` riêng không làm tăng `seq` di chuyển.
7. **Bẫy 7 — "Đọc và khoá cột `snapshot` 637 KB trong Postgres trước khi kiểm tra Idempotency Receipt"**:
   - *Sai lầm cũ*: `SELECT ... snapshot FROM farms ... FOR UPDATE` luôn chạy đầu tiên trong `storage.Postgres.apply`, khiến mọi cú probe `/arm` (vốn luôn rollback), `/status`, và retry đều kéo 637 KB từ TOAST lên RAM Go và chạy `json.Valid`.
   - *Nguyên tắc mới*: Kiểm tra quyền sở hữu + metadata nhẹ (`revision, schema_version, last_simulated_at, next_action_not_before`) và bảng `farm_command_receipts` **trước**; chỉ đọc cột `snapshot` khi thực sự chuẩn bị chạy `mutate` ghi dữ liệu mới.
8. **Bẫy 8 — "Chạy lại BFS 25.600 ô (`s.Routes()`) cho các thao tác không hề chạm vào vật cản"**:
   - *Sai lầm cũ*: Gieo hạt, tưới nước, thu hoạch, cuốc đất đều gọi `Validate()` → `Routes()` quét BFS toàn bản đồ 3 lần/nhát.
   - *Nguyên tắc mới*: Chỉ tính lại `Routes()` khi tập vật thể/địa hình cản đường thay đổi (`structureEpoch` tăng: xây dựng, dọn cây/đá, đặt rào, tải file lần đầu).
9. **Bẫy 9 — "`accountGates.tryAcquire` trả `503 UNAVAILABLE` ngay ở 0 ms khi đụng tác vụ nền của chính tài khoản đó"**:
   - *Sai lầm cũ*: Poll nền `FarmView` mỗi 20s hoặc worker `ImpactGate` vừa chạm nhẹ vào thao tác của người chơi là trả lỗi `503` ngay lập tức, gây thông báo lỗi giả và chớp trạng thái.
   - *Nguyên tắc mới*: Tách quyền đọc nhẹ khỏi khoá ghi độc quyền, hoặc cho phép chờ có giới hạn rất ngắn (`bounded wait 80–120 ms` theo `ctx`) với luồng của cùng 1 tài khoản trước khi từ chối `503`.
10. **Bẫy 10 — "Sao chép giá trị `r.State` nặng 205 KB trên đường nóng 60 FPS & Đặt `Esc` làm nút Đăng xuất tức thì"**:
    - *Sai lầm cũ*: Truyền/copy `*s` (`sizeof(r.State) > 205 KB` do mảng `grid [25600]int`) nhiều lần mỗi frame trong `Draw()`, và gọi `startLogout()` ngay khi bấm `Esc` lúc không mở bảng nào.
    - *Nguyên tắc mới*: Biến `grid` thành con trỏ Copy-on-Write (`*[Size]int`), cấm cấp phát động trên đường vẽ 60 FPS, và `Esc` ở màn hình chính chỉ mở/đóng hộp thoại Hệ thống/Xác nhận đăng xuất.

---

## 3. Thiết kế Giao thức Mở rộng: Single Persistent `FarmSocket` & Delta Push

### 3.1. Vì sao chọn "Game Socket trên nền WebSocket (`TCP_NODELAY`)" thay vì tách port Raw TCP riêng?
- Dự án dùng `github.com/coder/websocket` trên `net.TCPConn` của Go (mặc định đã bật **`TCP_NODELAY = true`**, không bị trễ Nagle). Chênh lệch framing giữa WebSocket và Raw TCP chỉ là **2–10 bytes (~0.01 ms)**, trong khi giữ WebSocket bảo toàn được:
  1. Khả năng build bản Web (`GOOS=js GOARCH=wasm`, xem `build-web.ps1` và `docs/web-build.md`) vì trình duyệt cấm Raw TCP.
  2. Đi chung cổng HTTPS `443`, xuyên qua reverse proxy/TLS/firewall dễ dàng khi mở rộng ra ngoài loopback sau này.
  3. Tương thích ngược toàn bộ hạ tầng test `httptest` và `NewCadenceTownHTTP` hiện có.

### 3.2. Phân vai rõ ràng giữa HTTP và `FarmSocket` WebSocket
- **HTTP chỉ đảm nhiệm vòng đời phiên & đồng bộ lớn**:
  - `POST /api/v1/auth/{register,login,refresh,logout}`
  - `GET /api/v1/farm`: Hỗ trợ `Accept-Encoding: gzip` (nén snapshot 637 KB xuống ~38–50 KB) và conditional header `X-Cozy-Farm-View` để trả `304` / envelope rỗng khi không đổi.
  - Các endpoint `POST /api/v1/farm/action/{arm,release,status,cancel}` và `POST /api/v1/farm/commands` **vẫn giữ nguyên hoạt động** cho các test cũ, chế độ town/journal/indoor và cho bước phục hồi receipt sau khi đứt mạng (`reconnect status probe`).
- **`FarmSocket` (`GET /api/v1/farm/ws`) đảm nhiệm 100% vòng lặp chơi thời gian thực trên Farm**:
  - Đàm phán subprotocol mới `cozyfarm.farm.v3` (vẫn giữ hỗ trợ `cozyfarm.movement.v2` và V1 cho client cũ).
  - Trên `cozyfarm.farm.v3`, kết nối song công truyền các loại khung tin JSON gọn (hoặc nén/binary nếu mở rộng sau này):

#### Luồng Client → Server trên `FarmSocket`:
1. **`move`** (mở rộng hỗ trợ 8 hướng + cờ `sprint`):
   ```json
   {"type":"move","seq":42,"direction":"up_right","sprint":true}
   ```
   *(Các giá trị `direction`: `up`, `down`, `left`, `right`, `up_left`, `up_right`, `down_left`, `down_right`, `stop`; trên subprotocol cũ chỉ chấp nhận 4 hướng + `stop` như cũ).*
2. **`tool_action`** (gửi trực tiếp `arm` / `release` / `cancel` không tốn HTTP round-trip và không tốn 6 câu SQL auth lại):
   ```json
   {
     "type": "tool_action",
     "op": "arm",
     "request": {
       "request_id": "0195f3e0-...",
       "expected_revision": 30,
       "type": "harvest",
       "payload": {"row": 61, "col": 24}
     }
   }
   ```
3. **`auth_bind`** (xoay vòng access token mới trên chính socket đang sống trước mốc 15 phút mà không làm đứt `MovementLease`):
   ```json
   {"type":"auth_bind","access_token":"..."}
   ```

#### Luồng Server → Client trên `FarmSocket`:
1. **`farm_pose_v2`** (như hiện tại, 10 Hz khi di chuyển; khi đã đứng yên và client đã nhận ACK của `stop`, có thể giảm xuống nhịp keepalive nhẹ 2 Hz hoặc chỉ đẩy khi đổi `revision`/`server_tick` mốc mà vẫn đảm bảo `farmPoseFreshness`).
2. **`farm_action_ack`** (phản hồi tức thì `<2 ms` cho `arm`, `release`, `cancel`, hoặc báo lỗi từ chối xác định ngay trên socket):
   ```json
   {
     "type": "farm_action_ack",
     "request_id": "0195f3e0-...",
     "generation": 918273645,
     "phase": "armed",
     "revision": 30,
     "server_time": "2026-12-30T05:30:00.120Z"
   }
   ```
   Nếu bị từ chối xác định (ngoài tầm, túi đầy, đang cooldown):
   ```json
   {
     "type": "farm_action_reject",
     "request_id": "0195f3e0-...",
     "code": "ACTION_COOLDOWN",
     "retry_at": "2026-12-30T05:30:00.380Z"
   }
   ```
3. **`farm_action_delta`** (đẩy ngay lập tức từ worker `RunDueActions` ngay khoảnh khắc SQL commit thành công — **thay thế hoàn toàn `GET /api/v1/farm` 637 KB + `GET /api/v1/me`**):
   ```json
   {
     "type": "farm_action_delta",
     "request_id": "0195f3e0-...",
     "generation": 918273645,
     "base_revision": 30,
     "revision": 31,
     "last_simulated_at": "2026-12-30T05:30:00Z",
     "server_time": "2026-12-30T05:30:00.255Z",
     "retry_at": "2026-12-30T05:30:00.521Z",
     "receipt": { "...byte-exact committed receipt..." },
     "patch": {
       "player": {"x": 386.64, "y": 990.94},
       "coins": 98801500,
       "wood": 9777,
       "harvest": 1421,
       "total_xp": 74,
       "can_water": 99,
       "selected_crop": "wheat",
       "fields_upsert": [
         {"cell": "61,24", "plot": {"Tilth": true, "Moisture": 2}}
       ],
       "fields_delete": [],
       "objects_upsert": [],
       "objects_delete": [],
       "bag_upsert": [
         {"slot": 0, "item": "wheat", "count": 45}
       ]
     }
   }
   ```
   - **Quy tắc an toàn**: Client chỉ áp `farm_action_delta` nếu `g.lastRevision == delta.BaseRevision` và cùng `owner`/`farm`. Nếu `delta.BaseRevision != g.lastRevision` (ví dụ bị rớt gói hoặc vừa có catch-up ngầm xen vào), client tự động fallback gọi `GET /api/v1/farm` (nén `gzip`) để đồng bộ lại trạng thái chuẩn. Server vẫn là nguồn chân lý duy nhất.

---

## 4. Kế hoạch Thực thi Chi tiết theo 4 Phase

Mỗi Phase dưới đây được thiết kế độc lập, luôn giữ toàn bộ repo biên dịch sạch và pass test trước khi sang Phase tiếp theo.

---

### PHASE 1: Gỡ Bẫy Khựng Tức Thì, Hồi sinh Prediction/Socket & Triệt tiêu Spike Render
*(Không đổi schema DB, không đổi wire format hiện tại — giải quyết ngay ~80% cảm giác đơ và giật khung hình)*

#### Task 1.1 — Chặn sớm thao tác bất hợp lệ ở Client & Xử lý dứt khoát lỗi `4xx` không phạt 1.2s
- **File cần sửa**:
  - `internal/desktop/mmo_commands_native.go` (`newFarmCommand`, khoảng dòng `99–145`)
  - `internal/desktop/mmo_cadence_native.go` (`finishCadence`, `advanceCadence`, khoảng dòng `240–360`)
  - `internal/mmo/client/cadence.go` (`Tracker.Accept`, `Tracker.Fail`, khoảng dòng `360–510`)
  - `internal/mmo/client/farm_action_http.go` (phân loại mã lỗi trả về từ `protocol.ErrorEnvelope`)
- **Chi tiết kỹ thuật**:
  1. **Pre-check nhẹ tại Client trước khi gửi `/arm`**:
     - Dùng vị trí server/predicted hợp lệ và `g.preview.s` để kiểm tra nhanh: ô mục tiêu có nằm trong bản đồ không, khoảng cách tới tâm/cạnh ô có vượt ngưỡng cho phép cộng dung sai nhỏ (`64 px + 8 px` dung sai mạng cho field tool; `32 px + 8 px` cho `strike_surface`) không, công cụ có rõ ràng vô nghĩa không (ví dụ bấm `Thu hoạch` vào ô đất trống hoặc cây chưa chín, bấm `Gieo` khi hết sạch hạt đang chọn hoặc ô đã có cây, bấm `Tưới` khi bình `Can == 0`).
     - Nếu trượt pre-check: **không gửi request mạng**, phát phản hồi nhẹ trên HUD (`g.notice`) hoặc rung nhẹ con trỏ ô chọn, giữ nguyên khả năng di chuyển 100%.
  2. **Phân biệt `Reject` xác định với `Fail` bất định trong `client.Tracker`**:
     - Bổ sung phương thức `t.RejectArm(ticket, code, retryAt)` cho các lỗi HTTP xác định khi đang ở pha `arm`: `INVALID_ACTION`, `INVALID_REQUEST`, `BAG_FULL`, `INSUFFICIENT_ITEMS`, `ACTION_COOLDOWN`, `ACTION_BUSY`.
     - Khi `RejectArm` được gọi: đưa `Tracker` về thẳng trạng thái rảnh (`CadenceIdle`), lưu `cooldownUntil = retryAt` ở client để chặn bấm lặp trong vài chục ms còn lại, **không** chuyển sang `CadenceUnresolved`, **không** đặt `nextPoll = +1s`, **không** gọi `/cancel` (bảo toàn 256 slot tombstone!), và **không** gọi `startCadenceRead()`.
  3. **Bỏ tải lại 637 KB khi huỷ lệnh (`Cancel` / `NotPending`)**:
     - Trong `Tracker.Accept`, khi nhận `FarmActionAck` có `Phase` là `ActionCancelled` hoặc `ActionNotPending` và `ack.Revision == expectedRevision`: reset tracker về `Idle` và trả `read = false` thay vì `read = true`.

#### Task 1.2 — Đánh thức tức thì `FarmSocket.writeLoop` (`0 ms` trễ sườn phím) & Chấm dứt nhấp nháy `StoppedWitness()`
- **File cần sửa**:
  - `internal/mmo/client/farm_movement.go` (`FarmSocket`, `SetDirectionWithIntent`, `writeLoop`, `StoppedWitness`, khoảng dòng `40–130` và `310–450`)
- **Chi tiết kỹ thuật**:
  1. Thêm kênh `wake chan struct{}` (buffer `1`) vào `FarmSocket`.
  2. Trong `SetDirectionWithIntent`, nếu hướng `d != s.desired` (có sườn thay đổi hướng thực sự, ví dụ nhấn phím hoặc nhả phím về `stop`): ghi `s.desired = d` (cùng thông tin cạnh sườn cho tap ngắn `<50 ms` để không bị ghi đè mất bước vừa dự đoán) rồi `select { case s.wake <- struct{}{}: default: }`.
  3. Trong `writeLoop`:
     - Tách bộ giới hạn tốc độ gửi (`minInterval = 50ms`, tức tối đa 20 gói/giây đúng ngân sách server) khỏi thời điểm đánh thức.
     - Nếu `now.Sub(lastMoveWrite) >= farmInputInterval`, gói tin đổi hướng đầu tiên được **bắn đi ngay lập tức (`0 ms` chờ)** thay vì đợi nhịp `tick.C` tiếp theo! Nếu vừa gửi cách đây `<50 ms`, hẹn `time.Timer` đúng phần thời gian còn thiếu (`farmInputInterval - elapsed`) để gửi ngay ở mốc hợp lệ sớm nhất.
  4. **Sửa dứt điểm lỗi nhấp nháy `StoppedWitness()` mỗi 500 ms**:
     - Khi `s.desired == protocol.DirectionStop` và `s.sentDirection == protocol.DirectionStop` và `s.pose.AckSeq >= s.stopAckFloor`: **KHÔNG gửi lặp gói `MoveRequest{Direction: "stop", Seq: seq+1}` mỗi 500 ms nữa!**
     - Kết nối vẫn hoàn toàn tươi sống vì server `writeFarmFrames` đã gửi `farm_pose` 10 Hz và chạy `conn.Ping` + `TouchMovement(s.lease)` định kỳ (xem `internal/mmo/server/farm_http.go:559`). Nếu cần client chủ động giữ sống thêm, dùng WebSocket `Ping` frame (không tăng `s.sent`), nhờ đó `s.pose.AckSeq == s.sent` giữ nguyên `true` 100% thời gian đứng yên — gợi ý `E`/`F` hết nháy và bấm `E`/`F`/`B`/`F6` ăn ngay 100%.

#### Task 1.3 — Giữ `Predictor` sống xuyên suốt mốc Checkpoint 28s & Đồng bộ phút UTC
- **File cần sửa**:
  - `internal/mmo/prediction/prediction.go` (`Scope`, `Predictor.expect`, `Predictor.Observe`, khoảng dòng `160–310`)
  - `internal/desktop/mmo_farm_prediction_native.go`
  - `internal/desktop/mmo_native.go` (không chặn phím di chuyển khi chỉ đang chạy `m.reading` đồng bộ nền)
- **Chi tiết kỹ thuật**:
  1. Bổ sung cơ chế **`RebindRevision(newRevision int64, sweep Sweep)`** cho `Predictor`:
     - Khi `Scope.AccountID`, `Scope.FarmID`, `Scope.SessionID`, `Scope.Connection`, `Scope.Generation` **giữ nguyên**, chỉ có `Revision` tăng lên (do checkpoint vị trí 28s hoặc đồng bộ phút UTC):
     - Kiểm tra xem quỹ đạo dự đoán hiện tại (`anchor.Position` → `sim` và các `history` step chưa ACK) có còn hợp lệ hình học với hàm `sweep` của state mới không.
     - Nếu vẫn hợp lệ (99,99% trường hợp khi đi bộ trên đường/ruộng): cập nhật `p.scope.Revision = newRevision` tại chỗ, **KHÔNG gọi `Reset()`**, **KHÔNG bật `needNeutral = true`**, giữ nguyên vận tốc và nội suy mượt.
     - Chỉ khi bước dự đoán va phải vật cản vừa mới mọc ra ở `Revision` mới thì mới snap mềm về `anchor.Position` (dùng `correction` offset giảm dần trong `80–100 ms`), nhưng vẫn **không** bắt người chơi phải buông phím vật lý (`needNeutral = false`).
  2. Khi client nhận thấy `pose.Revision > g.lastRevision` lúc đang đi bộ (do checkpoint 28s): tải đồng bộ nền (`backgroundRevisionSync`) **không được khoá `WASD` trên `FarmSocket`** như một modal blocking.

#### Task 1.4 — Khử Spike `Draw()` `14,37 ms` & Xoá bỏ Copy `205 KB` / Allocations mỗi Frame
- **File cần sửa**:
  - `internal/world/river/land.go` (cấu trúc `State`, `grid`, các chỗ sửa `s.grid[...]`)
  - `internal/desktop/mmo_native.go` (`installMMOSnapshot`, dòng `537–543`)
  - `internal/desktop/river_farm_depth.go` (`drawFarmSceneCropQueue`)
  - `internal/desktop/mmo_refill_native.go` (`drawMMORefillHint`)
  - `internal/desktop/mmo_town_presentation_native.go` (`mmoTownProjection`)
- **Chi tiết kỹ thuật**:
  1. **Chuyển `State.grid` sang Copy-on-Write (`grid *[Size]int`)**:
     - Thay `grid [Size]int` (`204.800 bytes` trên 64-bit) bằng con trỏ `grid *[Size]int` kèm helper nội bộ `ensureGridWritable()` (chỉ clone mảng khi `Routes()` hoặc thao tác sửa bảng định tuyến thực sự ghi vào `grid`, hoặc dùng `gridShared bool`).
     - Hiệu quả tức thì: `sizeof(r.State)` giảm từ **~205 KB xuống < 1,5 KB**. Mọi lệnh `saved := *s` trong `withPresentation`, `mmoCamera()`, `drawMMORefillHint`, `mmoTownProjection` giảm chi phí copy từ 410 KB/lần xuống gần bằng `0`!
  2. **Giữ ấm Cache Render qua các lần cập nhật Snapshot cùng bố cục**:
     - Trong `installMMOSnapshot`: tính một dấu vân tay hình học chuồng trại/tổ ong nhanh (`enclosureLayoutHash` từ các object `Fence`, `Gate`, `Barn`, `Coop`, `Hive`).
     - Nếu `enclosureLayoutHash` không đổi so với snapshot trước: **KHÔNG xoá `p.penPathCache`**, và trong `adoptRealtimeCandidate` giữ lại `animalHeadings`, `hiveBees`, `butterflies` hiện có (đúng yêu cầu của `docs/feel01-mmo-presentation.md`: *"Snapshot refresh does not restart cosmetics each time"*). Spike `Draw()` sau đồng bộ giảm ngay từ `14,37 ms` về `~2,9 ms`.
  3. **Zero-allocation trên đường vẽ 60 FPS (`performance-optimization` Pattern 6)**:
     - Trong `river_farm_depth.go`: thay slice `layers []riverFarmDepthLayer` tạo mới mỗi frame và closure `func(screen *e.Image)` bằng struct dữ liệu phẳng (`kind uint8, index int, cell r.Cell, y float64`) lưu trên buffer tái sử dụng `g.depthScratch[:0]`.
     - Cache kết quả `mmoRefillTarget` theo `(playerTile, structureEpoch, tool, canWater)` thay vì quét 1.185 vật thể mỗi frame trong `Draw()`.
     - Tái sử dụng `r.State` trình chiếu trong `mmoTownProjection` thay vì cấp phát mới trên heap mỗi frame ở Town.

---

### PHASE 2: Tối ưu Tầng PostgreSQL, Server CPU & Cổng Đồng Bộ
*(Giảm tải I/O DB hàng chục lần cho nông trại 637 KB, bỏ khoá toàn cục Auth và xoá lỗi `503` giả)*

#### Task 2.1 — Kiểm tra `farm_command_receipts` & Cooldown trước khi kéo `snapshot` 637 KB từ TOAST
- **File cần sửa**:
  - `internal/mmo/storage/farm.go` (`Postgres.apply`, dòng `90–197`; bổ sung `LookupReceipt` hoặc tách bước đọc cột trong `apply`)
  - `internal/mmo/farmservice/cadence.go` (`lookupToolReceipt`, `probeArmStorage`)
- **Chi tiết kỹ thuật**:
  1. Trong `Postgres.apply`:
     - Bước 1: Khoá dòng nông trại nhưng **chỉ đọc các cột metadata nhỏ** (~80 bytes, nằm ngay trên heap page chính, không đụng TOAST):
       ```sql
       SELECT farm_id, owner_id, schema_version, revision, last_simulated_at, next_action_not_before
       FROM farms WHERE farm_id = $1 AND owner_id = $2 FOR UPDATE
       ```
     - Bước 2: Tra bảng `farm_command_receipts` theo `(farm_id, request_id)` (PK lookup `< 0.1 ms`). Nếu đã có receipt hợp lệ → `COMMIT` và trả kết quả replay ngay (**tiết kiệm 100% việc đọc `637 KB` `snapshot`**).
     - Bước 3: Kiểm tra `revision == expectedRevision` và kiểm tra `cooldown` (`next_action_not_before`). Nếu lệch revision hoặc đang trong thời gian hồi chiêu → trả `ErrStaleRevision` / `ActionCooldownError` ngay (**không đọc `637 KB` `snapshot`**).
     - Bước 4: Bổ sung fast-path đọc riêng cho `StatusAction` / `ArmAction` probe (khi chỉ cần xác nhận ownership + revision + cooldown + receipt mà actor trên RAM đã giữ sẵn `r.State` đã validate ở đúng `revision` đó!). Chỉ khi thực sự chạy `mutate` cần byte JSON gốc mới `SELECT snapshot FROM farms WHERE farm_id = $1`.

#### Task 2.2 — Tách Checkpoint Vị trí Nhẹ & Bỏ chạy thừa BFS 25.600 ô (`s.Routes()`)
- **File cần sửa**:
  - `internal/mmo/storage/migrations/004_lightweight_pose_and_cleanup_indexes.sql` (migration mới, tương thích ngược)
  - `internal/mmo/storage/farm.go` & `internal/mmo/storage/types.go`
  - `internal/mmo/farmservice/movement.go` (`CheckpointMovement`)
  - `internal/mmo/farmservice/cadence.go` (`commitDueAction`)
  - `internal/world/river/land.go` (`State.Validate`, `State.Routes`, `structureEpoch`)
- **Chi tiết kỹ thuật**:
  1. **Bỏ chạy lặp `Routes()` BFS 25.600 ô**:
     - Gắn cờ `routesValid bool` và `routesEpoch uint64` trên `r.State` tương ứng với `structureEpoch` (chỉ tăng khi `Objects`, kích thước/cầu/địa hình cản đường hoặc trạng thái interior thay đổi; **không** tăng khi chỉ đổi `Fields` gieo/tưới/thu hoạch/cuốc, `Player`, `Coins`, `Bag`, `Minutes`).
     - Trong `s.Validate()`, nếu `s.routesValid && s.routesEpoch == s.structureEpoch && s.grid != nil` thì bỏ qua `s.Routes()`.
     - Trong `commitDueAction` (`internal/mmo/farmservice/cadence.go`), truyền trực tiếp đối tượng `r.State` đã validate từ bước mutate sang actor cache sau khi SQL commit thành công thay vì `Decode` + `Routes()` lại từ đầu lần thứ 3.
  2. **Migration `004` cho Checkpoint vị trí nhẹ & Index dọn rác**:
     - Thêm cột nullable hoặc có default an toàn trên bảng `farms`: `player_x DOUBLE PRECISION`, `player_y DOUBLE PRECISION`, `pose_updated_at TIMESTAMPTZ` (khi đọc snapshot: nếu `pose_updated_at` mới hơn pose trong JSON và không có thay đổi surface respawn, áp `(player_x, player_y)` lên `State.Player`).
     - Nhờ đó `CheckpointMovement` mỗi 28s khi không có cây/đá mọc mới (`respawnSurfaceResources == false`) chỉ cần `UPDATE farms SET player_x=$1, player_y=$2, pose_updated_at=$3 WHERE farm_id=$4 AND revision=$5` (**ghi vài chục byte thay vì ghi đè 637 KB TOAST và không làm tăng `revision` gây reload phía client!**). *Lưu ý*: Khi có surface resource thực sự hồi sinh, vẫn ghi full snapshot + tăng `revision` như cũ để bảo toàn tính bền vững kinh tế.
     - Thêm index phục vụ dọn dẹp định kỳ trong cùng migration `004`:
       ```sql
       CREATE INDEX IF NOT EXISTS idx_farm_command_receipts_created_at ON farm_command_receipts (created_at);
       CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions (expires_at);
       ```
     - Bổ sung worker dọn rác nền nhẹ mỗi 10 phút trong server: xoá theo lô (`LIMIT 1000`) các `sessions` đã hết hạn/revoke quá 24h và `farm_command_receipts` cũ quá 24h.

#### Task 2.3 — Khử Xác thực Kép (6 câu SQL/request) & Bỏ giữ Global `sessionMu` qua SQL I/O
- **File cần sửa**:
  - `internal/mmo/auth/service.go` (`Authenticate`, `Refresh`, `sessionMu`)
  - `internal/mmo/server/http.go` & `internal/mmo/server/farm_http.go` (`principal`, `admitFarmHTTP`, `revalidateMutation`)
- **Chi tiết kỹ thuật**:
  1. Lưu `Profile` (`Username`, `FarmID`) trực tiếp trong `accessGrant` trên RAM khi đăng nhập/refresh (cả 3 trường `AccountID`, `Username`, `FarmID` đều bất biến trong suốt vòng đời phiên!).
  2. Dùng `sync.RWMutex` cho bảng `grants`: đường nóng `Authenticate(token)` chỉ lấy `RLock()` đọc RAM trong **`< 1 µs`** (0 câu SQL!), kiểm tra hạn `expiresAt` và cờ `revoked`; tuyệt đối không giữ `Lock()` toàn cục trong lúc chờ truy vấn Postgres. Khi `Logout` hoặc `Revoke`, xoá grant khỏi RAM ngay dưới `Lock()` nên tính tức thì của thu hồi phiên vẫn đảm bảo 100%.
  3. Gắn `Principal` đã xác thực vào `r.Context()` ở tầng đầu tiên để `admitFarmHTTP` không gọi `Authenticate` lần thứ 2 trên cùng một HTTP request (nếu cần recheck sau khi chờ gate, chỉ kiểm tra RAM grant `< 1 µs`).

#### Task 2.4 — Thay `accountGates.tryAcquire` 0 ms bằng Hàng đợi Ngắn Có Giới Hạn (`Bounded Wait`)
- **File cần sửa**:
  - `internal/mmo/server/farm_http.go` (`accountGates`, `admitFarmHTTP`, dòng `170–205`)
  - `internal/mmo/server/cadence_http.go` (`impactGate`, dòng `98–132`)
- **Chi tiết kỹ thuật**:
  1. Chuyển semaphore mỗi tài khoản từ `tryAcquire` tức thì sang `acquireTimeout(ctx, accountID, 120*time.Millisecond)` với tối đa **2 waiter** đang xếp hàng cho mỗi tài khoản (tránh hoàn toàn nguy cơ dồn hàng không giới hạn khi bị flood, vẫn giữ đúng tinh thần chống nghẽn DB của `docs/mmo-farm-ws.md`).
  2. Các request đọc nền (`GET /api/v1/farm` với `X-Cozy-Farm-View`) không được chiếm gate ghi hoặc chỉ giữ gate cực ngắn, đảm bảo worker `impactGate` và thao tác công cụ của người chơi không bao giờ bị văng `503 UNAVAILABLE` oan uổng vì đụng lịch poll nền 20s.

---

### PHASE 3: Kiến trúc Single Persistent `FarmSocket`, Delta Push, Gzip & Thao tác Liên Hoàn
*(Biến việc thu hoạch 5.600 ô cây từ cực hình nhấp từng phát 500 ms thành trải nghiệm lướt mượt liên hoàn)*

#### Task 3.1 — Bật nén `gzip` cho Snapshot HTTP & Bỏ gọi thừa `GET /api/v1/me`
- **File cần sửa**:
  - `internal/mmo/server/http.go` / `internal/mmo/server/farm_http.go` (ghi response `GET /api/v1/farm`)
  - `internal/mmo/client/client.go` (`Fetch`, `FetchFarmOnly`)
  - `internal/desktop/mmo_native.go` (`loadMMO`)
- **Chi tiết kỹ thuật**:
  1. Khi payload JSON `GET /api/v1/farm` lớn hơn `4 KB` và client gửi `Accept-Encoding: gzip`, server nén bằng `sync.Pool` của `*gzip.Writer` (`gzip.BestSpeed`). Snapshot 637 KB chứa cấu trúc lặp `{"Tilth":true,...}` nén xuống chỉ còn **~38–48 KB** với thời gian nén `< 1,5 ms`. Client dùng `gzip.NewReader` kèm `io.LimitReader(protocol.MaxSnapshotBytes)` để chống zip-bomb an toàn.
  2. Khi chỉ đồng bộ lại nông trại trong phiên đã đăng nhập (`loadMMOFarm`), chỉ gọi `GET /api/v1/farm` (có truyền `X-Cozy-Farm-View` nếu đã có bản cũ), **bỏ gọi lặp `GET /api/v1/me`** mỗi lần.

#### Task 3.2 — Mở rộng `FarmSocket` (`cozyfarm.farm.v3`) gửi/nhận Lệnh Công cụ & Đẩy `farm_action_delta`
- **File cần sửa**:
  - `internal/mmo/protocol/` (định nghĩa hằng subprotocol `cozyfarm.farm.v3`, `ToolSocketRequest`, `FarmActionDelta`, `FarmPatch`, strict decoder/encoder)
  - `internal/mmo/domain/field_actions.go` & `internal/mmo/farmservice/cadence.go` (trích xuất `FarmPatch` chính xác giữa state trước và sau khi thực thi công cụ trong `commitDueAction`)
  - `internal/mmo/server/farm_http.go` & `internal/mmo/server/cadence_http.go` (nhận `tool_action` trong `readFarmInputs`, đẩy `farm_action_ack` / `farm_action_delta` qua kênh sự kiện riêng có buffer của `farmSocket` trong `writeFarmFrames`)
- **Chi tiết kỹ thuật**:
  1. **Quan trọng**: Trong `farmSocket`, tách 2 kênh gửi xuống client:
     - `frames chan farmservice.FarmPose` (buffer 1, latest-only, cho phép drop pose cũ).
     - `events chan []byte` (buffer `16`, **không bao giờ drop** biên nhận `farm_action_ack` / `farm_action_delta`; nếu đầy quá 16 tin không đọc được tức client treo thì đóng socket fail-closed).
  2. Ngay khi `RunDueActions` trong `cadence_http.go:88` nhận danh sách `[]ActionCompletion` vừa commit xong: định tuyến từng `ActionCompletion` về `farmSocket` đang sống của `(FarmID, Generation)` tương ứng và đẩy gói `farm_action_delta` ngay trong cùng mili-giây đó (`0 ms` chờ poll!).
  3. Giữ nguyên toàn bộ 4 endpoint HTTP `/api/v1/farm/action/{arm,release,status,cancel}` để nếu client chạy subprotocol cũ hoặc bị rớt mạng ngay giữa nhát cuốc, client vẫn hỏi lại `/status` qua HTTP và lấy lại byte-exact receipt như thiết kế M2.

#### Task 3.3 — Áp dụng `FarmPatch` `< 1 ms` ở Client & Nổ Hạt Thu hoạch Đúng Nhịp Vung
- **File cần sửa**:
  - `internal/mmo/client/farm_movement.go` & `internal/mmo/client/cadence.go`
  - `internal/desktop/mmo_cadence_native.go` (`applyMMOActionDelta`, `settleCadenceRead`)
  - `internal/desktop/mmo_cadence_feel_native.go` (`commitCadenceFeel`)
  - `internal/desktop/river_soil_chunks.go` (chỉ invalidate đúng các chunk `32×32` có ô đất nằm trong `fields_upsert` / `fields_delete`)
- **Chi tiết kỹ thuật**:
  1. Khi nhận `farm_action_delta` có `delta.BaseRevision == g.lastRevision`:
     - Cập nhật trực tiếp các ô trong `p.s.Fields`, `p.s.Objects` (nếu là `clear`/`strike_surface`, lúc này mới tăng `structureEpoch` và cập nhật `Routes()`), túi đồ `p.s.Bag`, `Coins`, `Wood`, `Harvest`, `CanWater`, `TotalXP`, và nâng `g.lastRevision = delta.Revision`.
     - Chỉ đánh dấu bẩn đúng chunk đất chứa `(row, col)` vừa đổi thay vì bake lại toàn bộ bản đồ.
     - Kích hoạt ngay `commitCadenceFeel` (hạt bay lên, XP toast, nhảy số vật phẩm) ngay tại thời điểm nhận delta (~135–150 ms từ lúc bấm, khớp hoàn hảo với frame cuốc/liềm chạm đất!).

#### Task 3.4 — Thao tác Liên Hoàn (Hold-to-Chain), Input Buffer `150 ms` & Phím Tắt Tiện Dụng
*(Áp dụng `.agents/skills/input-systems/SKILL.md` — Pattern 1 & Pattern 3)*
- **File cần sửa**:
  - `internal/desktop/mmo_native.go` & `internal/desktop/mmo_commands_native.go`
  - `internal/desktop/mmo_cadence_native.go`
- **Chi tiết kỹ thuật**:
  1. **Hold-to-Harvest / Sow / Hoe / Clear**:
     - Khi người chơi **giữ chuột trái** hoặc **giữ phím `Space`** với công cụ không gồng (`harvest`, `sow`, `hoe`, `clear`):
       - Cú nhấn đầu gửi `arm` + `release` liên hoàn ngay lập tức (không bắt chờ nhả chuột mới `release` đối với công cụ không có cơ chế gồng như thu hoạch/gieo/cuốc! Chỉ riêng **Bình tưới `water`** cấp `>0` mới giữ ở pha `armed` để gồng nâng diện tích `1×1 → 5×5` cho tới khi nhả nút). *Đây là một thay đổi cực kỳ quan trọng*: hiện tại bấm giữ chuột khi thu hoạch chỉ treo ở `armed` mà không thu hoạch cho tới khi nhả chuột!
       - Ngay khi `cooldown` hồi chiêu của nhát trước vừa hết (`now >= cooldownUntil`) và nút vẫn đang giữ, tự động chọn ô hợp lệ tiếp theo dưới con trỏ chuột (hoặc trước mặt nhân vật nếu giữ `Space`) và bắn nhát kế tiếp.
  2. **Action Buffer `150 ms` (`9 ticks` ở 60 TPS)**:
     - Nếu người chơi nhấp chuột trong lúc nhân vật đang ở vài chục ms cuối của recovery hoặc vừa mới nhả phím di chuyển (đang chờ frame `stop` chốt), lưu ý định vào `mmoActionBuffer` với cửa sổ `9 ticks` (tính theo tick `Update()`, không dùng `time.Now()` rời rạc) và tự tiêu thụ ngay ở tick đầu tiên hành động trở nên hợp lệ.
  3. **Phím tắt thuận tay**:
     - Giữ nguyên dãy phím `1–4` hiện tại của MMO để không phá thói quen và test cũ, bổ sung **`Space`** để dùng công cụ đang cầm vào ô trước mặt và phím **`G`** mở bảng chọn hạt giống nhanh.

---

### PHASE 4: Di chuyển Tự nhiên, Camera Mượt & Giao diện Thân thiện với Người chơi
*(Đưa cảm giác điều khiển của MMO đạt độ mượt và ấm áp ngang bản Offline River)*

#### Task 4.1 — Đi 8 Hướng, Tự Lách Góc Vật Cản (`MoveWithDetour`) & `Shift` Chạy Nhanh
- **File cần sửa**:
  - `internal/mmo/protocol/` (bổ sung 4 hướng chéo `up_left`, `up_right`, `down_left`, `down_right` và trường `Sprint bool` trên `MoveRequest` của subprotocol `v3`)
  - `internal/world/river/mmo_movement.go` (`StepMMOMovement` dùng chung cho cả Server và Predictor)
  - `internal/mmo/farmservice/movement.go` & `internal/mmo/town/service.go`
  - `internal/mmo/prediction/prediction.go`
  - `internal/desktop/mmo_movement_native.go` & `internal/desktop/mmo_town_native.go`
- **Chi tiết kỹ thuật**:
  1. **Một hàm bước vật lý duy nhất `river.StepMMOMovement(s *State, pos world.Vec, dir Direction, sprint bool) (world.Vec, bool)`**:
     - Tốc độ cơ sở đi bộ: `5.25 px/tick` (ở 20 Hz server = `105 px/s`); khi `sprint == true` (giữ `Shift`): nhân hệ số chạy chuẩn của River (ví dụ `1.45×` = `7.6125 px/tick`, kiểm tra khớp hằng số chạy trong `internal/desktop/river.go`).
     - Đi chéo chuẩn hóa vector bằng $\frac{1}{\sqrt{2}}$ (`0.70710678`) để đi chéo không nhanh hơn đi thẳng (`input-systems` Pattern 1), quét va chạm tách trục `X` rồi `Y` (sliding along walls: đâm chéo vào hàng rào sẽ trượt mượt dọc theo hàng rào thay vì đứng khựng).
     - **Tự lách góc (`Corner Detour`)**: Khi đi thẳng 4 hướng mà chỉ vướng mép góc hộp va chạm của cây/rào/đèn trong ngưỡng `≤ 6 px` và phía bên cạnh thông thoáng, tự trượt nhẹ sang ngang để lách qua góc y như bản Offline River. Với 1.185 vật thể trên nông trại, tính năng này loại bỏ hoàn toàn cảm giác "mắc kẹt vô hình".

#### Task 4.2 — Kích hoạt Camera Mượt `riverFollow` & Tôn trọng Vùng An toàn HUD Trên/Dưới
*(Áp dụng `.agents/skills/camera-systems/SKILL.md` — Pattern 2, Pattern 3 & Gotcha 5)*
- **File cần sửa**:
  - `internal/desktop/river.go` (`riverFollow`, `cameraPixels`, dòng `202–265`)
  - `internal/desktop/mmo_farm_view_native.go` & `internal/desktop/mmo_native.go`
- **Chi tiết kỹ thuật**:
  1. Gọi `p.follow.reset(initialFeet)` khi mới vào farm/dịch chuyển cổng, và gọi cập nhật `p.follow` ở cuối mỗi tick `Update()` sau khi vị trí render của nhân vật (`predicted` / `displayHandoff`) đã tính xong (`camera-systems` Core workflow #7: *Update after the target moves*).
  2. Sửa giới hạn kẹp biên bản đồ khi đang ở chế độ có thanh HUD MMO (`topInset = 86 px` ở độ phân giải logic `1280×720` → `43 px` ở không gian camera `640×360`; `bottomInset = 94 px` → `47 px` ở không gian `640×360`):
     - Cho phép biên trên/dưới của khung nhìn dịch thêm đúng phần bị thanh HUD đè lên để người chơi nhìn thấy trọn vẹn hàng ruộng `row 0..2` và `row 125..127`, đồng thời thu gọn thanh HUD sang dạng bán trong suốt gọn gàng (floating pill bars theo `game-ui-ux` Pattern 3) để mở rộng diện tích nhìn thấy thế giới từ 75% lên >90% màn hình.

#### Task 4.3 — Đưa Phản hồi Thị giác Trực quan từ Offline sang MMO
*(Áp dụng `.agents/skills/game-feel/SKILL.md` — Workflow #1–#3)*
- **File cần sửa**:
  - `internal/desktop/river_crop_hover.go` & `internal/desktop/mmo_farm_view_native.go`
  - `internal/desktop/mmo_farm_hud_native.go`
  - `internal/desktop/mmo_cadence_feel_native.go`
- **Chi tiết kỹ thuật**:
  1. **Bật thẻ `drawCropHover` trong MMO**: Khi trỏ chuột lên ô cây trồng (và không bị modal che), hiển thị thẻ gọn đẹp gồm: Tên cây tiếng Việt, thanh tiến độ lớn, chỉ báo độ ẩm đất, trạng thái *"Đã chín — Nhấp để thu hoạch"* hoặc thời gian ước tính còn lại tới lúc chín.
  2. **Khung Preview Vùng Tưới & Tư thế Gồng Bình Tưới**: Khi giữ chuột gồng bình tưới (`CadenceArmed`), tính mức charge dự kiến theo thời gian giữ `min(ownedLevel, floor(held / 400ms))` và vẽ khung sáng trên các ô đất thực tế sẽ nhận nước (`1×1`, `3×1`, `3×3`, `3×5`, `5×5`) kèm hiệu ứng nhấp nhô nhẹ ở mỗi bậc nâng cấp (`400 ms`, `800 ms`, `1200 ms`, `1600 ms`).
  3. **Đồng hồ giờ / Thời tiết trên HUD & Cỏ lay dưới chân (`footBrush`)**: Hiển thị giờ trong ngày + icon thời tiết ngay trên góc HUD MMO và kích hoạt hiệu ứng cỏ lay cục bộ dưới chân nhân vật (100% cosmetic local, không gửi mạng).

#### Task 4.4 — Tự Gia hạn Phiên Ngầm (Không rớt mạng mỗi 15 phút) & Chặn Bấm Nhầm `Esc`
*(Áp dụng `.agents/skills/game-ui-ux/SKILL.md` — Workflow #6: Screen Stack)*
- **File cần sửa**:
  - `internal/desktop/mmo_auto_recovery_native.go` & `internal/desktop/mmo_native.go`
  - `internal/desktop/mmo_town_native.go`
  - `internal/mmo/server/farm_http.go` & `internal/mmo/server/town_http.go`
- **Chi tiết kỹ thuật**:
  1. **Proactive Silent Token Refresh**:
     - Khi thời gian còn lại tới `AccessExpiresAt` còn `< 3 phút` (tức khoảng phút thứ 12 của TTL 15 phút), client tự chạy goroutine nền gọi `POST /api/v1/auth/refresh`.
     - Khi nhận cặp token mới, cập nhật `g.auth` và gửi khung `auth_bind` lên `FarmSocket` / `TownSocket` đang mở (hoặc trên server: `revalidateMutation` trong `writeFarmFrames` kiểm tra **`SessionID` còn active chưa bị revoke/hết hạn `RefreshExpiresAt`** thay vì giết chết một WebSocket đã xác thực chỉ vì chuỗi access token ban đầu chạm mốc 15 phút!). Kết hợp cả hai giúp phiên chơi kéo dài hàng giờ liền mạch 100%.
  2. **Ngăn xếp `Esc` an toàn**:
     - Bấm `Esc` theo đúng thứ tự ưu tiên: (1) Đóng modal/bảng đang mở (Túi đồ, Xây dựng, Nhật ký, Cửa hàng) → (2) Huỷ chế độ đặt vật thể / huỷ gồng bình tưới đang giữ → (3) Bỏ chọn công cụ về Tay không (`riverBareHand`) → (4) Nếu đã ở Tay không và không có modal nào: **mở hộp thoại nhỏ "Tạm dừng / Đăng xuất?"** (`[Tiếp tục chơi (Esc)]` · `[Đăng xuất]`), tuyệt đối không văng thẳng ra màn hình đăng nhập ngay ở cú bấm đơn!
  3. **Đồng bộ phím tương tác Cổng Thị trấn**: Cho phép đứng sát biển báo cổng nông trại bấm **`E`** (hoặc vẫn hỗ trợ thêm `F6` cũ) để vào Thị trấn, nhất quán với `E: vào nhà` và `E: châm bình`.

---

## 5. Phân làn Song song cho Nhiều AI Agent (Parallel Subagent Ownership)

Nếu điều phối viên chạy nhiều subagent song song (`invoke_subagent` với `workspace: "share"` hoặc tách theo đợt), hãy chia theo **4 làn không đụng file nhau** dưới đây:

| Làn (Lane) | Phạm vi trách nhiệm | File sở hữu độc quyền (Disjoint Files) | Phụ thuộc |
| :--- | :--- | :--- | :--- |
| **Lane A — World & Render Perf** | CoW `State.grid`, cache `Routes()`, giữ cache `penPathCache`/cosmetics, zero-alloc `river_farm_depth.go`, `StepMMOMovement` (8 hướng + detour + sprint) | `internal/world/river/{land.go,mmo_movement.go}`, `internal/desktop/{river_farm_depth.go,river.go,river_crop_hover.go}` | Độc lập, chạy ngay đầu tiên |
| **Lane B — Storage, Auth & Server Core** | Fast-path receipt/cooldown trước TOAST, migration `004`, RAM `accessGrant` `RWMutex`, `accountGates` bounded wait, `gzip` snapshot, WS push delta | `internal/mmo/storage/**`, `internal/mmo/auth/**`, `internal/mmo/farmservice/**`, `internal/mmo/server/**`, `internal/mmo/protocol/**` | Nhận `StepMMOMovement` & `Routes` cache từ Lane A cho phần sprint/8 hướng |
| **Lane C — Client Transport & Prediction** | Wakeup `FarmSocket.writeLoop`, fix `StoppedWitness`, `Predictor.RebindRevision`, client `Tracker.RejectArm` & WS `cozyfarm.farm.v3` delta stream | `internal/mmo/client/**`, `internal/mmo/prediction/**` | Khớp struct wire `internal/mmo/protocol` với Lane B |
| **Lane D — Desktop MMO Shell & Feel** | Pre-check 64px, hold-to-chain + `150ms` action buffer, áp delta `<1ms`, camera inset HUD, hover cây, preview gồng bình, silent refresh 15m, modal `Esc` | `internal/desktop/mmo_*.go` | Tích hợp API của Lane A, B, C |

---

## 6. Quy trình Kiểm thử & Tiêu chí Nghiệm thu Bắt buộc (Verification Gates)

AI agent **KHÔNG ĐƯỢC** báo cáo hoàn thành bất kỳ Phase nào nếu chưa chạy và ghi lại kết quả thực tế của đủ 5 cổng kiểm tra sau:

### Cổng 1: Kiểm tra Tĩnh & Quy tắc Ebitengine
```powershell
go vet ./...
if ($LASTEXITCODE -ne 0) { throw "go vet failed" }
python .\.agents\skills\ebitengine-game\scripts\check_ebitengine.py --json --max-issues 30 .
```
- **Yêu cầu**: `0` lỗi (`error_count == 0`), không phát sinh cảnh báo mới về đọc input trong `Draw()` hay tạo tài nguyên GPU mỗi frame.

### Cổng 2: Toàn bộ Unit Test & Race Detector
```powershell
go test ./internal/world/... ./internal/farm/...
go test -race ./internal/mmo/...
go test ./internal/desktop/...
```
- **Test mới bắt buộc phải viết thêm**:
  1. `TestRejectArmDoesNotBurnTombstoneOrFreeze`: Bắn 300 lệnh `/arm` ngoài tầm / đang cooldown trên cùng 1 `MovementLease` → cả 300 lần trả lỗi xác định ngay, **không bao giờ** dính `ACTION_LEASE_EXHAUSTED` (256 tombstones) và `Tracker` về `Idle` ngay lập tức.
  2. `TestFarmSocketWakeupAndIdleStoppedWitness`: Đổi hướng gửi đi trong `< 5 ms` (không đợi 50 ms ticker), nhấp phím `20 ms` không bị nuốt, và đứng yên suốt `3 giây` (qua 6 chu kỳ 500 ms) `StoppedWitness()` giữ nguyên `true` 100% các lần đọc.
  3. `TestPredictorSurvivesRevisionCheckpointWhileHeld`: Giữ phím `Right` liên tục qua sự kiện tăng `Revision` (checkpoint 28s) → `Status().Active == true`, `Status().NeedsNeutral == false`, không giật lùi vị trí.
  4. `TestStorageReceiptReplaySkips CorruptOrHeavySnapshotRead`: Replay một `request_id` đã commit trả về byte-exact receipt mà không cần giải mã/quét lại cột `snapshot`.
  5. `TestFarmSocketActionDeltaMatchesFullSnapshot`: Thực hiện chuỗi `hoe → sow → water (charge) → harvest` qua `cozyfarm.farm.v3` delta, sau đó tải full `GET /api/v1/farm` đối chiếu: trạng thái `Fields`, `Bag`, `Coins`, `CanWater`, `TotalXP`, `Revision` phải **khớp tuyệt đối 100% từng trường**.
  6. `TestDiagonalDetourParityBetweenPredictorAndServer`: Chạy cùng chuỗi input 8 hướng + `Shift` đi sượt qua hàng rào và góc cây trên `Predictor` và `farmservice` → sai số vị trí sau khi hội tụ bằng `0.000 px`.

### Cổng 3: Build & Chạy Kiểm tra Windows Entry Point Cô lập trong `%TEMP%`
*(Tuân thủ đúng quy định `AGENTS.md`: không ghi đè `cozy_farm.exe` ở thư mục gốc)*
```powershell
$tmpDir = Join-Path $env:TEMP ("cozyfarm_verify_" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir | Out-Null
try {
    $exe = Join-Path $tmpDir "cozy_farm.exe"
    go build -buildvcs=false -o $exe ./cmd/cozyfarm
    if ($LASTEXITCODE -ne 0) { throw "build cozyfarm failed" }
    & $exe --river-content-check --content content/river --assets assets
    if ($LASTEXITCODE -ne 0) { throw "river-content-check failed" }
    & $exe --river-check --content content/river --assets assets
    if ($LASTEXITCODE -ne 0) { throw "river-check failed" }
} finally {
    Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
}
```

### Cổng 4: Đo Đạc Hiệu năng Trước / Sau trên Fixture Nông trại Lớn (5.600+ ô ruộng, >1.100 vật thể)
*(Tuân thủ `.agents/skills/performance-optimization/SKILL.md` — Core workflow #6 & #8: chạy trên cùng máy, VSync OFF, tối thiểu 3 lần đo)*
- Tạo fixture benchmark tổng hợp trong bộ test (`5.624` plots, `1.185` objects, ~637 KB JSON — không copy dữ liệu cá nhân vào repo) và xác nhận đạt đủ các ngưỡng:
  - `Update()` steady-state p95 `< 0.5 ms`.
  - `Draw()` steady-state p95 `< 4.0 ms`, và frame ngay sau cập nhật snapshot/delta **`< 4.5 ms`** (xoá bỏ spike `14.37 ms`).
  - Bộ nhớ cấp phát khi đứng yên: **`< 2 KB/frame`**, **`< 25 allocs/frame`**.
  - Thời gian hoàn tất 1 chu kỳ thu hoạch đến khi hạt bay lên và sẵn sàng nhát kế tiếp (loopback): **`≤ 180 ms`** (giảm từ `376–600 ms`).
  - Kích thước dữ liệu mạng cho 1 nhát thu hoạch: **`< 1 KB`** (giảm từ `637 KB`).

### Cổng 5: Đối chiếu Danh sách Quy tắc Đã Áp dụng
Trong báo cáo bàn giao cuối mỗi Phase, agent phải ghi rõ:
1. Quy tắc cụ thể nào từ `.agents/skills/{performance-optimization,ebitengine-game,input-systems,camera-systems,game-feel,game-ui-ux}/SKILL.md` đã được dùng.
2. Nếu có chỉnh sửa liên quan đến môi trường/vật thể/tile, xác nhận 6 bước kiểm tra của `DESIGN_ENV.md`.
3. Bảng số liệu đo trước vs sau (`mean`, `p95`, `allocs/frame`, `bytes/action`, `ms/action`) và đường dẫn ảnh chụp nghiệm thu thực tế.
