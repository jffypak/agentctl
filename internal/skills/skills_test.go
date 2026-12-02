package skills

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestEachSkillHasValidFrontMatter(t *testing.T) {
	if got, want := Names(), []string{"current-state", "summarize-week"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Names = %v, want %v", got, want)
	}
	for _, name := range Names() {
		b, err := files.ReadFile("files/" + name + "/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		front, _, ok := bytes.Cut(bytes.TrimPrefix(b, []byte("---\n")), []byte("\n---\n"))
		if !ok || !bytes.HasPrefix(b, []byte("---\n")) {
			t.Fatalf("%s: no front matter", name)
		}
		var h struct {
			Name         string `yaml:"name"`
			Description  string `yaml:"description"`
			AllowedTools string `yaml:"allowed-tools"`
		}
		if err := yaml.Unmarshal(front, &h); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if h.Name != name || len(h.Description) < 40 || h.AllowedTools == "" {
			t.Errorf("%s: front matter = %+v", name, h)
		}
	}
}

func TestInstallRefusesARelativeDir(t *testing.T) {
	if _, err := Install("rel"); err == nil {
		t.Fatal("relative dir accepted")
	}
	dir := t.TempDir()
	res, err := Install(dir)
	if err != nil || len(res) != 2 {
		t.Fatalf("Install = %+v, %v", res, err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "summarize-week", "SKILL.md")); err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("stat = %v, %v", fi, err)
	}
}
