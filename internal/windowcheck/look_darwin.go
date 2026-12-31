//go:build darwin && cgo

// Package windowcheck tests Keepsake's own window on a Mac (v1.1.0). It
// opens the real window offscreen, so nothing shows on the screen, with a
// made-up page in it, and looks at both from the inside. Only its test uses
// it: nothing here is in the app.
package windowcheck

/*
#cgo CFLAGS: -fobjc-arc -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdlib.h>
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

extern void windowcheckAnswer(char *answer);

static NSWindow *theWindow(void) {
	for (NSWindow *w in NSApp.windows)
		for (NSView *v in w.contentView.subviews)
			if ([v isKindOfClass:WKWebView.class]) return w;
	return nil;
}

static WKWebView *theView(void) { return theWindow().contentView.subviews.firstObject; }

// ask runs a script in the page; it answers with text.
static void ask(const char *script) {
	NSString *s = [NSString stringWithUTF8String:script];
	dispatch_async(dispatch_get_main_queue(), ^{
		WKWebView *v = theView();
		if (!v) { windowcheckAnswer("no window"); return; }
		[v callAsyncJavaScript:s arguments:nil inFrame:nil inContentWorld:WKContentWorld.pageWorld
		     completionHandler:^(id r, NSError *e) {
			     NSString *t = e ? [@"error: " stringByAppendingString:e.description] : [NSString stringWithFormat:@"%@", r];
			     windowcheckAnswer((char *)t.UTF8String);
		     }];
	});
}

static NSString *menuText(NSMenu *m) {
	NSMutableArray *out = [NSMutableArray new];
	[m update]; // as opening it does
	if ([m.delegate respondsToSelector:@selector(menuNeedsUpdate:)]) [m.delegate menuNeedsUpdate:m];
	for (NSMenuItem *i in m.itemArray) {
		if (i.separatorItem || i.hidden) continue; // hidden: what the user never sees
		NSString *key = i.keyEquivalent.length ? [@"=" stringByAppendingString:i.keyEquivalent] : @"";
		[out addObject:i.submenu ? [NSString stringWithFormat:@"%@[%@]", i.submenu.title, menuText(i.submenu)] : [i.title stringByAppendingString:key]];
	}
	return [out componentsJoinedByString:@"|"];
}

// about describes the window: shown on the screen, buttons, dark, menus.
static void about(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSWindow *w = theWindow();
		NSColor *c = [w.backgroundColor colorUsingColorSpace:NSColorSpace.sRGBColorSpace];
		BOOL buttons = [w standardWindowButton:NSWindowCloseButton] && [w standardWindowButton:NSWindowMiniaturizeButton] && [w standardWindowButton:NSWindowZoomButton];
		NSString *t = [NSString stringWithFormat:@"visible=%d hidden=%d buttons=%d look=%@ colour=%02X%02X%02X min=%dx%d title=%@ stored=%d menus=%@",
			w.visible, theView().hidden, buttons, w.appearance.name ?: @"system",
			(int)lround(c.redComponent * 255), (int)lround(c.greenComponent * 255), (int)lround(c.blueComponent * 255),
			(int)w.minSize.width, (int)w.minSize.height, w.title, theView().configuration.websiteDataStore.persistent, menuText(NSApp.mainMenu)];
		windowcheckAnswer((char *)t.UTF8String);
	});
}

// press does what a menu entry does.
static void press(const char *menu, const char *entry) {
	NSString *m = [NSString stringWithUTF8String:menu], *e = [NSString stringWithUTF8String:entry];
	dispatch_async(dispatch_get_main_queue(), ^{
		for (NSMenuItem *top in NSApp.mainMenu.itemArray) {
			NSInteger i = [top.submenu.title isEqualToString:m] ? [top.submenu indexOfItemWithTitle:e] : -1;
			if (i >= 0) {
				NSMenuItem *item = [top.submenu itemAtIndex:i];
				windowcheckAnswer("pressed");
				[NSApp sendAction:item.action to:item.target ?: NSApp.delegate from:item];
				return;
			}
		}
		windowcheckAnswer("no such entry");
	});
}

// quitEvent sends Keepsake the event the Dock and a shutdown send.
static void quitEvent(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSAppleEventDescriptor *me = [NSAppleEventDescriptor currentProcessDescriptor];
		NSAppleEventDescriptor *q = [NSAppleEventDescriptor appleEventWithEventClass:kCoreEventClass eventID:kAEQuitApplication
			targetDescriptor:me returnID:kAutoGenerateReturnID transactionID:kAnyTransactionID];
		windowcheckAnswer("sent");
		[q sendEventWithOptions:NSAppleEventSendNoReply timeout:5 error:nil];
	});
}

static void moveTo(int x, int y, int w, int h) {
	dispatch_async(dispatch_get_main_queue(), ^{
		CGFloat top = NSMaxY(NSScreen.screens.firstObject.frame);
		[theWindow() setFrame:NSMakeRect(x, top - y - h, w, h) display:NO];
		windowcheckAnswer("moved");
	});
}

// picture draws the page into a PNG file.
static void picture(const char *file) {
	NSString *f = [NSString stringWithUTF8String:file];
	dispatch_async(dispatch_get_main_queue(), ^{
		[theView() takeSnapshotWithConfiguration:nil completionHandler:^(NSImage *im, NSError *e) {
			NSBitmapImageRep *b = im ? [NSBitmapImageRep imageRepWithData:im.TIFFRepresentation] : nil;
			BOOL ok = [[b representationUsingType:NSBitmapImageFileTypePNG properties:@{}] writeToFile:f atomically:YES];
			windowcheckAnswer(ok ? "drawn" : "not drawn");
		}];
	});
}
*/
import "C"

import (
	"time"
	"unsafe"
)

var answers = make(chan string, 1)

//export windowcheckAnswer
func windowcheckAnswer(s *C.char) { answers <- C.GoString(s) }

func wait() string {
	select {
	case a := <-answers:
		return a
	case <-time.After(10 * time.Second):
		return "no answer in 10 seconds"
	}
}

func with(s string, f func(*C.char)) string {
	c := C.CString(s)
	defer C.free(unsafe.Pointer(c))
	f(c)
	return wait()
}

// Ask runs the body of a script in the page and gives what it returns.
func Ask(script string) string { return with(script, func(c *C.char) { C.ask(c) }) }

// About describes the window and its menus.
func About() string { C.about(); return wait() }

// Press does what an entry of a menu does.
func Press(menu, entry string) string {
	return with(menu, func(m *C.char) {
		e := C.CString(entry)
		defer C.free(unsafe.Pointer(e))
		C.press(m, e)
	})
}

// QuitEvent is Quit from the Dock, or the Mac shutting down.
func QuitEvent() string { C.quitEvent(); return wait() }

// MoveTo puts the window somewhere.
func MoveTo(x, y, w, h int) string {
	C.moveTo(C.int(x), C.int(y), C.int(w), C.int(h))
	return wait()
}

// Picture writes what the page looks like to a PNG file.
func Picture(file string) string { return with(file, func(c *C.char) { C.picture(c) }) }
