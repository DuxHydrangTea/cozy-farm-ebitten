# CozyKit mở rộng Ebitengine

Chỉ làm trên main-mmo. Mỗi bước chạy lại test CozyKit và đo benchmark E tương ứng. Cuối chuỗi chạy toàn bộ game, thử EXE Windows trong thư mục riêng và build web. Giữ nguyên luật, nhịp tick, mạng và lưu game. Kiểm tra tích hợp trong chương trình mẫu trước khi cân nhắc thay đường chạy chính.

| Bước | Phần có sẵn | Việc cần làm và điều kiện kiểm tra |
|---|---|---|
| E1 | image.Point.In | Dùng chung quy ước mép phải và dưới mở, so với công thức cũ |
| E2 | image.Rectangle | Tách cầu nối client, chặn phụ thuộc ngược vào Ebitengine |
| E3 | GeoM, DrawImageOptions | Chiếu điểm neo, xoay, zoom và kiểm tra phép nghịch đảo |
| E4 | Image.SubImage | Cắt atlas có lề, kiểm tra chỉ số và vòng lặp theo tick |
| E5 | Key, StandardGamepadButton | Gộp thiết bị thành hành động, kiểm tra giữ và nhả |
| E6 | Game | Chuyển cảnh và modal, kiểm tra thứ tự vẽ và quyền cập nhật |
| E7 | DrawImage | Lọc ngoài khung và xếp ổn định cùng lớp theo chân |
| E8 | image.Rectangle, grid | Duyệt ô nhìn thấy và truy vấn va chạm, kể cả tọa độ âm |
| E9 | ColorScale | Nội suy và hạt có giới hạn, kiểm tra vòng đời |
| E10 | vector, ui.Row | Nút chuột và phím, kiểm tra khe hở, hủy thao tác |
| E11 | audio.Player, Image | Quản lý tài nguyên, kiểm tra giới hạn, lỗi và giải phóng |
| E12 | ebitenutil | Bảng chẩn đoán, demo, sổ tay và số đo |

Quy tắc áp dụng từ skill dự án

- ebitengine-game giữ thay đổi trạng thái ở Update và vẽ ở Draw.
- camera-systems dùng cùng phép chiếu cho hình và điểm trỏ.
- input-systems đọc hành động theo tên một lần mỗi tick.
- game-ui-ux giữ focus rõ ràng và chỉ chuyển input tới tầng trên.
- performance-optimization đo CPU và cấp phát trước khi kết luận.
- DESIGN_ENV dùng gốc chân khi xếp lớp, lấy kích thước và khoảng cách từ bên gọi. Không đặt vật thể hay sửa bản đồ của game.

## Chạy thử và kiểm chứng

- [Bài tương tác đầu tiên](index.html#e1) giải thích sự khác nhau giữa Go chuẩn, Ebitengine và phần mở rộng. [Demo](../../examples/cozykit/main.go) chạy bằng `go run ./examples/cozykit`. Phím mũi tên chọn hướng, Space hoặc chuột phát hạt, Esc tạm dừng và F3 bật chẩn đoán.
- [Mã nguồn](../../pkg/cozykit/ebitenkit) đi cùng các tệp test theo từng tính năng. E1 nằm trong audit_test.go ở thư mục cha. E5 và E11 dùng đầu vào giả lập. Không cần kết nối MMO hay tài nguyên riêng. Demo không phát âm thanh.
- Lớp client tùy chọn. Không chuyển game sang cơ chế nhận input, điều khiển cảnh hoặc vẽ mới. Server không import Ebitengine. E1 giữ phép so sánh hiện hành vì khác biệt giữa hai cách nhỏ và thay đổi theo lần đo.

~~~powershell
go test -count=1 ./pkg/cozykit/...
go test -count=3 -bench '^BenchmarkE' -benchmem -benchtime=200ms ./pkg/cozykit ./pkg/cozykit/ebitenkit
go run ./examples/cozykit -smoke
~~~

Trung vị ba lượt sau E12, Windows amd64, Intel Core i7-12650H. Đo CPU với dữ liệu mẫu. Không bao gồm thời gian GPU vẽ, phần cứng âm thanh hoặc thời gian đọc tệp. Với E12, một lần cấp phát định kỳ có thể bị làm tròn khi tính trung bình mỗi tick.

| Bước | Tác vụ | Trung vị |
|---|---|---|
| E1 | Kiểm tra điểm | stdlib 2.95 ns/op · kit 2.777 ns/op |
| E2 | Đổi vùng | 1.286 ns/op |
| E3 | Tạo tùy chọn vẽ, không xoay | native 6.489 ns/op · kit 12.46 ns/op |
| E4 | Tick và lấy frame đã cắt | 2.4 ns/op |
| E5 | 4 hành động, nguồn giả | 97.31 ns/op |
| E6 | Update tầng trên trong 2 tầng | 4.047 ns/op |
| E7 | Lọc 256, xếp 128 sprite | 12516.0 ns/op |
| E8 | 128 × 128 ô, thấy 300 | scan 30367.0 ns/op · region 718.7 ns/op |
| E9 | 64 hạt, gồm tick thu hồi | 3087.0 ns/op |
| E10 | Một lần nhấn và nhả | 13.97 ns/op |
| E11 | Chọn player giả thứ hai | 12.74 ns/op |
| E12 | Mỗi tick, định dạng mỗi 30 tick | 6.485 ns/op |

## Kết quả kiểm tra tại máy phát triển

- Sau từng bước đã chạy lại các test CozyKit và benchmark của bước đó. Bộ test toàn dự án ghi nhận 4.731 lượt qua, 90 bỏ qua theo điều kiện và 0 lỗi. Trong số test bỏ qua có nhóm cần PostgreSQL riêng và nhóm cần bật tài nguyên cục bộ. Các gói CozyKit được kiểm tra lại ba lượt sau khi chỉnh API âm thanh và phím.
- Đã kiểm tra go vet, gofmt, git diff --check và danh sách phụ thuộc server. Trình kiểm tra của skill Ebitengine báo 0 lỗi, 36 cảnh báo trên toàn dự án.
- EXE MMO mở tới cửa sổ đăng nhập và đóng bình thường trong thư mục riêng. Demo chạy tự động 30 tick. Cả hai build được cho WASM. Chưa chơi bằng tay cầm thật hay nghe âm thanh qua thiết bị.
- Đã kiểm tra cả 25 bài HTML trong Chrome ngoại tuyến ở chiều rộng 360 và 1.340 pixel. Các hình minh họa dùng JavaScript. Số đo trong bảng lấy từ Go.
