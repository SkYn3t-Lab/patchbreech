# patchbreech - keeps a host's software up to date.
# Copyright (C) 2026 SkYn3t Lab
# SPDX-License-Identifier: LicenseRef-patchbreech
#
# The fox beside the clock of a Linux desktop, and its notifications: a
# StatusNotifierItem with a menu (KDE, XFCE, and Ubuntu's GNOME take one), and
# the desktop's own notifications, over the session's D-Bus. The program starts
# it and says on standard input, a line of JSON at a time, what to show; it says
# on standard output, a word on a line, what was done to it. It ends when its
# input does, and with 3 where there is no session to show it in.
import base64
import json
import sys

try:
    import gi
    from gi.repository import Gio, GLib
except ImportError:
    sys.exit(3)

ITEM = Gio.DBusNodeInfo.new_for_xml("""<node><interface name="org.kde.StatusNotifierItem">
<property name="Category" type="s" access="read"/><property name="Id" type="s" access="read"/>
<property name="Title" type="s" access="read"/><property name="Status" type="s" access="read"/>
<property name="WindowId" type="i" access="read"/><property name="IconName" type="s" access="read"/>
<property name="IconPixmap" type="a(iiay)" access="read"/><property name="ToolTip" type="(sa(iiay)ss)" access="read"/>
<property name="ItemIsMenu" type="b" access="read"/><property name="Menu" type="o" access="read"/>
<method name="Activate"><arg type="i" direction="in"/><arg type="i" direction="in"/></method>
<method name="SecondaryActivate"><arg type="i" direction="in"/><arg type="i" direction="in"/></method>
<method name="ContextMenu"><arg type="i" direction="in"/><arg type="i" direction="in"/></method>
<method name="Scroll"><arg type="i" direction="in"/><arg type="s" direction="in"/></method>
<signal name="NewIcon"/><signal name="NewToolTip"/><signal name="NewTitle"/><signal name="NewStatus"><arg type="s"/></signal>
</interface></node>""").interfaces[0]
MENU = Gio.DBusNodeInfo.new_for_xml("""<node><interface name="com.canonical.dbusmenu">
<property name="Version" type="u" access="read"/><property name="TextDirection" type="s" access="read"/>
<property name="Status" type="s" access="read"/><property name="IconThemePath" type="as" access="read"/>
<method name="GetLayout"><arg type="i" direction="in"/><arg type="i" direction="in"/><arg type="as" direction="in"/><arg type="u" direction="out"/><arg type="(ia{sv}av)" direction="out"/></method>
<method name="GetGroupProperties"><arg type="ai" direction="in"/><arg type="as" direction="in"/><arg type="a(ia{sv})" direction="out"/></method>
<method name="GetProperty"><arg type="i" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="out"/></method>
<method name="Event"><arg type="i" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="in"/><arg type="u" direction="in"/></method>
<method name="EventGroup"><arg type="a(isvu)" direction="in"/><arg type="ai" direction="out"/></method>
<method name="AboutToShow"><arg type="i" direction="in"/><arg type="b" direction="out"/></method>
<method name="AboutToShowGroup"><arg type="ai" direction="in"/><arg type="ai" direction="out"/><arg type="ai" direction="out"/></method>
<signal name="LayoutUpdated"><arg type="u"/><arg type="i"/></signal>
<signal name="ItemsPropertiesUpdated"><arg type="a(ia{sv})"/><arg type="a(ias)"/></signal>
</interface></node>""").interfaces[0]
NOTES = ("org.freedesktop.Notifications", "/org/freedesktop/Notifications", "org.freedesktop.Notifications")

try:
    bus = Gio.bus_get_sync(Gio.BusType.SESSION)
except GLib.Error:
    sys.exit(3)
loop = GLib.MainLoop()
try:
    gi.require_version("GioUnix", "2.0")  # where a newer GLib keeps it
    from gi.repository import GioUnix
    told = GioUnix.InputStream.new(0, False)
except (ImportError, ValueError):
    told = Gio.UnixInputStream.new(0, False)
# One reader for all of it: Python's own would take part of the next line too.
told = Gio.DataInputStream.new(told)
lines = json.loads(told.read_line_utf8(None)[0])["menu"]
pictures, tip, attention, shown, notes = [], "", False, False, set()


def say(word):
    print(word, flush=True)


# ---- the icon ---------------------------------------------------------------

def item_value(_bus, _from, _path, _interface, name):
    return {
        "Category": lambda: GLib.Variant("s", "SystemServices"),
        "Id": lambda: GLib.Variant("s", "patchbreech"),
        "Title": lambda: GLib.Variant("s", "patchbreech"),
        "Status": lambda: GLib.Variant("s", "Active"),
        "WindowId": lambda: GLib.Variant("i", 0),
        "IconName": lambda: GLib.Variant("s", ""),
        "IconPixmap": lambda: GLib.Variant("a(iiay)", pictures),
        "ToolTip": lambda: GLib.Variant("(sa(iiay)ss)", ("", [], "patchbreech", GLib.markup_escape_text(tip))),
        "ItemIsMenu": lambda: GLib.Variant("b", False),
        "Menu": lambda: GLib.Variant("o", "/Menu"),
    }[name]()


def item_asked(_bus, _from, _path, _interface, method, _words, answer):
    if method == "Activate":
        say("click")
    elif method == "SecondaryActivate":
        say("twice")
    answer.return_value(None)


def changed(*signals):
    for name, words in signals:
        bus.emit_signal(None, "/StatusNotifierItem", "org.kde.StatusNotifierItem", name, words)


def register(*_):
    # Said again whenever the tray itself starts anew.
    bus.call("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher", "org.kde.StatusNotifierWatcher", "RegisterStatusNotifierItem",
             GLib.Variant("(s)", (bus.get_unique_name(),)), None, Gio.DBusCallFlags.NONE, -1, None, None)


# ---- its menu ---------------------------------------------------------------

def line(i):
    if i == 0:
        return {"children-display": GLib.Variant("s", "submenu")}
    words = lines[i - 1]
    if not words:
        return {"type": GLib.Variant("s", "separator"), "visible": GLib.Variant("b", True)}
    return {"label": GLib.Variant("s", words.replace("_", "__")), "enabled": GLib.Variant("b", True), "visible": GLib.Variant("b", True)}


def menu_value(_bus, _from, _path, _interface, name):
    return {"Version": GLib.Variant("u", 3), "TextDirection": GLib.Variant("s", "ltr"), "Status": GLib.Variant("s", "normal"),
            "IconThemePath": GLib.Variant("as", [])}[name]


def menu_asked(_bus, _from, _path, _interface, method, words, answer):
    words = words.unpack()
    every = range(len(lines) + 1)
    if method == "GetLayout":
        parent, deep = words[0], words[1]
        below = [GLib.Variant("(ia{sv}av)", (i, line(i), [])) for i in every if i] if parent == 0 and deep != 0 else []
        answer.return_value(GLib.Variant("(u(ia{sv}av))", (1, (parent, line(parent) if parent in every else {}, below))))
    elif method == "GetGroupProperties":
        answer.return_value(GLib.Variant("(a(ia{sv}))", ([(i, line(i)) for i in (words[0] or every) if i in every],)))
    elif method == "GetProperty":
        value = line(words[0]).get(words[1]) if words[0] in every else None
        if value is None:
            answer.return_dbus_error("org.freedesktop.DBus.Error.InvalidArgs", "there is no such property")
        else:
            answer.return_value(GLib.Variant("(v)", (value,)))
    elif method in ("Event", "EventGroup"):
        for one in [words] if method == "Event" else words[0]:
            if one[1] == "clicked" and 0 < one[0] <= len(lines):
                say("menu %d" % (one[0] - 1))
        answer.return_value(None if method == "Event" else GLib.Variant("(ai)", ([],)))
    elif method == "AboutToShow":
        answer.return_value(GLib.Variant("(b)", (False,)))
    else:
        answer.return_value(GLib.Variant("(aiai)", ([], [])))


# ---- notifications ----------------------------------------------------------

def tell(note):
    width, height, data = note["picture"]
    hints = {"desktop-entry": GLib.Variant("s", "patchbreech"),
             "image-data": GLib.Variant("(iiibiiay)", (width, height, width * 4, True, 8, 4, base64.b64decode(data)))}

    def sent(_bus, result):
        try:
            notes.add(bus.call_finish(result).unpack()[0])
        except GLib.Error:
            pass  # a desktop without notifications

    bus.call(*NOTES, "Notify", GLib.Variant("(susssasa{sv}i)", ("patchbreech", 0, "patchbreech", note["title"], GLib.markup_escape_text(note["words"]),
             ["default", "Open patchbreech"], hints, -1)), None, Gio.DBusCallFlags.NONE, -1, None, sent)


def answered(_bus, _from, _path, _interface, signal, words):
    if words[0] in notes:
        if signal == "ActionInvoked":
            say("twice")
        else:
            notes.discard(words[0])


# ---- what the program says --------------------------------------------------

def heard(stream, result):
    global pictures, tip, shown
    try:
        text, _ = stream.read_line_finish_utf8(result)
    except GLib.Error:
        text = None
    if text is None:
        loop.quit()
        return
    word = json.loads(text)
    if "tell" in word:
        tell(word["tell"])
    if "show" in word:
        pictures = [(w, h, base64.b64decode(data)) for w, h, data in word["show"]]
        tip = word["tip"]
        if not shown:
            shown = True
            Gio.bus_watch_name(Gio.BusType.SESSION, "org.kde.StatusNotifierWatcher", Gio.BusNameWatcherFlags.NONE, register, None)
        changed(("NewIcon", None), ("NewToolTip", None))
    stream.read_line_async(GLib.PRIORITY_DEFAULT, None, heard)


def taken(*_):
    # There is one already in this session.
    say("taken")
    loop.quit()


bus.register_object("/StatusNotifierItem", ITEM, item_asked, item_value, None)
bus.register_object("/Menu", MENU, menu_asked, menu_value, None)
for signal in ("ActionInvoked", "NotificationClosed"):
    bus.signal_subscribe(None, NOTES[2], signal, NOTES[1], None, Gio.DBusSignalFlags.NONE, answered)
Gio.bus_own_name(Gio.BusType.SESSION, "io.github.skyn3t_lab.patchbreech.icon", Gio.BusNameOwnerFlags.DO_NOT_QUEUE, None, None, taken)
told.read_line_async(GLib.PRIORITY_DEFAULT, None, heard)
loop.run()
