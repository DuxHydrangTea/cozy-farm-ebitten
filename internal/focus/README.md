# Precision target selection

The original Odin Focus Assist enumerates targets inside the player's actual interaction radii, then sorts by squared distance, preserving normal tie order. The nearby farm grid may yield a bound slot or an empty soil-cell id. In Town, neighbors use a strict talk radius; gates, stalls, and the festival bulletin include their boundary.

The selector is session-only. Closing or cycling never changes the farm. Use must revalidate the displayed target; a disappeared target cannot become the nearest one instead. A focused field or pen action is always single, even while the usual batch modifier is held.

**Keyboard:** Tab to focus, Shift+Tab or Left to go back, Tab or Right to advance, E/Enter to use, Esc to close. **Standard controller:** LB+A to start; D-pad or shoulder buttons to cycle, A to use, B to cancel. Mouse actions require pressing and releasing the same button; an outside click cannot affect the world beneath the card.

Pure tests exercise sparse-cell ties, single-target identity, inclusive/exclusive radius boundaries and conflicting actions. Desktop route tests cover walking from the normal spawn, selecting the second neighboring plot, inventory counts, stale targets, clicking outside, and viewport invalidation. Automated controller cases are not physical-device tests.