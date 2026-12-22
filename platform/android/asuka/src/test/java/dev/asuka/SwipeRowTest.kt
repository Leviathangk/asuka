package dev.asuka

import android.app.Application
import android.content.res.Configuration
import android.view.View
import android.view.ViewGroup
import androidx.test.core.app.ApplicationProvider
import com.google.android.material.color.MaterialColors
import com.google.android.material.listitem.SwipeableListItem
import com.google.android.material.shape.MaterialShapeDrawable
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

// A segmented list's row keeps the container it was made with only until
// the theme changes: in dark mode it's on the dark surface.
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class SwipeRowTest {
    private val app: Application = ApplicationProvider.getApplicationContext()
    private val rt = AsukaRuntime(app) {}

    private fun theme(night: Int) {
        val c = Configuration(app.resources.configuration)
        c.uiMode = c.uiMode and Configuration.UI_MODE_NIGHT_MASK.inv() or night
        rt.configurationChanged(c)
    }

    private fun surface() = MaterialColors.getColor(rt.themed, com.google.android.material.R.attr.colorSurface, 0)

    private fun container(row: ViewGroup): Int {
        fun views(v: View): Sequence<View> = sequence {
            yield(v)
            if (v is ViewGroup) for (i in 0 until v.childCount) yieldAll(views(v.getChildAt(i)))
        }
        return (views(row).first { it is SwipeableListItem }.background as MaterialShapeDrawable).fillColor!!.defaultColor
    }

    @Test fun aGroupedRowTakesTheThemesColorsAgain() {
        theme(Configuration.UI_MODE_NIGHT_NO)
        val light = surface()
        val row = AsukaSwipeRow(rt, AsukaCell(rt.themed))
        val kept = AsukaSwipeRow(rt, AsukaCell(rt.themed)) // off screen as it changes
        row.segment(0, 2)
        kept.segment(1, 2)
        assertEquals(light, container(row))
        theme(Configuration.UI_MODE_NIGHT_YES)
        assertNotEquals(light, surface())
        row.restyle()
        assertEquals(surface(), container(row))
        kept.segment(1, 2) // bound again, in the same place
        assertEquals(surface(), container(kept))
    }
}
