# Trang trí chuồng Riverside

Hai chuồng dùng chung lớp nền và hàng đợi vẽ theo chân vật thể của River, nhưng có hai bố cục:

- Chuồng bò: lối đất mòn từ cổng rẽ về phía máng, cỏ thấp hai bên, kiện rơm, thùng gỗ và đèn ngoài cổng.
- Chuồng gà: lối đất mở rộng thành góc bới, máng thấp bên trái, hai ổ bên phải, hoa ngoài hàng rào. Tối đa hai ổ có trứng xuất hiện theo sản phẩm thật trong đàn, không lấy số từ cám, kho hay hàng cũ. Đây chỉ là giới hạn hình vẽ; số trứng thật trong giao diện và thu hoạch không bị giới hạn theo số ổ.

Các vị trí bám vào chân công trình. Toàn bộ hình chữ nhật sprite phải nằm trên cỏ, không chồng ruộng, đường, ô công trình khác hoặc ô hàng rào. Khi di chuyển chuồng, hình tùy chọn được bỏ nếu không còn đủ chỗ. Chỉ vẽ, không thêm ID, vật cản, thao tác tương tác hay dữ liệu lưu mới. Không đổi lối đi hoặc hành vi cho ăn/thu sản phẩm.

## Nguồn hình

- Dùng lại atlas đường/cỏ, hoa, thùng, đèn và rơm mà River đã nạp. Lối đất một ô dùng Path_Middle.png 16×16 và ba ô Path_Decoration.png cùng màu nền, chọn ổn định theo hash như đường trong River. Viền cỏ ghép từ Grass_Tiles_3.png [0,80,48,80] nhưng chỉ cắt dải ngoài 4px và góc hợp lệ cạnh cỏ. Luôn giữ lõi đất 8×8 và giữa các cạnh nối liền; không dùng cả bốn phần viền phủ kín ô.
- Outdoor decoration/Water_Troughs.png (96×32), [64, 0, 32, 16] theo internal/penart/spec.go.
- Outdoor decoration/Nests.png (48×64), [0, 16, 16, 16] theo src/cozy_farm/farm_care_nest.odin của bản Odin. Chưa có tọa độ đã xác minh cho ổ trống nên không dùng khung suy đoán.
- Hai sheet bổ sung là tùy chọn; nếu thiếu/sai kích thước thì bỏ riêng hình đó. Không kèm PNG thương mại trong mã nguồn.

Đã đối chiếu bài level-design, game-visuals, create-game-assets và ebitengine-game của bộ skill tại pin trong AGENTS.md.

## Đối soát trên Windows

Dùng --river-debug --scene collision-pen-inside cho đường qua cổng và F8; dùng --river-debug --scene coop-collect và coop-collect-after để kiểm tra ổ trứng. Đối chiếu hai chuồng trước/sau ở cùng camera và thời điểm, rồi qua cổng và cho ăn/thu sản phẩm trên bản xem thử không lưu. Chỉ công bố ảnh chụp khi đã kiểm tra atlas cục bộ, khoảng thở của cổng và thứ tự che của vật nuôi ở kích thước thật.
