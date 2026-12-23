---

## name: thiet-ke-moi-truong-2d description: Quy tắc đặt tile, terrain và vật thể tự do trong game 2D bằng asset có sẵn. Dùng khi tạo hoặc sửa bản đồ, TileMap, scene cảnh, hoặc đặt cây, cỏ, đá.

# Thiết kế môi trường 2D bằng asset có sẵn

## Nguyên tắc chung

- Không đoán tọa độ, ID hay tên asset. Chỉ dùng giá trị đã đọc từ tileset hoặc từ project.
- Không giả định kết quả đúng khi chưa kiểm tra. Sau mỗi thay đổi, yêu cầu người dùng xác nhận bằng ảnh chụp cảnh thử.
- Trước khi viết code đặt vật thể, hỏi hoặc xác nhận: kích thước ô, khoảng cách và margin của tileset, tên và thứ tự layer, node cha dùng cho y-sort.

## Quy tắc về tile

1. Trước khi đặt tile, liệt kê tọa độ atlas của từng loại tile cần dùng. Mỗi tọa độ phải được xác nhận từ ảnh tileset hoặc dữ liệu engine.
2. Nếu tileset có margin hoặc separation, tính tọa độ theo công thức có tính các giá trị này. Không đếm ô bằng cảm tính.
3. Không dùng ID tile không có trong danh sách đã xác nhận. Nếu thiếu tile cần thiết, báo người dùng thay vì bịa ID.
4. Với chuyển tiếp giữa các loại địa hình (cỏ sang đất, nước sang cát), dùng terrain/autotile của engine (ví dụ Terrain set trong Godot). Không đặt tile góc và tile cạnh bằng tay.
5. Đặt từng loại tile lên đúng layer: nền, đường, vật thể. Không đặt vật thể lên layer nền.
6. Giữ kích thước ô nhất quán trong toàn bộ dự án. Nếu kích thước tile asset khác ô lưới, dừng và báo người dùng.

## Quy tắc về vật thể tự do (cây, đá, cụm cỏ)

1. Đặt origin của sprite ở chân vật thể để y-sort hoạt động đúng. Nếu origin đang ở giữa, chỉnh offset trước khi đặt.
2. Mọi vật thể cần y-sort phải nằm trong cùng một node cha có Y Sort Enabled, kể cả nhân vật.
3. Collision chỉ bao phần gốc của vật thể (thân cây, chân đá), không bao toàn bộ sprite gồm tán.
4. Không đặt hai vật thể có collision chồng lên nhau. Kiểm tra khoảng cách tối thiểu trước khi đặt.
5. Khi đặt ngẫu nhiên, dùng quy tắc rõ ràng: noise cho cụm cỏ, xác suất thấp cho đá, khoảng cách tối thiểu giữa các cây. Không đặt bằng cảm tính.
6. Không để vật thể trang trí chặn đường đi chính, trừ khi người dùng yêu cầu.

## Quy tắc về pixel art

1. Đặt filter texture là nearest. Không dùng linear cho pixel art.
2. Kiểm tra kích thước sprite là bội số của kích thước ô khi cần căn lưới.

## Quy trình kiểm tra trước khi báo hoàn thành

Thực hiện theo thứ tự và báo kết quả từng bước:

1. Mọi ID tile đã dùng có trong danh sách đã xác nhận.
2. Mọi vật thể y-sort có chung node cha và Y Sort Enabled đang bật.
3. Origin của sprite nằm ở chân vật thể.
4. Collision không bao tán cây và không chặn sai đường đi.
5. Filter texture là nearest với pixel art.
6. Yêu cầu người dùng chụp ảnh cảnh thử (khoảng 10x10 ô) để xác nhận bố cục.

## Khi gặp lỗi

- Nếu code báo lỗi ID tile không tồn tại, dừng lại, liệt kê lại tileset và không đoán ID mới.
- Nếu vật thể đè lên nhau, kiểm tra node cha và origin trước khi chỉnh vị trí.
- Nếu người dùng báo cảnh trông sai, yêu cầu ảnh chụp hoặc scene tree thay vì tự suy đoán nguyên nhân.

## Thông tin cần thu thập trước khi làm

- Kích thước ô, khoảng cách và margin của tileset
- Ảnh tileset hoặc danh sách tile có tọa độ
- Tên và thứ tự các layer
- Terrain set đang dùng (nếu có)
- Sprite nào có collision và phạm vi collision
- Node cha của các vật thể cần y-sort