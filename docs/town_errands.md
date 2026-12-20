# Town errand notebook

Open **Map → Town errands** (T on the atlas, LT on a controller). Add any of the five counters and return to the atlas or field; the list stays with the current session. It never reserves stock, changes a farm save, teleports, auto-shops, sleeps, or marks a counter done on arrival. The outline on the town map indicates the next pending stop, independently of the regular map pin and farm chore flag.

| Action | Keyboard | Controller |
| --- | --- | --- |
| Choose a counter / change order | Up/Down; Left/Right | D-pad |
| Add / remove focused counter | Enter | A |
| Mark done / undo | D | LB+A |
| Focus next outstanding counter | N | RB |
| Pin first outstanding stop | M | LB+X |
| Walk / sprint estimate | W | Left stick press |
| Return: stay / farm / bed | R | X |
| Compare routes / apply a shorter order | S / P | Y / LB+Y |
| Clear list / restore its exact prior state | Delete | RT |
| Return to atlas | T or Esc | LT or B |

The route compares actual collision-checked legs and includes the correct gate arrivals on both maps. It computes at most one new leg per update and retains fixed counter-to-counter distances when the player moves. A five-counter comparison covers up to 120 orderings. Ties use a deterministic counter order. Applying only a strictly shorter route preserves completed slots; a pending or unreachable leg is never shown as zero seconds. Times exclude trading and delays; the clock caps at the end of the playable day.

The active counter shows a one-unit preparation note using actual seed, pen, deed, market, Courier or cookbook rules. Chest stock is not treated as bag stock. Selecting a counter, reaching it and manually marking it done are three distinct actions.

Tests: `go test -count=1 ./internal/errands` and `go test -count=1 -run '^TestM8.*Errand' ./internal/desktop`. The dispatcher is exercised with synthetic movement and input, including the Farm gate → Seeds → Market walk, not a physical gamepad. For a native geometry-only view use `--smoke --smoke-scene errands` or `errands-best`; an optional new `--capture` path must be beneath TEMP.