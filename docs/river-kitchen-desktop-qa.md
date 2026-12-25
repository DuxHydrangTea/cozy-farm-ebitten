# Bếp quán trọ: native desktop QA

On a configured test installation, use an existing system-temp subdirectory and a new capture filename, for example:

```powershell
.\cozyfarm.exe --river-debug --scene kitchen-variants-picker --size 960x600 --capture "$env:TEMP\kitchen-qa\picker.png"
.\cozyfarm.exe --river-debug --scene kitchen-variants-tart-reduced --size 1280x720 --capture "$env:TEMP\kitchen-qa\tart.png"
```

The debug path creates a disposable farm. The save/reopen scene uses a separate temporary file and cleans it up. No scene reads a player profile.

| Scene suffix after `kitchen-variants-` | What must be visible |
| --- | --- |
| `bread` | Read-only bánh mì quote, two bột mì, 20 xu, 30 minutes |
| `salad` | Salad quote; repeated vegetable uses one line with the combined amount, 16 xu, 20 minutes |
| `picker` | All nine legal options, combined required vs. available counts, current selection and cancel |
| `fish-locked`, `fish` | Holding cá thường is not enough to unlock; the normal fishing claim opens cá áp chảo |
| `tart-locked`, `tart` | 0/2 deliveries while locked; completing a rotating bánh mì and Salad order opens tart |
| `queue`, `full`, `claim` | Shared two-job queue; full bag leaves the dish at the stove; claim leaves the other job intact |
| `order` | Real rotating restaurant order for bánh mì shown as a read-only delivery quote |
| `save` | Two queued meals and original bag counts after opening the disposable saved state |

Append `-reduced` to any selector for reduced motion. Check both window sizes. Use the mouse or Tab/D-pad, then Enter/gamepad south. Changing a picker choice does not consume ingredients. Escape or east cancels the picker or quote before it can close the main panel. Press and hold on a button, resize, then release: a fresh press is required. A failed save or switching focus cancels the quote. The order button opens the existing order board.

The four project-owned PNGs use only these paths for any separately maintained web embed allowlist; this desktop change does not edit web configuration:

- `internal/desktop/art/original_food/bread_loaf.png`
- `internal/desktop/art/original_food/salad_bowl.png`
- `internal/desktop/art/original_food/cooked_fish_dish.png`
- `internal/desktop/art/original_food/fruit_tart.png`

The original Trứng chiên still uses its current atlas crop. No external icon packs are bundled.
