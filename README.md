# DirSync

DirSync is a desktop utility for copying missing files between two computers. The desktop app currently includes persistent appearance settings and a local folder preview.

## Run locally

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

In **Directory Pairs**, choose a local source and destination with the native pickers. Use **Quick** to compare paths and sizes, or **Verified** to check same-size files with SHA-256. Click **Compare folders** to review the results. You can cancel the comparison while it runs.

Filter or search the paginated preview, then select missing files individually, by folder, or all at once. The preview shows the selected file and folder counts and total bytes. Names that differ only by case or Unicode normalization are treated as conflicts for portability. Folder approvals last for the current app session, and each comparison starts with a fresh selection. The preview is read-only.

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
