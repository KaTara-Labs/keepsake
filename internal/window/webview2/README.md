# WebView2Loader.dll

This is Microsoft's own `WebView2Loader.dll` for 64-bit Windows (x64), copied unchanged from Microsoft's official WebView2 SDK package. Keepsake carries it inside the program so the exe stays a single file. It is the only code in Keepsake that does not come from this repository or the Go standard library's family.

| | |
|---|---|
| Package | `Microsoft.Web.WebView2` **1.0.4191.47** from nuget.org (published 2026-08-28) |
| File in the package | `build/native/x64/WebView2Loader.dll` (the same bytes as `runtimes/win-x64/native/WebView2Loader.dll`) |
| Size | 163,680 bytes |
| SHA-256 | `c66e4a92fdc7a216118e43b7a5024ea2200e8c43f9310bf20d96a0084f82c5bc` |
| File version | 1.0.4191.47, Microsoft Corporation |
| Signature | Authenticode, signer "Microsoft Corporation", issued by "Microsoft Code Signing PCA 2024", chained to "Microsoft Root Certificate Authority 2011" |
| Licence | BSD 3-Clause, Microsoft Corporation (`LICENSE.txt` here, also in `THIRD_PARTY_NOTICES.md`) |

## What it does

Keepsake calls two of its functions:

- `GetAvailableCoreWebView2BrowserVersionString` checks whether this PC has the WebView2 runtime.
- `CreateCoreWebView2EnvironmentWithOptions` starts the runtime for Keepsake's window.

The loader finds the runtime that Windows installed and keeps updated (the "Evergreen" runtime that ships with Windows 11), then hands over to it. It makes no network calls of its own and installs nothing.

## How Keepsake uses it

- The SHA-256 above is written into the program (`internal/window/loader.go`). A test fails if this file differs from it.
- When the window opens, Keepsake writes the file into its own folder on this computer (next to `settings.json`, in Local AppData) if it is missing or different. Keepsake then opens it so nothing can change it, checks its SHA-256 again, and loads it by its full path. It never looks along the usual DLL search path and never loads it straight from memory.

## How it was checked (2026-11-23)

1. Downloaded the package from `https://api.nuget.org/v3-flatcontainer/microsoft.web.webview2/1.0.4191.47/microsoft.web.webview2.1.0.4191.47.nupkg`. The version was chosen as a stable release about 12 weeks old, with two newer stable releases after it.
2. Copied `build/native/x64/WebView2Loader.dll` unchanged and recorded its SHA-256.
3. Recomputed the file's Authenticode digest and found it inside Microsoft's signature, then read the signer chain listed above. A full Windows signature check (`Get-AuthenticodeSignature`) is on the Windows test list.
4. Generated `internal/window/testdata/webview2-methods.txt` from the same package's `build/native/include/WebView2.h` with `scripts/webview2methods`.

## Updating it

Only on purpose, one version at a time, following the dependency rule (a stable release at least a few weeks old). Repeat the steps above, update the SHA-256 and version in `loader.go` and this file, regenerate the methods list, and log the change in the maintainers' changelog.
