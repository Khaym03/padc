package clisetup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathEntries(t *testing.T) {
	const dir = `C:\Users\Ana\AppData\Local\Programs\padc`
	for _, tc := range []struct{ name, path, want string }{
		{"empty", "", dir},
		{"append", `C:\bin;%USERPROFILE%\go\bin`, `C:\bin;%USERPROFILE%\go\bin;` + dir},
		{"trailing separator", `C:\bin;`, `C:\bin;` + dir},
		{"present", `C:\bin;` + dir, `C:\bin;` + dir},
		{"present with other spelling", `c:\users\ana\appdata\local\programs\PADC\;C:\bin`, `c:\users\ana\appdata\local\programs\PADC\;C:\bin`},
	} {
		if got, _ := addEntry(tc.path, dir); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if got, ok := removeEntry(`C:\bin;`+dir+`;%X%\y`, dir); !ok || got != `C:\bin;%X%\y` {
		t.Errorf("remove = %q, %v", got, ok)
	}
	if got, ok := removeEntry(`C:\bin;;D:\x`, dir); ok || got != `C:\bin;;D:\x` {
		t.Errorf("remove touched other entries: %q, %v", got, ok)
	}
}

func TestWriteReplacesOnlyDifferentVersions(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, ExeName)
	for _, v := range []string{"one", "two"} {
		if err := Write(dir, []byte(v)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(target); string(got) != v {
			t.Fatalf("got %q, want %q", got, v)
		}
	}
	before, _ := os.Stat(target)
	if err := Write(dir, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(target); !after.ModTime().Equal(before.ModTime()) {
		t.Error("the same version was written again")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left %d files behind", len(entries))
	}
	if err := Write(dir, nil); err == nil {
		t.Error("a build without the CLI must report it")
	}
}
