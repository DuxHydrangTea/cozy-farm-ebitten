# Phố Bến Sậy: sổ chọn asset

**Mục tiêu:** nhìn ra phố vườn, chợ và khu dân cư từ cảnh chơi thật, không phải dựa vào một danh sách điểm trên bản đồ. Hai dịch vụ vẫn là mua vật tư ở nhà kính và bán nông sản ở quầy đỏ; các cửa khác không giả vờ có thể mở.

## Phạm vi đã rà

Bộ art cài trên máy lúc rà có 719 PNG: Buildings 187, Outdoor decoration 138, Tiles 80, Trees 15, Crops 10, NPCs (Premade) 8, Animals 98, Player 143, Enemies 23, Icons 9, Weather effects 4 và Other 4. Đây là thống kê file, **không phải** 719 món đồ khác nhau: có file nhiều frame, nhiều màu mái trên một hình nhà, trang phục, icon túi, hoạt cảnh và chi tiết dành riêng cho mặt nước. Art thương mại vẫn nằm trong thư mục cài; repo không phân phối lại sheet.

| Nguồn | Cách chọn đúng ngữ cảnh |
| --- | --- |
| Houses/Wood, Stone, Limestone; Unique_Buildings | Dùng nhà gỗ lớn, nhà đá, nhà đá vôi thấp kết hợp nhà kính, nhà ngư dân hẹp, lò rèn và quán trọ 2 tầng. Chọn mái khác *dáng* và cao độ, không xếp nhiều màu của cùng một nhà để đủ số. Lò rèn đã có lò, đe và bàn. |
| Market_Stalls; Crops; House_Decor; Outdoor decoration | Mỗi sạp là mặt tiền **hoàn chỉnh** 48×48 có cột và bàn; không cắt mái ghép lên cửa. Dùng vật trưng ở kích thước thế giới thật (trái rời, giỏ, lọ/chén, đồ gỗ) chứ không phóng icon HUD. |
| Grass, Cobble_Road, Pavement_Tiles | Vật liệu đường là vùng kết nối, không phải một ảnh gạch lát phẳng. Vành gạch có mép ngoài và góc lõm riêng; đá cuội là họ atlas khác với nền đất. Đầu phố và ô chuyển vật liệu phải mở đúng chỗ. Bậc thang/mặt đứng không được dùng như nền gạch phẳng. |
| Hàng rào gỗ/đá, Hedge_Tiles | Tạo ranh sân/luống và cửa mở; nối các ô cùng họ, dùng mảnh cụt/góc thật, chặn đúng chân vật. Cây và chậu thuộc bồn/hiên, không đặt giữa lối đi. |
| Flower/Grass/Tree, Outdoor_Decor, Planters, Signs, Benches, Lanter_Posts | Cụm vườn ươm có hoa/chậu; sân nhà có bụi/thân cây; đèn, ghế, biển, giỏ và gỗ có vị trí sử dụng, không rải ngẫu nhiên lên trục đường. Tán cây không thay collider ở gốc và không được che kín cả hẻm. |
| Fountain / Outdoor_Decor_Animations / Animals | Dùng vòng lặp môi trường ở *đúng* điểm chú ý, không biến đài phun thành ao đi được. Hình có chân cố định, nước và cờ mới chuyển động; không sử dụng hoạt cảnh vỡ/đổ làm vòng lặp trang trí. |
| NPC / Player | 7 bộ cư dân đang được game nạp. Cắt đủ tóc, mũ và mũi giày ở cả 252 frame đi/đứng. Không dùng bộ trang phục người chơi làm NPC buôn hàng. |

## Những phần thực sự được vẽ

- **Lối đi:** đất từ bộ Grass/đường làng, đá cuội màu đất nung từ `Tiles/Cobble_Road/Cobble_Road_2.png` (không dùng mảng lát đá xanh xám trong phố), gạch ấm từ `Tiles/Pavement_Tiles.png`. Mỗi khu có lý do chọn bề mặt: sảnh lát sáng, lối mua bán chịu tải bằng đá, đất mềm ở mép chuyển. Ba loại ranh từ `Tiles/Hedge_Tiles.png`, `Outdoor decoration/Stone_Fence_Small.png` và `Outdoor decoration/Fences.png`; tổng cộng 43 ô rào thật, không lấn các lối mở.
- **Quầy:** quầy thu mua màu đỏ trưng táo và lê lấy từ hình trái **đã hái** `Crops/Fruit_Trees_Fruit_Objects.png`; nhà kính trưng nhánh cây và lọ; phía bến dùng giỏ đan và chén đất. Đó là hình bày cảnh, không tự sinh đồ hay thay giá. Dùng khung đầu nguyên vẹn của thùng hàng tĩnh, không chạy hoạt cảnh vỡ.
- **Cụm cảnh:** gỗ cắt/củi xếp ở xưởng, bảng tin trước nhà hội, cỏ khô/giỏ ở sân giao, chậu và bụi có dáng khác nhau trước nhà kính/nhà ở, hoa xanh, hồng và vàng trong bồn. Ở quảng trường dùng đài phun nguyên bộ 8 khung, ở chợ dùng dây cờ nguyên bộ 8 khung; vườn có một con bướm 2 khung chỉ hiện 07:00–18:00, không thêm cơ chế bắt côn trùng.
- **Nhịp sinh hoạt:** các mặt tiền xếp theo lối người thật đi, năm cư dân dạo phố và hai chủ quầy dùng 7 bộ cơ thể bản gốc; người qua lại không chiếm quyền mở quầy. Cột cờ, tán và mái giữ đúng thứ tự theo chân hình trong cả cảnh chơi lẫn F4.

## Những thứ không đưa vào phố này

- Nước sâu, bãi biển, thuyền, cá dưới nước, đá nước và đồ đầm lầy chỉ hợp ở nơi có mặt nước thật. Không dựng ao/đường thủy ngẫu nhiên để hợp thức hóa chúng. Nhà ngư dân vẫn có thể có giỏ giao hàng ở sân; không gọi đó là lưới hoặc một dịch vụ câu cá.
- Chuồng, silo, ruộng và vật nuôi sản xuất thuộc vòng chơi nông trại. Không thêm bò/gà đứng giữa chợ hay chỗ trả tiền thứ ba. Rèm, giường, bồn tắm, sàn và tường nội thất giữ cho phòng trong nhà.
- Hiệu ứng công cụ, đạn, hầm, kẻ địch và thiết bị chiến đấu không phục vụ đô thị này. Mưa/nắng vẫn theo đồng hồ và hệ thống thời tiết sẵn có; không vẽ thời tiết hai lần.
- Biến thể đồng dạng, frame hỏng/không đủ và các sprite lẫn ứng dụng giao diện không phải nội dung phải đặt vào cảnh. Không tự vẽ thêm biển hiệu hoặc cắt hình trang trí từ một tòa nhà khác.

## Quy trình duyệt

1. Với mặt tiền hoặc vật ghép, so alpha của crop với *đúng biến thể gốc*, không bỏ cả bóng đổ bán trong suốt, mép mái, đầu cột hoặc chân. So phase đầu/cuối của loop để chắn chắn đế đứng yên.
2. Đi trên trục đường chính và hẻm bằng collider bàn chân thật, ở hai chiều, cả khi NPC đang đứng đợi. Kiểm quan sát của người chơi bên cạnh kiểm đường đi: một cái cây không va chạm vẫn có thể che cả hẻm.
3. So cả góc vuông, góc lõm, đoạn 1 ô, ngã ba, giao hai loại lát và khoảng mở hàng rào. F8 phải dùng cùng hình với vật cản thật; đường lát không tự biến thành rào.
4. Chụp toàn cảnh F4 / ảnh nguyên thị trấn và các góc chơi tầm mắt ở 960×600 và 1280×720. Chỉ giao ảnh thật của build, không thay bằng hình minh họa.
