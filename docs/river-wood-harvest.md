# Rìu và gỗ rơi – River

**Cách chơi.** Chọn **Dọn (5)** ở nông trại, đứng cách gốc không quá 28 px. Nhắm gốc rồi nhấp chuột, bấm phím hành động hoặc nút dùng công cụ trên tay cầm. Mỗi lần nhả tạo tối đa một nhát; tác động ở tick 4 của hoạt ảnh rìu. Tên cây và số nhát còn lại nằm trên HUD khi ngắm bằng rìu. Bỏ nhát trước điểm chạm không gây sát thương.

| Loại cây hoang dã | Số nhát | Gỗ rơi |
|---|---:|---:|
| Sồi non (sprite young) | 1 | 1 |
| Sồi trưởng thành, bạch dương, thông, cây ăn quả hoang | 3 | 2 |

Mỗi khúc gỗ dùng biểu tượng gỗ 16×16 đang dùng cho vật liệu, lấy từ ô (0,64) của Resources_Icons_NO_Outline. Gỗ nảy ra từ gốc, chạm đất sau 20 tick, nghỉ đến tick 30 rồi mới hút trong **22 px**; chỉ cộng vào vật liệu khi khúc gỗ đến chân. Không trừ xu, không chiếm chỗ trong túi hạt/nông sản. Nếu bộ đếm vật liệu chạm giới hạn số nguyên, gỗ vẫn nằm lại. Đập đá, dọn cỏ nhận cám và xác nhận nhổ cây trong luống không thay đổi. Trang trí phố không dùng luật chặt cây.

**Dữ liệu.** Trong `content/river/trees.v1.json`, `default_harvest` và `harvest_profiles` khai báo hits, yield và attract_radius_px. Loài mới dùng mặc định hoặc đặt `harvest_profile`. Gói v1 cũ chưa có hồ sơ sẽ dùng hồ sơ đóng gói theo ID ổn định. Damage nằm trên bản ghi cây, các khúc gỗ có ID duy nhất, điểm rơi, tuổi và vị trí; lưu giữa chừng hoặc sang phố rồi về không tạo thêm gỗ. Trong phố, gỗ trên nông trại không tiến thời gian.

**Nghiệm thu (save tạm).** Các scene `wood-before`, `wood-hit`, `wood-fallen`, `wood-after` chạy với `--river-debug`; dùng `--size 960x600` hoặc `1280x720` và đường dẫn PNG mới dưới TEMP. Replay 570 tick dùng chính điều khiển, camera, native art và va chạm của game. Test phim tùy chọn `TestRecordWoodHarvest` ghi 285 frame RGBA, 480×270, 30 fps, vào một thư mục TEMP mới qua `COZY_WOOD_FILM_DIR`. Không cần đọc save của người chơi. Kiểm tra theo skill game-feel/Ebitengine: tác động đúng nhịp, phản hồi hủy, không rung camera, root/trunk không dời trên nhát chưa đốn, không có collider gỗ vô hình.
