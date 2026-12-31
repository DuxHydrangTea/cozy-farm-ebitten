# Kiểm tra CozyKit

Xem [kiểm tra bản đồ E13–E19](tilemap.md) và [kết quả E1–E12 và cách chạy demo](ebitenkit.md). Các số liệu K bên dưới dành cho phần lõi.

Mốc so sánh là `bf27b6b` trên `main-mmo`. Thư viện dùng chung module và kiến trúc CPU với game. Kết quả cục bộ dùng Go 1.27.0 trên Windows amd64, Intel Core i7-12650H. Phiên bản khai báo trong `go.mod` vẫn giữ nguyên.

## Chạy khi sửa một công thức

Từ thư mục gốc, chạy ví dụ và test trước, sau đó đo ba lần trên cùng máy.

```powershell
go test -count=1 ./pkg/cozykit/...
go test -count=1 ./internal/world ./internal/mmo/prediction
go test -count=1 ./internal/desktop -run '^Test(MMO(Player|Replay|Input|Walk|FarmPresentation|TownVisual)|.*Camera|.*Slot|.*Waypoint)'
go test -run '^$' -bench '^BenchmarkK' -benchmem -benchtime=300ms -count=3 ./pkg/cozykit
```

Muốn kiểm tra riêng cách bắt click, thay mẫu benchmark bằng `^BenchmarkK7Hit$`. Trong kết quả, `old` chạy công thức đối chiếu và `kit` gọi API mới. Xem cả thời gian và cột `allocs/op`. Đo cùng dữ liệu và cùng thời lượng. Tránh kết luận từ một lượt đơn lẻ.

## Kết quả theo phase

K1 chạy test world và prediction trước khi tách. Ba lượt benchmark desktop cho trung vị hover dày 8.349 ns, camera ghim dùng vị trí trực tiếp 15,27 ns và định tuyến input 63,21 ns. Đây là các luồng tích hợp. Bảng bên dưới đo riêng từng công thức sau khi tích hợp xong với 300 ms mỗi lượt và 3 lượt. Dùng dấu phẩy làm dấu thập phân.

| Phase | Test đối chiếu | Công thức gốc (ns/lần) | CozyKit (ns/lần) |
|---|---|---:|---:|
| K2 | Khoảng cách, bán kính đúng biên và giới hạn | 1,73 | 1,69 |
| K3 | Tiến độ thời gian, mốc thử lại và nội suy | 24,82 | 22,57 |
| K4 | Đổi điểm sang ô, tọa độ âm và mép ô | 4,04 | 3,85 |
| K5 | Quay vòng bước chân, 10.000 bước và biên số thực | 8,37 | 2,51 |
| K6 | Tính mép camera, làm tròn, bản đồ nhỏ và theo dõi | 3,74 | 4,12 |
| K7 | Bắt click trên thanh 9 ô, gồm cả khoảng trống | 24,03 | 4,64 |
| K8 | Nội suy hiệu ứng trượt theo tiến độ | 8,22 | 4,62 |
| K9 | Nối thời gian, vị trí, camera và tọa độ con trỏ | Chưa có luồng độc lập | 21,46 |

Các phép đo đều báo 0 cấp phát heap mỗi lần gọi. K9 có thêm test ngân sách cấp phát. Các kết quả không đại diện cho thời gian vẽ cả khung hình.

- K5 dùng nhánh trả thẳng hoặc trừ một chu kỳ khi đủ điều kiện. Giá trị khác vẫn đi qua `math.Mod`. Đối chiếu cả bit dấu của số 0.
- K7 tính trực tiếp chỉ số ô qua khoảng cách tới đầu hàng. Đối chiếu với cách dựng và duyệt chín ô ở bốn độ rộng 320, 960, 1280 và 1281 pixel.
- K8 gom phép giới hạn tiến độ vào `mathx.Unit` với min/max có sẵn của Go. So sánh kênh màu và vị trí với công thức cũ, kể cả khi tiến độ vượt [0,1].
- K6 giữ thứ tự làm tròn trước khi chặn biên. Tách hai bước để trình biên dịch nội tuyến phép giới hạn. Trung vị ở lượt tổng hợp cao hơn 0,38 ns. Các test kiểm tra theo dõi ở 30, 60 và 144 Hz.

## Trước khi tích hợp vào game

```powershell
go vet -p 2 ./...
go test -count=1 -p 2 ./...
```

Test GPU dùng tài nguyên tại máy và đầu ra tạm riêng. Test PostgreSQL cần cơ sở dữ liệu thử độc lập. Không dùng dữ liệu chơi thật. Các lần kiểm tra input bằng mã mô phỏng không xác nhận tay cầm vật lý.

## Tổng kết lần chạy cục bộ

Toàn bộ dự án có 4.718 test và subtest đạt, 90 bỏ qua, 0 thất bại. Các gói con dùng chung bộ test tại `pkg/cozykit`, do đó Go có thể ghi `[no test files]` khi liệt kê từng gói con. Chạy test từ gói gốc với tùy chọn đo tất cả gói con.

```powershell
go test -count=1 '-coverpkg=cozyfarm.local/golang/pkg/cozykit/...' ./pkg/cozykit
```

Sau lần chạy toàn bộ, đã bổ sung trường hợp biên ngay trong test camera và UI, rồi chạy lại test, vet và benchmark K9 cho thư viện. Kết quả đạt 100% số câu lệnh của CozyKit được thực thi khi test. Chỉ số này không chứng minh đã bao phủ mọi tổ hợp đầu vào hoặc mọi tình huống trong game.

## Quy tắc thực hành trong repo

- `ebitengine-game` đặt xử lý input và quyết định gameplay trong Update. Draw lấy dữ liệu hiển thị.
- `input-systems` tách cạnh nhấn khỏi trạng thái giữ và kiểm tra ngưỡng vùng chết.
- `camera-systems` giới hạn cả vùng nhìn sau zoom, kiểm tra chuyển động ở nhiều tần số.
- `performance-optimization` đo cùng tình huống ít nhất ba lần trước và sau khi đổi cách tính.

## Đối chiếu trong game

Khi chạy cùng lúc với test GPU và các gói khác, thời gian của các benchmark desktop tăng mạnh, kể cả đường chạy đối chứng. Để hạn chế sai số, một bản test tạm dùng Go overlay đã chạy lại các hàm cũ lấy từ Git và các hàm mới trong cùng tiến trình cho mỗi cặp. Mỗi bên chạy 5 lần, 300 ms mỗi lần. Các phần còn lại của game dùng chung mã hiện tại.

| Đường chạy | Trung vị cũ | Trung vị mới |
|---|---:|---:|
| Vị trí nhãn cây trên ruộng dày | 20,681 µs | 20,659 µs |
| Vị trí ghim và camera | 29,38 ns | 26,36 ns |
| Đối chứng định tuyến input, cùng mã | 65,48 ns | 73,14 ns |

Mức dao động của đối chứng cho thấy chưa thể kết luận tốc độ toàn game từ các chênh lệch nhỏ. Ba thay đổi có mức cải thiện rõ và cùng chiều trong các lượt đo riêng là vòng bước chân, tìm ô trên thanh chọn và hiệu ứng trượt.

- 5.000 vị trí nhãn ngẫu nhiên với hạt giống cố định đều trùng kết quả của mã cũ.
- Năm test GPU Windows chạy từng tiến trình riêng cho bản đồ, di chuyển Farm, Town hai client, thao tác gửi lệnh và nhãn cây. CRC32 trên bộ đệm RGBA của bản đồ 3200 × 2048 vẫn là `8aae5dbc` trên máy này.
- Đã mở và đóng cửa sổ Online từ bản Windows mới biên dịch trong thư mục cách ly. Bản WebAssembly đã biên dịch thành công. Chưa chạy thử trên trình duyệt.
- Các kiểm tra tạm bằng overlay dùng để đối chiếu một lần khi di chuyển code. Các test và benchmark K2–K9 trong [thư mục thư viện](../../pkg/cozykit/) có thể chạy lại bằng lệnh ở đầu trang.
