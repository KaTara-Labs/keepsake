//go:build darwin && cgo

// The Mac window's own small set of C functions, between window_darwin.go
// and window_darwin.m. Places on the screen are in points with y counted
// down from the top of the main screen, as on Windows.

#ifndef KEEPSAKE_WINDOW_DARWIN_H
#define KEEPSAKE_WINDOW_DARWIN_H

typedef struct {
	int x, y, w, h;
} kwRect;

typedef struct {
	unsigned char r, g, b;
} kwColor;

// A look: its colour before the page has drawn, in the light and the dark
// mode, and whether the window is dark. follow means the computer's mode
// decides, so the window changes with it.
typedef struct {
	int follow, dark;
	kwColor inLight, inDark;
} kwLook;

typedef struct {
	const char *title;     // the window's title
	const char *app;       // the short name, for the menus
	const char *url;       // the page
	const char *userAgent; // added to the web view's name, so the page knows its window
	int minW, minH;
	kwRect frame;
	kwLook look;
	int devTools;
	int offscreen; // for tests: nothing is shown on the screen
	const char *saves; // for tests: where files go then, "" for Cancel
} kwOptions;

void kwPrepare(int offscreen);
int kwScreens(kwRect *out, int max);
void kwRun(const kwOptions *o);
void kwPump(void);
void kwStopPump(void);
void kwFocus(void);
void kwClose(void);
void kwSetLook(kwLook look);
void kwPickFolder(const char *title, const char *start);
void kwMessage(const char *title, const char *text);

#endif
