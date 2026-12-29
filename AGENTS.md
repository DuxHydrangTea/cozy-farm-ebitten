# Cozy Farm Golang contributor notes

The owner requested this as a **separate Go/Ebitengine port**. Never edit the original Odin checkout, overwrite its EXE, discover or read live progress, or include licensed local sprites or unrelated personal files. Do not add a Git remote without owner instruction.

Use the pure farm/world packages for deterministic logic; keep rendering, input, I/O and game progression independent. Test the actual Windows entry point in an isolated directory. Do not describe scripted input or a screenshot as a physical controller test.

Consult the relevant project-local skill in [.agents/skills/](.agents/skills/UPSTREAM.md) before work and during verification; record the concrete rule used. The selected skill packages are vendored from [awesome-gamedev-agent-skills at the project pin](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/tree/47ad654288b1dfa9056d8109af64e0e337e9e4d9) with license and attribution. Sample scripts/templates are reference tooling only, not gameplay dependencies; do not run scaffolding/publishing scripts against this existing project. No purchased sprites or private files are bundled.

## 2D Environment Design

When creating or modifying tilemaps, terrain, scenes with decorative objects (trees, rocks, grass clusters), or y-sorted props, read `DESIGN_ENV.md` first and follow its rules.

Key constraints:
- Never guess tile coordinates, IDs, or asset names. Verify them from the tileset or project files before use.
- Use the engine's terrain/autotile system for transitions. Do not hand-place edge or corner tiles.
- Object origins must be at the base of the sprite for y-sort to work.
- All y-sorted objects, including the player, must share one parent node with Y Sort Enabled.
- Collision covers only the trunk or base of an object, never the canopy.
- Ask for the tileset cell size, margin, separation, layer order, and y-sort parent before generating placement code.
- Verify the checklist in `DESIGN_ENV.md` before reporting a task as done.