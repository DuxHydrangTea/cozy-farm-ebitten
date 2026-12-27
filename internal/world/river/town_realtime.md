# REALTIME V1 C2-Town

All authored TownLife and TownAnimals opening/closing/phase/work windows are
still logical farm minutes. Realtime samples map one minute to 3,600 visual
ticks (60Hz), rather than 120 legacy ticks; stride/dwell/fade/clip durations and
the original 360-tick rotating slot stay fixed in seconds. Closed tours are
bounded by the scaled opening/closing windows; merchants stay at counters.
Standing water/land fauna use the same timing; static anchor, visibility,
sequence and sprite lookup are unchanged. Existing butterfly fixture loops
already use frame-rate animation and farm-minute visibility, so are unchanged.

TownPoseTime is a read-only value. The desktop integration supplies the cached
`realtimeVisualSecond() (bool,float64)` from Update: use a fractional second
inside the settled minute during live play, freeze to the settled cursor while
catching up or on backwards clock. Draw, HUD, greeting, affinity reach/gift
preview and commit, and panorama share this sample. Legacy wrappers remain
available to standalone fixture/demo QA. No wall-clock reads from Draw, no
new save field, production, route content, asset or dependency changes.

QA samples real content at 60Hz around hour/phase and minute boundaries and
ten contiguous noon minutes, checks all remaining minutes, bounded movement,
valid clip frames, static habitat anchors, merchants, 18 walkers, 7 moving yard
animals, deterministic reload and a real greeting/gift target that differs
from the legacy tick sample. The test uses synthetic state only. Independent
integration should test cached fractional-second movement in the desktop/
browser runtime, including pause/catch-up and when near a moving resident.
