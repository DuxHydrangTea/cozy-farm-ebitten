# CozyKit DevTools · E20–E28

Triển khai tuần tự trên main-mmo. Mỗi bước chạy test kiến trúc, hồi quy diagnostics và benchmark riêng. Kiểm tra thêm bộ tích hợp và toàn dự án cuối chuỗi. Không thay giao thức, quy tắc, save, RNG hay đường chạy mặc định.

| Bước | Công việc | Kiểm chứng |
|---|---|---|
| E20 | Log cấu trúc, bộ đệm vòng, JSONL | Mức lọc, xoay tệp, không nhận nội dung bí mật |
| E21 | Console lệnh định sẵn | Không nhập lệnh tùy ý hoặc chiếm phím gameplay |
| E22 | Thời gian CPU và bộ nhớ | Cửa sổ mẫu, đơn vị, phân vị |
| E23 | Player FSM | Farm, Town, Indoor, chuyển trạng thái |
| E24 | Thế giới | Đọc dữ liệu có sẵn, không sửa mô phỏng |
| E25 | Mạng | Chỉ thống kê bộ đếm, không lưu nội dung |
| E26 | Timeline | Thứ tự, tick và giới hạn bộ nhớ |
| E27 | Báo cáo cho người và agent | Phiên bản, snapshot nguyên vẹn, lỗi và panic |
| E28 | Dashboard và client | Bản thường không kèm DevTools, smoke riêng trên Windows, HTML |

Các quy tắc từ skill dự án được áp dụng

- ebitengine-game giữ Update và Draw độc lập, không ghi file trên đường vẽ.
- performance-optimization đo chi phí bằng benchmark trước khi nhận định.
- input-systems dành phím riêng cho hành động debug, chỉ nhận cạnh khi có focus.
- game-ui-ux dùng bảng có tiêu đề, phím rõ ràng và có thể ẩn để không che game.

## Mở dashboard

Bản desktop MMO dành cho phát triển. Đứng tại thư mục gốc, chạy trong PowerShell. Thư mục cha cần tồn tại. Bỏ biến môi trường nếu muốn dùng thư mục tạm. Dùng máy chủ thử nghiệm và tài khoản thử riêng khi cần vào thế giới.

~~~powershell
$env:COZY_DEVTOOLS_DIR = $env:TEMP
go run -tags cozydev ./cmd/cozyfarm --mmo
~~~

Mỗi lần chạy tạo một thư mục cozydev-* riêng và in đường dẫn ra stderr. Bản không có tag không khởi tạo các công cụ. Không cần cài plugin hoặc mở cổng. Dashboard không dừng game. Thanh ở góc phải có thể che một phần thế giới. Phím chỉ hoạt động khi cửa sổ có focus.

| Phím | Tác dụng |
|---|---|
| F8 | Ẩn hoặc hiện giao diện. Dữ liệu tiếp tục được thu. |
| F9 | Chuyển bảng Overview, Console, Performance, Player, World, Network, Timeline, Reports |
| F10 / F11 | Trong Console, chọn rồi chạy lệnh cố định |
| F12 | Xuất manual.json kể cả khi dashboard ẩn |

Console có help, player.inspect, world.inspect, network.stats, performance, timeline, log.debug, log.info, log.clear và report.export. Lệnh xóa chỉ tác động bản sao log trong RAM. Không nhận mã lệnh từ agent.

## Dành cho AI agent

Dùng **đúng thư mục của phiên được phép đọc**. Không quét vị trí lưu game hoặc tìm phiên khác. Thay đường dẫn bên dưới bằng đường dẫn do bản dev in ra. Công cụ đọc offline trả một giá trị JSON trên stdout, thông báo lỗi trên stderr và exit code khác 0 khi báo cáo không đọc được hoặc kiểm tra cơ bản thất bại.

~~~powershell
$session = 'C:\duong-dan-phien\cozydev-123'
$file = Join-Path $session 'latest.json'
Test-Json -Path $file -SchemaFile docs/cozykit/devtools.schema.json
go run ./cmd/cozydiag $file
go run ./cmd/cozydiag -section player $file
go run ./cmd/cozydiag -section world $file
go run ./cmd/cozydiag -section network $file
go run ./cmd/cozydiag -section performance $file
go run ./cmd/cozydiag -section timeline -after 0 $file
go run ./cmd/cozydiag -section logs -module network $file
~~~

[Hợp đồng JSON Schema](devtools.schema.json) áp dụng cho report, không áp dụng từng dòng JSONL. CLI xác minh phiên bản, timestamp, lý do và thứ tự timeline. Để kiểm tra đủ các trường, dùng JSON Schema. CLI chỉ nhận một file tường minh. Không tự động gửi dữ liệu ra ngoài.

1. Đọc schema, at_utc, reason và tick trước. latest.json được ghi ở tick 1, mỗi 60 tick và khi thoát bình thường. F12 tạo manual.json. Mỗi tên file chỉ giữ bản mới nhất. Nếu reason là stop, error hoặc panic, dữ liệu thuộc phiên đã kết thúc. Đọc thêm crash.json khi có lỗi. Khi file đang được thay, có thể thử lại nếu hệ điều hành báo tệp bận.
2. Kiểm tra log_dropped, log_errors, snapshot_skipped và snapshot_errors. Mỗi vòng RAM lưu tối đa 256 mục. Dùng seq để lấy phần mới, không dùng tick làm con trỏ vì nhiều sự kiện chung tick. Đặt lại mốc khi đổi phiên. Nếu seq đầu vượt mốc + 1, báo rõ thiếu lịch sử. Các sự kiện ghi theo quan sát cuối tick, không phải replay đầy đủ.
3. Với nhân vật đứng yên, đối chiếu scene, action, previous, entered_tick, focused, neutral_required, intent và pose_valid. Bỏ qua tọa độ khi không có pose. World chỉ đọc thông tin ô Farm khi hover đúng. Town có số peer, Indoor chỉ có FSM và pose khi có socket hợp lệ.
4. Khi chậm, so p95_us và max_us trong 120 mẫu gần nhất. Frame 60 Hz có khoảng 16.667 micro giây. Chỉ đo thời gian CPU của hai callback gốc, không đo GPU hay tổng thời gian khung. Thông tin runtime lấy mỗi 30 tick. Chi phí overlay và worker vẫn có thể ảnh hưởng quá trình đo.
5. Với mạng, bộ đếm tích lũy cho client HTTP gắn vào RunMMO. http_body_out dùng ContentLength khai báo, http_body_in là số byte body đã đọc. WS tính byte luồng nâng cấp, không giải mã payload. header_us bao gồm chờ header hoặc lỗi, header_delta_us là chênh lệch hai lần gần nhất, không phải RTT. socket_present không chứng minh kết nối còn sống. visual_gap phản ánh cả nội suy. Không suy diễn server chấp nhận lệnh từ network.complete.
6. events.jsonl chứa time, level, msg, schema, tick và value. Đọc .1 trước tệp hiện tại nếu cần. Mỗi tệp tối đa 1 MiB. Log level DEBUG thêm thao tác primary và interact ngoài màn đăng nhập. Báo cáo không bao gồm mật khẩu, token, phím gõ, URL, payload, danh tính hoặc save. Vẫn coi tọa độ và hoạt động trong game là dữ liệu riêng của phiên.
7. Khi RunGame trả lỗi hoặc panic được bắt trong vòng game, crash.json chứa ảnh chụp trạng thái gần nhất. Với panic có thêm tên hàm và dòng, sau đó panic được phát lại. Không chặn lỗi ở goroutine khác, lỗi trước khi tạo phiên, kill hoặc mất điện. Không đưa stderr thô vào báo cáo.

## Tái kiểm tra

~~~powershell
go test -count=1 ./...
go test -tags cozydev -count=1 ./pkg/cozykit/... ./internal/desktop ./internal/mmo/client ./cmd/cozydiag ./cmd/cozyfarm
go test -tags cozydev -run '^$' -bench '^BenchmarkE2[0-8]' -benchmem -benchtime=200ms -count=3 ./pkg/cozykit/diagnostics ./internal/desktop ./internal/mmo/client
~~~

Trung vị ba lượt trên Windows amd64, Intel Core i7-12650H. Đo riêng từng thao tác, không suy ra FPS. E20 chỉ đo ghi RAM. E27 đo mã hóa trên worker, E28 đo tạo danh sách dòng khi làm mới bảng.

| Bước | Thao tác | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| E20 | Ghi một sự kiện vào RAM | 123.6 | 0 | 0 |
| E21 | Chọn lệnh player.inspect | 20.27 | 0 | 0 |
| E22 | Thêm một mẫu thời gian | 15.71 | 0 | 0 |
| E23 | Đọc pose Farm | 17.72 | 0 | 0 |
| E24 | Tra một ô trong Farm | 13.97 | 0 | 0 |
| E25 | Cộng byte vào bộ đếm WS | 18.05 | 0 | 0 |
| E26 | Quan sát tick không đổi | 18.19 | 0 | 0 |
| E27 | Mã hóa báo cáo 128 sự kiện | 65997.0 | 13732 | 3 |
| E28 | Soạn nội dung bảng hiệu năng | 1613.0 | 440 | 12 |

## Kết quả E20–E28

- Sau mỗi bước chạy test hồi quy liên quan cùng benchmark của bước đó. Bộ test toàn dự án ghi nhận 4.745 lượt qua, 90 bỏ qua, không có lỗi. Sau khi bổ sung lọc module và sự kiện, chạy lại test cho các gói liên quan, cả nhóm desktop và client với cozydev. Các benchmark cuối chạy ba lượt.
- Kiểm tra EXE thường và EXE cozydev trong thư mục tạm, chỉ tới màn hình đăng nhập rồi thoát. Bản thường không phụ thuộc diagnostics hoặc dashboard. Báo cáo của phiên phát triển khớp JSON Schema. CLI đọc được trạng thái, timeline và log theo module.
- Đã kiểm tra go vet cả hai cấu hình. Script của skill Ebitengine báo 0 lỗi và 40 cảnh báo, gồm 4 vị trí mới dùng đồng hồ để đo thời gian callback. Các số đo không tham gia mô phỏng.
- Chrome ngoại tuyến kiểm tra 41 bài ở 360 và 1.340 pixel. Không thử bằng tài khoản thật. Chưa đo độ trễ hoặc FPS trong phiên MMO nhiều người.
