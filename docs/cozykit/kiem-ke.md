# Kiểm kê trước khi tách CozyKit

Mốc `bf27b6b` trên `main-mmo`. Đã duyệt 1485 tệp Go Git quản lý, gồm 784 tệp test. Bảng đếm dấu hiệu trong 701 tệp còn lại bằng tên hàm, biến và phép toán. Một tệp có thể xuất hiện ở nhiều nhóm. Số lần khớp chỉ dùng để tìm nơi cần đọc, có thể gồm cả chú thích.

| Nhóm | Số tệp | Lần khớp | Các tệp có nhiều dấu hiệu |
|---|---:|---:|---|
| Toán và vector | 155 | 398 | `internal/mmo/prediction/prediction.go`, `internal/desktop/mmo_movement_native.go`, `internal/mmo/client/indoor_transport.go` |
| Thời gian | 48 | 174 | `internal/mmo/farmservice/cadence.go`, `internal/mmo/prediction/prediction.go`, `internal/desktop/mmo_farm_display_handoff_native.go` |
| Lưới và va chạm | 125 | 636 | `internal/landground/geometry.go`, `internal/world/river/shore_contour.go`, `internal/desktop/river_pen_decor.go` |
| Chuyển động | 94 | 227 | `internal/desktop/river.go`, `internal/desktop/mmo_movement_native.go`, `internal/desktop/river_interior.go` |
| Camera | 80 | 592 | `internal/desktop/river_town_art.go`, `internal/studio/studio.go`, `internal/desktop/river_art.go` |
| Input và trạng thái | 104 | 502 | `internal/desktop/river.go`, `internal/desktop/river_waypoint.go`, `internal/desktop/river_fishing.go` |
| Hiệu ứng | 66 | 280 | `internal/desktop/river_art.go`, `internal/desktop/river_tree_fx.go`, `internal/desktop/river_wind.go` |

## Phạm vi và thứ tự

| Phase | Phần có thể dùng lại | Phần giữ trong game |
|---|---|---|
| K1 | Kiểm kê, đo mốc, khóa hành vi biên | `internal/world`, `internal/desktop` và `internal/mmo` là bên gọi |
| K2 | Phép toán vector, khoảng cách, giới hạn và đường cong chuyển động | Đơn vị, bán kính tương tác và kiểu dữ liệu lưu |
| K3 | Tỉ lệ thời gian, hạn chờ và nội suy vị trí | Thời điểm bắt đầu, kết nối, xác nhận từ server |
| K4 | Đổi điểm sang ô, tâm ô và giao hình chữ nhật | Kích thước bản đồ, đường đi, vật cản và thứ tự quét |
| K5 | Bước chân và chuyển động theo đoạn | Quyết định khi nào đi, hướng mặt và thời gian giữ dáng |
| K6 | Camera, phép đổi tọa độ, giới hạn vùng nhìn | Điểm theo dõi, độ lệch Town và màn hình xem cây |
| K7 | Phím lặp, chuyển trạng thái và vùng bấm | Ưu tiên modal, quyền điều khiển, trạng thái riêng từng khu vực |
| K8 | Hiệu ứng theo tiến độ và kiểm tra vùng vẽ | Sprite, thứ tự lớp, màu và hiệu ứng riêng từng cảnh |
| K9 | Ví dụ chạy được, hướng dẫn và kiểm tra phụ thuộc | Test hồi quy tích hợp trong dự án |

Giữ nguyên luật kinh tế, crop, fishing, giao thức, xác thực, lưu game, đồng bộ, dự đoán va chạm và dữ liệu nội dung. Chưa đưa cấu trúc dùng một lần, bộ nhớ đệm gắn với snapshot, asset hay mã sinh tự động vào thư viện. K10 tách module độc lập là tùy chọn sau khi API ổn định.

## Nên sửa ở đâu?

Khi tìm một lỗi, bắt đầu từ nơi game quyết định quy tắc. Chỉ mở CozyKit khi cần kiểm tra chính phép tính.

| Hiện tượng | Nơi đặt quy tắc trong game | Hàm thư viện |
|---|---|---|
| Đứng xa vẫn có thể xây | [Xây dựng](../../internal/desktop/mmo_build_native.go) và [công trình đặc biệt](../../internal/desktop/mmo_special_build_native.go) | `geometry.InRange` |
| Đứng gần giếng nhưng không châm được bình | [Châm nước](../../internal/desktop/mmo_refill_native.go) | `geometry.InRange` |
| Chờ thử lại quá lâu | [Nhịp dùng công cụ](../../internal/desktop/mmo_cadence_native.go) | `timing.CooldownUntil` |
| Sai vị trí giữa hai bản tin | [Prediction](../../internal/mmo/prediction/prediction.go) và [Town](../../internal/desktop/mmo_town_presentation_native.go) | `timing.Progress`, `motion.Lerp` |
| Chọn nhầm ô | [Đất River](../../internal/world/river/land.go) và [camera](../../internal/desktop/river.go) | `grid.Square`, `camera.Origin` |
| Nhãn che nhân vật | [Nhãn cây trồng](../../internal/desktop/river_crop_hover.go) | `collision.Rect.OverlapArea` |
| Bước chân trượt khi dừng | [Đi bộ MMO](../../internal/desktop/mmo_movement_native.go) và [thông số](../../internal/desktop/mmo_tool_spec_native.go) | `animation.WalkCycle.Advance` |
| Camera lệch khi ở Town | [Phố](../../internal/desktop/river_town_art.go) | `camera.Origin` |
| Phím di chuyển quá nhanh khi đặt ghim | [Ghim bản đồ](../../internal/desktop/river_waypoint.go) | `input.Repeat` |
| Bấm vào khe giữa hai nút | [Thanh chọn](../../internal/desktop/ui.go) | `ui.Row.Hit` |
| Đổi khu vực nhưng còn giữ hướng cũ | [Player FSM](../../internal/desktop/mmo_player_native.go) | `state.History.Transition` |
| Vật thể mất khi tới mép màn hình | [Vẽ nông trại](../../internal/desktop/river_art.go) | `render.Margins.Bounds` |
| Ong đổi tốc độ hoặc ảnh quá tối | [Ong](../../internal/desktop/river_hive_bees.go) và [màu ảnh](../../internal/desktop/studio_weather.go) | `mathx.SmoothStep`, `effects.FadeRGB` |

## Chỉ tách thêm khi xuất hiện nhu cầu

- [Chọn phần tư ô đường](../../internal/landground/geometry.go) và [đường bờ](../../internal/world/river/shore_contour.go) phụ thuộc bộ ô và quy tắc nối địa hình. Chỉ tổng quát hóa nếu có bản đồ khác dùng cùng quy ước.
- [Đi vòng góc khi dự đoán](../../internal/mmo/prediction/prediction.go) phải đi đúng thứ tự trục của mô phỏng. Nội suy đường thẳng chỉ thay phần tính tọa độ giữa hai đầu đoạn.
- [Nhịp lệnh server](../../internal/mmo/farmservice/cadence.go) có ràng buộc giao dịch riêng. Dùng thời hạn hiển thị phía client cho nhịp này sẽ làm sai quyền quyết định.
- [Hiệu ứng cây](../../internal/desktop/river_tree_fx.go), [gió](../../internal/desktop/river_wind.go) và thứ tự vẽ phụ thuộc tài nguyên và cảnh. Cần đo chi phí thật trước khi cân nhắc bộ đệm hoặc pool dùng chung.
