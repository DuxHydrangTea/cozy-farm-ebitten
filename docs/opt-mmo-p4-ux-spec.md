# OPT-MMO P4 UX — đề xuất triển khai sau Wave 1

Base: `main-mmo@cabe9d6`. Tài liệu này chỉ là spec cho wave sau, không
bật thêm behavior trong P1.1. Giữ server authoritative, không sửa wire/schema,
không đưa dữ liệu farm thật vào fixture. Các cải thiện dùng chung port sang
`main`; modal đăng xuất, lease và đồng bộ riêng MMO.

## 1. Escape: một lần bấm, một hành động, không tự logout

- Hiện tại `mmoShell.Update` cuối nhánh farm gọi `logout()` khi Esc không
  thuộc tool/panel; `advanceMMOTown`, indoor và fishing cũng có fallback.
  Không chỉ sửa một chỗ ở farm rồi bỏ các điểm khác.
- Tạo một intent Esc dùng chung, được router tiêu thụ đúng một lần. Thứ tự:
  modal topmost (F1, bản đồ, inventory, build, journal, shop) → hủy
  placement/review/cadence *theo luồng cancel hiện có* → bỏ chọn công cụ
  (riêng farm) → mở modal hệ thống. Không biến cancel đang chờ server thành
  thành công, không xóa retry/tombstone. Esc trong recovery giữ xác minh;
  chỉ nút Đăng xuất chủ động mới thực hiện logout.
- Modal: "Tạm dừng" (không dừng server hay thời gian thực), "Tiếp tục chơi",
  "Đăng xuất". Nút Đăng xuất cần xác nhận rõ tại modal. Esc/close/back
  chỉ đóng modal. Chặn click-through, phím WASD/E/F6 khi modal mở; yêu cầu
  neutral thật trước khi nhận input tiếp. Không gửi Stop lặp ngoài transport.
  Không đóng/xóa intent còn bất định.
- Kiểm tra native ở 960×600, 1280×720: từng panel, reset focus, modal chồng,
  Esc giữ phím, click/tap nhanh, mất mạng lúc cancel/đăng xuất, farm/town/indoor,
  reconnect. Chứng minh 0 POST logout từ Esc đơn, 1 từ xác nhận chủ động,
  giữ receipt, không đổi revision từ việc mở/đóng modal.

## 2. Camera rõ biên, tránh giật và lệch chuột

- `riverFollow.advance` hiện alpha cố định 0.30; `cameraPixels`
  lượng tử sau scale 2x và clamp full viewport. `mmoCamera` dùng chân đã
  vẽ lần trước để map chuột. Phải giữ cùng camera sử dụng để Draw và hit-test;
  không đưa chân camera/predicted vào reach hoặc portal.
- Tách camera presentation khỏi `State.Player`. Reset trên login/portal/
  hard-authority reset/scope change; ngoài đó chỉ advance một lần mỗi Update,
  sau khi đã chọn vị trí hiển thị an toàn. Dùng 2-stage follow với
  `alpha=1-exp(-rate*dt)`, tương đương alpha 0.30 ở bước 1/60s
  (rate khoảng 21.4/s); giới hạn dt sau gián đoạn, không bù nhiều bước.
  Nếu render dùng mẫu trễ hơn Update, cache camera thật đã Draw cho hit-test.
  Không nới hard prediction gate hoặc checkpoint correction #119.
- Với HUD hiện 86px trên/94px dưới ở logical 1280×720, vùng chơi là
  [86,626); tại gốc Y màn hình cho phép cameraY từ -86 đến
  `mapHeightPx-720+94` để row đầu/cuối đều nằm trong vùng thấy được.
  Thực hiện bằng cấu hình viewport inset theo mode; chừa phần ngoài world
  dưới HUD, nền fill rõ, clamp mọi tile query (floor cho tọa độ âm),
  scale nearest và export JPEG không inset. Nếu HUD thay layout, cập nhật
  viewport/hit target/reserved tooltip từ *một* nguồn; không hứa >90%
  nếu còn thanh chắn cũ.
- Test route bốn mép/góc, hướng đảo, zoom/resolution, mất focus/reconnect,
  cả V1/V2, checkpoint authority behind. Kiểm tra pixel center/root
  hit-test (kể cả origin âm), không tile texture lẹm, không render ngoài world,
  bước camera và chân theo P95/max ở 30/60/144 render FPS. So sánh offline
  main (HUD riêng) và giữ ảnh export byte-exact nếu cùng camera-independent
  scene. Không công bố 60 FPS từ software GL.

## 3. Hover cây, tưới, HUD thời gian (không thay gameplay)

- `river_crop_hover.go` đã có `placeCropHover` tránh che người chơi/cây/HUD,
  `cropInkBox` và tiến độ/độ ẩm, nhưng phụ thuộc modal offline và
  `farmInspectTarget`. Tách helper trình bày nhận `Cell, Plot, camera,
  reserved boxes`; MMO dùng last-drawn camera, ô dưới con trỏ từ worldAt /
  Locate, trạng thái snapshot đã xác thực và nút/modal MMO. Hover không
  cần mở quyền tool, không gửi request, không gọi Use/Advance.
- Card Mộc & Lá: tên Việt, thanh tiến độ, giọt nước, ETA theo UTC server
  (đánh dấu ước tính nếu snapshot cũ); chỉ hiện "Đã chín" khi snapshot
  xác nhận growth>=1. Không viết "nhấp để thu hoạch" nếu tool, lease hoặc
  tầm với không hợp lệ. Dùng text/icon rõ ở 960 và 1280; không che crop,
  nhân vật, HUD, review/charge/placement. Chỉ query vùng cục bộ; không
  copy State 205KB hoặc quét toàn bộ farm mỗi Draw.
- Charge preview chỉ từ đúng ARM ACK + scope/generation/UUID/anchor/crop
  witness. Hiển thị bậc dự đoán theo 400ms và giới hạn level sở hữu, sử
  dụng geometry Targets/actual pattern cho mức đó (đừng dùng anchor trống
  làm lý do block tưới nhiều ô). Chỉ outline/pose, không nước/XP/bag trên
  ACK. Release/receipt/resync/cancel dùng luồng hiện tại; chỉ FX commit
  theo receipt được xác minh, một lần, Reduced Motion tôn trọng.
- Đồng hồ/thời tiết dựa snapshot server, ETA cosmetic, không mô phỏng nền
  và không gọi mạng theo frame. Foot brush chỉ cập nhật local từ chân
  hiển thị, không đưa vào save/network. Tái sử dụng sprite gốc và HUD
  code-drawn, không thêm asset thuê mua.
- Gate: cây non/sắp chín/chín, nhiều level tưới (anchor trống có ô cạnh),
  cạnh map, night/rain, modal overlay, stale/reconnect, hết nước và bag full;
  0 mutation khi hover/charge trước receipt. Native 960/1280 và so sánh
  offline main; đo alloc/headroom riêng trong farm dense.

## 4. Cổng khu phố: E thống nhất với F6

Chỉ nhận E nếu cùng live stopped witness như F6 và đúng portal reach. Indoor
door/refill/other tương tác đã có ưu tiên; nếu không ở cổng thì E tiếp tục
luồng cũ. Không tự đi vào từ camera/predicted. Một edge không thực thi
hai dịch vụ; kiểm cả near/far/blocked, lost lease, bấm E đồng thời F6.

## Quy tắc từ skills thực sự dùng

- `game-ui-ux`: modal stack, focus, safe area.
- `camera-systems`: exponential theo dt, clamp viewport, update sau target.
- `input-systems`: phân biệt edge/held, một nơi consume input, không buffer
  xuyên scope/cancel.
- `game-feel`: anticipation tách commit, giữ Reduced Motion.
- `ebitengine-game`: Update/Draw tách biệt, texture nearest, đo native thật.
