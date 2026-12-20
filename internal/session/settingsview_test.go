package session

import (
	"testing"

	"github.com/florian-devin/nvn/internal/compare"
)

// An ignored option names the preset while the ignored options are the
// preset's, and ignore_options once they were changed.
func TestIgnoredBy(t *testing.T) {
	o := compare.Defaults()
	if err := o.ApplyPreset(compare.DefaultPreset); err != nil {
		t.Fatal(err)
	}
	o.Preset = compare.DefaultPreset
	if got := ignoredBy(o, compare.SettingOption); got != "the preset "+compare.DefaultPreset {
		t.Errorf("preset: %q", got)
	}
	o.IgnoreOptions = append(o.IgnoreOptions, "temp")
	if got := ignoredBy(o, compare.SettingOption); got != "ignore_options" {
		t.Errorf("changed: %q", got)
	}
	if got := ignoredBy(o, compare.SettingParam); got != "ignore_global_params" {
		t.Errorf("param: %q", got)
	}
}
