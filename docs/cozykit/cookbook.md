# Viết gameplay với CozyKit

[Tra API](README.md) · [Chạy ví dụ](../../pkg/cozykit/example_test.go) · [Cách đo](kiem-thu.md)

Các đoạn sau dùng tên gói như trong [tệp ví dụ](../../pkg/cozykit/example_test.go). Trong desktop, đổi tên import `input` thành `controls` để tránh trùng với kiểu đã có.

## 1. Người chơi đã đứng đủ gần giếng chưa?

```go
player := geometry.Vec2{X: 24, Y: 40}
well := geometry.Vec2{X: 49, Y: 40}
near := geometry.InRange(player, well, 25)
```

Hai điểm cách nhau đúng 25 nên `near` là true. Truyền 25, không cần tự bình phương. Nếu hai điểm đã là `world.Vec`, gọi thẳng `world.InRange(player, well, 25)`.

Trong [luồng châm bình](../../internal/desktop/mmo_refill_native.go), khoảng cách chỉ là một điều kiện. Vẫn phải kiểm tra cửa giếng hợp lệ, điểm đứng và trạng thái đã xác nhận.

## 2. Con trỏ ở ô nào khi camera đang zoom?

```go
view := camera.Transform{
    Target: geometry.Vec2{X: 320, Y: 180},
    Offset: geometry.Vec2{X: 640, Y: 360},
    Zoom:   2,
}
mouse := geometry.Vec2{X: 80, Y: 112}
point := view.World(mouse)
tiles := grid.Square(16)
row, col := tiles.Locate(point)
center := tiles.Center(row, col)
```

Điểm thế giới là (40, 56), thuộc **hàng 3, cột 2**. Tâm ô cũng là (40, 56). Điểm có X bằng -0,1 nằm ở cột -1. Hãy kiểm tra ô hợp lệ trước khi dùng làm chỉ số mảng. Trong River, dùng `river.Locate` và `Cell.Valid` để giữ đúng cấu hình của bản đồ.

## 3. Hiển thị chuyển động giữa hai gói tin

```go
t := timing.Progress(start, now, 100*time.Millisecond)
position := motion.Lerp(from, to, t)
```

Giả sử nhân vật đi từ X bằng 10 tới 50. Sau 25 ms, X hiển thị là 20. Sau 120 ms, X vẫn là 50 vì Progress chặn ở 1. Gọi riêng Lerp với t bằng 1,2 sẽ đi quá đích. Xem [hiển thị Farm](../../internal/desktop/mmo_movement_native.go) và [hiển thị Town](../../internal/desktop/mmo_town_presentation_native.go).

**Cần bám camera?** Với mục tiêu di chuyển từ `from` tới `to` trong `dt` giây, giữ lại kết quả cho lần gọi tiếp theo.

```go
follow := camera.Follow{Rate: math.Ln2 / 0.080, Snap: 0.002}
center = follow.Track(center, from, to, dt)
left := camera.Origin(int(math.Round(center.X*2)), 6400, 1280)
```

Khi mục tiêu dừng, cứ sau 80 ms khoảng cách còn lại giảm một nửa. Nếu sai số đủ nhỏ, Snap đưa tâm về đúng đích. Với màn hình rộng 1280 và bản đồ sau zoom rộng 6400, mép trái chạy từ 0 tới 5120. [Camera game](../../internal/world/camera.go) còn xử lý chuyển cảnh và kích thước vật lý.

## 4. Chờ lệnh nhưng không tự cộng phần thưởng

```go
until := timing.CooldownUntil(now, retryAt, 400*time.Millisecond)
```

Nếu server gợi ý chờ 600 ms, thời hạn cục bộ ở đây là 400 ms. Nếu gợi ý đã quá hạn, kết quả là `now`. Khi `now.Before(until)` còn đúng, UI vẫn chờ. Hết thời hạn chỉ cho phép thử lại theo [quy tắc của game](../../internal/desktop/mmo_cadence_native.go). Kết quả cuối cùng vẫn do server quyết định.

## 5. Tránh khởi động lại hoạt ảnh mỗi tick

```go
var action state.History[string]
action.Transition(5, "walk")
action.Transition(6, "walk")
cycle := animation.WalkCycle{
    Length: 63, Speed: 105, Epsilon: 0.01, MaxStep: 6,
}
next := cycle.Advance(62, 3, 1.0/60)
```

Nhân vật bắt đầu đi ở tick 5 và lần cập nhật gần nhất là tick 6. Pha 62 cộng 3 rồi quay vòng thành 2. Khi đã quyết định đi nhưng chưa nhận được độ dời đáng kể, Speed bù quãng đường theo giây. Khi dừng, game tự đưa pha về 0.

Trong [Player FSM](../../internal/desktop/mmo_player_native.go), trạng thái gồm cả khu vực. Vì thế chuyển từ đi ở Farm sang đi ở Town vẫn được tính là chuyển trạng thái.

## 6. Làm thanh chọn chín ô và lặp phím

```go
row := ui.CenteredRow(1280, 660, 9, 51, 47, 5)
first := row.Cell(0)
index := row.Hit(mouseX, mouseY)
```

Ô đầu rộng 51 pixel, từ X bằng 390 đến 440. X bằng 441 đã nằm trong khe hở, Hit trả -1. Dùng chính `row` để vẽ và bắt click. [Thanh công cụ hiện tại](../../internal/desktop/ui.go) dùng cách này.

```go
if controls.Repeat(heldTicks, 17, 4) {
    // Dịch con trỏ ở tick 1, 17, 21, 25...
}
```

Đếm từ 1 khi bắt đầu giữ. Khi đổi hướng, đặt lại bộ đếm. Không dùng lặp phím cho mua bán hoặc xác nhận đơn hàng.

## 7. Trượt một thông báo rồi làm mờ

```go
p := timing.Progress(start, now, duration)
x := effects.Slide(1067, 1001, p)
tint := effects.FadeRGB(255, 190, 80, 1-p)
```

Tại nửa thời gian, X là 1034. Các kênh màu đã nhân alpha. Nhân thêm lần nữa sẽ làm ảnh tối đi. Xem [hiệu ứng xưởng](../../internal/desktop/river_timed_workshop_feel.go).

## 8. Bỏ qua sprite ngoài màn hình

```go
bounds := render.Margins{Left: 16, Top: 16, Right: 16, Bottom: 16}.Bounds(640, 360)
visible := bounds.Contains(x, y)
```

Dùng tọa độ đã trừ gốc camera. Điểm X bằng -16 vẫn được xét vì hình có thể nhô vào màn hình. Tính bounds trước vòng lặp. Với vật thể có phần mở rộng độc lập như đồng cỏ, tiếp tục xét phần đó theo [quy tắc của cảnh](../../internal/desktop/river_art.go).
