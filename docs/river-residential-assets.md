# Phố Mái Ngói: khu dân cư phía đông Bến Sậy

Khu dân cư nối **trực tiếp với chợ**. Từ quầy thu mua đi sang phải đến cổng phố; không có màn chuyển cảnh. Hai quầy cũ vẫn là nơi mua/bán. Các mặt tiền dưới đây là nhà ở, không giả làm cửa tương tác. Tọa độ dùng `[hàng,cột]`, gốc 0; 1 ô = 16 pixel bản địa.

## Phạm vi và nguyên tắc

- Bản đồ 128×40. Khu cũ nằm ở 52 cột đầu, chỉ nối mặt đường tại mép chợ cũ cột 51. Đại lộ nối chợ và hai đường nhà ở rộng bốn ô; hai ngõ cắt qua các dãy nhà rộng ba ô. Giữ đúng đá lát chữ nhật, viền và đá cuội ấm của khu chợ.
- 20 nhà ở mới đều là **một mặt tiền hoàn chỉnh**, hiển thị ở kích thước gốc, không lật, kéo giãn, đổi màu bằng shader hoặc ghép đầu–thân. Chúng đại diện đủ **15 cặp hình nhà × vật liệu** và toàn bộ màu mái đen/xanh/đỏ. Nhà gỗ và nhà đá có đủ tường nguyên bản, xanh và đỏ; nhà Limestone thực tế chỉ có tường Base.
- Bộ nguồn chứa **99** PNG (45 Wood, 39 Stone, 15 Limestone), không phải 99 thiết kế công trình khác nhau. Chỉ 20 biến thể trong bảng được tải cho mặt tiền mới. Tất cả ảnh nguồn đã được kiểm kê theo alpha: miền crop bên dưới bao trọn *mọi* pixel có alpha khác 0, kể cả bóng. Các lớp nhà kính, chuồng trại, vật liệu nội thất và khung hoạt hình không được tính là kiểu nhà dân.
- Chạm đất dùng chân tường: kiểu 1 và 4 có một nền, kiểu 2 và 3 có nền chính và cánh nhà lùi, kiểu 5 có cánh trái/phải lùi và sảnh giữa nhô ra. Không có collision ở mái. Kiểu 2 không được dùng cửa giữa; kiểu 3 cũng không đối xứng với kiểu 2.
- Sân gia cầm nằm ở đông nam; sân cỏ gia súc ở tây bắc, vườn ong ở đông bắc. Các vật trang trí nằm tránh đường chính. Điểm đứng câu [32,118] là đất khô, nhìn bắc vào ao thật [31,118]. Không dùng đài phun nước của quảng trường để giả hồ câu. Tổ ong, gốc chẻ củi, đá thô, bàn bếp ngoài trời và ô đất trồng là các asset thế giới, không phải icon HUD.
- F4 dùng ba mốc `residential-entry`, `residential-block` và `residential-yard`. Các mặt tiền gắn mã ổn định `res-home-01`…`res-home-20`; vị trí đứng trước cửa đã chọn theo cửa thực tế của từng hình nhà.

## Từng căn trong bản phát hành

Đường dẫn bên dưới tương đối so với `assets/Buildings/Buildings/Houses/`. Crop trong JSON là `[x,y,w,h]`, tính bằng pixel gốc.

| Mã | Tên | Tệp PNG đầy đủ | Mốc chân nhà → điểm đứng trước cửa |
|---|---|---|---|
| 01 | Nhà dệt bên dậu | `Wood/House_1_Wood_Green_Blue.png` | [9,61] → [10,61] |
| 02 | Nhà đất nung | `Stone/House_4_Stone_Base_Red.png` | [9,71] → [10,70] |
| 03 | Nhà bên vòm đá | `Limestone/House_3_Limestone_Base_Black.png` | [9,82] → [10,83] |
| 04 | Nhà mái mận | `Wood/House_2_Wood_Red_Black.png` | [9,92] → [10,90] |
| 05 | Nhà cửa xanh | `Stone/House_1_Stone_Red_Blue.png` | [9,103] → [10,103] |
| 06 | Nhà của người nuôi ong | `Limestone/House_4_Limestone_Base_Blue.png` | [9,114] → [10,113] |
| 07 | Biệt thự Cẩm Thạch | `Stone/House_3_Stone_Green_Red.png` | [9,123] → [10,124] |
| 08 | Nhà mộc Ba Gian | `Wood/House_5_Wood_Base_Red.png` | [21,61] → [22,60] |
| 09 | Nhà thợ đá | `Stone/House_2_Stone_Green_Blue.png` | [21,71] → [22,69] |
| 10 | Nhà bếp đầu ngõ | `Limestone/House_1_Limestone_Base_Red.png` | [21,82] → [22,82] |
| 11 | Nhà trà mái lam | `Wood/House_4_Wood_Red_Blue.png` | [21,91] → [22,90] |
| 12 | Nhà dài phố thợ | `Stone/House_5_Stone_Base_Black.png` | [21,100] → [22,99] |
| 13 | Nhà gốm hai gian | `Limestone/House_2_Limestone_Base_Black.png` | [21,114] → [22,112] |
| 14 | Nhà thuốc cuối phố | `Wood/House_3_Wood_Green_Red.png` | [21,123] → [22,124] |
| 15 | Nhà dài Hạnh Phúc | `Limestone/House_5_Limestone_Base_Red.png` | [32,61] → [33,60] |
| 16 | Nhà mái than | `Wood/House_1_Wood_Base_Black.png` | [32,71] → [33,71] |
| 17 | Nhà gạch son | `Stone/House_3_Stone_Red_Black.png` | [32,82] → [33,83] |
| 18 | Nhà vườn lựu | `Stone/House_1_Stone_Green_Red.png` | [32,92] → [33,92] |
| 19 | Nhà hiên lam | `Wood/House_2_Wood_Red_Blue.png` | [32,102] → [33,100] |
| 20 | Nhà ven ao | `Limestone/House_4_Limestone_Base_Black.png` | [32,112] → [33,111] |

## Kích thước và crop của từng hình

Số liệu giống nhau ở mọi bản màu của cùng số hình, không chỉ trong 20 tệp đã chọn:

| Hình | Toàn ảnh | Alpha crop [x,y,w,h] | Mặt tiền |
|---|---|---|---|
| 1 | 96×128 | [13,1,70,114] | Nhà hẹp, mái dốc |
| 2 | 144×128 | [13,1,120,114] | Sảnh gần bên trái, cánh phải lùi |
| 3 | 144×128 | [11,1,120,114] | Sảnh gần bên phải, cánh trái lùi |
| 4 | 112×96 | [11,5,90,80] | Nhà thấp một tầng |
| 5 | 192×128 | [11,1,170,114] | Nhà ngang ba gian, cửa nhô giữa |

## Danh mục nguồn phân theo bảng màu

`House_<hình>_<vật liệu>_<tường>_<mái>.png`; cột Số lượng và danh sách dưới đây lấy từ tệp có thật (không sinh ra tên bằng phép nhân tổ hợp). Ngoại lệ chính tả của nhà cung cấp được giữ nguyên: `House_2_Stone_Base_Blackpng.png`.

| Vật liệu | Hình | Màu tường có thật | Màu mái | Số tệp |
|---|---:|---|---|---:|
| Wood | 1 | Base, Green, Red | Black, Blue, Red | 9 |
| Wood | 2 | Base, Green, Red | Black, Blue, Red | 9 |
| Wood | 3 | Base, Green, Red | Black, Blue, Red | 9 |
| Wood | 4 | Base, Green, Red | Black, Blue, Red | 9 |
| Wood | 5 | Base, Green, Red | Black, Blue, Red | 9 |
| Stone | 1 | Base, Green, Red | Black, Blue, Red | 9 |
| Stone | 2 | Base, Green, Red | Black, Blue, Red | 9 |
| Stone | 3 | Base, Green, Red | Black, Blue, Red | 9 |
| Stone | 4 | Base | Black, Blue, Red | 3 |
| Stone | 5 | Base, Green, Red | Black, Blue, Red | 9 |
| Limestone | 1 | Base | Black, Blue, Red | 3 |
| Limestone | 2 | Base | Black, Blue, Red | 3 |
| Limestone | 3 | Base | Black, Blue, Red | 3 |
| Limestone | 4 | Base | Black, Blue, Red | 3 |
| Limestone | 5 | Base | Black, Blue, Red | 3 |

## Đổi nội dung sau này

Muốn thay bảng màu một căn, chọn đúng PNG có thật trong cùng cặp hình/vật liệu rồi cập nhật `town.art[].asset`; giữ nguyên ID ổn định. Muốn đổi cả hình, đo lại crop, chân tường, cửa và lối vào, không dùng bounds toàn thân. Khi thêm luống hay bàn ngoài trời, thử đi thực tế từ trục đường tới cạnh thao tác; không đặt hoa chậu, bóng cây hay rào chắn ngang hành lang. Chạy `--river-content-check --content content/river --assets assets` trước khi nghiệm thu hình ảnh trong game.
