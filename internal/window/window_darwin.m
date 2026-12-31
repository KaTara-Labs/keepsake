//go:build darwin && cgo

// Keepsake's window on a Mac: AppKit for the window and menus, WebKit for
// the page. window_darwin.go calls the kw functions; the keepsake
// functions are Go's. All of it runs on the main thread; the few functions
// other threads may call hand their work over to it.

#import <Cocoa/Cocoa.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#import <WebKit/WebKit.h>

#include "_cgo_export.h"
#include "window_darwin.h"

// KeepsakeView is the web view, with the entries left out of its
// right-click menu that would send a piece of a chat to another company or
// app, or open a window Keepsake does not have.
@interface KeepsakeView : WKWebView
@end

@implementation KeepsakeView
- (void)willOpenMenu:(NSMenu *)menu withEvent:(NSEvent *)event {
	[super willOpenMenu:menu withEvent:event];
	if (@available(macOS 15.2, *)) menu.automaticallyInsertsWritingToolsItems = NO;
	static NSSet<NSString *> *leftOut;
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		leftOut = [NSSet setWithArray:@[
			@"WKMenuItemIdentifierSearchWeb", @"WKMenuItemIdentifierTranslate", @"WKMenuItemIdentifierShareMenu",
			@"WKMenuItemIdentifierOpenLinkInNewWindow", @"WKMenuItemIdentifierOpenImageInNewWindow",
			@"WKMenuItemIdentifierOpenFrameInNewWindow", @"WKMenuItemIdentifierOpenMediaInNewWindow",
			@"WKMenuItemIdentifierDownloadImage", @"WKMenuItemIdentifierDownloadLinkedFile",
			@"WKMenuItemIdentifierDownloadMedia"
		]];
	});
	for (NSMenuItem *item in menu.itemArray.copy)
		if (item.identifier && [leftOut containsObject:item.identifier]) [menu removeItem:item];
}
@end

@interface KeepsakeApp : NSObject <NSApplicationDelegate, NSWindowDelegate, NSMenuItemValidation, NSMenuDelegate, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate>
@property(strong) NSWindow *window;
@property(strong) KeepsakeView *view;
@property(copy) NSString *shortName;
@property(copy) NSString *saves;
@property kwLook look;
@property BOOL offscreen, shown, watching;
@property BOOL closed; // the window is gone, or about to be
@property NSRect beforeFullScreen;
@property BOOL inFullScreen;
// The files being saved: where each one goes, and the part-file it is
// written to first.
@property(strong) NSMapTable<WKDownload *, NSArray<NSURL *> *> *saving;
@end

static KeepsakeApp *app;

static CGFloat mainHeight(void) {
	NSScreen *first = NSScreen.screens.firstObject;
	return first ? NSMaxY(first.frame) : 0;
}

static kwRect toRect(NSRect r) {
	return (kwRect){(int)lround(NSMinX(r)), (int)lround(mainHeight() - NSMaxY(r)), (int)lround(NSWidth(r)), (int)lround(NSHeight(r))};
}

static NSRect fromRect(kwRect r) { return NSMakeRect(r.x, mainHeight() - r.y - r.h, r.w, r.h); }

static NSColor *toColor(kwColor c) { return [NSColor colorWithSRGBRed:c.r / 255.0 green:c.g / 255.0 blue:c.b / 255.0 alpha:1]; }

static NSString *text(const char *s) { return (s ? [NSString stringWithUTF8String:s] : nil) ?: @""; }

static void onMain(void (^f)(void)) { dispatch_async(dispatch_get_main_queue(), f); }

// endLoop makes [NSApp run] return: stop only takes effect after an event.
static void endLoop(void) {
	[NSApp stop:nil];
	[NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined
						location:NSZeroPoint
					   modifierFlags:0
					       timestamp:0
					    windowNumber:0
						 context:nil
						 subtype:0
						   data1:0
						   data2:0]
		 atStart:YES];
}

@implementation KeepsakeApp

// ---------- the menus ----------

- (NSMenuItem *)add:(NSString *)title to:(NSMenu *)menu does:(SEL)action key:(NSString *)key {
	return [menu addItemWithTitle:title action:action keyEquivalent:key];
}

- (NSMenu *)menu:(NSString *)title in:(NSMenu *)bar {
	NSMenuItem *item = [bar addItemWithTitle:title action:nil keyEquivalent:@""];
	NSMenu *menu = [[NSMenu alloc] initWithTitle:title];
	item.submenu = menu;
	return menu;
}

- (void)makeMenus {
	NSString *name = self.shortName;
	NSMenu *bar = [NSMenu new];

	NSMenu *m = [self menu:name in:bar];
	[self add:[@"About " stringByAppendingString:name] to:m does:@selector(showAbout:) key:@""];
	[m addItem:NSMenuItem.separatorItem];
	[self add:@"Settings…" to:m does:@selector(showSettings:) key:@","];
	[m addItem:NSMenuItem.separatorItem];
	[self add:[@"Hide " stringByAppendingString:name] to:m does:@selector(hide:) key:@"h"];
	[self add:@"Hide Others" to:m does:@selector(hideOtherApplications:) key:@"h"].keyEquivalentModifierMask =
		NSEventModifierFlagCommand | NSEventModifierFlagOption;
	[self add:@"Show All" to:m does:@selector(unhideAllApplications:) key:@""];
	[m addItem:NSMenuItem.separatorItem];
	[self add:[@"Quit " stringByAppendingString:name] to:m does:@selector(quit:) key:@"q"];

	// These go to whatever has the keyboard: the page, or a box in a
	// system window such as Save.
	m = [self menu:@"Edit" in:bar];
	m.delegate = self;
	[self add:@"Undo" to:m does:@selector(undo:) key:@"z"];
	[self add:@"Redo" to:m does:@selector(redo:) key:@"Z"];
	[m addItem:NSMenuItem.separatorItem];
	[self add:@"Cut" to:m does:@selector(cut:) key:@"x"];
	[self add:@"Copy" to:m does:@selector(copy:) key:@"c"];
	[self add:@"Paste" to:m does:@selector(paste:) key:@"v"];
	[self add:@"Delete" to:m does:@selector(delete:) key:@""];
	[self add:@"Select All" to:m does:@selector(selectAll:) key:@"a"];

	m = [self menu:@"Window" in:bar];
	[self add:@"Close" to:m does:@selector(performClose:) key:@"w"];
	[self add:@"Minimize" to:m does:@selector(performMiniaturize:) key:@"m"];
	[self add:@"Zoom" to:m does:@selector(performZoom:) key:@""];
	[self add:@"Enter Full Screen" to:m does:@selector(toggleFullScreen:) key:@"f"].keyEquivalentModifierMask =
		NSEventModifierFlagCommand | NSEventModifierFlagControl;
	[m addItem:NSMenuItem.separatorItem];
	[self add:@"Bring All to Front" to:m does:@selector(arrangeInFront:) key:@""];
	NSApp.windowsMenu = m;

	m = [self menu:@"Help" in:bar];
	[self add:[name stringByAppendingString:@" Help"] to:m does:@selector(showHelp:) key:@"?"];
	NSApp.helpMenu = m;

	NSApp.mainMenu = bar;
}

// macOS puts its AI writing help, Writing Tools, in every Edit menu by
// itself. Chats are other people's words, so it is taken out again.
- (void)menuNeedsUpdate:(NSMenu *)menu {
	if (@available(macOS 15.2, *)) {
		NSMutableSet<NSString *> *theirs = [NSMutableSet new];
		[self actionsOf:NSMenuItem.writingToolsItems into:theirs];
		for (NSMenuItem *item in menu.itemArray.copy) {
			NSMutableSet<NSString *> *its = [NSMutableSet new];
			[self actionsOf:@[ item ] into:its];
			if ([its intersectsSet:theirs]) [menu removeItem:item];
		}
	}
}

- (void)actionsOf:(NSArray<NSMenuItem *> *)items into:(NSMutableSet<NSString *> *)out {
	for (NSMenuItem *item in items) {
		if (item.submenu) [self actionsOf:item.submenu.itemArray into:out];
		else if (item.action) [out addObject:NSStringFromSelector(item.action)];
	}
}

- (BOOL)validateMenuItem:(NSMenuItem *)item {
	if (item.action == @selector(showSettings:) || item.action == @selector(showHelp:))
		return self.shown && !self.closed && !self.window.attachedSheet;
	return YES;
}

- (void)showAbout:(id)sender { [NSApp orderFrontStandardAboutPanel:nil]; }

// goTo opens one of the page's own places. where is always written here,
// never taken from anywhere.
- (void)goTo:(NSString *)where {
	[self front];
	[self.view evaluateJavaScript:[NSString stringWithFormat:@"location.hash = '%@'; undefined", where] completionHandler:nil];
}

- (void)showSettings:(id)sender { [self goTo:@"#settings"]; }
- (void)showHelp:(id)sender { [self goTo:@"#settings/about"]; }

// ---------- the app ----------

// Quitting is closing the window: Go then stops any running job safely and
// ends the program. The system's own ways to quit (the Dock, logging out,
// shutting down) send an Apple event, which is answered at once; the
// system then waits for Keepsake to end. Answering with "cancel", as
// AppKit would for an app that is not ready, would stop a shutdown.
- (void)quit:(id)sender { [self askToClose]; }

// The event says why when the Mac shuts down, restarts or logs out; that is
// never held up. The Dock's Quit gives no reason.
- (void)quitEvent:(NSAppleEventDescriptor *)event reply:(NSAppleEventDescriptor *)reply {
	if ([event attributeDescriptorForKeyword:kAEQuitReason] || [event paramDescriptorForKeyword:kAEQuitReason]) [self closeNow];
	else [self askToClose];
}

// askToClose closes the window unless Keepsake has something to finish
// first; then it closes it by itself (kwClose).
- (void)askToClose {
	if (self.closed) return;
	[self putSheetAway];
	if (!keepsakeStays()) [self closeNow];
}

// The red button and Cmd+W.
- (BOOL)windowShouldClose:(NSWindow *)sender { return !keepsakeStays(); }

- (void)applicationDidFinishLaunching:(NSNotification *)note {
	[NSAppleEventManager.sharedAppleEventManager setEventHandler:self
							 andSelector:@selector(quitEvent:reply:)
						       forEventClass:kCoreEventClass
							  andEventID:kAEQuitApplication];
	if (!self.offscreen) [NSApp activateIgnoringOtherApps:YES];
}

- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
	[self closeNow];
	return NSTerminateCancel;
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)visible {
	[self front];
	return NO;
}

- (BOOL)applicationSupportsSecureRestorableState:(NSApplication *)sender { return YES; }

- (void)front {
	if (self.closed || self.offscreen) return;
	if (self.window.miniaturized) [self.window deminiaturize:nil];
	[self.window makeKeyAndOrderFront:nil];
	[NSApp activateIgnoringOtherApps:YES];
}

// putSheetAway closes a Save or folder window that is open on the window, as
// if Cancel was pressed there.
- (void)putSheetAway {
	NSWindow *sheet = self.window.attachedSheet;
	if ([sheet isKindOfClass:NSSavePanel.class]) [(NSSavePanel *)sheet cancel:nil];
	else if (sheet) [self.window endSheet:sheet returnCode:NSModalResponseCancel];
}

- (void)closeNow {
	if (self.closed) return;
	[self putSheetAway];
	[self.window close];
}

- (void)windowWillEnterFullScreen:(NSNotification *)note {
	self.beforeFullScreen = self.window.frame;
	self.inFullScreen = YES;
}

- (void)windowDidExitFullScreen:(NSNotification *)note { self.inFullScreen = NO; }

- (void)windowDidFailToEnterFullScreen:(NSWindow *)window { self.inFullScreen = NO; }

- (void)windowWillClose:(NSNotification *)note {
	if (self.closed) return;
	self.closed = YES;
	keepsakeClosed(toRect(self.inFullScreen ? self.beforeFullScreen : self.window.frame));
	if (self.watching) [NSApp removeObserver:self forKeyPath:@"effectiveAppearance"];
	self.watching = NO;
	self.view.navigationDelegate = nil;
	self.view.UIDelegate = nil;
	[self.view stopLoading];
	self.window.delegate = nil;
	endLoop(); // kwRun lets go of the window once nothing uses it
}

// ---------- the look ----------

// applyLook gives the title bar the page's own background colour, and
// shows that colour until the page has drawn, so nothing flashes white.
- (void)applyLook {
	kwLook l = self.look;
	BOOL dark = l.dark;
	if (l.follow) {
		self.window.appearance = nil;
		dark = [[NSApp.effectiveAppearance bestMatchFromAppearancesWithNames:@[ NSAppearanceNameAqua, NSAppearanceNameDarkAqua ]]
			isEqualToString:NSAppearanceNameDarkAqua];
	} else {
		self.window.appearance = [NSAppearance appearanceNamed:dark ? NSAppearanceNameDarkAqua : NSAppearanceNameAqua];
	}
	NSColor *c = toColor(dark ? l.inDark : l.inLight);
	self.window.backgroundColor = c;
	self.view.underPageBackgroundColor = c;
}

- (void)observeValueForKeyPath:(NSString *)path ofObject:(id)object change:(NSDictionary *)change context:(void *)context {
	if (self.look.follow && !self.closed) [self applyLook];
}

// ---------- the page ----------

// Only Keepsake's own page loads here. Any other web link opens in the
// default browser (keepsakeOwn does that), and everything else is dropped.
- (void)webView:(WKWebView *)view
	decidePolicyForNavigationAction:(WKNavigationAction *)action
			decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
	if (!keepsakeOwn((char *)(action.request.URL.absoluteString ?: @"").UTF8String)) {
		decide(WKNavigationActionPolicyCancel);
		return;
	}
	decide(action.shouldPerformDownload ? WKNavigationActionPolicyDownload : WKNavigationActionPolicyAllow);
}

- (void)webView:(WKWebView *)view
	decidePolicyForNavigationResponse:(WKNavigationResponse *)response
			  decisionHandler:(void (^)(WKNavigationResponsePolicy))decide {
	NSString *how = @"";
	if ([response.response isKindOfClass:NSHTTPURLResponse.class])
		how = [(NSHTTPURLResponse *)response.response valueForHTTPHeaderField:@"Content-Disposition"] ?: @"";
	if ([how.lowercaseString hasPrefix:@"attachment"]) decide(WKNavigationResponsePolicyDownload);
	else decide(response.canShowMIMEType ? WKNavigationResponsePolicyAllow : WKNavigationResponsePolicyCancel);
}

- (void)webView:(WKWebView *)view didFinishNavigation:(WKNavigation *)navigation {
	if (self.shown) return;
	self.shown = YES;
	view.hidden = NO;
	[self.window makeFirstResponder:view];
	keepsakeShown();
}

- (void)couldNotShow:(NSError *)error {
	if (self.shown || self.closed) return;
	keepsakeFailed((char *)error.localizedDescription.UTF8String);
	[self closeNow];
}

- (void)webView:(WKWebView *)view didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
	[self couldNotShow:error];
}

- (void)webView:(WKWebView *)view didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
	[self couldNotShow:error];
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)view {
	keepsakePageStopped();
	[view reload];
}

// A link meant for a window of its own goes to the default browser.
- (WKWebView *)webView:(WKWebView *)view
	createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
		   forNavigationAction:(WKNavigationAction *)action
			windowFeatures:(WKWindowFeatures *)features {
	keepsakeOwn((char *)(action.request.URL.absoluteString ?: @"").UTF8String);
	return nil;
}

- (void)webView:(WKWebView *)view
	runJavaScriptAlertPanelWithMessage:(NSString *)message
			  initiatedByFrame:(WKFrameInfo *)frame
			 completionHandler:(void (^)(void))done {
	[self say:message then:done];
}

- (void)say:(NSString *)message then:(void (^)(void))done {
	if (self.closed || self.offscreen) {
		done();
		return;
	}
	NSAlert *box = [NSAlert new];
	box.messageText = self.shortName;
	box.informativeText = message;
	[box beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse r) { done(); }];
}

// The page's own "choose a picture" boxes, which take these three kinds.
- (void)webView:(WKWebView *)view
	runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters
		  initiatedByFrame:(WKFrameInfo *)frame
		 completionHandler:(void (^)(NSArray<NSURL *> *))done {
	if (self.closed || self.offscreen) {
		done(nil);
		return;
	}
	NSOpenPanel *panel = [NSOpenPanel openPanel];
	panel.allowsMultipleSelection = parameters.allowsMultipleSelection;
	panel.allowedContentTypes = @[ UTTypePNG, UTTypeJPEG, UTTypeGIF ];
	[panel beginSheetModalForWindow:self.window
		      completionHandler:^(NSModalResponse r) { done(r == NSModalResponseOK ? panel.URLs : nil); }];
}

// ---------- saving a file ----------

// tellPage says how a save ended: {saved: name}, {cancelled: true} or
// {error: words}. The page waits for it (app.js, saveInWindow). The words
// go along as data, never as part of the script.
- (void)tellPage:(NSDictionary *)result {
	if (self.closed) return;
	[self.view callAsyncJavaScript:@"if (window.keepsakeSaved) window.keepsakeSaved(result);"
			     arguments:@{@"result" : result}
			       inFrame:nil
			inContentWorld:WKContentWorld.pageWorld
		     completionHandler:nil];
}

- (void)webView:(WKWebView *)view navigationAction:(WKNavigationAction *)action didBecomeDownload:(WKDownload *)download {
	download.delegate = self;
}

- (void)webView:(WKWebView *)view navigationResponse:(WKNavigationResponse *)response didBecomeDownload:(WKDownload *)download {
	download.delegate = self;
}

- (void)download:(WKDownload *)download
	decideDestinationUsingResponse:(NSURLResponse *)response
		     suggestedFilename:(NSString *)name
		     completionHandler:(void (^)(NSURL *))decide {
	NSInteger status = [response isKindOfClass:NSHTTPURLResponse.class] ? ((NSHTTPURLResponse *)response).statusCode : 200;
	if (status != 200) {
		decide(nil);
		[self tellPage:@{@"error" : [NSString stringWithFormat:@"Something went wrong (%ld).", (long)status]}];
		return;
	}
	if (self.offscreen && self.saves.length) {
		[self save:download to:[[NSURL fileURLWithPath:self.saves isDirectory:YES] URLByAppendingPathComponent:name] then:decide];
		return;
	}
	if (self.closed || self.offscreen) {
		decide(nil);
		[self tellPage:@{@"cancelled" : @YES}];
		return;
	}
	NSSavePanel *panel = [NSSavePanel savePanel];
	panel.nameFieldStringValue = name;
	panel.canCreateDirectories = YES;
	[panel beginSheetModalForWindow:self.window
		      completionHandler:^(NSModalResponse r) {
			      if (r != NSModalResponseOK || !panel.URL) {
				      decide(nil);
				      [self tellPage:@{@"cancelled" : @YES}];
				      return;
			      }
			      [self save:download to:panel.URL then:decide];
		      }];
}

// save writes the file to a part-file first, in a temporary folder the
// system gives for this place. It only takes its name once it is whole, so
// a save that fails leaves nothing half-written, and leaves a file that was
// going to be replaced as it was.
- (void)save:(WKDownload *)download to:(NSURL *)place then:(void (^)(NSURL *))decide {
	NSError *error = nil;
	NSURL *folder = [NSFileManager.defaultManager URLForDirectory:NSItemReplacementDirectory
							     inDomain:NSUserDomainMask
						    appropriateForURL:place
							       create:YES
								error:&error];
	if (!folder) {
		decide(nil);
		[self tellPage:@{@"error" : error.localizedDescription ?: @"the folder cannot be written to."}];
		return;
	}
	NSURL *part = [folder URLByAppendingPathComponent:place.lastPathComponent];
	[self.saving setObject:@[ place, part, folder ] forKey:download];
	decide(part);
}

- (void)downloadDidFinish:(WKDownload *)download {
	NSArray<NSURL *> *where = [self.saving objectForKey:download];
	[self.saving removeObjectForKey:download];
	if (!where) return;
	NSError *error = nil;
	NSFileManager *files = NSFileManager.defaultManager;
	BOOL ok;
	if ([files fileExistsAtPath:where[0].path])
		ok = [files replaceItemAtURL:where[0]
			       withItemAtURL:where[1]
			      backupItemName:nil
				     options:NSFileManagerItemReplacementUsingNewMetadataOnly
			    resultingItemURL:nil
				       error:&error];
	else ok = [files moveItemAtURL:where[1] toURL:where[0] error:&error];
	[files removeItemAtURL:where[2] error:nil];
	[self tellPage:ok ? @{@"saved" : where[0].lastPathComponent} : @{@"error" : error.localizedDescription ?: @"it could not be written."}];
}

- (void)download:(WKDownload *)download didFailWithError:(NSError *)error resumeData:(NSData *)resumeData {
	NSArray<NSURL *> *where = [self.saving objectForKey:download];
	[self.saving removeObjectForKey:download];
	if (!where) return; // cancelled, or refused above: already told
	[NSFileManager.defaultManager removeItemAtURL:where[2] error:nil];
	[self tellPage:@{@"error" : error.localizedDescription ?: @"it could not be written."}];
}

@end

// ---------- called from Go ----------

void kwPrepare(int offscreen) {
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:offscreen ? NSApplicationActivationPolicyProhibited : NSApplicationActivationPolicyRegular];
}

int kwScreens(kwRect *out, int max) {
	int n = 0;
	for (NSScreen *s in NSScreen.screens) {
		if (n == max) break;
		out[n++] = toRect(s.visibleFrame);
	}
	return n;
}

void kwRun(const kwOptions *o) {
	@autoreleasepool {
		// One for the whole run: the system keeps pointing at it.
		if (!app) app = [KeepsakeApp new];
		app.closed = app.shown = app.inFullScreen = NO;
		app.shortName = text(o->app);
		app.look = o->look;
		app.offscreen = o->offscreen;
		app.saves = text(o->saves);
		app.saving = [NSMapTable strongToStrongObjectsMapTable];
		NSApp.delegate = app;
		[app makeMenus];

		NSWindow *w = [[NSWindow alloc]
			initWithContentRect:NSMakeRect(0, 0, 100, 100)
				  styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
				    backing:NSBackingStoreBuffered
				      defer:YES];
		w.releasedWhenClosed = NO;
		w.restorable = NO;
		w.tabbingMode = NSWindowTabbingModeDisallowed;
		w.collectionBehavior = NSWindowCollectionBehaviorFullScreenPrimary;
		w.title = text(o->title);
		w.titlebarAppearsTransparent = YES;
		w.minSize = NSMakeSize(o->minW, o->minH);
		[w setFrame:fromRect(o->frame) display:NO];
		w.delegate = app;
		app.window = w;

		// Nothing is kept on the disk, nothing is looked up on the
		// internet (WebKit's warning about bad websites would ask Apple
		// or Google), and no part of the page can talk to the program.
		WKWebViewConfiguration *c = [WKWebViewConfiguration new];
		c.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore;
		c.applicationNameForUserAgent = text(o->userAgent);
		c.preferences.fraudulentWebsiteWarningEnabled = NO;
		c.preferences.javaScriptCanOpenWindowsAutomatically = NO;
		c.allowsAirPlayForMediaPlayback = NO;
		// macOS's AI writing help stays away from the chats.
		// (The setting by name: Apple's header leaves it out for apps that
		// also run on macOS 13 and 14.)
		if (@available(macOS 15.0, *)) [c setValue:@(NSWritingToolsBehaviorNone) forKey:@"writingToolsBehavior"];
		KeepsakeView *v = [[KeepsakeView alloc] initWithFrame:w.contentView.bounds configuration:c];
		v.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
		v.navigationDelegate = app;
		v.UIDelegate = app;
		v.allowsLinkPreview = NO; // a preview would load the link's page here
		v.allowsBackForwardNavigationGestures = NO;
		v.allowsMagnification = NO;
		if (@available(macOS 13.3, *)) v.inspectable = o->devTools != 0;
		v.hidden = YES; // until the page has drawn
		[w.contentView addSubview:v];
		app.view = v;
		[app applyLook];
		[NSApp addObserver:app forKeyPath:@"effectiveAppearance" options:0 context:NULL];
		app.watching = YES;

		[v loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:text(o->url)]]];
		if (!app.offscreen) [w makeKeyAndOrderFront:nil];
		[NSApp run];
		app.view = nil;
		app.window = nil;
	}
}

void kwPump(void) {
	@autoreleasepool {
		[NSApp run];
	}
}

void kwStopPump(void) { onMain(^{ endLoop(); }); }

void kwFocus(void) { onMain(^{ [app front]; }); }

void kwClose(void) { onMain(^{ [app closeNow]; }); }

void kwSetLook(kwLook look) {
	onMain(^{
		app.look = look;
		if (!app.closed) [app applyLook];
	});
}

void kwPickFolder(const char *title, const char *start) {
	NSString *words = text(title), *from = text(start);
	onMain(^{
		if (app.closed) {
			keepsakePicked("");
			return;
		}
		NSOpenPanel *panel = [NSOpenPanel openPanel];
		panel.canChooseDirectories = YES;
		panel.canChooseFiles = NO;
		panel.canCreateDirectories = YES;
		panel.message = words;
		panel.prompt = @"Choose";
		if (from.length) panel.directoryURL = [NSURL fileURLWithPath:from isDirectory:YES];
		[app front];
		[panel beginSheetModalForWindow:app.window
			      completionHandler:^(NSModalResponse r) {
				      keepsakePicked((char *)(r == NSModalResponseOK && panel.URL ? panel.URL.path : @"").UTF8String);
			      }];
	});
}

void kwMessage(const char *title, const char *words) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		[NSApp activateIgnoringOtherApps:YES];
		NSAlert *box = [NSAlert new];
		box.messageText = text(title);
		box.informativeText = text(words);
		[box runModal];
		[box.window orderOut:nil];
	}
}
