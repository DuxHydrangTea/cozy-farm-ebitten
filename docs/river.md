# Nông trại bên suối

## Kiểm tra theo hướng dẫn tại 47ad654288b1dfa9056d8109af64e0e337e9e4d9

- Logic và lưu trữ — đọc lại Level Design, Input Systems và Ebitengine Game. Kiểm tra lối đến cửa với cùng lưới va chạm, tách cập nhật thế giới khỏi thao tác và hiển thị. Test thay đổi độ ẩm, ưu tiên ô gần, chặn cửa, chuyển đàn và mở lại dữ liệu tổng hợp.
- Thư mục nguồn hướng dẫn gồm skills/disciplines/level-design, skills/disciplines/input-systems và skills/ebitengine/ebitengine-game. Không kèm mã nguồn hay hình ảnh từ tài liệu ngoài.

- Màn Windows — đọc lại Ebitengine Game, Level Design và Input Systems tại cùng phiên bản ghim. Kiểm tra tách Update/Draw, khung sprite, đường vòng qua cổng, góc camera, nhấn/giữ/nhả và hủy không tiêu nước. Đã xem khung hình thực của sân nhà, vùng xem trước và cầu gỗ khi mưa. Kiểm thử đầu vào bằng kịch bản, chưa thử tay cầm vật lý.

## Bắt đầu

Mở cozy_farm.exe khi có thư mục assets hợp lệ cạnh EXE. Màn mới dùng tiếng Việt. River là màn chơi duy nhất. Dùng --river-preview để chơi thử không lưu. Dữ liệu mới lưu riêng trong %APPDATA%\CozyFarmGolang\river-v1.json và không nhập dữ liệu cũ. Bản chơi desktop bình thường dùng V10: mỗi phút thực là một phút game, theo giờ Việt Nam (UTC+7). Khi mở hồ sơ cũ, di trú và đồng bộ được ghi trước khi nhận thao tác, không chờ F5. Bản gốc giữ riêng ở `%APPDATA%\CozyFarmGolang\river-v1.json.pre-realtime-v10.bak`, không thay thế `river-v1.json.pre-farm-economy.bak`. F5 lưu ngay. Khi đóng cửa sổ hoặc mỗi phút thực, game lưu trạng thái đã xác nhận. Nếu một cửa sổ khác đã lưu tiến độ mới, bản đang chơi không ghi đè; đóng rồi mở lại để tiếp tục từ bản mới. Khi đóng một phiên chưa lưu được, mặc định là ở lại; chỉ chọn Thoát không lưu nếu muốn bỏ thay đổi ở cửa sổ đó. Chỉ các bản game có kiểm tra này mới phối hợp được với nhau.

Từ sân nhà, đi xuống và sang phải đến 12 ô đất (4×3). Chọn 2, nhấn Space hoặc nhấp chuột để gieo. Chọn 3 để tưới, giữ nút để mở rộng nếu đã nâng bình. Mỗi ô chưa đầy tốn một đơn vị. Khi gần cạn, các ô gần người chơi được ưu tiên. E tại giếng hoặc hướng về nước để châm. U nâng cấp. Chọn 4 để gặt vào túi nông sản. Trong Nông vụ gửi hàng bán; đến mốc 06:00 giờ Việt Nam tiếp theo nhận xu. Dùng 5 dọn cây, đá, cỏ hoặc luống trống rồi dùng 1 để cuốc. Đứng gần rồi hướng về cửa nhà và bấm E để nghỉ; V10 không tua tới 06:00. Giờ thực vẫn chạy khi xây dựng, mở Trợ giúp (F1), Bản đồ hoặc các bảng khác; vẫn dùng F5 để lưu. Ở trại, phố hoặc nhà (khi không đang đặt nội thất), nhấp “Giảm chuyển động” hoặc bấm F7/A khi Trợ giúp đang mở để bật/tắt. Tay cầm mở Trợ giúp qua Túi rồi R3 ở trại, R3 ở phố/nhà. Tùy chọn chỉ giảm hiệu ứng hình ảnh, vẫn giữ tín hiệu cần câu, trạng thái và biên nhận; không đổi tiến độ. Bản desktop lưu riêng với bản lưu nông trại. Web dùng tùy chọn hệ điều hành khi vào game lần đầu, lựa chọn đã lưu của người chơi ưu tiên và áp dụng lại khi reload cùng trang; thay đổi bên hệ điều hành trong lúc chơi không tự đổi. Nếu không ghi được tùy chọn, game báo chỉ áp dụng trong phiên. Bản xem thử/kiểm tra/capture không ghi tùy chọn thật. F4 hoặc LT mở bản đồ: đặt một ghim tạm bằng chuột hoặc phím hướng/D-pad và Enter/A; Tab/Y duyệt các cửa. Backspace/X bỏ ghim. Ghim chỉ hướng thẳng, không tự di chuyển và không ghi vào bản lưu.

B mở kho. Cuộn hoặc Z/X chọn mẫu. P mua, C chế tạo. Di chuyển gần vị trí mong muốn và bấm Space hoặc chuột trái để đặt. Ô vàng đánh dấu lối vào. M chọn vật thể để dời rồi đi đến chỗ mới. Esc hoặc chuột phải hủy, R thu hồi đồ trang trí. Dùng E tại cửa chuồng để nạp thức ăn, lấy sản phẩm vào túi hoặc chọn mua con riêng, ở kho để cất / lấy vật liệu. E tại Quầy hàng để xem và chọn số vật liệu đem bán; chỉ xác nhận mới đổi vật liệu lấy 2 xu mỗi đơn vị. E ở xưởng hay cối xay để chọn mẻ chế biến. E tại Nhà kính mở Tách giống: chọn nông sản trong túi, xác nhận đổi 1 nông sản lấy 2 hạt cùng giống. Mẻ vật liệu cũ của Nhà kính vẫn có nút riêng.

Tay cầm chuẩn dùng cần trái để đi, A dùng công cụ, B hủy, X tương tác, Y xây dựng, LB/RB chuyển mục, View nâng bình. Trong kho dùng phím hướng lên để di dời, xuống để thu hồi, trái để chế tạo, phải để mua.

## Thông số thử nghiệm

Khởi đầu với 100 xu và 12 đơn vị vật liệu chung. Có 28 loại cây, 12 hạt lúa và 9 khẩu phần ban đầu. Gieo hợp lệ tiêu một hạt. Lúa cần khoảng 5 giờ đủ ẩm theo quy tắc V10 mặc định (3 ngày trong chế độ kiểm thử cũ); mỗi lúa giao bán nhận 6 xu. Lần gặt thứ ba tặng đèn và mở mẫu. Bình bắt đầu với 20 đơn vị, mỗi cấp thêm 20, tối đa 5 cấp. Vùng tưới lần lượt là 1×1, 1×3, 3×3, 3×5 và 5×5. Dùng một đơn vị vật liệu chung cho chế tạo. Mẻ vật liệu kiểu cũ dùng 6 giờ; công thức nông sản ở Xưởng đổi lúa thành cám/bột, sữa thành phô mai. Chuồng Standard chứa tối đa 4 con; chuồng Custom cấp 1/2/3 có trần 4/8/12 con, sức chứa thực là số nhỏ hơn giữa trần cấp và số ô sử dụng được chia 4 (gà) hoặc 6 (bò), làm tròn xuống. V10 dự báo mẻ của từng con: gà 6 giờ, bò 8 giờ theo quy tắc mặc định, tùy cám đang có và kho của con; con có kho đầy được bỏ qua và không tốn cám. Mốc 06:00 vẫn dùng cho giao hàng. Vịt ở ao là cảnh vật. Khách đi từ nhà tới giếng theo thời gian và trú mưa, chưa có hội thoại. Màu viền, nền giao diện và chữ được vẽ bằng Ebitengine. Cảnh, nhân vật và vật thể lấy từ PNG cục bộ.

## Kiểm tra

Chạy go test -count=1 ./... rồi build.ps1. Trong thư mục tạm riêng, chạy EXE với --river-check --assets và đường dẫn tuyệt đối đến assets của bản Go. Chế độ này tạo hồ sơ tạm mới và tự thoát. Chạy thêm --self-test. Dùng --river-debug --growth 60 để chơi thử tăng trưởng nhanh trong bộ nhớ; --scene crop, coop, barn hoặc shipping để kiểm tra các màn. Không chạy hồ sơ thật khi kiểm thử.

## Chuyển động nhân vật

Đọc lại Ebitengine Game, Camera Systems và Input Systems tại phiên bản ghim trên. Dùng cùng tọa độ pixel đã làm tròn cho chân nhân vật và camera. Kiểm tra đi thẳng, chéo, chạy, đổi tư thế sau va chạm và nhịp bước theo quãng đường. Kịch bản EXE đi 24 nhịp qua cầu trong môi trường tạm, không dùng tay cầm vật lý.

## Khởi chạy duy nhất

Đã đối chiếu Ebitengine Game và Game Loop tại phiên bản ghim 47ad654288b1dfa9056d8109af64e0e337e9e4d9. Kiểm tra EXE Windows không tham số với APPDATA tạm, lệnh trợ giúp, từ chối lệnh Classic, kiểm tra River và vòng lưu rồi mở lại bằng dữ liệu tổng hợp. Chế độ xem thử dùng cùng màn River và không lưu.

## Lối đi cố định

Không cấp, mua, chế tạo, gắn phím nhanh, đặt hay di dời tile Lối đi. Giữ ID Path để đọc các bản lưu cũ. Đã đối chiếu Level Design và Ebitengine Game tại phiên bản ghim. Kiểm tra DESIGN_ENV theo thứ tự: ID Path giữ nguyên, hàng đợi sắp xếp theo chân và điểm neo không đổi, đường cũ vẫn đi qua được, bộ lọc nearest giữ nguyên. Không sửa bố cục, atlas hay cách nối đường. Test Go và kiểm tra Windows River sử dụng dữ liệu tạm.

## Phạm vi canh tác

Chỉ cuốc và gieo trên ô cỏ trống ngoài vành 1 ô (16 px, gồm góc chéo) quanh toàn bộ nền các công trình tương tác. Luống cũ trong vùng cấm vẫn được chăm và thu hoạch. Kiểm tra Level Design và Ebitengine Game tại phiên bản ghim về giới hạn địa hình và tách logic khỏi Draw. Dùng chung Targets cho xem trước và thực thi. Test Go kiểm tra cuốc một lần là có thể gieo, góc chuồng, ô thứ hai và thu hoạch cũ. Windows River kiểm tra lưu và mở lại bằng dữ liệu tạm.
