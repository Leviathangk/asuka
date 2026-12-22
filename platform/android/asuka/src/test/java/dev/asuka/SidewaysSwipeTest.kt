package dev.asuka

import android.app.Activity
import android.os.Looper
import android.os.SystemClock
import android.view.MotionEvent
import android.view.View
import android.view.View.MeasureSpec
import android.view.ViewConfiguration
import android.view.ViewGroup
import android.widget.FrameLayout
import androidx.recyclerview.widget.RecyclerView
import androidx.swiperefreshlayout.widget.SwipeRefreshLayout
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.util.concurrent.TimeUnit

// A horizontal Scroll in a list that refreshes, or in a vertical Scroll: a
// swipe that goes mostly sideways is its own, though it drifts down as a
// thumb's does, and one that goes mostly down or up is the vertical one's.
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class SidewaysSwipeTest {
    private lateinit var act: Activity
    private lateinit var rt: AsukaRuntime
    private lateinit var root: FrameLayout
    private val cards = mutableListOf<AsukaHorizontalScroll>()
    private val slop get() = ViewConfiguration.get(act).scaledTouchSlop.toFloat()
    private var down = 0L

    @Before fun activity() {
        act = Robolectric.buildActivity(Activity::class.java).setup().get()
        act.setTheme(com.google.android.material.R.style.Theme_Material3_Light)
        rt = AsukaRuntime(act.application) {}
        root = FrameLayout(act)
        act.setContentView(root)
    }

    /** A child that keeps the size it's given. */
    private class Sized(rt: AsukaRuntime, val w: Int, val h: Int) : View(rt.themed) {
        override fun onMeasure(widthSpec: Int, heightSpec: Int) = setMeasuredDimension(w, h)
    }

    private fun cards() = AsukaHorizontalScroll(rt.themed).also {
        it.addView(Sized(rt, 2000, 300), ViewGroup.LayoutParams(2000, 300))
        cards += it
    }

    private fun show(v: View) {
        root.addView(v, FrameLayout.LayoutParams(400, 800))
        root.measure(MeasureSpec.makeMeasureSpec(400, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(800, MeasureSpec.EXACTLY))
        root.layout(0, 0, 400, 800)
    }

    /** A list of rows that each hold a horizontal Scroll. */
    private fun list(): AsukaList {
        val l = AsukaList(1, rt)
        l.recycler.adapter = object : RecyclerView.Adapter<RecyclerView.ViewHolder>() {
            override fun getItemCount() = 10
            override fun onBindViewHolder(h: RecyclerView.ViewHolder, position: Int) {}
            override fun onCreateViewHolder(parent: ViewGroup, type: Int): RecyclerView.ViewHolder {
                val cell = AsukaCell(rt.themed)
                cell.rowHeight = 300
                val scroll = cards()
                cell.addView(scroll, ViewGroup.LayoutParams(400, 300))
                // The core sets a cell's frames.
                cell.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                    scroll.measure(MeasureSpec.makeMeasureSpec(400, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(300, MeasureSpec.EXACTLY))
                    scroll.layout(0, 0, 400, 300)
                }
                return object : RecyclerView.ViewHolder(AsukaSwipeRow(rt, cell).apply {
                    layoutParams = RecyclerView.LayoutParams(400, 300)
                }) {}
            }
        }
        return l
    }

    private fun refreshing(l: AsukaList): SwipeRefreshLayout {
        val n = AsukaNode(1, AsukaKind.LIST, l.frame)
        n.list = l
        rt.setRefreshable(n, true)
        return n.wrapper as SwipeRefreshLayout
    }

    private fun touch(action: Int, x: Float, y: Float) {
        if (action == MotionEvent.ACTION_DOWN) down = SystemClock.uptimeMillis()
        val e = MotionEvent.obtain(down, SystemClock.uptimeMillis(), action, x, y, 0)
        root.dispatchTouchEvent(e)
        e.recycle()
        shadowOf(Looper.getMainLooper()).idleFor(16, TimeUnit.MILLISECONDS)
    }

    /** A touch that begins at 300, 100 and goes through these, from there. */
    private fun swipe(vararg by: Pair<Float, Float>) {
        touch(MotionEvent.ACTION_DOWN, 300f, 100f)
        for ((dx, dy) in by) touch(MotionEvent.ACTION_MOVE, 300 + dx, 100 + dy)
    }

    private fun lift() = touch(MotionEvent.ACTION_CANCEL, 0f, 0f)

    @Test fun aSwipeSidewaysThatStartsAslantIsTheRows() {
        val l = list()
        show(refreshing(l))
        // The first move is over the slop both ways, but more sideways.
        swipe(-3 * slop to 2 * slop)
        val at = cards[0].scrollX
        assertTrue(at > 0)
        touch(MotionEvent.ACTION_MOVE, 300 - 6 * slop, 100 + 4 * slop)
        touch(MotionEvent.ACTION_MOVE, 300 - 9 * slop, 100 + 8 * slop)
        assertEquals(at + (6 * slop).toInt(), cards[0].scrollX)
        lift()
    }

    @Test fun aSwipeSidewaysStaysTheRowsAsItDrifts() {
        val l = list()
        show(refreshing(l))
        swipe(-2 * slop to 0f, -3 * slop to 0f)
        // Down a little, then further down than it ever went sideways.
        for ((x, y) in listOf(4 to 3, 5 to 12, 6 to 20)) {
            val at = cards[0].scrollX
            touch(MotionEvent.ACTION_MOVE, 300 - x * slop, 100 + y * slop)
            assertEquals(at + slop.toInt(), cards[0].scrollX)
        }
        lift()
    }

    @Test fun aSwipeDownIsTheListsToRefresh() {
        val l = list()
        val srl = refreshing(l)
        show(srl)
        swipe(slop to 2 * slop, slop to 20 * slop, slop to 60 * slop)
        touch(MotionEvent.ACTION_UP, 300 + slop, 100 + 60 * slop)
        assertTrue(srl.isRefreshing)
        assertEquals(0, cards[0].scrollX)
    }

    @Test fun aSwipeUpScrollsTheList() {
        val l = list()
        show(refreshing(l))
        swipe(-slop to -2 * slop, -2 * slop to -5 * slop, -2 * slop to -8 * slop)
        assertTrue(l.recycler.canScrollVertically(-1))
        assertEquals(0, cards[0].scrollX)
        lift()
    }

    @Test fun aRowWithNowhereToScrollLeavesTheTouchToTheList() {
        val l = list()
        show(refreshing(l))
        cards[0].getChildAt(0).layout(0, 0, 400, 300) // all of it shows
        swipe(-3 * slop to -2 * slop, -6 * slop to -4 * slop, -9 * slop to -8 * slop)
        assertTrue(l.recycler.canScrollVertically(-1))
        lift()
    }

    @Test fun inAVerticalScrollToo() {
        val v = AsukaVerticalScroll(rt.themed)
        val content = FrameLayout(rt.themed)
        content.addView(cards(), FrameLayout.LayoutParams(400, 300))
        content.minimumHeight = 3000
        v.addView(content, ViewGroup.LayoutParams(400, ViewGroup.LayoutParams.WRAP_CONTENT))
        show(v)
        swipe(-3 * slop to -2 * slop, -6 * slop to -4 * slop, -9 * slop to -5 * slop)
        assertTrue(cards[0].scrollX > 0)
        assertEquals(0, v.scrollY)
        lift()
        val x = cards[0].scrollX
        swipe(-slop to -2 * slop, -slop to -6 * slop, -slop to -9 * slop)
        assertTrue(v.scrollY > 0)
        assertEquals(x, cards[0].scrollX)
        lift()
    }
}
