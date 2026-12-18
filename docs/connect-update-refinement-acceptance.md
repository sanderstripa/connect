# CONNECT application refinement — acceptance checkpoint (not a release)

Base: 1.5.2, commit c71b1c700a3f99e15243c05a613d164bb10a52f9.

## Findings from source

* The Windows TUN path waited 900 ms even though route setup independently waits for an up adapter with the configured IPv4. That delay has been removed on Windows; the adapter check remains.
* Readiness polling previously retried every 350 ms on Windows, including redundant interface scans. The configured-IP path now polls at 50 ms without redundant scans.
* The component manager previously hashed unrelated binaries and Geo data on every component resolution. The hot path resolves the selected component only; digest verification of that component remains.
* The post-route DNS and pinned HTTPS traffic probes were serial. On Windows they now execute concurrently and both must succeed before the connected state is emitted.
* Route setup/teardown still use PowerShell networking commands. Their true latency must be measured on Windows. The backend now logs elapsed operation, preparation, route and health-check timings.
* On stop the core must actually exit; a stop timeout with a live process can no longer be silently reported as successful.
* Desktop, tray and update catalog notifications use a shared transient error policy: 2.8 seconds nominal, dismiss on captured click without preventing the ordinary action. Persistent polled errors are deduplicated.

## App + Chrome package preparation

The candidate package preparer verifies the SHA-256 digests of the portable executable archive, Chrome archive, and installer from a single GitHub release. It checks the extension version and identity, rejects unsafe archives, and stages files in a separate directory without touching the active installation or update selections. Progress is based on downloaded bytes. This is not a finished updater and is intentionally not wired to the existing application update action.

Remaining work: safe privileged Windows apply/restart/rollback transaction (including registry and optional extension paths), and an authenticated Chrome reload/version acknowledgement handshake. The 1.5.2 extension uses developer-mode Load unpacked and does not have a reload command or version acknowledgement. Updating unpacked files does not establish that the currently loaded worker is running the new code. Do not mark the update as ready on the strength of file replacement alone. Do not kill Chrome, modify authenticated Chrome profile files, suppress network safety checks, or count an elapsed timeout as a successful connection.

## Release gate

Release remains blocked until a real Windows environment demonstrates, with each supported protocol and both routing modes where applicable:

- Button-to-working traffic and button-to-restored network each <= 3 seconds, including the browser handoff where applicable.
- UI notifications for every path disappear <= 3 seconds and do not intercept a functional click.
- Complete unattended download, installation/preparation, restart in the new version without any installer window or extra prompt.
- Actual loaded extension and native host version verified after restart, preserving profiles, settings, proxy security and browser handoff; old-version rollback also verified.
- Existing native and UI regression suites pass.

The existing 1.5.2 release is not altered by this checkpoint.
