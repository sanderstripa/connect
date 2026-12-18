# CONNECT application refinement — acceptance checkpoint (not a release)

Base: 1.5.2, commit c71b1c700a3f99e15243c05a613d164bb10a52f9.

## Findings from source

* The Windows TUN path waited 900 ms even though route setup independently waits for an up adapter with the configured IPv4. That delay has been removed on Windows; the adapter check remains.
* Readiness polling previously retried every 350 ms on Windows, including redundant interface scans. The configured-IP path now polls at 50 ms without redundant scans.
* The component manager previously hashed unrelated binaries and Geo data on every component resolution. The hot path resolves the selected component only; digest verification of that component remains.
* The post-route DNS and pinned HTTPS traffic probes were serial. On Windows they now execute concurrently and both must succeed before the connected state is emitted.
* Route setup/teardown still use PowerShell networking commands. Their true latency must be measured on Windows. The backend now logs elapsed operation, preparation, route and health-check timings.
* DNS shutdown now cancels pending upstream lookups and closes accepted TCP sockets before waiting; an idle DNS client formerly delayed stop by up to 10 seconds. Tests enforce immediate cancellation. Windows route restore no longer overwrites a successfully restored manual IPv4 interface metric with automatic mode.
* On stop the core must actually exit; a stop timeout with a live process can no longer be silently reported as successful.
* Desktop, tray and update catalog notifications use a shared transient error policy: 2.8 seconds nominal, dismiss on captured click without preventing the ordinary action. Persistent polled errors are deduplicated.

## App + Chrome package preparation

The candidate package preparer verifies the SHA-256 digests of the portable executable archive, Chrome archive, and installer from a single GitHub release. It checks the extension version and identity, rejects unsafe archives, and stages files in a separate directory without touching the active installation or update selections. Progress is based on downloaded bytes. This is not a finished updater and is intentionally not wired to the existing application update action.

The next checkpoint adds a narrowly allowlisted file-replacement plan for the installed and user-local extension directories, atomic per-file swaps, snapshot validation, in-process rollback, and a durable recovery journal with explicit commit. Unit tests cover settings preservation, rollback after the application executable is locked, interrupted transaction recovery, changed files, and linked paths. These primitives are not yet wired to privileged process restart or registry changes.

The native host now reports its compiled application version and the version that the running extension worker supplied through native messaging. The browser peer status exposes both, rather than treating an on-disk manifest as proof. A coordinated Chrome update protocol now requests an idle worker's acknowledgement, releases its native port, polls the expected native host version, reloads the extension, and confirms both running versions. A worker with active or fail-closed VPN intent rejects preparation rather than leaking traffic. The desktop-side coordinator rejects stale or missing worker versions. These are isolated protocol tests; the Windows application replacement/restart is not yet wired to them.

The approved update-card states have been implemented as a Vue component and tested separately. The update job state machine only exposes restart after a successful platform preparation callback. Neither is yet connected to the production update action.

The platform restart primitives now create protected administrator-owned staging directories in the OS-resolved ProgramData location, revalidate staged files and package identity in a new process, and preserve the original UI's Windows token when relaunching with a fresh elevated helper. A resumed medium-integrity UI attaches to an existing randomly named authenticated helper pipe, instead of requesting a second UAC prompt. These are building blocks, not a fully connected installer. The actual restart, recovery and browser acknowledgement must be exercised together; custom and user-writable installation directories additionally require safe privilege-scoped file access.

Remaining work: wire the replacement/recovery transaction into a safe privileged Windows restart (including registry and actual restart), and connect the new Chrome reload/version acknowledgement protocol and the UI job to that transaction. Verify actual Chrome on Windows (including closed browser and multiple profiles). The 1.5.2 extension uses developer-mode Load unpacked and does not have a reload command or version acknowledgement. Updating unpacked files does not establish that the currently loaded worker is running the new code. Do not mark the update as ready on the strength of file replacement alone. Do not kill Chrome, modify authenticated Chrome profile files, suppress network safety checks, or count an elapsed timeout as a successful connection.

## Release gate

Release remains blocked until a real Windows environment demonstrates, with each supported protocol and both routing modes where applicable:

- Button-to-working traffic and button-to-restored network each <= 3 seconds, including the browser handoff where applicable.
- UI notifications for every path disappear <= 3 seconds and do not intercept a functional click.
- Complete unattended download, installation/preparation, restart in the new version without any installer window or extra prompt.
- Actual loaded extension and native host version verified after restart, preserving profiles, settings, proxy security and browser handoff; old-version rollback also verified.
- Existing native and UI regression suites pass.

The existing 1.5.2 release is not altered by this checkpoint.

## Latest validation

The second attempt of Windows workflow run 50275094271 passed all steps on the first checkpoint (including native traffic/lifecycle and installer tests); the release step was correctly skipped on the draft PR. The initial attempt failed an upstream Sudoku idle memory threshold (4157 B vs 4096 B); the rerun passed without weakening that check. The second checkpoint Windows workflow 50331429815 passed all steps. The latest checkpoint additionally passes 32/32 frontend tests, 23/23 extension worker tests, Go unit tests including the new DNS stop, transaction recovery, update job and Chrome coordinator tests. Real 1.5.2 release assets were used to replace and recover 32 test-directory files; no system installation was touched. The third checkpoint Windows workflow 50333864856 passed all steps. The new restart and secure-stage primitives compile for Windows and the file-transaction tests pass locally; their Windows workflow must complete separately.

The existing 1.5.2 application cannot retroactively use an updater protocol it does not contain. The first deployment therefore needs the normal distribution path; future automatic updates must demonstrate live extension reload and app restart from a version that implements the protocol, not merely file replacement.

## Production wiring checkpoint

The approved update-card component now invokes PrepareApplicationUpdate, polls real AppUpdateJob progress, and invokes RestartApplicationUpdate only from the ready state. App update API calls no longer launch a graphical installer. The elevated helper stages the three verified release assets, starts an administrator-protected updater process, captures the original UI process token, waits for the old UI and helper to exit, applies the journaled file transaction, updates the matching HKLM uninstall registration and checks the live Chrome version and desktop peer version before committing. The user-local extension file operations run with the captured original user token. Protected installation paths are checked before elevated replacement; unprotected custom/portable paths currently fail closed.

The production Vue panel test now drives download, installation preparation and restart through the Wails API, as well as existing per-component actions: 32/32 frontend tests passed locally. The extension tests remain 23/23, and Go component and transaction tests pass. Workflow 50335558616 (previous secure-stage and restart checkpoint) passed. This does not constitute a real installed-Windows end-to-end update. The new platform orchestration still needs a Windows execution test; in particular Chrome release/rollback races, interrupted updater recovery across launches, safe support for user-writable installation roots and offline historical rollback need verification or further work. The currently published 1.5.2 cannot use the new protocol. A live 3-second TUN acceptance measurement remains outstanding. Do not publish this checkpoint as a finished release.

Windows workflow 50337645037 completed successfully, including the new actual packaged Windows restart test, which replaces a distinguishable executable under Program Files, restarts it, verifies journal commit and preserves a user-data sentinel. It uses the same compiled version and no live Chrome worker, so does not prove a two-version browser transition.

To reduce the repeated Windows route setup/teardown overhead without changing network commands, the elevated helper now starts a resident PowerShell networking worker and preloads NetTCPIP, DnsClient and NetSecurity. It sends a generated route script only after a startup acknowledgement; if the worker has not executed a script and startup fails, the original one-shot implementation remains available. A submitted script is never replayed automatically after an uncertain result. Windows cross-compilation and Go component tests passed. A read-only Windows regression test exercises module loading, worker reuse and propagation of command errors. Button-to-working-traffic and button-to-restored-network measurements on a real TUN remain necessary.

The desktop system-proxy path now verifies actual HTTP/HTTPS traffic via the core before applying system proxy settings and reporting success. It no longer reports success while a failed setup is being retried in the background. Stop preserves the restoration callback if system proxy restoration fails, and the tray reports the connection as healthy only when the core/TUN and route state agree. The focused tray, transient-notification and integrated updater frontend tests passed (4/4).

The actual packaged restart test now also has a two-version live Chromium mode in CI. It builds an old-version fixture from the same protocol-aware source, launches it and the matching unpacked extension in a disposable browser profile, registers its native host in temporary test-only HKCU keys, performs the protected update, and verifies both running versions plus an extension-storage sentinel. The test refuses to overwrite an existing Connect registration. The code cross-compiles; this new test has not yet passed on Windows. The original 1.5.2 release still cannot execute the newly introduced update protocol.

The Windows CI acceptance job now includes a real TUN timing fixture. A local VLESS/XHTTP server forwards via a physical-interface-bound SOCKS bridge on a disposable runner, avoiding a routing loop, while the production DNS and pinned HTTPS readiness checks remain enabled. The test measures actual StartProxy and StopProxy operations for global/PAC routing, checks state and restored physical default route, and fails if either transition exceeds 3 seconds. It does not measure frontend click overhead or all protocols yet. Cross-compilation passed; this test has not yet been executed successfully on Windows.

For custom/portable installs writable by the original unelevated UI user, the updated file-access policy now impersonates that original token for installation files as well as user-local extension files. The elevated helper restarts from the verified administrator-protected stage, not the user-writable executable. The install path is resolved from the actual old UI process identity rather than the staged network helper location. Elevated UI restarts from unprotected directories still fail closed. This path cross-compiles but still needs a real medium-integrity Windows lifecycle test.
