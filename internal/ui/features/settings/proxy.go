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
		if address.Peek() != addr {
			address.Set(addr)
		}
	})
	save := func() {
		v := ""
		switch selected.Peek() {
		case "off":
			v = "off"
		case "manual":
			v = strings.TrimSpace(address.Peek())
			if v == "" || v == "off" {
				kit.NotifyError(i18n.T("errors.generic"), i18n.T("settings.proxy_invalid"))
				return
			}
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
		kit.Button(i18n.T("presets.save"), save)
	})
	ui.DynamicOn(selected.Get, func(v string) {
		if v == "manual" {
			kit.SettingRow(i18n.T("settings.proxy_address"), "", func() {
				ui.Box().Style(s.Width(260)).Children(func() {
					kit.TextInput(address, kit.WithPlaceholder("http://127.0.0.1:7890"), kit.WithOnSubmit(save))
				})
			})
		}
	})
}
