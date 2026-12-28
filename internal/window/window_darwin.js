// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech
//
// The window of the home version on macOS: an NSWindow with a WKWebView, made
// by /usr/bin/osascript -l JavaScript. The program starts it and writes a line
// at a time to standard input: first what to show, as JSON, then "show",
// "minimize" or "close" (which the test on a Mac says). "open" is written to standard output once the page has loaded,
// and after it every word of the page that is not about the window. It ends
// when its input does, or when the window is closed, and with 3 where the page
// could not be loaded.
//
// The bridge (ObjC, $, registerSubclass, structs as objects, $() for nil) is
// Apple's "JavaScript for Automation Release Notes", OS X 10.10. The classes
// are cited at their use by their page of developer.apple.com/documentation.
ObjC.import('Cocoa'); // appkit
ObjC.import('WebKit'); // webkit
ObjC.import('stdlib'); // exit

// The page's words with its window, as on Windows, and moving it by its bar.
const PAGE = `(() => {
  const hears = [], say = (word) => window.webkit.messageHandlers.patchbreech.postMessage(String(word));
  window.chrome = { webview: { postMessage: say, addEventListener: (kind, f) => hears.push(f), tell: (word) => hears.forEach((f) => f({ data: word })) } };
  const bar = (e) => !e.button && e.target.closest('.moves') && !e.target.closest('.window');
  let from = null;
  addEventListener('mousedown', (e) => { from = bar(e) ? e : null; if (from) e.preventDefault(); });
  addEventListener('mousemove', (e) => {
    if (!from || Math.hypot(e.screenX - from.screenX, e.screenY - from.screenY) < 4) return;
    from = null;
    if (e.buttons & 1) say('move');
  });
  addEventListener('mouseup', () => { from = null; });
  addEventListener('dblclick', (e) => { if (bar(e)) say('maximize'); });
  addEventListener('contextmenu', (e) => e.preventDefault());
})();`;

// The menu bar shows the name of the program that runs, which is osascript. The
// bundle's short name and the process's are what it can take it from
// (bundleresources, CFBundleName; foundation/processinfo/processname). Where
// macOS refuses, the window is the same with osascript's name.
try {
  $.NSProcessInfo.processInfo.processName = $('patchbreech');
  $.NSBundle.mainBundle.infoDictionary.setObjectForKey($('patchbreech'), $('CFBundleName'));
} catch (refused) { /* only a name */ }

const app = $.NSApplication.sharedApplication; // appkit/nsapplication
const input = $.NSFileHandle.fileHandleWithStandardInput; // foundation/filehandle
let told = null, origin = '', win = null, view = null, loaded = false, zoomed = false, rest = '';

function print(word) {
  $.NSFileHandle.fileHandleWithStandardOutput.writeData($(word + '\n').dataUsingEncoding($.NSUTF8StringEncoding));
}

function tell(word) {
  // webkit/wkwebview/evaluatejavascript(_:completionhandler:), the handler may be nil.
  view.evaluateJavaScriptCompletionHandler('window.chrome.webview.tell(' + JSON.stringify(word) + ')', $());
}

function front() {
  // appkit/nswindow/deminiaturize(_:), makekeyandorderfront(_:)
  if (win.isMiniaturized) win.deminiaturize($());
  win.makeKeyAndOrderFront($());
  app.activateIgnoringOtherApps(true);
}

// As large as asked, but not larger than what the screen has free.
function fitting(width, height) {
  const free = $.NSScreen.mainScreen.visibleFrame; // appkit/nsscreen/visibleframe
  return { width: Math.min(width, free.size.width), height: Math.min(height, free.size.height), free: free };
}

// Cocoa counts from the bottom left of the screen, so the corner beside the
// menu bar is at the top.
function place(width, height, corner) {
  const fit = fitting(width, height), free = fit.free;
  const x = corner ? free.origin.x + free.size.width - fit.width - 12 : free.origin.x + (free.size.width - fit.width) / 2;
  const y = corner ? free.origin.y + free.size.height - fit.height - 12 : free.origin.y + (free.size.height - fit.height) / 2;
  win.setFrameDisplayAnimate($.NSMakeRect(x, y, fit.width, fit.height), true, false);
}

function heard(word) {
  if (word === 'hello') {
    $.NSFileHandle.fileHandleWithStandardError.writeData($('patchbreech window: the page said hello\n').dataUsingEncoding($.NSUTF8StringEncoding));
    tell(win.isZoomed ? 'maximized' : 'normal');
  } else if (word === 'minimize') {
    win.miniaturize($());
  } else if (word === 'maximize') {
    win.zoom($());
  } else if (word === 'grow') {
    if (told.grown[0]) place(told.grown[0], told.grown[1], false);
  } else if (word === 'move') {
    // appkit/nswindow/performdrag(with:) takes the event the move began with;
    // only while the button is still held (appkit/nsevent).
    if ($.NSEvent.pressedMouseButtons & 1) win.performWindowDragWithEvent(app.currentEvent);
  } else if (word === 'close') {
    win.close;
  } else {
    if (word === 'full') win.miniaturize($());
    print(word);
  }
}

function makeMenu(delegate) {
  // Without an Edit menu the keys for copy and paste do nothing in the page
  // (appkit/nsmenu/additem(withtitle:action:keyequivalent:)).
  const bar = $.NSMenu.alloc.init;
  const sub = (title, items) => {
    const head = bar.addItemWithTitleActionKeyEquivalent(title, null, '');
    const menu = $.NSMenu.alloc.initWithTitle(title);
    items.forEach(([words, action, key]) => menu.addItemWithTitleActionKeyEquivalent(words, action, key));
    head.submenu = menu;
  };
  sub('patchbreech', [['Quit patchbreech', 'terminate:', 'q']]);
  sub('Edit', [['Cut', 'cut:', 'x'], ['Copy', 'copy:', 'c'], ['Paste', 'paste:', 'v'], ['Select All', 'selectAll:', 'a']]);
  sub('Window', [['Minimize', 'performMiniaturize:', 'm'], ['Close', 'performClose:', 'w']]);
  app.mainMenu = bar;
}

function open(delegate) {
  origin = told.address.split('/').slice(0, 3).join('/');
  app.setActivationPolicy($.NSApplicationActivationPolicyRegular);
  const icon = $.NSData.alloc.initWithBase64EncodedStringOptions(told.icon, 0);
  app.applicationIconImage = $.NSImage.alloc.initWithData(icon); // appkit/nsimage/init(data:)
  makeMenu(delegate);

  // appkit/nswindow: a title bar that draws nothing over the page, which
  // draws its own.
  const style = $.NSWindowStyleMaskTitled | $.NSWindowStyleMaskClosable | $.NSWindowStyleMaskMiniaturizable |
    $.NSWindowStyleMaskResizable | $.NSWindowStyleMaskFullSizeContentView;
  const size = fitting(told.width, told.height);
  win = $.NSWindow.alloc.initWithContentRectStyleMaskBackingDefer($.NSMakeRect(0, 0, size.width, size.height), style, $.NSBackingStoreBuffered, false);
  win.releasedWhenClosed = false;
  win.title = told.title;
  win.titlebarAppearsTransparent = true;
  win.titleVisibility = $.NSWindowTitleHidden;
  [$.NSWindowCloseButton, $.NSWindowMiniaturizeButton, $.NSWindowZoomButton].forEach((b) => { win.standardWindowButton(b).hidden = true; });
  win.delegate = delegate;

  // webkit/wkwebviewconfiguration: nothing of the browser's is kept, since
  // every start brings a code of its own that lets in once.
  const setup = $.WKWebViewConfiguration.alloc.init;
  setup.websiteDataStore = $.WKWebsiteDataStore.nonPersistentDataStore;
  setup.userContentController.addScriptMessageHandlerName(delegate, 'patchbreech');
  // webkit/wkuserscript/init(source:injectiontime:formainframeonly:)
  setup.userContentController.addUserScript($.WKUserScript.alloc.initWithSourceInjectionTimeForMainFrameOnly(PAGE, $.WKUserScriptInjectionTimeAtDocumentStart, true));
  view = $.WKWebView.alloc.initWithFrameConfiguration($.NSMakeRect(0, 0, size.width, size.height), setup);
  view.autoresizingMask = $.NSViewWidthSizable | $.NSViewHeightSizable;
  view.navigationDelegate = delegate;
  win.contentView = view;
  view.loadRequest($.NSURLRequest.requestWithURL($.NSURL.URLWithString(told.address)));
  place(told.width, told.height, told.corner);
  front();
}

function line(delegate, text) {
  if (!told) {
    told = JSON.parse(text);
    open(delegate);
  } else if (text === 'show') {
    front();
  } else if (text === 'minimize') {
    win.miniaturize($());
  } else if (text === 'close') {
    win.close;
  }
}

ObjC.registerSubclass({
  name: 'PatchbreechWindow',
  methods: {
    'read:': {
      types: ['void', ['id']],
      implementation: function () {
        const data = input.availableData; // foundation/filehandle/availabledata
        if (data.length === 0 || data.length === '0') app.terminate($());
        // Read byte for byte and made UTF-8 a line at a time, since a part may
        // end inside a letter.
        rest += $.NSString.alloc.initWithDataEncoding(data, $.NSISOLatin1StringEncoding).js;
        const lines = rest.split('\n');
        rest = lines.pop();
        lines.forEach((l) => line(this, decodeURIComponent(escape(l))));
        input.waitForDataInBackgroundAndNotify;
      },
    },
    // webkit/wkscriptmessagehandler
    'userContentController:didReceiveScriptMessage:': {
      types: ['void', ['id', 'id']],
      implementation: function (controller, message) { heard(String(ObjC.unwrap(message.body))); },
    },
    // webkit/wknavigationdelegate: the window goes nowhere but to its own
    // page. The method that may refuse beforehand answers through a block,
    // which the bridge does not describe, so a load is stopped as it starts.
    'webView:didStartProvisionalNavigation:': {
      types: ['void', ['id', 'id']],
      implementation: function (web) {
        const to = String(web.URL.absoluteString.js);
        if (to !== origin && to.indexOf(origin + '/') !== 0) {
          web.stopLoading;
          web.loadRequest($.NSURLRequest.requestWithURL($.NSURL.URLWithString(origin + '/')));
        }
      },
    },
    'webView:didFinishNavigation:': {
      types: ['void', ['id', 'id']],
      implementation: function () {
        if (!loaded) { loaded = true; print('open'); }
      },
    },
    'webView:didFailProvisionalNavigation:withError:': {
      types: ['void', ['id', 'id', 'id']],
      implementation: function (web, navigation, error) {
        if (loaded) return;
        const why = 'patchbreech window: the page did not load: ' + error.localizedDescription.js + '\n';
        $.NSFileHandle.fileHandleWithStandardError.writeData($(why).dataUsingEncoding($.NSUTF8StringEncoding));
        $.exit(3);
      },
    },
    // appkit/nswindowdelegate
    'windowDidResize:': {
      types: ['void', ['id']],
      implementation: function () {
        if (loaded && Boolean(win.isZoomed) !== zoomed) {
          zoomed = Boolean(win.isZoomed);
          tell(zoomed ? 'maximized' : 'normal');
        }
      },
    },
    'windowWillClose:': {
      types: ['void', ['id']],
      implementation: function () { app.terminate($()); },
    },
  },
});

const delegate = $.PatchbreechWindow.alloc.init;
// foundation/filehandle/waitfordatainbackgroundandnotify()
$.NSNotificationCenter.defaultCenter.addObserverSelectorNameObject(delegate, 'read:', $.NSFileHandleDataAvailableNotification, input);
input.waitForDataInBackgroundAndNotify;
app.run;
