package window

// WebView2 is called through COM: each object is a pointer to a table of
// method addresses, and a method is called by its slot number in that
// table, counting IUnknown's three (QueryInterface, AddRef, Release). The
// numbers and interface IDs below come from Microsoft's WebView2.h for the
// SDK version in loader.go. comslots_test.go checks every one of them
// against testdata/webview2-methods.txt, which scripts/webview2methods
// writes from that header, because a wrong number would crash and no
// compiler can catch it.
//
// They are plain data, so they build (and are tested) on every system.

const (
	slotQueryInterface = 0
	slotRelease        = 2

	// ICoreWebView2Environment
	envCreateController = 3

	// ICoreWebView2Controller (and Controller2, which extends it)
	ctlPutIsVisible                      = 4
	ctlPutBounds                         = 6
	ctlMoveFocus                         = 12
	ctlNotifyParentWindowPositionChanged = 23
	ctlClose                             = 24
	ctlGetCoreWebView2                   = 25
	ctl2PutDefaultBackgroundColor        = 27

	// ICoreWebView2
	wvGetSettings           = 3
	wvNavigate              = 5
	wvAddNavigationStarting = 7
	wvAddProcessFailed      = 25
	wvReload                = 31
	wvAddNewWindowRequested = 44

	// ICoreWebView2Settings (and 4, 6 and 8, each extending the last)
	setPutIsWebMessageEnabled           = 6
	setPutIsStatusBarEnabled            = 10
	setPutAreDevToolsEnabled            = 12
	setPutAreHostObjectsAllowed         = 16
	setPutIsZoomControlEnabled          = 18
	set4PutIsPasswordAutosaveEnabled    = 26
	set4PutIsGeneralAutofillEnabled     = 28
	set6PutIsSwipeNavigationEnabled     = 32
	set8PutIsReputationCheckingRequired = 36

	// Event arguments
	navGetURI        = 3 // ICoreWebView2NavigationStartingEventArgs
	navPutCancel     = 8
	newWinGetURI     = 3 // ICoreWebView2NewWindowRequestedEventArgs
	newWinPutHandled = 6
	failGetKind      = 3 // ICoreWebView2ProcessFailedEventArgs

	// Every completed and event handler Keepsake implements has a single
	// method, Invoke, after IUnknown's three.
	handlerInvoke = 3
)

// Interface IDs, as in the header.
const (
	iidUnknownText              = "00000000-0000-0000-c000-000000000046"
	iidController2Text          = "c979903e-d4ca-4228-92eb-47ee3fa96eab"
	iidSettings4Text            = "cb56846c-4168-4d53-b04f-03b6d6796ff2"
	iidSettings6Text            = "11cb3acd-9bc8-43b8-83bf-f40753714f87"
	iidSettings8Text            = "9e6b0e8f-86ad-4e81-8147-a9b5edb68650"
	iidEnvironmentCompletedText = "4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d"
	iidControllerCompletedText  = "6c4819f3-c9b7-4260-8127-c9f5bde7f68c"
	iidNavigationStartingText   = "9adbe429-f36d-432b-9ddc-f8881fbd76e3"
	iidNewWindowRequestedText   = "d4c185fe-c81c-4989-97af-2d3fa7ab5651"
	iidProcessFailedHandlerText = "79e0aea4-990b-42d9-aa1d-0fcc2e5bc7f1"
)

// guid is a COM interface ID as Windows lays it out in memory.
type guid struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

// parseGUID reads the usual 8-4-4-4-12 form. The constants above are fixed
// and tested, so a malformed one is a programming error.
func parseGUID(s string) guid {
	var g guid
	hex := func(i, n int) uint64 {
		var v uint64
		for _, c := range s[i : i+n] {
			v <<= 4
			switch {
			case c >= '0' && c <= '9':
				v |= uint64(c - '0')
			case c >= 'a' && c <= 'f':
				v |= uint64(c-'a') + 10
			default:
				panic("window: bad interface ID " + s)
			}
		}
		return v
	}
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		panic("window: bad interface ID " + s)
	}
	g.d1 = uint32(hex(0, 8))
	g.d2 = uint16(hex(9, 4))
	g.d3 = uint16(hex(14, 4))
	g.d4[0] = byte(hex(19, 2))
	g.d4[1] = byte(hex(21, 2))
	for i := range 6 {
		g.d4[2+i] = byte(hex(24+2*i, 2))
	}
	return g
}
