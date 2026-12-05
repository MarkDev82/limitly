package provider

import (
	"reflect"
	"testing"
)

func TestAgyUsageCommandDisablesBackgroundUpdater(t *testing.T) {
	c := agyUsageCmd("agy.exe", "agy.log", t.TempDir())
	if c.Name != "agy.exe" {
		t.Fatalf("Name = %q", c.Name)
	}
	if want := []string{"-p", "/usage", "--output-format", "json", "--log-file", "agy.log"}; !reflect.DeepEqual(c.Args, want) {
		t.Fatalf("Args = %q, want %q", c.Args, want)
	}
	if want := []string{"AGY_CLI_DISABLE_AUTO_UPDATE=true"}; !reflect.DeepEqual(c.Env, want) {
		t.Fatalf("Env = %q, want %q", c.Env, want)
	}
}
