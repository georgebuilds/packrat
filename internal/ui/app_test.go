package ui

import (
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/georgebuilds/packrat/internal/config"
)

func TestMenuNavigationAndResize(t *testing.T) {
	card := renderMenuCard(emojiRepos, "Repositories", "1 mirrored", true)
	if w, h := lipgloss.Size(card); w != 26 || h != 9 {
		t.Fatalf("menu card size = %dx%d, want 26x9", w, h)
	}

	m := initialModel(false)
	m.manifestPath = "packrat.toml"
	for _, width := range []int{110, 60} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 64})
		m = next.(model)
		view := m.View()
		if !view.AltScreen || lipgloss.Width(view.Content) != width || lipgloss.Height(view.Content) != 64 {
			t.Fatalf("menu at width %d: alt screen=%t, content=%dx%d", width,
				view.AltScreen, lipgloss.Width(view.Content), lipgloss.Height(view.Content))
		}
	}

	next, cmd := m.Update(tea.KeyReleaseMsg{Code: tea.KeyDown})
	if next.(model).menuIdx != menuItemRepos || cmd != nil {
		t.Fatal("key release triggered menu navigation")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m = next.(model)
	if m.state != stateHFList || m.hfList.addInput.Width() != 42 {
		t.Fatalf("space failed to open the selected, resized HF list: state=%v, width=%d", m.state, m.hfList.addInput.Width())
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	next, cmd = next.Update(tea.KeyPressMsg{Code: 's', ShiftedCode: 'S', Text: "S", Mod: tea.ModShift})
	if next.(model).state != stateSync || cmd == nil {
		t.Fatal("uppercase S did not start sync")
	}
	_, cmd = next.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("Ctrl+C did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("Ctrl+C returned a command other than quit")
	}
}

func TestRepoFormInputAndSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "packrat.toml")
	mf := &config.Manifest{Settings: config.Settings{StorageBase: t.TempDir()}}
	if err := config.WriteManifest(path, mf); err != nil {
		t.Fatal(err)
	}
	m := initialModel(false)
	m.manifest, m.manifestPath = mf, path
	var next tea.Model = m
	for _, msg := range []tea.Msg{
		tea.KeyPressMsg{Code: 'r', Text: "r"},
		tea.KeyPressMsg{Code: 'a', Text: "a"},
		tea.KeyPressMsg{Code: tea.KeyTab},
		tea.KeyPressMsg{Code: tea.KeyTab},
	} {
		next, _ = next.Update(msg)
	}
	next, validate := next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if validate == nil {
		t.Fatal("empty form was not validated")
	}
	next, _ = next.Update(validate())
	if next.(model).state != stateAddRepo || !strings.Contains(next.View().Content, "URL cannot be empty") {
		t.Fatal("empty URL did not leave the form open with a validation message")
	}

	const url = "https://example.org/org/repo"
	for _, msg := range []tea.Msg{
		tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift},
		tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift},
		tea.PasteMsg{Content: url},
		tea.KeyPressMsg{Code: tea.KeyTab},
		tea.PasteMsg{Content: "main,"},
		tea.KeyPressMsg{Code: tea.KeySpace, Text: " "},
		tea.PasteMsg{Content: "develop"},
		tea.WindowSizeMsg{Width: 86, Height: 38},
	} {
		next, _ = next.Update(msg)
	}
	got := next.(model)
	if got.addInputs[fieldBranches].Value() != "main, develop" || got.addInputs[fieldBranches].Width() != 74 {
		t.Fatalf("branches after typing and resize: value=%q, width=%d",
			got.addInputs[fieldBranches].Value(), got.addInputs[fieldBranches].Width())
	}
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	next, save := next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if save == nil {
		t.Fatal("expected the completed form to save")
	}
	next, reload := next.Update(save())
	if reload == nil {
		t.Fatalf("save did not reload the manifest: %s", next.(model).errMsg)
	}
	next, _ = next.Update(reload())
	got = next.(model)
	if got.state != stateRepoList || len(got.manifest.Repos) != 1 {
		t.Fatalf("form did not return to the reloaded repository list: state=%v, repos=%+v", got.state, got.manifest.Repos)
	}
	repo := got.manifest.Repos[0]
	if repo.URL != url || !repo.LFS || !repo.Enabled || !slices.Equal(repo.Branches, []string{"main", "develop"}) {
		t.Fatalf("repository saved with unexpected settings: %+v", repo)
	}
}

func TestNestedTextInputsHandleBracketedPaste(t *testing.T) {
	m := initialModel(false)
	next, _ := m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	next, _ = next.Update(tea.PasteMsg{Content: "café 界"})
	if got := next.(model).search.input.Value(); got != "café 界" {
		t.Fatalf("search input = %q", got)
	}
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if next.(model).state != stateMenu {
		t.Fatal("search did not return to the menu")
	}

	next, _ = next.Update(tea.BackgroundColorMsg{Color: color.White})
	next, _ = next.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
	next, cmd := next.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	if cmd == nil || !next.(model).hfList.lightBackground {
		t.Fatal("HF input lost its focus command or light terminal background")
	}
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if next.(model).hfList.addErr == "" {
		t.Fatal("empty HF model was accepted")
	}
	next, _ = next.Update(tea.PasteMsg{Content: "owner/model"})
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	hf := next.(model).hfList
	if hf.mode != hfModeEstimating || hf.pendingOwner != "owner" || hf.pendingName != "model" {
		t.Fatalf("HF paste did not produce a valid estimate request: mode=%v, owner=%q, name=%q", hf.mode, hf.pendingOwner, hf.pendingName)
	}
	next, cmd = next.Update(hf.spinner.Tick())
	if cmd == nil || next.(model).hfList.spinner.View() == hf.spinner.View() {
		t.Fatal("HF spinner did not advance during the estimate")
	}

	osm := NewOSMMapModel(36, -95, 12)
	next, _ = osm.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if next.(OSMMapModel).mode != modeDraw {
		t.Fatal("space did not enter map selection")
	}
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next, _ = next.Update(tea.PasteMsg{Content: "New Zealand"})
	if got := next.(OSMMapModel).searchInput.Value(); got != "New Zealand" {
		t.Fatalf("region lookup input = %q", got)
	}
}
