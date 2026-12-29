# Native MMO: farm map and actual full-world JPEG

F4 (or existing standard pad LT) is farm-only. It exclusively owns input,
requests STOP and waits for the current server actor's atomic stopped witness
(all written movement acknowledged). It then makes one explicit authenticated
full GET /farm with owner verification, V12 cursor validation and revision floor.
If the refreshed snapshot advanced the epoch, it waits for an exact matching
server pose/revision. No ordinary idle/conditional GET can start while the map
is open; movement remains STOP and closing requires physically neutral input.
Escape/focus loss closes and disarms pending capture; a full GET in progress
can finish safely to retain a rotated auth result, but cannot reopen an
abandoned map.

The map displays the actual owned snapshot at the UTC applied cursor, including
crop symbols, authored terrain categories, building entrances, fish markers and
a current authoritative self marker. The map is a survey, not the exported
picture. Pins are presentation-only and show the existing straight bearing
HUD after close; no automatic movement or durable pin command. Time continues
on the server; map explicitly labels its snapshot UTC hour/minute. Reopen F4
for a new snapshot, rather than progressing it locally.

J / click / R3 uses the existing full real-art world renderer, **3200×2048**
at JPEG quality 95, with its existing paused-render and exclusive native
Downloads/CozyFarm timestamped file delivery. The captured view temporarily
uses verified authoritative feet and facing, and a cosmetic frame derived
from the server's observation timestamp, then restores the original renderer
state. Queue waits for a fresh atomic STOP ACK; transient heartbeats alone do
not close the read-only survey. A changed pose, revision, lease or owner
disarms the export instead of claiming stale world data is current. No
River.Update, local save, simulation clock advance, browser upload or new
server mutation is invoked. Encoding after successful GPU capture performs
only CPU JPEG work and the requested local exclusive file write.

The independent native test uses synthetic V12 + real loopback mock WebSocket
and owned HTTP GET; GPU witness is opt-in with the authorized local asset
pack (COZY_QA_ASSETS) and writes two test JPEGs under a temporary directory,
not the user's Downloads. No personal save or raw asset is added.

## Deliberately absent native offline-only presentation features

The separate native online F1 help panel uses mode-specific controls and a
device-local reduced-motion preference under the isolated CozyFarmOnline
configuration namespace, not the offline save or economy. Offline F5 save
reload, sleep/time skip, debug/cheat shortcuts and local save-exit are not
mapped to online controls. F4 map/JPEG is private farm only: no shared town
or interior panorama claims. An ordinary reconnect remains the existing
server-owned sync operation.
