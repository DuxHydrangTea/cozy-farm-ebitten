# Kiểm tra cảnh bên suối

Đã đối chiếu ảnh atlas và kích thước PNG cục bộ trước khi đặt cảnh. Ô 16×16 px, lề 0, khoảng cách 0. Ký hiệu (cột, hàng) bắt đầu từ 0 trong atlas. Bản đồ dùng (hàng, cột). Lớp nền → địa hình và đường → chi tiết mặt đất → hàng đợi Y chung trong riverGame.Draw → thời tiết → UI. Trang trí đặt lệch theo bước 4 px.

## Atlas đã kiểm tra

- Grass_3_Middle, Path_Middle, Water_Middle, FarmLand_Tile_Squared_01 và 02 dùng (0,0). Path_Decoration và Water_Decoration dùng (0–2,0).
- Grass_Tiles_3 dùng (0–2,5–7) và góc lõm (0–1,8–9). Water_Tile_3 dùng (0–2,0–2) và (0–1,3–4). Cùng bố cục 3×5, ghép theo láng giềng của landground, kể cả 4 ô chéo. Pavement_Tiles dùng (0–1,0–1) theo landground.Pavement.
- Wooden_Deck_Tiles (3,0) và (3,1) là ván kín. Ảnh thử và dữ liệu màu xác nhận cột 2 chứa nửa ô nước, cột 1 có nửa ô trong suốt. Bridge_Wood_1 dùng dải giữa x=16, y=12, rộng 16 cao 48 px. Waterfall_3 (khớp nền cỏ số 3) gồm 6 khung 48×80 px.
- Fences lưới 4×4 theo bảng N,E,S,W trong terrainart; cổng (1,0). Outdoor_Decor ô (5,4) đá và (2,0) cỏ. Flowers cột 0–4 hàng 0–5. Grass_1_Anim, Grass_3_Anim, Flower_Grass_1_Anim, Water_Middle_Anim_1, Cattail_1_Anim, Lillypad_Green_3_Anim, Lillypad_Red_4_Anim và Rock_3_Water_Anim dùng (0–7,0).
- Sprite tự do tính bằng px (x,y,w,h). barrels (0,0,16,32) và (16,32,16,32), Hay_Bales (0,0,16,16), Scarecrows (0,0,32,32), Medium_Oak_Tree (32,0,32,48), Big_Fruit_Tree (34,7,27,46). Cây lớn dùng khung trong treeart. Vị trí vẽ bù bóng dưới chân.
- Signs (0,0,16,32) dùng một cột biển gồm bảng trên và chân phía dưới; ảnh thử 32 px cho thấy hai cột biển đặt sát nhau. Picnic_Blankets (0,0,48,48) và Picnic_Basket (0,0,16,16) được kiểm tra từ ảnh gốc 96×528, 96×96 và 32×16 px.
- Các khung còn lại dùng đúng danh sách trong loadRiver, internal/actors, animalart và cropart. Không kèm ảnh nguồn hoặc ảnh kiểm thử trong Git.

## Kiểm tra sau triển khai

Đã đọc lại ebitengine-game, game-visuals và level-design tại bản ghim 47ad654288b1dfa9056d8109af64e0e337e9e4d9 của gamedev-skills/awesome-gamedev-agent-skills. Đã đối chiếu cách vẽ, độ rõ của địa hình và đường đi giữa các điểm tương tác.

1. Đối chiếu ô atlas với ảnh nguồn và thử 256 tổ hợp ô lân cận. Đã sửa khe nước ở góc bờ và sàn bến.
2. Kiểm tra thứ tự nền, địa hình và đường, chi tiết mặt đất, hàng đợi chung theo chân Y trong riverGame.Draw, thời tiết và UI.
3. Kiểm tra điểm neo ở chân cây và công trình, bù phần bóng.
4. TestRiverLandscapeClearance kiểm tra va chạm, khoảng cách thân cây và đường đi. Đã dời đèn khỏi đường. TestRiverPropsReturn kiểm tra thu hồi đồ.
5. Kiểm tra lấy mẫu nearest cho pixel art.
6. Đã chụp ảnh trong game gồm vùng thử 10×10 ô và các cảnh trước, sau bằng hồ sơ tạm. Ảnh lưu ngoài Git. Chưa thử bằng tay cầm vật lý.

Toàn bộ 38 gói qua go test. go vet trên các gói đã sửa không báo lỗi.

## Cuốc hai lần

Ô 16 px, không lề hoặc khoảng cách. Grass_Tiles_1 lấy cột 0–2 hàng 5–7 và cột 0–1 hàng 8–9. FarmLand_Tile và FarmLand_Wet_Tile lấy cột 1–3 hàng 0–2, góc lõm ở cột 4–5 hàng 3–4. Tọa độ tính từ 0. Nền đất nối mọi ô ruộng, luống nối các ô đã cuốc, lớp ướt nối các ô còn nước.

Đã đối chiếu lại ebitengine-game, level-design và game-visuals tại bản ghim trên sau khi sửa. Kiểm tra lần lượt atlas, hàng đợi Y chung, điểm neo chân, va chạm, nearest và ảnh thử Windows 10×10 ô. Không thay đổi đối tượng hoặc va chạm. Ảnh thử dùng trạng thái dựng tạm, có ô đơn, vòng đất, góc lõm và luống tưới một phần. Bản thử thu nhỏ viền làm co ô đơn và thắt luống. Đã bỏ cách thu nhỏ, dùng SoilVertex lấy vùng 16×16 px ở mỗi giao điểm của bốn ô, vẽ nền liền trước lớp đất cuốc và nước. TestSoilVertex kiểm tra vùng atlas các tổ hợp có đất và hai hướng nối chéo. Đã đọc lại ba tham chiếu trên về tỷ lệ pixel, góc nhìn và kiểm tra trực quan, rồi so sánh cùng cảnh 10×10 trước và sau. Loại màu nền phẳng của atlas cỏ và đất khô khi nạp để tránh khung vuông. TestTwoHoePasses kiểm tra hai lần cuốc, chặn gieo và tưới sớm, và không trừ nước khi thao tác sai. Ruộng cũ được coi là đã cuốc. Đất đã cuốc có độ ẩm lớn hơn 0 dùng lớp ướt.

## Hoạt ảnh công cụ và góc chéo

Đã đọc lại ebitengine-game, game-feel và game-visuals tại bản ghim trên. Đối chiếu khung 64 px, sáu cột, hàng 32–43 của nhân vật và 0–11 của Iron_Tools. Kiểm tra các tư thế theo hướng, neo chân (32,41), nearest và hàng đợi chung theo chân Y. Không thay đổi va chạm. TestRiverSwing kiểm tra hủy, thời điểm chạm và chọn công cụ. TestRiverActions kiểm tra lượng nước. Ảnh thử 10×10 dùng đầu vào mô phỏng trong bản Windows tách biệt. Đã thử hai hướng chéo bằng thao tác cuốc. SoilVertex ghép bốn phần tư, giữ góc lõm ở ô chưa cuốc, tránh chồng hai viền lên nhau.

## Gieo hạt và thu hoạch

Không tìm thấy chuỗi được ghi nhãn riêng. Dùng tay trần hàng 32–34 và 26–28, mỗi hướng sáu khung, không ghép Iron_Tools. Crops/Crops.png dùng vùng hạt (84,16,3,3) và bó lúa (96,16,16,16). Đã đọc lại ebitengine-game, game-feel và game-visuals theo bản ghim, đối chiếu nhịp thao tác và độ rõ khi nhìn từ bốn hướng. Kiểm tra atlas, hàng đợi Y chung, neo chân, va chạm không đổi, nearest và ảnh thử Windows 10×10. TestRiverCropGestures kiểm tra thời điểm gieo và gặt, hủy trước khi tác động, không lặp thưởng và không phát động tác trên ô không hợp lệ.

## VFX tại điểm chạm

Đối chiếu atlas cục bộ trước khi ghép hiệu ứng. Rain_Drop_Impact 112×16 có vòng nước ở cột 3–6. Oak_Leaf_Particle, Birch_Leaf_Particle và Spruce_Needle_Particle dùng khung 16×16. Mảnh gỗ lấy từ Crate_Anim (154,18,6,7), đá từ Outdoor_Decor (19,85,11,8), điểm sáng từ Iron_Tools (90,16,1,1). Đất dùng ô đầu 16×16 của hai atlas ruộng, giọt dùng Rain_Drop. Mầm lúa ở Crops (32,16,16,16), phần có màu nằm tại hàng 5–11 của khung.

Sau triển khai đã đọc lại ebitengine-game, game-feel và game-visuals ở bản ghim trên. Đối chiếu việc tách Update và Draw, độ rõ của phản hồi tại điểm chạm, số hạt và tỷ lệ pixel. Đã kiểm tra theo thứ tự atlas, hàng đợi Y chung trong riverGame.Draw, điểm neo gốc, va chạm giữ nguyên, nearest và ảnh Windows 10×10. Dùng đầu vào mô phỏng trên trạng thái mới. GIF từ khung hình game phát ở nửa tốc độ. Hình kiểm tra lưu ngoài Git.

TestFieldEffects kiểm tra tưới thiếu nước, bỏ qua ô đầy, hiệu ứng hết hạn, độ cao mầm và tọa độ khi đổi ô ngắm. TestClearEffectSnapshot kiểm tra đúng loại cây và đá sau khi vật thể được dọn. Hiệu ứng chỉ nằm trong riverGame, đếm theo bước chơi và không ghi vào dữ liệu lưu.

## Sân khởi đầu

Nông trại mới có 12 ô đất đã cuốc, một bò và hai gà. Đối chiếu Level Design và Ebitengine Game ở bản ghim 47ad654288b1dfa9056d8109af64e0e337e9e4d9. Kiểm tra DESIGN_ENV theo thứ tự. Dùng lại atlas Fences 64×64, ô 16×16, không lề hoặc khoảng cách, mặt nạ nối bốn hướng của hàng rào. Nền và luống vẽ trước hàng đợi chung sắp theo chân trong riverGame.drawRiverFrame. Điểm neo ở chân, va chạm cây giữ ở gốc. Kiểm tra đường chính, cửa chuồng và 12 ô gieo bằng test Go. Giữ nearest. Xem ảnh Windows --river-preview, chạy --river-check với dữ liệu tạm.
Rào sau chuồng bò và chuồng gà dùng cùng mặt nạ nối của atlas Fences. Đã đối chiếu Ebitengine Game và Level Design tại bản ghim, kiểm tra hàng rào trong hàng đợi Y theo chân, lối vào phía trước, va chạm không đổi và bộ lọc nearest. TestPenPerimeterOnlyOpensAtFront kiểm tra chu vi và thứ tự vẽ. Đã xem ảnh River trên Windows và chạy kiểm thử lưu tạm.
Camera River — đối chiếu Camera Systems và Ebitengine Game ở bản ghim. Làm tròn ở 1280×720, giữ neo chân trong hàng đợi Y, dùng cùng tọa độ cho con trỏ và khung nhắm. TestRiverDiagonalCamera kiểm tra 4 hướng × 2 tốc độ × 120 bước mô phỏng. Kiểm tra khung Windows có độ lệch nửa pixel thế giới và chạy --river-check. Chưa đo thời gian hiển thị thực tế trên màn hình.
Quán tính River — đối chiếu Ebitengine Game, Physics Tuning, Game Feel và Camera Systems tại phiên bản ghim. Vận tốc và camera cập nhật ở 60 bước/giây, độc lập Draw và không ghi vào save. Mô phỏng nhả phím đo 2,37 px khi đi và 7,32 px khi chạy. Đã kiểm tra đổi chiều, 4 hướng chéo, trượt sát tường, dừng không vượt tâm, đặt lại sau dịch chuyển và Windows --river-check. Chưa thử bằng tay cầm vật lý.
