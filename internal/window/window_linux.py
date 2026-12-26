# patchbreech - keeps a host's software up to date.
# Copyright (C) 2026 SkYn3t Lab
# SPDX-License-Identifier: MIT
#
# The window of the home version on Linux: GTK and WebKitGTK as the desktop
# brings them, by the system's own Python. The program starts it and gives it
# what to show, as JSON on standard input: the address holds a code that lets
# in once, and a command line can be read by everybody. It ends with 3 when
# the desktop has not got what it takes, and the page opens in the browser
# then. What the page says that is not about the window goes to standard
# output, a word on a line, after "open".
import base64
import json
import os
import sys

try:
    import gi

    gi.require_version("Gtk", "3.0")
    for version in ("4.1", "4.0"):
        try:
            gi.require_version("WebKit2", version)
            break
        except ValueError:
            pass
    else:
        sys.exit(3)
    from gi.repository import Gdk, GdkPixbuf, Gio, GLib, Gtk, WebKit2
except (ImportError, ValueError):
    sys.exit(3)
if not Gtk.init_check()[0]:
    sys.exit(3)

told = json.load(sys.stdin)
origin = "/".join(told["address"].split("/")[:3])

# The page's words with its window, as on Windows, and moving it by its bar.
PAGE = """(() => {
  const hears = [], say = (word) => window.webkit.messageHandlers.patchbreech.postMessage(String(word));
  window.chrome = { webview: { postMessage: say, addEventListener: (kind, f) => hears.push(f), tell: (word) => hears.forEach((f) => f({ data: word })) } };
  addEventListener('mousedown', (e) => {
    if (e.button || !e.target.closest('.moves') || e.target.closest('.window')) return;
    e.preventDefault();
    say(e.detail === 2 ? 'maximize' : 'move');
  });
})();"""


class Window(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title=told["title"])
        self.set_default_size(told["width"], told["height"])
        # The page draws the title bar. An empty one of GTK's own keeps the
        # edges that size the window, and its shadow.
        bar = Gtk.Box()
        bar.show()
        self.set_titlebar(bar)
        if told.get("icon"):
            data = GLib.Bytes.new(base64.b64decode(told["icon"]))
            try:
                self.set_icon(GdkPixbuf.Pixbuf.new_from_stream(Gio.MemoryInputStream.new_from_bytes(data)))
            except GLib.Error:
                pass
        kept = WebKit2.WebsiteDataManager(base_data_directory=told["folder"], base_cache_directory=os.path.join(told["folder"], "cache"))
        context = WebKit2.WebContext.new_with_website_data_manager(kept)
        context.get_cookie_manager().set_persistent_storage(os.path.join(told["folder"], "cookies.sqlite"), WebKit2.CookiePersistentStorage.SQLITE)
        words = WebKit2.UserContentManager()
        words.connect("script-message-received::patchbreech", self.heard)
        words.register_script_message_handler("patchbreech")
        words.add_script(WebKit2.UserScript.new(PAGE, WebKit2.UserContentInjectedFrames.TOP_FRAME, WebKit2.UserScriptInjectionTime.START, None, None))
        self.view = WebKit2.WebView(web_context=context, user_content_manager=words)
        ground = Gdk.RGBA()
        ground.parse("#15171a")
        self.view.set_background_color(ground)
        self.view.connect("decide-policy", self.allowed)
        self.view.connect("context-menu", lambda *_: True)
        self.connect("window-state-event", self.sized)
        self.add(self.view)
        self.view.load_uri(told["address"])
        self.show_all()
        if told["corner"]:
            self.beside_the_clock()

    def beside_the_clock(self):
        # Wayland places a window itself, and this asks for nothing there.
        area = self.get_display().get_monitor_at_window(self.get_window()).get_workarea()
        self.move(area.x + area.width - told["width"] - 12, area.y + area.height - told["height"] - 12)

    def allowed(self, view, decision, kind):
        """The window goes nowhere but to its own page."""
        if kind == WebKit2.PolicyDecisionType.RESPONSE:
            return False
        to = decision.get_navigation_action().get_request().get_uri()
        if kind == WebKit2.PolicyDecisionType.NAVIGATION_ACTION and (to == origin or to.startswith(origin + "/")):
            return False
        decision.ignore()
        return True

    def tell(self, word):
        self.view.evaluate_javascript("window.chrome.webview.tell(%s)" % json.dumps(word), -1, None, None, None, None)

    def sized(self, _, event):
        if event.changed_mask & Gdk.WindowState.MAXIMIZED:
            self.tell("maximized" if self.is_maximized() else "normal")

    def heard(self, _, result):
        word = result.get_js_value().to_string()
        if word == "hello":
            self.tell("maximized" if self.is_maximized() else "normal")
        elif word == "minimize":
            self.iconify()
        elif word == "maximize":
            self.unmaximize() if self.is_maximized() else self.maximize()
        elif word == "grow":
            if told["grown"][0]:
                self.resize(*told["grown"])
        elif word == "move":
            pointer = self.get_display().get_default_seat().get_pointer()
            _, x, y = pointer.get_position()
            self.begin_move_drag(1, x, y, Gtk.get_current_event_time())
        elif word == "close":
            self.close()
        else:
            if word == "full":
                self.iconify()
            print(word, flush=True)


def open_or_show(app):
    # A second start of the same window brings up the first one.
    if app.get_active_window():
        app.get_active_window().present()
        return
    Window(app)
    print("open", flush=True)


GLib.set_prgname("patchbreech")
app = Gtk.Application(application_id="io.github.skyn3t_lab.patchbreech." + told["name"])
app.connect("activate", open_or_show)
app.run(None)
if app.get_is_remote():
    print("open", flush=True)
