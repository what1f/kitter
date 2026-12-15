package skills

import (
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

type pageState struct {
	splitWidth *ui.Signal[float32]
	filterOpen *ui.Signal[bool]

	addOpen *ui.Signal[bool]

	installOpen      *ui.Signal[bool]
	installStorage   *ui.Signal[string]
	installSkillName *ui.Signal[string]

	groupsOpen            *ui.Signal[bool]
	renameGroupOpen       *ui.Signal[bool]
	renameGroupID         *ui.Signal[string]
	renameGroupName       *ui.Signal[string]
	deleteGroupOpen       *ui.Signal[bool]
	deleteGroupID         *ui.Signal[string]
	deleteGroupName       *ui.Signal[string]
	deleteGroupCount      *ui.Signal[int]
	deleteGroupWithSkills *ui.Signal[bool]

	tagsOpen      *ui.Signal[bool]
	renameTagOpen *ui.Signal[bool]
	renameTagID   *ui.Signal[domain.TagID]
	renameTagName *ui.Signal[string]
	deleteTagOpen *ui.Signal[bool]
	deleteTagID   *ui.Signal[domain.TagID]
	deleteTagName *ui.Signal[string]
	deleteTagMsg  *ui.Signal[string]

	renameSkillOpen    *ui.Signal[bool]
	renameSkillStorage *ui.Signal[string]
	renameSkillName    *ui.Signal[string]
	deleteSkillOpen    *ui.Signal[bool]
	deleteSkillStorage *ui.Signal[string]
	deleteSkillName    *ui.Signal[string]

	moveGroupOpen    *ui.Signal[bool]
	moveGroupStorage *ui.Signal[string]
	moveGroupName    *ui.Signal[string]

	assignTagsOpen    *ui.Signal[bool]
	assignTagsStorage *ui.Signal[string]
	assignTagsName    *ui.Signal[string]

	copyConflictOpen  *ui.Signal[bool]
	copyConflictSkill *ui.Signal[string]
	copyConflictPaths *ui.Signal[[]string]
	copyConflictRetry func() <-chan error
}

func newPageState() *pageState {
	return &pageState{
		splitWidth:            ui.NewSignal[float32](280),
		filterOpen:            ui.NewSignal(false),
		addOpen:               ui.NewSignal(false),
		installOpen:           ui.NewSignal(false),
		installStorage:        ui.NewSignal(""),
		installSkillName:      ui.NewSignal(""),
		groupsOpen:            ui.NewSignal(false),
		renameGroupOpen:       ui.NewSignal(false),
		renameGroupID:         ui.NewSignal(""),
		renameGroupName:       ui.NewSignal(""),
		deleteGroupOpen:       ui.NewSignal(false),
		deleteGroupID:         ui.NewSignal(""),
		deleteGroupName:       ui.NewSignal(""),
		deleteGroupCount:      ui.NewSignal(0),
		deleteGroupWithSkills: ui.NewSignal(false),
		tagsOpen:              ui.NewSignal(false),
		renameTagOpen:         ui.NewSignal(false),
		renameTagID:           ui.NewSignal(domain.TagID(0)),
		renameTagName:         ui.NewSignal(""),
		deleteTagOpen:         ui.NewSignal(false),
		deleteTagID:           ui.NewSignal(domain.TagID(0)),
		deleteTagName:         ui.NewSignal(""),
		deleteTagMsg:          ui.NewSignal(""),
		renameSkillOpen:       ui.NewSignal(false),
		renameSkillStorage:    ui.NewSignal(""),
		renameSkillName:       ui.NewSignal(""),
		deleteSkillOpen:       ui.NewSignal(false),
		deleteSkillStorage:    ui.NewSignal(""),
		deleteSkillName:       ui.NewSignal(""),
		moveGroupOpen:         ui.NewSignal(false),
		moveGroupStorage:      ui.NewSignal(""),
		moveGroupName:         ui.NewSignal(""),
		assignTagsOpen:        ui.NewSignal(false),
		assignTagsStorage:     ui.NewSignal(""),
		assignTagsName:        ui.NewSignal(""),
		copyConflictOpen:      ui.NewSignal(false),
		copyConflictSkill:     ui.NewSignal(""),
		copyConflictPaths:     ui.NewSignalFunc[[]string](nil, nil),
	}
}

func (st *pageState) openInstall(storage, name string) {
	st.installStorage.Set(storage)
	st.installSkillName.Set(name)
	st.installOpen.Set(true)
}

func (st *pageState) openRenameSkill(storage, name string) {
	st.renameSkillStorage.Set(storage)
	st.renameSkillName.Set(name)
	st.renameSkillOpen.Set(true)
}

func (st *pageState) openDeleteSkill(storage, name string) {
	st.deleteSkillStorage.Set(storage)
	st.deleteSkillName.Set(name)
	st.deleteSkillOpen.Set(true)
}

func (st *pageState) openMoveGroup(storage, name string) {
	st.moveGroupStorage.Set(storage)
	st.moveGroupName.Set(name)
	st.moveGroupOpen.Set(true)
}

func (st *pageState) openAssignTags(storage, name string) {
	st.assignTagsStorage.Set(storage)
	st.assignTagsName.Set(name)
	st.assignTagsOpen.Set(true)
}

func (st *pageState) openCopyConflict(skill string, paths []string, onForce func() <-chan error) {
	st.copyConflictSkill.Set(skill)
	st.copyConflictPaths.Set(append([]string(nil), paths...))
	st.copyConflictRetry = onForce
	st.copyConflictOpen.Set(true)
}

func (st *pageState) openRenameGroup(g domain.SkillGroup) {
	st.renameGroupID.Set(g.ID)
	st.renameGroupName.Set(g.Name)
	st.renameGroupOpen.Set(true)
}

func (st *pageState) openDeleteGroup(store *app.Store, g domain.SkillGroup) {
	count := 0
	for _, it := range store.Skills.Items.Peek() {
		if it.Record.GroupID != nil && *it.Record.GroupID == g.ID {
			count++
		}
	}
	st.deleteGroupID.Set(g.ID)
	st.deleteGroupName.Set(g.Name)
	st.deleteGroupCount.Set(count)
	st.deleteGroupWithSkills.Set(false)
	st.deleteGroupOpen.Set(true)
}

func (st *pageState) openRenameTag(tag domain.Tag) {
	st.renameTagID.Set(tag.ID)
	st.renameTagName.Set(tag.Name)
	st.renameTagOpen.Set(true)
}

func (st *pageState) openDeleteTag(store *app.Store, tag domain.Tag) {
	hasChildren := false
	childSet := map[domain.TagID]bool{tag.ID: true}
	for _, t := range store.Skills.Tags.Peek() {
		if t.Parent != nil && *t.Parent == tag.ID {
			hasChildren = true
			childSet[t.ID] = true
		}
	}
	affected := 0
	for _, ids := range store.Skills.TagAssignments.Peek() {
		for _, id := range ids {
			if childSet[id] {
				affected++
				break
			}
		}
	}
	var msg string
	if hasChildren {
		msg = i18n.TN("tags.delete_children_confirm", affected, "name", tag.Name)
	} else {
		msg = i18n.TN("tags.delete_skills_confirm", affected, "name", tag.Name)
	}
	st.deleteTagID.Set(tag.ID)
	st.deleteTagName.Set(tag.Name)
	st.deleteTagMsg.Set(msg)
	st.deleteTagOpen.Set(true)
}
