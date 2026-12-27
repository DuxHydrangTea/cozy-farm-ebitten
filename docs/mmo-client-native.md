# Native MMO client (M0/M1)
Run the separate native entry point against an explicitly chosen server:
```sh
cozyfarm --mmo --server http://127.0.0.1:8080 --assets /path/to/local/assets
```
Unencrypted HTTP is accepted only for literal loopback addresses (127.0.0.1 or [::1]) during development; remote server URLs require HTTPS. No browser or local offline save is opened by this entry point. Authentication credentials are never written to a file or emitted in errors. Strict response envelopes and account DTOs reject unknown, duplicate and wrong-case fields; token format is checked, and the raw V12 snapshot is capped at 16 MiB. Auth tokens live in process memory; sign-out revokes the bearer session (one refresh attempt if expired). Closing or canceling a local operation clears credentials; if the server did not confirm a logout, the client does not claim it revoked the session.
M1 loads a validated V12 snapshot for the authenticated account and farm, shows the existing default player appearance, and renders a read-only farm view. It does not advance time, write a save, move the authoritative actor, or mutate items or resources. Remaining gameplay commands/room integration are M2/M3. Reconnect hides the old view until the server returns a matching coherent snapshot. The UI does not treat network failures as an invitation to use offline data.

## Native QA
```sh
go test -race ./internal/mmo/client
go test ./internal/desktop -run 'TestMMO'
go build ./cmd/cozyfarm
```
The opt-in native GPU witness uses a disposable localhost mock HTTP server, an isolated fresh V12 fixture and the owner-authorized local asset directory. It captures login, registration with masked password, loading, snapshot, reconnect failure and recovery, and logout; verifies a single registration, server logout, and no durable snapshot mutation in Draw.
Run **only** this test in a separate native process with both sizes (Ebitengine's window can run only once per process):
```powershell
$env:COZY_MMO_GPU='1'
$env:COZY_QA_ASSETS='<authorized local asset folder>'
$env:COZY_QA_PRIVATE_OUTPUT='<private empty QA folder>'
$env:COZY_MMO_WIDTH='1280'
go test ./internal/desktop -run '^TestMMONativeGPU$' -count=1 -v
$env:COZY_MMO_WIDTH='960'
go test ./internal/desktop -run '^TestMMONativeGPU$' -count=1 -v
```
These are real native renderer captures with scripted UI and a mock API; they are not a physical-input playthrough or a live PostgreSQL integration claim. Do not commit the licensed assets, generated screenshots, QA saves, credentials, or test executables.
