package ops

//go:generate go run ./internal/gen

// The schema: every kind of native view, its props, the events hosts
// send, the commands the core sends and the enums they use. go generate
// writes the Go constants (schema_gen.go) and the Swift decoder
// (platform/ios/Sources/AsukaOps/Ops.swift) from it.
//
// Adding a component: add its kind and props here, run go generate, add
// the component in ui, and its view in every host.

// Type is the wire type of a prop's value.
type Type uint8

const (
	TBool Type = iota + 1
	TInt
	TFloat
	TString
	TColor
	TEdges
	TEnum
	TBytes
)

// Payload is what an event carries.
type Payload uint8

const (
	PNone Payload = iota
	PBool
	PInt
	PFloat
	PString
	PPoint
	PEnvironment
	PGesture // a pan or pinch: state, location, translation, velocity, scale
	PBytes
)

type PropDef struct {
	Name string
	Type Type
	Enum string // for TEnum
	Doc  string
}

type KindDef struct {
	Name  string
	Props []PropDef
	Doc   string
}

type EventDef struct {
	Name    string
	Payload Payload
	Doc     string
}

type CommandDef struct {
	Name string
	Doc  string
}

type EnumDef struct {
	Name   string
	Values []string // the first is the default (0)
}

type SchemaDef struct {
	// Common props apply to every kind; IDs 1..63.
	Common []PropDef
	// Kind props have IDs from 64, per kind. Kind IDs start at 1.
	Kinds    []KindDef
	Events   []EventDef // IDs from 1
	Commands []CommandDef
	Enums    []EnumDef
}

// FirstKindProp is the ID of each kind's first own prop.
const FirstKindProp = 64

var Schema = SchemaDef{
	Common: []PropDef{
		{Name: "Background", Type: TColor},
		{Name: "CornerRadius", Type: TFloat},
		{Name: "BorderWidth", Type: TFloat},
		{Name: "BorderColor", Type: TColor},
		{Name: "Opacity", Type: TFloat},
		{Name: "Hidden", Type: TBool},
		{Name: "Clip", Type: TBool},
		{Name: "A11yLabel", Type: TString},
		{Name: "A11yHint", Type: TString},
		{Name: "A11yRole", Type: TEnum, Enum: "Role"},
		{Name: "A11yActions", Type: TBytes, Doc: "a screen reader's actions on the view: u32 count, then each name (u32-length string); taking one sends A11yAction with its index"},
		{Name: "A11yAdjustable", Type: TBool, Doc: "the view is adjustable (a screen reader's swipe up and down, TalkBack's volume keys): Adjust reports each step"},
		{Name: "A11yHidden", Type: TBool, Doc: "hidden from screen readers, with everything in it: a decoration"},
		{Name: "Color", Type: TColor, Doc: "text color, or tint for controls"},
		{Name: "TextStyle", Type: TEnum, Enum: "TextStyle"},
		{Name: "FontSize", Type: TFloat},
		{Name: "FontWeight", Type: TEnum, Enum: "FontWeight"},
		{Name: "TextAlign", Type: TEnum, Enum: "TextAlign"},
		{Name: "LineLimit", Type: TInt, Doc: "0: no limit"},
		{Name: "Disabled", Type: TBool},
		{Name: "Menu", Type: TBytes, Doc: "a menu (ops/actions.go: ops.AppendActions, ops.DecodeActions): u32 count, then per item u8 role (AlertButtonRole), a u32-length title, a u32-length icon (Symbol.Name; empty: none) and u8 MenuFlags (2 disabled, 4 checked, 16 submenu, 32 inline: with submenu, a section shown in place, between dividers, under its title if it has one), then with flag 16 its items, a menu. Items are numbered depth first, a submenu or section before its own items; Action events carry the chosen item's number"},
		{Name: "MenuTrigger", Type: TEnum, Enum: "MenuTrigger"},
		{Name: "Transform", Type: TBytes, Doc: "f32 translate x, y (points), scale x, y, rotation (degrees, clockwise), around the view's center; layout doesn't see it"},
		{Name: "Shadow", Type: TBytes, Doc: "u64 color (0: none), f32 blur radius, offset x, y (points), from the view's shape"},
		{Name: "Gradient", Type: TBytes, Doc: "a background gradient: u32 count, per stop u64 color and f32 location (0 to 1); f32 start x, y, end x, y (unit points of the view: a linear gradient's line); u8 GradientKind; f32 center x, y (unit points: a radial or conic gradient's center), radius (a radial gradient's circle, as a fraction of the view's shorter side: 0.5 reaches its nearer sides), angle (where a conic gradient starts, in degrees clockwise from the top; it sweeps clockwise). Empty: none"},
		{Name: "Transition", Type: TBytes, Doc: "u8 fade, f32 scale (0: none), offset x, y (points): the state a view comes in from when it's inserted during an animation, and goes out to when it's destroyed during one (the host keeps it until it has)"},
		{Name: "Material", Type: TEnum, Enum: "Material", Doc: "a translucent background that blurs what's behind (iOS's materials; NSVisualEffectView; Mica and Acrylic; on Android 12 and later what the window draws behind the view, blurred with RenderEffect, and before, its surface color translucent; on Linux what GTK draws behind it, blurred; CSS's backdrop-filter)"},
		{Name: "FontFamily", Type: TString, Doc: "a font file's name in the app's assets/fonts (Inter-Bold.ttf: Inter-Bold), a family of them (Inter: Inter-Regular, Inter-Bold...), a generic family (serif, monospace, rounded) or a system family; scaled as the text style is. Under asuka dev, a font file's URL, which the host loads, then sends FontLoaded"},
		{Name: "SwipeActions", Type: TBytes, Doc: "a List cell's swipe actions, encoded as Menu, flat: a swipe has no submenus, and shows each action enabled (iOS: its trailing actions; Android: a full swipe runs the first); Action events on the cell carry the index"},
		{Name: "LayoutDirection", Type: TEnum, Enum: "LayoutDirection", Doc: "the view lays itself out and aligns its text in this direction, whatever the app's (ui.WithDirection): sent to each view in the subtree, as a platform's view doesn't take it from its parent. Frames are always physical"},
		{Name: "ContentInset", Type: TEdges, Doc: "the room a measured view's padding and border take inside its frame, in points (top, right, bottom, left: physical): the host draws its content (a text, a field's text, a button's title, an image) inside it, and measures its content alone; a button's replaces its own padding. Sent when it changes from none, with the style (before the view is measured) and with the frame"},
		{Name: "LeadingSwipeActions", Type: TBytes, Doc: "a List cell's swipe actions from its leading edge (Mail's Unread), encoded as Menu; Action events on the cell carry -1 - the index"},
		{Name: "Selected", Type: TBool, Doc: "a List cell's row is selected: in a selecting list, its selection control is checked and the row is highlighted"},
		{Name: "Match", Type: TString, Doc: "a key it shares with another view: when one with the key is destroyed during an animation and another inserted, the new one comes in from the old one's place and size, and the old one goes out to the new one's, fading (SwiftUI's matchedGeometryEffect). The host notes where the views with keys are as an animated batch starts destroying, and matches them once the batch's frames are applied"},
		{Name: "InterceptBack", Type: TBool, Doc: "a Screen, Sheet or the root takes the user's going back itself (ui.OnBack): the host sends Back to it instead of popping the screen (its back button, Android's back; iOS's edge swipe is off while it's on top), dismissing the sheet (a swipe down, a tap outside, Android's back) or, for the root, leaving the app (Android's back with no screen to pop). Predictive back doesn't animate it"},
		{Name: "Tooltip", Type: TString, Doc: "a short text the platform shows by the view while a pointer rests on it (iPadOS's and macOS's pointer, a mouse on Android and Windows) or, on Android, as it's long pressed when it has no long press of its own; screen readers read it as a hint where the view has none. Empty: none"},
		{Name: "Keys", Type: TBytes, Doc: "keys the view takes while the keyboard's focus is in it (it, or a view inside it: a text field) (ops.Keys, ops.AppendKeys): u32 count, per key a u32-length key (a lower case character, or enter, escape, tab, space, delete, backspace, up, down, left, right, home, end, pageup, pagedown, f1-f12, playpause: a TV remote's Play/Pause, whose arrows are up, down, left and right) and u8 modifiers (1 primary: ⌘ on macOS, Ctrl elsewhere; 2 shift; 4 alt, a Mac's option; 8 control). A key going down (and each repeat) goes first to the nearest view, from the focused one out through its ancestors, with a key that matches it (the key and exactly its modifiers; a character as the key types it without modifiers, lower case): the focused control and the menus don't get it, and the host sends Key to that view with the key's index. Not while an input method composes text. Empty: none"},
		{Name: "Focusable", Type: TBool, Doc: "the view takes the keyboard's focus: a Tab stop in the views' order where a keyboard moves focus (desktops, the web, a hardware keyboard on a phone or tablet), focused by a press with a mouse or trackpad unless NoFocusOnPress. Reports FocusChange"},
		{Name: "NoFocusOnPress", Type: TBool, Doc: "a press with a pointer doesn't move the keyboard's focus to the view (a toolbar's button, a menu's trigger that keeps focus where it was)"},
		{Name: "NoFocusRing", Type: TBool, Doc: "the host draws no focus indicator of its own around the view (the app draws one in its focusVisible style): no CSS outline, no Fluent focus rect, no UIFocusEffect, no defaultFocusHighlight"},
		{Name: "FocusTrap", Type: TBool, Doc: "while the keyboard's focus is in the view, Tab and Shift+Tab (and a hardware keyboard's focus movement on a phone) cycle among the focusable views inside it, never leaving it"},
		{Name: "A11yChecked", Type: TEnum, Enum: "A11yChecked", Doc: "a checkbox's, switch's, radio's or checkable menu item's state, for screen readers: UIKit's toggle trait and value, Android's checkable and checked (stateDescription for Mixed), NSAccessibilityValue, UIA's Toggle pattern, GTK_ACCESSIBLE_STATE_CHECKED, aria-checked"},
		{Name: "A11yExpanded", Type: TEnum, Enum: "A11yExpanded", Doc: "whether what the view controls is shown (a disclosure's, a menu's trigger, a combobox): accessibilityExpandedStatus (iOS 18; else the value says it), AccessibilityNodeInfo's expanded state (its actions expand and collapse before API 36), AXExpanded, UIA's ExpandCollapse pattern, GTK_ACCESSIBLE_STATE_EXPANDED, aria-expanded"},
		{Name: "A11ySelected", Type: TBool, Doc: "selected among its group, for screen readers (a tab, an option, a radio's group's choice): UIKit's selected trait, isSelected, AXSelected, UIA's SelectionItem, GTK_ACCESSIBLE_STATE_SELECTED, aria-selected"},
		{Name: "A11yValue", Type: TString, Doc: "what a screen reader reads as the view's value (a slider's \"40%\", a select's choice): accessibilityValue, stateDescription, NSAccessibilityValue (AXValueDescription), UIA's Value, GTK_ACCESSIBLE_PROPERTY_VALUE_TEXT, aria-valuetext"},
		{Name: "A11yRange", Type: TBytes, Doc: "a slider's, progress bar's, meter's or spin button's range for screen readers (ops.AppendRange): f64 min, f64 max, f64 now; empty: none. AccessibilityNodeInfo.RangeInfo, AXMinValue/AXMaxValue/AXValue, UIA's RangeValue, GTK_ACCESSIBLE_PROPERTY_VALUE_MIN/MAX/NOW, aria-valuemin/max/now"},
		{Name: "A11yModal", Type: TBool, Doc: "screen readers stay inside the view, the rest of its window hidden from them while it shows (a dialog): accessibilityViewIsModal, the rest importantForAccessibility noHideDescendants, AXModal, the rest's UIA elements off the control view, GTK_ACCESSIBLE_PROPERTY_MODAL with the rest hidden, aria-modal with the rest inert"},
		{Name: "A11yControls", Type: TInt, Doc: "the view (a node ID; 0: none) this one controls (a combobox's listbox, a tab's panel): UIA's ControllerFor, GTK_ACCESSIBLE_RELATION_CONTROLS, aria-controls; Android's and Apple's platforms have no such relation and ignore it"},
		{Name: "A11yLabelledBy", Type: TInt, Doc: "the view (a node ID; 0: none) whose text labels this one (a field's label): accessibilityLabel taken from its text where the platform has no relation (iOS), setLabeledBy, AXTitleUIElement, UIA's LabeledBy, GTK_ACCESSIBLE_RELATION_LABELLED_BY, aria-labelledby"},
		{Name: "A11yDescribedBy", Type: TInt, Doc: "the view (a node ID; 0: none) whose text describes this one (a field's description or error): accessibilityHint from its text where the platform has no relation, AXHelp's text, UIA's DescribedBy, GTK_ACCESSIBLE_RELATION_DESCRIBED_BY, aria-describedby"},
		{Name: "LetterSpacing", Type: TFloat, Doc: "points added after each character (tracking; negative: tighter), scaled as the font is with the user's text size: NSAttributedString's kern, letterSpacing in ems (the points over the text size), CSS's letter-spacing. 0: the font's own"},
		{Name: "LineHeight", Type: TFloat, Doc: "points from one line's baseline to the next (React Native's lineHeight, CSS's line-height in px), scaled as the font is with the user's text size; the text sits in the middle of each line's height, as CSS's does. 0: the font's own"},
		{Name: "FontTraits", Type: TInt, Doc: "the font's variants, a set of bits: 1 italic (its italic face, or slanted when it has none), 2 monospaced digits (OpenType's tnum: every digit as wide), 4 small capitals (smcp: lower case letters drawn as small capitals). Where a font is applied: texts, buttons' titles, fields, a RichText's default"},
		{Name: "TextShadow", Type: TBytes, Doc: "a shadow under a text's glyphs: as Shadow (u64 color, 0: none; f32 blur radius, offset x, y in points). It takes no room: layout doesn't see it"},
		{Name: "Truncation", Type: TEnum, Enum: "Truncation", Doc: "where a text that doesn't fit its lines (LineLimit; one line with MinimumScale) is cut: an ellipsis at its end (Tail), its start (Head) or its middle (Middle), or cut off at its edge (Clip)"},
		{Name: "MinimumScale", Type: TFloat, Doc: "a text shrinks to fit its width in its lines (LineLimit; 1 when there's none), down to this fraction of its font's size (its letter spacing and line height with it), before it's truncated: the largest scale it fits at, found the same way where it's measured and where it's drawn. 0 or 1: it doesn't shrink"},
		{Name: "CornerRadii", Type: TEdges, Doc: "per-corner radii, in points, physical: top left, top right, bottom right, bottom left (in an edges' top, right, bottom, left). When they differ the core sends these and a CornerRadius of 0; when they're the same it sends CornerRadius and these as 0, 0, 0, 0 (none). As CSS's, radii whose sum is more than their side are all scaled down by the same factor until they fit"},
		{Name: "BorderWidths", Type: TEdges, Doc: "per-side border widths, in points, physical (top, right, bottom, left), drawn inside the box, each in BorderColor. When they differ the core sends these and a BorderWidth of 0; when they're the same it sends BorderWidth and these as 0, 0, 0, 0 (none). Corners join as CSS's: an inner radius is the outer one less the side's width"},
		{Name: "BorderStyle", Type: TEnum, Enum: "BorderStyle", Doc: "how a border is drawn: solid, dashed (dashes three times its width long, gaps as long), or dotted (round dots as wide as it, a width apart), along its sides and around its corners"},
		{Name: "Cursor", Type: TEnum, Enum: "Cursor", Doc: "the mouse pointer's shape over the view and the views inside it that set none (CSS's cursor, inherited: Auto takes the parent's, else the platform's own for what's under it: a text field's I-beam, a link's hand): NSCursor, SetCursor, gdk_cursor_new_from_name, CSS cursor; iPadOS's pointer (UIPointerStyle: Text a vertical beam, Hidden hidden, Pointer a highlight), Android's PointerIcon for a mouse"},
		{Name: "RowData", Type: TBytes, Doc: "a Table's or Outline's row's text, on the cell the host bound it into (the plain text a native table draws itself): u32 count, then u32-length strings: a Table's cells, one per column of its Columns, in their order; an Outline row's text alone. Then a u32-length symbol (Symbol.Name; empty: none) the row's first cell shows before its text (a file's icon). Sent as the row binds, and again as its text changes"},
		{Name: "Effect", Type: TBytes, Doc: "a shader effect on the view's content (ShaderEffect): u8 flags (1: animated, Time runs and the view draws again every frame the display draws), then the compiled program (internal/shadercode's Encode), a Fragment that reads the content as image 3 (shader.LayerImage: what the view draws within its bounds, its background, border, gradient, material and children, before its opacity and transform; transparent outside them). The host captures the content, sets the program's size, scale, Time and Layer lanes (the captured image's size in pixels), and shows the program's output over the view's bounds in place of the content, which still takes touches and screen readers; its shadow is drawn as without the effect. It captures and draws again when the props or frames of the view or a view in it change, when EffectUniforms change, and every frame while animated. Empty: none. Sent when the program or the flags change; EffectUniforms follow"},
		{Name: "EffectUniforms", Type: TBytes, Doc: "an Effect's uniforms' values: u32 lanes, as Shader's Uniforms; a change draws the effect again with the same program"},
	},
	Kinds: []KindDef{
		{Name: "View", Props: []PropDef{
			{Name: "DropAccept", Type: TBytes, Doc: "the view takes drops: u32 count, then u32-length MIME type patterns (text/plain, image/*, */*; an app's own types, for its drags within the app), case-insensitive. A drag with an item whose type matches one is reported with DragOver while it's over the view, and dropping it with Drop. Empty: no drops"},
			{Name: "DragItems", Type: TBytes, Doc: "the view can be dragged (a long press, then a move, on touch screens; a move with the button down, past the system's drag distance, with a mouse), carrying these items: u32 count, per item u8 ShareKind, string text (a text, a link's URL), string path (a file), string name, string MIME type, u8 flags (1: it carries an app's value, which only the app's own drops get; other apps get its text, link or file, if it has one). Empty: not draggable. Dragging reports Dragging"},
			{Name: "TakesClicks", Type: TBool, Doc: "in a click-through window (WindowFlags' click-through, WindowAction ClickThrough), the mouse over the view still goes to it, not to what's behind: the host hit-tests these views as the mouse moves (macOS, Windows) or makes them the window's input region (Linux), or gives them pointer events (the web); phones ignore it"},
			{Name: "PanAxis", Type: TEnum, Enum: "PanAxis", Doc: "the view's Pan recognizes a drag along this axis only (Both: any): one that moves first along the other axis isn't a pan, and goes to what's around it (a scroll view)"},
			{Name: "PanMinDistance", Type: TFloat, Doc: "points a touch or the pointer moves before the view's Pan begins (0: the platform's touch slop)"},
			{Name: "PanSimultaneous", Type: TBool, Doc: "the view's Pan and the scroll views around it both follow the same drag (UIKit's shouldRecognizeSimultaneouslyWith; Android leaves its parents' interception on): without it, once a pan begins it has the touch"},
			{Name: "PanButtons", Type: TInt, Doc: "which pointer buttons start the view's Pan (and a mouse drag's Swipe), a set of bits: 1 primary (left, and touch), 2 secondary (right), 4 middle; 0: none. Unset: 1 (primary alone)"},
		}, Doc: "a plain container"},
		{Name: "Text", Props: []PropDef{
			{Name: "Text", Type: TString},
		}},
		{Name: "Button", Props: []PropDef{
			{Name: "Title", Type: TString},
			{Name: "Variant", Type: TEnum, Enum: "ButtonVariant"},
			{Name: "Icon", Type: TString, Doc: "a symbol (Symbol.Name) before the title"},
		}},
		{Name: "TextField", Props: []PropDef{
			{Name: "Value", Type: TString},
			{Name: "Placeholder", Type: TString},
			{Name: "Keyboard", Type: TEnum, Enum: "Keyboard"},
			{Name: "ReturnKey", Type: TEnum, Enum: "ReturnKey"},
			{Name: "Secure", Type: TBool},
			{Name: "Autocapitalize", Type: TEnum, Enum: "Autocapitalize"},
			{Name: "Autocorrect", Type: TEnum, Enum: "Autocorrect"},
			{Name: "ContentType", Type: TString, Doc: "AutoFill hint, e.g. username"},
			{Name: "Multiline", Type: TBool, Doc: "lines of text: return is a new line (no Submit), and the field grows with its text up to LineLimit lines (none: no limit), then scrolls; sent before it's inserted"},
			{Name: "Plain", Type: TBool, Doc: "no border, background nor inset: the text alone, as a field in a form's card; sent before it's inserted"},
			{Name: "Selection", Type: TBytes, Doc: "u32 start, u32 end, in UTF-16 code units of the text (as UIKit and Android count): set from code, the cursor (start = end) or the selection goes there. Listened for, the user's changes are reported with SelectionChanged"},
			{Name: "Rich", Type: TBytes, Doc: "styled text, as RichText's Content (without inline components), for a Multiline field: bold (a FontWeight of Semibold or more), italic, underline, strikethrough, monospaced, links and colors, which the user can edit (iOS's B/I/U menu, the Format command). The user's edits are reported with RichChanged, in the same encoding: its styles in the order its runs first use them, runs of one style merged"},
			{Name: "PasteTypes", Type: TBytes, Doc: "u32 count, then u32-length MIME type patterns (image/*, */*: as DropAccept's): content of these types pasted, or put in by the keyboard (GIFs, stickers: Android's commitContent, iOS's pasteboard), is reported with Pasted instead of going into the text; the edit menu offers Paste for it. Empty: the platform's own paste"},
			{Name: "Accessory", Type: TInt, Doc: "its Accessory's node ID (0: none)"},
			{Name: "Suggestions", Type: TBytes, Doc: "u32 count, then each suggestion's u32-length text (the core has filtered them by what's typed): an autocomplete's or a combo box's list, shown under the field while it has the keyboard's focus, it isn't empty, and the user has typed since it took the focus or since a choice (MaterialAutoCompleteTextView's drop-down, NSComboBox's list, a suggestion list under a UITextField, a drop-down combo box's, a GtkPopover's list, an ARIA combobox's listbox). Choosing one (a tap, a click, the arrow keys then Return) puts its text in the field, reported with Suggestion and not TextChanged, and closes the list; Escape closes it. Sent (empty, too) before the field is inserted when it has suggestions at all, which a host may make another view for, then again as they change"},
			{Name: "Dropdown", Type: TBool, Doc: "with Suggestions: a button at the field's end (a chevron; NSComboBox's, a drop-down combo box's) opens the list of the Suggestions as they are, whether or not the user has typed, and closes it: a combo box's. The core sends them all, unfiltered, while the text is empty or is one of them; sent before it's inserted"},
		}},
		{Name: "Toggle", Props: []PropDef{
			{Name: "On", Type: TBool},
			{Name: "Checkbox", Type: TBool, Doc: "a checkbox, not a switch: Android's MaterialCheckBox, a Mac's and Windows' check box; iOS, which has none, a circle that fills with a checkmark (Reminders' and Notes')"},
		}},
		{Name: "Slider", Props: []PropDef{
			{Name: "Value", Type: TFloat},
			{Name: "Min", Type: TFloat},
			{Name: "Max", Type: TFloat},
		}},
		{Name: "Scroll", Props: []PropDef{
			{Name: "Horizontal", Type: TBool},
			{Name: "Refreshable", Type: TBool, Doc: "pull to refresh sends Refresh"},
			{Name: "Refreshing", Type: TBool},
			{Name: "Paging", Type: TBool, Doc: "it stops only at multiples of its own size along its axis, a page each (iOS's isPagingEnabled; Android snaps each swipe to the next page, or back), and hides its scroll bars; a swipe that settles on a page sends Paged"},
			{Name: "EdgeEffect", Type: TEnum, Enum: "EdgeEffect", Doc: "how its content is set off from a bar it scrolls under: iOS 26's topEdgeEffect style; on macOS 26, the style of its column's (a split view's item's) scroll edge effect under the toolbar. Elsewhere nothing"},
			{Name: "MinZoom", Type: TFloat, Doc: "the smallest scale its content zooms to (unset: 1). Its content zooms when MaxZoom is more than MinZoom: a pinch (a trackpad's; ctrl, or ⌘ on a Mac, and the wheel), and a double tap, which zooms in to twice MinZoom (MaxZoom at most) around where it fell, or back out to MinZoom when it's zoomed in. Zoomed in, it scrolls both ways. Its zoom starts at 1 (within the two); Zoomed reports the user's, ZoomTo sets it"},
			{Name: "MaxZoom", Type: TFloat, Doc: "the largest scale its content zooms to (unset: 1)"},
		}, Doc: "its single child is the content; the content's frame is the content size"},
		{Name: "List", Props: []PropDef{
			{Name: "Refreshable", Type: TBool},
			{Name: "Refreshing", Type: TBool},
			{Name: "EdgeEffect", Type: TEnum, Enum: "EdgeEffect", Doc: "as a Scroll's"},
			{Name: "Columns", Type: TInt, Doc: "a grid of this many columns (0, 1: a list, with separators); each cell (width - gap * (columns - 1)) / columns wide, a row as tall as its tallest"},
			{Name: "Gap", Type: TFloat, Doc: "a grid's spacing between cells, across and down"},
			{Name: "Appearance", Type: TEnum, Enum: "ListAppearance", Doc: "a list's look (not a grid's): inset grouped, its rows the list's width less Inset on each side; or bare, with no separators and nothing behind its rows, which draw their own"},
			{Name: "Inset", Type: TFloat, Doc: "an inset grouped list's rows' inset from each side, in points (the core's, from the platform's margins)"},
			{Name: "Anchor", Type: TEnum, Enum: "ScrollAnchor", Doc: "where the list rests. Bottom (a chat's messages): it opens at its end, rows that don't fill it sit at its bottom, and while it's scrolled to its end it stays there, as rows are added at the end, as rows change height, and as the list gets shorter (the keyboard). Either way, rows added or removed before the ones on screen keep those where they are, unless the list is at its start (Top) or end (Bottom)"},
			{Name: "Selecting", Type: TBool, Doc: "the list is selecting rows: each shows the platform's selection control (iOS's edit mode circles; a Material checkbox at the row's end on Android; a highlight on desktop), a tap selects or deselects the row instead of pressing it (RowSelected), and rows don't swipe. A host whose control takes room from the rows reports it with RowInset"},
			{Name: "Reorder", Type: TBytes, Doc: "the user can move its rows (empty: not): u32 count (2), then u32-length names: the screen readers' action that moves a row up one place, then the one that moves it down, in the app's language. iOS: a long press lifts a row, which the others make way for (UICollectionView's interactive movement); Android: ItemTouchHelper's long press drag; macOS, Windows, Linux, the web: a drag of the row with the pointer (a long press on a touch screen) lifts it. Dragged near the list's edge, it scrolls. Each row offers the two actions to screen readers (custom actions). A move reports Moved"},
		}, Doc: "rows live in host-made cells, bound through ListBind; with sections (ListUpdate), each section's header lives in a cell too, bound with ListBind's index -1 - the section's. A plain or bare list's headers stick to its top while their rows scroll under them (UITableView's plain style); an inset grouped list's scroll with them"},
		{Name: "Activity", Props: []PropDef{
			{Name: "Animating", Type: TBool},
		}},
		{Name: "Stack", Props: []PropDef{
			{Name: "Routed", Type: TBool, Doc: "a Router's stack: its screens have addresses, and the web's history follows the router's Location commands, so the web host keeps no back entry of its own for it"},
		}, Doc: "a navigation stack; its children are Screens: an Insert pushes, a Destroy pops (animated when it's the top). A pop the user makes (back gesture, back button) is reported with Popped, the screen's ID"},
		{Name: "Screen", Props: []PropDef{
			{Name: "Title", Type: TString},
			{Name: "Actions", Type: TBytes, Doc: "bar buttons, encoded as Menu: a disabled one is dimmed, one with a submenu opens it as a menu (SwiftUI's Menu in a toolbar); Action events carry the item's number"},
			{Name: "BackGesture", Type: TBool, Doc: "false: no interactive back"},
			{Name: "Icon", Type: TString, Doc: "a tab's icon: an SF Symbol name (Android maps the common ones)"},
			{Name: "Search", Type: TString, Doc: "a search field in the bar, with this placeholder (UISearchController; a toolbar search action expanding to a SearchView): typing is reported with TextChanged, the search key with Submit"},
			{Name: "SearchText", Type: TString, Doc: "the search field's text, set from code"},
			{Name: "SearchButton", Type: TBool, Doc: "iOS: the search field stays a button until it's asked for (iOS 26's integrated button; before that, hidden above the content until it's pulled down). Android's is a search action already"},
			{Name: "ZoomFrom", Type: TString, Doc: "a Match key: the view with it on the screen below, which the screen zooms out of as it's pushed and into as it's popped (iOS 18's zoom transition, whose back swipe shrinks it into the view; on Android, Material's container transform)"},
			{Name: "LargeTitle", Type: TBool, Doc: "iOS: the bar's large title, collapsing as the screen scrolls; Android's top app bar stays as it is"},
			{Name: "BarColor", Type: TColor, Doc: "Android: the top app bar's color while this screen is on top, so it can continue the screen's own background (0: the surface). iOS's bar is clear at the top of a screen and blurs what's under it, so it has no need of one"},
			{Name: "Toolbar", Type: TBytes, Doc: "buttons in a bar at the bottom of the screen, encoded as Menu (iOS: the navigation controller's toolbar; Android: Material's BottomAppBar, with an overflow; macOS: the window's toolbar; Windows: a command bar; Linux: a GtkActionBar in an AdwToolbarView; the web: a bar). Action events carry ScreenToolbarActions (1<<32) + the item's number"},
			{Name: "Primary", Type: TBytes, Doc: "the screen's main action (compose, add), encoded as Menu with one item (its children open a menu): Android's FloatingActionButton (docked in the BottomAppBar with a Toolbar), iOS's toolbar's trailing, prominent item, a prominent toolbar item on macOS, an accent button on Windows, a suggested-action button on Linux, a floating button on the web. Action events carry ScreenPrimaryAction (2<<32) + the item's number (0: the action)"},
			{Name: "PrimaryExtended", Type: TBool, Doc: "Android: Primary is an ExtendedFloatingActionButton, its title beside its icon, shrinking to the icon as the screen's content scrolls down and extending again as it scrolls up"},
			{Name: "Badge", Type: TString, Doc: "a tab's badge (empty: none): usually a count, any short text; on its tab item (UITabBarItem's badgeValue, Material's BadgeDrawable), read with the tab's title by screen readers"},
		}, Doc: "a screen of a Stack, or a page of Tabs: sized by the host, which reports its Environment"},
		{Name: "Tabs", Props: []PropDef{
			{Name: "Selected", Type: TInt},
		}, Doc: "its children are Screens (pages); the user's choice is reported with Selected"},
		{Name: "Sheet", Props: []PropDef{
			{Name: "Detents", Type: TBytes, Doc: "the heights it rests at, in the app's order (empty: Large alone): u32 count, then per detent u8 DetentKind and f32 its value: Height's points, Fraction's share (0 to 1) of the largest a sheet can be (Large's height), 0 for the others. A host resolves each detent's height, up to Large's, and rests the sheet at them from the shortest to the tallest. Fit is as tall as its content, which the core lays out at the sheet's width and sends with WindowAction Fit (its width and height there, the bottom safe area in it) and again as it changes. Set before Present, and again while it shows when the app changes them"},
			{Name: "Grabber", Type: TBool},
			{Name: "Window", Type: TInt, Doc: "the window it's declared in: the root's or a Window node's ID. A desktop host presents it on that window, and a key goes on from it to that window's root; a phone's one window takes it and ignores it"},
			{Name: "FullScreen", Type: TBool, Doc: "it covers the whole screen (iOS's full-screen cover, Material's full-screen dialog; a desktop's sheet over all of its window's content, the web's dialog over the viewport), sent before Present: Detents and Grabber don't apply, and no swipe or tap outside dismisses it"},
			{Name: "Routed", Type: TBool, Doc: "a Router's sheet, a route of its own: as Stack's Routed, the web keeps no back entry of its own for it"},
			{Name: "Detent", Type: TInt, Doc: "the detent it's at: 1 + its index in Detents (0: the shortest, where a sheet opens). Set while it shows, the sheet moves there, animated (UISheetPresentationController's animateChanges). The user's dragging it to another is reported with Selected (the index, from 0); a host keeps showing it there"},
			{Name: "Undimmed", Type: TInt, Doc: "1 + the index in Detents of the tallest detent at which what's behind the sheet isn't dimmed and takes touches and clicks, as Apple Maps' sheet is (iOS's largestUndimmedDetentIdentifier); 0: none, modal at every detent. At a detent no taller than it, a tap outside doesn't dismiss the sheet, and the keyboard's focus may leave it"},
			{Name: "CornerRadius", Type: TFloat, Doc: "its top corners' radius, in points (0: the platform's)"},
			{Name: "NoDismiss", Type: TBool, Doc: "the user can't dismiss it by dragging it down or tapping outside it (iOS's isModalInPresentation, a BottomSheetBehavior that isn't hideable); Android's back and Escape still do, as a full-screen sheet's"},
		}, Doc: "a modal sheet with one child, its content: Present shows it, Destroy dismisses it; the user's dismissal is reported with Dismissed. Sized by the host, which reports its Environment"},
		{Name: "Alert", Props: []PropDef{
			{Name: "Title", Type: TString},
			{Name: "Message", Type: TString},
			{Name: "Buttons", Type: TBytes, Doc: "encoded as Menu, flat; a disabled button is dimmed and can't be pressed, and the prop is set again while the alert shows when that changes"},
			{Name: "Style", Type: TEnum, Enum: "AlertStyle"},
			{Name: "Window", Type: TInt, Doc: "the window it's declared in: the root's or a Window node's ID. A desktop host presents it on that window; a phone's one window takes it and ignores it"},
			{Name: "Fields", Type: TBytes, Doc: "an alert's text fields (ops/alert.go: ops.AppendAlertFields, ops.DecodeAlertFields): u32 count, then per field a string placeholder, a string text (its starting text), u8 AlertFieldFlags (1 secure) and u8 Keyboard, then a string content type (AutoFill's hint, as TextField's ContentType); set before Present, never for an action sheet. The first field has the focus, the keyboard up; return in the last presses the default button (the first whose role is Default) if it's enabled. Typing is reported with FieldChanged"},
		}, Doc: "an alert or action sheet: Present shows it; a button reports Action with its index and dismisses it; dismissing otherwise reports Dismissed"},
		{Name: "Image", Props: []PropDef{
			{Name: "Source", Type: TString, Doc: "an http(s) URL, or a file in the app's assets"},
			{Name: "Mode", Type: TEnum, Enum: "ImageMode"},
			{Name: "Placeholder", Type: TString, Doc: "an image (usually an asset) shown until Source loads, and if it fails"},
			{Name: "PlaceholderImage", Type: TBytes, Doc: "a placeholder the core decoded (a BlurHash's, a ThumbHash's), shown as Placeholder is, in its place: u32 width, u32 height, then its pixels row by row, RGBA, 8 bits each, not premultiplied, sRGB"},
			{Name: "PlaceholderMode", Type: TEnum, Enum: "ImageMode", Doc: "how the placeholder fills the box; unset: as the image does (Mode)"},
			{Name: "Transition", Type: TFloat, Doc: "seconds the image takes to fade in as it arrives: over its placeholder, cross-dissolving, or from nothing. Unset (0): over a placeholder, the platform's image transition (a cross-dissolve of its short duration), else none; negative: none"},
			{Name: "Paused", Type: TBool, Doc: "an animated image (GIF, APNG, animated WebP, and AVIF and HEIF sequences where the platform decodes them) stops where it is (its first frame, before it has played); unset, it plays, as many times as the file says"},
			{Name: "Headers", Type: TBytes, Doc: "HTTP headers sent with the source's request (an authenticated image's Authorization), as Video's: u32 count, then name and value in turn, u32-length strings (count is twice the headers'). Sent before Source, applying to its loads; the caches keep an image by its URL alone. The web fetches such an image (CORS) rather than letting the <img> load it"},
			{Name: "Cache", Type: TEnum, Enum: "ImageCache", Doc: "where the image is kept once loaded: Default, in memory (one fetched over http(s) on disk too, unless its response says no-store); Memory, in memory only, never written to disk nor read from it; None, neither: loaded each time it's shown. Sent before Source"},
		}, Doc: "loaded and decoded off the main thread, cached (in memory; one fetched over http(s) on disk too, unless its response says no-store); reports Loaded with its natural size (one point per pixel), or Failed. Color tints it"},
		{Name: "Native", Props: []PropDef{
			{Name: "Type", Type: TString, Doc: "the registered native kind; sent right after Create"},
			{Name: "Prop", Type: TBytes, Doc: "one named value: string name, u8 type (1 bool, 2 int, 3 float, 4 string), value"},
		}, Doc: "a view the app registers with each host; its events are Native"},
		{Name: "RichText", Props: []PropDef{
			{Name: "Content", Type: TBytes, Doc: "u32 style count, per style: u8 TextStyle (0: the view's), f32 size (0: the view's), u8 FontWeight (0: the view's), u8 flags (1 italic, 2 monospaced, 4 underline, 8 strikethrough, 16 inline: the run is U+FFFC, the next inline component), u64 color (0: the view's), u64 background (0: none), string link; then u32 paragraph count, per paragraph u32 run count, per run u32 style index and a string"},
			{Name: "Inlines", Type: TBytes, Doc: "the inline components, in the order of their runs: u32 count, per component u32 node id (a child of the view), f32 width, f32 height. Each sits on the baseline at its run's place; the host positions the child there (its frame's origin is 0, 0)"},
		}, Doc: "styled paragraphs typeset and drawn by asuka's own view (CoreText, StaticLayout); the common text props are its defaults. A tapped link reports Link. Its children are its inline components"},
		{Name: "Selectable", Doc: "a container whose RichText descendants share one selection, across texts: the platform's handles, loupe and edit menu; Copy copies the selected text"},
		{Name: "Symbol", Props: []PropDef{
			{Name: "Name", Type: TString, Doc: "an SF Symbol name: iOS draws any; Android the common ones, as Material Symbols"},
		}, Doc: "a symbol sized by the text props (a text style, scaled as text is) and colored by Color (the label color by default)"},
		{Name: "Segmented", Props: []PropDef{
			{Name: "Segments", Type: TBytes, Doc: "u32 count, then each segment's u32-length title"},
			{Name: "Selected", Type: TInt, Doc: "the selected segment's index"},
		}, Doc: "one of a few options, side by side (UISegmentedControl; a Material segmented button group). The user's choice is reported with Selected"},
		{Name: "Wheel", Props: []PropDef{
			{Name: "Items", Type: TBytes, Doc: "u32 count, then each item's u32-length title"},
			{Name: "Selected", Type: TInt, Doc: "the selected item's index"},
		}, Doc: "one of many options on a spinning wheel (UIPickerView; Android's NumberPicker). The user's choice is reported with Selected"},
		{Name: "Stepper", Props: []PropDef{
			{Name: "Value", Type: TFloat},
			{Name: "Min", Type: TFloat},
			{Name: "Max", Type: TFloat},
			{Name: "Step", Type: TFloat},
		}, Doc: "minus and plus buttons that step a value (UIStepper; on Android, which has none, two Material icon buttons). The user's steps are reported with ValueChanged"},
		{Name: "ColorPicker", Props: []PropDef{
			{Name: "Value", Type: TColor},
			{Name: "Alpha", Type: TBool, Doc: "the user can choose an opacity too"},
			{Name: "Title", Type: TString, Doc: "the picker's title"},
		}, Doc: "a swatch of a color that opens the platform's picker (UIColorWell and UIColorPickerViewController; on Android, which has none, a Material dialog of the palette Google's apps offer). The user's choice is reported with ColorChanged"},
		{Name: "Progress", Props: []PropDef{
			{Name: "Value", Type: TFloat, Doc: "done, from 0 to 1"},
			{Name: "Indeterminate", Type: TBool, Doc: "under way, how far unknown (Android animates; iOS shows the track)"},
		}, Doc: "a progress bar (UIProgressView, a Material linear progress indicator); Color is its fill"},
		{Name: "Shape", Props: []PropDef{
			{Name: "Path", Type: TBytes, Doc: "the outline, in points from the view's top left: per segment a u8 PathOp and its f32 arguments"},
			{Name: "Fill", Type: TColor},
			{Name: "Stroke", Type: TColor},
			{Name: "LineWidth", Type: TFloat},
			{Name: "LineCap", Type: TEnum, Enum: "LineCap"},
			{Name: "LineJoin", Type: TEnum, Enum: "LineJoin"},
			{Name: "TrimStart", Type: TFloat, Doc: "the part of the outline drawn: from 0 (its start) to 1 (its end); animatable"},
			{Name: "TrimEnd", Type: TFloat},
			{Name: "Dash", Type: TBytes, Doc: "a dashed stroke: f32 phase, then f32 lengths, drawn and skipped in turn (points); empty: solid"},
		}, Doc: "a drawn outline (CAShapeLayer; a Path on Android's canvas), filled and/or stroked"},
		{Name: "Video", Props: []PropDef{
			{Name: "Source", Type: TString, Doc: "an http(s) URL (a file, an HLS stream), or a file in the app's assets"},
			{Name: "Mode", Type: TEnum, Enum: "ImageMode", Doc: "fit or fill (Android: stretch and center fit)"},
			{Name: "HideControls", Type: TBool, Doc: "no playback controls (the platform's are shown by default)"},
			{Name: "AutoPlay", Type: TBool},
			{Name: "Loop", Type: TBool},
			{Name: "Muted", Type: TBool},
			{Name: "Rate", Type: TFloat, Doc: "the playback speed (1: normal), kept while paused; the user's choice in the platform's controls is reported with VideoState"},
			{Name: "Volume", Type: TFloat, Doc: "its sound's level, 0 to 1 (the system's volume scales it)"},
			{Name: "Headers", Type: TBytes, Doc: "HTTP headers sent with the source's requests (an authenticated stream's): u32 count, then name and value in turn, u32-length strings (count is twice the headers'); sent before Source, applying to the next one"},
			{Name: "Poster", Type: TString, Doc: "an image shown until the video's first frame: an http(s) URL, a file or an asset"},
			{Name: "StartAt", Type: TFloat, Doc: "seconds into the video it starts at, as each Source loads; sent before Source"},
			{Name: "TimeInterval", Type: TFloat, Doc: "while it plays, the host sends VideoState about this often (seconds) with the time; 0 (the default): only as its state changes"},
			{Name: "Subtitle", Type: TString, Doc: "the subtitle track shown, by the id VideoTracks gave it (or a SubtitleFiles file's URL), kept until the tracks arrive; empty: none. Not sent: the platform's choice"},
			{Name: "AudioTrack", Type: TString, Doc: "the audio track played, by the id VideoTracks gave it, kept until the tracks arrive. Not sent: the platform's choice"},
			{Name: "SubtitleFiles", Type: TBytes, Doc: "WebVTT files added as subtitle tracks (Android, Windows, the web; Apple's players and GTK's take none): u32 count (three times the files), then per file a u32-length URL (an http(s) URL, a file or an asset), language (BCP 47) and label; sent before Source. A file's track's id is its URL"},
			{Name: "PictureInPicture", Type: TBool, Doc: "it may play in picture in picture: the controls' button, and the VideoAction command"},
			{Name: "AutoPictureInPicture", Type: TBool, Doc: "it goes into picture in picture as the app goes to the background while it plays (iOS, Android 12 and later; with PictureInPicture)"},
		}, Doc: "a video (AVPlayerViewController, Media3's PlayerView). Loaded reports its natural size once known, VideoState its playback, VideoTracks its subtitle and audio tracks, Ended its end (each time, looping), Failed an error; the Play, Pause, Seek and VideoAction commands drive it"},
		{Name: "WebView", Props: []PropDef{
			{Name: "URL", Type: TString, Doc: "the page: an http(s) URL, or a file in the app's assets"},
			{Name: "HTML", Type: TString, Doc: "markup to show instead of URL"},
			{Name: "Preload", Type: TString, Doc: "a script run before each page's own, in every frame (WKUserScript at document start; WebViewCompat.addDocumentStartJavaScript); set before URL"},
			{Name: "UserAgent", Type: TString, Doc: "the User-Agent the page is fetched with, and navigator.userAgent (empty: the platform's)"},
			{Name: "Block", Type: TBytes, Doc: "requests to block: u32 count, then u32-length patterns, each a host (which matches its subdomains too) or, with a /, a part of the URL (iOS and macOS: a content rule list, the page loading once it's compiled; Android: shouldInterceptRequest; Windows: WebView2's resource filter)"},
			{Name: "Requests", Type: TBool, Doc: "report each request the page makes with Request (Android, Windows; iOS and macOS can't see them)"},
		}, Doc: "a web page (WKWebView, android.webkit.WebView). Navigated reports each page loaded (its URL), Failed a page that couldn't load, Message what the page posts with window.asuka.postMessage(text), WebState its URL, title, progress and history, Download a response the page can't show (a file to save), NewWindow a page it would open in a new window (window.open, target=_blank: without a listener, it loads in this view), Request each request (with Requests); the Eval command runs script in it, WebNavigate goes back, forward, reloads or stops"},
		{Name: "DatePicker", Props: []PropDef{
			{Name: "Value", Type: TInt, Doc: "the instant, in Unix milliseconds"},
			{Name: "Mode", Type: TEnum, Enum: "DateMode"},
			{Name: "Min", Type: TInt, Doc: "the earliest choice, in Unix milliseconds (0: none)"},
			{Name: "Max", Type: TInt, Doc: "the latest choice, in Unix milliseconds (0: none)"},
			{Name: "Inline", Type: TBool, Doc: "iOS: the calendar and time shown in place (an inline UIDatePicker), for a sheet of its own; Android keeps its buttons"},
		}, Doc: "a date or a time, chosen the platform's way (a compact UIDatePicker; Material's date and time pickers from buttons that show it), in the device's time zone and format. The user's choice is reported with ValueChanged, in Unix milliseconds"},
		{Name: "PageControl", Props: []PropDef{
			{Name: "Count", Type: TInt, Doc: "how many pages"},
			{Name: "Page", Type: TInt, Doc: "the current page, from the first in the reading direction"},
		}, Doc: "a row of dots, one per page, the current one highlighted (UIPageControl; drawn on Android, macOS and Windows, which have none); measured. Tapping or a screen reader's adjusting changes the page: Selected with its index"},
		{Name: "Popover", Props: []PropDef{
			{Name: "Anchor", Type: TInt, Doc: "the view it points at (a node ID)"},
			{Name: "Width", Type: TFloat, Doc: "its content's size, in points, as the core laid it out: the host makes the popover this big"},
			{Name: "Height", Type: TFloat},
		}, Doc: "content shown in a bubble pointing at a view, over the screen, until it's dismissed (UIPopoverPresentationController, a popover on iPhone too; a PopupWindow on Android; NSPopover; a popup window on Windows); a layout root of its own, presented with Present and destroyed to close. Tapping outside dismisses it: Dismissed"},
		{Name: "Accessory", Props: []PropDef{
			{Name: "Width", Type: TFloat, Doc: "its content's size, in points, as the core laid it out (as wide as the root)"},
			{Name: "Height", Type: TFloat},
		}, Doc: "a TextField's bar over the keyboard (TextField's Accessory), a layout root of its own: UIKit's inputAccessoryView, moving with the keyboard and its interactive dismissal; on Android a bar on top of the keyboard, following it frame by frame, while the field is focused; desktops, with no on-screen keyboard, don't show it"},
		{Name: "Canvas", Props: []PropDef{
			{Name: "Commands", Type: TBytes, Doc: "what it draws, in points from its top left, in order: per command a u8 CanvasOp and its arguments. Save, Restore: none; Translate, Scale: f32 x, y; Rotate: f32 degrees, clockwise; Alpha: f32 (multiplies what's drawn after); Clip: a path; Fill: u64 color, a path; Stroke: u64 color, f32 width, u8 LineCap, u8 LineJoin, u32 dash count, f32 dash phase, f32 each dash, a path; Gradient: u32 stop count, per stop u64 color and f32 location, f32 start x, y, end x, y, a path (filled); Text: u64 color, f32 size, u8 FontWeight, u8 TextAlign (Start: its left edge at x, Center, End: its right edge at x), f32 x, y (its baseline), u32-length string; Transform: f32 a, b, c, d, tx, ty (concatenates the matrix [a c tx; b d ty]); FillRule: u8 (0 nonzero, 1 even-odd: for the Clip, Fill, Gradient and RadialGradient after it, until Restore); RadialGradient: u32 stop count, per stop u64 color and f32 location, f32 center x, y, radius, focal x, y, a path (filled); StrokeGradient: Stroke's f32 width, u8 LineCap, u8 LineJoin, u32 dash count, f32 dash phase, f32 each dash, then u8 kind (0 linear, 1 radial), the stops as Gradient's, f32 start x, y, end x, y (linear) or center x, y, radius, focal x, y (radial), a path (stroked). A path is u32 length, then Shape's Path format. Colors may be semantic, resolved in the view's appearance"},
		}, Doc: "drawn by the app (SwiftUI's Canvas; Compose's and Android's Canvas): a display list replayed with Core Graphics, Android's Canvas, GDI+; it takes the size its style gives it"},
		{Name: "Split", Props: []PropDef{
			{Name: "Items", Type: TBytes, Doc: "the sidebar's destinations (AppendSidebar): u32 section count, per section a string title (empty: none) and u32 item count, per item a string title, a string icon (Symbol.Name; empty: none) and a string badge (empty: none). Set again when one changes: a host updates its rows in place when the sections' and items' counts stay"},
			{Name: "Selected", Type: TInt, Doc: "the selected destination, its index among all the sections' items (-1: none)"},
			{Name: "Title", Type: TString, Doc: "the sidebar's title"},
		}, Doc: "destinations in a sidebar and the selected one's screens beside it (UISplitViewController's sidebar on iPad, collapsing into a stack on iPhone, the list its first screen; Material's navigation drawer on Android, modal on a phone and standing beside the content on a wide screen; a source list on macOS; a navigation pane on Windows). Its one child is a Stack, the detail, which the host places; choosing a destination sends Selected"},
		{Name: "Shader", Props: []PropDef{
			{Name: "Code", Type: TBytes, Doc: "the compiled shader (package shader; internal/shadercode's Encode): its Kage source, its Metal and AGSL programs, and where its uniforms' lanes go"},
			{Name: "Uniforms", Type: TBytes, Doc: "the uniforms' values: u32 lanes, in package interp's order (a float's bits, an int's, a uint's, a bool's 0 or 1); the host sets the size, the scale and Time itself"},
			{Name: "Animated", Type: TBool, Doc: "Time runs: drawn again every frame the display draws"},
		}, Doc: "a box a GPU program draws, under its children: a Kage shader, as Metal on iOS and macOS (a CAMetalLayer), AGSL on Android (RuntimeShader), HLSL on Windows (Direct3D 11), OpenGL on Linux (GtkGLArea), WebGL 2 on the web"},
		{Name: "Window", Props: []PropDef{
			{Name: "Title", Type: TString},
			{Name: "Config", Type: TBytes, Doc: "its options when it opens, as the WindowOptions command's args (ops.WindowConfig, ops.AppendWindowConfig); set before Present"},
			{Name: "Flyout", Type: TBytes, Doc: "a flyout's anchor (with WindowFlyout; ops.Flyout, ops.AppendFlyout): u32 tray icon (platform/tray's id; 0: none), f32 x, y, width, height (without a tray icon: a rectangle of its parent's content, in points), u8 Placement, f32 gap (points); set before Present and again when the anchor changes, which places it again"},
			{Name: "Edited", Type: TBool, Doc: "the document it shows has unsaved changes: a dot in a Mac's close button (setDocumentEdited:), a * before the title on Windows, Linux and the web"},
			{Name: "File", Type: TString, Doc: "the path of the file the document it shows is (empty: none): a Mac's title bar shows its icon, which drags the file, and Command-clicking the title lists its folders (setRepresentedURL:)"},
		}, Doc: "a desktop window of the app's (macOS, Windows, Linux; on the web a window in the page; on an iPad a window scene of its own; a phone's host shows nothing of it), with one child, its content: Present opens it (shown, unless its Config says hidden), Destroy closes it; the user closing it is reported with Dismissed, or with CloseRequest while the core listens for that, and the window stays. Sized by the host (and the user), which reports its Environment, and its WindowState while the core listens; WindowAction commands control it"},
		{Name: "Picker", Props: []PropDef{
			{Name: "Items", Type: TBytes, Doc: "u32 count, then each item's u32-length title"},
			{Name: "Selected", Type: TInt, Doc: "the chosen item's index (-1, or out of range: none, and the Label shows)"},
			{Name: "Label", Type: TString, Doc: "what it picks: Material's floating label on Android; shown while none is chosen, and read by screen readers elsewhere"},
		}, Doc: "one of many options, showing the chosen one and choosing from a menu (SwiftUI's Picker in its menu style: a UIButton whose menu changes its selection, with the pop-up indicator; Material 3's exposed dropdown menu, a TextInputLayout over a MaterialAutoCompleteTextView; NSPopUpButton; a drop-down list combo box drawn as Fluent's on Windows; GtkDropDown; a <select> on the web); measured. The user's choice is reported with Selected"},
		{Name: "ProgressRing", Props: []PropDef{
			{Name: "Value", Type: TFloat, Doc: "done, from 0 to 1: the ring fills clockwise from the top, animating as it changes"},
			{Name: "Indeterminate", Type: TBool, Doc: "under way, how far unknown: the platform's indeterminate circular indicator (UIActivityIndicatorView, NSProgressIndicator's spinner, AdwSpinner; Material's and Fluent's turning arc)"},
		}, Doc: "a circular progress indicator (SwiftUI's circular ProgressView with a value, drawn in UIKit; Material's CircularProgressIndicator; NSProgressIndicator's determinate circle; Fluent's ProgressRing, drawn; drawn in GNOME's style on Linux; an SVG ring on the web); measured, the platform's size unless the style sizes it. Color is its fill (the accent by default). Screen readers read it as a progress indicator, with its percentage"},
		{Name: "Snackbar", Props: []PropDef{
			{Name: "Message", Type: TString},
			{Name: "Action", Type: TString, Doc: "its button's title (Undo); empty: none. Pressing it reports Action (0) and dismisses it"},
			{Name: "Duration", Type: TEnum, Enum: "SnackbarDuration", Doc: "how long it shows: the host lengthens it as the platform recommends for accessibility (Android's AccessibilityManager.getRecommendedTimeoutMillis, a screen reader on)"},
			{Name: "Window", Type: TInt, Doc: "the window it's shown on: the root's or a Window node's ID. A desktop host shows it at the bottom of that window; a phone's one window takes it and ignores it"},
		}, Doc: "a brief message at the bottom of the window, with an optional action (Material's Snackbar; AdwToast): Present shows it, Destroy dismisses it, animated. Its action reports Action; timing out or the user's swipe reports Dismissed. The core destroys it after either"},
		{Name: "Overlay", Props: []PropDef{
			{Name: "Root", Type: TInt, Doc: "the layout root whose layer it's in (a node ID): the root (the main window), a Window's, a Sheet's or a Popover's view. The host puts the overlay's view over everything else in that root's view (a presented sheet's own view controller, a Dialog's window), its frame in that root's coordinates"},
			{Name: "Anchor", Type: TInt, Doc: "the view it's placed next to (a node ID; 0: none, placed in the root): the host reports where that view is, in the root's coordinates, with AnchorFrame, when the overlay is made and whenever it changes (layout, a scroll of a view around it, a resize)"},
			{Name: "Modal", Type: TBool, Doc: "presses anywhere in the root reach only the overlay's views (its own view takes those that land on no child: OutsidePress), and screen readers see only it. Without Modal the overlay's own view takes no presses: they go through to what's under it, and one that lands outside its children is also reported as OutsidePress"},
		}, Doc: "a layer over a layout root (std/base's popups: a select's list, a menu, a dialog, a tooltip), laid out by the core at the root's size, its children placed by the core next to an anchor view: shown while it exists (made: added on top of the root's other overlays; Destroy: removed), never in its parent's view. Reports OutsidePress"},
		{Name: "Table", Props: []PropDef{
			{Name: "Columns", Type: TBytes, Doc: "its columns, in the app's order (a row's cells are in it): u32 count, per column a u32-length ID, a u32-length title (the header's), f32 width (points; 0: the host's default), f32 min width (0: the host's), f32 max width (0: none), u8 flags (1 resizable by the user, 2 sortable: a click on its header reports SortBy), u8 TextAlign of its cells and header. The host shows them in this order unless the user moved one (ColumnsMovable): it keeps the user's order and widths while the IDs it has stay, and reports them with ColumnLayout"},
			{Name: "Sort", Type: TBytes, Doc: "the sort shown: u32 count, per key u32 a column's index in Columns and u8 1 ascending, 0 descending, the first the primary: the host draws the primary's indicator in its header (NSTableView's sort indicator, the header's HDF_SORTUP and HDF_SORTDOWN, GtkColumnView's sorter's, aria-sort). The rows come sorted from the app: the host sorts nothing"},
			{Name: "SelectionMode", Type: TEnum, Enum: "SelectionMode", Doc: "how many rows the user selects: one (a click selects it), several (shift extends, the primary modifier toggles: the platform's own), or none (a click selects nothing; Open still comes)"},
			{Name: "Selection", Type: TBytes, Doc: "the rows selected (as ListUpdate's items' indices): u32 count, per run u32 its first row and u32 its length, in order. Set from code, the host selects them (and none else) without reporting it; the user's changes are reported with RowsSelected"},
			{Name: "RowHeight", Type: TFloat, Doc: "every row's height in points: the core sends the platform's (24 on a Mac, 32 on Windows and the web, 34 on Linux) unless the app sets one; a row's views are laid out at it"},
			{Name: "ColumnsMovable", Type: TBool, Doc: "the user can drag a column's header to another place (NSTableView's allowsColumnReordering, LVS_EX_HEADERDRAGDROP, GtkColumnView's reorderable, the web's dragged header): reported with ColumnLayout"},
		}, Doc: "a table of rows and columns, the platform's own on the desktop and the web (NSTableView, a ListView in report view with owner data, a GtkColumnView, a <table> with the grid role): its rows are a List's, bound through ListCount, ListBind and ListUnbind into cells the host makes (a row each, not a cell per column), their IDs in ListUpdate; a row's plain text comes as the cell's RowData, its views (a view per column, in Columns' order) as the cell's children, each laid out by the core at its column's place and width as shown (ColumnLayout's: x from the row's left) and at RowHeight. A right click on a row selects it, as the platform does, and shows the cell's Menu. Phones get a List instead: the core sends no Table there"},
		{Name: "Outline", Props: []PropDef{
			{Name: "Levels", Type: TBytes, Doc: "the shown rows' places in the tree, as ListUpdate's IDs (sent before it, in the same batch, when either changes): u32 count, then per row u16 depth (0: a root) and u8 flags (1 it can expand: a disclosure; 2 expanded: its children are the rows after it one level deeper). The core says what's expanded: the host's tree (NSOutlineView, a TreeView, a GtkTreeListModel, the web's role=tree) expands and collapses only as Levels says, and reports the user's expanding and collapsing with Expand"},
			{Name: "SelectionMode", Type: TEnum, Enum: "SelectionMode", Doc: "as a Table's"},
			{Name: "Selection", Type: TBytes, Doc: "as a Table's: the shown rows selected"},
			{Name: "RowHeight", Type: TFloat, Doc: "as a Table's"},
		}, Doc: "a tree of rows (a sidebar's folders, a file tree): the rows shown (the roots, and the children of each expanded row, depth first) are a List's, bound through ListBind into cells the host makes, each with its RowData (its text and symbol) or its views (laid out by the core at the row's width less its indent: the host draws its disclosure and the depth's indentation, and tells the core the room they take with RowInset). Arrow keys move the selection, right and left expand and collapse (the platform's own). Phones get a List instead, of indented rows with a disclosure the core makes"},
		{Name: "Chip", Props: []PropDef{
			{Name: "Title", Type: TString},
			{Name: "Icon", Type: TString, Doc: "a symbol (Symbol.Name) before the title: an assist chip's (a selected filter chip's checkmark takes its place, as Material's does)"},
			{Name: "Filter", Type: TBool, Doc: "a filter chip: pressing it toggles Selected, reported with Toggled (not Press); selected, it shows Material's checkmark and its selected look (iOS: tinted; the desktops and the web: their toggled button's). Screen readers read it as a toggle button, on or off. Sent before it's inserted"},
			{Name: "Selected", Type: TBool, Doc: "a filter chip's state"},
			{Name: "Removable", Type: TBool, Doc: "an input chip (an entered item: a recipient, a tag): a remove button at its end (Material's close icon, an x in a circle); it, Delete or Backspace while the chip has the keyboard's focus, and a screen reader's remove action report Remove. The button is named with the platform's word (Material's close icon description; Asuka's word remove elsewhere) and the title. Sent before it's inserted"},
		}, Doc: "a compact element that's an action (an assist chip with an Icon; a suggestion chip without), a choice (Filter) or an entered item (Removable): Material 3's Chip on Android; iOS has none, so a UIButton in the capsule style (gray, tinted while selected); a recessed NSButton on macOS; drawn as Fluent's toggle button, pill shaped, on Windows; a GtkButton or GtkToggleButton in libadwaita's pill style on Linux; a <button> (aria-pressed for a filter chip) on the web. Measured. Press reports an action chip's press"},
		{Name: "DateRangePicker", Props: []PropDef{
			{Name: "Start", Type: TInt, Doc: "the first day chosen: an instant in it, in Unix milliseconds (0: none chosen)"},
			{Name: "End", Type: TInt, Doc: "the last day chosen, as Start (never before it; 0: none)"},
			{Name: "Min", Type: TInt, Doc: "the earliest day the user can choose, as Start (0: none)"},
			{Name: "Max", Type: TInt, Doc: "the latest day the user can choose (0: none)"},
			{Name: "Inline", Type: TBool, Doc: "a calendar in place, the range marked on it (UICalendarView, NSDatePicker's graphical range, a month calendar's multiple selection, GtkCalendar), not a button or fields opening one; sent before it's inserted"},
		}, Doc: "a range of days, chosen the platform's way, in the device's time zone and calendar: two compact UIDatePickers (the start and the end), or an inline UICalendarView, on iOS; a button showing the range that opens Material's date range picker on Android; two NSDatePickers, or NSDatePicker's graphical calendar in its range mode, on macOS; two date pickers (SysDateTimePick32), or a month calendar (MCS_MULTISELECT), on Windows; a button opening a popover of GtkCalendar, the range's days marked, on Linux; two <input type=date> on the web. A host whose control can't show none shows today while Start is 0. Measured. The user's choice is reported with RangeChanged, once both its ends are chosen"},
		{Name: "Disclosure", Props: []PropDef{
			{Name: "Title", Type: TString},
			{Name: "Expanded", Type: TBool},
		}, Doc: "a disclosure's header (SwiftUI's DisclosureGroup, an expander): its title and the platform's indicator, which turns as it expands (iOS: the title and a chevron at the end, in a row a list's height; Android: a Material list item's row, an expand icon at the end; macOS: NSButton's disclosure triangle before the title; Windows: drawn as WinUI's Expander header, a chevron at the end; Linux: a GtkExpander without a child, its arrow before its label; the web: <details> and its <summary>). Measured, as wide as it's laid out. Pressing it (Space or Return with the keyboard's focus) reports Toggled, its new state: the host shows it at once, and the core shows or hides the content under it (views of the core's, not the header's children). Screen readers read it as a button, expanded or collapsed"},
	},
	Events: []EventDef{
		{Name: "Press", Payload: PNone},
		{Name: "LongPress", Payload: PNone},
		{Name: "TextChanged", Payload: PString},
		{Name: "Submit", Payload: PNone},
		{Name: "Focus", Payload: PNone},
		{Name: "Blur", Payload: PNone},
		{Name: "Toggled", Payload: PBool},
		{Name: "ValueChanged", Payload: PFloat},
		{Name: "Scrolled", Payload: PPoint, Doc: "a Scroll's or List's content offset, in points from its content's top left, as it scrolls"},
		{Name: "Environment", Payload: PEnvironment, Doc: "sent for the root; the ID is the root's"},
		{Name: "Lifecycle", Payload: PInt, Doc: "a Lifecycle value"},
		{Name: "Popped", Payload: PInt, Doc: "the user popped a Stack's top screen (its ID)"},
		{Name: "Selected", Payload: PInt, Doc: "the user selected a tab or a segment (its index), or dragged a Sheet to one of its Detents (its index), where it settled"},
		{Name: "Action", Payload: PInt, Doc: "a menu item, alert button or bar button (its index)"},
		{Name: "Dismissed", Payload: PNone},
		{Name: "Refresh", Payload: PNone, Doc: "the user pulled to refresh"},
		{Name: "Pan", Payload: PGesture},
		{Name: "Pinch", Payload: PGesture},
		{Name: "Rotate", Payload: PGesture, Doc: "two fingers turning: Rotation is the angle since they began"},
		{Name: "Swipe", Payload: PInt, Doc: "a SwipeDirection bit"},
		{Name: "Loaded", Payload: PPoint, Doc: "an image loaded: its natural size"},
		{Name: "Failed", Payload: PString},
		{Name: "Native", Payload: PBytes, Doc: "a native view's event: string name, u32 count, then named values as in Native's Prop"},
		{Name: "Link", Payload: PString, Doc: "a rich text's link was tapped (its URL)"},
		{Name: "A11yAction", Payload: PInt, Doc: "a screen reader took one of the view's A11yActions (its index)"},
		{Name: "Adjust", Payload: PInt, Doc: "a screen reader adjusted the view: 1 up, -1 down"},
		{Name: "Ended", Payload: PNone, Doc: "a Video played to its end"},
		{Name: "Navigated", Payload: PString, Doc: "a WebView loaded a page (its URL)"},
		{Name: "Message", Payload: PString, Doc: "a WebView's page posted a message: window.asuka.postMessage(text)"},
		{Name: "IncomingURL", Payload: PString, Doc: "the app was opened with a URL (its scheme, or a universal or app link), at launch or since; to the root"},
		{Name: "FontLoaded", Payload: PString, Doc: "a font a FontFamily named by URL (under asuka dev) loaded, to the root: text in it is measured again"},
		{Name: "Frame", Payload: PFloat, Doc: "a frame the display draws (vsync), while Frames is on: its time in seconds (monotonic); to the root"},
		{Name: "Result", Payload: PBytes, Doc: "a Call's answer, to the root: u32 call id, u8 ok, then the result's bytes (an error's message when not ok)"},
		{Name: "ColorChanged", Payload: PInt, Doc: "the user chose a ColorPicker's color: a Color (RGBA)"},
		{Name: "WebState", Payload: PBytes, Doc: "a WebView's page changed: string URL, string title, u8 flags (1 loading, 2 can go back, 4 can go forward), f32 progress (0 to 1)"},
		{Name: "Request", Payload: PString, Doc: "a WebView's page made a request (its URL), with Requests"},
		{Name: "Download", Payload: PBytes, Doc: "a WebView's page led to a file it can't show: string URL, string MIME type, string file name, i64 size (-1: unknown)"},
		{Name: "NewWindow", Payload: PString, Doc: "a WebView's page would open a page in a new window (its URL)"},
		{Name: "Shared", Payload: PBytes, Doc: "another app shared with the app from its share sheet (iOS's share extension, Android's ACTION_SEND and ACTION_SEND_MULTIPLE, with asuka.toml's shareTarget), at launch or since; to the root: u32 count, then per item u8 ShareKind, string text (a text, a link's URL), string path (a file: the app's copy), string name (the file's name where it came from), string MIME type, i64 size (-1: unknown)"},
		{Name: "Pressed", Payload: PBool, Doc: "the view is pressed (true): a finger, or the mouse's primary button, went down on it (a moment later in a scrolling container, as the platform's own views are, so a scroll doesn't show it); or isn't any more (false): it lifted, moved off the view (back on, it's pressed again), or a scroll, another gesture, a long press or a drag took the touch. Listened for (or Hover), the host leaves off its own pressed and hover looks (Android's ripple, Windows' fills): the app draws them"},
		{Name: "Hover", Payload: PBool, Doc: "a pointer (a mouse, a trackpad, an iPad's pointer, a hovering pencil or stylus) came over the view (true) or left it (false); it stays over while on the view's children, as CSS's :hover does"},
		{Name: "DragOver", Payload: PGesture, Doc: "a drag the view takes (DropAccept) came over it (Began), moved over it (Changed), or left it, ended or was dropped on it (Cancelled); X and Y are its place in the view"},
		{Name: "Drop", Payload: PBytes, Doc: "a drag the view takes was dropped on it: f32 x, y (its place in the view), u32 the view it was dragged from (0: another app's), u8 flags (1: its files are the app's own copies, in its caches), then its items as in Shared (none for a drag from the app: the core has them). Sent once the items are loaded and their files copied, which may be after DragOver's Cancelled"},
		{Name: "SelectionChanged", Payload: PBytes, Doc: "a TextField's cursor or selection moved (the user's, or the text changing): u32 start, u32 end, in UTF-16 code units"},
		{Name: "RichChanged", Payload: PBytes, Doc: "a Rich TextField's styled text changed (the user typed, or formatted it): as its Rich prop"},
		{Name: "Formats", Payload: PBytes, Doc: "the styles where a Rich TextField's cursor is (what's typed next) or that all its selection has: u8 TextFormat bits (1 bold, 2 italic, 4 underline, 8 strikethrough, 16 monospaced), then the link (u32-length string; empty: none); as they change"},
		{Name: "Pasted", Payload: PBytes, Doc: "content of a TextField's PasteTypes was pasted or put in by the keyboard: its items as Shared's (files are the app's own copies, in its caches)"},
		{Name: "RowSelected", Payload: PBool, Doc: "the user selected (true) or deselected (false) a selecting List's row; to its cell"},
		{Name: "RowSelectBegin", Payload: PNone, Doc: "the user began selecting rows at this one, the list not selecting: a two-finger pan over rows (iOS), a long press (Android); to its cell"},
		{Name: "RowInset", Payload: PPoint, Doc: "a List's rows' content is narrower than the core lays it out by X points at the leading edge and Y at the trailing (a selection control's room); to the list. The core lays its rows out again"},
		{Name: "Dragging", Payload: PInt, Doc: "the view's drag (DragItems): a DragPhase. Began as it lifts, then Dropped (a target took it, the app's or another app's) or Cancelled"},
		{Name: "Back", Payload: PNone, Doc: "the user went back from a Screen, Sheet or the root with InterceptBack, which the host didn't do"},
		{Name: "Paged", Payload: PInt, Doc: "a Paging Scroll's swipe is settling on a page: its index from the content's physical start (left or top), page = offset / the scroll's size"},
		{Name: "WindowState", Payload: PBytes, Doc: "a window's state changed (the user's doing or the app's), to its Window node or, for the main window, the root, while the core listens (and once as it starts listening): f32 x, y (its frame's top left on the screen, in points from the main display's; 0, 0 where the host can't tell, as on Wayland), f32 width, height (its content's size, in points), u8 WindowStateFlags bits (1 visible, 2 focused, 4 minimized, 8 maximized, 16 full screen, 32 always on top, 64 click-through)"},
		{Name: "CloseRequest", Payload: PNone, Doc: "the user asked to close a window (its close button, a shortcut, the taskbar's or Dock's menu) while the core listens for this on its Window node or, for the main window, the root: the window stays open, and the core closes it (a Window: Destroy; the main window: WindowAction Close) if the app lets it"},
		{Name: "Key", Payload: PInt, Doc: "a key of the view's Keys went down, or repeated, while the keyboard's focus was in it: its index"},
		{Name: "FieldChanged", Payload: PBytes, Doc: "the user changed the text of an Alert's field (ops.AppendFieldChanged, ops.DecodeFieldChanged): u32 the field's index, then a string, its text"},
		{Name: "Location", Payload: PBytes, Doc: "the user went back or forward in the browser's history to an entry a Router made, or one a Window's router left (ops.AppendLocationEvent): u32-length href (the app's path and query, /chat/7?tab=info), u32-length state (the router's, as its Location command sent it; empty: none, build it from the href); to the root, or the Window node"},
		{Name: "Animated", Payload: PNone, Doc: "an Image that loaded (after its Loaded) has frames to play: an animated GIF, APNG, WebP, AVIF or HEIF sequence"},
		{Name: "SecondInstance", Payload: PBytes, Doc: "the app was started again while it runs (desktop: an app runs once), to the root: u32 count, then that launch's arguments (u32-length strings), then its working directory (a u32-length string). The host has brought the app to the front, and reports the files and URLs among the arguments as it does a launch's too"},
		{Name: "FocusChange", Payload: PInt, Doc: "a Focusable view took the keyboard's focus or lost it: 0 lost it, 1 took it from a pointer's press or the app (focus()), 2 took it from the keyboard (Tab, an arrow key, focus() right after a key: CSS's :focus-visible heuristics, what the host's own controls show a focus ring for)"},
		{Name: "KeyText", Payload: PString, Doc: "text typed while a Focusable view has the keyboard's focus that no key of its Keys (or a view's around it) took, and that isn't Enter or Space pressing it: a listbox's or menu's typeahead. Listened for"},
		{Name: "OutsidePress", Payload: PPoint, Doc: "a press began (a finger, a pen, a mouse's button) in the Overlay's root but outside every view of the overlay: where, in the root's coordinates. To the Overlay"},
		{Name: "AnchorFrame", Payload: PBytes, Doc: "where an Overlay's Anchor is, in the Overlay's root's coordinates (ops.AppendAnchorFrame): f32 x, y, width, height, then u8 1 while any of it is visible (not scrolled or clipped out of view by a view around it, not hidden, in the window), 0 otherwise. To the Overlay: once it's made, and again each time it changes"},
		{Name: "PressPoint", Payload: PPoint, Doc: "where a press began on the view, in points from its top left: sent just before Pressed (true), when listened for (a slider's track jumps to it)"},
		{Name: "DevErrorAction", Payload: PInt, Doc: "the user pressed a button of the overlay DevError shows: a DevErrorAction (Dismiss, Reload); to the root. The overlay stays until DevErrorClear"},
		{Name: "VideoState", Payload: PBytes, Doc: "a Video's playback changed (ops.AppendVideoState): u8 VideoStateFlags bits (1 ready: its source loaded and can play; 2 playing: it plays, or would but for buffering; 4 buffering; 8 ended; 16 in picture in picture; 32 full screen), f64 the time (seconds from the start), f64 the duration (seconds; NaN: not known yet, +Inf: a live stream), f32 the rate chosen (1 normal; kept while paused: AVPlayer's defaultRate), f32 width, height (the natural size, 0 while not known or for sound alone). Sent as any of it changes but the time, which goes with the rest, after a seek, and with TimeInterval every so often while it plays"},
		{Name: "VideoTracks", Payload: PBytes, Doc: "a Video's subtitle and audio tracks (ops.AppendVideoTracks), as they're known and as they or the choice of them change: u32 count, then per track u8 kind (0 subtitle, 1 audio), u8 1 if it's the one chosen, u32-length id (the platform's, stable while the source is), u32-length label (as the platform's menu shows it), u32-length language (BCP 47; empty: not known)"},
		{Name: "DoubleTap", Payload: PPoint, Doc: "two taps (or clicks) in quick succession on the view, within the system's double-tap time and distance: where the second fell, in points from its top left. With Press listened for too, a tap's Press waits until a second tap can't come (UIKit's require(toFail:), Android's onSingleTapConfirmed, the system's double-click time on desktops), and a double tap sends no Press"},
		{Name: "HoverMove", Payload: PPoint, Doc: "a pointer moved over the view or its children: where it is, in points from the view's top left; it comes after Hover (true), and none after Hover (false)"},
		{Name: "Zoomed", Payload: PFloat, Doc: "a zoomable Scroll's zoom scale as the user changes it (a pinch, a double tap; ctrl or ⌘ and the wheel), as it goes, and where it settles (back within MinZoom and MaxZoom). ZoomTo's zoom isn't reported"},
		{Name: "Moved", Payload: PPoint, Doc: "the user moved a row of a List with Reorder (a drag dropped, or a screen reader's move action): X its item's index before, Y the index it's at now (among all the items, as ListUpdate's IDs). The host has moved it already, and keeps its IDs in the new order: a ListUpdate in that order changes nothing; the core sends one in the old order when the app doesn't take the move"},
		{Name: "SheetHeight", Payload: PFloat, Doc: "a Sheet's height on the screen, in points from its window's bottom edge to the sheet's top edge (the bottom safe area in it), as it changes: as it opens and closes, as the user drags it and it settles, as it moves to a Detent set; frame by frame while it moves. Listened for"},
		{Name: "SortBy", Payload: PInt, Doc: "the user clicked a sortable column's header (its index in Columns) of a Table: the core works out the new sort (that column first, ascending, or the other way when it was first already) and sends Sort"},
		{Name: "ColumnLayout", Payload: PBytes, Doc: "a Table's columns as shown, once they're first laid out and after the user resized or moved one: u32 count, per column (in the order shown, from the start) u32 its index in Columns and f32 its width in points"},
		{Name: "RowsSelected", Payload: PBytes, Doc: "the user changed a Table's or Outline's selection: the rows selected now, as Selection's runs"},
		{Name: "Open", Payload: PInt, Doc: "the user opened a Table's or Outline's row (its index): a double click, Enter or Return"},
		{Name: "Expand", Payload: PPoint, Doc: "the user expanded (Y 1) or collapsed (Y 0) an Outline's row, X its index (a click on its disclosure, the right or left arrow, a double click where the platform does): the host shows it as Levels says, which comes with the children once the app has them"},
		{Name: "Undo", Payload: PInt, Doc: "sent to the root: the user asked to undo (0) or redo (1) the app's last change (Edit > Undo or Redo, ⌘Z, Ctrl+Z, Ctrl+Shift+Z or Ctrl+Y, a shake or three fingers on iOS), where no text field took it (a field being edited undoes its own typing)"},
		{Name: "RestoreWindow", Payload: PString, Doc: "sent to the root: the system brought back a window the user had left open (an iPad's scene, restored as the app launches), which a Window with this state key showed (its Config's): the core opens the app's Window with that key, if one is closed, as its show() does (its open told true), and the host shows it in that window. A host that sees no Window with the key Present during the event closes the window it brought back"},
		{Name: "Remove", Payload: PNone, Doc: "the user asked to remove a Removable Chip: its remove button, Delete or Backspace with the keyboard's focus, a screen reader's remove action"},
		{Name: "RangeChanged", Payload: PPoint, Doc: "the user chose a DateRangePicker's range: X its first day's start, Y its last day's (local midnight, in Unix milliseconds; Y is never before X). Sent once both ends are chosen (a calendar's second tap, Material's dialog's Save; a start chosen after the end moves the end to it)"},
		{Name: "Suggestion", Payload: PInt, Doc: "the user chose one of a TextField's Suggestions: its index in them as last set. The field shows its text already; the host doesn't report it with TextChanged"},
	},
	Commands: []CommandDef{
		{Name: "Focus"},
		{Name: "Blur"},
		{Name: "ListUpdate", Doc: "args: u32 count, then count i64 item IDs in order; then u32 section count (0, or the args ending there: one section, without a header), per section u32 the index of its first item and i64 its ID (stable, as an item's). Sections are in order; the first starts at 0"},
		{Name: "Present", Doc: "show a Sheet or Alert"},
		{Name: "Haptic", Doc: "args: u8 Haptic; sent to the root"},
		{Name: "AnimateBegin", Doc: "args: f32 duration (seconds), u8 AnimationCurve, i32 repeat (times more; -1: forever), u8 autoreverses, f32 delay (seconds), f32 a spring's damping ratio (1: no overshoot), f32 a spring's initial velocity (the change's fraction per second); sent to the root: the frames and visual props up to AnimateEnd animate. A repeating animation stops when its prop is set again"},
		{Name: "AnimateEnd"},
		{Name: "OpenURL", Doc: "args: the URL; sent to the root: the system opens it (a browser, another app)"},
		{Name: "Call", Doc: "args: u32 call id, string module, string method, then the call's bytes; sent to the root: the host runs the module's method (its own, or one an app registers) and answers with Result"},
		{Name: "Copy", Doc: "args: the text; sent to the root: it's put on the clipboard"},
		{Name: "Play", Doc: "sent to a Video"},
		{Name: "Pause", Doc: "sent to a Video"},
		{Name: "Seek", Doc: "args: f64 seconds from the start; sent to a Video"},
		{Name: "Eval", Doc: "args: JavaScript; sent to a WebView: run in its page"},
		{Name: "Frames", Doc: "args: u8 on; sent to the root: the host sends Frame at each vsync (CADisplayLink, Choreographer) while it's on"},
		{Name: "Announce", Doc: "args: the text; sent to the root: a screen reader, if one is on, reads it out"},
		{Name: "Share", Doc: "args: the text (a URL is shared as one); sent to the root: the system's share sheet"},
		{Name: "ScrollTo", Doc: "args: u32 item index, u8 animated; sent to a List: it scrolls the item into view"},
		{Name: "ScrollToOffset", Doc: "args: f32 x, f32 y (points from the content's top left; clamped, so a large one is the end), u8 animated; sent to a Scroll or List"},
		{Name: "Accent", Doc: "args: u64 Color (0: the platform's), u8 flags (1: on Android, the wallpaper's colors where the system has them); sent to the root when it mounts: the app's accent color, which the platform's controls and Accent take (iOS: the tint color; Android: a Material 3 color scheme made from it)"},
		{Name: "WebNavigate", Doc: "args: u8 0 back, 1 forward, 2 reload, 3 stop; sent to a WebView"},
		{Name: "MenuBar", Doc: "args: the app's menus (desktop): u32 count, per menu a u32-length title and its items, a menu (ops/menu.go): u32 count, per item u8 flags (1 separator, 2 disabled, 4 checked, 8 destructive, 16 submenu), a u32-length title, a u32-length key (a character, or enter, escape, tab, space, delete, backspace, up, down, left, right, home, end, pageup, pagedown, f1-f12; empty: no shortcut), u8 modifiers (1 primary: ⌘ on macOS, Ctrl on Windows; 2 shift; 4 alt, a Mac's option; 8 control) and u8 MenuRole (1 quit: the host quits the app; 2 close: the host closes the window in use, as its close button does; 3 open recent: a Mac's host puts its own Open Recent submenu there, the others the item's submenu; 4 undo, 5 redo: the app's undo stack's, which UndoState enables and names, the host's own shortcut where the item has none, a text field being edited undoing its own typing instead; a Mac's host, whose Edit menu has its own, leaves them out), then with flag 16 its submenu, a menu; sent to the root, again when they change: the host shows them with its own (a Mac's app, Edit and Window menus), and reports a chosen item, or its shortcut, with Action on the root carrying the item's index among all the menus' items, depth first (a submenu's items after the item that opens it; separators and submenus count)"},
		{Name: "WindowOptions", Doc: "args: the main window's options (ops.WindowConfig, ops.AppendWindowConfig): f32 width, height, min width, min height, max width, max height (its content's, in points; 0: the host's, or no most), f32 x, y (its frame's top left on the screen, points from the main display's; with WindowPositioned), u32 WindowFlags (1 not resizable, 2 no minimize, 4 no maximize, 8 no close, 16 always on top, 32 hidden, 64 skip the taskbar, 128 centered, 256 positioned, 512 transparent, 1024 maximized, 2048 full screen, 4096 child of its parent, 8192 modal to its parent, 16384 a panel: floating, non-activating, on every Space, 32768 a flyout: frameless, hanging from its Flyout prop's anchor, closed as it loses the keyboard, 65536 sized to its content: WindowAction Fit sizes it, 131072 click-through: the mouse goes to what's behind it, 262144 shows the app's menu bar as the main window does: Windows' menu bar, Linux's main menu, 524288 none: the app has no main window, its app block showing nothing outside its Windows (sent with hidden): the host never shows the root's window, reopening the app doesn't, and with no window left the app ends unless it keeps running), u8 TitleBar, u64 background Color (0: the platform's), u32 parent (a Window's: the Window node or root it belongs to; 0: none), u32-length state key (where the host remembers its place; empty: not remembered, but the main window's is \"main\" then), then the title (rest of the args; empty: the app's name); sent to the root when it mounts (by an app without a main window too; again, with the host's options, when one reloads with a main window)"},
		{Name: "WindowTitle", Doc: "args: the title (empty: the app's name); sent to the root when the main window's changes (desktop; mobile hosts have none)"},
		{Name: "ColorScheme", Doc: "args: u8 ColorScheme; sent to the root: the app shows light or dark whatever the system's setting, or follows it again (iOS: the windows' overrideUserInterfaceStyle; Android: AppCompat's night mode)"},
		{Name: "Locale", Doc: "args: u8 flags (1: right to left), then the BCP 47 tag of the language the app shows; sent to the root as it mounts (before any view is made, after Accent) and when it changes. The host mirrors what it draws itself (navigation, transitions, a list's swipes), its views' natural text alignment, and its own words in that language where the platform lets it"},
		{Name: "SaveLocale", Doc: "args: the BCP 47 tag of the language the app chose (ui.SetLocale), empty to follow the user's languages again; sent to the root. The host keeps it across launches where the system does (iOS's and macOS's AppleLanguages of the app's defaults, which Settings shows; Android 13's LocaleManager) or itself (Android before 13, Windows), and from then on reports it first in the environment's Languages"},
		{Name: "Format", Doc: "args: u8 TextFormat bits (as Formats'), u8 0 off, 1 on, 2 toggle (on unless all the selection has them); sent to a Rich TextField: the selection takes the styles, or, at the cursor, what's typed next. Reported with RichChanged and Formats"},
		{Name: "SetLink", Doc: "args: the URL (empty: none); sent to a Rich TextField: its selection links there (at the cursor, the link around it). Reported with RichChanged and Formats"},
		{Name: "InsertText", Doc: "args: the text; sent to a TextField: it replaces the selection (or goes in at the cursor) as if typed, undoably, and is reported with TextChanged and SelectionChanged"},
		{Name: "ShareClose", Doc: "args: u8 how (0 done, 1 cancelled, 2 open the app with what was shared); sent to a share sheet's root (app.ShareSheet): it closes"},
		{Name: "A11yFocus", Doc: "sent to a view: a screen reader, if one is on, moves its focus there (UIAccessibility's screenChanged with the view; Android's ACTION_ACCESSIBILITY_FOCUS)"},
		{Name: "BackExit", Doc: "sent to the root: the app's OnBack handlers let the user's back go on from the root, so the host does what the system would have (Android's back: the activity finishes or goes to the background)"},
		{Name: "Replace", Doc: "sent to a Stack: its screens destroyed after it, and the screen inserted next (its new first), change at once, with no pop or push: a SplitView's destination changing"},
		{Name: "WindowAction", Doc: "args: u8 WindowAction, then for Size and Fit f32 width, height (its content's, points; Fit: what its content measures, for a window sized to it, which a flyout is placed again at and a panel grows down from its top at) and for Position f32 x, y (its frame's top left, points from the main display's top left); sent to a Window node or, for the main window, the root (desktop and the web; mobile hosts have none)"},
		{Name: "Location", Doc: "args (ops.AppendLocation): u8 LocationAction, i32 delta (Back: how many entries back, negative), u32-length href (the app's path and query, /chat/7?tab=info), u32-length state (the router's navigation state, which it reads back), u32-length window key (its StateKey, main for the main window unless it names another; empty: none); sent to the root (the main window) or a Window node as a Router's screens change: the web shows the href in the address bar and keeps the state in the history entry (Push a new entry, Replace this one's, Back to an earlier one, Forward to the one the user left: a back the app refused); a desktop host keeps the last one with where the window was, and gives it back as the window opens again (host.Locator); a phone ignores it"},
		{Name: "Quit", Doc: "args: u8 flags (1 relaunch: the app starts again, with the same arguments, once this process has ended); sent to the root: the desktop host quits the app as the user's Quit does, asking the app first (asuka_quit_request, which may cancel it, and the relaunch with it), then closing its windows; phones and the web, whose apps don't quit themselves, ignore it"},
		{Name: "DevError", Doc: "args (ops.AppendDevError): u8 DevErrorFlags bits (1 reload: the overlay offers Reload; 2 a build that failed, not an error of the app's), u32-length title, u32-length message, u32-length source (lines of the app's source around where it went wrong, with their numbers: monospaced; empty: none), u32-length details (the stack, or the build's other errors: monospaced; empty: none); sent to the root, only under asuka dev: the host shows an error overlay over everything in the main window (its screens, sheets, alerts and popovers), in its own views, not the app's: the title, the message, the source and the details (the text selectable, scrolling when long), and Dismiss and, with flag 1, Reload, which report DevErrorAction. Sent again while it shows, the overlay shows the new one"},
		{Name: "DevErrorClear", Doc: "sent to the root: the host removes the overlay DevError shows (the error was dismissed or fixed, the app reloaded, or the root is about to go)"},
		{Name: "DevHighlight", Doc: "args: f32 x, y, width, height (a rect in the view's coordinates, points from its top left: the view's own bounds, or a part of it that a view without a native view of its own takes); sent to a view, only under asuka dev, as its inspector selects a view: the host shows a highlight over that rect (a translucent fill and an outline, in front of everything in the view's window, not taking any touch or click), and removes the one it showed before"},
		{Name: "DevHighlightClear", Doc: "sent to the root: the host removes the highlight DevHighlight shows"},
		{Name: "DevPerf", Doc: "args: the overlay's text, UTF-8 (lines separated by \\n; empty: none); sent to the root, only under asuka dev, while its performance overlay is on, as its numbers change (twice a second): the host shows the text in a small box of its own views over the top end corner of the main window's safe area (monospaced, light on a translucent dark background, in front of everything, its screens, sheets and alerts, not taking any touch or click, not read by a screen reader), replacing what it showed; empty, it removes the box"},
		{Name: "DevFontScale", Doc: "args: f32 the text size, as a multiple of the default (0: the user's again); sent to the root, only under asuka dev, as it shows a preview whose fontScale says one, and with 0 as it stops: the host shows the app's text as if the user's text size were it (iOS: the windows' preferred content size category nearest it; Android: the configuration's font scale; macOS, Windows, Linux and the web: their fonts scaled by it), and reports it as the Environment's FontScale, so the core measures the text again"},
		{Name: "VideoAction", Doc: "args: u8 VideoAction; sent to a Video: it goes into picture in picture (with PictureInPicture) or out, full screen (the platform's player's) or out; reported with VideoState"},
		{Name: "ZoomTo", Doc: "args: f32 scale (within MinZoom and MaxZoom: the core clamps it), u8 animated; sent to a zoomable Scroll as the flush ends (as ScrollToOffset): it zooms its content to the scale around the middle of what it shows. Not reported with Zoomed"},
		{Name: "UndoState", Doc: "args: u8 flags (1 something to undo, 2 something to redo), u32-length undo name, u32-length redo name (what the change was: Rename; empty: none); sent to the root as the app's undo stack changes (once it's used): the host's Edit > Undo and Redo, and the MenuBar's items of those roles, are enabled while there's something to undo or redo and say what (\"Undo Rename\", in the host's words), unless a text field being edited has its own"},
	},
	Enums: []EnumDef{
		{Name: "Role", Values: []string{"None", "Button", "Header", "Image", "Link", "Text", "Search", "Checkbox", "Radio", "RadioGroup", "Switch", "Tab", "TabList", "TabPanel", "Slider", "SpinButton", "ProgressBar", "Meter", "Menu", "MenuBar", "MenuItem", "MenuItemCheckbox", "MenuItemRadio", "Listbox", "Option", "ComboBox", "Dialog", "AlertDialog", "Tooltip", "Group", "Separator", "Toolbar", "Status"}},
		{Name: "A11yChecked", Values: []string{"None", "Unchecked", "Checked", "Mixed"}},
		{Name: "A11yExpanded", Values: []string{"None", "Collapsed", "Expanded"}},
		{Name: "Side", Values: []string{"Bottom", "Top", "Start", "End", "Center"}},
		{Name: "DismissReason", Values: []string{"OutsidePress", "Escape", "Back", "FocusOut", "AnchorHidden"}},
		{Name: "TextStyle", Values: []string{"Default", "LargeTitle", "Title", "Title2", "Title3", "Headline", "Subheadline", "Body", "Callout", "Footnote", "Caption", "Caption2"}},
		{Name: "FontWeight", Values: []string{"Default", "Ultralight", "Thin", "Light", "Regular", "Medium", "Semibold", "Bold", "Heavy", "Black"}},
		{Name: "TextAlign", Values: []string{"Start", "Center", "End", "Justify"}},
		{Name: "Truncation", Values: []string{"Tail", "Head", "Middle", "Clip"}},
		{Name: "BorderStyle", Values: []string{"Solid", "Dashed", "Dotted"}},
		{Name: "GradientKind", Values: []string{"Linear", "Radial", "Conic"}},
		{Name: "LayoutDirection", Values: []string{"Inherit", "LeftToRight", "RightToLeft"}},
		{Name: "ButtonVariant", Values: []string{"Plain", "Filled", "Tinted", "Gray", "Bordered", "Glass", "GlassProminent"}},
		{Name: "Keyboard", Values: []string{"Default", "Number", "Decimal", "Email", "URL", "Phone"}},
		{Name: "ReturnKey", Values: []string{"Default", "Done", "Go", "Next", "Search", "Send"}},
		{Name: "Autocapitalize", Values: []string{"Sentences", "None", "Words", "Characters"}},
		{Name: "Autocorrect", Values: []string{"Default", "Yes", "No"}},
		{Name: "Lifecycle", Values: []string{"Foreground", "Background", "MemoryWarning"}},
		{Name: "AlertStyle", Values: []string{"Alert", "ActionSheet"}},
		{Name: "AlertButtonRole", Values: []string{"Default", "Cancel", "Destructive"}},
		{Name: "MenuTrigger", Values: []string{"Tap", "LongPress"}},
		{Name: "Haptic", Values: []string{"Selection", "Light", "Medium", "Heavy", "Success", "Warning", "Error"}},
		{Name: "ImageMode", Values: []string{"Fit", "Fill", "Stretch", "Center"}},
		{Name: "ListAppearance", Values: []string{"Plain", "InsetGrouped", "Bare"}},
		{Name: "DateMode", Values: []string{"Date", "Time", "DateTime"}},
		{Name: "Material", Values: []string{"None", "UltraThin", "Thin", "Regular", "Thick", "Bar"}},
		{Name: "GestureState", Values: []string{"Began", "Changed", "Ended", "Cancelled"}},
		{Name: "PathOp", Values: []string{"End", "Move", "Line", "Quad", "Cubic", "Close", "Rect", "RoundedRect", "Ellipse", "Arc"}},
		{Name: "LineCap", Values: []string{"Butt", "Round", "Square"}},
		{Name: "LineJoin", Values: []string{"Miter", "Round", "Bevel"}},
		{Name: "CanvasOp", Values: []string{"End", "Save", "Restore", "Translate", "Scale", "Rotate", "Alpha", "Clip", "Fill", "Stroke", "Gradient", "Text", "Transform", "FillRule", "RadialGradient", "StrokeGradient"}},
		{Name: "AnimationCurve", Values: []string{"EaseInOut", "Linear", "EaseIn", "EaseOut", "Spring"}},
		{Name: "ColorScheme", Values: []string{"System", "Light", "Dark"}},
		{Name: "SemanticColor", Values: []string{"None", "Label", "SecondaryLabel", "TertiaryLabel", "Background", "SecondaryBackground", "GroupedBackground", "Separator", "Accent", "Red", "Orange", "Yellow", "Green", "Blue", "Purple", "Pink", "Gray", "Clear", "SecondaryGroupedBackground", "OnAccent"}},
		{Name: "ShareKind", Values: []string{"Text", "Link", "Image", "Video", "Audio", "File"}},
		{Name: "DragPhase", Values: []string{"Began", "Dropped", "Cancelled"}},
		{Name: "ScrollAnchor", Values: []string{"Top", "Bottom"}},
		{Name: "EdgeEffect", Values: []string{"Automatic", "Soft", "Hard"}},
		{Name: "WindowAction", Values: []string{"Show", "Hide", "Focus", "Minimize", "Maximize", "Restore", "Fullscreen", "ExitFullscreen", "Center", "Size", "Position", "AlwaysOnTop", "NotAlwaysOnTop", "Close", "ClickThrough", "NotClickThrough", "Fit"}},
		{Name: "Placement", Values: []string{"Bottom", "BottomStart", "BottomEnd", "Top", "TopStart", "TopEnd", "Right", "RightStart", "RightEnd", "Left", "LeftStart", "LeftEnd"}},
		{Name: "TitleBar", Values: []string{"Default", "Hidden", "Inset"}},
		{Name: "SnackbarDuration", Values: []string{"Short", "Long", "Indefinite"}},
		{Name: "LocationAction", Values: []string{"Replace", "Push", "Back", "Forward"}},
		{Name: "DevErrorAction", Values: []string{"Dismiss", "Reload"}},
		{Name: "VideoAction", Values: []string{"EnterPictureInPicture", "ExitPictureInPicture", "EnterFullScreen", "ExitFullScreen"}},
		{Name: "PanAxis", Values: []string{"Both", "Horizontal", "Vertical"}},
		{Name: "PointerButton", Values: []string{"Primary", "Secondary", "Middle"}},
		{Name: "DetentKind", Values: []string{"Medium", "Large", "Fit", "Height", "Fraction"}},
		{Name: "Cursor", Values: []string{"Auto", "Arrow", "Pointer", "Text", "Crosshair", "Move", "Grab", "Grabbing", "NotAllowed", "Wait", "Progress", "Help", "ContextMenu", "Copy", "Alias", "ResizeHorizontal", "ResizeVertical", "ResizeDiagonal", "ResizeAntiDiagonal", "ResizeColumn", "ResizeRow", "ZoomIn", "ZoomOut", "Hidden"}},
		{Name: "SelectionMode", Values: []string{"Single", "Multiple", "None"}},
		{Name: "ImageCache", Values: []string{"Default", "Memory", "None"}},
	},
}
