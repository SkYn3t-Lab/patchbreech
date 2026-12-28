// patchbreech - keeps a host's software up to date.
// Copyright (C) 2026 SkYn3t Lab
// SPDX-License-Identifier: LicenseRef-patchbreech
//
// The fox in the menu bar of macOS, and its notifications, by
// /usr/bin/osascript -l JavaScript. The program starts it and says on standard
// input, a line of JSON at a time, what to show; it says on standard output, a
// word on a line, what was done to it. It ends when its input does.
//
// The bridge is Apple's "JavaScript for Automation Release Notes", OS X 10.10;
// the classes are cited by their page of developer.apple.com/documentation.
ObjC.import('Cocoa'); // appkit

const app = $.NSApplication.sharedApplication;
const input = $.NSFileHandle.fileHandleWithStandardInput; // foundation/filehandle
let item = null, menu = null, delegate = null, rest = '';

function print(word) {
  $.NSFileHandle.fileHandleWithStandardOutput.writeData($(word + '\n').dataUsingEncoding($.NSUTF8StringEncoding));
}

function make(words) {
  // appkit/nsmenu/additem(withtitle:action:keyequivalent:)
  menu = $.NSMenu.alloc.init;
  words.forEach((w, i) => {
    if (!w) { menu.addItem($.NSMenuItem.separatorItem); return; }
    const one = menu.addItemWithTitleActionKeyEquivalent(w, 'chosen:', '');
    one.target = delegate;
    one.tag = i;
  });
}

// appkit/nsstatusbar/statusitem(withlength:): the bar does not keep the item,
// so the script does.
function show(picture, tip) {
  if (!item) {
    item = $.NSStatusBar.systemStatusBar.statusItemWithLength($.NSSquareStatusItemLength);
    const button = item.button; // appkit/nsstatusitem/button
    button.target = delegate;
    button.action = 'clicked:';
    // appkit/nscontrol/sendaction(on:)
    button.sendActionOn($.NSEventMaskLeftMouseUp | $.NSEventMaskRightMouseUp);
  }
  // appkit/nsimage/init(data:)
  const image = $.NSImage.alloc.initWithData($.NSData.alloc.initWithBase64EncodedStringOptions(picture, 0));
  image.size = $.NSMakeSize(18, 18);
  item.button.image = image;
  item.button.toolTip = tip;
}

// The Mac Automation Scripting Guide, "Displaying Notifications". macOS lists
// them under the program that ran the script, and a click opens nothing of
// patchbreech's.
function note(title, words) {
  const me = Application.currentApplication();
  me.includeStandardAdditions = true;
  me.displayNotification(words, { withTitle: title });
}

function line(text) {
  const word = JSON.parse(text);
  if (word.menu) make(word.menu);
  if (word.show) show(word.show, word.tip);
  if (word.tell) note(word.tell.title, word.tell.words);
}

ObjC.registerSubclass({
  name: 'PatchbreechIcon',
  methods: {
    'read:': {
      types: ['void', ['id']],
      implementation: function () {
        const data = input.availableData; // foundation/filehandle/availabledata
        if (data.length === 0 || data.length === '0') app.terminate($());
        rest += $.NSString.alloc.initWithDataEncoding(data, $.NSISOLatin1StringEncoding).js;
        const lines = rest.split('\n');
        rest = lines.pop();
        lines.forEach((l) => line(decodeURIComponent(escape(l))));
        input.waitForDataInBackgroundAndNotify;
      },
    },
    // A right click, or a click with Control, opens the menu
    // (appkit/nsmenu/popup(positioning:at:in:)); every other one is said, and
    // the program tells one from two.
    'clicked:': {
      types: ['void', ['id']],
      implementation: function () {
        const event = app.currentEvent; // appkit/nsapplication/currentevent
        if (event.type == $.NSEventTypeRightMouseUp || (event.modifierFlags & $.NSEventModifierFlagControl)) {
          const button = item.button;
          menu.popUpMenuPositioningItemAtLocationInView($(), $.NSMakePoint(0, button.bounds.size.height + 4), button);
        } else {
          print('click');
        }
      },
    },
    'chosen:': {
      types: ['void', ['id']],
      implementation: function (sender) { print('menu ' + sender.tag); },
    },
  },
});

delegate = $.PatchbreechIcon.alloc.init;
// Accessory: nothing in the Dock (appkit/nsapplication/setactivationpolicy(_:)).
app.setActivationPolicy($.NSApplicationActivationPolicyAccessory);
$.NSNotificationCenter.defaultCenter.addObserverSelectorNameObject(delegate, 'read:', $.NSFileHandleDataAvailableNotification, input);
input.waitForDataInBackgroundAndNotify;
app.run;
