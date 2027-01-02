package skills

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

// addSkillDialog renders the 520px Source-plugin-driven Add Skill modal.
// Enabled Source plugins are read reactively from store.Sources.Sources in priority order,
// and the input step adapts dynamically to each plugin's InputKind (address/file/dir/scan).
func addSkillDialog(store *app.Store, state *pageState) {
	sourceID := ui.NewSignal("")
	address := ui.NewSignal("")
	pickedPath := ui.NewSignal("")
	scanning := ui.NewSignal(false)
	scannedOnce := ui.NewSignal(false)
	importing := ui.NewSignal(false)
	errMsg := ui.NewSignal("")
	candidates := ui.NewSignalFunc[[]domain.SourceCandidate](nil, nil)
	isKnownSource := ui.NewSignal(false)
	activeTrackedKey := ui.NewSignal("")
	selected := ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil)
	groupName := ui.NewSignal("")
	suggestedGroup := ui.NewSignal("")
	groupMenuOpen := ui.NewSignal(false)
	creatingGroup := ui.NewSignal(false)
	newGroupDraft := ui.NewSignal("")
	newGroupErr := ui.NewSignal("")

	var (
		activeSession *app.SourceScanSession
		scanSeq       uint64
		skipNextWatch bool
	)

	closeSession := func() {
		if activeSession != nil {
			_ = activeSession.Close()
			activeSession = nil
		}
	}
	ui.OnCleanup(closeSession)

	resetScan := func() {
		scanSeq++
		closeSession()
		scanning.Set(false)
		scannedOnce.Set(false)
		candidates.Set(nil)
		isKnownSource.Set(false)
		activeTrackedKey.Set("")
		selected.Set(map[string]bool{})
		groupName.Set("")
		suggestedGroup.Set("")
		groupMenuOpen.Set(false)
		creatingGroup.Set(false)
		newGroupDraft.Set("")
		newGroupErr.Set("")
		errMsg.Set("")
	}

	applyScanSession := func(sess *app.SourceScanSession, trackedKey string) {
		activeSession = sess
		list := sess.Candidates()
		sel := make(map[string]bool, len(list))
		for _, c := range list {
			if c.Status == domain.CandidateStatusNew || c.Status == "" {
				sel[c.Name] = true
			}
		}
		isKnownSource.Set(sess.IsKnownSource())
		activeTrackedKey.Set(trackedKey)
		selected.Set(sel)
		defGroup := strings.TrimSpace(sess.DefaultGroupName())
		suggestedGroup.Set(defGroup)
		groupName.Set(defGroup)
		candidates.Set(list)
	}

	enabledSources := func(reactive bool) []domain.SourcePluginDescriptor {
		all := store.Sources.Sources.Peek()
		if reactive {
			all = store.Sources.Sources.Get()
		}
		out := make([]domain.SourcePluginDescriptor, 0, len(all))
		for _, d := range all {
			if d.Enabled {
				out = append(out, d)
			}
		}
		return out
	}

	findSource := func(id string, reactive bool) (domain.SourcePluginDescriptor, bool) {
		for _, d := range enabledSources(reactive) {
			if d.ID == id {
				return d, true
			}
		}
		return domain.SourcePluginDescriptor{}, false
	}

	runScanWith := func(sid, input string) {
		desc, ok := findSource(sid, false)
		trimmed := strings.TrimSpace(input)
		if !ok || (desc.InputKind != domain.SourceInputScan && trimmed == "") {
			return
		}
		resetScan()
		seq := scanSeq
		scanning.Set(true)
		store.Sources.ScanSourceAsync(context.Background(), sid, trimmed, func(sess *app.SourceScanSession, err error) {
			if seq != scanSeq || !state.addOpen.Peek() {
				if sess != nil {
					_ = sess.Close()
				}
				return
			}
			scanning.Set(false)
			scannedOnce.Set(true)
			if err != nil {
				errMsg.Set(err.Error())
				return
			}
			applyScanSession(sess, "")
		})
	}

	runRescanTracked := func(ts domain.TrackedSource) {
		resetScan()
		seq := scanSeq
		scanning.Set(true)
		activeTrackedKey.Set(ts.Key)
		if desc, ok := findSource(ts.SourceID, false); ok {
			switch desc.InputKind {
			case domain.SourceInputDir, domain.SourceInputFile:
				pickedPath.Set(ts.DisplayInput)
			default:
				address.Set(ts.DisplayInput)
			}
		} else {
			address.Set(ts.DisplayInput)
		}
		store.Sources.RescanTrackedSourceAsync(context.Background(), ts.Key, func(sess *app.SourceScanSession, resolved domain.TrackedSource, err error) {
			if seq != scanSeq || !state.addOpen.Peek() {
				if sess != nil {
					_ = sess.Close()
				}
				return
			}
			scanning.Set(false)
			scannedOnce.Set(true)
			if err != nil {
				errMsg.Set(err.Error())
				return
			}
			applyScanSession(sess, resolved.Key)
		})
	}

	runImport := func() {
		if activeSession == nil || importing.Peek() {
			return
		}
		selMap := selected.Peek()
		var names []string
		for _, c := range candidates.Peek() {
			if selMap[c.Name] {
				names = append(names, c.Name)
			}
		}
		if len(names) == 0 {
			return
		}
		importing.Set(true)
		ch := activeSession.Import(names, strings.TrimSpace(groupName.Peek()))
		go func() {
			err := <-ch
			store.Post(func() {
				importing.Set(false)
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				closeSession()
				state.addOpen.Set(false)
			})
		}()
	}

	ui.Watch(state.addOpen.Get, func(open, _ bool) {
		resetScan()
		address.Set("")
		pickedPath.Set("")
		if !open {
			state.addRescanKey.Set("")
			sourceID.Set("")
			return
		}
		if rescanKey := strings.TrimSpace(state.addRescanKey.Peek()); rescanKey != "" {
			if ts, ok := findTrackedSourceByKey(store, rescanKey, false); ok {
				if sourceID.Peek() != ts.SourceID {
					skipNextWatch = true
					sourceID.Set(ts.SourceID)
				}
				runRescanTracked(ts)
				return
			}
		}
		if enabled := enabledSources(false); len(enabled) > 0 {
			sourceID.Set(enabled[0].ID)
			if enabled[0].InputKind == domain.SourceInputScan {
				runScanWith(enabled[0].ID, "")
			}
		}
	})

	ui.Watch(sourceID.Get, func(next, prev string) {
		if skipNextWatch {
			skipNextWatch = false
			return
		}
		if !state.addOpen.Peek() || next == "" || next == prev {
			return
		}
		resetScan()
		pickedPath.Set("")
		if desc, ok := findSource(next, false); ok && desc.InputKind == domain.SourceInputScan {
			runScanWith(next, "")
		}
	})

	sourceIDs := func() []string {
		list := enabledSources(false)
		ids := make([]string, 0, len(list))
		for _, d := range list {
			ids = append(ids, d.ID)
		}
		return ids
	}

	kit.DialogSized(state.addOpen, 520, i18n.T("common.add_skill"), func() {
		kit.Field(i18n.T("add.source"), func() {
			kit.SelectNamed(sourceID, sourceIDs, func(id string) string {
				if desc, ok := findSource(id, false); ok {
					return desc.Name
				}
				return id
			})
		})

		ui.Dynamic(func() {
			desc, ok := findSource(sourceID.Get(), true)
			if !ok {
				return
			}
			switch desc.InputKind {
			case domain.SourceInputFile:
				renderFileSourceInput(store, desc, pickedPath, func(p string) {
					pickedPath.Set(p)
					runScanWith(desc.ID, p)
				})
			case domain.SourceInputDir:
				renderDirSourceInput(store, pickedPath, func(p string) {
					pickedPath.Set(p)
					runScanWith(desc.ID, p)
				})
			case domain.SourceInputScan:
				renderScanSourceInput(desc, scanning, scannedOnce, candidates, func() {
					runScanWith(desc.ID, "")
				})
			default:
				renderAddressSourceInput(desc, address, scanning, func() {
					runScanWith(sourceID.Peek(), address.Peek())
				})
			}
			renderTrackedSourceChips(store, desc.ID, scanning, importing, runRescanTracked)
		})

		ui.Show(scanning.Get, func() {
			kit.MutedText(i18n.T("add.scanning_skills"))
		})

		kit.FieldError(errMsg)

		ui.Dynamic(func() {
			list := candidates.Get()
			if len(list) == 0 {
				return
			}
			renderCandidateList(list, isKnownSource.Get(), selected)
			hasSelectable := false
			for _, c := range list {
				if c.Status != domain.CandidateStatusInstalled {
					hasSelectable = true
					break
				}
			}
			if hasSelectable {
				renderAddGroupField(store, groupName, suggestedGroup, groupMenuOpen, creatingGroup, newGroupDraft, newGroupErr, importing)
			} else {
				kit.MutedText(i18n.T("add.all_already_added"))
			}
		})
	}, func() {
		ui.Dynamic(func() {
			key := activeTrackedKey.Get()
			if key == "" {
				return
			}
			ts, ok := findTrackedSourceByKey(store, key, true)
			if !ok || len(ts.PendingNewSkills) == 0 {
				return
			}
			kit.GhostButton(i18n.T("add.dismiss_new"), func() {
				if importing.Peek() || scanning.Peek() {
					return
				}
				seq := scanSeq
				dismissKey := ts.Key
				dismissCh := store.Sources.DismissSourceNewSkills(dismissKey)
				store.Go(func() {
					err := <-dismissCh
					store.Post(func() {
						if seq != scanSeq || !state.addOpen.Peek() || activeTrackedKey.Peek() != dismissKey {
							return
						}
						if err != nil {
							errMsg.Set(err.Error())
							return
						}
						closeSession()
						state.addOpen.Set(false)
					})
				})
			}, kit.WithDisabledFunc(func() bool {
				return importing.Get() || scanning.Get()
			}))
		})
		kit.GhostButton(i18n.T("common.cancel"), func() { state.addOpen.Set(false) })
		kit.PrimaryButton(i18n.T("agent_manage.add_button"), runImport, kit.WithDisabledFunc(func() bool {
			if importing.Get() || scanning.Get() {
				return true
			}
			for _, on := range selected.Get() {
				if on {
					return false
				}
			}
			return true
		}))
	})
}

func renderAddressSourceInput(desc domain.SourcePluginDescriptor, address *ui.Signal[string], scanning *ui.Signal[bool], onScan func()) {
	locale := i18n.LocaleFor(i18n.CurrentLanguage())
	label := firstNonEmpty(domain.LocalizedText(desc.InputLabel, desc.InputLabelI18n, locale), i18n.T("add.address"))
	ph := firstNonEmpty(domain.LocalizedText(desc.InputPlaceholder, desc.InputPlaceholderI18n, locale), i18n.T("add.source_placeholder"))
	kit.Field(label, func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				kit.TextInput(address, kit.WithPlaceholder(ph), kit.WithOnSubmit(onScan))
			})
			kit.Button(i18n.T("add.scan"), onScan, kit.WithDisabledFunc(func() bool {
				return scanning.Get() || strings.TrimSpace(address.Get()) == ""
			}))
		})
	})
}

func renderFileSourceInput(store *app.Store, desc domain.SourcePluginDescriptor, pickedPath *ui.Signal[string], onPicked func(string)) {
	locale := i18n.LocaleFor(i18n.CurrentLanguage())
	title := firstNonEmpty(domain.LocalizedText(desc.InputLabel, desc.InputLabelI18n, locale), i18n.T("add.choose_file"))
	if p := strings.TrimSpace(pickedPath.Get()); p != "" {
		title = abbreviateHome(p, store.HomeDir())
	}
	subtitle := i18n.T("add.archive_hint")
	if len(desc.FileExtensions) > 0 {
		subtitle = strings.Join(desc.FileExtensions, " ")
	}
	kit.DropAreaCard(title, subtitle, i18n.T("add.choose_file"), ds.IconArchive, func() {
		opts := mygo.OpenDialogOptions{Title: i18n.T("add.choose_file"), Filters: buildSourceFileFilters(desc)}
		if paths, err := mygo.Dialog.Open(opts); err == nil && len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
			onPicked(paths[0])
		}
	}).OnFileDrop(func(files []string) {
		if len(files) > 0 && strings.TrimSpace(files[0]) != "" {
			onPicked(files[0])
		}
	})
}

func renderDirSourceInput(store *app.Store, pickedPath *ui.Signal[string], onPicked func(string)) {
	title := i18n.T("add.choose_skill_folder")
	if p := strings.TrimSpace(pickedPath.Get()); p != "" {
		title = abbreviateHome(p, store.HomeDir())
	}
	kit.DropAreaCard(title, i18n.T("add.local_copy_hint"), i18n.T("add.choose_skill_folder"), ds.IconFolder, func() {
		opts := mygo.OpenDialogOptions{Title: i18n.T("add.choose_skill_folder"), Directory: true}
		if paths, err := mygo.Dialog.Open(opts); err == nil && len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
			onPicked(paths[0])
		}
	}).OnFileDrop(func(files []string) {
		if len(files) > 0 && strings.TrimSpace(files[0]) != "" {
			onPicked(files[0])
		}
	})
}

func renderScanSourceInput(desc domain.SourcePluginDescriptor, scanning, scannedOnce *ui.Signal[bool], candidates *ui.Signal[[]domain.SourceCandidate], onRescan func()) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
		kit.MutedText(func() string {
			if !scanning.Get() && scannedOnce.Get() && len(candidates.Get()) == 0 {
				return i18n.T("add.adoption_empty")
			}
			return desc.Description
		}).Style(s.Grow(1), s.MinWidth(0))
		kit.Button(i18n.T("add.scan"), onRescan, kit.WithIcon(ds.IconRotateCW), kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(func() bool {
			return scanning.Get()
		}))
	})
}

func buildSourceFileFilters(desc domain.SourcePluginDescriptor) []mygo.FileFilter {
	exts := make([]string, 0, len(desc.FileExtensions))
	for _, raw := range desc.FileExtensions {
		if cleaned := strings.TrimPrefix(strings.TrimSpace(raw), "."); cleaned != "" {
			exts = append(exts, cleaned)
		}
	}
	if len(exts) == 0 {
		return nil
	}
	return []mygo.FileFilter{{Name: desc.Name, Extensions: exts}}
}

func firstNonEmpty(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}
	return b
}
