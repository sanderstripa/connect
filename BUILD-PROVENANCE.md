# Build provenance

- Visual/application foundation: sanderstripa/sudoku-app, commit fcf7f68b4d31c17ecfe51605ee9b77ad3d4e6c0c.
- Historical (no longer bundled) Sudoku core: SUDOKU-ASCII/sudoku v0.5.2-1, commit b1d1f0e767653d2c70e2ff814a01264c7dedf1f4, with inherited source patches.
- HEV: 2.17.1 Windows x64 distribution, including Wintun and MSYS2 runtime.
- Xray: official v26.3.27 Windows x64 archive. SHA256: d004c39288ce9ada487c6f398c7c545f7d749e44bdfdd59dbc9f865afba4e1ad.
  Executable SHA256: 15c2d007954ac53ba69b80ec91242786b3c0b71d52649165b4ca1d5cc96ef8f1.
  This matches the executable in the user's working VlessXhttpChrome installation.
- Go/Wails/JavaScript dependencies are pinned in go.sum, frontend/package-lock.json.
- Browser extension source is new. The user's existing extension was inspected for native messaging, proxy management, watchdog and WebRTC behavior. Credentials and profiles were not imported or included.
- Icon source: user-provided VPN.ico.

Release assets are unsigned. SHA256 checksums accompany the release.
- Connect VPN 1.6.5 builds Xray v26.11.9 (commit `676eaf66f8f05d4d558ee7a74b4736623d3feeb9`) and TSudoku v2.0.0 (commit `853aaf6ea9e3bf03cf75402841efc94bb65f7e95`) from upstream source with the connection telemetry changes in `scripts/engine-patches`.

- Connect VPN 1.6.9 retains v26.11.9 as its bundled fallback and independently builds Xray v26.12.31 from upstream commit `b1ed35bdafa1625a8764fe8df95009fc66df0841` using `scripts/engine-patches/xray-v26.12.31.patch`. Component packages are published separately only after Windows tests pass.
