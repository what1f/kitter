package skills

import (
	"testing"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func TestSkillInstallSubtitle(t *testing.T) {
	i18n.SetLanguage(domain.LanguageEn)
	cases := []struct {
		isGlobal     bool
		projectCount int
		want         string
	}{
		{false, 0, i18n.T("skills.uninstalled")},
		{false, 1, i18n.TN("skills.project_count", 1)},
		{true, 0, i18n.T("skills.installed_globally")},
		{true, 1, i18n.TN("skills.global_projects", 1)},
		{true, 2, i18n.TN("skills.global_projects", 2)},
	}
	for _, tc := range cases {
		if got := skillInstallSubtitle(tc.isGlobal, tc.projectCount); got != tc.want {
			t.Errorf("skillInstallSubtitle(%v, %d) = %q, want %q", tc.isGlobal, tc.projectCount, got, tc.want)
		}
	}
}
