package template

import (
	"strings"
	"testing"
)

func TestRenderCommands_ValueSpecialToShell(t *testing.T) {
	unsafe := []string{
		"a$(id)", "a`id`", "a$HOME", "a${HOME}", `a";id;"`, "a';id;'",
		"a;id", "a&id", "a|id", "a>f", "a<f", "a(b)", `a\b`, "a\nid", "a\tb",
	}
	for _, value := range unsafe {
		for name, data := range map[string]*TemplateData{
			"Branch":     {Branch: value},
			"Host":       {Host: value},
			"Owner":      {Owner: value},
			"Repository": {Repository: value},
		} {
			got := RenderCommands([]string{`echo "{{.` + name + `}}"`, `echo "{{.Path}}"`, "echo fixed"}, data)

			for _, rc := range got[:2] {
				if rc.Err == nil || !strings.Contains(rc.Err.Error(), "special to the shell") || rc.Rendered != "" {
					t.Errorf("%s = %q: %q rendered as %q (error = %v), want it rejected", name, value, rc.Source, rc.Rendered, rc.Err)
				}
			}
			if got[2].Err != nil || got[2].Rendered != "echo fixed" {
				t.Errorf("%s = %q: a command without variables is rejected: %v", name, value, got[2].Err)
			}
		}
	}

	safe := []TemplateData{
		{Branch: "feature/日本語"},
		{Branch: "fix/#123_a.b-c+d=e@f!g%h,i{j}"},
		{Repository: "My Project"},
		{Branch: "main", Path: "/home/me/work (old)/it's/main"}, // the base directory is the user's own
	}
	for _, data := range safe {
		if rc := RenderCommands([]string{`echo "{{.Branch}} {{.Repository}} {{.Path}}"`}, &data)[0]; rc.Err != nil {
			t.Errorf("%+v is rejected: %v", data, rc.Err)
		}
	}
}
