# Windows notification-area integration

The native Windows build presents the current **RIGHT NOW** state in the taskbar notification area. This provides continuous at-a-glance feedback while the browser is minimized or covered.

## Availability

The icon is enabled by default only in the native Windows executable:

```powershell
.\constatra-windows-amd64.exe
```

Disable it explicitly with:

```powershell
.\constatra-windows-amd64.exe --no-tray
```

A Linux executable running in WSL cannot create the native icon. WSL can still serve the dashboard and open it in a Windows browser. To use the notification-area integration, run the generated `.exe` through Windows.

## Live states

The icon follows the same RIGHT NOW calculation shown by the dashboard and updates after every measurement snapshot.

| State | Color | Shape |
|---|---|---|
| EXCELLENT | Green | Four ascending signal bars |
| GOOD | Yellow | Three ascending signal bars |
| POOR | Orange | Two ascending signal bars |
| CRITICAL | Red | One signal bar |
| OFFLINE | Dark gray | White X |
| CHECKING | Neutral gray | White ellipsis |

The shape makes the state identifiable without relying only on color. The tooltip includes:

- application name;
- current state;
- p90 latency when connected;
- current probe loss.

Example:

```text
Constatra — EXCELLENT — 58 ms p90 — 0.0% probe loss
```

## Interaction

- Left-click, double-click, Enter, or Space opens the dashboard in the default browser.
- Right-click opens a context menu.
- **Open Dashboard** opens the same local URL printed by the console.
- **Stop Constàtra** requests the normal graceful shutdown path.

The normal dashboard Stop button and `Ctrl-C` remain available.

## Windows visibility behavior

Windows decides whether a newly registered notification icon appears directly beside the clock or inside the overflow panel. Constàtra does not override that user preference. If the icon is in overflow, the user can promote it through normal Windows taskbar settings.

The application listens for the registered `TaskbarCreated` message. If Explorer or the taskbar restarts while Constàtra is running, it adds the current icon again and restores version-4 notification behavior.

## Implementation

The integration is implemented in `internal/tray` without CGO or external packages:

- common Go code creates the colored 32×32 bitmap and tooltip;
- `tray_windows.go` calls the Unicode Win32 APIs from `user32.dll`, `shell32.dll`, and `kernel32.dll`;
- `tray_other.go` supplies the no-op Linux/WSL implementation;
- a hidden top-level window receives notification and taskbar-recreation messages;
- the Windows message loop runs on a locked OS thread;
- status delivery from the measurement loop only stores the newest copied value and posts a message;
- icon handles are replaced only on level changes and destroyed after replacement or shutdown.

The notification icon is added with `NIM_ADD`, switched to `NOTIFYICON_VERSION_4`, updated through `NIM_MODIFY`, and removed through `NIM_DELETE`.

## Manual Windows verification

After any native tray change:

1. cross-compile the Windows AMD64 executable without incrementing `VERSION`;
2. run it on Windows with `--no-browser`;
3. confirm the initial gray CHECKING icon appears;
4. observe at least one transition between quality levels and confirm color/shape changes;
5. hover the icon and verify state, latency, and probe loss;
6. left-click and confirm the dashboard opens;
7. right-click and test **Open Dashboard**;
8. restart Explorer and confirm the icon returns;
9. select **Stop Constàtra** and confirm the server and process exit cleanly;
10. run with `--no-tray` and confirm no icon is registered.

Linux unit tests cover tooltip formatting, unknown-state fallback, and distinct bitmap output for every quality state. A Windows cross-build verifies the build-tagged native API surface. Final interaction behavior still requires a native Windows desktop smoke test.
