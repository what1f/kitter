package ds

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Standard motion durations used across the design system.
const (
	DurationInstant = time.Duration(0)
	DurationFast    = 110 * time.Millisecond
	DurationNormal  = 160 * time.Millisecond
	DurationSlow    = 240 * time.Millisecond
)

var (
	hoverTransition = &ui.Transition{
		Colors:  true,
		Opacity: true,
		Shadow:  true,
		Animation: ui.Animation{
			Duration:  DurationFast,
			Ease:      ui.EaseOut,
			NonMotion: true,
		},
	}

	panelTransition = &ui.Transition{
		Opacity:      true,
		Pose:         true,
		Flip:         true,
		ExitDuration: DurationFast,
		ExitEase:     ui.EaseOut,
		Animation: ui.Animation{
			Duration: DurationNormal,
			Ease:     ui.EaseOut,
		},
	}

	switchTransition = &ui.Transition{
		Colors: true,
		Pose:   true,
		Animation: ui.Animation{
			Duration: DurationFast,
			Ease:     ui.EaseOut,
		},
	}
)

// AnimFast returns a fast easing curve, collapsing to instant under ReduceMotion.
func AnimFast(prefs ui.Preferences) ui.Animation {
	if prefs.ReduceMotion {
		return ui.Animation{Duration: DurationInstant}
	}
	return ui.Animation{Duration: DurationFast, Ease: ui.EaseOut}
}

// AnimNormal returns the default UI easing curve, collapsing to instant under ReduceMotion.
func AnimNormal(prefs ui.Preferences) ui.Animation {
	if prefs.ReduceMotion {
		return ui.Animation{Duration: DurationInstant}
	}
	return ui.Animation{Duration: DurationNormal, Ease: ui.EaseOut}
}

// AnimSlow returns a relaxed easing curve, collapsing to instant under ReduceMotion.
func AnimSlow(prefs ui.Preferences) ui.Animation {
	if prefs.ReduceMotion {
		return ui.Animation{Duration: DurationInstant}
	}
	return ui.Animation{Duration: DurationSlow, Ease: ui.EaseOut}
}

// AnimSpring returns a snappy spring curve, collapsing to instant under ReduceMotion.
func AnimSpring(prefs ui.Preferences) ui.Animation {
	if prefs.ReduceMotion {
		return ui.Animation{Duration: DurationInstant}
	}
	return ui.Snappy
}

// TransitionFor returns a transition honoring ReduceMotion (non-motion opacity fade only).
func TransitionFor(prefs ui.Preferences, d time.Duration) *ui.Transition {
	if prefs.ReduceMotion {
		return &ui.Transition{
			Opacity: true,
			Colors:  true,
			Animation: ui.Animation{
				Duration:  DurationFast,
				Ease:      ui.EaseOut,
				NonMotion: true,
			},
		}
	}
	return &ui.Transition{
		Colors:  true,
		Opacity: true,
		Pose:    true,
		Animation: ui.Animation{
			Duration: d,
			Ease:     ui.EaseOut,
		},
	}
}

// TransitionHover returns a shared hover/state color & opacity transition attribute.
func TransitionHover() s.Attr {
	return ui.Animate(hoverTransition)
}

// TransitionPanel returns a shared overlay/popover/dialog enter-exit transition attribute.
// MyGO automatically disables Pose motion under ReduceMotion while preserving opacity fade.
func TransitionPanel() s.Attr {
	return ui.Animate(panelTransition)
}

// TransitionSwitch returns a shared switch thumb/track transition attribute.
func TransitionSwitch() s.Attr {
	return ui.Animate(switchTransition)
}
