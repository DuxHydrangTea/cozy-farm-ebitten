# River: cấu hình nội dung v1

Game đọc một bộ JSON trong **`content/river/` bên cạnh `cozy_farm.exe`** khi khởi động. Sửa JSON rồi mở lại game; không cần build lại Go. Nếu chỉ phát hành EXE và thư mục đó hoàn toàn không có, game dùng bộ đã đóng gói. Nếu có thư mục nhưng thiếu/sai file, game dừng và báo lỗi, **không âm thầm dùng bản mặc định**. Gói lịch sử chỉ có ba file sẽ dùng phố mặc định; nếu file phố có mặt nhưng sai, game báo lỗi. Phân phối đủ bốn file để client/server dùng cùng nội dung.

| Tệp | Sửa khi cần |
| --- | --- |
| `objects.v1.json` | Khung cắt PNG, tên/ID sprite, kích thước dành chỗ trên lưới, hình chặn, chân chuồng, cột và bản lề cổng. |
| `trees.v1.json` | Loài cây có ID riêng, sprite, độ lệch chân hình, hộp gốc, quy tắc chọn loài ở vườn mới. |
| `terrain.v1.json` | Dấu chân player, atlas bờ, các vùng pixel cỏ/đất/nước và quy tắc ghép mép. `shore.collision` điều khiển đường chặn nước; atlas và `blocked_rows_hex` vẫn phục vụ vẽ màu bờ và đọc lại quy tắc va chạm của bản cũ. |
| [`town.v1.json`](river-town-content.md) | Khu phố, đường, quảng trường, cổng, công trình, NPC, quầy mua và quầy bán. |

**Hai hệ tọa độ khác nhau:** `source` của sprite là `[x, y, rộng, cao]` tính từ góc trên trái ảnh. Một hộp chặn là `[trái, trên, phải, dưới]`, đơn vị **pixel gốc** trước zoom, tương đối với điểm neo của vật. Mép phải/dưới của hộp vật thể không thuộc vùng chặn. Kích thước chiếm chỗ của công trình tính theo **ô 16×16**, không phải kích thước hộp chặn hay kích thước ảnh. Hộp gốc cây chỉ bao phần thân tiếp đất, không bao tán/bóng.

## Đổi đường va chạm bờ sông/hồ

Trong `terrain.v1.json`, cấu hình dưới đây nằm bên trong `shore`:

```json
"collision": { "profile": "straight_contour", "inset_pixels": 4 }
```

`inset_pixels` nhận số nguyên 0–7, đơn vị pixel gốc. Tăng số này để đường chặn lùi thêm về phía nước trên đoạn bờ thẳng. Chuyển động dùng các vùng chặn nối bằng đoạn thẳng; **F8 vẽ mép ngoài của cùng các vùng này**, gồm cả đoạn chéo. Không cần sửa ảnh hoặc vẽ collision theo từng bậc pixel. Cầu và sàn gỗ vẫn là lối đi, thác vẫn chặn; lưới xây/trồng không đổi. File v1 cũ chưa có `collision` vẫn dùng được: game lấy `lip_pixels` làm độ lùi mặc định.

Mặt nạ `shore.atlas.blocked_rows_hex` là dữ liệu **ảnh atlas**, không phải đường va chạm mới. Nếu thay atlas, hãy cập nhật mặt nạ tương ứng (bit thấp nhất của hàng là x=0) rồi kiểm tra riêng hình và đường F8. Chạy `--river-debug --scene shore-lake` để xem bờ, `--scene shore-bridge` để xem lối qua cầu; cả hai đều không dùng save đang chơi.

### Bến gỗ cạnh thuyền

Đây là bến cụt phía tây hồ, khác với cầu bắc ngang sông. Mặt ván 6×2 ô là phần đi được; mép dưới, đầu cọc và dây buộc thuyền là hình trang trí, không kéo dài mặt sàn ra nước. Thuyền không phải phương tiện di chuyển trong bản này.

Trong `terrain.v1.json`, mục `dock` đặt khung ván, các mảnh viền/cọc và điểm neo thuyền. Sửa vị trí thuyền so với cạnh đông của bến, không so với góc ảnh trên màn hình. Trong `dock.rim`, `north` và `south` mỗi bên lấy `west`, `body`, `east` từ atlas ghi ở `asset`. Miếng giữa được lặp vừa khít giữa hai đầu: cả dải phải chạy trọn 96 px, kể cả đoạn nằm trên đất. Bản tùy chỉnh cũ đã khai báo `dock` mà không có `rim` vẫn giữ kiểu vẽ cũ. Nếu đầu cọc phía tây bị ngắt giữa thân, có thể khai báo `west_tail` là một khung PNG tiếp nối ngay dưới `west`. Chỉ cắt phần gỗ và vùng trong suốt quanh chân cọc, không lấy màu nước từ ô kế bên. Đây là hình trang trí, không mở rộng sàn đi được. Chỉ các trụ đỡ nhô xuống nước mới phụ thuộc ô bên cạnh có nước hay không. Ván viền và góc nối không phải hàng rào; lối vào ở giữa cạnh tây vẫn thông.

Dùng `--river-debug --scene shore-dock` để soi va chạm; `--scene shore-dock-off` cho cùng góc nhìn không có F8. Cả hai không dùng save đang chơi.

## Thêm một loài cây, không sửa Go

1. Sao chép ba tệp `*.v1.json` từ `content/river/` sang một thư mục thử, ví dụ `D:\farm-content-demo`. Giữ các định nghĩa đang được save sử dụng.
2. Thêm mục dưới đây vào mảng `types` trong **bản sao** của `trees.v1.json`. `tree.maple` là type mới có ID riêng; `oak` chỉ là nhóm hành vi cây tự nhiên có sẵn. Ví dụ tái sử dụng sprite `birch` để không cần ảnh mới.

   ```json
   {"id":"tree.maple","name":"Cây phong thử","base":"oak","sprite":"birch","draw_shift":[-1,-2],"root":[-5,-4,3,0]}
   ```

3. Để cây xuất hiện trong **farm mới**, thêm mục này **trước** luật tổng quát của `oak` trong mảng `rules`. Ô `cột 81, hàng 49` có cây nhóm oak trong farm khởi tạo. Vùng là `[cột trái, hàng trên, cột phải, hàng dưới]`, bao gồm hai đầu. Các luật chọn loại cây trong vị trí sinh cây hợp lệ, không biến ô bất kỳ thành cây.

   ```json
   {"type":"tree.maple","zone":[81,49,81,49]}
   ```

4. Tại thư mục chứa EXE, chạy:

   ```powershell
   .\cozy_farm.exe --river-content-check --content D:\farm-content-demo --assets .\assets
   .\cozy_farm.exe --river-debug --content D:\farm-content-demo --scene content-tree:tree.maple
   ```

   Dòng đầu kiểm tra JSON, liên kết sprite và kích thước frame so với PNG thật rồi in digest. Dòng sau mở farm thử không ghi save, đặt camera ở cây và bật F8. `content-tree-off:tree.maple` là cùng cảnh không có đường viền. `--river-preview --content D:\farm-content-demo` mở farm mới để đi thử bình thường. Nếu muốn dùng ảnh của chính mình, khai báo thêm một sprite ID, đường dẫn PNG **tương đối với thư mục assets** và khung cắt trong `objects.v1.json`, rồi dùng sprite ID đó trong định nghĩa cây.

## Tương thích và game online

- Đổi cách viết tên hiển thị, không đổi ID của nội dung đã phát hành. Save cũ dùng các mã số kho/nhà cũ; cây mới có ID chuỗi riêng. Chỉ thay thứ tự **định nghĩa type** không đổi cây đã lưu; đổi thứ tự **rule** có chủ đích có thể đổi cây trên farm mới. Không xóa ID đang xuất hiện trong save.
- Bỏ `--assets` nếu chỉ cần kiểm tra cấu hình và lấy digest: không cần GPU, ảnh hay save. Các tiến trình muốn mô phỏng cùng thế giới nên so sánh cả **phiên bản mã game** và **digest nội dung** trước khi nhận người chơi. Digest nhận diện JSON đã phân tích, **không** chứng thực máy khách hoặc nội dung từng file PNG.
- Phía Go có thể dùng `rivercontent.LoadDir(dir)`, đọc `Digest()`, rồi gọi `river.UseContent(registry)` **trước** khi tạo/mở world. Một tiến trình dùng một bộ cấu hình khi chơi; chưa hỗ trợ đổi nóng khi world đang chạy.
- Dữ liệu mô tả nội dung và các hình chặn đã hỗ trợ. Một loài cây thông thường, một sprite/khung hoặc một profile chặn mới không cần viết lại thuật toán. Một cơ chế gameplay mới, mặt hàng có hành vi mới, giao thức mạng, xác thực hay đồng bộ nhiều người chơi vẫn là phần việc riêng; bản này **không** dựng server online.
