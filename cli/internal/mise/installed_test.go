package mise

import (
	"reflect"
	"testing"
)

func TestParseInstalledTools(t *testing.T) {
	// As set by mise 2026.11.10 for postinstall hooks.
	got, err := ParseInstalledTools(`[{"name":"obsidian:dataview","version":"0.5.68","requested_version":"0.5.68","backend":"obsidian:dataview","install_path":"/data/installs/obsidian-dataview/0.5.68"}]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []InstalledTool{{Name: "obsidian:dataview", Version: "0.5.68", InstallPath: "/data/installs/obsidian-dataview/0.5.68"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseInstalledToolsEmptyArray(t *testing.T) {
	got, err := ParseInstalledTools(`[]`)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("got %#v, want a non-nil empty slice", got)
	}
}

func TestParseInstalledToolsMalformed(t *testing.T) {
	for _, s := range []string{
		``,
		`null`,
		`{}`,
		`[{"name":"obsidian:dataview"`,
		`"obsidian:dataview"`,
	} {
		if got, err := ParseInstalledTools(s); err == nil {
			t.Errorf("ParseInstalledTools(%q) = %+v, want error", s, got)
		}
	}
}

func TestParseInstalledToolsSkipsInvalidEntries(t *testing.T) {
	// Entries lacking name, version or install_path are dropped; the valid
	// ones still count, so one bad entry does not disable hook mode.
	got, err := ParseInstalledTools(`[
		{"name":"obsidian:dataview","version":"0.5.68"},
		{"version":"0.5.68","install_path":"/x"},
		{"name":"obsidian:dataview","install_path":"/x"},
		{"name":"obsidian:calendar","version":"1.5.10","install_path":"/data/installs/obsidian-calendar/1.5.10"}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	want := []InstalledTool{{Name: "obsidian:calendar", Version: "1.5.10", InstallPath: "/data/installs/obsidian-calendar/1.5.10"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// All entries invalid: still a non-nil empty slice (hook mode).
	got, err = ParseInstalledTools(`[{"name":"obsidian:dataview"}]`)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("got %#v, want a non-nil empty slice", got)
	}
}
