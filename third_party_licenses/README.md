# Third-party notices

The Windows Go executable links the modules below. License and notice text is copied from the pinned local Go module sources; no engine source or asset PNG is vendored here. Local commercial game art and Windows system fonts are not part of the Git repository.

| Module | Version | Included notice files |
| --- | --- | --- |
| github.com/ebitengine/hideconsole | v1.0.0 | [LICENSE](github.com_ebitengine_hideconsole-LICENSE.txt) |
| github.com/ebitengine/purego | v0.11.3 | [LICENSE](github.com_ebitengine_purego-LICENSE.txt) |
| github.com/go-text/typesetting | v0.3.5 | [LICENSE](github.com_go-text_typesetting-LICENSE.txt) |
| github.com/hajimehoshi/ebiten/v2 | v2.10.7 | [LICENSE](github.com_hajimehoshi_ebiten_v2-LICENSE.txt), [NOTICE.md](github.com_hajimehoshi_ebiten_v2-NOTICE.md.txt) |
| github.com/srwiley/rasterx | v0.0.0-20220730225603-2ab79fcdd4ef | [LICENSE](github.com_srwiley_rasterx-LICENSE.txt) |
| golang.org/x/image | v0.45.0 | [LICENSE](golang.org_x_image-LICENSE.txt) |
| golang.org/x/sync | v0.22.0 | [LICENSE](golang.org_x_sync-LICENSE.txt) |
| golang.org/x/sys | v0.47.0 | [LICENSE](golang.org_x_sys-LICENSE.txt) |
| golang.org/x/text | v0.41.0 | [LICENSE](golang.org_x_text-LICENSE.txt) |

Also included: [Go runtime license](Go-runtime-LICENSE.txt) and [Go font family license](Go-font-license.txt) for the embedded fallback font.

The River desktop and WebAssembly executables also embed the unmodified Noto Sans variable
font (SIL [Open Font License](noto-sans-OFL.txt), version 1.1) for Vietnamese
labels. Desktop River prefers valid Windows Segoe UI when available and uses Noto Sans otherwise. Source:
[google/fonts@ba5b6e5](https://github.com/google/fonts/tree/ba5b6e57f9ba58c967fbe54dafb5eaa12fcc77c9/ofl/notosans),
file NotoSans[wdth,wght].ttf. SHA-256:
bfb7bb691513f12e734dc346c03a03f784912432d7e3fa8e56efcf906fe86b3d.
