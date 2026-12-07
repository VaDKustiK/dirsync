# DirSync

DirSync is a desktop utility for copying missing files between two computers. It supports secure device connections, folder comparison, Manual Sync, and Automatic Sync for approved directory pairs.

## Run locally

To try an installable build first, follow the [candidate testing guide](packaging/TESTING.md).

Install Go 1.27.4 or newer and Node.js 24 or newer with npm. See the [Wails platform prerequisites](https://wails.io/quick-start/installation/) for your OS.

- Windows needs the WebView2 Runtime.
- macOS needs the Xcode command-line tools.
- Linux needs a C compiler, pkg-config, GTK 4 and WebKitGTK 6.0 development libraries. On Debian 13 and Ubuntu 24.04, install `build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev`. The Wails guide lists the equivalent packages for Fedora and Arch.

From the project root, run:

```sh
npm ci
npm run build
go run -tags production .
```

Open **Settings**, choose **Light**, close the window and launch again to check that the theme is retained. **System** follows the OS appearance. For frontend work alone, run `npm run dev` and open `http://127.0.0.1:1420`. The standalone browser preview and the desktop app have separate webview storage.

In **Overview**, open **Local comparison** or **Compare local folders**. Choose a local source and destination with the native pickers. Use **Quick** to compare paths and sizes, or **Verified** to check same-size files with SHA-256. Click **Compare folders** to review the results. You can cancel the comparison while it runs.

Filter or search the paginated preview, then select missing files individually, by folder, or all at once. The preview shows the selected file and folder counts and total bytes. Names that differ only by case or Unicode normalization are treated as conflicts for portability. Folder approvals last for the current app session, and each comparison starts with a fresh selection. The preview is read-only.

## Connect two devices

Open **Devices** and click **Go online** on both computers. Choose a nearby device or enter the address displayed on the other computer, including its port. For a new device, compare the pairing code on both screens and approve on each one. Use **Disconnect** to close the session or **Forget** to remove a saved identity. To share a folder with a connected device, create a directory pair and approve the folder on the device that owns it.

For a local test with two independent identities, build the frontend and run these commands in separate terminals.

```sh
go run -tags production . -profile .build-tools/device-a -name "Device A" -listen 127.0.0.1:0
go run -tags production . -profile .build-tools/device-b -name "Device B" -listen 127.0.0.1:0
```

Go online in both windows. Use **Nearby devices** if the loopback adapter supports multicast, or enter the displayed address manually. For a separate test across computers, run the app normally on both machines and connect them to the same LAN. Manual connections remain available when the network blocks multicast.

## Compare folders across devices

1. Connect the devices, open **Directory Pairs**, name a pair and choose its local folder.
2. Click **Request remote folder**. On the second device, review the request and choose the folder to approve.
3. On the first device, click **Check approval**, then **Compare paired folders**. Quick compares metadata. Verified also computes SHA-256 digests on each device.
4. Use **Reverse direction** to swap source and destination, then compare again. Each comparison is a read-only preview.

The remote device can revoke a folder under **Folders you approved**. Removing a saved pair affects the local configuration. The remote owner manages their folder approval independently. A saved approval is scoped to one paired identity and folder. A folder that was replaced must be approved again. Each comparison supports up to 50,000 entries per folder and a 16 MiB remote metadata response.

## Copy selected files with Manual Sync

1. Compare a saved directory pair, then select the missing files or folders you want to copy.
2. Review the direction and selected size, then click **Sync**. On the other device, open **Review sync request** to review and approve the selection.
3. Follow progress in **Transfers**. Use **Cancel sync** on either device to stop the run. To retry, compare again and select the entries still missing.

DirSync streams one file at a time, verifies its SHA-256 checksum, and publishes it only if the destination name is still free. It preserves file modification times where the filesystem supports it. Completed files stay in place after cancellation. A filesystem must support hard links within the destination folder for atomic publication.

After an interruption, DirSync checks its staging records on startup. It removes a recorded partial file only when the approved folder and staging file identities still match. If a destination is unavailable, recovery can retry on a later startup. DirSync skips its staging entries during scans. When using two instances on one computer, choose separate folders that do not contain each other.

## Enable Automatic Sync

1. Compare a saved pair and review the direction and missing entries. Click **Enable Automatic Sync**. The other device reviews and approves the request in **Transfers**.
2. DirSync copies eligible entries and checks for new ones once a minute while both apps are open and connected. It also checks after the devices reconnect. The same integrity and no-overwrite rules apply to both modes.
3. In **Directory Pairs**, pause or resume scheduled checks, or choose **Switch to Manual Sync**. The folder owner can use **Revoke Automatic Sync** under **Folders you approved**. Changing the folders or direction requires fresh approval.

Cancelling a run from the initiating device pauses its schedule. Cancelling from the folder owner’s device revokes the saved Automatic Sync approval. Manual folder comparisons remain available after revoking only Automatic Sync.

## Settings and transfer history

Settings includes an optional confirmation before Manual Sync and a diagnostic summary that omits device names, filenames and folder paths. The Transfers page keeps the latest 20 local results. You can clear those summaries in Settings. DirSync asks before closing a window with an active transfer.

## Install, upgrade and remove DirSync

Close DirSync before replacing or removing its application files. Upgrades and uninstallation preserve the DirSync profile. In **Settings → Installation**, use **Remove local app data** before uninstalling if you want to clear preferences, device trust, directory pairs and transfer history. This leaves synchronized folders alone. The webview manages its own cache.

| Platform | Install or upgrade | Remove |
| --- | --- | --- |
| Windows x64 | Run the NSIS setup. It uses one per-user install at `%LOCALAPPDATA%\Programs\DirSync`. Install the [WebView2 Evergreen Runtime](https://developer.microsoft.com/microsoft-edge/webview2/#download) if setup reports it missing. | Use **Settings → Apps → Installed apps**. |
| macOS 15+, Intel or Apple Silicon | Open the DMG for your processor and drag DirSync to **Applications**. Replace the earlier `DirSync.app` during upgrades. | Move `DirSync.app` to Trash. |
| Debian 13, Ubuntu 24.04+ and compatible distributions | Run `sudo apt install ./dirsync_VERSION_amd64.deb`. Use the same command with the newer package to upgrade. | `sudo apt remove dirsync` |
| Fedora and compatible distributions | Run `sudo dnf install ./dirsync-VERSION-1.x86_64.rpm`. Use `dnf upgrade` with the newer package. | `sudo dnf remove dirsync` |
| Arch and compatible distributions | Run `sudo pacman -U ./dirsync-VERSION-1-x86_64.pkg.tar.zst`. | `sudo pacman -R dirsync` |
| Linux x64 AppImage | Make it executable and run it. It uses host GTK 4, WebKitGTK 6.0 and glibc 2.39 or newer. If mounting with FUSE is unavailable, use `--appimage-extract-and-run`. Replace the AppImage to upgrade. | Remove the AppImage and any shortcuts you created for it. |

**CI** builds and validates preview artifacts for all target platforms. Download the verified bundle from the run’s **Artifacts** section. These preview builds use no Windows publisher signature or Apple notarization. The manual Packaging workflow produces the same previews. See the [release guide](packaging/RELEASING.md) for production signing, checksums and approval.

### Build packages locally

Start with `npm ci` and `npm run build`. Build the executable on the target architecture, then run the packager for that OS. All packagers read the version from `package.json` and write output under `dist/`.

- **Windows** — `go build -mod=readonly -tags production -ldflags="-H windowsgui" -o bin/dirsync.exe .`, then `./packaging/windows/package.ps1` with NSIS installed. Use `-MakeNSIS` for a portable compiler.
- **macOS** — set `MACOSX_DEPLOYMENT_TARGET=15.0`, run `go build -mod=readonly -tags production -o bin/dirsync .`, then `bash packaging/macos/package.sh`.
- **Linux** — build `bin/dirsync` on Ubuntu 24.04 x64 using the native dependencies above. Run `bash packaging/linux/tools.sh <existing-tools-directory>`, add that directory to `PATH`, and set `APPIMAGE_RUNTIME` to its `runtime-x86_64` file before running `bash packaging/linux/package.sh`. The Arch source bundle is built from the committed tree with `bash packaging/arch/source.sh`. Extract it and run `makepkg` as a regular user on Arch with the build dependencies installed.

## Verify or build

```sh
npm run check
npm test
npm run build
go vet -mod=readonly -tags production ./...
go test -mod=readonly -tags production ./...
go build -mod=readonly -tags production -o bin/ .
```

On Windows, add `-ldflags="-H windowsgui"` after the build tags for a windowed executable without a console. `main.go` starts the Wails desktop app and embeds the compiled React UI from `ui/dist/`. CI targets Windows, Linux and both Intel and Apple Silicon macOS. Native packaging and runtime compatibility will be verified before release.

## License

DirSync source and documentation are [MIT licensed](LICENSE). Third-party components retain their upstream licenses.
