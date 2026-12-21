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
