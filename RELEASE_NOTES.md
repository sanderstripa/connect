# Connect VPN 1.6.9

- Independently installs and rolls back verified Connect-compatible Xray engine packages, starting with Xray v26.12.31. The installed v26.11.9 remains available as a fallback.
- Automatically restarts an active Xray VPN after installation or rollback; failed starts restore the previous engine selection.
- Releases compatible Xray packages independently of the desktop app. A scheduled compatibility pipeline checks stable upstream releases and only publishes builds after Windows runtime, telemetry, TUN and update tests pass.
- Preserves routing, TCP/UDP connection monitoring, profiles, other component updates and the existing installer.
