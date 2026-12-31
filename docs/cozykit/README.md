# CozyKit cho người viết gameplay

**[Mở sổ tay tương tác](index.html)** · Mở tệp trực tiếp bằng trình duyệt để thử 13 bài lõi, 12 bài tích hợp, 7 bài bản đồ và 9 bài DevTools, xem từng bước tính và đọc mã Go khi không có mạng.

Bạn đang thêm tính năng và cần biết **gọi hàm nào, truyền gì, nhận gì**? Tra bảng dưới rồi mở [ví dụ theo thao tác](cookbook.md). Nếu cần hiểu lý do tách code, xem [kiểm kê nguồn](kiem-ke.md) và [đo hiệu năng](kiem-thu.md).

CozyKit nằm trong `pkg/cozykit`, dùng chung `go.mod` với game. Các gói lõi chỉ dùng Go chuẩn và các gói lõi khác. Chạy `go test ./pkg/cozykit ./pkg/cozykit/tilemap` để kiểm tra lõi.

Lớp [ebitenkit](ebitenkit.md) dành cho client dùng trực tiếp API Ebitengine. Test lớp này cần môi trường hỗ trợ Ebitengine. Chạy `go run ./examples/cozykit` để thử phím mũi tên, Space, chuột, Esc và F3 mà không cần asset của game.

## Debug cho người và AI

[Mở bài E20](index.html#e20) · [Hướng dẫn DevTools](devtools.md) · [JSON Schema](devtools.schema.json)

Chạy `go run -tags cozydev ./cmd/cozyfarm --mmo`. Dùng F8 để ẩn hoặc hiện dashboard, F9 chuyển bảng và F12 xuất báo cáo. Agent đọc đường dẫn phiên được chỉ định bằng `go run ./cmd/cozydiag <đường-dẫn-báo-cáo>`. Bản thường không bật DevTools.

## Bản đồ và địa hình

Xem [hướng dẫn E13–E19](tilemap.md) hoặc [thử trực tiếp trong HTML](index.html#e13). Dùng `tilemap` cho dữ liệu, lớp và tự nối terrain. Dùng `ebitenkit.NewChunks` khi cần vẽ hoặc kiểm tra cache trong client. Đây là phần mở rộng tùy chọn, không thay đổi cách Cozy Farm nạp bản đồ.

## Bắt đầu từ việc đang làm

| Bạn muốn | Gọi | Ý nghĩa |
|---|---|---|
| Chặn một giá trị trong khoảng | [mathx.Clamp, Unit, SmoothStep](../../pkg/cozykit/mathx/mathx.go) | Clamp nhận giới hạn dưới trước. Unit dùng 0 và 1. SmoothStep đổi nhịp, chậm ở hai đầu. |
| Xem người chơi có đủ gần | [geometry.InRange](../../pkg/cozykit/geometry/geometry.go) | Truyền bán kính thật. Điểm đúng biên được tính. Trong game có sẵn `world.InRange`. |
| Tính phần thời gian đã trôi | [timing.Progress, CooldownUntil](../../pkg/cozykit/timing/timing.go) | Progress trả tỉ lệ. CooldownUntil trả mốc thời gian được thử lại sớm nhất theo giới hạn cục bộ. |
| Di chuyển giữa hai điểm | [motion.Lerp](../../pkg/cozykit/motion/motion.go) | Tỉ lệ 0 ở đầu, 1 ở cuối. Trong game gọi `world.Lerp`. |
| Tìm ô từ tọa độ, hoặc lấy tâm ô | [grid.Square](../../pkg/cozykit/grid/grid.go) | Nhận cạnh ô. Kết quả theo thứ tự hàng rồi cột. |
| Kiểm tra bấm trúng hoặc chồng lấn | [collision.Rect](../../pkg/cozykit/collision/collision.go) | Lấy cạnh trái và trên, bỏ cạnh phải và dưới. Hai cạnh chạm nhau có diện tích giao bằng 0. |
| Chạy vòng bước chân | [animation.WalkCycle](../../pkg/cozykit/animation/animation.go) | Advance nhận pha hiện tại, quãng đường, số giây đã trôi. Kết quả là pha mới. |
| Theo dõi nhân vật hoặc đổi vị trí chuột | [camera.Transform, Follow, Origin](../../pkg/cozykit/camera/camera.go) | Phân biệt tọa độ thế giới, pixel màn hình và pixel sau khi phóng đại. |
| Giữ phím để lặp hoặc đọc cần analog | [input.Repeat, Octants](../../pkg/cozykit/input/input.go) | Lấy số tick giữ phím hoặc hai giá trị trục đã đọc trong Update. |
| Xem vừa chuyển sang trạng thái nào | [state.History](../../pkg/cozykit/state/state.go) | Transition trả true khi thay đổi. Cập nhật lại cùng trạng thái giữ nguyên EnteredTick. |
| Xếp một hàng nút và bắt click | [ui.CenteredRow](../../pkg/cozykit/ui/ui.go) | Dùng Cell để vẽ, Hit để tìm chỉ số. Khe giữa hai nút trả -1. |
| Bỏ qua vật thể ngoài màn hình | [render.Margins](../../pkg/cozykit/render/render.go) | Tính Bounds một lần cho cả vòng lặp. Lề cho phép sprite còn nhìn thấy khi điểm neo ở ngoài. |
| Làm mờ hoặc trượt thông báo | [effects.FadeRGB, Slide](../../pkg/cozykit/effects/effects.go) | FadeRGB trả màu đã nhân alpha. Slide nhận điểm đầu, cuối và tiến độ. |

## Thêm vào tính năng mới

Từ thư mục dự án, import đúng gói cần dùng. Trong `internal/desktop` đã có kiểu `input`, vì vậy dùng bí danh `controls` cho gói nhập liệu.

```go
import (
    "cozyfarm.local/golang/pkg/cozykit/geometry"
    controls "cozyfarm.local/golang/pkg/cozykit/input"
)
```

Trong mã đã dùng `world.Vec`, ưu tiên các hàm [world.InRange, world.Lerp](../../internal/world/map.go). Khi một API nhận `geometry.Vec2`, đổi kiểu ở ranh giới bằng `geometry.Vec2(pos)`. Hai kiểu giữ cùng hai trường X và Y. Cách này tránh đổi kiểu dữ liệu lưu và giao thức của game.

## Khi công thức đúng mà game vẫn sai

- **Click lệch ô** — Kiểm tra xem đã đổi tọa độ màn hình sang thế giới đúng một lần chưa. X ứng với cột, Y ứng với hàng.
- **Nhân vật chưa tới nhưng đã tương tác** — Trong MMO, kiểm tra vị trí server đã xác nhận. Vị trí nội suy chỉ để vẽ.
- **Nhấn một lần nhưng thao tác lặp** — Dùng cạnh nhấn cho hành động một lần. Chỉ dùng Repeat cho thao tác thực sự cần lặp.
- **Animation thay đổi theo FPS** — Đưa giây vào WalkCycle và Follow. Progress nhận time.Duration. Không cộng thời gian gameplay trong Draw.
- **Đổi camera thấy giật ở mép** — Theo dõi mục tiêu đã nội suy, làm tròn tâm theo pixel rồi giới hạn toàn bộ vùng nhìn. Khi chuyển cảnh, đặt tâm về đích.

## Đọc thêm hoặc chạy thử

```powershell
go doc ./pkg/cozykit/camera
go test -count=1 -v -run '^Example' ./pkg/cozykit
go test -count=1 ./pkg/cozykit/...
```

Mỗi hàm public có mô tả tiếng Việt ngay trong mã. [Ví dụ có kiểm tra đầu ra](../../pkg/cozykit/example_test.go) là nơi bắt đầu nếu bạn thích học bằng cách chạy code.
