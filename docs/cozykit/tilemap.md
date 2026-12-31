# E13–E19 · Bản đồ của CozyKit

Chỉ làm trên main-mmo. Không chuyển bản đồ, dữ liệu lưu, collision hay đường vẽ của Cozy Farm sang hệ thống mới. Dùng dữ liệu tổng hợp trong test. Mỗi bước chạy lại toàn bộ test CozyKit kèm benchmark của bước đó, cuối chuỗi kiểm tra cả dự án.

| Bước | Phạm vi | Điều kiện |
|---|---|---|
| E13 | TileSet | ID duy nhất, tên, atlas, thuộc tính và va chạm |
| E14 | TileMap | Thứ tự lớp, tọa độ âm, biên, xóa, va chạm |
| E15 | Terrain | Mặt nạ 8 hướng, góc trong và ngoài, cập nhật lân cận |
| E16 | Chunk | Cache ảnh theo lớp, chỉ dựng lại phần đổi trong tầm nhìn |
| E17 | Animation | Đồng bộ theo tick, bỏ qua cache tĩnh cho ô động |
| E18 | Import | Đọc JSON, báo lỗi dữ liệu, không đưa bản đồ dở dang cho game |
| E19 | Debug | Lưới, ID, mặt nạ, va chạm, vùng cần cập nhật và sổ tay |

Áp dụng ebitengine-game để tách cập nhật logic khỏi vẽ. Theo performance-optimization, đo CPU và cấp phát riêng với chi phí GPU. Theo DESIGN_ENV, không suy đoán ID hay tọa độ của game. Kích thước, lề, khe và thứ tự lớp lấy từ dữ liệu truyền vào. Không đặt vật thể hoặc chỉnh scene. Các ô vuông dùng bộ lọc nearest, chuyển tiếp tự tính bằng quy tắc terrain.

## Từ dữ liệu đến màn hình

[Mở bài E13](index.html#e13) · [Lõi Go](../../pkg/cozykit/tilemap) · [Vẽ lớp](../../pkg/cozykit/ebitenkit/chunks.go) · [Kiểm tra từng pixel](../../pkg/cozykit/ebitenkit/tile_gpu_test.go)

1. Tạo `tilemap.NewSet`. ID 0 là ô trống, ảnh atlas đầu tiên mang chỉ số 0. Cùng ID có thể dùng ở nhiều vị trí. `Solid` chặn nguyên ô, không mô hình hóa hình va chạm tự do của vật thể.
2. Tạo `tilemap.New` hoặc nạp dữ liệu ở dưới. Mỗi lớp có tên riêng, lớp đầu ở dưới. Vị trí ô dùng `image.Pt(cột, hàng)`. Lấy vùng ô bằng `m.Bounds()`. Gốc bản đồ có thể âm nếu tạo bằng New.
3. `layer.Put` ghi trực tiếp ID, giữ nguyên hình khi import. Muốn tự nối, tạo `tilemap.NewBrush` với một Rule cho từng loại, rồi gọi `brush.Paint(layer, p, tên)`. Chuỗi rỗng xóa ô. Ví dụ nếu chỉ ô phía đông cùng loại, khóa biến thể là `tilemap.East`. Nếu thiếu biến thể, dùng Base. Cách này phân biệt cùng loại và khác loại. Ảnh chuyển tiếp cụ thể do người làm atlas cung cấp.
4. Truyền ảnh và thông số thật vào `ebitenkit.Sheet`. `NewChunks` từ chối kích thước không khớp và frame thiếu. Chọn khối đủ nhỏ để ảnh của một khối vừa giới hạn texture thiết bị. Dùng một cache mỗi camera, dọn cache bằng Clear khi không cần. Vùng nhìn theo pixel thế giới, tính cả phần nhìn thấy sau zoom. Không dùng chung bản đồ để ghi đồng thời từ nhiều goroutine.
5. Thay đổi bản đồ, tăng tick trong Update. Trong Draw, gọi `cache.Draw(dst, cam, view, tick)` theo thứ tự lớp. Ô động cùng lớp luôn vừa ô và dùng chung tick, không cần làm mới ảnh tĩnh. Để chẩn đoán, gọi `DrawDebug` sau Draw. `Inspect` trả thông tin của một lớp, `m.Solid` xét tất cả các lớp.

## Bộ đọc E18

- `DecodeJSON` nhận dữ liệu CozyKit theo hàng. Ví dụ dùng ID 2 đã có trong Set.

~~~json
{"width":2,"height":1,"size":8,"chunk":4,"layers":[{"name":"base","data":[0,2]}]}
~~~

- `DecodeTiled` nhận [Tiled JSON](https://doc.mapeditor.org/en/stable/reference/json-map-format/) hữu hạn, orthogonal, tilelayer dùng mảng GID, các lớp phủ đủ bản đồ. Truyền bảng `map[uint32]tilemap.ID` từ GID sang ID. Không dùng base64, lớp object, nhóm hoặc cờ lật.
- `DecodeLDtk` nhận [một Level LDtk](https://ldtk.io/files/JSON_SCHEMA.json) có layerInstances, kể cả tệp .ldtkl, không nhận nguyên project. Truyền `map[tilemap.LDKey]tilemap.ID` theo UID tileset và chỉ số tile. Hỗ trợ Tiles và AutoLayer, đảo thứ tự về dưới trước. Mỗi ô tối đa một tile trong mỗi lớp.
- Cả hai bộ đọc ngoài chỉ nhập dữ liệu ô vuông đã căn lưới, lớp hiện đầy đủ, không dịch, không lật. Không tự đọc ảnh, thuộc tính tùy chỉnh, hiệu ứng màu hay quy tắc của trình biên tập. Cung cấp Set riêng. Chỉ nạp dữ liệu đáng tin đã kiểm tra kích thước.

## Kiểm chứng

~~~powershell
go test -count=1 ./pkg/cozykit/...
go test -count=3 -bench '^BenchmarkE1[3-9]' -benchmem -benchtime=200ms ./pkg/cozykit ./pkg/cozykit/ebitenkit ./pkg/cozykit/tilemap
go test -count=1 -tags cozykitgpu -run '^TestTilePixels$' ./pkg/cozykit/ebitenkit
~~~

Phép thử cuối cần môi trường đồ họa. Atlas thử nghiệm tự tạo chỉ có hai ô 4×4, không lề, không khe. Ảnh 0 ở (0,0) màu đỏ, ảnh 1 ở (4,0) màu xanh lam. Hai lớp base và overlay. Không có vật thể y-sort, bản đồ thật hoặc tài nguyên riêng. Kiểm tra 32 pixel mỗi tick trong 5 tick, gồm lúc xóa lớp trên và xóa ô nền.

Trung vị ba lượt 200 ms trên Windows amd64, Intel Core i7-12650H. Đây là số đo CPU, không quy đổi thành FPS. Benchmark cache chỉ đo nhánh đã có ảnh hoặc bản ghi khối trống, không tính dựng ảnh GPU. Mỗi phase cũng đã chạy riêng benchmark tương ứng cùng test hồi quy CozyKit.

| Bước | Thao tác | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| E13 | Tra tên rồi lấy chỉ số atlas | 17.21 | 0 | 0 |
| E14 | Kiểm tra va chạm hai lớp | 35.34 | 0 | 0 |
| E15 | Đổi loại cạnh một ô cùng lớp | 839.8 | 0 | 0 |
| E16 | Tra cache của một khối đã dựng, không đo GPU | 26.97 | 0 | 0 |
| E17 | Tra frame theo tick chung | 7.992 | 0 | 0 |
| E18 | Nạp JSON hai ô một lớp | 2583.0 | 1041 | 12 |
| E19 | Đọc thông tin một ô, không vẽ chữ | 112.8 | 0 | 0 |

## Kết quả sau E19

- Toàn dự án có 4.739 lượt test qua, 0 lỗi. Cùng 90 lượt bỏ qua như trước E13, gồm test cần PostgreSQL riêng và tài nguyên tùy chọn.
- Test pixel riêng qua cả 5 tick. EXE MMO mở và đóng ở màn hình đăng nhập trong thư mục tạm. Chưa chơi thử một phiên MMO thực.
- go vet, định dạng, build WASM và kiểm tra phụ thuộc server đều qua. Script kiểm tra Ebitengine báo 0 lỗi và 36 cảnh báo như trước E13.
- Chrome ngoại tuyến hiển thị 32 bài ở 360 và 1.340 px. Kiểm tra đủ 256 đầu vào của E15 và mọi vị trí trong ví dụ JSON của E18.
