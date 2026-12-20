# Field Guide and Controls

Press **F1** or click the **Field guide** HUD button to choose a guide. **V** opens the Vietnamese guide directly. **F** or **RB+B** opens the Controls reference. From Pause, choose **Guide**; with Vietnamese display language the Pause shortcut opens the Vietnamese guide directly. Closing a nested guide returns to its parent page. Closing a guide opened from Pause restores the same Pause selection.

## Hướng dẫn tiếng Việt

| Mục | Nội dung |
| --- | --- |
| **Ngày đầu** | Ngày hiện tại, hạt thực sự có trong túi hoặc rương, đúng ô thanh dụng cụ, mùa vụ, việc cần làm và chỗ còn trong túi. |
| **Chợ và xưởng** | Giá lúa mì hôm nay, lô mua/bán khả dụng, gợi ý để dành, dự báo sáng mai và các món mở theo cấp. |
| **Lưu và hồ sơ** | Hồ sơ Go riêng, giới hạn chế độ thử, lưu/tải tiến trình, xem và xác nhận khôi phục, lưu tùy chọn riêng. |

Trái/phải hoặc nhấp vào thẻ để đổi mục. **Tab/RB** đổi chữ thường/chữ lớn, giữ nguyên mục đang đọc. Dùng lên/xuống, **PgUp/PgDn**, bánh cuộn trong khung hoặc nút trang để lật; **Home/End** tới đầu/cuối. Cỡ chữ và mục đọc chỉ là trạng thái của lượt chơi.

## Controls

Four categories cover Explore, Farm, Town, and Save & options. The device indicator names the last active input method. The cards are read-only, and the mappings are those in the Go build, not old Odin-only bindings. For example, **Shift/X** or gamepad **Y** toggles a permitted shop's batch mode, and **F12** opens a guarded backup review; it does not restore anything immediately.

Validation uses the actual Go renderer font at 840, 900, 960, 1067 and 1440 logical width. Synthetic input verifies world and Pause entry, nested back, resize-stale pointer rejection, and that Guide shortcuts don't override Bag Finder or Chest controls. Native scenes: `guide-vi`, `guide-large`, `guide-market`, `guide-save`, `controls` and `controls-town`. A logical controller-edge replay is not a physical gamepad test.
After implementation, reviewed the pinned [Game UI/UX](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/disciplines/game-ui-ux/SKILL.md) and [Input Systems](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/blob/47ad654288b1dfa9056d8109af64e0e337e9e4d9/skills/disciplines/input-systems/SKILL.md) references: keep parent focus on return, verify accent-aware text measurement at multiple real viewports, and distinguish fresh input edges from held movement or stale pointer state.