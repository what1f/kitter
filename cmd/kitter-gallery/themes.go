package main

import (
	"maps"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
)

func galleryThemes() []*domain.ResolvedTheme {
	return []*domain.ResolvedTheme{
		ds.DefaultTheme(),
		solidGlassTheme(),
		liquidGlassTheme(),
	}
}

func solidGlassTheme() *domain.ResolvedTheme {
	base := ds.DefaultTheme()
	lightColors := maps.Clone(base.Light.Colors)
	maps.Copy(lightColors, map[string]string{
		"window":         "#e4e6eb",
		"base":           "#e4e6eb",
		"sidebar":        "#ebedf2",
		"pane":           "#e4e6eb",
		"surface":        "#eceef2",
		"elevated":       "#eef0f4",
		"avatar":         "#dde0e5",
		"raised":         "#292e3812",
		"hover":          "#292e381a",
		"selected":       "#292e3817",
		"border":         "#292e3821",
		"border_strong":  "#292e3826",
		"text":           "#0d0d0d",
		"sidebar_text":   "#222222",
		"secondary":      "#0d0d0db8",
		"muted":          "#5b5b5b",
		"accent":         "#0060c1",
		"focus":          "#16161680",
		"primary":        "#161616",
		"on_primary":     "#fafafa",
		"success":        "#0a924b",
		"warning":        "#d87400",
		"danger":         "#e7000b",
		"danger_soft":    "#e7000b1f",
		"dialog_base":    "#eef0f4",
		"dialog_pane":    "#eef0f4",
		"dialog_surface": "#f3f4f7",
		"switch_track":   "#292e3826",
		"switch_thumb":   "#ffffff",
	})

	darkColors := maps.Clone(base.Dark.Colors)
	maps.Copy(darkColors, map[string]string{
		"window":         "#0d0d0d",
		"base":           "#0d0d0d",
		"sidebar":        "#080808",
		"pane":           "#0d0d0d",
		"surface":        "#1f1f1f",
		"elevated":       "#1c1c1c",
		"avatar":         "#2c2c2c",
		"raised":         "#ffffff12",
		"hover":          "#ffffff14",
		"selected":       "#ffffff12",
		"border":         "#ffffff1c",
		"border_strong":  "#ffffff21",
		"text":           "#fafafa",
		"sidebar_text":   "#dedede",
		"secondary":      "#fafafab8",
		"muted":          "#a4a4a4",
		"accent":         "#73b6fa",
		"focus":          "#ffffff66",
		"primary":        "#ebebeb",
		"on_primary":     "#121212",
		"success":        "#4ac777",
		"warning":        "#f79c40",
		"danger":         "#ff6467",
		"danger_soft":    "#ff64671f",
		"dialog_base":    "#1c1c1c",
		"dialog_pane":    "#1c1c1c",
		"dialog_surface": "#252525",
		"switch_track":   "#ffffff21",
		"switch_thumb":   "#f5f5f5",
	})

	return &domain.ResolvedTheme{
		ID:      "solid_glass",
		Name:    "Solid Glass",
		Extends: "standard",
		Builtin: true,
		Font:    base.Font,
		Text:    base.Text,
		Shape:   base.Shape,
		Size:    base.Size,
		Light: domain.ThemeModePalette{
			Colors:    lightColors,
			Materials: solidGlassMaterials(false),
		},
		Dark: domain.ThemeModePalette{
			Colors:    darkColors,
			Materials: solidGlassMaterials(true),
		},
	}
}

func solidGlassMaterials(dark bool) map[domain.ThemeMaterialKind]domain.MaterialSpec {
	if !dark {
		return map[domain.ThemeMaterialKind]domain.MaterialSpec{
			domain.MaterialPane: {
				BorderColor: "#3b42531a",
				Shadows: []domain.ShadowSpec{
					{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff73"},
					{Inset: true, X: 0, Y: 0, Blur: 0, Spread: 1, Color: "#ffffff26"},
					{X: 0, Y: 1, Blur: 2, Spread: 0, Color: "#1b21300f"},
					{X: 0, Y: 12, Blur: 32, Spread: -14, Color: "#1f2d4c47"},
				},
			},
			domain.MaterialPopover: {
				BorderColor: "#3b425338",
				Shadows: []domain.ShadowSpec{
					{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff73"},
					{Inset: true, X: 0, Y: -1, Blur: 0, Spread: 0, Color: "#3b425329"},
					{X: 0, Y: 24, Blur: 60, Spread: -18, Color: "#1f2d4c47"},
					{X: 0, Y: 6, Blur: 16, Spread: -6, Color: "#1b213024"},
				},
			},
			domain.MaterialDialog: {
				BorderColor: "#3b425338",
				Shadows: []domain.ShadowSpec{
					{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff73"},
					{Inset: true, X: 0, Y: -1, Blur: 0, Spread: 0, Color: "#3b425329"},
					{X: 0, Y: 24, Blur: 60, Spread: -18, Color: "#1f2d4c47"},
				},
			},
			domain.MaterialControl: {
				FillColor:   "#ffffff66",
				BorderColor: "#3b42531a",
				Shadows: []domain.ShadowSpec{
					{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff80"},
					{X: 0, Y: 1, Blur: 2, Spread: 0, Color: "#1b21300f"},
				},
			},
			domain.MaterialState: {
				FillColor: "#292e3817",
				Shadows: []domain.ShadowSpec{
					{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff66"},
					{Inset: true, X: 0, Y: 0, Blur: 0, Spread: 1, Color: "#292e3821"},
				},
			},
			domain.MaterialPrimary: {
				BorderColor: "#1616164c",
				Shadows: []domain.ShadowSpec{
					{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff4c"},
					{Inset: true, X: 0, Y: -1, Blur: 0, Spread: 0, Color: "#00000073"},
					{X: 0, Y: 2, Blur: 4, Spread: 0, Color: "#1b21300f"},
				},
			},
			domain.MaterialField: {
				FillColor:   "#ffffff66",
				BorderColor: "#292e3824",
				Shadows: []domain.ShadowSpec{
					{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff99"},
				},
			},
			domain.MaterialWell: {
				Shadows: []domain.ShadowSpec{
					{Inset: true, X: 0, Y: 1, Blur: 3, Spread: 0, Color: "#1f2d4c24"},
					{X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffffd9"},
				},
			},
		}
	}

	return map[domain.ThemeMaterialKind]domain.MaterialSpec{
		domain.MaterialPane: {
			BorderColor: "#ffffff0f",
			Shadows: []domain.ShadowSpec{
				{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff29"},
				{Inset: true, X: 0, Y: 0, Blur: 0, Spread: 1, Color: "#ffffff0a"},
				{X: 0, Y: 1, Blur: 2, Spread: 0, Color: "#0000001a"},
				{X: 0, Y: 12, Blur: 32, Spread: -14, Color: "#00000099"},
			},
		},
		domain.MaterialPopover: {
			BorderColor: "#ffffff0f",
			Shadows: []domain.ShadowSpec{
				{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff29"},
				{X: 0, Y: 24, Blur: 60, Spread: -18, Color: "#00000099"},
				{X: 0, Y: 6, Blur: 16, Spread: -6, Color: "#00000038"},
			},
		},
		domain.MaterialDialog: {
			BorderColor: "#ffffff0f",
			Shadows: []domain.ShadowSpec{
				{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff29"},
				{X: 0, Y: 24, Blur: 60, Spread: -18, Color: "#00000099"},
			},
		},
		domain.MaterialControl: {
			FillColor:   "#ffffff12",
			BorderColor: "#ffffff0f",
			Shadows: []domain.ShadowSpec{
				{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff1c"},
				{X: 0, Y: 1, Blur: 2, Spread: 0, Color: "#0000001a"},
			},
		},
		domain.MaterialState: {
			FillColor: "#ffffff12",
			Shadows: []domain.ShadowSpec{
				{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff1c"},
				{Inset: true, X: 0, Y: 0, Blur: 0, Spread: 1, Color: "#ffffff0f"},
			},
		},
		domain.MaterialPrimary: {
			BorderColor: "#ffffff42",
			Shadows: []domain.ShadowSpec{
				{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff"},
				{Inset: true, X: 0, Y: -1, Blur: 0, Spread: 0, Color: "#00000038"},
				{X: 0, Y: 2, Blur: 4, Spread: 0, Color: "#0000001a"},
			},
		},
		domain.MaterialField: {
			FillColor:   "#ffffff0f",
			BorderColor: "#ffffff14",
			Shadows: []domain.ShadowSpec{
				{Inset: true, X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff26"},
			},
		},
		domain.MaterialWell: {
			Shadows: []domain.ShadowSpec{
				{Inset: true, X: 0, Y: 1, Blur: 3, Spread: 0, Color: "#00000061"},
				{X: 0, Y: 1, Blur: 0, Spread: 0, Color: "#ffffff17"},
			},
		},
	}
}

func liquidGlassTheme() *domain.ResolvedTheme {
	sg := solidGlassTheme()
	sg.ID = "liquid_glass"
	sg.Name = "Liquid Glass"
	sg.Extends = "solid_glass"

	enableGlass := func(m map[domain.ThemeMaterialKind]domain.MaterialSpec, dark bool) {
		tint := "#ffffff18"
		if dark {
			tint = "#ffffff0d"
		}
		setGlass := func(kind domain.ThemeMaterialKind, style string, clarity float32) {
			spec := m[kind]
			spec.Glass = &domain.GlassSpec{
				Enabled: true,
				Style:   style,
				Clarity: clarity,
				Tint:    tint,
			}
			m[kind] = spec
		}
		setGlass(domain.MaterialSidebar, "regular", 0.35)
		setGlass(domain.MaterialPopover, "regular", 0.15)
		setGlass(domain.MaterialDialog, "regular", 0.15)
		setGlass(domain.MaterialControl, "regular", 0.25)
	}

	enableGlass(sg.Light.Materials, false)
	enableGlass(sg.Dark.Materials, true)
	return sg
}
