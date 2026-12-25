# P4.3 — Sổ bộ sưu tập: hợp đồng domain (nháp)

**Phạm vi bản này:** hai tệp domain thuần và test trong `internal/collection`, trên
`9664441`. Chưa gắn vào game, save, economy, catalog hay UI. Không phân bổ item ID,
không ghi save thật, chưa nghiệm thu tài sản hình ảnh.

## Danh mục và người chơi

| Nhóm / ID bền | Mục có nguồn thật trên nền `9664441` | Khi ghi |
| --- | --- | --- |
| Cây trồng / `crops` | 28 sản phẩm có sẵn, 32–59 | Thu hoạch thành công, từng ô/lượng thật, không tính gieo hoặc xem preview |
| Vật nuôi / `animals` | Trứng 65, sữa 66 | Đã chuyển `ProductToBag` từ chuồng; không tính ngày con vật sinh sản phẩm, hàng cũ 69 hay phần còn lại trong chuồng |
| Chế biến / `processed` | Bột 67, phô mai 68, mứt 72, nước ép 73 | Kết quả mẻ lấy thành công, không tính nạp, chờ, hoàn nguyên nguyên liệu; không tính khẩu phần 64 |
| Cá / `fish` | Cá thường/sông/hiếm 74–76, khi P3.1 có mặt | Ghi lúc **nhận cá vào túi**. Cắn câu, pending túi đầy, bỏ cá, bán và nhặt lại không tính |
| Thiên nhiên / `nature` | Chờ xác minh hình/collider/anchor thật: ba hoa đang đăng ký và `garden-butterfly` | Người chơi chủ động quan sát/chọn một fixture đủ điều kiện; không bắt côn trùng, không phá vật, không chặn đường, không thu thụ động |
| Trang trí / `decor` | Tắt đến khi P4.1 và asset đã duyệt; món P3.2 tắt đến khi có nguồn chế biến được merge | Chỉ pin sự kiện đặt/thu đã được chốt trong spec tiếp theo; không suy từ stock cũ |

37 mục tối đa có đường lấy thật ngay trong bốn nhóm hoạt động. Tên/bản dịch/icon
sẽ lấy từ registry đã duyệt, không gán icon giả. Entry ID cố định như
`crop.wheat`, `animal.egg`, `food.cheese`, `fish.common`; mapping tới ID hiện
có, thứ tự, tên và bộ asset đều độc lập. Mục tắt/không còn trong phiên bản giữ
dữ liệu cũ nhưng không vào mẫu số. Sổ rỗng trên save chưa từng có journal.
Không đọc túi, shipping, receipt, `s.Harvest` tích lũy, hay cá đã thấy trong
save cũ để bù lịch sử. `EntriesWithOwnership` nhận tập ID đang sở hữu (lấy
từ lượng dương trong bag/shipping) **chỉ** để hiện badge sở hữu độc lập,
không ghi State, không mở tên/lịch sử/mốc; mất món hàng thì badge biến mất,
lịch sử thật vẫn còn. Lần đầu và số đơn vị lấy từ sự kiện.

Đề xuất UI: bìa “Bộ sưu tập”, thanh `N/T`, thẻ nhóm và bộ lọc Đã biết/Chưa biết,
hai cột khi đủ chiều rộng. Mục chưa biết có biểu tượng silhouette và gợi ý
chung; không tiết lộ tên thật. Khi đã biết hiện ngày đầu và tổng lượng thật;
bán hết không xóa. Thanh mốc phân biệt đang khóa/chờ nhận/đã nhận bằng chữ và
hình, không chỉ màu. Pause nền, dùng cơ chế focus/confirm/back hiện tại,
keyboard/controller đều có đường thoát, chuột cần press–release sạch như UI
khác. Native chỉ lên gate sau panel/đường đi từ bản full play, hai kích thước
960/1280 và kiểm không che HUD/modal.

## Event, editor-free content và thời gian

- `ApplyCommitted` là hàm thuần, nhận snapshot và sự kiện đã xác định bởi
  gameplay. Producer phải chứng minh commit; journal không thể xác thực một
  event do caller tự mạo nhận. Không mở lệnh debug tự trao điểm hoặc cổng IPC.
- `Sequence` **riêng cho journal**, lưu cùng save, bắt đầu 0 cho legacy.
  Sự kiện đủ điều kiện tiếp theo là `Cursor+1` trong đúng profile, single
  owner. Lặp lại cùng số không tăng count; nhảy số hoặc đi lùi clock từ chối
  nguyên snapshot. ID phải mang qua retry của cùng producer; không lấy cursor
  mới để phát lại một receipt cũ. Không queue event để nạp lại; publisher nằm
  ngay trong đường mutation đã biết thành công.
- B0 `EconomyTransactionSeq` vẫn thuộc economy: `State.Use(Reap)`,
  `CollectPenYield`, `ProcessFarmBatch` hiện không tăng B0 seq. Tích hợp phải
  gắn hook success riêng ở ba chỗ này. Queue Timed phát
  `EventItemProcessed` ở collect, `fishingSession.Claim` phát
  `EventFishCaught` sau khi túi nhận thật. Giữ raw B0 seq/source làm receipt
  kiểm toán nếu cần, **không** làm cursor journal. Hàm adapter allow-list
  producer + output; không nghe `EventItemObtained` chung theo bag tăng. Ore/stone,
  fodder/grass, sale/order/shipping/escrow/fair claim/cash không tính.
- Đồng hồ: event giữ phút tuyệt đối từ `EconomyClock.Minute`. Hiển thị ngày
  đầu như HUD, `minute/river.Day+1`; giới hạn quan sát theo ngày care/dawn
  06:00, không theo 00:00. Khi gắn hãy test hai công thức với API game ở
  05:59→06:00 và 23:59→00:00. Quan sát là một lượt/fixture/ngày care, không
  item-trade. Thời tiết/giờ/tầm tương tác lấy từ fixture đã audit trước khi
  chuẩn bị event. Phân biệt fixture ID ngay cả khi bướm và hoa vàng chung ô.
  Domain kiểm tra cửa giờ tùy chọn từ fixture (`ObservationWindow`, start
  gồm, end không gồm, zero = cả ngày) khi có dữ liệu được audit; test bướm
  06:59 bị từ chối, 07:00/17:59 đạt, 18:00 bị từ chối. Quyết định asset,
  hình học, thời tiết và tương tác vẫn thuộc world adapter, chưa bật ở đây.

## Snapshot và payout

- Chuẩn bị journal successor từ chính output của thao tác đã preview đủ điều
  kiện. Trong một call world đồng bộ, áp dụng producer rồi gắn successor khi
  thành công, không callback/render/auto-save giữa hai phần. Nếu producer trả
  failure/partial: áp dụng đúng lượng thực, rollback hoặc không publish
  candidate; không được trả một producer đã thành công nhưng journal bị từ
  chối vì clock/source/snapshot lỗi. Kiểm tra candidate trước mutate khi có
  thể; phần nullable đang tắt thì adapter không gọi hook.
- Luồng harvest/pen/instant giữ cadence save bình thường. Cả producer và
  journal trong cùng authoritative snapshot trước bất kỳ lần ghi hiện có.
  Ghi save qua `SaveRiverObserved`; không thêm file phụ hoặc writer riêng.
  Reload không phát lại sự kiện, không đọc output job chưa claim. Bổ sung
  field optional theo schema đã duyệt vào cả V1/V2 sau khi có lượt tích hợp.
- Mốc theo nhóm `<group>:25|50|100`; yêu cầu
  `ceil(activeCount × tỷ lệ / 100)`. Nhóm nhỏ có thể mở nhiều mốc trong
  một discovery. Chỉ đánh dấu chờ nhận khi một discovery mới làm nhóm đủ
  một mốc chưa earned (bao gồm mốc bị bỏ lỡ do danh mục co); không tính
  lại khi load, mở UI, lặp mục đã biết hoặc thay catalog. Mốc đã đủ giữ
  nguyên nếu mẫu số tăng/giảm, claimed không đảo ngược.
- Schema 1 ghi Category ổn định cho từng Discovery, EarnedCount và
  TotalAtEarn cho mỗi mốc. Validate kiểm công thức mốc, đủ entry lịch sử
  cùng nhóm được phát hiện không muộn hơn EarnedDay, mức thưởng đúng
  policy, không item ID tùy ý. `Catalog.ValidateState` bổ sung kiểm ID
  đã biết (kể cả disabled) không đổi nhóm; ID lịch sử chưa có registry
  hiện tại vẫn được giữ. Đây là kiểm shape/evidence chống lỗi save, không
  phải cơ chế mật mã chống người chỉnh sửa toàn bộ file.
- V1 thưởng xu theo mốc 25/50/100%: Thiên nhiên 3/5/10, Vật nuôi 5/10/15,
  Cây trồng/Chế biến/Cá 10/25/50 (tổng 303 xu). Không cần sức chứa túi và
  không cho đồ độc quyền; khóa này được kiểm cả catalog/JSON đã nạp. Nếu
  sau này cân bằng khác, cần schema/migration tường minh giữ mức thưởng
  trước đó, không diễn giải lại schema 1. `PlanCoinClaim` trả candidate
  successor và balance trước/sau, kiểm cap chính thức của wallet (kể cả
  MaxInt, không wrap/partial). `PlanClaim` vẫn là kế hoạch journal thuần,
  không được coi là commit reward. Tích hợp phải dựng snapshot economy và
  journal chung, kiểm canonical wallet/owner/revision lại, idempotent modal,
  ghi một lần và mới public cả hai sau khi writer xác nhận. Refused/cap/conflict
  giữ cả wallet và pending; thông báo chỉ sau commit. Không dùng lại kế hoạch.
  Test pure mô phỏng đủ 3 mốc riêng qua reload và cap, hai snapshot không alias;
  **không** phải test writer River đã tích hợp.

## Gate trước merge tích hợp

V1/V2 save cũ có bag/shipping không sinh discovery; fixture fresh sau từng đường
lấy thật, full-bag fail và partial pen; một lần nhận cá và chế biến thật; sale
và cả pending/rollback; mốc mở và claim có ký nhận, giả lập writer lỗi rồi
thử lại; reload còn count và không phát thưởng lại, two-session stale writer;
thêm/ẩn/re-enable mục và không mất history; renderer/copy/accessibility
normal/reduced-motion và 960/1280, bản full Windows không dùng save người chơi.

**Đối chiếu tài liệu dự án tại pin** `47ad654288b1dfa9056d8109af64e0e337e9e4d9`:
`save-systems` (snapshot có phiên bản, ghi nguyên tử, migration không tạo
lịch sử, test round-trip) và `ebitengine-game` (Update sở hữu mutation,
Draw chỉ hiển thị, domain test headless). Không lấy code hoặc asset từ đó.
