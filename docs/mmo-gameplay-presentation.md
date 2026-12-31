# MMO input and presentation

The four changes on main-mmo preserve the existing movement, command, UI and rendering contracts. Verify each step with desktop regression tests.

4. Evaluate action-specific blockers at the point of use. Preserve session, pose and revision checks at the final authority boundary.
5. Route modal input by ownership, preserving Escape order, release latches, focused controls and ongoing network work.
6. Coalesce typed notice and XP changes per Update. Keep current text, expiry and final-write ordering.
7. Separate visual projections from authoritative state. Verify scratch release, camera alignment and cache ownership. Compare repeated benchmarks on the same machine.

Local skills applied here are ebitengine-game (simulation and events on Update), input-systems (held movement versus press edges), game-ui-ux (modal focus and event-driven HUD) and performance-optimization (measure the same route three times). Scripted input is separate from physical controller testing.

## Regression checks

- Run `go test -count=1 ./internal/desktop -run '^Test(MMO|RiverMMO|FeelB|FEEL01)'` for gameplay and `go test -count=1 -p 2 ./...` for the full suite. PostgreSQL integration requires a dedicated test database. Native renderer tests require local art and separate processes.
- Check simultaneous inputs, release after loss of focus, modal handoff, command ownership, retry priority, notification expiry, TCP movement, camera alignment and export. The nested projection test forces a panic and verifies that the active view, pen geometry cache and room data are released or restored.
- Against `fa984c0`, all 215 MMO notice writes retained their text or format arguments. The deterministic native map fixture produced the same CRC32 (`8aae5dbc`) over its 3200 × 2048 RGBA buffer on the same Windows machine. This is a local comparison, not a portable golden image.
- The Windows online entry point opened and closed in an isolated directory. Farm movement, Town with two clients, command handling and map export passed separate native GPU runs. Browser verification was a WebAssembly build only.

## Verification on Windows amd64

The uncached suite passed 4,695 tests including subtests, with 90 opt-in or environment-dependent skips and no failures. The four GPU checks above ran separately. Go vet passed. The local Ebitengine checker reported the same 33 deprecated API warnings and 7 loop review warnings as the baseline, with zero errors.

Five alternating runs per version on an i7-12650H, 500 ms per benchmark, comparing the pushed commit with the four phases together. Times are median nanoseconds per operation. All four paths had zero allocations per operation in both builds.

| Benchmark | fa984c0 | Updated |
| --- | ---: | ---: |
| InputRouting | 42.79 | 39.23 |
| FarmPresentationCameraPair/scratch | 10,756 | 11,321 |
| CropHoverDensePlacement | 15,998 | 17,911 |
| RefillExplicitFeet/explicit-feet | 9,076 | 9,154 |

Hover and camera medians increased by 12% and 5% respectively. Run-to-run variation was substantial. For example, hover ranged from 14,897 to 34,855 ns before and 14,838 to 22,237 ns after. These samples do not establish an FPS change.

## Phases 8 through 13

8. Keep location derived from transport modes. Only validated arrivals enter Town or Indoor. A Town return closes its streams before snapshot installation. An Indoor return validates the snapshot before closing its lease. Suspension preserves uncertain joins and leaves.
9. Inject client input, visual and retry time for replay. The default reads the monotonic clock at each existing sampling point. Transport deadlines and server timestamps retain their own authority.
10. Split Fishing, Building, Market, Inventory and Town into files by responsibility. The handlers share the desktop package. Keep network results separate from input and drawing.
11. Use the tool spec for cadence eligibility, visual timing and single-target effects. Keep the fallback animation separate from eligibility. Walk parameters and preview ranges remain client-side. Existing crop and animal content stays authoritative.
12. Pass explicit feet to waypoint rendering. Retain the prediction handoff sample even without an active pin. During hover placement reuse matching crop extents within a single query and stop scoring when the candidate cannot improve the best result.
13. Run `TestMMOArchitecture` as part of the existing Windows CI suite. It checks imports, direct device reads in MMO files, and direct writes through the snapshot field in draw methods. Indirect writes through aliases still need regression tests and review. CI also builds WebAssembly and records allocation and timing benchmarks. Existing allocation tests enforce zero allocations on warmed paths.

The local Ebitengine and input rules keep gameplay on Update, preserve held versus pressed semantics, and keep typed login characters outside recorded input. Following the performance skill, three alternating 500 ms benchmark runs on Windows compared the same dense hover fixture against `5747554`. Median placement fell from 14,900 to 7,276 ns/op. The waypoint camera comparison measured 11,302 ns/op for the copied projection and 13.46 ns/op for explicit feet. Both waypoint variants use the same predicted pose and exclude text, drawing and network work. All of these measurements reported zero heap allocations.

The final local uncached run passed 4,700 tests and subtests with 90 skips. Five separate native GPU checks covered movement, Town, commands, crop hover and map export. A temporary differential test matched the original hover algorithm on 5,000 seeded cases. Map CRC32 remained `8aae5dbc`.

Three local runs timed the client Draw call alone, excluding snapshot verification and screenshot writes. Median P95/P99 was 5.01/5.56 ms for Farm and 4.30/7.47 ms per client for two-client Town. Whole test processes recorded 17–18 and 25–26 GC cycles respectively, including fixture and verification work. These short scenarios do not establish sustained frame rates or crowded-server performance.
