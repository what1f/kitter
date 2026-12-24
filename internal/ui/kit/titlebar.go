package kit

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func currentTitleBar() ui.TitleBar {
	if c := ui.Current(); c != nil {
		return c.TitleBar().Get()
	}
	return ui.TitleBar{}
}

// rightCaptionClearance renders a top drag strip equal to the OS titlebar height
// when native window controls sit on the top-right (Windows and right-aligned
// Linux WMs), keeping headers and trailing actions clear of caption buttons.
// On macOS (Right == 0) it occupies 0px so layout stays unchanged.
func rightCaptionClearance() {
	ui.Box().Style(s.Dynamic(func() s.Attr {
		b := currentTitleBar()
		if b.Right <= 0 || b.Height <= 0 {
			return s.Of(s.Width(s.Fill), s.Height(0), s.NoShrink(true))
		}
		return s.Of(s.Width(s.Fill), s.Height(b.Height), s.NoShrink(true))
	})).DragWindow()
}

// sidebarTopClearance renders the sidebar's top drag spacer adapted to platform
// window controls: macOS traffic lights (Left > 0) reserve ~54px; Windows/Linux
// right-side controls align to the caption bar height.
func sidebarTopClearance() {
	ui.Box().BaseStyle(
		s.Width(s.Fill),
		s.NoShrink(true),
	).Style(s.Dynamic(func() s.Attr {
		b := currentTitleBar()
		var h float32
		switch {
		case b.Left > 0:
			h = max(b.Bottom+8, 54)
		case b.Height > 0:
			h = b.Height
		case runtime.GOOS == "darwin":
			h = 54
		default:
			h = 12
		}
		return s.Height(h)
	})).DragWindow()
}
