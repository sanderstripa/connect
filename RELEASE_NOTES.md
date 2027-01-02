# Connect VPN 1.6.8

- Xray update checks now query the official upstream release catalog, including v26.12.22 and v26.12.31, rather than returning only the bundled version.
- Distinguish the installed Connect-patched engine from available upstream versions. Unpatched binaries cannot replace the bundled Xray; engine updates require a compatible Connect VPN release to preserve routing and active-connection telemetry.
- The bundled engine, VPN runtime, installer layout and other component update paths are unchanged.
