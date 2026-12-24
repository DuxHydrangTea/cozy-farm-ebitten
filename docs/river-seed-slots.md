# River: túi hạt và thanh nhanh

Mỗi giống là một vật phẩm riêng trong túi nông sản, dùng lại ID hạt đã lưu. Nông trại mới có **12 hạt lúa mì ở ô 2**. Mua một giống khác tại tiệm trong phố hoặc tách hạt trong nhà kính: giống mới xuất hiện ở ô nhanh trống đầu tiên trong nhóm **6–8**. Không đổi ô đang cầm, không đè vật liệu, hàng rào hay giống đã ghim nếu các ô này đều bận.

- Chọn số hoặc nhấp ô để cầm đúng giống; D-pad trái/trên/phải chọn 6/7/8. Sau đó dùng hạt trên luống trống đã cuốc. Chọn ô không tự gieo. Số đếm là tồn thực của riêng giống đó; hết hạt thì không thể gieo, không lấy hạt của giống khác.
- **G** (R3 khi đang ở màn hình chơi hoặc nút *Túi hạt* trong túi vật phẩm) mở toàn bộ 28 giống qua 2 trang (20 + 8). Bấm Trước/Sau, cuộn chuột, PgUp/PgDn hoặc D-pad lên/xuống để chuyển trang. Mỗi giống hiện tên, biểu tượng và tồn kho; các giống đã ghim hiện số ô. Ghim theo gợi ý, hoặc chỉ định **2/6/7/8** trước bằng phím số, chuột hay RB rồi chọn giống bằng A/Enter. Nếu chọn lại giống cũ, ưu tiên ô đã ghim. Ô 2 dành riêng cho giống chính; có thể đổi vị trí với một ô nhanh khác đang giữ hạt. Khi các ô phụ đều bận, việc chủ động chọn giống chưa ghim mặc định thay ô 2, không thay vật liệu/công trình.
- Chọn giống hết hàng trong túi hạt chỉ mở chỉ dẫn đến tiệm. Không tự mua, không trừ xu ở nông trại. Gieo, giá, hạt/hoa quả nhiều vụ và tách hạt giữ nguyên.
- Một nguồn số liệu: `Economy.Bag[SeedItem(crop)]`. Liên kết nhanh không chiếm sức chứa, không tạo bản sao. Túi vật lý vẫn 36 slot, tối đa 99 mỗi stack. Save cũ không có cấu hình mới thì ô 2 là lúa mì; các ô 6–8 đã lưu được giữ nguyên, kể cả khi số lượng bằng 0.
- Kiểm tra bản native: `--river-debug --scene seed-slots` và `--scene seed-slots-bag` đi mua 5 hạt cà chua tại quầy, trở về, gieo 1 lúa mì và 1 cà chua trên hai ô cạnh nhau qua input. Kết quả: đúng hai cây, số hạt còn 11/4. Hỗ trợ `--size 960x600` và `--size 1280x720`, với `--capture` trỏ đến PNG dưới thư mục TEMP. Không đọc save người chơi.

- `--scene seed-slots-page2`: túi QA có đủ 28 giống, chọn Lê từ trang 2 qua nút Sau và thẻ vật phẩm, ô hàng rào cũ vẫn giữ nguyên.
