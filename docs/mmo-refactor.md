# Refactor MMO trên main-mmo

Giữ nguyên thao tác, thời gian, xác nhận của server và tương thích client cũ.
Mỗi bước chạy test hồi quy trước khi chuyển bước.

0. Đo baseline bằng go test ./... và benchmark desktop.
1. Gom input theo tick và tách điều kiện cho phép dự đoán, mở map, đọc nền.
2. Xác định thứ tự modal từ trạng thái thực, giữ hành vi Esc và chờ nhả phím.
3. Tách trạng thái kết nối, vị trí và hành động, giữ vòng đời socket.
4. Chuyển thông báo và XP sang event trình bày.
5. Tách thông số hình ảnh công cụ khỏi luật gameplay.
6. Đo lại, chỉ tối ưu truy vấn hoặc bộ đệm khi có số liệu.
7. Delta có phiên bản trên dữ liệu đã lọc, có đường lui snapshot đầy đủ.

Quy tắc skill áp dụng
- ebitengine-game và input-systems: lấy cạnh nhấn, nhả và trạng thái giữ trong Update. Draw không tiêu thụ input. Không thêm cửa sổ đệm lệnh.
- performance-optimization: đo trước và sau với cùng fixture, tách chi phí CPU và cấp phát khỏi thời gian chờ mạng. Benchmark không chứng minh FPS.

## Kiểm chứng từng bước

| Bước | Thay đổi và test |
| --- | --- |
| 0 | Chạy `go test ./...` trước khi sửa. Đo benchmark ba lần. |
| 1 | `TestMMOInputFrame`, `TestMMOInputMapPin`, `TestMMOCapabilitiesRefresh` kiểm tra phím đối hướng, cạnh nhấn, nhả chuột, ưu tiên tay cầm và thay đổi quyền trong tick. Text đăng nhập vẫn chỉ đọc khi ô nhập có focus. |
| 2 | `TestMMOModalCancellation` kiểm tra Esc khi F4 còn đang đọc. Stack tính từ chủ sở hữu để các kết quả bất đồng bộ giữ đúng thứ tự. Các panel vẫn xử lý hotkey và xác nhận theo thứ tự cũ. |
| 3 | `TestMMOStateMovement`, `TestMMOStateLocation`, `TestMMOStateRecovery` kiểm tra nhả phím, chuyển vùng và backoff. Không đóng socket chỉ vì đổi UI. |
| 4 | `TestMMOPresentationReplay` kiểm tra toast khi lặp snapshot, hết hạn và đổi preview. XP do snapshot đã duyệt phát ra. Town vẫn đối chiếu chuỗi thông báo cuối tick để tương thích các handler cũ. |
| 5 | `TestMMOToolSpec` kiểm tra cả bảy lệnh, bao gồm pose cũ của water_pattern và ranh giới 400 ms. Giữ nguyên cooldown, tốc độ và luật server. |
| 6 | `BenchmarkMMOInputRouting` và `BenchmarkRiverFarmCropDepth/warmed-gameplay` báo 0 allocs/op sau khởi tạo. Fixture cũ cấp phát 9.472 B/op do tạo slice sức chứa 128 cho 160 layer. Giữ nguyên benchmark cũ để đối chiếu. Chưa có bằng chứng cần spatial grid hay pool bổ sung. |
| 7 | `TestFarmDelta` kiểm tra tăng, giảm kích thước, sai base và dữ liệu lỗi. `TestFarmDeltaTCP` dùng server TCP loopback có xác thực giả lập, đổi CastSerial, đối chiếu projection với GET cũ và buộc cache miss. |

## Giao thức delta

Client MMO đề nghị `X-Cozy-Farm-Delta: blocks-v1` khi đọc nền bằng GET có validator.
Lần đầu vẫn nhận full. Trường hợp unchanged giữ nguyên. Chỉ dùng delta khi revision tăng,
schema khớp và còn base của đúng principal. Server lưu tối đa 64 chỉ mục hash theo block
4 KiB của JSON **sau khi lọc**. Không dùng StateDirtySet của DB, không lưu snapshot thô
trong cache và không thay đổi giao thức WebSocket v3.

Snapshot trên 2 MiB, thay đổi quá nhiều block, phiên bản lạ hoặc mất cache đều dùng full.
Client ghép vào bản sao, kiểm tra token, checksum, revision, schema và chạy lại validator
full. Delta lỗi đi qua đường xử lý lỗi và phục hồi hiện hữu. Không tự gửi lại lệnh gameplay.
Mẫu tổng hợp 640.153 byte đổi một byte cho delta 5.832 byte trước gzip. Đây là số liệu
codec, chưa đo chi phí đồng bộ thực tế trên PostgreSQL.

## Chạy lại

```powershell
$env:COZYFARM_MMO_TEST_DSN = ''
go test ./...
go vet ./internal/desktop ./internal/mmo/...
go test ./internal/desktop -run '^$' -bench 'MMO|RiverFarmCropDepth' -benchmem -count=3 -benchtime=100ms
python .agents/skills/ebitengine-game/scripts/check_ebitengine.py .
```

Đã build cmd/cozyfarm vào thư mục tạm riêng, đặt APPDATA, LOCALAPPDATA, TEMP và TMP
vào thư mục đó, chạy --mmo với endpoint loopback và đóng cửa sổ đăng nhập bình thường.
Không đăng nhập tài khoản thật, không kiểm thử tay cầm vật lý. Scan Ebitengine báo
0 lỗi và 40 cảnh báo toàn repo, trong đó có đồng hồ thời gian thực cho deadline mạng và HUD.
