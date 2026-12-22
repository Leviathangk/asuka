package dev.asuka

import android.content.Context
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.ViewConfiguration
import android.view.ViewGroup
import android.view.accessibility.AccessibilityNodeInfo
import android.widget.FrameLayout
import android.widget.HorizontalScrollView
import androidx.core.widget.NestedScrollView

/** A native view the core made, or a list cell the host made. */
class AsukaNode(val id: Int, val kind: Int, var view: View) {
    val children = ArrayList<AsukaNode>()
    var parent: AsukaNode? = null
    /** A bit per event kind the core listens for (kinds are u16: any number of words). */
    private var listenBits = LongArray(1)

    var textStyle = 0
    var fontSize = 0f
    var fontWeight = 0
    var fontFamily = ""
    var color = 0L
    var background = 0L
    var cornerRadius = 0f
    var borderWidth = 0f
    var borderColor = 0L
    /** CornerRadii (dp: top left, top right, bottom right, bottom left), over cornerRadius; null: none. */
    var cornerRadii: FloatArray? = null
    /** BorderWidths (dp: top, right, bottom, left), over borderWidth; null: none. */
    var borderWidths: FloatArray? = null
    var borderStyle = AsukaBorderStyle.SOLID
    /** FontTraits' bits: 1 italic, 2 monospaced digits, 4 small capitals. */
    var fontTraits = 0
    /** LetterSpacing and LineHeight, in points (0: the font's). */
    var letterSpacing = 0f
    var lineHeight = 0f
    var list: AsukaList? = null
    /** A list cell's List's node ID (0: no cell): where its keys go on. */
    var cellOf = 0
    /** The last value of each prop, to make the view again (see AsukaRuntime.rebuild). */
    val props = HashMap<Int, Any>()

    /** A view around this one (a SwipeRefreshLayout); the parent holds it. */
    var wrapper: View? = null
    /** The view the parent holds and frames. */
    val outer: View get() = wrapper ?: view

    /** Being popped or dismissed: its views leave with it, animated. */
    var dying = false
    val underDying: Boolean
        get() {
            var p = parent
            while (p != null) {
                if (p.dying) return true
                p = p.parent
            }
            return false
        }

    /** A menu, an alert's buttons. */
    var actions: List<AsukaAction> = emptyList()
    var swipeActions: List<AsukaAction> = emptyList() // a list cell's
    var leadingSwipeActions: List<AsukaAction> = emptyList() // a list cell's
    /** Its Keys prop: the hardware keyboard's keys it takes (Keys.kt). */
    var keys: List<AsukaKey> = emptyList()
    var pasteTypes: ByteArray? = null // a text field's PasteTypes, to set again on a remade view
    var richBytes: ByteArray? = null // a rich text field's text, likewise
    /** A text field's Suggestions, as the core sent them last (null: it has none: a plain field). */
    var suggestions: List<String>? = null
    /** ContentInset (dp: top, right, bottom, left): its padding and border, inside its frame. */
    var contentInset: FloatArray? = null
    /** The view's own padding (a field's background's), under ContentInset's. */
    var basePadding: IntArray? = null
    var swipeA11y: Pair<View, List<Int>>? = null // the TalkBack actions made from them: the view, their IDs
    var menuTrigger = AsukaMenuTrigger.TAP
    var dialog: android.app.Dialog? = null
    var popover: AsukaPopover? = null
    var accessory: AsukaAccessory? = null
    var alertTitle = ""
    var alertMessage = ""
    var alertStyle = AsukaAlertStyle.ALERT
    /** An alert's text fields. */
    var alertFields: List<AsukaAlertField> = emptyList()
    /** A showing alert's: shows its buttons' Disabled again. */
    var alertRefresh: (() -> Unit)? = null
    private var sheetPropsMade: AsukaSheetProps? = null
    /** A sheet's Detents, Detent, Undimmed, CornerRadius, Grabber, NoDismiss and Fit (Sheet.kt). */
    val sheetProps: AsukaSheetProps get() = sheetPropsMade ?: AsukaSheetProps().also { sheetPropsMade = it }
    /** A sheet that shows (not full screen): its dialog or standard sheet. */
    var sheet: AsukaSheet? = null
    /** A sheet's FullScreen: a full-screen dialog, not a bottom sheet. */
    var fullScreen = false
    var imageSource: String? = null
    val a11yActions = ArrayList<Int>() // TalkBack actions' IDs (A11yActions)
    var imageLoaded = false
    var imagePlaceholder = ""
    var imageHash: android.graphics.Bitmap? = null // PlaceholderImage's
    /** An Image's Headers and Cache (AsukaImageCache), for its Source's loads. */
    var imageHeaders: Map<String, String> = emptyMap()
    var imageCache = AsukaImageCache.DEFAULT
    var gestures: AsukaGestures? = null
    var frameAnimator: android.animation.Animator? = null
    var backgroundAnimator: android.animation.Animator? = null
    var gradient: AsukaGradient? = null
    var material = 0 // Style.Material
    /** Its material's blur of what's behind it (Android 12 and later). */
    var backdrop: AsukaBackdrop? = null
    /** Its Effect: a shader on what it draws (Android 13 and later). */
    var effect: AsukaEffect? = null
    var transition: AsukaTransition? = null
    var match: String? = null // Style.Match's key
    var targetX = Int.MIN_VALUE // the frame's place set last (px), which an animation may still be on its way to
    var targetY = 0
    var frame: FloatArray? = null // the frame set last, in points: applied again if the density changes
    val base = AsukaBase()

    fun listens(event: Int): Boolean {
        val w = event ushr 6
        return w < listenBits.size && listenBits[w] and (1L shl (event and 63)) != 0L
    }

    fun setListening(event: Int, on: Boolean) {
        val w = event ushr 6
        if (w >= listenBits.size) {
            if (!on) return
            listenBits = listenBits.copyOf(w + 1)
        }
        listenBits[w] = if (on) listenBits[w] or (1L shl (event and 63)) else listenBits[w] and (1L shl (event and 63)).inv()
    }

    /** The ripple foreground wirePresses set, if it's on. */
    var ripple: android.graphics.drawable.Drawable? = null
    /** DropAccept: the MIME type patterns it takes drops of. */
    var dropAccept: List<String> = emptyList()
    /** DragItems: what dragging it carries. */
    var dragItems: List<AsukaDragItem> = emptyList()
    /** Focused by the Focus command in touch mode: focusable in touch mode until it loses the focus. */
    var touchFocused = false

    /** Where children's views go. */
    val container: ViewGroup? get() = view as? ViewGroup

    fun insert(child: AsukaNode, index: Int) {
        val i = minOf(index, children.size)
        children.add(i, child)
        child.parent = this
        val c = container ?: return
        val v = child.outer
        // At the left whatever the direction: frames are physical. A view
        // moved from another container keeps its frame until the core
        // sends one: it sends a frame only when it changed.
        val lp = if (c is AsukaContainer) AsukaParams().apply { (v.layoutParams as? AsukaParams)?.let { copyFrame(it) } }
            else FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.LEFT or Gravity.TOP)
        (v.parent as? ViewGroup)?.removeView(v)
        c.addView(v, if (c is AsukaContainer) indexIn(c, i) else -1, lp)
    }

    /**
     * Where the view of children[i] goes among c's: after the view of the
     * nearest child before it that's there (a Scroll takes rows out of
     * sight out). Appending, the common case, is constant time.
     */
    private fun indexIn(c: ViewGroup, i: Int): Int {
        var j = i - 1
        while (j >= 0 && children[j].outer.parent !== c) j--
        if (j < 0) return 0
        val before = children[j].outer
        val n = c.childCount
        if (n > 0 && c.getChildAt(n - 1) === before) return n
        return c.indexOfChild(before) + 1
    }

    fun remove(child: AsukaNode) {
        children.remove(child)
        child.parent = null
        (child.outer.parent as? ViewGroup)?.removeView(child.outer)
    }
}

/**
 * A child's frame in its AsukaContainer, in pixels. The standard width and
 * height stay WRAP_CONTENT: a TextView whose width looks fixed re-wraps
 * changed text within its old width and then measures that.
 */
class AsukaParams : ViewGroup.LayoutParams(WRAP_CONTENT, WRAP_CONTENT) {
    var x = 0
    var y = 0
    var w = 0
    var h = 0
    /**
     * Whether the core has framed it. A view just inserted has no frame
     * until the batch's frames come, and its container, framed before it,
     * neither measures nor lays it out: a text measured at no width breaks
     * after every character, only to be measured again at its own.
     */
    var framed = false

    fun copyFrame(o: AsukaParams) {
        x = o.x; y = o.y; w = o.w; h = o.h; framed = o.framed
    }
}

/**
 * A container: the core positions its children, so measuring and laying
 * out just apply their frames. Its own size is its frame.
 */
open class AsukaContainer(context: Context) : ViewGroup(context) {
    var frameWidth = -1
    var frameHeight = -1

    // What overflows shows, as on iOS (and React Native's views): only
    // Style.Clip clips.
    init { clipChildren = false }

    /** Draws child as this view draws it (its RenderNode, transform and shadow) on c: a material's backdrop's (Backdrop.kt). */
    fun drawChildInto(c: android.graphics.Canvas, child: View) {
        drawChild(c, child, drawingTime)
    }

    /** Reports its pressed state as it changes (a View listening for Pressed). */
    var onPressedChange: ((Boolean) -> Unit)? = null
        set(f) {
            field = f
            if (f == null) reportedPressed = false
        }
    /** Reports a pointer coming over it and leaving it, its children included (a View listening for Hover). */
    var onHoverChange: ((Boolean) -> Unit)? = null
        set(f) {
            field = f
            if (f == null && onHoverMove == null) hovered = false
        }
    /** Reports where a pointer over it is, in px from its top left, as it moves (a View listening for HoverMove). */
    var onHoverMove: AsukaPointListener? = null
        set(f) {
            field = f
            if (f == null && onHoverChange == null) hovered = false
        }
    /** Its double taps (a View listening for DoubleTap), over the touches it handles itself. */
    var taps: AsukaTaps? = null
    /** Pressable only to report Pressed: not an action for TalkBack. */
    var pressOnly = false
    private var reportedPressed = false
    private var hovered = false
    // The touch is down and still the view's (no long press or drag took
    // it), and whether it moved off the view, which unpresses it.
    private var tracking = false
    private var movedOff = false
    private val slop = ViewConfiguration.get(context).scaledTouchSlop

    /** Its pans, pinches and rotations, which take a touch from a child that's pressable, as iOS's recognizers do. */
    var gestures: AsukaGestures? = null

    /** NoFocusRing: its drawables (a ripple's focused layer) show no focus; the app draws its own. */
    var noFocusRing = false
    /** FocusTrap: the focus moving out of it from inside (Tab, Shift+Tab, the arrows) stays in it. */
    var focusTrap = false
    /** Reports where a press begins on it (PressPoint), in px from its top left. */
    var onPressPoint: ((Float, Float) -> Unit)? = null
    /** Overlays over it (a sheet's or popover's screen's): drawn, and touched, over its other children. */
    private var overlayCount = 0

    override fun dispatchTouchEvent(e: MotionEvent): Boolean {
        if (e.actionMasked == MotionEvent.ACTION_DOWN) onPressPoint?.invoke(e.x, e.y)
        return super.dispatchTouchEvent(e)
    }

    override fun onCreateDrawableState(extraSpace: Int): IntArray {
        val s = super.onCreateDrawableState(extraSpace)
        if (!noFocusRing) return s
        if (android.R.attr.state_focused !in s) return s
        // A copy: the view's state sets are shared (StateSet).
        val out = IntArray(s.size)
        var j = 0
        for (x in s) if (x != android.R.attr.state_focused) out[j++] = x
        return out
    }

    override fun focusSearch(focused: View?, direction: Int): View? {
        val next = super.focusSearch(focused, direction)
        if (!focusTrap || focused == null || !holds(focused)) return next
        if (next != null && holds(next)) return next
        // Tab and Shift+Tab wrap around inside it; an arrow at its edge stays.
        return android.view.FocusFinder.getInstance().findNextFocus(this, focused, direction) ?: focused
    }

    /** Whether v is this view or inside it. */
    private fun holds(v: View): Boolean {
        var x: Any? = v
        while (x is View) {
            if (x === this) return true
            x = x.parent
        }
        return false
    }

    override fun onViewAdded(child: View?) {
        super.onViewAdded(child)
        if (child is AsukaOverlay) overlayCount++
        isChildrenDrawingOrderEnabled = overlayCount > 0
    }

    override fun onViewRemoved(child: View?) {
        super.onViewRemoved(child)
        if (child is AsukaOverlay) overlayCount--
        isChildrenDrawingOrderEnabled = overlayCount > 0
    }

    /** Its children in order, then its overlays in theirs (the touch order is the drawing order, backwards). */
    override fun getChildDrawingOrder(childCount: Int, drawingPosition: Int): Int {
        if (overlayCount <= 0) return drawingPosition
        val others = childCount - overlayCount
        var seen = 0
        val overlays = drawingPosition >= others
        val want = if (overlays) drawingPosition - others else drawingPosition
        for (i in 0 until childCount) {
            if ((getChildAt(i) is AsukaOverlay) != overlays) continue
            if (seen++ == want) return i
        }
        return drawingPosition
    }

    override fun onInterceptTouchEvent(e: MotionEvent): Boolean =
        gestures?.intercept(this, e) ?: super.onInterceptTouchEvent(e)

    override fun setPressed(pressed: Boolean) {
        super.setPressed(pressed)
        val f = onPressedChange ?: return
        // ViewGroup.dispatchSetPressed passes an ancestor's to views that
        // aren't clickable; a view listening for Pressed always is.
        val now = isPressed
        if (now != reportedPressed) {
            reportedPressed = now
            f(now)
        }
    }

    // While a touch is down on it: the container around it that takes a
    // long press (a Menu's with longPress, around a pressable row), when
    // it takes none itself. The touch is this view's, so that one would
    // never hear of it.
    private var holdTo: AsukaContainer? = null

    private fun longPressAround(): AsukaContainer? {
        var p = parent
        while (p is View) {
            if (p is AsukaContainer && p.isLongClickable && p.isEnabled) return p
            p = p.parent
        }
        return null
    }

    /** Long clickable only for the touch: to TalkBack the long press is the other view's. */
    private fun lendHold() {
        if (!isEnabled || !isClickable || isLongClickable) return
        holdTo = longPressAround() ?: return
        isLongClickable = true
    }

    private fun endHold() {
        if (holdTo == null) return
        holdTo = null
        isLongClickable = false
    }

    override fun setOnLongClickListener(l: OnLongClickListener?) {
        holdTo = null // its own from now on
        super.setOnLongClickListener(l)
    }

    override fun performLongClick(): Boolean {
        val around = holdTo ?: return super.performLongClick()
        if (!around.performLongClick()) return false
        cancelPress()
        return true
    }

    /** A long press or a drag took the touch: unpressed at once, and not again until the next touch. */
    fun cancelPress() {
        tracking = false
        isPressed = false
        jumpDrawablesToCurrentState()
    }

    override fun onTouchEvent(e: MotionEvent): Boolean {
        val t = taps
        t?.touch(e)
        if (e.actionMasked == MotionEvent.ACTION_DOWN) lendHold()
        val handled = super.onTouchEvent(e)
        if (e.actionMasked == MotionEvent.ACTION_UP || e.actionMasked == MotionEvent.ACTION_CANCEL) endHold()
        // After the click the release posted: a click no touch made (TalkBack's, a key's) presses at once.
        if (t != null && (e.actionMasked == MotionEvent.ACTION_UP || e.actionMasked == MotionEvent.ACTION_CANCEL)) post(t.forget)
        if (onPressedChange == null || !isEnabled || !isClickable) return handled
        when (e.actionMasked) {
            MotionEvent.ACTION_DOWN -> { tracking = true; movedOff = false }
            MotionEvent.ACTION_MOVE -> if (tracking) {
                val s = slop.toFloat()
                val inside = e.x >= -s && e.y >= -s && e.x < width + s && e.y < height + s
                if (!inside) movedOff = true
                else if (movedOff && !isPressed) {
                    // Back on the view while still down: pressed again (as
                    // UIControl's tracking), so a release here fires Press.
                    movedOff = false
                    drawableHotspotChanged(e.x, e.y)
                    isPressed = true
                }
            }
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> tracking = false
        }
        return handled
    }

    override fun dispatchHoverEvent(e: MotionEvent): Boolean {
        val handled = super.dispatchHoverEvent(e)
        val f = onHoverChange
        val m = onHoverMove
        if (f == null && m == null) return handled
        // A finger's are TalkBack exploring by touch, not a pointer.
        if (e.getToolType(0) == MotionEvent.TOOL_TYPE_FINGER) return handled
        val on = when (e.actionMasked) {
            MotionEvent.ACTION_HOVER_ENTER, MotionEvent.ACTION_HOVER_MOVE -> true
            MotionEvent.ACTION_HOVER_EXIT -> false
            else -> return true
        }
        if (on != hovered) {
            hovered = on
            f?.invoke(on)
        }
        if (on) m?.point(e.x, e.y)
        // Handled: the parent keeps it as a hover target and sends it the
        // exit as the pointer leaves its bounds, over its children or not.
        return true
    }

    override fun onDetachedFromWindow() {
        super.onDetachedFromWindow()
        tracking = false
        endHold()
        if (reportedPressed) {
            reportedPressed = false
            onPressedChange?.invoke(false)
        }
        if (hovered) {
            hovered = false
            onHoverChange?.invoke(false)
        }
        taps?.reset()
    }

    override fun onInitializeAccessibilityNodeInfo(info: AccessibilityNodeInfo) {
        super.onInitializeAccessibilityNodeInfo(info)
        if (pressOnly) {
            info.isClickable = false
            info.removeAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLICK)
        }
    }

    override fun generateDefaultLayoutParams(): LayoutParams = AsukaParams()
    override fun checkLayoutParams(p: LayoutParams?) = p is AsukaParams
    override fun shouldDelayChildPressedState() = false

    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        val w = if (frameWidth >= 0) frameWidth else MeasureSpec.getSize(widthSpec)
        val h = if (frameHeight >= 0) frameHeight else MeasureSpec.getSize(heightSpec)
        setMeasuredDimension(w, h)
        measureChildren()
    }

    protected fun measureChildren() {
        for (i in 0 until childCount) {
            val c = getChildAt(i)
            if (c is AsukaOverlay) { // as big as this view, its root
                c.measure(MeasureSpec.makeMeasureSpec(measuredWidth, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(measuredHeight, MeasureSpec.EXACTLY))
                continue
            }
            val lp = c.layoutParams as? AsukaParams ?: continue
            if (!lp.framed) continue
            c.measure(MeasureSpec.makeMeasureSpec(lp.w, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(lp.h, MeasureSpec.EXACTLY))
        }
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        for (i in 0 until childCount) {
            val c = getChildAt(i)
            if (c is AsukaOverlay) { c.layout(0, 0, r - l, b - t); continue }
            val lp = c.layoutParams as? AsukaParams ?: continue
            if (!lp.framed) continue
            c.layout(lp.x, lp.y, lp.x + lp.w, lp.y + lp.h)
        }
    }

    /** Takes v out (a Scroll's row out of sight), without asking for a layout: its frame is the core's. */
    fun takeOut(v: View) = removeViewInLayout(v)

    /** Puts v back at index, as it was. */
    fun putBack(v: View, index: Int) {
        addViewInLayout(v, index, v.layoutParams ?: AsukaParams(), true)
        invalidate()
    }
}

/** A place in a view, in px (no boxing: a hover's moves are many). */
fun interface AsukaPointListener {
    fun point(x: Float, y: Float)
}

/**
 * A view's double taps (DoubleTap), from a GestureDetector over the
 * touches it handles itself (not a pressable child's): reported as the
 * second tap lifts, where it did. With Press listened for too, a tap's
 * Press waits until a second can't come (onSingleTapConfirmed), and a
 * double tap sends none; the view's click (TalkBack's activation, a
 * key's) presses at once when no touch made it.
 */
class AsukaTaps(context: Context, private val rt: AsukaRuntime, private val id: Int) : android.view.GestureDetector.SimpleOnGestureListener() {
    /** Press waits for the double tap that doesn't come. */
    var press = false
    private val detector = android.view.GestureDetector(context, this)
    private var fromTouch = false
    /** Forgets the touch, once its click (posted as it lifted) has run. */
    val forget = Runnable { fromTouch = false }

    fun touch(e: MotionEvent) {
        if (e.actionMasked == MotionEvent.ACTION_DOWN) fromTouch = true
        detector.onTouchEvent(e)
    }

    /** Whether a click is a touch's, whose Press is the detector's. */
    fun touchClick() = fromTouch

    /** The view left the window: a tap waiting for its second is dropped. */
    fun reset() {
        fromTouch = false
        val now = android.os.SystemClock.uptimeMillis()
        val cancel = MotionEvent.obtain(now, now, MotionEvent.ACTION_CANCEL, 0f, 0f, 0)
        detector.onTouchEvent(cancel)
        cancel.recycle()
    }

    override fun onDown(e: MotionEvent) = true

    override fun onSingleTapConfirmed(e: MotionEvent): Boolean {
        if (press) rt.clicked(id)
        return true
    }

    override fun onDoubleTapEvent(e: MotionEvent): Boolean {
        if (e.actionMasked != MotionEvent.ACTION_UP) return true
        val d = rt.density
        val x = (e.x / d).toDouble()
        val y = (e.y / d).toDouble()
        rt.emit(id, AsukaEventKind.DOUBLE_TAP) { AsukaEvents.doubleTap(id, x, y) }
        return true
    }
}

/** A list cell: its height is the row's, from the core. */
class AsukaCell(context: Context) : AsukaContainer(context) {
    var asukaID = 0
    var rowHeight = 0
    var binding = false // RecyclerView measures it right after binding
    /** The row it's in, if it's a row's (not a header's). */
    var row: AsukaSwipeRow? = null

    override fun onMeasure(widthSpec: Int, heightSpec: Int) {
        setMeasuredDimension(MeasureSpec.getSize(widthSpec), rowHeight)
        measureChildren()
    }
}

/** A view that scrolls vertically, and leaves a sideways swipe to a horizontal Scroll in it. */
interface AsukaVerticalScroller {
    val sideways: AsukaSideways
}

/**
 * Whose a touch on a horizontal Scroll in a vertical scroll view or list
 * is: the platform's vertical ones take it as soon as it moved up or down
 * by the touch slop, however much further it moved sideways, and a thumb's
 * swipe is an arc. Here the way it moved most decides.
 */
class AsukaSideways(context: Context) {
    /** The touch went down on a horizontal Scroll that has somewhere to scroll. */
    var touched = false
    private val slop = ViewConfiguration.get(context).scaledTouchSlop
    private var downX = 0f
    private var downY = 0f

    /** The vertical view's onInterceptTouchEvent, whose own is given. */
    inline fun intercept(e: MotionEvent, own: (MotionEvent) -> Boolean): Boolean {
        if (!isSideways(e)) return own(e)
        // The horizontal one takes it with this event: for this view (and
        // a long press it waits for) the touch is over.
        val cancel = MotionEvent.obtain(e)
        cancel.action = MotionEvent.ACTION_CANCEL
        own(cancel)
        cancel.recycle()
        return false
    }

    fun isSideways(e: MotionEvent): Boolean {
        if (e.actionMasked == MotionEvent.ACTION_DOWN) {
            touched = false // until the Scroll, which gets it next, says so
            downX = e.x
            downY = e.y
        }
        if (!touched || e.actionMasked != MotionEvent.ACTION_MOVE || e.pointerCount > 1) return false
        val dy = Math.abs(e.y - downY)
        return dy > slop && Math.abs(e.x - downX) > dy
    }
}

/** A vertical Scroll. */
class AsukaVerticalScroll(context: Context) : NestedScrollView(context), AsukaVerticalScroller {
    override val sideways = AsukaSideways(context)

    override fun onInterceptTouchEvent(e: MotionEvent): Boolean =
        sideways.intercept(e) { super.onInterceptTouchEvent(it) }
}

/**
 * A horizontal Scroll. Its content is at its origin in every direction and
 * its offset is physical, from the content's left (as the core's OnScroll
 * and ScrollToOffset are). Right to left it starts at the content's right
 * end and keeps its distance from that end as the content's width changes,
 * where the platform's only does so as it's first laid out.
 */
class AsukaHorizontalScroll(context: Context) : HorizontalScrollView(context) {
    /** How far, in px, what it shows is from the content's right end. */
    private var fromEnd = 0
    private var keeping = false

    // The lists and vertical scroll views around it hear that a touch is on it.
    override fun dispatchTouchEvent(e: MotionEvent): Boolean {
        if (e.actionMasked == MotionEvent.ACTION_DOWN && (canScrollHorizontally(1) || canScrollHorizontally(-1))) {
            var p = parent
            while (p != null) {
                (p as? AsukaVerticalScroller)?.sideways?.touched = true
                p = p.parent
            }
        }
        return super.dispatchTouchEvent(e)
    }

    private val range get() = maxOf(0, (getChildAt(0)?.width ?: 0) - (width - paddingLeft - paddingRight))

    override fun onScrollChanged(l: Int, t: Int, oldl: Int, oldt: Int) {
        super.onScrollChanged(l, t, oldl, oldt)
        if (!keeping) fromEnd = maxOf(0, range - l)
    }

    override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
        keeping = true
        super.onLayout(changed, l, t, r, b)
        keeping = false
        keep()
    }

    /** Its place, after its content's frame changed (which the core sets, without a layout of this view). */
    fun keep() {
        if (layoutDirection != LAYOUT_DIRECTION_RTL) return
        keeping = true
        scrollTo(maxOf(0, range - fromEnd), 0)
        keeping = false
    }

    private var was = LAYOUT_DIRECTION_LTR

    override fun onRtlPropertiesChanged(layoutDirection: Int) {
        super.onRtlPropertiesChanged(layoutDirection)
        if (layoutDirection == was) return
        // The language turned: it starts over from its leading end.
        was = layoutDirection
        fromEnd = 0
        keeping = true
        scrollTo(if (layoutDirection == LAYOUT_DIRECTION_RTL) range else 0, 0)
        keeping = false
    }
}
