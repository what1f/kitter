package ds

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
)

// SurfaceOptions customizes how ApplySurfaceWith attaches surface layers.
type SurfaceOptions struct {
	Interactive bool
	Radius      float32
	NoBorder    bool
	NoFill      bool
	SkipTexture bool
	SkipFrame   bool
}

// ApplySurface binds the unified material rendering pipeline to el:
//   - solid fill / linear gradient / 1px border / outer & inset shadows via Element.BaseStyle
//   - Liquid Glass / ScrollEdge via github.com/egoist/mygo/plugins/glass (respecting ReduceTransparency)
//   - tiled Texture & 9-slice Frame via Element.Draw / Element.DrawOver + Element.Cache()
func ApplySurface(el ui.Element, skin *ui.Signal[*ResolvedSkin], kind domain.ThemeMaterialKind) ui.Element {
	return ApplySurfaceWith(el, skin, kind, SurfaceOptions{})
}

// ApplySurfaceWith applies the unified surface pipeline with explicit behavioral options.
func ApplySurfaceWith(el ui.Element, skin *ui.Signal[*ResolvedSkin], kind domain.ThemeMaterialKind, opts SurfaceOptions) ui.Element {
	if skin == nil {
		return el
	}

	el.Style(s.Dynamic(func() s.Attr {
		sk := skinOrDefault(skin.Get())
		mat := sk.Material(kind)
		prefs := currentPrefs()
		glassActive := mat.Glass != nil && mat.Glass.Enabled && !prefs.ReduceTransparency

		attrs := make([]s.Attr, 0, 6)
		if opts.Radius > 0 {
			attrs = append(attrs, s.Radius(opts.Radius))
		}

		if !opts.NoFill && !glassActive {
			frameReplacesFill := !opts.SkipFrame && mat.Frame != nil && mat.Frame.Bitmap != nil && mat.Frame.Fill
			if !frameReplacesFill {
				switch {
				case mat.FillGradient != nil:
					attrs = append(attrs, ui.GradientFill(*mat.FillGradient))
				case mat.HasFill:
					attrs = append(attrs, s.Background(mat.FillColor))
				default:
					if fb := sk.FallbackFill(kind); fb != (s.Color{}) {
						attrs = append(attrs, s.Background(fb))
					}
				}
			}
		}

		frameReplacesBorder := !opts.SkipFrame && mat.Frame != nil && mat.Frame.Bitmap != nil
		if !opts.NoBorder && !frameReplacesBorder {
			switch {
			case mat.HasBorder:
				attrs = append(attrs, s.BorderWidth(sk.Shape.Border), s.BorderColor(mat.BorderColor))
			default:
				if fb := sk.FallbackBorder(kind); fb != (s.Color{}) {
					attrs = append(attrs, s.BorderWidth(sk.Shape.Border), s.BorderColor(fb))
				}
			}
		}

		if len(mat.Shadows) > 0 {
			attrs = append(attrs, s.Shadow(mat.Shadows))
		}
		if len(attrs) == 0 {
			return s.Attr{}
		}
		return s.Of(attrs...)
	}))

	el.MaterialFunc(func() ui.Material {
		sk := skinOrDefault(skin.Get())
		mat := sk.Material(kind)
		if mat.Glass == nil || !mat.Glass.Enabled {
			return nil
		}
		if currentPrefs().ReduceTransparency {
			return nil
		}
		switch mat.Glass.ScrollEdge {
		case "soft":
			return glass.ScrollEdge{Background: sk.Colors.Base}
		case "hard":
			return glass.ScrollEdge{Hard: true, Background: sk.Colors.Base}
		default:
			return glass.Glass{
				Style:       mat.Glass.Style,
				Clarity:     mat.Glass.Clarity,
				Tint:        mat.Glass.Tint,
				Interactive: opts.Interactive,
			}
		}
	})

	if !opts.SkipTexture || !opts.SkipFrame {
		attachBitmapLayers(el, skin, kind, opts)
	}
	return el
}

func attachBitmapLayers(el ui.Element, skin *ui.Signal[*ResolvedSkin], kind MaterialKind, opts SurfaceOptions) {
	initial := skinOrDefault(skin.Peek()).Material(kind)
	if (!opts.SkipTexture && initial.Texture != nil && initial.Texture.Bitmap != nil) ||
		(!opts.SkipFrame && initial.Frame != nil && initial.Frame.Bitmap != nil) {
		el.Cache()
	}

	el.Draw(func(p *ui.Painter, r ui.Rect) {
		sk := skinOrDefault(skin.Peek())
		mat := sk.Material(kind)
		radius := resolveSurfaceRadius(sk, kind, opts.Radius)
		if !opts.SkipTexture && mat.Texture != nil && mat.Texture.Bitmap != nil {
			PaintTexture(p, r, radius, mat.Texture)
		}
		if !opts.SkipFrame && mat.Frame != nil && mat.Frame.Bitmap != nil && mat.Frame.Fill {
			PaintNineSliceCenter(p, r, radius, mat.Frame)
		}
	})

	if !opts.SkipFrame {
		el.DrawOver(func(p *ui.Painter, r ui.Rect) {
			sk := skinOrDefault(skin.Peek())
			mat := sk.Material(kind)
			if mat.Frame != nil && mat.Frame.Bitmap != nil {
				PaintNineSliceEdges(p, r, mat.Frame)
			}
		})
	}

	ui.Effect(func() {
		skin.Get()
		el.Repaint()
	})
}

// PaintTexture tiles tex across r inside a rounded clip region.
func PaintTexture(p *ui.Painter, r ui.Rect, radius float32, tex *ResolvedTexture) {
	if tex == nil || tex.Bitmap == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	bw, bh := tex.Bitmap.Size()
	if bw <= 0 || bh <= 0 {
		return
	}
	tileW := tex.Size
	if tileW <= 0 {
		tileW = float32(bw)
	}
	tileH := tileW * float32(bh) / float32(bw)
	if tileH <= 0 {
		tileH = tileW
	}

	src := ui.Rect{W: float32(bw), H: float32(bh)}
	var opts []ui.ImageOptions
	if tex.Opacity > 0 && tex.Opacity < 1 {
		opts = []ui.ImageOptions{{Tint: s.RGBA(255, 255, 255, tex.Opacity)}}
	}
	p.Clip(r, radius, func() {
		for y := r.Y; y < r.Y+r.H; y += tileH {
			for x := r.X; x < r.X+r.W; x += tileW {
				dst := ui.Rect{X: x, Y: y, W: tileW, H: tileH}
				p.ImageRegion(tex.Bitmap, src, dst, opts...)
			}
		}
	})
}

// PaintNineSliceCenter draws the inner center patch of a 9-slice frame when Frame.Fill is enabled.
func PaintNineSliceCenter(p *ui.Painter, r ui.Rect, radius float32, fr *ResolvedFrame) {
	if fr == nil || fr.Bitmap == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	bw, bh := fr.Bitmap.Size()
	if bw <= 0 || bh <= 0 {
		return
	}
	st, sr, sb, sl := fr.Slice[0], fr.Slice[1], fr.Slice[2], fr.Slice[3]
	wt, wr, wb, wl := fr.Width[0], fr.Width[1], fr.Width[2], fr.Width[3]

	srcCenter := ui.Rect{X: sl, Y: st, W: float32(bw) - sl - sr, H: float32(bh) - st - sb}
	dstCenter := ui.Rect{X: r.X + wl, Y: r.Y + wt, W: r.W - wl - wr, H: r.H - wt - wb}
	if srcCenter.W <= 0 || srcCenter.H <= 0 || dstCenter.W <= 0 || dstCenter.H <= 0 {
		return
	}
	p.Clip(r, radius, func() {
		p.ImageRegion(fr.Bitmap, srcCenter, dstCenter)
	})
}

// PaintNineSliceEdges draws the 4 corners and 4 edges (stretched or tiled) of a 9-slice frame.
func PaintNineSliceEdges(p *ui.Painter, r ui.Rect, fr *ResolvedFrame) {
	if fr == nil || fr.Bitmap == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	bw, bh := fr.Bitmap.Size()
	if bw <= 0 || bh <= 0 {
		return
	}
	fw, fh := float32(bw), float32(bh)
	st, sr, sb, sl := fr.Slice[0], fr.Slice[1], fr.Slice[2], fr.Slice[3]
	wt, wr, wb, wl := fr.Width[0], fr.Width[1], fr.Width[2], fr.Width[3]

	// Corners (unstretched).
	drawPart(p, fr.Bitmap, ui.Rect{X: 0, Y: 0, W: sl, H: st}, ui.Rect{X: r.X, Y: r.Y, W: wl, H: wt})
	drawPart(p, fr.Bitmap, ui.Rect{X: fw - sr, Y: 0, W: sr, H: st}, ui.Rect{X: r.X + r.W - wr, Y: r.Y, W: wr, H: wt})
	drawPart(p, fr.Bitmap, ui.Rect{X: 0, Y: fh - sb, W: sl, H: sb}, ui.Rect{X: r.X, Y: r.Y + r.H - wb, W: wl, H: wb})
	drawPart(p, fr.Bitmap, ui.Rect{X: fw - sr, Y: fh - sb, W: sr, H: sb}, ui.Rect{X: r.X + r.W - wr, Y: r.Y + r.H - wb, W: wr, H: wb})

	midSrcW := fw - sl - sr
	midSrcH := fh - st - sb
	midDstW := r.W - wl - wr
	midDstH := r.H - wt - wb

	// Top & bottom edges.
	if midSrcW > 0 && midDstW > 0 {
		drawEdgeH(p, fr.Bitmap, ui.Rect{X: sl, Y: 0, W: midSrcW, H: st}, ui.Rect{X: r.X + wl, Y: r.Y, W: midDstW, H: wt}, fr.Repeat)
		drawEdgeH(p, fr.Bitmap, ui.Rect{X: sl, Y: fh - sb, W: midSrcW, H: sb}, ui.Rect{X: r.X + wl, Y: r.Y + r.H - wb, W: midDstW, H: wb}, fr.Repeat)
	}
	// Left & right edges.
	if midSrcH > 0 && midDstH > 0 {
		drawEdgeV(p, fr.Bitmap, ui.Rect{X: 0, Y: st, W: sl, H: midSrcH}, ui.Rect{X: r.X, Y: r.Y + wt, W: wl, H: midDstH}, fr.Repeat)
		drawEdgeV(p, fr.Bitmap, ui.Rect{X: fw - sr, Y: st, W: sr, H: midSrcH}, ui.Rect{X: r.X + r.W - wr, Y: r.Y + wt, W: wr, H: midDstH}, fr.Repeat)
	}
}

func drawPart(p *ui.Painter, bmp *ui.Bitmap, src, dst ui.Rect) {
	if src.W > 0 && src.H > 0 && dst.W > 0 && dst.H > 0 {
		p.ImageRegion(bmp, src, dst)
	}
}

func drawEdgeH(p *ui.Painter, bmp *ui.Bitmap, src, dst ui.Rect, repeat bool) {
	if !repeat || src.W <= 0 || dst.H <= 0 {
		drawPart(p, bmp, src, dst)
		return
	}
	step := src.W * (dst.H / max(src.H, 1))
	if step < 1 {
		drawPart(p, bmp, src, dst)
		return
	}
	p.Clip(dst, 0, func() {
		for x := dst.X; x < dst.X+dst.W; x += step {
			p.ImageRegion(bmp, src, ui.Rect{X: x, Y: dst.Y, W: step, H: dst.H})
		}
	})
}

func drawEdgeV(p *ui.Painter, bmp *ui.Bitmap, src, dst ui.Rect, repeat bool) {
	if !repeat || src.H <= 0 || dst.W <= 0 {
		drawPart(p, bmp, src, dst)
		return
	}
	step := src.H * (dst.W / max(src.W, 1))
	if step < 1 {
		drawPart(p, bmp, src, dst)
		return
	}
	p.Clip(dst, 0, func() {
		for y := dst.Y; y < dst.Y+dst.H; y += step {
			p.ImageRegion(bmp, src, ui.Rect{X: dst.X, Y: y, W: dst.W, H: step})
		}
	})
}

func resolveSurfaceRadius(sk *ResolvedSkin, kind MaterialKind, override float32) float32 {
	if override > 0 {
		return override
	}
	switch kind {
	case MaterialDialog:
		return sk.Shape.RadiusModal
	case MaterialPane:
		return sk.Shape.RadiusXL
	case MaterialPopover:
		return sk.Shape.RadiusLG
	case MaterialControl, MaterialPrimary, MaterialField, MaterialState, MaterialWell:
		return sk.Shape.RadiusMD
	default:
		return 0
	}
}

func skinOrDefault(sk *ResolvedSkin) *ResolvedSkin {
	if sk != nil {
		return sk
	}
	return DefaultLightSkin()
}

func currentPrefs() ui.Preferences {
	if c := ui.Current(); c != nil {
		return c.Preferences()
	}
	return ui.Preferences{}
}
