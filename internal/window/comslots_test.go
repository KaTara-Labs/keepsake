package window

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// readMethods reads testdata/webview2-methods.txt: for each interface its
// ID and the slot number of each method, as Microsoft's header lists them.
func readMethods(t *testing.T) (slots map[string]int, ids map[string]string) {
	t.Helper()
	f, err := os.Open("testdata/webview2-methods.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	slots, ids = map[string]int{}, map[string]string{}
	var cur string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		a, b, _ := strings.Cut(line, " ")
		if n, err := strconv.Atoi(a); err == nil {
			slots[cur+"."+b] = n
			continue
		}
		cur = a
		ids[cur] = b
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return slots, ids
}

// TestSlotsMatchHeader checks every COM method number the window calls
// against Microsoft's header. A wrong number would crash on Windows, and
// this is the only place it can be caught before that.
func TestSlotsMatchHeader(t *testing.T) {
	slots, _ := readMethods(t)
	want := map[string]int{
		"ICoreWebView2Environment.QueryInterface":                           slotQueryInterface,
		"ICoreWebView2Environment.Release":                                  slotRelease,
		"ICoreWebView2Environment.CreateCoreWebView2Controller":             envCreateController,
		"ICoreWebView2Controller.put_IsVisible":                             ctlPutIsVisible,
		"ICoreWebView2Controller.put_Bounds":                                ctlPutBounds,
		"ICoreWebView2Controller.MoveFocus":                                 ctlMoveFocus,
		"ICoreWebView2Controller.NotifyParentWindowPositionChanged":         ctlNotifyParentWindowPositionChanged,
		"ICoreWebView2Controller.Close":                                     ctlClose,
		"ICoreWebView2Controller.get_CoreWebView2":                          ctlGetCoreWebView2,
		"ICoreWebView2Controller2.put_DefaultBackgroundColor":               ctl2PutDefaultBackgroundColor,
		"ICoreWebView2.get_Settings":                                        wvGetSettings,
		"ICoreWebView2.Navigate":                                            wvNavigate,
		"ICoreWebView2.add_NavigationStarting":                              wvAddNavigationStarting,
		"ICoreWebView2.add_ProcessFailed":                                   wvAddProcessFailed,
		"ICoreWebView2.Reload":                                              wvReload,
		"ICoreWebView2.add_NewWindowRequested":                              wvAddNewWindowRequested,
		"ICoreWebView2Settings.put_IsWebMessageEnabled":                     setPutIsWebMessageEnabled,
		"ICoreWebView2Settings.put_IsStatusBarEnabled":                      setPutIsStatusBarEnabled,
		"ICoreWebView2Settings.put_AreDevToolsEnabled":                      setPutAreDevToolsEnabled,
		"ICoreWebView2Settings.put_AreHostObjectsAllowed":                   setPutAreHostObjectsAllowed,
		"ICoreWebView2Settings.put_IsZoomControlEnabled":                    setPutIsZoomControlEnabled,
		"ICoreWebView2Settings4.put_IsPasswordAutosaveEnabled":              set4PutIsPasswordAutosaveEnabled,
		"ICoreWebView2Settings4.put_IsGeneralAutofillEnabled":               set4PutIsGeneralAutofillEnabled,
		"ICoreWebView2Settings6.put_IsSwipeNavigationEnabled":               set6PutIsSwipeNavigationEnabled,
		"ICoreWebView2Settings8.put_IsReputationCheckingRequired":           set8PutIsReputationCheckingRequired,
		"ICoreWebView2NavigationStartingEventArgs.get_Uri":                  navGetURI,
		"ICoreWebView2NavigationStartingEventArgs.put_Cancel":               navPutCancel,
		"ICoreWebView2NewWindowRequestedEventArgs.get_Uri":                  newWinGetURI,
		"ICoreWebView2NewWindowRequestedEventArgs.put_Handled":              newWinPutHandled,
		"ICoreWebView2ProcessFailedEventArgs.get_ProcessFailedKind":         failGetKind,
		"ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler.Invoke": handlerInvoke,
		"ICoreWebView2CreateCoreWebView2ControllerCompletedHandler.Invoke":  handlerInvoke,
		"ICoreWebView2NavigationStartingEventHandler.Invoke":                handlerInvoke,
		"ICoreWebView2NewWindowRequestedEventHandler.Invoke":                handlerInvoke,
		"ICoreWebView2ProcessFailedEventHandler.Invoke":                     handlerInvoke,
	}
	for name, n := range want {
		got, ok := slots[name]
		if !ok {
			t.Errorf("%s is not in the header list", name)
			continue
		}
		if got != n {
			t.Errorf("%s: the window uses slot %d, the header says %d", name, n, got)
		}
	}
	// Each handler must have exactly IUnknown's three methods and Invoke,
	// because the window gives WebView2 a table of four.
	for _, h := range []string{"ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler",
		"ICoreWebView2CreateCoreWebView2ControllerCompletedHandler", "ICoreWebView2NavigationStartingEventHandler",
		"ICoreWebView2NewWindowRequestedEventHandler", "ICoreWebView2ProcessFailedEventHandler"} {
		n := 0
		for k := range slots {
			if strings.HasPrefix(k, h+".") {
				n++
			}
		}
		if n != 4 {
			t.Errorf("%s has %d methods, want 4", h, n)
		}
	}
}

func TestInterfaceIDsMatchHeader(t *testing.T) {
	_, ids := readMethods(t)
	want := map[string]string{
		"ICoreWebView2Controller2":                                   iidController2Text,
		"ICoreWebView2Settings4":                                     iidSettings4Text,
		"ICoreWebView2Settings6":                                     iidSettings6Text,
		"ICoreWebView2Settings8":                                     iidSettings8Text,
		"ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler": iidEnvironmentCompletedText,
		"ICoreWebView2CreateCoreWebView2ControllerCompletedHandler":  iidControllerCompletedText,
		"ICoreWebView2NavigationStartingEventHandler":                iidNavigationStartingText,
		"ICoreWebView2NewWindowRequestedEventHandler":                iidNewWindowRequestedText,
		"ICoreWebView2ProcessFailedEventHandler":                     iidProcessFailedHandlerText,
	}
	for name, id := range want {
		if ids[name] != id {
			t.Errorf("%s: the window uses %s, the header says %s", name, id, ids[name])
		}
	}
}

func TestParseGUID(t *testing.T) {
	g := parseGUID("4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d")
	want := guid{0x4e8a3389, 0xc9d8, 0x4bd2, [8]byte{0xb6, 0xb5, 0x12, 0x4f, 0xee, 0x6c, 0xc1, 0x4d}}
	if g != want {
		t.Fatalf("parseGUID = %+v, want %+v", g, want)
	}
	if u := parseGUID(iidUnknownText); u != (guid{d4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}) {
		t.Fatalf("IUnknown = %+v", u)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a malformed ID should panic")
		}
	}()
	parseGUID("not-a-guid")
}

// TestLoaderMatchesPinnedHash checks the WebView2 loader in the repo is the
// exact file whose SHA-256 the program checks before loading it.
func TestLoaderMatchesPinnedHash(t *testing.T) {
	b, err := os.ReadFile("webview2/" + loaderFileName)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != loaderSHA256 {
		t.Fatalf("webview2/%s has SHA-256 %s, loader.go pins %s", loaderFileName, got, loaderSHA256)
	}
	// It must be the x64 build: PE machine type 0x8664.
	pe := int(b[0x3c]) | int(b[0x3d])<<8
	if m := int(b[pe+4]) | int(b[pe+5])<<8; m != 0x8664 {
		t.Fatalf("machine type 0x%x, want x64 (0x8664)", m)
	}
}
