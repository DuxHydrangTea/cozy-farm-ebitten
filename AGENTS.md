# Cozy Farm Golang contributor notes

The owner requested this as a **separate Go/Ebitengine port**. Never edit the original Odin checkout, overwrite its EXE, discover or read live progress, or include licensed local sprites or unrelated personal files. Do not add a Git remote without owner instruction.

Use the pure farm/world packages for deterministic logic; keep rendering, input, I/O and game progression independent. Test the actual Windows entry point in an isolated directory. Do not describe scripted input or a screenshot as a physical controller test.

Consult the relevant engine-neutral and Ebitengine references from [awesome-gamedev-agent-skills at the project pin](https://github.com/gamedev-skills/awesome-gamedev-agent-skills/tree/47ad654288b1dfa9056d8109af64e0e337e9e4d9). Read the relevant skill after each coding task and record what was checked. No upstream code or assets are bundled.