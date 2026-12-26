package window

// Keepsake carries Microsoft's own WebView2Loader.dll (webview2/), the
// small signed library from the WebView2 SDK that finds the WebView2
// runtime installed in Windows and starts it. It is copied byte for byte
// from Microsoft's official NuGet package Microsoft.Web.WebView2, and
// before every use Keepsake checks it against the SHA-256 below and loads
// it by its full path from Keepsake's own folder: never from the usual
// search path, and never straight from memory. webview2/README.md says
// where it came from and how it was checked.
const (
	loaderSDKVersion = "1.0.4191.47"
	loaderSHA256     = "c66e4a92fdc7a216118e43b7a5024ea2200e8c43f9310bf20d96a0084f82c5bc"
	loaderFileName   = "WebView2Loader.dll"
)
