# DirSync releases

## Preview and CI

On pushes to `main` and pull requests targeting it, **CI** checks the application and builds the Windows x64 installer, Intel and Apple Silicon macOS DMGs, Linux x64 AppImage, DEB, RPM, Arch package, and Arch source bundle. **Required checks** passes only when all four workers and the package gate succeed.

Download `dirsync-verified-<commit>` from the CI run to test the packages. The same preview build can be run manually from **Actions → Packaging**. Preview Windows installers are unsigned and preview macOS packages use ad hoc signing. Linux packages carry checksums.

`release-manifest.json` identifies the exact commit, version and build mode and lists the size and SHA-256 of every package. Check an extracted bundle with `sha256sum -c SHA256SUMS.txt` on Linux or `shasum -a 256 -c SHA256SUMS.txt` on macOS. On Windows use `Get-FileHash -Algorithm SHA256` and compare against the matching line.

## Configure production once

1. In **Settings → Environments**, create `production`. Add the owner as a required reviewer, restrict deployment to `main`, and disable administrator bypass. A sole owner needs self-review enabled so they can explicitly approve the run triggered by their own push. The publishing script checks the workflow review history before writing anything. [GitHub environment configuration](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments)
2. Set the repository Actions secrets below. The release workflow passes these only to the applicable signing steps on a production build of `main`. Use credentials suitable for signing on hosted runners. [Windows SignTool](https://learn.microsoft.com/windows/win32/seccrypto/signtool) · [Apple Developer ID](https://developer.apple.com/developer-id/)

   | Secret                                            | Value                                                                          |
   | ------------------------------------------------- | ------------------------------------------------------------------------------ |
   | `WINDOWS_CERTIFICATE`                             | Base64 of a PFX with one Authenticode signing identity and private key         |
   | `WINDOWS_CERTIFICATE_PASSWORD`                    | PFX password                                                                   |
   | `MACOS_CERTIFICATE`                               | Base64 of a Developer ID Application PKCS#12 export                            |
   | `MACOS_CERTIFICATE_PASSWORD`                      | PKCS#12 password                                                               |
   | `MACOS_SIGN_IDENTITY`                             | Full certificate name beginning `Developer ID Application:`                    |
   | `APPLE_ID`, `APPLE_TEAM_ID`, `APPLE_APP_PASSWORD` | Apple account, developer team, and app-specific password used for notarization |

3. Review the distribution notices in the packages. DirSync stays MIT licensed. Native packages ship the project license and runtime notices. The AppImage also ships the pinned launcher’s notice and source references. Check the bundled libraries’ redistribution and corresponding-source requirements before publishing, especially the AppImage runtime’s LGPL-covered component. [AppImage runtime license and component list](https://github.com/AppImage/type2-runtime/blob/20251108/LICENSE)
4. When ready for production, set the repository Actions variable `DIRSYNC_PRODUCTION_RELEASES` to `true`. Preview builds work without this variable or any certificates.

## Publish

1. Test the preview bundle from the intended code, including installation and file copy between devices. Agree on the release version.
2. Run `npm version --no-git-tag-version <major.minor.patch>`, then commit and push the version bump to `main`. `package.json` is the version source and the lockfile must match. A push with an unchanged version never reaches publication.
3. Check the **Release** run. It rebuilds and tests all packages from that commit. Windows binaries, including the uninstaller, are signed and checked. Both macOS DMGs are signed, notarized, stapled and checked. Review the production run and approve the deployment after its package gate succeeds.
4. The publisher creates the exact version tag and draft, verifies the size and SHA-256 GitHub reports for every upload, then publishes. The draft remains private if any check fails. An existing published version or a version tag pointing to a different commit blocks the run.

If uploading fails, use **Re-run failed jobs** on the same run so it uses the same verified files. It reuses its own draft and skips complete matching assets. If GitHub left an incomplete or mismatched asset, inspect and remove that asset from the draft before retrying. Published assets and unrelated drafts are left alone.

## Protect main

In **Settings → Rules → Rulesets**, target `main` with **Block force pushes** and **Restrict deletions**. If using pull requests or a merge queue, require the GitHub Actions **Required checks** result. Enforcing required checks without a bypass may block direct pushes because the new commit’s checks need to run before merging. The production workflow independently requires the complete package matrix even when the owner uses direct pushes. [GitHub branch rules](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)
