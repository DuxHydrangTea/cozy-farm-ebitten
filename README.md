# Cozy Farm Golang

A **parallel** Windows port of Cozy Hollow Farm to Go and Ebitengine. This is a playable migration in progress, **not a replacement** for the full Odin/raylib game. This directory has its own local Git history. The source lives in [cozy-farm-ebitten](https://github.com/DuxHydrangTea/cozy-farm-ebitten). Executables and progress files stay local.

**Công cụ art:** [Codixel pixel art cho Dot](tools/art/codixel-pixel-art/README.md) — tool ngoại tuyến để vẽ/kiểm sprite gốc; không tham gia build game.

**Dữ liệu River:** [Chỉnh JSON, thêm loài cây và kiểm tra nội dung](docs/river-content.md). Windows đọc `content/river/` cạnh EXE khi khởi động.

## Nông trại bên suối • Màn chính trên Windows

Mở **xem-thu.cmd** hoặc chạy `./cozy_farm.exe --river-preview` để dạo quanh một nông trại mới mà không đọc hay ghi tiến độ. [Kiểm tra cảnh và danh mục atlas](docs/river-environment.md).

Nhấp đúp **cozy_farm.exe** hoặc **play-vi.cmd**. Bản đồ 200 × 128 ô dùng bộ PNG của bản Go trong thư mục assets cạnh EXE. Khi thiếu hình cần thiết, màn mới báo lỗi. Không đưa assets vào Git.

- **F1** mở hướng dẫn; tại trại, phố và nhà, nhấp “Giảm chuyển động” hoặc bấm F7/A trong Trợ giúp để đổi tùy chọn hình ảnh. Dùng WASD để đi và Shift để chạy. Chọn công cụ **1–5** rồi dùng Space hoặc chuột trái. Nhấn **E** ở cửa để tương tác.
- **B** xây dựng, **Z/X** chọn mẫu, **P** mua, **C** chế tạo, **M** di dời, **R** thu hồi. Dùng **Esc** để hủy. Mua hoặc chế tạo chỉ thêm vào kho; bấm đặt một lần riêng để đặt thực tế. Thu hồi trả đồ đã đặt về kho; công trình dùng Di dời. Dùng Dọn cho tài nguyên tự nhiên. Nhổ cây thường chưa chín bằng **Dọn (5)** và bấm lại đúng ô để xác nhận; hạt đã gieo không được hoàn, luống và độ ẩm được giữ để gieo lại. Cây đã chín chỉ dùng **Thu hoạch (4)**. Lối đi cũ không đặt lại được; cần xác nhận lần nữa để dỡ.
- **F8** bật/tắt lớp va chạm (độc lập với F6, mặc định tắt, không lưu). Viền cam: vùng vật cản thật; lam: nước/thác chặn; góc xanh: cổng đi được; khung vàng: vùng 6×2 px ngay dưới đế giày. Chuồng chỉ chặn căn nhà và các thanh rào, có lối vào giữa cạnh trước. Va chạm hàng rào chạy theo chân cọc, còn mỗi mẫu cây có vùng chặn riêng ở gốc, không nằm trong bóng. Cột và chậu chỉ chặn phần chân; khung va chạm đồ trang trí di chuyển theo độ lệch 4 px của hình. Nhà, kho và quầy chỉ chặn tới mép chân tường; cổng rời chặn ở cọc bản lề, chừa lối giữa. Tán cây, bóng và vùng tương tác không phải collider. Chân tường nhà/kho và chân quầy chặn theo hình thật, không theo chiều rộng ô xây. Cổng mở chỉ chặn cọc bản lề ở mép; lối giữa vẫn trống. Bờ sông/hồ dùng các đoạn thẳng nối nhau, cả đoạn chéo ở khúc cua. Viền lam F8 chính là đường chặn bước chân, không phải nét viền từng pixel của ảnh. Dải cỏ vẫn đi được, cầu vẫn qua được; đặt công trình và trồng trọt vẫn theo lưới 16×16.
- **F6** bật/tắt lưới debug 16×16 pixel gốc. Nhãn báo hàng/cột của ô đang ngắm (tính từ 0), loại nền và vùng ảnh PNG thực tế được vẽ: tọa độ pixel gốc (x,y), kích thước hoặc bốn mảnh autotile theo TL/TR/BL/BR. Dòng Phủ dành cho cầu, thác hoặc gạch hiên. Dòng Đá ghi ảnh đá đất hoặc khung đá nước thực sự được vẽ đúng ô (dùng chuột từ gần bờ để ngắm đá nước). Với luống đã cuốc, các dòng Luống nền và Phủ ướt ghi bốn mảnh 8×8 thực sự được vẽ riêng cho mỗi lớp. Không liệt kê mép đất hữu cơ, cỏ trang trí hay các vật thể khác. Lưới mặc định tắt và không lưu theo nông trại.
- Ngoài chế độ xây, dùng **6–8** hoặc **D-pad ← / ↑ / →** để chọn ô nhanh. Trong chế độ xây, D-pad giữ thao tác chế tạo, di dời, mua và thu hồi như cũ. Chọn ô nhanh công trình chỉ mở xem trước; bấm **A** lần nữa để đặt. Các ô nhanh được giữ theo mỗi nông trại khi lưu và mở lại, kể cả khi món đã hết trong kho.
- **F5** lưu, tự lưu mỗi phút và khi đóng cửa sổ. Hồ sơ riêng nằm ở `%APPDATA%\CozyFarmGolang\river-v1.json`. Xem [hướng dẫn và kiểm thử màn mới](docs/river.md).
- **--river** và **--play** đều mở Nông trại bên suối. Đây là màn chơi duy nhất. Game giữ nguyên dữ liệu cũ và không tự nhập vào River.

## Phố Bến Sậy: mua và bán riêng

Trên đường làng gần nhà có biển **Phố Bến Sậy**. Tới gần, bấm **E / X** để qua phố. Nếu không thấy biển, vào **F2 → Hạt giống → Chỉ đường ra phố** để ghim cổng lên bản đồ. Trong phố, **F4 / LT** mở sơ đồ; **I / Menu** mở túi nông sản.

- **Nhà Hạt Giống**: mua hạt và cám. **Chợ Nông Sản**: bán hàng từ túi, nhận xu ngay. Đến trước đúng quầy, bấm **E / X**, chọn món và số lượng, xem phiếu rồi xác nhận. Chợ không lấy hàng đã xếp vào giỏ giao tại nhà.
- Phố rộng 52×40 ô, có 8 tòa nhà và 3 sạp quanh đài phun nước. Hai quầy mua/bán luôn mở. Năm cư dân còn lại có lịch đi dạo, đôi lúc hiện một câu thoại ngắn; bạn không cần bấm E. Quay về bằng biển ở lối vào. Thời gian nông trại vẫn trôi lúc dạo phố; mở bảng giao dịch thì tạm dừng. **F5** lưu vị trí ở từng khu. Save khi đang ở phố cần ít nhất phiên bản 2. Khi đã có dữ liệu nội thất (v3), nhật ký thiện cảm cư dân (v4) hoặc vườn cộng đồng (v5), phiên bản cao nhất vẫn được giữ khi về trại, đổi khu và lưu lại. EXE không hỗ trợ phiên bản đó sẽ từ chối mở. **Không hạ cấp save bằng cách về trại hoặc sửa số Version.** Xem mục tương thích dưới đây. Bản chơi thử không đọc hay ghi save thật.
- [Chỉnh phố bằng JSON, thêm quầy và cư dân](docs/river-town-content.md). [Asset dùng cho từng khu và tiêu chí kiểm hình](docs/river-town-asset-audit.md). Phố nằm trên bản đồ riêng nhưng **không** dùng ví, túi hay nông trại thứ hai.

## Trồng trọt và chăn nuôi River

- Nông trại mới có thẻ **Làm quen**, tự đổi theo đất, cây và chuyến giao hàng. Bấm **F3** / **RT** hoặc dùng nút trong **Trợ giúp** để bật lại hay ẩn; không bắt buộc làm theo.
- Bắt đầu với 12 hạt lúa, 9 khẩu phần, 1 bò và 2 gà. Cuốc ô cỏ hợp lệ một lần, chọn hạt và gieo. Mở **Hạt giống** bằng nút trên màn hình, phím **G** hoặc nhấn cần phải; nếu hết hạt, chọn giống để xem giá và ghim cổng sang phố; đến quầy sẽ chọn sẵn đúng hạt, không tự mua. Đất khô vẫn lớn chậm; mưa và tưới làm tăng tốc. Gặt để lấy **vật phẩm**, không nhận tiền ngay. Bốn cây ăn quả giữ gốc và cho quả lại. Khi rê chuột lên ô đã gieo (hoặc ngắm ô bằng phím/tay cầm), tên cây hiện ngay bên cây: thanh xanh lá phía trên là tiến độ phát triển, thanh xanh nước phía dưới là độ ẩm. Rời ô thì ẩn. Với cây ăn quả, thanh trên theo tiến độ tán trước, sau đó là từng lứa quả; hái xong lứa mới bắt đầu từ 0%. Công cụ **Dọn** cần bấm xác nhận một lần nữa nếu nhắm vào cây ăn quả sống.
- Mở **Nông vụ** để xem hàng, tra giá giống, nạp hoặc rút hàng gửi bán, chế biến và xem giá. Mục Giao hàng có ba bộ lọc **Tất cả**, **Có thể gửi** và **Trong giỏ**. **Gửi 1** chuyển ngay một món; **Gửi số lượng** cho xem số món giữ lại và tiền dự kiến trước khi xác nhận. Nếu túi chỉ đủ chỗ cho một phần, **Rút tối đa** ghi số món lấy được và giữ phần còn lại trong giỏ. Khi đứng gần cửa chuồng, **Tương tác** mở bảng riêng cho nạp máng, thu sản phẩm và mua con.
- Đầu bảng Nông vụ hiện số ô đã dùng trong túi nông sản (36 ô, mỗi ô tối đa 99 món cùng loại). Khi không còn ô trống, Giao hàng và quầy hạt vẫn báo còn xếp thêm được bao nhiêu của món đang chọn. Hàng đã nằm trong giỏ không chiếm ô túi.
- Trong **Chế biến**, chọn mẻ ×1, ×5 hoặc ×10 để xem lượng dùng, thành phẩm và số ô túi. Nếu thiếu nguyên liệu hoặc chỗ, cả mẻ không trừ vật phẩm.
- **Đơn khách** trong Nông vụ là việc tự chọn, không có hạn. Kiểm tra số món trong túi rồi xác nhận giao để nhận xu ngay: 3 lúa mì → 22 xu; 2 trứng + 1 sữa → 22 xu; 1 bột mì + 1 phô mai → 23 xu. Mỗi đơn thưởng thêm 4 xu so với gửi số hàng đó thường; tối đa một đơn từ mốc 06:00 đến 06:00 hôm sau. Không lấy hàng đã gửi trong giỏ.
- Ở cửa Xưởng, Cối xay và Nhà kính, **Bắt đầu** rồi **Xác nhận** để dùng 2 vật liệu cho mẻ cũ. Bảng hiện giờ mẻ xong; **Bán mẻ** chỉ nhận xu cho sản phẩm đã xong, không tự bắt đầu mẻ mới.
- Lúc **06:00**, hàng gửi được trả tiền đúng một lần. Mục **Biên nhận** trong Nông vụ giữ lần giao có tiền gần nhất, gồm số lượng, đơn giá và tổng tiền thực nhận. Một khẩu phần cho mỗi con tham gia sản xuất: gà cho trứng, bò cho sữa. Chuồng hết thức ăn thì nghỉ; sản phẩm đầy thì giữ lại. Túi đầy không làm mất cây hay sản phẩm. Dọn cỏ dại lấy thức ăn; thu thức ăn cơ bản từ Nông vụ tối đa một lần mỗi ngày.
- Chơi thử nhanh: nhấp đúp **debug-river.cmd** (hoặc `./cozy_farm.exe --river-debug --growth 60`) dùng nông trại tạm trong bộ nhớ. Chỉ cây lớn nhanh hơn, không đổi giá hoặc nhịp 06:00. Mở game bình thường vẫn 1×. Không ghi vào save thật.
- **F5** lưu cả khi đang mở Túi, Sổ nông vụ, Hạt giống hoặc Bản đồ, không làm chạy thời gian hay đóng bảng. Tay cầm: mở Túi bằng **Menu**, chọn **Lưu** rồi nhấn **A**. **Thoát game** trong Túi luôn hỏi trước; chọn **Lưu và thoát** để ghi tiến độ rồi đóng. Bản xem thử vẫn không ghi save. Nếu đóng cửa sổ mà chưa lưu được, game giữ nguyên nông trại và báo lý do. Chọn **Ở lại** để thử lại khi có thể, hoặc chọn rõ **Thoát không lưu** để bỏ thay đổi chưa lưu; game không ghi đè bản mới hơn.
- Lần đầu lưu từ hồ sơ cũ, game giữ bản gốc cạnh save dưới tên `river-v1.json.pre-farm-economy.bak`. Sản phẩm cũ bán được đúng 5 xu/món; không tự bán hoặc trả xu khi đọc lại. Đây là bản sao trước khi di trú kinh tế, không phải bản sao trước mọi lần cập nhật. Nếu mở save lỗi, chạy **play-vi.cmd** để giữ thông báo. Game không tự khôi phục hay ghi đè. **xem-thu.cmd** mở bản chơi thử không sử dụng save.

Cần trái tay cầm hỗ trợ đi chậm theo độ nghiêng; di chuyển bằng WASD giữ tốc độ cũ. Bấm **F4** / **LT** hoặc chọn **Bản đồ** để định vị nhà, giếng, chuồng và vị trí đang đứng. Thời gian trong game tạm dừng khi mở bản đồ. Dấu vuông là cây chín, gạch ngang là cây cần tưới, chấm nhỏ là cây đang lớn và đủ ẩm. Cột **Dự báo** cho biết đang mưa hay không và lần mưa bắt đầu hoặc tạnh tiếp theo trong 12 giờ trong game. Mưa được tính khi cường độ thực lớn hơn 0, kể cả lúc chuyển pha; đây không phải dự báo độ ẩm của từng ô đất. Hướng về người khách đang đi dạo rồi bấm **E** / **X** để hỏi mẹo theo tình hình nông trại.

**Tự lách vật cản:** Khi giữ một hướng di chuyển gần góc nhà, cây, hàng rào hoặc đồ đạc, nhân vật tự lách qua đoạn ngắn nếu có lối an toàn để tiếp tục tiến. Thả hoặc đổi hướng để hủy lách. Giữ cách điều khiển cũ tại mép nước để căn vị trí câu cá; tường dài và đường không đủ chỗ vẫn chặn bình thường; di chuyển chéo, ngắm dụng cụ và chế độ xây dựng giữ điều khiển cũ. Không đổi định dạng bản lưu.

**Ảnh toàn nông trại:** Mở bản đồ nông trại bằng F4 rồi chọn **Chụp toàn nông trại** (hoặc phím J / nút R3 tay cầm khi đang ở bản đồ). Game xuất ảnh JPEG 3200 × 2048, chất lượng 95, không có HUD. Trên desktop ảnh nằm trong `Downloads/CozyFarm` với tên riêng theo thời điểm; trên web trình duyệt tải ảnh trực tiếp về thiết bị. Chụp ảnh không lưu tiến độ, không tải lên mạng và không sửa thời gian chơi. Chờ trạng thái hoàn tất trên bản đồ.

### Tương thích bản lưu và quay lại EXE cũ

- Trước khi nâng cấp, đóng mọi phiên game rồi sao chép cả hồ sơ River và các bản sao lưu hiện có sang thư mục riêng. Không dùng EXE cũ với hồ sơ đã được bản mới ghi. Ngay cả v1/v2 cũng có thể chứa vật phẩm, giao dịch hoặc trường dữ liệu mới mà EXE cũ không hiểu.
- Nếu cần quay lại một EXE cũ, chỉ dùng **bản sao được tạo trước khi nâng cấp, tương thích với đúng EXE đó**, trong hồ sơ thử biệt lập. Giữ nguyên cả bản lưu mới lẫn bản sao gốc; không đổi tên/ghi đè hoặc xóa dữ liệu thật để thử. Không có đường hạ cấp save được hỗ trợ. Nếu không có bản sao phù hợp, tiếp tục dùng EXE mới.
- Phiên bản web có tiến độ riêng trong trình duyệt, không tự đồng bộ với Windows và không hỗ trợ nhập/xuất save trong bản hiện tại. F5 trong game lưu tiến độ; Ctrl+R tải lại trang. Xem [quy trình nghiệm thu và kiểm tra tương thích](docs/release-process.md#gate-tương-thích-save).

## Build và kiểm tra

Chạy `./build.ps1` trong PowerShell với Go và thư mục assets cục bộ. Script chạy test, build rồi kiểm tra River bằng dữ liệu tạm trước khi thay EXE. Dùng `./cozy_farm.exe --help` để xem các tùy chọn.

[Tài liệu lịch sử Classic](docs/classic-history.md) chỉ áp dụng cho các phiên bản trước.
