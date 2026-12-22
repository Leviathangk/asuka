package dev.asuka

import android.app.Activity
import android.os.Looper
import android.os.SystemClock
import android.view.MotionEvent
import android.view.ViewConfiguration
import android.view.ViewGroup
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.util.concurrent.TimeUnit

// A pressable view in one that takes a long press (a row in a Menu with
// longPress): a tap is the row's, a hold the menu's, and not both.
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class LongPressTest {
    private lateinit var menu: AsukaContainer
    private lateinit var row: AsukaContainer
    private val heard = mutableListOf<String>()
    private var down = 0L

    @Before fun views() {
        val act = Robolectric.buildActivity(Activity::class.java).setup().get()
        menu = AsukaContainer(act)
        row = AsukaContainer(act)
        menu.addView(row)
        act.setContentView(menu, ViewGroup.LayoutParams(200, 100))
        menu.layout(0, 0, 200, 100)
        row.layout(0, 0, 200, 100)
        menu.setOnLongClickListener { heard += "menu"; true }
        row.setOnClickListener { heard += "row" }
    }

    private fun touch(action: Int) {
        if (action == MotionEvent.ACTION_DOWN) down = SystemClock.uptimeMillis()
        val e = MotionEvent.obtain(down, SystemClock.uptimeMillis(), action, 50f, 50f, 0)
        menu.dispatchTouchEvent(e)
        e.recycle()
    }

    private fun pass(ms: Long) = shadowOf(Looper.getMainLooper()).idleFor(ms, TimeUnit.MILLISECONDS)

    private fun press(ms: Long) {
        touch(MotionEvent.ACTION_DOWN)
        pass(ms)
        touch(MotionEvent.ACTION_UP)
        pass(50)
    }

    private val hold = ViewConfiguration.getLongPressTimeout() + 200L

    @Test fun aTapIsTheRows() {
        press(20)
        assertEquals(listOf("row"), heard)
    }

    @Test fun aHoldIsTheMenusAlone() {
        press(hold)
        assertEquals(listOf("menu"), heard)
        assertFalse(row.isPressed)
        // To TalkBack the long press stays the menu's.
        assertFalse(row.isLongClickable)
        press(20) // and the next touch is as before
        assertEquals(listOf("menu", "row"), heard)
    }

    @Test fun aRowsOwnLongPressComesFirst() {
        row.setOnLongClickListener { heard += "row's"; true }
        press(hold)
        assertEquals(listOf("row's"), heard)
    }

    @Test fun aHoldNothingTakesIsAPress() {
        menu.setOnLongClickListener { false } // a menu with nothing in it
        press(hold)
        assertEquals(listOf("row"), heard)
    }

    @Test fun aCancelledTouchIsNeither() {
        touch(MotionEvent.ACTION_DOWN)
        pass(20)
        touch(MotionEvent.ACTION_CANCEL)
        pass(hold)
        assertEquals(emptyList<String>(), heard)
        assertFalse(row.isLongClickable)
    }
}
