//go:build ignore

// gen_symbols writes the Android host's symbols: Material Symbols
// (Apache 2.0, github.com/google/material-design-icons) as vector
// drawables, for the SF Symbol names ui.Symbol and ui.Icon take, and the
// table from those names to the drawables (Symbols.kt).
//
//	go run platform/android/gen_symbols.go
package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// symbols maps SF Symbol names to Material Symbols names. A name's
// ".fill" variant, when SF Symbols has one, is the Material symbol filled.
// Names with ".forward" or ".backward" mirror right to left (Symbol.kt's
// symbol), so a symbol that means a direction the language decides is one
// of those, drawn as it looks left to right, and "chevron.left" isn't.
var symbols = map[string]string{
	"house":                              "home",
	"magnifyingglass":                    "search",
	"gearshape":                          "settings",
	"person":                             "person",
	"person.circle":                      "account_circle",
	"person.2":                           "group",
	"star":                               "star",
	"heart":                              "favorite",
	"plus":                               "add",
	"minus":                              "remove",
	"xmark":                              "close",
	"checkmark":                          "check",
	"checkmark.circle":                   "check_circle",
	"circle":                             "radio_button_unchecked",
	"xmark.circle":                       "cancel",
	"plus.circle":                        "add_circle",
	"chevron.left":                       "chevron_left",
	"chevron.right":                      "chevron_right",
	"chevron.up":                         "expand_less",
	"chevron.down":                       "expand_more",
	"chevron.forward":                    "chevron_right",
	"chevron.backward":                   "chevron_left",
	"arrow.left":                         "arrow_back",
	"arrow.right":                        "arrow_forward",
	"arrow.up":                           "arrow_upward",
	"arrow.down":                         "arrow_downward",
	"arrow.forward":                      "arrow_forward",
	"arrow.backward":                     "arrow_back",
	"arrow.forward.circle":               "arrow_circle_right",
	"arrow.backward.circle":              "arrow_circle_left",
	"arrow.forward.to.line":              "last_page",
	"arrow.backward.to.line":             "first_page",
	"arrowshape.turn.up.forward":         "forward",
	"arrowshape.turn.up.backward":        "reply",
	"arrow.clockwise":                    "refresh",
	"arrow.uturn.backward":               "undo",
	"arrow.uturn.forward":                "redo",
	"list.bullet":                        "list",
	"line.3.horizontal":                  "menu",
	"line.3.horizontal.decrease":         "filter_list",
	"slider.horizontal.3":                "tune",
	"ellipsis":                           "more_horiz",
	"ellipsis.circle":                    "more_horiz",
	"trash":                              "delete",
	"pencil":                             "edit",
	"square.and.pencil":                  "edit_square",
	"square.and.arrow.up":                "share",
	"square.and.arrow.down":              "download",
	"paperplane":                         "send",
	"bell":                               "notifications",
	"envelope":                           "mail",
	"phone":                              "call",
	"message":                            "chat_bubble",
	"bubble.left":                        "chat_bubble",
	"camera":                             "photo_camera",
	"photo":                              "image",
	"video":                              "videocam",
	"mic":                                "mic",
	"play":                               "play_arrow",
	"play.rectangle":                     "smart_display",
	"scribble":                           "gesture",
	"rectangle.split.3x1":                "view_week",
	"pause":                              "pause",
	"stop":                               "stop",
	"forward":                            "fast_forward",
	"backward":                           "fast_rewind",
	"speaker.wave.2":                     "volume_up",
	"speaker.slash":                      "volume_off",
	"calendar":                           "calendar_today",
	"clock":                              "schedule",
	"location":                           "near_me",
	"mappin":                             "location_on",
	"map":                                "map",
	"cart":                               "shopping_cart",
	"bag":                                "shopping_bag",
	"creditcard":                         "credit_card",
	"bookmark":                           "bookmark",
	"flag":                               "flag",
	"tag":                                "sell",
	"lock":                               "lock",
	"lock.open":                          "lock_open",
	"key":                                "key",
	"eye":                                "visibility",
	"eye.slash":                          "visibility_off",
	"info.circle":                        "info",
	"exclamationmark.triangle":           "warning",
	"exclamationmark.circle":             "error",
	"questionmark.circle":                "help",
	"bolt":                               "bolt",
	"cloud":                              "cloud",
	"sun.max":                            "light_mode",
	"moon":                               "dark_mode",
	"folder":                             "folder",
	"doc":                                "description",
	"doc.on.doc":                         "content_copy",
	"link":                               "link",
	"paperclip":                          "attach_file",
	"globe":                              "language",
	"wifi":                               "wifi",
	"house.circle":                       "home",
	"square.grid.2x2":                    "grid_view",
	"chart.bar":                          "bar_chart",
	"bubble.left.and.bubble.right":       "forum",
	"hand.thumbsup":                      "thumb_up",
	"hand.thumbsdown":                    "thumb_down",
	"gift":                               "redeem",
	"sparkles":                           "auto_awesome",
	"rectangle.portrait.and.arrow.right": "logout",
	"person.badge.plus":                  "person_add",
	"qrcode":                             "qr_code",
	"printer":                            "print",
	"tray":                               "inbox",
	"archivebox":                         "archive",
	"pin":                                "keep",
	"house.and.flag":                     "cottage",
	"waveform":                           "graphic_eq",
	"flame":                              "local_fire_department",
	"lightbulb":                          "lightbulb",
	"face.smiling":                       "mood",
	"book.closed":                        "book",
	"photo.on.rectangle":                 "photo_library",
	"square.and.arrow.up.on.square":      "ios_share",
	"text.justify.left":                  "subject",
	"gobackward.10":                      "replay_10",
	"goforward.10":                       "forward_10",
	"icloud":                             "cloud",
	"icloud.slash":                       "cloud_off",
	"arrow.triangle.2.circlepath":        "sync",
	"lock.shield":                        "shield_lock",
	"hand.raised":                        "back_hand",
	"text.alignleft":                     "notes",
	"faceid":                             "face",
	// Formatting, for composers' toolbars.
	"bold":          "format_bold",
	"italic":        "format_italic",
	"underline":     "format_underlined",
	"strikethrough": "format_strikethrough",
	"chevron.left.forwardslash.chevron.right": "code",
	"text.quote":                "format_quote",
	"list.number":               "format_list_numbered",
	"arrowshape.turn.up.left":   "reply",
	"arrowshape.turn.up.left.2": "reply_all",
	"at":                        "alternate_email",
	"textformat":                "text_format",
	"link.badge.plus":           "add_link",
	// Feeds, people and lists (examples/hackernews, examples/pulls).
	"questionmark.bubble":   "contact_support",
	"briefcase":             "work",
	"bookmark.slash":        "bookmark_remove",
	"newspaper":             "newspaper",
	"safari":                "explore",
	"wifi.exclamationmark":  "signal_wifi_bad",
	"person.fill.checkmark": "how_to_reg",
	"person.fill.xmark":     "person_off",
	"arrow.up.arrow.down":   "swap_vert",
	"number":                "tag",
	// Settings, devices, sync and creative tools (examples/gallery,
	// docs, sdk/document, sdk/car, the tray and services examples).
	"gear":                   "settings",
	"gearshape.2":            "manufacturing",
	"bell.slash":             "notifications_off",
	"clock.arrow.circlepath": "history",
	"curlybraces":            "data_object",
	"icloud.and.arrow.up":    "cloud_upload",
	"iphone":                 "smartphone",
	"moon.zzz":               "bedtime",
	"timer":                  "timer",
	"music.note.list":        "queue_music",
	"paintpalette":           "palette",
	"power":                  "power_settings_new",
	"wand.and.stars":         "auto_fix_high",
	// Workouts (examples/workouts).
	"figure.run":           "directions_run",
	"figure.walk":          "directions_walk",
	"figure.hiking":        "hiking",
	"figure.outdoor.cycle": "directions_bike",
	"figure.pool.swim":     "pool",
	"figure.rower":         "rowing",
	"figure.yoga":          "self_improvement",
	"figure.dance":         "sports_gymnastics",
	// The Windows host's other names, and categories.
	"person.crop.circle":       "account_circle",
	"book":                     "menu_book",
	"arrow.up.right.square":    "open_in_new",
	"headphones":               "headphones",
	"minus.circle":             "do_not_disturb_on",
	"music.note":               "music_note",
	"paintbrush":               "brush",
	"scissors":                 "content_cut",
	"shield":                   "shield",
	"cpu":                      "memory",
	"building.2":               "apartment",
	"building.columns":         "account_balance",
	"app.badge":                "app_badging",
	"gamecontroller":           "sports_esports",
	"arrow.counterclockwise":   "replay",
	"arrowshape.turn.up.right": "forward",
	"battery.100":              "battery_full",
	"doc.on.clipboard":         "content_paste",
	"doc.text":                 "description",
	"ellipsis.bubble":          "sms",
	"film":                     "theaters",
	"keyboard":                 "keyboard",
	"rectangle.grid.2x2":       "grid_view",
	"square.stack":             "stacks",
}

// fills are the SF Symbols with a ".fill" variant here.
var fills = map[string]bool{
	"house": true, "gearshape": true, "person": true, "person.circle": true, "person.2": true,
	"flame": true, "lightbulb": true, "face.smiling": true, "book.closed": true,
	"star": true, "heart": true, "checkmark.circle": true, "xmark.circle": true, "plus.circle": true,
	"trash": true, "pencil": false, "paperplane": true, "bell": true, "envelope": true, "phone": true,
	"message": true, "bubble.left": true, "camera": true, "video": true, "mic": true, "play": true,
	"pause": true, "stop": true, "forward": true, "backward": true, "speaker.wave.2": true,
	"speaker.slash": true, "location": true, "mappin": true, "map": true, "cart": true, "bag": true,
	"creditcard": true, "bookmark": true, "flag": true, "tag": true, "lock": true, "lock.open": true,
	"key": true, "eye": true, "eye.slash": true, "info.circle": true, "exclamationmark.triangle": true,
	"exclamationmark.circle": true, "questionmark.circle": true, "bolt": true, "cloud": true,
	"sun.max": true, "moon": true, "folder": true, "doc": true, "doc.on.doc": true, "globe": false,
	"square.grid.2x2": true, "chart.bar": true, "bubble.left.and.bubble.right": true,
	"hand.thumbsup": true, "hand.thumbsdown": true, "gift": true, "tray": true, "archivebox": true,
	"pin": true, "ellipsis.circle": true, "arrow.forward.circle": true, "arrow.backward.circle": true,
	"arrowshape.turn.up.forward": true, "arrowshape.turn.up.backward": true,
	"clock": true, "questionmark.bubble": true, "briefcase": true, "newspaper": true,
	"bell.slash": true, "gearshape.2": true, "icloud.and.arrow.up": true, "moon.zzz": true,
	"paintpalette": true, "person.crop.circle": true, "book": true, "minus.circle": true,
	"paintbrush": true, "shield": true, "cpu": true, "building.2": true, "building.columns": true,
	"app.badge": true, "gamecontroller": true, "doc.text": true, "ellipsis.bubble": true, "photo": true, "square.and.arrow.up": true,
}

// labels name the symbols for TalkBack where the Material symbol's name
// doesn't (an icon-only button's label when the app gives none); the
// others are their Material name in words.
var labels = map[string]string{
	"magnifyingglass": "Search", "gearshape": "Settings", "xmark": "Close", "plus": "Add",
	"minus": "Remove", "checkmark": "Done", "chevron.left": "Back", "chevron.right": "Forward",
	"chevron.up": "Collapse", "chevron.down": "Expand", "arrow.left": "Back", "arrow.clockwise": "Refresh",
	"chevron.forward": "Forward", "chevron.backward": "Back", "arrow.forward": "Forward", "arrow.backward": "Back",
	"arrow.forward.circle": "Forward", "arrow.backward.circle": "Back", "arrow.forward.to.line": "Last", "arrow.backward.to.line": "First",
	"arrowshape.turn.up.forward": "Forward", "arrowshape.turn.up.backward": "Reply",
	"ellipsis": "More", "ellipsis.circle": "More", "trash": "Delete", "pencil": "Edit",
	"square.and.pencil": "Compose", "square.and.arrow.up": "Share", "square.and.arrow.down": "Download",
	"paperplane": "Send", "bell": "Notifications", "envelope": "Mail", "phone": "Call",
	"message": "Message", "bubble.left": "Message", "camera": "Camera", "photo": "Photo",
	"play": "Play", "pause": "Pause", "heart": "Favorite", "star": "Star", "house": "Home",
	"person": "Profile", "person.circle": "Account", "line.3.horizontal": "Menu",
	"line.3.horizontal.decrease": "Filter", "slider.horizontal.3": "Adjust", "location": "Location",
	"mappin": "Location", "cart": "Cart", "bag": "Bag", "doc.on.doc": "Copy", "link": "Link",
	"paperclip": "Attach", "globe": "Language", "sun.max": "Light mode", "moon": "Dark mode",
	"info.circle": "Info", "questionmark.circle": "Help", "exclamationmark.triangle": "Warning",
	"rectangle.portrait.and.arrow.right": "Sign out", "person.badge.plus": "Add person",
	"bold": "Bold", "italic": "Italic", "underline": "Underline", "strikethrough": "Strikethrough",
	"chevron.left.forwardslash.chevron.right": "Code", "text.quote": "Quote", "list.number": "Numbered list",
	"arrowshape.turn.up.left": "Reply", "arrowshape.turn.up.left.2": "Reply all", "at": "Mention",
	"textformat": "Format", "link.badge.plus": "Add link",
	"questionmark.bubble": "Questions", "briefcase": "Jobs", "bookmark.slash": "Remove bookmark", "newspaper": "News",
	"safari": "Open in browser", "wifi.exclamationmark": "No connection", "person.fill.checkmark": "Approved",
	"person.fill.xmark": "Changes requested", "arrow.up.arrow.down": "Sort", "number": "Number",
	"sparkles": "Sparkles", "gear": "Settings", "gearshape.2": "Settings", "curlybraces": "Code",
	"icloud.and.arrow.up": "Upload", "iphone": "Phone", "moon.zzz": "Sleep", "music.note.list": "Playlist",
	"power": "Power", "wand.and.stars": "Enhance", "figure.run": "Run", "figure.walk": "Walk",
	"figure.hiking": "Hike", "figure.outdoor.cycle": "Cycle", "figure.pool.swim": "Swim",
	"figure.rower": "Row", "figure.yoga": "Yoga", "figure.dance": "Dance",
	"person.crop.circle": "Account", "book": "Book", "arrow.up.right.square": "Open",
	"minus.circle": "Remove", "scissors": "Cut", "cpu": "Processor", "building.2": "Buildings",
	"building.columns": "Institution", "app.badge": "App notifications", "gamecontroller": "Game",
	"arrow.counterclockwise": "Undo", "arrowshape.turn.up.right": "Forward", "battery.100": "Battery",
	"doc.on.clipboard": "Paste", "doc.text": "Document", "ellipsis.bubble": "Message", "film": "Film",
	"rectangle.grid.2x2": "Grid", "square.stack": "Stack",
}

// label is the TalkBack label of an SF Symbol name.
func label(sf, material string) string {
	if l, ok := labels[strings.TrimSuffix(sf, ".fill")]; ok {
		return l
	}
	w := strings.ReplaceAll(material, "_", " ")
	return strings.ToUpper(w[:1]) + w[1:]
}

var (
	pathRe    = regexp.MustCompile(`<path d="([^"]+)"`)
	viewBoxRe = regexp.MustCompile(`viewBox="([^"]+)"`)
)

// box is the viewBox every symbol's path is drawn in: Material's 960 units,
// y from -960 to 0. The drawables, the web host's paths and the Linux
// host's SVGs all assume it.
const box = "0 -960 960 960"

// fetch reads a Material symbol's path data, in box. The repository's
// copy comes first; a few of its files are still the old icons' 24-unit
// drawings without a viewBox (auto_awesome, auto_fix_high), which draw as
// a speck outside the drawable, so a file that isn't in box is read from
// Google Fonts' release of Material Symbols instead.
func fetch(name string, fill bool) (string, error) {
	file := name + "_24px.svg"
	variant := "default"
	if fill {
		file = name + "_fill1_24px.svg"
		variant = "fill1"
	}
	urls := []string{
		"https://raw.githubusercontent.com/google/material-design-icons/master/symbols/web/" + name + "/materialsymbolsoutlined/" + file,
		"https://fonts.gstatic.com/s/i/short-term/release/materialsymbolsoutlined/" + name + "/" + variant + "/24px.svg",
	}
	var errs []string
	for _, url := range urls {
		d, err := fetchSVG(url)
		if err == nil {
			return d, nil
		}
		errs = append(errs, err.Error())
	}
	return "", errors.New(strings.Join(errs, "; "))
}

// fetchSVG reads an SVG's path data, which must be in box.
func fetchSVG(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if m := viewBoxRe.FindSubmatch(b); m == nil || string(m[1]) != box {
		return "", fmt.Errorf("%s: not in Material's 960-unit box", url)
	}
	var paths []string
	for _, m := range pathRe.FindAllStringSubmatch(string(b), -1) {
		paths = append(paths, m[1])
	}
	if len(paths) == 0 {
		return "", fmt.Errorf("%s: no path", url)
	}
	return strings.Join(paths, " "), nil
}

// drawable is a vector drawable of Material's 960-unit viewbox, whose y
// runs from -960 to 0.
func drawable(material string, fill bool, d string) string {
	variant := "outlined"
	if fill {
		variant = "filled"
	}
	return fmt.Sprintf(`<!-- Generated by gen_symbols.go: Material Symbols %q, %s (Apache 2.0). -->
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="24dp" android:height="24dp"
    android:viewportWidth="960" android:viewportHeight="960">
    <group android:translateY="960">
        <path android:fillColor="#FF000000" android:pathData="%s" />
    </group>
</vector>
`, material, variant, d)
}

func main() {
	res := filepath.Join("platform", "android", "asuka", "src", "main", "res", "drawable")
	old, _ := filepath.Glob(filepath.Join(res, "asuka_sym_*.xml"))
	for _, f := range old {
		os.Remove(f)
	}
	type entry struct{ sf, drawable, label string }
	var table []entry
	written := map[string]bool{}
	write := func(material string, fill bool) (string, error) {
		name := "asuka_sym_" + material
		if fill {
			name += "_fill"
		}
		if written[name] {
			return name, nil
		}
		d, err := fetch(material, fill)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(res, name+".xml"), []byte(drawable(material, fill, d)), 0o644); err != nil {
			return "", err
		}
		written[name] = true
		return name, nil
	}
	var failed []string
	for sf, m := range symbols {
		name, err := write(m, false)
		if err != nil {
			failed = append(failed, err.Error())
			continue
		}
		table = append(table, entry{sf, name, label(sf, m)})
		if fills[sf] {
			name, err := write(m, true)
			if err != nil {
				failed = append(failed, err.Error())
				continue
			}
			table = append(table, entry{sf + ".fill", name, label(sf, m)})
		}
	}
	sort.Slice(table, func(i, j int) bool { return table[i].sf < table[j].sf })
	var b strings.Builder
	b.WriteString("// Code generated by gen_symbols.go; DO NOT EDIT.\n\npackage dev.asuka\n\n")
	b.WriteString("/** The symbols the host draws, by SF Symbol name: Material Symbols (Apache 2.0). */\n")
	b.WriteString("internal val symbolDrawables = mapOf(\n")
	for _, e := range table {
		fmt.Fprintf(&b, "    %q to R.drawable.%s,\n", e.sf, e.drawable)
	}
	b.WriteString(")\n\n")
	b.WriteString("/** The symbols' TalkBack labels, by SF Symbol name (English). */\n")
	b.WriteString("internal val symbolLabels = mapOf(\n")
	for _, e := range table {
		fmt.Fprintf(&b, "    %q to %q,\n", e.sf, e.label)
	}
	b.WriteString(")\n")
	kt := filepath.Join("platform", "android", "asuka", "src", "main", "java", "dev", "asuka", "Symbols.kt")
	if err := os.WriteFile(kt, []byte(b.String()), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("%d symbols, %d drawables\n", len(table), len(written))
	for _, f := range failed {
		fmt.Println("failed:", f)
	}
}
