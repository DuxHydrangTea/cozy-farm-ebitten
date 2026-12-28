# Mộc & Lá V1 — offline parity pilot

Base: main 31743e13. The same code-generated 360×252 UI atlas, generator and
nine-slice helper used by the approved MMO pilot #102 are copied byte-for-byte.
Only the offline rendering layer is changed: F1 farm/town/interior Help,
personal inventory/warehouse I, F2 shipping list and quantity confirmation.
Existing hitboxes, item icons, text content, selection/navigation, persistence,
clock, economy and trade remain unchanged. Normal world quick slots keep their
original drawing code; the theme is only used while inventory is open.
Other farm panel modes and world HUD are intentionally unchanged in this pilot.
No online code, auth, reconnect, Storage V2, save files or licensed artwork.
