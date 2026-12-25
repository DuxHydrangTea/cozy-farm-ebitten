# P4.3 — Hợp nhất sổ Bộ sưu tập với River

World adapter: `internal/world/river/collection_state.go`. 41 ID thực gồm
28 cây, 2 vật nuôi, 4 chế biến, 3 cá và 4 quan sát. Không cấp FarmItem ID mới;
không sửa vật lý/collider, giá, asset, cơ chế câu hoặc nhịp thu hoạch.
Danh mục thiên nhiên chỉ bật khi giao diện xác nhận **đủ cả bốn** asset
thực, và fixture/crop/loop vẫn khớp registry đã nghiệm thu. Thiếu một
asset: 37 mục, không mẫu số thiên nhiên, không quan sát hoặc claim mốc
thiên nhiên; lịch sử đã ghi vẫn giữ nguyên.

| Nguồn | Chỉ ghi khi |
| --- | --- |
| Reap | Từng ô thật có thu được; cập nhật plot, bag, Harvest |
| Pen | Số trứng/sữa thực vừa chuyển vào túi; không tính hàng cũ |
| Instant recipe | Flour/Cheese thật từ mẻ thành công, số output |
| Timed station | CommitStationCollect của station/job thật; không lúc start/ready |
| Fish | State.FishingClaim đã grant, đã publish pending mới; không cast/bite/land/release |
| Nature | ID fixture thật được chọn chủ động, điều kiện reach/time/asset đúng, observed save thành công |

Cursor journal riêng trong cùng State. Legacy producer không thêm B0 seq;
existing B0 collect/fish giữ đúng seq. Không reconstruct từ bag/shipping,
Harvest, prior fish discovery, đơn hàng, sale hoặc event giả. Badge `Đang sở hữu` độc lập với discovered; tên/ảnh chưa khám phá vẫn che.
Quan sát dùng `TownShoreArt`, swept `townNear` và exact fixture ID, không vượt
nước/tường. Blue `central-cluster-b [19,29]`, pink `central-cluster-a [19,18]`,
purple (Hoa tím) `meadow-gold [19,11]`, bướm vàng `garden-butterfly [19,11]`.
Hai mục cùng ô cần chọn riêng. Bướm 07:00 inclusive–18:00 exclusive,
kể cả mưa khi loop vẫn đang hiện; cả bốn mỗi fixture một lượt mỗi
ngày care 06:00. FirstDay theo HUD midnight. Không cần thời tiết đời thật.

Optional `collectionJournal` nằm trên chính State cả v1 farm/v2 town; mỗi
đổi zone giữ owner. Legacy nil không migrate lịch sử hoặc ghi thêm dữ
liệu khi đọc. Catalog version 1 kiểm category/earned evidence, fixed
milestone 25/50/100%: Thiên nhiên 3/5/10, Vật nuôi 5/10/15, ba nhóm còn lại
10/25/50 xu (tổng 303); pending/claimed không reset khi catalog
nở. Actual payout dùng B0 EventTransaction (thật, không phát seq giả)
với source stable, wallet cap MaxInt. Claim/observe ghi qua callback
SaveRiverObserved trên **cùng State**, không clone/replace fishing owner.
Nếu writer từ chối/refused/stale, rollback journal, wallet, bag pointer,
B0 seq (quan sát không tạo B0); không phát thưởng/historic count. Còn
harvest/pen/recipe/cá vẫn cùng RAM commit và lần save bình thường tiếp
theo. Phiên bản cũ ghi đè save mới có thể bỏ field không biết; không dùng
bản cũ ghi profile đã tiến triển sổ, thử trên profile riêng. Các save QA
từ draft chưa phát hành có mốc Thiên nhiên/Vật nuôi lưu giá thử cũ không
được nạp; bảng giá mới không ghi đè hoặc trả thưởng lại các save QA đó.
Save main trước P4.3 không có bảng mốc cũ, nên vẫn mở với sổ trống.

Tại integration world test 4/4 và observed save 2/2 thật trong TempDir:
old ownership badge, wrong/partial/full-bag, actual producers, rate/time,
rod owner + wallet-cap/refused rollback, stale writer sau v2, v1 return,
unknown schema/future time. Bộ collection/world/save và vet đã chạy;
không phải kiểm Windows native/UI. Đã đọc tài liệu pin dự án
`47ad654288b1dfa9056d8109af64e0e337e9e4d9`: save-systems (atomic snapshot,
migration/round-trip) và ebitengine-game (Update mutation, Draw read-only,
headless vs native) sau task; không lấy code/asset.
