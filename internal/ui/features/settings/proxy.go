package settings

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/kit"
)

func proxySettingParts(value string) (mode, address string) {
	switch value {
	case "":
		return "system", ""
	case "off":
		return "off", ""
	default:
		return "manual", value
	}
}

func renderNetworkProxy(store *app.Store) {
	mode, proxyAddress := proxySettingParts(store.Settings.NetworkProxy.Peek())
	selected := ui.NewSignal(mode)
	address := ui.NewSignal(proxyAddress)
	ui.Watch(func() string { return store.Settings.NetworkProxy.Get() }, func(v, _ string) {
		mode, addr := proxySettingParts(v)
		if selected.Peek() != mode {
			selected.Set(mode)
		}
		if mode == "manual" && address.Peek() != addr {
			address.Set(addr)
		}
	})
	ui.Watch(selected.Get, func(next, _ string) {
		var want string
		switch next {
		case "system":
			want = ""
		case "off":
			want = "off"
		default:
			return
		}
		if store.Settings.NetworkProxy.Peek() == want {
			return
		}
		if err := store.Settings.SetNetworkProxy(want); err != nil {
			prevMode, _ := proxySettingParts(store.Settings.NetworkProxy.Peek())
			selected.Set(prevMode)
			kit.NotifyError(i18n.T("errors.generic"), err.Error())
		}
	})
	saveManual := func() {
		v := strings.TrimSpace(address.Peek())
		if v == "" || v == "off" {
			kit.NotifyError(i18n.T("errors.generic"), i18n.T("settings.proxy_invalid"))
			return
		}
		if err := store.Settings.SetNetworkProxy(v); err != nil {
			msg := err.Error()
			if err == domain.ErrInvalidArgument {
				msg = i18n.T("settings.proxy_invalid")
			}
			kit.NotifyError(i18n.T("errors.generic"), msg)
			return
		}
		kit.Notify(i18n.T("settings.proxy_saved"))
	}
	kit.SettingRow(i18n.T("settings.network_proxy"), i18n.T("settings.proxy_hint"), func() {
		ui.Box().Style(s.Width(180)).Children(func() {
			kit.SelectNamed(selected, []string{"system", "manual", "off"}, func(v string) string {
				switch v {
				case "manual":
					return i18n.T("settings.proxy_manual")
				case "off":
					return i18n.T("settings.proxy_off")
				default:
					return i18n.T("settings.system")
				}
			}, kit.WithSelectLabel(i18n.T("settings.network_proxy")))
		})
	})
	ui.DynamicOn(selected.Get, func(v string) {
		if v == "manual" {
			kit.Divider()
			kit.SettingRow(i18n.T("settings.proxy_address"), "", func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Box().Style(s.Width(240)).Children(func() {
						kit.TextInput(address, kit.WithPlaceholder("http://127.0.0.1:7890"), kit.WithOnSubmit(saveManual))
					})
					kit.Button(i18n.T("common.save"), saveManual, kit.WithDisabledFunc(func() bool {
						cur := strings.TrimSpace(address.Get())
						return cur == "" || cur == store.Settings.NetworkProxy.Get()
					}))
				})
			})
		}
	})
}
