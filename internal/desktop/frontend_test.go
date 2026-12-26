package desktop

import (
	"os"
	"reflect"
	"regexp"
	"testing"
)

// The UI calls Go by method name, so a rename would only fail when the button is pressed.
func TestFrontendCallsExist(t *testing.T) {
	src, err := os.ReadFile("../../cmd/padc-desktop/frontend/src/lib/api.ts")
	if err != nil {
		t.Fatal(err)
	}
	api := reflect.TypeFor[*API]()
	called := make(map[string]bool)
	for _, m := range regexp.MustCompile(`call<.*>\("(\w+)"`).FindAllSubmatch(src, -1) {
		name := string(m[1])
		called[name] = true
		if _, ok := api.MethodByName(name); !ok {
			t.Errorf("api.ts calls %s, which does not exist", name)
		}
	}
	for m := range api.Methods() {
		if !called[m.Name] {
			t.Errorf("%s is exposed to the UI but never called", m.Name)
		}
	}
}
