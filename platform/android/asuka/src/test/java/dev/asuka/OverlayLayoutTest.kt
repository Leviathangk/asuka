package dev.asuka

import android.app.Activity
import android.app.Application
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import androidx.test.core.app.ApplicationProvider
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.nio.ByteBuffer
import java.nio.ByteOrder

// An Overlay's or Screen's environment changing during an Android layout
// pass (rotation, resize) must not enter the core synchronously: doing so
// can destroy or reorder a sibling in the parent's layoutChildren / onLayout
// loop (GitHub issue #131). Inside a flush (rt.inCore), onLayout still
// queues the environment event so it is drained in the same flush.
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class OverlayLayoutTest {
    private val app: Application = ApplicationProvider.getApplicationContext()

    private fun eventNodeID(bytes: ByteArray): Int =
        ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN).getInt(0)

    private fun eventKind(bytes: ByteArray): Int =
        ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN).getShort(4).toInt() and 0xffff

    private fun envWidth(bytes: ByteArray): Float =
        ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN).getFloat(6)

    private fun envHeight(bytes: ByteArray): Float =
        ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN).getFloat(10)

    private fun layoutBox(v: View, w: Int, h: Int) {
        v.measure(
            View.MeasureSpec.makeMeasureSpec(w, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(h, View.MeasureSpec.EXACTLY),
        )
        v.layout(0, 0, w, h)
    }

    private fun addOverlay(rt: AsukaRuntime, id: Int, host: ViewGroup): AsukaOverlay {
        val o = AsukaOverlay(rt.themed, rt, id)
        val n = AsukaNode(id, AsukaKind.OVERLAY, o)
        rt.nodes[id] = n
        rt.overlays.add(n)
        host.addView(
            o,
            if (host is AsukaContainer) AsukaParams()
            else FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT),
        )
        return o
    }

    @Test
    fun unmountingSiblingOverlayDuringFrameLayoutDoesNotCrash() {
        val outerID = 10
        val innerID = 20
        val received = ArrayList<Pair<Int, Pair<Float, Float>>>()
        lateinit var rt: AsukaRuntime
        rt = AsukaRuntime(app) { bytes ->
            if (eventKind(bytes) != 10) return@AsukaRuntime
            val id = eventNodeID(bytes)
            val w = envWidth(bytes)
            val h = envHeight(bytes)
            received.add(id to (w to h))
            if (id == outerID && w > h) rt.destroy(innerID)
        }

        val activity = Robolectric.buildActivity(Activity::class.java).setup().get()
        val frame = FrameLayout(activity)
        activity.setContentView(frame)
        frame.addView(View(activity), FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        val outer = addOverlay(rt, outerID, frame)
        val inner = addOverlay(rt, innerID, frame)

        // Portrait first: both overlays present in [root, outer, inner] order.
        layoutBox(frame, 1080, 2400)
        shadowOf(app.mainLooper).idle()
        assertEquals(3, frame.childCount)
        assertTrue(rt.nodes.containsKey(innerID))

        // Rotate/resize to landscape: outer's environment change unmounts inner.
        layoutBox(frame, 2400, 1300)
        shadowOf(app.mainLooper).idle()

        assertNull(rt.nodes[innerID])
        assertNull(inner.parent)
        assertEquals(frame, outer.parent)
        assertEquals(2, frame.childCount)
        assertTrue(received.any { it.first == outerID && it.second.first > it.second.second })
    }

    @Test
    fun unmountingSiblingOverlayInsideContainerDoesNotCrash() {
        val outerID = 11
        val innerID = 21
        lateinit var rt: AsukaRuntime
        rt = AsukaRuntime(app) { bytes ->
            if (eventKind(bytes) == 10 && eventNodeID(bytes) == outerID && envWidth(bytes) > envHeight(bytes)) {
                rt.destroy(innerID)
            }
        }

        val activity = Robolectric.buildActivity(Activity::class.java).setup().get()
        val container = AsukaContainer(rt.themed)
        activity.setContentView(container)
        val outer = addOverlay(rt, outerID, container)
        val inner = addOverlay(rt, innerID, container)

        layoutBox(container, 1080, 2400)
        shadowOf(app.mainLooper).idle()
        assertEquals(2, container.childCount)

        layoutBox(container, 2400, 1300)
        shadowOf(app.mainLooper).idle()

        assertNull(rt.nodes[innerID])
        assertNull(inner.parent)
        assertEquals(container, outer.parent)
        assertEquals(1, container.childCount)
    }

    @Test
    fun unmountingSiblingOverlayFromScreenLayoutDoesNotCrash() {
        val screenID = 30
        val overlayID = 40
        lateinit var rt: AsukaRuntime
        rt = AsukaRuntime(app) { bytes ->
            if (eventKind(bytes) == 10 && eventNodeID(bytes) == screenID && envWidth(bytes) > envHeight(bytes)) {
                rt.destroy(overlayID)
            }
        }

        val activity = Robolectric.buildActivity(Activity::class.java).setup().get()
        val frame = FrameLayout(activity)
        activity.setContentView(frame)
        val screen = AsukaScreen(rt.themed, screenID, rt)
        rt.nodes[screenID] = AsukaNode(screenID, AsukaKind.SCREEN, screen)
        frame.addView(screen, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        val overlay = addOverlay(rt, overlayID, frame)

        layoutBox(frame, 1080, 2400)
        shadowOf(app.mainLooper).idle()
        assertEquals(2, frame.childCount)

        layoutBox(frame, 2400, 1300)
        shadowOf(app.mainLooper).idle()

        assertNull(rt.nodes[overlayID])
        assertNull(overlay.parent)
        assertEquals(1, frame.childCount)
    }

    @Test
    fun inCoreLayoutReportsInSameFlush() {
        val overlayID = 50
        val screenID = 60
        val delivered = ArrayList<Int>()
        val rt = AsukaRuntime(app) { bytes ->
            if (eventKind(bytes) == 10) delivered.add(eventNodeID(bytes))
        }

        val activity = Robolectric.buildActivity(Activity::class.java).setup().get()
        val frame = FrameLayout(activity)
        activity.setContentView(frame)
        val overlay = addOverlay(rt, overlayID, frame)
        val screen = AsukaScreen(rt.themed, screenID, rt)
        rt.nodes[screenID] = AsukaNode(screenID, AsukaKind.SCREEN, screen)
        frame.addView(screen, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))

        // Inside enter { ... } (depth > 0), onLayout queues the environment
        // event synchronously and drain() delivers it before enter returns.
        rt.enter {
            layoutBox(overlay, 1080, 2400)
            layoutBox(screen, 1080, 2400)
            assertTrue(delivered.isEmpty())
        }
        assertEquals(listOf(overlayID, screenID), delivered)
    }
}
